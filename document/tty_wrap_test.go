package document

import (
	"context"
	"math/rand"
	"strings"
	"testing"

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
