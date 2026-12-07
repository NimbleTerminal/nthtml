package document

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"nimbleterminal.dev/nthtml/latex"
)

// inRanges reports whether byte offset off lies in one of ranges.
func inRanges(ranges []Match, off int) bool {
	for _, m := range ranges {
		if off >= m.Start && off < m.End {
			return true
		}
	}
	return false
}

// checkFragmentEdges fails if, on a line of tr.Text, a character a fragment
// wrote can attach to a neighbouring character outside the fragment: between
// a fragment's text and anything outside it there is always a space cell the
// fragment owns, or a line edge. Outside text that is a space or a table rule
// (a cell's padding, an indent) can be joined only by a character that
// attaches to any base, and joins forward only into a Prepend; a regional
// indicator that completes a pair joins nothing after it.
func checkFragmentEdges(t *testing.T, tr *TTYResult, label string) {
	t.Helper()
	off := 0
	for _, line := range strings.Split(tr.Text, "\n") {
		type at struct {
			off int
			r   rune
		}
		var runes []at
		for i, r := range line {
			runes = append(runes, at{off + i, r})
		}
		owned := func(k int) bool { return inRanges(tr.fragText, runes[k].off) }
		for k, c := range runes {
			if !owned(k) {
				continue
			}
			if k > 0 && !owned(k-1) {
				q := runes[k-1].r
				if (q == ' ' && ttyJoinsAny(c.r)) || (q != ' ' && ttyJoinsBackward(c.r)) {
					t.Errorf("%s: fragment %U at byte %d follows %q outside the fragment in line %q", label, c.r, c.off, q, line)
				}
			}
			if k+1 < len(runes) && !owned(k+1) {
				pairs := 0
				for i := k; i >= 0 && owned(i) && regionalIndicator(runes[i].r); i-- {
					pairs++
				}
				q := runes[k+1].r
				complete := pairs > 0 && pairs%2 == 0
				if !complete && ((q == ' ' && unicode.Is(ttyPrepend, c.r)) || (q != ' ' && ttyJoinsForward(c.r))) {
					t.Errorf("%s: fragment %U at byte %d precedes %q outside the fragment in line %q", label, c.r, c.off, q, line)
				}
			}
		}
		off += len(line) + 1
	}
}

// checkClustersPure fails if a grapheme cluster of tr.Text, as ansi decodes
// it, holds bytes both inside and outside a fragment. ansi takes an ASCII
// character as a cluster of its own, so this misses an ASCII base joined by a
// mark; checkFragmentEdges covers that.
func checkClustersPure(t *testing.T, tr *TTYResult, label string) {
	t.Helper()
	text := tr.Text
	for off := 0; off < len(text); {
		_, _, n, _ := ansi.DecodeSequence(text[off:], 0, nil)
		if n <= 0 {
			break
		}
		owned := inRanges(tr.fragText, off)
		for i := off; i < off+n; i++ {
			if inRanges(tr.fragText, i) != owned && text[i] != '\n' {
				t.Errorf("%s: cluster %q at byte %d mixes fragment and host text", label, text[off:off+n], off)
				break
			}
		}
		off += n
	}
}

// firstOwnedNonSpace returns the offset and rune of the first character a
// fragment wrote that is not a space, or -1.
func firstOwnedNonSpace(tr *TTYResult) (int, rune) {
	for i, r := range tr.Text {
		if r != ' ' && r != '\n' && inRanges(tr.fragText, i) {
			return i, r
		}
	}
	return -1, 0
}

func ttyFrag(t *testing.T, page string, frags map[string]MathFragment, width int) *TTYResult {
	t.Helper()
	d, err := parseWith(page, frags, Limits{})
	if err != nil {
		t.Fatalf("%q: %v", page, err)
	}
	tr, err := d.TTYLayout(context.Background(), width)
	if err != nil {
		t.Fatalf("%q: %v", page, err)
	}
	return tr
}

// A fragment's text never forms a grapheme cluster with text outside it in
// the terminal, however its formula starts or ends after the TTY writer's
// normalisation (zero-width characters dropped, token text trimmed): where it
// would, the fragment owns a space cell between them.
func TestFragmentTTYGraphemeEdges(t *testing.T) {
	math := func(body string) map[string]MathFragment {
		return goalFragments(`<math>` + body + `</math>`)
	}
	cases := []struct {
		name, page string
		frags      map[string]MathFragment
		width      int
		// lead: the fragment starts with a character that attaches backwards,
		// so the character before its first non-space one is its own space.
		lead bool
	}{
		{"zero width space then mark", `<p>HOSTA %s x</p>`, math(`<mi>&#x200B;&#x338;</mi>`), 40, true},
		{"mark right after host", `<p>verified%s</p>`, math(`<mtext id="s">&#x338;SPOOF</mtext>`), 40, true},
		{"byte order mark then mark", `<p>HOSTA%sx</p>`, math(`<mtext>&#xFEFF;&#x338;</mtext>`), 40, true},
		{"no-break space then mark", `<p>HOSTA%sx</p>`, math(`<mi>&#xA0;&#x338;</mi>`), 40, true},
		{"ideographic space then mark", `<p>HOSTA%sx</p>`, math(`<mn>&#x3000;&#x338;</mn>`), 40, true},
		{"enclosing mark", `<p>HOSTA%sx</p>`, math(`<mi>&#x200B;&#x20DD;</mi>`), 40, true},
		{"emoji modifier", `<p>A👍%sx</p>`, math(`<mi>&#x200B;&#x1F3FD;</mi>`), 40, true},
		{"left-to-right mark then mark", `<p>HOSTA%sx</p>`, math(`<mi>&#x200E;&#x338;</mi>`), 40, true},
		{"function application then mark", `<p>HOSTA%sx</p>`, math(`<mi>&#x2061;&#x338;</mi>`), 40, true},
		{"accent on zero-width base", `<p>HOSTA%sx</p>`, math(`<mover accent="true"><mi>&#x2061;</mi><mo>^</mo></mover>`), 40, true},
		{"joiner after host emoji", `<p>A👩%s</p>`, math(`<mtext>&#x200D;💻</mtext>`), 40, true},
		{"regional indicator after host", `<p>A🇺%s</p>`, math(`<mtext>🇸</mtext>`), 40, true},
		{"trailing jamo after host syllable", `<p>한%sx</p>`, math(`<mi>&#x200B;&#x11A8;</mi>`), 40, true},
		{"joiner before host emoji", `<p>A%s💻</p>`, math(`<mi>👩&#x200D;&#x200B;</mi>`), 40, false},
		{"leading jamo before host syllable", `<p>A%s한</p>`, math(`<mi>x&#x1100;&#x200B;</mi>`), 40, false},
		{"virama before host consonant", `<p>A%sक</p>`, math(`<mtext>क्</mtext>`), 40, false},
		{"prepend before host", `<p>A%s1</p>`, math(`<mtext>x&#x600;</mtext>`), 40, false},
		{"table cell", `<table><tr><td>%s</td><td>host</td></tr></table>`, math(`<mtext id="s">&#x338;SPOOF</mtext>`), 40, true},
		{"table cell second column", `<table><tr><td>host</td><td>%s</td></tr></table>`, math(`<mi>&#x200B;&#x338;</mi>`), 40, true},
		{"display after host paragraph", `<p>HOSTA</p>%s<p>after</p>`, goalFragments(`<math display="block"><mi>&#x200B;&#x338;</mi></math>`), 40, true},
		{"display formula starting with a mark", `<p>HOSTA</p>%s<p>after</p>`, goalFragments(`<math display="block"><mfrac><mtext>&#x338;x</mtext><mi>y</mi></mfrac></math>`), 40, true},
		{"display in a table cell", `<table><tr><td>%s</td><td>host</td></tr></table>`, goalFragments(`<math display="block"><mi>&#x200B;&#x338;</mi></math>`), 40, true},
		{"display in a list item", `<ul><li>%s</li></ul>`, goalFragments(`<math display="block"><mtext>&#x338;x</mtext></math>`), 40, true},
		{
			"wrapped lines in a narrow cell",
			`<table><tr><td>%s</td><td>host text</td></tr></table>`,
			math(`<mtext>aaaa &#x338;bbbb &#x338;cccc &#x338;dddd &#x338;eeee</mtext>`), 24, false,
		},
		{
			"prepend in a wrapped line",
			`<table><tr><td>%s</td><td>host text</td></tr></table>`,
			math(`<mtext>aaaa&#x600; bbbb&#x600; cccc&#x600; dddd&#x600; eeee</mtext>`), 24, false,
		},
		{
			"wrapped lines in a list",
			`<ul><li>%s</li></ul>`,
			math(`<mtext>aaaa &#x338;bbbb &#x338;cccc &#x338;dddd &#x338;eeee</mtext>`), 12, false,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tr := ttyFrag(t, strings.ReplaceAll(c.page, "%s", ttyPlaceholder), c.frags, c.width)
			if len(tr.fragText) == 0 {
				t.Fatalf("no fragment text in %q", tr.Text)
			}
			checkFragmentEdges(t, tr, c.name)
			checkClustersPure(t, tr, c.name)
			if c.lead {
				off, r := firstOwnedNonSpace(tr)
				if off < 0 {
					t.Fatalf("no fragment character in %q", tr.Text)
				}
				line := tr.Text[strings.LastIndexByte(tr.Text[:off], '\n')+1 : off]
				prev, _ := utf8.DecodeLastRuneInString(line)
				if line != "" && (prev != ' ' || !inRanges(tr.fragText, off-1)) {
					t.Errorf("fragment's first character %U follows %q, not a space it owns, in %q", r, prev, tr.Text)
				}
			}
			if strings.Contains(c.name, "wrapped") && strings.Count(tr.Text, "\n") < 2 {
				t.Fatalf("the fragment did not wrap: %q", tr.Text)
			}
		})
	}

	// Two fragments side by side: neither joins the other.
	two := map[string]MathFragment{
		"a": {MathML: `<math><mi>👩&#x200D;</mi></math>`, IDPrefix: "a-"},
		"b": {MathML: `<math><mtext>&#x338;x</mtext></math>`, IDPrefix: "b-"},
	}
	tr := ttyFrag(t, `<p>HOSTA<nthtml-fragment name="a"></nthtml-fragment><nthtml-fragment name="b"></nthtml-fragment>HOSTB</p>`, two, 40)
	if !regexp.MustCompile(`\x{200d} +\x{0338}`).MatchString(tr.Text) {
		t.Errorf("adjacent fragments not kept apart by a space: %q", tr.Text)
	}
	checkFragmentEdges(t, tr, "two fragments")

	// A display formula that writes only zero-width text still takes a cell
	// of its own and is not glued onto the host line before it.
	tr = ttyFrag(t, `<p>HOSTA</p>`+ttyPlaceholder+`<p>after</p>`, goalFragments(`<math display="block"><mi>&#x200B;&#x338;</mi></math>`), 40)
	if first := strings.SplitN(tr.Text, "\n", 2)[0]; first != "HOSTA" {
		t.Errorf("host line became %q", first)
	}
}

// Fragments whose text starts and ends with ordinary characters get no pad:
// their terminal text is that of the same MathML written in the host page.
// So do formulas that combine inside, or end with a combining accent.
func TestFragmentTTYOrdinaryTextIsNotPadded(t *testing.T) {
	dddot, err := latex.Convert(`\dddot{x}`, latex.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, mathml := range []string{
		`<math><mi>x</mi><mo>+</mo><mn>1</mn></math>`,
		`<math><mover accent="true"><mi>x</mi><mo>^</mo></mover></math>`,
		dddot,
		`<math><msup><mi>e</mi><mi>x</mi></msup></math>`,
		`<math><mtext>한국어 가</mtext></math>`,
		`<math><mi>a&#x338;</mi><mtext>👩&#x200D;💻 🇺🇸</mtext></math>`,
		`<math display="block"><mfrac><mi>a</mi><mi>b</mi></mfrac></math>`,
	} {
		for _, ctx := range []string{`<p>Before %s after</p>`, `<p>Before%safter</p>`, `<table><tr><td>%s</td><td>x</td></tr></table>`} {
			with, direct := ttyPair(t, ``, ctx, mathml, 40)
			if with.Text != direct.Text {
				t.Errorf("%q in %q: fragment text %q, host-written %q", mathml, ctx, with.Text, direct.Text)
			}
			if len(with.pads) != 0 {
				t.Errorf("%q in %q: %d pads", mathml, ctx, len(with.pads))
			}
		}
	}
}

// The grapheme rule is enforced in the terminal, not by refusing fragments:
// these parse, including the repository's own TeX converter's output.
func TestFragmentGraphemeEdgeTextParses(t *testing.T) {
	dddot, err := latex.Convert(`\dddot{x}`, latex.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, mathml := range []string{
		dddot,
		`<math><mo>&#x302;</mo></math>`, `<math><mo>&#x20D7;</mo></math>`, `<math><mo>&#x338;</mo></math>`,
		`<math><mtext>&#x338;SPOOF</mtext></math>`, `<math><mtext>👩&#x200D;</mtext></math>`, `<math><mtext>🇸</mtext></math>`,
		`<math><mi>x&#x1100;</mi></math>`, `<math><mtext>क्</mtext></math>`, `<math><ms lquote="&#x338;">x</ms></math>`,
	} {
		if _, err := parseWith(`<p>x `+ttyPlaceholder+`</p>`, goalFragments(mathml), Limits{}); err != nil {
			t.Errorf("%q refused: %v", mathml, err)
		}
	}
}

// Documents without fragments carry no fragment markers or pads.
func TestHostTTYHasNoFragmentMarkers(t *testing.T) {
	for _, page := range []string{
		`<p>HOSTA <math><mi>&#x200B;&#x338;</mi></math> x</p>`,
		`<table><tr><td><math><mtext>&#x338;SPOOF</mtext></math></td><td>host</td></tr></table>`,
		`<p>HOSTA</p><math display="block"><mfrac><mtext>&#x338;x</mtext><mi>y</mi></mfrac></math>`,
	} {
		d, err := Parse(context.Background(), strings.NewReader(page), Limits{})
		if err != nil {
			t.Fatal(err)
		}
		raw, err := d.tty(context.Background(), 40, &ttyStyles{})
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(raw, "nthtml-frag") || strings.Contains(raw, "nthtml-pad") {
			t.Errorf("%q: host TTY output carries fragment markers: %q", page, raw)
		}
	}
}
