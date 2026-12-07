package document

import (
	"context"
	"math/rand"
	"regexp"
	"strings"
	"testing"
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
// follows an ASCII character, the wrappers are ansi's, byte for byte.
func TestTTYWrapMatchesAnsiOtherwise(t *testing.T) {
	pieces := []string{"a", "b", "word", " ", "  ", "-", "\n", "中", "👍", "\u00a0", "\u3000", "x", "é", ttyTestOSC, ttyStyleEnd, linkStart(2), linkEnd, anchorMarker(7), "\x1b[1m"}
	rng := rand.New(rand.NewSource(1))
	for n := 0; n < 3000; n++ {
		var b strings.Builder
		for k := rng.Intn(40); k > 0; k-- {
			b.WriteString(pieces[rng.Intn(len(pieces))])
		}
		s := b.String()
		w := 1 + rng.Intn(14)
		if got, want := ttyWrap(s, w, ""), ansi.Wrap(s, w, ""); got != want {
			t.Fatalf("ttyWrap(%q, %d) = %q, ansi.Wrap %q", s, w, got, want)
		}
		if got, want := ttyWordwrap(s, w, ""), ansi.Wordwrap(s, w, ""); got != want {
			t.Fatalf("ttyWordwrap(%q, %d) = %q, ansi.Wordwrap %q", s, w, got, want)
		}
		for _, keep := range []bool{true, false} {
			if got, want := ttyHardwrap(s, w, keep), ansi.Hardwrap(s, w, keep); got != want {
				t.Fatalf("ttyHardwrap(%q, %d, %v) = %q, ansi.Hardwrap %q", s, w, keep, got, want)
			}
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
// one character with one character as wide (Z or 中), keeping spaces, hyphens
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
		case ansi.StringWidth(text) == 2:
			out.WriteString("中")
		default:
			out.WriteString("Z")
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
// grapheme cluster as one character: every line is as wide as the line of
// ansi's output for the same text with each cluster replaced by one
// character as wide. So no cluster makes a line overshoot or adds an empty
// line. Beyond that, no line is wider than the limit except where ansi's own
// rules make one (a cluster wider than the limit, a word Wordwrap does not
// break, a hyphen ending a full line, a pending space at the very start), no
// line is empty unless ansi's would be, and no character other than a space
// is lost.
func TestTTYWrapPropertiesWithClusters(t *testing.T) {
	pieces := []string{"a", "b", "word", " ", "  ", "-", "1\ufe0f", "1\ufe0f\u20e3", "*\ufe0f\u20e3", "中", "👩\u200d💻", "e\u0301", "x" + ttyTestOSC + "\u0302", "\x1b[1m", "\x1b[0m", linkStart(3), linkEnd, ttyStyleEnd}
	wrappers := map[string][2]func(string, int) string{
		"Wrap":     {func(s string, w int) string { return ttyWrap(s, w, "") }, func(s string, w int) string { return ansi.Wrap(s, w, "") }},
		"Wordwrap": {func(s string, w int) string { return ttyWordwrap(s, w, "") }, func(s string, w int) string { return ansi.Wordwrap(s, w, "") }},
		"Hardwrap": {func(s string, w int) string { return ttyHardwrap(s, w, true) }, func(s string, w int) string { return ansi.Hardwrap(s, w, true) }},
	}
	rng := rand.New(rand.NewSource(3))
	for n := 0; n < 4000; n++ {
		var b strings.Builder
		for k := 1 + rng.Intn(24); k > 0; k-- {
			b.WriteString(pieces[rng.Intn(len(pieces))])
		}
		in := b.String()
		limit := 1 + rng.Intn(20)
		standIn := ttyStandIn(in)
		for name, wrap := range wrappers {
			out, ref := wrap[0](in, limit), wrap[1](standIn, limit)
			strip := func(s string) string { return strings.NewReplacer(" ", "", "\n", "").Replace(ttyStripEscapes(s)) }
			if strip(in) != strip(out) {
				t.Fatalf("%s(%q, %d) = %q changed the text", name, in, limit, out)
			}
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
}

// The same random text, checked directly: (1) no line is wider than the
// limit unless it is a single cluster wider than the limit; (2) no line is
// empty when the input has no line break. The only lines let through are
// those ansi's own rules give the same width or emptiness on the same text
// with each cluster replaced by one character as wide: a hyphen that ends a
// full line followed by a word, a word Wordwrap does not break, a pending
// space at the very start, a cluster wider than a limit of 1. Those come from
// ansi's wrappers unchanged since 82ebd3e and are counted in the log.
func TestTTYWrapLinesFitAndAreNotEmpty(t *testing.T) {
	pieces := []string{"a", "b", "word", " ", "  ", "-", "1️", "1️⃣", "*️⃣", "中", "👩‍💻", "é", "x" + ttyTestOSC + "̂", "\x1b[1m", "\x1b[0m", linkStart(3), linkEnd, ttyStyleEnd}
	wrappers := map[string][2]func(string, int) string{
		"Wrap":     {func(s string, w int) string { return ttyWrap(s, w, "") }, func(s string, w int) string { return ansi.Wrap(s, w, "") }},
		"Wordwrap": {func(s string, w int) string { return ttyWordwrap(s, w, "") }, func(s string, w int) string { return ansi.Wordwrap(s, w, "") }},
		"Hardwrap": {func(s string, w int) string { return ttyHardwrap(s, w, true) }, func(s string, w int) string { return ansi.Hardwrap(s, w, true) }},
	}
	rng := rand.New(rand.NewSource(5))
	lines, ansiRules := 0, 0
	byLimit1, byWord, byOther := 0, 0, 0
	for n := 0; n < 4000; n++ {
		var b strings.Builder
		for k := 1 + rng.Intn(24); k > 0; k-- {
			b.WriteString(pieces[rng.Intn(len(pieces))])
		}
		in, limit := b.String(), 1+rng.Intn(20)
		ref := ttyStandIn(in)
		for name, wrap := range wrappers {
			out := strings.Split(wrap[0](in, limit), "\n")
			refOut := strings.Split(wrap[1](ref, limit), "\n")
			for i, line := range out {
				lines++
				w, clusters := ttyLineWidth(line)
				over := w > limit && clusters > 1
				empty := clusters == 0 && strings.TrimSpace(ttyStripEscapes(in)) != ""
				if !over && !empty {
					continue
				}
				if i < len(refOut) {
					rw, rc := ttyLineWidth(refOut[i])
					if over && rw == w || empty && rc == 0 {
						ansiRules++
						switch {
						case limit == 1:
							byLimit1++
						case name == "Wordwrap" && over:
							byWord++
						default:
							byOther++
							if byOther <= 3 {
								t.Logf("ansi's own: %s(%q, %d) line %d %q", name, ref, limit, i, refOut[i])
							}
						}
						continue
					}
				}
				t.Fatalf("%s(%q, %d): line %d %q is %d cells, %d clusters", name, in, limit, i, line, w, clusters)
			}
		}
	}
	t.Logf("%d lines; %d over the limit or empty by ansi's own rules: %d at limit 1, %d unbroken Wordwrap words, %d other", lines, ansiRules, byLimit1, byWord, byOther)
}
