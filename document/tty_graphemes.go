package document

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/clipperhouse/uax29/v2/graphemes"
)

// Grapheme clusters in TTY output, found with UAX #29 segmentation
// (github.com/clipperhouse/uax29) of the text actually written and measured
// as the terminal width of whole clusters (ansi.StringWidth of one cluster).

// ttyClusterWidth is the number of cells the grapheme cluster c occupies.
func ttyClusterWidth(c string) int { return ansi.StringWidth(c) }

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
