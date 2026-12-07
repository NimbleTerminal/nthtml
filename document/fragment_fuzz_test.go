package document

import (
	"context"
	"errors"
	"image"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

// fuzzFragmentLimits keeps each iteration cheap: a hostile fragment can fail on
// limits (a FragmentError wrapping ErrLimit) but cannot make the render large.
var fuzzFragmentLimits = Limits{Bytes: 2048, Nodes: 120, Depth: 24, Rules: 16, Pixels: 1 << 19, Height: 1024, LayoutHeight: 2048}

// fuzzLinePage puts host text with no id of its own beside the placeholder on
// one terminal line, before and after it, and on the next line.
const fuzzLinePage = `<p>HOSTAA <nthtml-fragment name="goal"> HOSTBB</p><p>HOSTCC</p>`

var fuzzLineWords = []string{"HOSTAA", "HOSTBB", "HOSTCC"}

// fuzzTablePages put the placeholder in one column of a table and host text
// with no id of its own in the other, in both orders: a table line is
// composed of every cell's line side by side.
var fuzzTablePages = []string{
	`<table><tr><td><nthtml-fragment name="goal"></td><td>HOSTAA HOSTBB</td></tr><tr><td>HOSTCC</td><td>x</td></tr></table>`,
	`<table><tr><td>HOSTAA HOSTBB</td><td><nthtml-fragment name="goal"></td></tr><tr><td>x</td><td>HOSTCC</td></tr></table>`,
}

// checkTTYHostCells fails if a cell of host text in tr resolves to a fragment
// id. A host word that occurs other than once (the fragment can spell it too)
// is skipped.
func checkTTYHostCells(t *testing.T, tr *TTYResult) {
	t.Helper()
	lines := strings.Split(tr.Text, "\n")
	for _, w := range fuzzLineWords {
		if strings.Count(tr.Text, w) != 1 {
			continue
		}
		for y, line := range lines {
			i := strings.Index(line, w)
			if i < 0 {
				continue
			}
			x := ansi.StringWidth(line[:i])
			for c := x; c < x+len(w); c++ {
				if id, _ := tr.SourceAt(image.Pt(c, y)); strings.HasPrefix(id, "g1-") {
					t.Fatalf("TTY SourceAt(%d,%d) on host %q = fragment id %q in %q", c, y, w, id, tr.Text)
				}
			}
		}
	}
}

// fuzzGraphemePages press host text that can join a neighbour against both
// sides of the placeholder, and put a display formula before host lines.
var fuzzGraphemePages = []struct {
	body  string
	block bool
	width int
}{
	{`<p>A👩🇺하{f0}💻🇺하क tail</p>`, false, 40},
	{`<p>xक्{f0}क&#x301;y</p>`, false, 12},
	{`<ul><li>x&#x600;{f0}🇸y</li></ul>`, false, 8},
	{`<table><tr><td>A{f0}A</td><td>B</td></tr></table>`, false, 14},
	{`<p>HOSTAA</p>{f0}<p>HOSTBB</p><p>HOSTCC</p>`, true, 40},
}

var fuzzMathTag = regexp.MustCompile(`<math\b`)

// fuzzRootID gives the root of mathml an id, so every cell of its text
// resolves to an id of the fragment; an id of its own wins.
func fuzzRootID(mathml string) string {
	if loc := fuzzMathTag.FindStringIndex(mathml); loc != nil {
		return mathml[:loc[1]] + ` id="m"` + mathml[loc[1]:]
	}
	return mathml
}

// fuzzStackedPage puts the placeholder in the header of a table that a 10
// column terminal shows as stacked records, each labelled with the header.
const fuzzStackedPage = `<table><tr><th>HOSTAA <nthtml-fragment name="goal"></th><th>HOSTBB</th></tr><tr><td>HOSTCC</td><td>x</td></tr></table>`

// checkTTYStackedHeader fails if a fragment element in tr owns a cell past the
// first stacked record, the header, which ends at the first empty line.
func checkTTYStackedHeader(t *testing.T, tr *TTYResult) {
	t.Helper()
	header := strings.Index(tr.Text+"\n\n", "\n\n")
	headerLines := strings.Count(tr.Text[:min(header, len(tr.Text))], "\n") + 1
	for id := range tr.Anchors {
		if !strings.HasPrefix(id, "g1-") {
			continue
		}
		if b, ok := tr.AnchorBounds(id); ok && b.Max.Y > headerLines {
			t.Fatalf("fragment id %q has bounds %v past the header's %d lines in %q", id, b, headerLines, tr.Text)
		}
	}
}

// ttyKnownSequences are the in-band sequences TTY output may carry: anchor
// markers (numeric ids only), hyperlink start and end, and SGR.
var ttyKnownSequences = regexp.MustCompile("\x1b\\]1337;nthtml-anchor(?:-end)?=[0-9]+\x07|\x1b\\]8;;(?:nthtml:[0-9]+)?\x07|\x1b\\[[0-9;]*m")

// ttyLeak reports whether s, less the sequences nthtml itself emits, holds an
// ESC or BEL byte or a C1 control character. C1 is checked as runes: the bytes
// 0x9B, 0x9D and 0x9C are invalid UTF-8 and would match the valid, allowed
// U+FFFD in a byte cutset.
func ttyLeak(s string) bool {
	rest := ttyKnownSequences.ReplaceAllString(s, "")
	if strings.ContainsAny(rest, "\x1b\x07") {
		return true
	}
	for _, r := range rest {
		if r >= 0x80 && r <= 0x9f {
			return true
		}
	}
	return false
}

// checkTTYOutput fails if s holds an escape, bell or C1 control that is not
// one of the sequences nthtml itself emits, and returns the count of hyperlink
// sequences.
func checkTTYOutput(t *testing.T, label, s string) int {
	t.Helper()
	if ttyLeak(s) {
		t.Fatalf("%s: unrecognised control sequence in output %q", label, s)
	}
	return strings.Count(s, "\x1b]8;")
}

// fuzzForbiddenRune restates the rejected code points independently of the
// parser: C0 controls except tab, LF, FF and CR, DEL, C1 controls, and the bidi
// embeddings, overrides and isolates.
func fuzzForbiddenRune(r rune) bool {
	for _, ok := range "\t\n\f\r" {
		if r == ok {
			return false
		}
	}
	return r < 0x20 || r >= 0x7f && r <= 0x9f || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069
}

func FuzzFragment(f *testing.F) {
	for _, s := range spoofFragments {
		f.Add(s)
	}
	for _, s := range []string{
		`<math><mi id="e">x</mi></math>`,
		`<math display="block"><mfrac><mi id="a">a</mi><mi id="b">b</mi></mfrac></math>`,
		`<math><mi id="e" class="badge">x</mi></math>`,
		`<math><mi id="e" style="background:red">x</mi></math>`,
		`<math><mi id="e" mathcolor="#0a0" mathbackground="red" mathsize="40px">x</mi></math>`,
		`<math><mtext>&lt;/nthtml-fragment&gt;&lt;/div&gt;&lt;span class=badge&gt;</mtext></math>`,
		`<math><mi>x</mi></math></nthtml-fragment></div><span class=badge>x</span>`,
		`<math><mrow id="r"><mi>word</mi><mo>+</mo><mi>word</mi><mo>+</mo><mi>word</mi><mo>+</mo><mi>word</mi><mo>+</mo><mn>1</mn></mrow></math>`,
		`<math><mtext id="s">&#x338;SPOOF</mtext></math>`,
		`<math><mtext>क्&#x93C;</mtext><mi>x&#x113D1;</mi></math>`,
		`<math><mtext>&#x16D63;y</mtext><mi>&#x200B;&#x338;</mi><mtext>&#x200E;&#x338;x</mtext><mi>👩&#x200D;</mi></math>`,
		`<math display="block"><mtable><mtr><mtd><mtext>&#x338;x</mtext></mtd><mtd><mi>&#x2061;</mi></mtd></mtr><mtr><mtd><mn>1</mn></mtd><mtd><mi>x&#x600;</mi></mtd></mtr></mtable></math>`,
		`<math><mtext>aaaa &#x2061;&#x338;bbbb &#x2061;&#x338;cccc</mtext><mtext>ख्</mtext><mtext>🇸</mtext><mover accent="true"><mi>&#x2061;</mi><mo>^</mo></mover><mi>x&#x1100;</mi></math>`,
		`<math><mrow><mn>1111</mn><mi>&#x338;</mi><mn>2222</mn></mrow><ms lquote="&#x301;" rquote="&#x600;">x</ms></math>`,
		`<math><mtext>SPOO&#x2065;&#x338;FFFFFFF</mtext><mtext>a&#xFFF0;&#x338;&#xE0001;&#x301;</mtext></math>`,
		`<math><mtext>&#x1161;SPOOF</mtext><mi>&#x11A8;</mi><mtext>x&#xD7B0;</mtext></math>`,
		`<math><mtext>000000000-0000</mtext></math>`,
		`<math><mteXt>&#X301 </mteXt></mAth>`,
		`<math><style>.badge{color:red}</style></math>`,
		`<math><svg></svg></math>`,
		`<math><mtext><b>x</b></mtext></math>`,
		`<math><annotation-xml encoding="text/html"><p>x</p></annotation-xml></math>`,
		`<math><a href="https://example.com">x</a></math>`,
		`<math><mtext><mglyph/></mtext></math>`,
		`<math><mi id="a b">x</mi></math>`,
		"<math><mtext>\x1b]8;;http://x\x07click\x1b]8;;\x07</mtext></math>",
		"<math><mtext>\x1b]1337;nthtml-anchor=1\x07</mtext></math>",
		"<math><mtext>\x1b[31mred\x9b31m\x07\x00</mtext></math>",
		"<math><mtext>‮txt⁦x⁩</mtext></math>",
		"<math><mo>⁡</mo><mi>f‏</mi><mtext>؜</mtext></math>",
		"<math><mi>\xff\xfe</mi></math>",
		"<math><mtext>\ufffd</mtext><mi id=\"e\">\ufffd</mi></math>",
		`<math><mrow><mi>x</mi>`,
		`<math><mi>x</mo></math>`,
		`<math></math></math>`,
		`<math/><math/>`,
		`<mi>x</mi>`,
		merrorBanner,
	} {
		f.Add(s)
	}

	ctx := context.Background()
	baseFrags := goalFragments(`<math><mi id="e">x</mi></math>`)
	base, err := ParseWith(ctx, strings.NewReader(badgePage), ParseOptions{Limits: fuzzFragmentLimits, Fragments: baseFrags})
	if err != nil {
		f.Fatal(err)
	}
	var baseDump strings.Builder
	dumpHost(base.root, &baseDump)
	baseRules := len(base.rules)
	baseTTY, err := base.TTYLayout(ctx, 40)
	if err != nil {
		f.Fatal(err)
	}
	baseLinks := checkTTYOutputFatal(f, baseTTY.ANSI())

	f.Fuzz(func(t *testing.T, mathml string) {
		if len(mathml) > 4096 {
			t.Skip()
		}
		d, err := ParseWith(ctx, strings.NewReader(badgePage), ParseOptions{Limits: fuzzFragmentLimits, Fragments: goalFragments(mathml)})
		if err != nil {
			var fe *FragmentError
			if !errors.As(err, &fe) || !errors.Is(err, ErrFragment) {
				t.Fatalf("error %T %v is not a fragment error", err, err)
			}
			if fe.Name != "goal" {
				t.Fatalf("FragmentError.Name = %q, want goal", fe.Name)
			}
			msg := err.Error()
			if !utf8.ValidString(msg) {
				t.Fatalf("error text is not valid UTF-8: %q", msg)
			}
			for _, r := range msg {
				if fuzzForbiddenRune(r) {
					t.Fatalf("error text carries U+%04X: %q", r, msg)
				}
			}
			return
		}

		// The host part of the tree is the baseline's.
		var sb strings.Builder
		dumpHost(d.root, &sb)
		if sb.String() != baseDump.String() || len(d.rules) != baseRules {
			t.Fatalf("host tree changed by %q\n got %s (%d rules)\nwant %s (%d rules)", mathml, sb.String(), len(d.rules), baseDump.String(), baseRules)
		}
		var ph *node
		walk(d.root, func(n *node) {
			if n.fragmentHost {
				ph = n
			} else if n.fragment != "" && !inSubtree(n, ph) {
				t.Fatalf("host node %q marked as fragment %q", n.tag, n.fragment)
			}
		})
		if ph == nil {
			t.Fatal("no placeholder in the tree")
		}
		checkFragmentSubtree(t, ph)

		// Render and TTY do not panic; their errors are allowed.
		r, err := d.Render(ctx, Options{Width: 300})
		if err == nil {
			checkNoFragmentHitsOutside(t, r)
		}
		if tr, err := d.TTYLayout(ctx, 40); err == nil {
			if got := checkTTYOutput(t, "TTYLayout.ANSI", tr.ANSI()); got != baseLinks {
				t.Fatalf("%d hyperlink sequences, baseline has %d, for %q", got, baseLinks, mathml)
			}
			if ttyLeak(tr.Text) {
				t.Fatalf("escape in TTYResult.Text %q", tr.Text)
			}
		}
		if s, err := d.TTY(ctx, 40); err == nil {
			checkTTYOutput(t, "TTY", s)
		}

		// Host text on the fragment's terminal line stays the host's.
		if d, err := ParseWith(ctx, strings.NewReader(fuzzLinePage), ParseOptions{Limits: fuzzFragmentLimits, Fragments: goalFragments(mathml)}); err == nil {
			if tr, err := d.TTYLayout(ctx, 40); err == nil {
				checkTTYHostCells(t, tr)
			}
		}
		for _, page := range fuzzTablePages {
			if d, err := ParseWith(ctx, strings.NewReader(page), ParseOptions{Limits: fuzzFragmentLimits, Fragments: goalFragments(mathml)}); err == nil {
				if tr, err := d.TTYLayout(ctx, 40); err == nil {
					checkTTYHostCells(t, tr)
				}
			}
		}
		if d, err := ParseWith(ctx, strings.NewReader(fuzzStackedPage), ParseOptions{Limits: fuzzFragmentLimits, Fragments: goalFragments(mathml)}); err == nil {
			if tr, err := d.TTYLayout(ctx, 10); err == nil {
				checkTTYStackedHeader(t, tr)
			}
		}
		// No grapheme cluster of a final line holds fragment and host text,
		// no zero-width fragment character is drawn on a cell not its own,
		// and the cells hit testing gives the fragment are its clusters'.
		for _, page := range fuzzGraphemePages {
			p := ttyGraphemePage{body: page.body, frags: []string{fuzzRootID(mathml)}, block: []bool{page.block}}
			if d, err := p.parseLimited(fuzzFragmentLimits); err == nil {
				if tr, err := d.TTYLayout(ctx, page.width); err == nil {
					checkTTYGraphemes(t, page.body, d, tr, "")
					checkTTYLinesFit(t, page.body, tr, page.width)
				}
			}
		}
	})
}

func checkTTYOutputFatal(f *testing.F, s string) int {
	if ttyLeak(s) {
		f.Fatalf("baseline output has unrecognised sequences: %q", s)
	}
	return strings.Count(s, "\x1b]8;")
}

func inSubtree(n, root *node) bool {
	for ; n != nil; n = n.parent {
		if n == root {
			return true
		}
	}
	return false
}

// checkFragmentSubtree asserts the allowlist on every node under placeholder ph.
func checkFragmentSubtree(t *testing.T, ph *node) {
	t.Helper()
	if len(ph.children) != 1 || ph.children[0].tag != "math" {
		t.Fatalf("placeholder children = %+v", ph.children)
	}
	walk(ph.children[0], func(n *node) {
		if n.fragment != "goal" {
			t.Fatalf("node %q/%q has fragment %q", n.tag, n.text, n.fragment)
		}
		if n.tag == "" {
			if !utf8.ValidString(n.text) {
				t.Fatalf("text %q is not valid UTF-8", n.text)
			}
			for _, r := range n.text {
				if fuzzForbiddenRune(r) {
					t.Fatalf("text %q holds U+%04X", n.text, r)
				}
			}
			if len(n.children) != 0 {
				t.Fatalf("text node has children")
			}
			return
		}
		if !n.mathNS || !strings.Contains(fragmentElements, " "+n.tag+" ") {
			t.Fatalf("element %q (mathNS %v) is not allowlisted", n.tag, n.mathNS)
		}
		for k, v := range n.attrs {
			if k == "class" || k == "style" || !strings.Contains(fragmentAttributes, " "+k+" ") {
				t.Fatalf("%q has attribute %q", n.tag, k)
			}
			if k == "id" && !strings.HasPrefix(v, "g1-") {
				t.Fatalf("%q has id %q without the prefix", n.tag, v)
			}
			if !utf8.ValidString(v) {
				t.Fatalf("attribute %s=%q is not valid UTF-8", k, v)
			}
			for _, r := range v {
				if fuzzForbiddenRune(r) {
					t.Fatalf("attribute %s=%q holds U+%04X", k, v, r)
				}
			}
		}
	})
}

// checkNoFragmentHitsOutside probes SourceAt on a coarse grid around the
// placeholder's box and fails if a point outside it resolves to a fragment id.
func checkNoFragmentHitsOutside(t *testing.T, r *Result) {
	t.Helper()
	var ph image.Rectangle
	for _, b := range r.Boxes {
		if b.Tag == fragmentTag {
			ph = b.Bounds
			break
		}
	}
	area := r.Bounds().Intersect(image.Rect(0, 0, 320, 480))
	for y := area.Min.Y; y < area.Max.Y; y += 8 {
		for x := area.Min.X; x < area.Max.X; x += 8 {
			p := image.Pt(x, y)
			if p.In(ph) {
				continue
			}
			if id, ok := r.SourceAt(p); ok && strings.HasPrefix(id, "g1-") {
				t.Fatalf("SourceAt(%v) = %q outside placeholder %v", p, id, ph)
			}
		}
	}
}
