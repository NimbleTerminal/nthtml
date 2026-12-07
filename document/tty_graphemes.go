package document

import (
	"strings"
	"sync"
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
// a mark written after a style change belongs to the character before it.
func ttySegments(s string) []ttySegment {
	vis, pos := ttyVisible(s)
	var out []ttySegment
	g := graphemes.FromString(vis)
	for g.Next() {
		start, end := g.Start(), g.End()
		if pos != nil {
			start, end = pos[start], pos[end-1]+1
		}
		out = append(out, ttySegment{start: start, end: end, width: ttyClusterWidth(g.Value())})
	}
	return out
}

// ttyClusterIndex answers, for positions visited in increasing order, where
// the grapheme clusters of a string start and how wide they are.
type ttyClusterIndex struct {
	segs []ttySegment
	i    int
}

func newTTYClusterIndex(s string) *ttyClusterIndex {
	return &ttyClusterIndex{segs: ttySegments(s)}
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
	// ttyRuneAlone characters occupy none and form a cluster of their own:
	// format controls such as U+2061 or U+200E, which a terminal does not draw.
	ttyRuneAlone
	// ttyRunePrefix characters occupy none and join the character after them:
	// prepended concatenation marks such as U+0600.
	ttyRunePrefix
)

var ttyRuneKinds sync.Map // rune -> ttyRuneKind

// ttyKind classifies r by how UAX #29 segments it between two letters and by
// its terminal width.
func ttyKind(r rune) ttyRuneKind {
	if r >= 0x20 && r < 0x7f {
		return ttyRuneCell
	}
	if k, ok := ttyRuneKinds.Load(r); ok {
		return k.(ttyRuneKind)
	}
	k := ttyRuneCell
	if s := string(r); ttyClusterWidth(s) == 0 {
		switch {
		case ttyJoins("a", s):
			k = ttyRuneExtends
		case ttyJoins(s, "a"):
			k = ttyRunePrefix
		default:
			k = ttyRuneAlone
		}
	}
	ttyRuneKinds.Store(r, k)
	return k
}

// ttyFragmentText returns fragment text as TTY output shows it. A zero-width
// character that forms a cluster of its own is dropped: a terminal draws
// nothing for it, and a wrap could leave it, alone, at the start of a line.
// One that joins the character after it becomes U+FFFD, a cell of its own:
// its cluster would otherwise begin with no cell, and a terminal that measures
// characters one by one would draw it on the cell before. Escape sequences in
// s are kept.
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
