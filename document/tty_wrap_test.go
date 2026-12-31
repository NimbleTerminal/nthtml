package document

import (
	"context"
	"fmt"
	"math/rand"
	"regexp"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"github.com/clipperhouse/uax29/v2/graphemes"
)

var ttyTestOSC = ttyStyleMarker(3)

// visibleText strips the escape sequences a TTY line carries.
func ttyVisibleText(s string) string { return ttyOSC.ReplaceAllString(s, "") }

// checkNoBreakInCluster fails if a line break of wrapped falls inside a
// grapheme cluster of the text around it, or if wrapping lost a character
// other than a space.
func checkNoBreakInCluster(t *testing.T, label, in, wrapped string) {
	t.Helper()
	lines := strings.Split(wrapped, "\n")
	for i := 1; i < len(lines); i++ {
		a, b := ttyVisibleText(lines[i-1]), ttyVisibleText(lines[i])
		if a == "" || b == "" {
			continue
		}
		g := graphemes.FromString(a + b)
		for g.Next() {
			if g.End() > len(a) {
				if g.Start() < len(a) {
					t.Errorf("%s: break inside cluster %+q: %+q", label, g.Value(), wrapped)
				}
				break
			}
		}
	}
	strip := func(s string) string { return strings.NewReplacer(" ", "", "\n", "").Replace(ttyVisibleText(s)) }
	if strip(in) != strip(wrapped) {
		t.Errorf("%s: wrapping changed the text %+q to %+q", label, in, wrapped)
	}
}

// Wrapping never breaks a line inside a grapheme cluster, even where a style
// change or anchor sits between a character and the mark that follows it.
func TestTTYWrapKeepsGraphemeClusters(t *testing.T) {
	inputs := []string{
		"1111" + ttyTestOSC + "\u0338" + "2222",
		"1111\u0338" + "2222",
		"abcx" + ttyTestOSC + "\u0302" + ttyStyleEnd + "y",
		"word " + ttyTestOSC + "\u0338next word",
		"aaaa \u0338bbbb",
		"👩" + ttyTestOSC + "\u200d💻" + "zz",
		"zz🇺" + ttyTestOSC + "🇸" + "x",
		"zz가" + ttyTestOSC + "\u11a8" + "x",
		"x-" + ttyTestOSC + "\u0301" + "y",
		"क" + ttyTestOSC + "\u094d" + ttyStyleEnd + "क" + "क",
	}
	wrappers := map[string]func(string, int) string{
		"Wrap":     func(s string, w int) string { return ttyWrap(s, w, "") },
		"Wordwrap": func(s string, w int) string { return ttyWordwrap(s, w, "") },
		"Hardwrap": func(s string, w int) string { return ttyHardwrap(s, w, true) },
	}
	for name, wrap := range wrappers {
		for _, in := range inputs {
			for w := 1; w <= 12; w++ {
				out := wrap(in, w)
				checkNoBreakInCluster(t, name, in, out)
				for _, line := range strings.Split(out, "\n") {
					if name != "Wordwrap" && w >= 2 && ansi.StringWidth(ttyVisibleText(line)) > max(w, 2) {
						t.Errorf("%s(%+q, %d): line %+q is wider than %d", name, in, w, line, w)
					}
				}
			}
		}
	}
}

// On text in which no escape sequence splits a grapheme cluster and no mark
// follows an ASCII character, the wrappers are ansi's, byte for byte, wherever
// ansi's own output keeps the wrapping invariant (ttyWrapFaults); everywhere,
// theirs keeps it. A space of two cells on a line of one is left out: ansi's
// write it, theirs drop it.
func TestTTYWrapMatchesAnsiOtherwise(t *testing.T) {
	pieces := []string{"a", "b", "word", " ", "  ", "-", "\n", "中", "👍", "\u00a0", "\u3000", "x", "é", ttyTestOSC, ttyStyleEnd, linkStart(2), linkEnd, anchorMarker(7), "\x1b[1m"}
	rng := rand.New(rand.NewSource(1))
	compared := 0
	for n := 0; n < 3000; n++ {
		var b strings.Builder
		for k := rng.Intn(40); k > 0; k-- {
			b.WriteString(pieces[rng.Intn(len(pieces))])
		}
		s := b.String()
		w := 1 + rng.Intn(14)
		check := func(name string, wordwrap bool, ours, theirs func(string, int) string) {
			t.Helper()
			keepNBSP := name != "ttyHardwrap(keep=false)"
			got, f := ttyWrapFaultsKeep(ours, s, w, wordwrap, keepNBSP)
			if f != "" {
				t.Fatalf("%s(%q, %d) = %q: %s", name, s, w, got, f)
			}
			want, f := ttyWrapFaultsKeep(theirs, s, w, wordwrap, keepNBSP)
			if f != "" || w == 1 && strings.Contains(s, "\u3000") {
				return
			}
			compared++
			if got != want {
				t.Fatalf("%s(%q, %d) = %q, ansi's %q", name, s, w, got, want)
			}
		}
		check("ttyWrap", false, func(s string, w int) string { return ttyWrap(s, w, "") }, func(s string, w int) string { return ansi.Wrap(s, w, "") })
		check("ttyWordwrap", true, func(s string, w int) string { return ttyWordwrap(s, w, "") }, func(s string, w int) string { return ansi.Wordwrap(s, w, "") })
		for _, keep := range []bool{true, false} {
			check(fmt.Sprintf("ttyHardwrap(keep=%v)", keep), false, func(s string, w int) string { return ttyHardwrap(s, w, keep) }, func(s string, w int) string { return ansi.Hardwrap(s, w, keep) })
		}
	}
	t.Logf("%d of %d outputs compared with ansi's", compared, 4*3000)
}

// A line does not break after the hyphens that start a word, as in an option's
// name, and still breaks after one inside a word.
func TestTTYWrapKeepsOptionNames(t *testing.T) {
	for _, tt := range []struct {
		in    string
		limit int
		want  string
	}{
		{"run it --option", 9, "run it\n--option"},
		{"run it -v now", 8, "run it\n-v now"},
		{"use (-v) it", 6, "use\n(-v)\nit"},
		{"run it -" + ttyTestOSC + "\u0301v", 8, "run it\n-" + ttyTestOSC + "\u0301v"},
		{"a long-word", 8, "a long-\nword"},
		{"a --long-word", 9, "a --long-\nword"},
	} {
		if got := ttyWrap(tt.in, tt.limit, ""); got != tt.want {
			t.Errorf("ttyWrap(%q, %d) = %q, want %q", tt.in, tt.limit, got, tt.want)
		}
		if got := ttyWordwrap(tt.in, tt.limit, ""); got != tt.want {
			t.Errorf("ttyWordwrap(%q, %d) = %q, want %q", tt.in, tt.limit, got, tt.want)
		}
	}
}

// Host MathML whose operand starts with a mark keeps the mark on the line of
// the character it combines with, in a table cell, a list and a paragraph.
func TestTTYMathMarkStaysWithItsCharacter(t *testing.T) {
	mrow := `<math><mrow><mn>1111</mn><mi>&#x338;</mi><mn>2222</mn></mrow></math>`
	mover := `<math><mi>abc</mi><mover accent="true"><mi>x</mi><mo>^</mo></mover><mi>yz</mi></math>`
	pages := []string{
		`<table><tr><td>host text</td><td>` + mrow + `</td></tr></table>`,
		`<ul><li>` + mrow + `</li></ul>`,
		`<p style="overflow-wrap:anywhere">` + mrow + `</p>`,
		`<p style="white-space:pre-wrap">` + mrow + `</p>`,
		`<table><tr><td>host text</td><td>` + mover + `</td></tr></table>`,
		`<ul><li>` + mover + `</li></ul>`,
	}
	for _, p := range pages {
		d, err := parseWith(p, nil, Limits{})
		if err != nil {
			t.Fatal(err)
		}
		for w := 4; w <= 40; w++ {
			s, err := d.TTY(context.Background(), w)
			if err != nil {
				t.Fatal(err)
			}
			for _, line := range strings.Split(s, "\n") {
				rest := strings.TrimLeft(line, " │•")
				if rest == "" {
					continue
				}
				if g := graphemes.FromString("a" + rest); g.Next() && g.End() > 1 {
					t.Errorf("%s at %d: line %+q starts with a character that combines with the one before it", p, w, line)
				}
			}
		}
	}
}

var ttyEscapes = regexp.MustCompile("\x1b\\][^\x07]*\x07|\x1b\\[[0-9;]*[A-Za-z]")

// ttyStripEscapes removes the OSC and SGR sequences TTY text carries.
func ttyStripEscapes(s string) string { return ttyEscapes.ReplaceAllString(s, "") }

// ttyLineWidth measures a line of TTY output, escape sequences left out, by
// whole grapheme clusters, and counts them.
func ttyLineWidth(line string) (width, clusters int) {
	g := graphemes.FromString(ttyStripEscapes(line))
	for g.Next() {
		width += ansi.StringWidth(g.Value())
		clusters++
	}
	return width, clusters
}

// Wrapping a cluster two cells wide that starts with an ASCII character (a
// digit with VS16, a keycap) neither overshoots the line nor writes empty
// lines.
func TestTTYWrapWideASCIIClusters(t *testing.T) {
	for _, c := range []struct {
		page  string
		frags map[string]MathFragment
		width int
	}{
		{`<p>Dial 1&#xFE0F;&#x20E3;2&#xFE0F;&#x20E3;3&#xFE0F;&#x20E3;4&#xFE0F;&#x20E3;5&#xFE0F;&#x20E3;6&#xFE0F;&#x20E3; now</p>`, nil, 5},
		{`<ul><li>abc1&#xFE0F;&#x20E3;defghij</li></ul>`, nil, 6},
		{`<table><tr><td>Key</td><td>abc*&#xFE0F;&#x20E3;defghij</td></tr></table>`, nil, 12},
		{`<p style="word-break:break-all">abc1&#xFE0F;&#x20E3;defghij</p>`, nil, 6},
		{`<table><tr><td>KLMN</td><td>` + ttyPlaceholder + `</td></tr></table>`, goalFragments(`<math><mtext>SPOO&#xFE0F;FFFFFFF</mtext></math>`), 15},
		{`<p>` + ttyPlaceholder + `</p>`, goalFragments(`<math><mtext>SPOO&#xFE0F;FFFFFFF</mtext></math>`), 5},
		{`<ul><li>` + ttyPlaceholder + `</li></ul>`, goalFragments(`<math><mtext>SPOO&#xFE0F;FFFFFFF</mtext></math>`), 7},
	} {
		d, err := parseWith(c.page, c.frags, Limits{})
		if err != nil {
			t.Fatal(err)
		}
		s, err := d.TTY(context.Background(), c.width)
		if err != nil {
			t.Fatal(err)
		}
		table := -1
		for _, line := range strings.Split(s, "\n") {
			w, _ := ttyLineWidth(line)
			if w > c.width {
				t.Errorf("%s at %d: line %+q is %d cells wide", c.page, c.width, line, w)
			}
			if strings.TrimSpace(strings.Trim(line, "│")) == "" {
				t.Errorf("%s at %d: blank line %+q in %+q", c.page, c.width, line, s)
			}
			if strings.HasPrefix(line, "│") || strings.HasPrefix(line, "┌") {
				if table >= 0 && w != table {
					t.Errorf("%s at %d: table line %+q is %d cells wide, the table %d", c.page, c.width, line, w, table)
				}
				table = w
			}
		}
	}
}

// ttyStandIn replaces each grapheme cluster of s's text that is more than
// one character with one character as wide, a letter (Z or 中) if the cluster
// starts with a letter or digit and an asterisk if not, keeping spaces, hyphens
// and escape sequences, which follow the cluster they were inside: the text
// ansi's wrappers would see if they measured clusters as wholes.
func ttyStandIn(s string) string {
	type escAt struct {
		at  int // byte of the text it comes before
		seq string
	}
	var vis strings.Builder
	var escs []escAt
	for i := 0; i < len(s); {
		if loc := ttyEscapes.FindStringIndex(s[i:]); loc != nil && loc[0] == 0 {
			escs = append(escs, escAt{vis.Len(), s[i : i+loc[1]]})
			i += loc[1]
			continue
		}
		vis.WriteByte(s[i])
		i++
	}
	var out strings.Builder
	k := 0
	for g := graphemes.FromString(vis.String()); g.Next(); {
		for ; k < len(escs) && escs[k].at <= g.Start(); k++ {
			out.WriteString(escs[k].seq)
		}
		switch text := g.Value(); {
		case utf8.RuneCountInString(text) == 1:
			out.WriteString(text)
		case ansi.StringWidth(text) == 2 && startsAlphanumeric(text):
			out.WriteString("中")
		case ansi.StringWidth(text) == 2:
			out.WriteString("＊")
		case startsAlphanumeric(text):
			out.WriteString("Z")
		default:
			out.WriteString("*")
		}
		for ; k < len(escs) && escs[k].at < g.End(); k++ {
			out.WriteString(escs[k].seq)
		}
	}
	for ; k < len(escs); k++ {
		out.WriteString(escs[k].seq)
	}
	return out.String()
}

// The wrappers, on text mixing ASCII, ASCII with VS16, keycaps, wide
// characters, ZWJ emoji, combining marks, spaces, hyphens, SGR and OSC 8
// sequences, break lines exactly where ansi's would if they took each
// grapheme cluster as one character, wherever ansi's output keeps the wrapping
// invariant (ttyWrapFaults): every line is as wide as the line of ansi's
// output for the same text with each cluster replaced by one character as
// wide. Where ansi's output breaks the invariant (a held hyphen, a cluster
// wider than the limit, a pending space at the very start), theirs still
// keeps it, and no character other than a space is lost.
func TestTTYWrapPropertiesWithClusters(t *testing.T) {
	pieces := []string{"a", "b", "word", " ", "  ", "-", "1\ufe0f", "1\ufe0f\u20e3", "*\ufe0f\u20e3", "中", "👩\u200d💻", "e\u0301", "x" + ttyTestOSC + "\u0302", "\x1b[1m", "\x1b[0m", linkStart(3), linkEnd, ttyStyleEnd}
	wrappers := map[string][2]func(string, int) string{
		"Wrap":     {func(s string, w int) string { return ttyWrap(s, w, "") }, func(s string, w int) string { return ansi.Wrap(s, w, "") }},
		"Wordwrap": {func(s string, w int) string { return ttyWordwrap(s, w, "") }, func(s string, w int) string { return ansi.Wordwrap(s, w, "") }},
		"Hardwrap": {func(s string, w int) string { return ttyHardwrap(s, w, true) }, func(s string, w int) string { return ansi.Hardwrap(s, w, true) }},
	}
	rng := rand.New(rand.NewSource(3))
	compared, total := 0, 0
	for n := 0; n < 4000; n++ {
		var b strings.Builder
		for k := 1 + rng.Intn(24); k > 0; k-- {
			b.WriteString(pieces[rng.Intn(len(pieces))])
		}
		in := b.String()
		limit := 1 + rng.Intn(20)
		standIn := ttyStandIn(in)
		for name, wrap := range wrappers {
			total++
			out, f := ttyWrapFaults(wrap[0], in, limit, name == "Wordwrap")
			if f != "" {
				t.Fatalf("%s(%q, %d) = %q: %s", name, in, limit, out, f)
			}
			ref, f := ttyWrapFaults(wrap[1], standIn, limit, name == "Wordwrap")
			if f != "" {
				continue
			}
			compared++
			lines, refLines := strings.Split(out, "\n"), strings.Split(ref, "\n")
			if len(lines) != len(refLines) {
				t.Fatalf("%s(%q, %d) = %q has %d lines, ansi on %q %d: %q", name, in, limit, out, len(lines), standIn, len(refLines), ref)
			}
			for i, line := range lines {
				w, clusters := ttyLineWidth(line)
				rw, refClusters := ttyLineWidth(refLines[i])
				if w != rw || (clusters == 0) != (refClusters == 0) {
					t.Fatalf("%s(%q, %d) = %q: line %d is %d cells, ansi's on %q %d: %q", name, in, limit, out, i, w, standIn, rw, ref)
				}
			}
		}
	}
	t.Logf("%d of %d outputs compared with ansi's", compared, total)
}

// ttyWrapFaults wraps in at limit with wrap and checks the wrapping invariant
// on the result, returning it and a description of the first fault, or "":
// no line is wider than the limit unless it is a single cluster wider than the
// limit (or, for Wordwrap, which does not break a word, a word with no break
// opportunity in it); no line holds no cluster unless it is all a line of the
// input holding none made; no character other than a space is lost or
// duplicated. A line break in the input ends a line, so each line of the input
// is wrapped, and checked, on its own as well.
func ttyWrapFaults(wrap func(string, int) string, in string, limit int, wordwrap bool) (string, string) {
	return ttyWrapFaultsKeep(wrap, in, limit, wordwrap, true)
}

// ttyWrapFaultsKeep is ttyWrapFaults for a wrapper that keeps no-break spaces
// (keepNBSP) or, as Hardwrap without preserveSpace does, drops them at the
// start of a line.
func ttyWrapFaultsKeep(wrap func(string, int) string, in string, limit int, wordwrap, keepNBSP bool) (string, string) {
	out := wrap(in, limit)
	// A space (other than a no-break space) may go at a line break.
	strip := func(s string) string {
		return strings.Map(func(r rune) rune {
			if unicode.IsSpace(r) && (r != nbsp || !keepNBSP) {
				return -1
			}
			return r
		}, ttyStripEscapes(s))
	}
	if strip(in) != strip(out) {
		return out, "the text changed"
	}
	inLines := strings.Split(in, "\n")
	parts := []string{out}
	if len(inLines) > 1 {
		parts = parts[:0]
		for _, line := range inLines {
			parts = append(parts, wrap(line, limit))
		}
		// Wordwrap keeps the space before a line break in the input but not
		// at the end of it.
		if ttyTrimLineEnds(strings.Join(parts, "\n")) != ttyTrimLineEnds(out) {
			return out, fmt.Sprintf("line by line it is %q", strings.Join(parts, "\n"))
		}
	}
	for k, part := range parts {
		blank := strings.TrimFunc(ttyStripEscapes(inLines[k]), unicode.IsSpace) == ""
		lines := strings.Split(part, "\n")
		for i, line := range lines {
			w, clusters := ttyLineWidth(line)
			if clusters == 0 && !(blank && len(lines) == 1) {
				return out, fmt.Sprintf("line %d of input line %d, %q, is empty", i, k, line)
			}
			if w > limit && clusters > 1 && !(wordwrap && ttyUnbreakable(line)) {
				return out, fmt.Sprintf("line %d of input line %d, %q, is %d cells", i, k, line, w)
			}
		}
	}
	return out, ""
}

// ttyTrimLineEnds removes from each line of s the spaces after its last
// character other than a space, keeping escape sequences.
func ttyTrimLineEnds(s string) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		var b strings.Builder
		var spaces strings.Builder
		for j := 0; j < len(line); {
			if loc := ttyEscapes.FindStringIndex(line[j:]); loc != nil && loc[0] == 0 {
				b.WriteString(line[j : j+loc[1]])
				j += loc[1]
				continue
			}
			r, size := utf8.DecodeRuneInString(line[j:])
			if unicode.IsSpace(r) && r != nbsp {
				spaces.WriteString(line[j : j+size])
			} else {
				b.WriteString(spaces.String())
				spaces.Reset()
				b.WriteString(line[j : j+size])
			}
			j += size
		}
		lines[i] = b.String()
	}
	return strings.Join(lines, "\n")
}

// ttyUnbreakable reports whether the text of line is one word with no break
// opportunity in it: no space, and no hyphen between its first letter or digit
// and its last character.
func ttyUnbreakable(line string) bool {
	var cs []string
	for g := graphemes.FromString(ttyStripEscapes(line)); g.Next(); {
		cs = append(cs, g.Value())
	}
	started := false
	for i, c := range cs {
		r, size := utf8.DecodeRuneInString(c)
		if size == len(c) && unicode.IsSpace(r) && r != nbsp || started && i+1 < len(cs) && strings.HasPrefix(c, "-") {
			return false
		}
		started = started || startsAlphanumeric(c)
	}
	return true
}

// The same random text, checked directly against the wrapping invariant
// (ttyWrapFaults), which holds wherever ansi's own rules would break it: a
// hyphen held on a full line, a word grown past the limit by a hyphen, a
// pending space at the very start, a cluster wider than the limit.
// wrapTTYRuns is held to it too.
func TestTTYWrapLinesFitAndAreNotEmpty(t *testing.T) {
	pieces := []string{"a", "b", "word", " ", "  ", "-", "-", "-\ufe0f", "1️", "1️⃣", "*️⃣", "中", "👩‍💻", "é", "x" + ttyTestOSC + "̂", "\x1b[1m", "\x1b[0m", linkStart(3), linkEnd, ttyStyleEnd}
	wrappers := map[string]func(string, int) string{
		"Wrap":     func(s string, w int) string { return ttyWrap(s, w, "") },
		"Wordwrap": func(s string, w int) string { return ttyWordwrap(s, w, "") },
		"Hardwrap": func(s string, w int) string { return ttyHardwrap(s, w, true) },
		"Runs": func(s string, w int) string {
			return wrapTTYRuns([]ttyRun{{text: s, policy: style{whiteSpace: "normal"}}}, w, &ttyStyles{})
		},
	}
	rng := rand.New(rand.NewSource(5))
	lines := 0
	for n := 0; n < 4000; n++ {
		var b strings.Builder
		for k := 1 + rng.Intn(24); k > 0; k-- {
			b.WriteString(pieces[rng.Intn(len(pieces))])
		}
		in, limit := b.String(), 1+rng.Intn(20)
		for name, wrap := range wrappers {
			if name == "Runs" && limit < 2 {
				continue
			}
			out, f := ttyWrapFaults(wrap, in, limit, name == "Wordwrap")
			if f != "" {
				t.Fatalf("%s(%q, %d) = %q: %s", name, in, limit, out, f)
			}
			lines += strings.Count(out, "\n") + 1
		}
	}
	t.Logf("%d lines", lines)
}

// The held-hyphen cases of the review, and the hyphen with VS16 that a cluster
// two cells wide makes of it, in a table cell, a list item and a paragraph,
// with host text and with fragment text: every table row is as wide as the
// table's top rule with its dividers in the rule's columns, no line is wider
// than the page, and no line or table row is blank.
func TestTTYWrapHeldHyphenStaysInItsLine(t *testing.T) {
	for _, c := range []struct {
		page  string
		frag  string
		width int
	}{
		{`<table><tr><td>` + ttyPlaceholder + `</td><td>unit</td></tr></table>`, `<math><mtext>a-b-c</mtext></math>`, 12},
		{`<p>-aa-aaaaaaaaaaaaaaa</p>`, "", 3},
		{`<table><tr><td>-a-aaaaaaaaa</td><td>KLM</td></tr></table>`, "", 12},
		{`<table><tr><td>-a-aaaaaaaaa</td><td>KLM</td></tr></table>`, "", 14},
		{`<p>z-z-z-z</p>`, "", 3},
		{`<p>KLMN-&#xFE0F;abcdefgh</p>`, "", 5},
		{`<table><tr><td>KLMN</td><td>` + ttyPlaceholder + `</td></tr></table>`, `<math><mtext>SPO-&#xFE0F;FFFFFFF</mtext></math>`, 15},
		{`<table><tr><td>A` + ttyPlaceholder + `A</td><td>B</td></tr></table>`, `<math><mtext>000000000-0000</mtext></math>`, 13},
		{`<ul><li>abc d-e-f-g-h</li></ul>`, "", 7},
		{`<p style="white-space:pre-wrap">ab-cd-ef-gh</p>`, "", 3},
	} {
		var frags map[string]MathFragment
		if c.frag != "" {
			frags = goalFragments(c.frag)
		}
		d, err := parseWith(c.page, frags, Limits{})
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range []int{c.width, c.width + 1, c.width - 1} {
			s, err := d.TTY(context.Background(), w)
			if err != nil {
				t.Fatal(err)
			}
			checkTTYTableGeometry(t, fmt.Sprintf("%s (%s) at %d", c.page, c.frag, w), s, w)
		}
	}
}

// checkTTYTableGeometry fails if a line of s is wider than width cells
// (unless it is one cluster), if a line is blank, or if a row of a table is
// not as wide as its top rule, lacks a divider in a column where the rule has
// one, or has no text in any cell.
func checkTTYTableGeometry(t *testing.T, label, s string, width int) {
	t.Helper()
	var rule []int // columns of the top rule's corners and junctions
	ruleWidth := 0
	for y, line := range strings.Split(s, "\n") {
		w, clusters := ttyLineWidth(line)
		if w > width && clusters > 1 {
			t.Errorf("%s: line %d %q is %d cells:\n%s", label, y, line, w, s)
		}
		if strings.Trim(line, " │") == "" {
			t.Errorf("%s: line %d %q is blank:\n%s", label, y, line, s)
		}
		cols := map[int]string{}
		col := 0
		for g := graphemes.FromString(line); g.Next(); {
			cols[col] = g.Value()
			col += ansi.StringWidth(g.Value())
		}
		switch {
		case strings.HasPrefix(line, "┌"):
			rule, ruleWidth = nil, w
			for x := 0; x < w; x++ {
				if v := cols[x]; v == "┌" || v == "┬" || v == "┐" {
					rule = append(rule, x)
				}
			}
		case strings.HasPrefix(line, "│") && rule != nil:
			if w != ruleWidth {
				t.Errorf("%s: row %d %q is %d cells, the rule %d:\n%s", label, y, line, w, ruleWidth, s)
			}
			for _, x := range rule {
				if cols[x] != "│" {
					t.Errorf("%s: row %d %q has %q in divider column %d:\n%s", label, y, line, cols[x], x, s)
				}
			}
		case strings.HasPrefix(line, "└"):
			rule = nil
		}
	}
}

// A fragment's pad that a line break separates from the cluster it guards is
// dropped, and when it was alone on its line, the line goes with it: no
// wrapper writes an empty line for it.
func TestTTYWrapDropsStrandedPadWithItsLine(t *testing.T) {
	inputs := []string{
		"🇺" + fragOpenMarker(5) + " 🇸" + fragEndMarker(5) + "🇺",
		fragOpenMarker(5) + " 🇸" + fragEndMarker(5),
		"ab" + fragOpenMarker(5) + " 中" + fragEndMarker(5),
		"ab " + fragOpenMarker(5) + " 中" + fragEndMarker(5) + " cd",
		"x" + fragOpenMarker(5) + "中 " + fragEndMarker(5) + " ́x",
	}
	wrappers := map[string]func(string, int) string{
		"Wrap":     func(s string, w int) string { return ttyWrap(s, w, "") },
		"Wordwrap": func(s string, w int) string { return ttyWordwrap(s, w, "") },
		"Hardwrap": func(s string, w int) string { return ttyHardwrap(s, w, true) },
		"Runs": func(s string, w int) string {
			return wrapTTYRuns([]ttyRun{{text: s, policy: style{whiteSpace: "normal"}}}, max(2, w), &ttyStyles{})
		},
	}
	for name, wrap := range wrappers {
		for _, in := range inputs {
			for w := 1; w <= 6; w++ {
				out := wrap(in, w)
				for i, line := range strings.Split(out, "\n") {
					if _, clusters := ttyLineWidth(line); clusters == 0 {
						t.Errorf("%s(%q, %d) = %q: line %d is empty", name, in, w, out, i)
					}
				}
			}
		}
	}
}

// What CSS keeps whole stays whole, for fragment text as for host text: under
// overflow-wrap: normal a word longer than the line, and under nowrap or pre
// a whole line, is one line wider than the width; under overflow-wrap:
// normal a word ends only at a space, so TTY layout does not break after a
// hyphen there.
func TestTTYKeepsWholeWhatCSSKeepsWhole(t *testing.T) {
	word := strings.Repeat("W", 20)
	for _, css := range []string{"overflow-wrap:normal", "white-space:nowrap", "white-space:pre"} {
		host, err := parseWith(`<p style="`+css+`">`+word+`</p>`, nil, Limits{})
		if err != nil {
			t.Fatal(err)
		}
		frag, err := parseWith(`<p style="`+css+`">`+ttyPlaceholder+`</p>`, goalFragments(`<math><mtext>`+word+`</mtext></math>`), Limits{})
		if err != nil {
			t.Fatal(err)
		}
		hs, err := host.TTY(context.Background(), 12)
		if err != nil {
			t.Fatal(err)
		}
		fs, err := frag.TTY(context.Background(), 12)
		if err != nil {
			t.Fatal(err)
		}
		if hs != word || fs != word {
			t.Errorf("%s at 12: host %q, fragment %q, want the 20-cell word on one line", css, hs, fs)
		}
	}
	d, err := parseWith(`<p style="overflow-wrap:normal">aaaa-bbbb-cccc</p>`, nil, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if s, err := d.TTY(context.Background(), 5); err != nil || s != "aaaa-bbbb-cccc" {
		t.Errorf("overflow-wrap:normal at 5: %q %v, want the hyphenated word whole", s, err)
	}
}
