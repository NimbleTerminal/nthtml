package document

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

// A fragment's text in the terminal must not form one grapheme cluster with
// text outside it: a combining mark it starts with would be drawn on the host
// character before it, and a joiner it ends with would merge the host emoji
// after it. A terminal draws clusters by its own width model, so the only
// boundary every terminal honours is a real space cell. TTY layout therefore
// puts a space cell the fragment owns (ttyPad) between the fragment's text and
// whatever is outside it, wherever the text the fragment actually emits, after
// all normalisation, could attach across that edge. Inside its own text a
// fragment combines as written.

// ttyViramas are virama and conjunct-forming signs, which join the consonant
// after them.
var ttyViramas = &unicode.RangeTable{
	R16: []unicode.Range16{
		{0x094d, 0x094d, 1}, {0x09cd, 0x09cd, 1}, {0x0a4d, 0x0a4d, 1}, {0x0acd, 0x0acd, 1},
		{0x0b4d, 0x0b4d, 1}, {0x0bcd, 0x0bcd, 1}, {0x0c4d, 0x0c4d, 1}, {0x0ccd, 0x0ccd, 1},
		{0x0d3b, 0x0d3c, 1}, {0x0d4d, 0x0d4d, 1}, {0x0dca, 0x0dca, 1}, {0x0e3a, 0x0e3a, 1},
		{0x0f84, 0x0f84, 1}, {0x1039, 0x1039, 1}, {0x1714, 0x1714, 1}, {0x1734, 0x1734, 1},
		{0x17d2, 0x17d2, 1}, {0x1a60, 0x1a60, 1}, {0x1b44, 0x1b44, 1}, {0x1baa, 0x1bab, 1},
		{0x1bf2, 0x1bf3, 1}, {0x2d7f, 0x2d7f, 1}, {0xa806, 0xa806, 1}, {0xa8c4, 0xa8c4, 1},
		{0xa953, 0xa953, 1}, {0xa9c0, 0xa9c0, 1}, {0xaaf6, 0xaaf6, 1}, {0xabed, 0xabed, 1},
	},
	R32: []unicode.Range32{
		{0x10a3f, 0x10a3f, 1}, {0x11046, 0x11046, 1}, {0x1107f, 0x1107f, 1}, {0x110b9, 0x110b9, 1},
		{0x11133, 0x11134, 1}, {0x111c0, 0x111c0, 1}, {0x11235, 0x11235, 1}, {0x112ea, 0x112ea, 1},
		{0x1134d, 0x1134d, 1}, {0x11442, 0x11442, 1}, {0x114c2, 0x114c2, 1}, {0x115bf, 0x115bf, 1},
		{0x1163f, 0x1163f, 1}, {0x116b6, 0x116b6, 1}, {0x1172b, 0x1172b, 1}, {0x11839, 0x11839, 1},
		{0x119e0, 0x119e0, 1}, {0x11a34, 0x11a34, 1}, {0x11a47, 0x11a47, 1}, {0x11a99, 0x11a99, 1},
		{0x11c3f, 0x11c3f, 1}, {0x11d44, 0x11d45, 1}, {0x11d97, 0x11d97, 1}, {0x11f41, 0x11f42, 1},
	},
}

// ttyPrepend are the Grapheme_Cluster_Break=Prepend characters, which join
// the character after them.
var ttyPrepend = &unicode.RangeTable{
	R16: []unicode.Range16{
		{0x0600, 0x0605, 1}, {0x06dd, 0x06dd, 1}, {0x070f, 0x070f, 1}, {0x0890, 0x0891, 1},
		{0x08e2, 0x08e2, 1}, {0x0d4e, 0x0d4e, 1},
	},
	R32: []unicode.Range32{
		{0x110bd, 0x110bd, 1}, {0x110cd, 0x110cd, 1}, {0x111c2, 0x111c3, 1}, {0x1193f, 0x1193f, 1},
		{0x11941, 0x11941, 1}, {0x11a3a, 0x11a3a, 1}, {0x11a84, 0x11a89, 1}, {0x11d46, 0x11d46, 1},
		{0x11f02, 0x11f02, 1},
	},
}

func regionalIndicator(r rune) bool { return r >= 0x1f1e6 && r <= 0x1f1ff }

// ttyJoinsAny reports whether r attaches to whatever character precedes it, a
// space or a table rule included: a combining or spacing mark (variation
// selectors are marks), a joiner or non-joiner, a tag character, an emoji
// modifier, a halfwidth sound mark, or a Thai or Lao sara am.
func ttyJoinsAny(r rune) bool {
	switch {
	case unicode.In(r, unicode.Mn, unicode.Me, unicode.Mc):
		return true
	case r == 0x200c, r == 0x200d, r == 0x0e33, r == 0x0eb3, r >= 0xff9e && r <= 0xff9f:
		return true
	case r >= 0xe0020 && r <= 0xe007f, r >= 0x1f3fb && r <= 0x1f3ff:
		return true
	}
	return false
}

// ttyJoinsBackward reports whether r, first in a fragment's text, could
// attach to the character before the fragment or occupies no cell of its
// own: ttyJoinsAny, a format character, a regional indicator, a Hangul vowel
// or trailing consonant jamo, or any other zero-width character.
func ttyJoinsBackward(r rune) bool {
	switch {
	case cssSpace(r):
		return false
	case ttyJoinsAny(r), unicode.Is(unicode.Cf, r), regionalIndicator(r):
		return true
	case r >= 0x1160 && r <= 0x11ff, r >= 0xd7b0 && r <= 0xd7ff:
		return true
	}
	return ttyZeroWidth(r)
}

// ttyJoinsForward reports whether r, last in a fragment's text, could attach
// to the character after the fragment: a joiner or other format character, a
// virama, a Hangul leading consonant or vowel jamo, a regional indicator, a
// Prepend character, or a zero-width character that is not a mark. A trailing
// combining accent attaches to the character before it and needs nothing; so
// does a Hangul syllable, which only a host's own conjoining jamo could join.
func ttyJoinsForward(r rune) bool {
	switch {
	case cssSpace(r):
		return false
	case unicode.Is(unicode.Cf, r), unicode.Is(ttyViramas, r), unicode.Is(ttyPrepend, r), regionalIndicator(r):
		return true
	case r >= 0x1100 && r <= 0x11a7, r >= 0xa960 && r <= 0xa97f, r >= 0xd7b0 && r <= 0xd7c6:
		return true
	case unicode.In(r, unicode.Mn, unicode.Me, unicode.Mc):
		return false
	}
	return ttyZeroWidth(r)
}

func ttyZeroWidth(r rune) bool { return !cssSpace(r) && ansi.StringWidth(string(r)) == 0 }

// ttyGlyph is a character of a run's text, outside escape sequences.
type ttyGlyph struct {
	run, off, size int
	r              rune
}

func ttyGlyphs(runs []ttyRun) []ttyGlyph {
	var out []ttyGlyph
	for i, run := range runs {
		for j := 0; j < len(run.text); {
			if run.text[j] == '\x1b' {
				k := strings.IndexByte(run.text[j:], '\x07')
				if k < 0 {
					break
				}
				j += k + 1
				continue
			}
			r, size := utf8.DecodeRuneInString(run.text[j:])
			out = append(out, ttyGlyph{i, j, size, r})
			j += size
		}
	}
	return out
}

// padFragmentRuns returns runs, the text one fragment's formula was written
// as, with pads (ttyPad) where that text could form a grapheme cluster with
// text outside it, and reports whether a pad went before a line's first
// character:
//
//   - Its first character that is not a space, when ttyJoinsBackward, gets a
//     pad before it. If a space of the fragment precedes it, the pad takes
//     that space's place, so the line keeps its cells.
//   - A character that ttyJoinsAny, after a space of the fragment (zero-width
//     characters between them aside), gets the space turned into a pad: a
//     wrapped line could otherwise start with it, next to a table rule or an
//     indent. Wrapping does not break before a no-break space and the mark it
//     carries.
//   - With edges, its last character that is not a space gets a pad after it
//     when ttyJoinsForward, the space after it turned into the pad if it has
//     one. A regional indicator that completes a pair needs none.
//
// A pad goes in the run of the character it precedes or follows, so the two
// share one styled stretch of text and no escape sequence separates a no-break
// space from its mark. Text with no character is returned as is.
func padFragmentRuns(runs []ttyRun, edges bool) ([]ttyRun, bool) {
	glyphs := ttyGlyphs(runs)
	if len(glyphs) == 0 {
		return runs, false
	}
	space := func(i int) bool { return cssSpace(glyphs[i].r) && glyphs[i].r != '\n' }
	padBefore := map[int]bool{}
	padAfter := map[int]bool{}
	drop := map[int]bool{}
	lineStart := false
	// padAt puts a pad before glyph i, in place of the space before it.
	padAt := func(i int) {
		if i > 0 && space(i-1) {
			drop[i-1] = true
		} else if i == 0 {
			lineStart = true
		}
		padBefore[i] = true
	}
	first := 0
	for first < len(glyphs) && space(first) {
		first++
	}
	if first < len(glyphs) && ttyJoinsBackward(glyphs[first].r) {
		padAt(first)
	}
	for k := first + 1; k < len(glyphs); k++ {
		if !ttyJoinsAny(glyphs[k].r) {
			continue
		}
		p := k - 1
		for p >= first && ttyZeroWidth(glyphs[p].r) && !ttyJoinsAny(glyphs[p].r) {
			p--
		}
		if p >= 0 && space(p) {
			padAt(p + 1)
		}
	}
	if edges {
		last := len(glyphs) - 1
		for last >= 0 && space(last) {
			last--
		}
		pairs := 0
		for i := last; i >= 0 && regionalIndicator(glyphs[i].r); i-- {
			pairs++
		}
		if last >= first && ttyJoinsForward(glyphs[last].r) && !(pairs > 0 && pairs%2 == 0) {
			if n := last + 1; n < len(glyphs) && space(n) {
				drop[n] = true
			}
			padAfter[last] = true
		}
	}
	if len(padBefore)+len(padAfter) == 0 {
		return runs, false
	}
	out := make([]ttyRun, 0, len(runs))
	gi := 0
	for i, run := range runs {
		var seg strings.Builder
		pos := 0
		for ; gi < len(glyphs) && glyphs[gi].run == i; gi++ {
			g := glyphs[gi]
			seg.WriteString(run.text[pos:g.off])
			if padBefore[gi] {
				seg.WriteString(ttyPad)
			}
			if !drop[gi] {
				seg.WriteString(run.text[g.off : g.off+g.size])
			}
			if padAfter[gi] {
				seg.WriteString(ttyPad)
			}
			pos = g.off + g.size
		}
		seg.WriteString(run.text[pos:])
		if seg.Len() > 0 {
			out = append(out, ttyRun{seg.String(), run.policy, run.structural})
		}
	}
	return out, lineStart
}

// fragmentRuns returns the runs one fragment's inline formula was written as,
// padded at its edges and bracketed by fragment extent markers when it wrote
// any character.
func fragmentRuns(runs []ttyRun) []ttyRun {
	if len(ttyGlyphs(runs)) == 0 {
		return runs
	}
	padded, _ := padFragmentRuns(runs, true)
	out := make([]ttyRun, 0, len(padded)+2)
	out = append(out, ttyRun{text: fragmentOpenMarker, policy: padded[0].policy})
	out = append(out, padded...)
	return append(out, ttyRun{text: fragmentCloseMarker, policy: padded[len(padded)-1].policy})
}

// padFragmentBox pads the lines of a fragment's display formula: a line that
// would start with a character that can attach backwards gets a pad before it,
// and then every line is moved one column right so the formula stays aligned.
// Line ends are followed by line breaks, which nothing joins across.
func padFragmentBox(b mathCellBox) mathCellBox {
	padded := make([]string, len(b.lines))
	shift := false
	starts := make([]bool, len(b.lines))
	for i, line := range b.lines {
		runs, start := padFragmentRuns([]ttyRun{{text: line}}, false)
		var sb strings.Builder
		for _, r := range runs {
			sb.WriteString(r.text)
		}
		padded[i], starts[i] = sb.String(), start
		shift = shift || start
	}
	if !shift {
		b.lines = padded
		return b
	}
	for i := range padded {
		if !starts[i] {
			padded[i] = " " + padded[i]
		}
	}
	b.lines = padded
	b.width++
	return b
}
