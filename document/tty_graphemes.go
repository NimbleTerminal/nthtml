package document

import (
	"strings"
	"sync/atomic"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"github.com/clipperhouse/uax29/v2/graphemes"
)

// Grapheme clusters in TTY output. Where a terminal draws one cell, or attaches
// a zero-width character to the cell before it, is decided here with UAX #29
// segmentation (github.com/clipperhouse/uax29) on the text actually written,
// never from tables of character classes, and cells are measured as the
// terminal width of whole clusters (ansi.StringWidth of one cluster).

// ttyClusterWidth is the number of cells the grapheme cluster c occupies.
func ttyClusterWidth(c string) int { return ansi.StringWidth(c) }

// ttyTextWidth is the width of the text of s, a TTY line with escape
// sequences, read across them: a cluster split by a style change is one.
func ttyTextWidth(s string) int {
	vis, _ := ttyVisible(s)
	return ansi.StringWidth(vis)
}

// ttyEscapeLen returns the length of the escape sequence s starts with, or 0.
func ttyEscapeLen(s string) int {
	if len(s) == 0 || s[0] != 0x1b {
		return 0
	}
	_, _, n, _ := ansi.DecodeSequence(s, ansi.NormalState, nil)
	return n
}

// ttyVisible returns s without escape sequences and, for each byte of the
// result, its offset in s.
func ttyVisible(s string) (string, []int) {
	if !strings.Contains(s, "\x1b") {
		return s, nil
	}
	var b strings.Builder
	pos := make([]int, 0, len(s))
	for i := 0; i < len(s); {
		if n := ttyEscapeLen(s[i:]); n > 0 {
			i += n
			continue
		}
		b.WriteByte(s[i])
		pos = append(pos, i)
		i++
	}
	return b.String(), pos
}

// ttySegment is one grapheme cluster of a string holding escape sequences:
// it starts at byte start and ends at byte end of that string, escape
// sequences inside it included, and occupies width cells.
type ttySegment struct{ start, end, width int }

// ttySegments segments the text of s, read across the escape sequences in it:
// a mark written after a style change belongs to the character before it. A
// fragment's pad (ttyPad inside a fragment extent) is one unit with the
// cluster it guards, the next one at the start of the fragment's text or
// inside it, the one before at its end, so no line breaks between them; but
// not when the two would not fit in limit cells together (limit > 0).
func ttySegments(s string, limit int) []ttySegment {
	vis, pos, ext := ttyVisibleExtents(s)
	type seg struct {
		ttySegment
		ext int
		pad bool
	}
	var segs []seg
	g := graphemes.FromString(vis)
	for g.Next() {
		start, end := g.Start(), g.End()
		sg := seg{ttySegment: ttySegment{start: start, end: end, width: ttyClusterWidth(g.Value())}}
		if ext != nil {
			sg.ext = ext[start]
			sg.pad = sg.ext != 0 && g.Value() == string(ttyPad)
		}
		if pos != nil {
			sg.start, sg.end = pos[start], pos[end-1]+1
		}
		segs = append(segs, sg)
	}
	fits := func(a, b int) bool { return limit <= 0 || a+b <= limit }
	out := make([]ttySegment, 0, len(segs))
	for i := 0; i < len(segs); i++ {
		sg := segs[i]
		if sg.pad {
			if i+1 < len(segs) && segs[i+1].ext == sg.ext && !segs[i+1].pad && fits(sg.width, segs[i+1].width) {
				next := segs[i+1]
				out = append(out, ttySegment{start: sg.start, end: next.end, width: sg.width + next.width})
				i++
				continue
			}
			// Measured with what the cluster before it already carries: a
			// pad before it too.
			if i > 0 && segs[i-1].ext == sg.ext && len(out) > 0 && out[len(out)-1].end == segs[i-1].end && fits(sg.width, out[len(out)-1].width) {
				last := &out[len(out)-1]
				last.end, last.width = sg.end, last.width+sg.width
				continue
			}
		}
		out = append(out, sg.ttySegment)
	}
	return out
}

// ttyVisibleExtents is ttyVisible that also gives, for each byte of the
// result, the root id of the fragment extent it is in, 0 outside any; nil
// when s has no extent.
func ttyVisibleExtents(s string) (string, []int, []int) {
	vis, pos := ttyVisible(s)
	if !strings.Contains(s, fragOpenPrefix) {
		return vis, pos, nil
	}
	ext := make([]int, len(vis))
	cur, j := 0, 0
	for i := 0; i < len(s); {
		if n := ttyEscapeLen(s[i:]); n > 0 {
			if id, open, ok := fragMarker(s[i : i+n]); ok {
				cur = 0
				if open {
					cur = id
				}
			}
			i += n
			continue
		}
		ext[j] = cur
		j++
		i++
	}
	return vis, pos, ext
}

// ttyClusterIndex answers, for positions visited in increasing order, where
// the grapheme clusters of a string start and how wide they are.
type ttyClusterIndex struct {
	segs []ttySegment
	i    int
}

func newTTYClusterIndex(s string, limit int) *ttyClusterIndex {
	return &ttyClusterIndex{segs: ttySegments(s, limit)}
}

func (c *ttyClusterIndex) seek(pos int) {
	for c.i < len(c.segs) && c.segs[c.i].end <= pos {
		c.i++
	}
}

// startsAt reports whether a cluster starts at byte pos.
func (c *ttyClusterIndex) startsAt(pos int) bool {
	c.seek(pos)
	return c.i < len(c.segs) && c.segs[c.i].start == pos
}

// endOf returns the end of the cluster holding byte pos.
func (c *ttyClusterIndex) endOf(pos int) int {
	c.seek(pos)
	if c.i < len(c.segs) && c.segs[c.i].start <= pos {
		return c.segs[c.i].end
	}
	return pos + 1
}

// widthIn returns the width of the clusters that start in [start, end).
func (c *ttyClusterIndex) widthIn(start, end int) int {
	c.seek(start)
	w := 0
	for j := c.i; j < len(c.segs) && c.segs[j].start < end; j++ {
		if c.segs[j].start >= start {
			w += c.segs[j].width
		}
	}
	return w
}

// ttyLineColumns maps each byte of the text of line, a line of TTY output
// with escape sequences, to the column of the first grapheme cluster boundary
// at or after it; the last entry is the line's width. It returns nil for text
// of printable ASCII only, where the column of a byte is its offset.
func ttyLineColumns(line string) []int {
	vis, _ := ttyVisible(line)
	ascii := true
	for i := 0; i < len(vis) && ascii; i++ {
		ascii = vis[i] >= 0x20 && vis[i] < 0x7f
	}
	if ascii {
		return nil
	}
	cols := make([]int, len(vis)+1)
	col := 0
	g := graphemes.FromString(vis)
	for g.Next() {
		w := ttyClusterWidth(g.Value())
		cols[g.Start()] = col
		for i := g.Start() + 1; i < g.End(); i++ {
			cols[i] = col + w
		}
		col += w
	}
	cols[len(vis)] = col
	return cols
}

// ttySafeTail returns a suffix of s that begins at a grapheme cluster
// boundary of s: UAX #29 always breaks between two ASCII characters other than
// CR LF, so segmenting the suffix agrees with segmenting s.
func ttySafeTail(s string) string {
	for i := len(s) - 1; i > 0; i-- {
		if s[i] < utf8.RuneSelf && s[i-1] < utf8.RuneSelf && !(s[i-1] == '\r' && s[i] == '\n') {
			return s[i:]
		}
	}
	return s
}

// ttyHead returns the first few runes of s, enough to decide whether a
// cluster boundary falls before it.
func ttyHead(s string) string {
	n := 0
	for i := range s {
		if n == 8 {
			return s[:i]
		}
		n++
	}
	return s
}

// ttyJoins reports whether UAX #29 puts left and right, written one after the
// other, in one grapheme cluster: no boundary falls between them.
func ttyJoins(left, right string) bool {
	if left == "" || right == "" {
		return false
	}
	left = ttySafeTail(left)
	g := graphemes.FromString(left + ttyHead(right))
	for g.Next() {
		if g.End() >= len(left) {
			return g.End() > len(left)
		}
	}
	return false
}

// ttyRuneKind says how a character takes up cells in a terminal.
type ttyRuneKind uint8

const (
	// ttyRuneCell characters occupy cells.
	ttyRuneCell ttyRuneKind = iota
	// ttyRuneExtends characters occupy none and join the character before
	// them: combining marks, joiners, variation selectors.
	ttyRuneExtends
	// ttyRuneAlone characters are controls, which form a cluster of their own
	// (UAX #29 breaks before a mark after them): format characters such as
	// U+2061 or U+200E and unassigned default-ignorables such as U+2065, which
	// a terminal does not draw, or draws in a cell it may or may not count.
	ttyRuneAlone
	// ttyRunePrefix characters occupy none and join the character after them:
	// prepended concatenation marks such as U+0600.
	ttyRunePrefix
)

// ttyRuneKinds caches recent classifications in a fixed table indexed by
// the low bits of the rune: an entry holds the rune, its kind and a valid
// bit, so memory stays the same whatever text a process shows.
var ttyRuneKinds [4096]atomic.Uint32

// ttyKind classifies r by how UAX #29 segments it next to a letter and a mark
// and by its terminal width.
func ttyKind(r rune) ttyRuneKind {
	if r >= 0x20 && r < 0x7f {
		return ttyRuneCell
	}
	slot := &ttyRuneKinds[uint32(r)%uint32(len(ttyRuneKinds))]
	if v := slot.Load(); v&1 != 0 && rune(v>>3) == r {
		return ttyRuneKind(v >> 1 & 3)
	}
	k := ttyRuneCell
	switch s := string(r); {
	case !ttyJoins(s, "\u0301"):
		k = ttyRuneAlone
	case ttyClusterWidth(s) != 0:
	case ttyJoins("a", s):
		k = ttyRuneExtends
	case ttyJoins(s, "a"):
		k = ttyRunePrefix
	default:
		k = ttyRuneAlone
	}
	slot.Store(uint32(r)<<3 | uint32(k)<<1 | 1)
	return k
}

// ttyFragmentText returns fragment text as TTY output shows it. A control,
// a character UAX #29 puts in a cluster of its own whatever follows, is
// dropped, whatever its width: a terminal draws nothing for most, measures
// unassigned ones differently, and a mark after one would start a cluster
// with no character to draw it on. A zero-width character that joins the
// character after it becomes U+FFFD, a cell of its own: its cluster would
// otherwise begin with no cell, and a terminal that measures characters one
// by one would draw it on the cell before. Escape sequences in s are kept.
func ttyFragmentText(s string) string {
	ascii := true
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			ascii = false
			break
		}
	}
	if ascii {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		if n := ttyEscapeLen(s[i:]); n > 0 {
			b.WriteString(s[i : i+n])
			i += n
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		switch {
		case r == '\u00a0':
			b.WriteByte(' ')
		case r < utf8.RuneSelf:
			b.WriteRune(r)
		default:
			switch ttyKind(r) {
			case ttyRuneAlone:
			case ttyRunePrefix:
				b.WriteRune('\ufffd')
			default:
				b.WriteRune(r)
			}
		}
	}
	return b.String()
}

// ttyJamoWithoutCell reports whether r is a Hangul vowel or final consonant
// jamo (U+1160-U+11FF, U+D7B0-U+D7FF). This is not a join decision: UAX #29
// joins these only after a Hangul syllable or jamo, and the width used here
// gives them a cell, but the wcwidth tables of glibc, xterm and VTE give
// them none, so such terminals draw one that starts a cluster on the cell
// before it. A fragment cluster that starts with one takes a pad.
func ttyJamoWithoutCell(r rune) bool {
	return r >= 0x1160 && r <= 0x11ff || r >= 0xd7b0 && r <= 0xd7ff
}
