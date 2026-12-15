package document

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestMathMLDOMForeignContentAndAttributes(t *testing.T) {
	src := `<!doctype html>
<html><body>
<math intent="power($x,2)" data-custom="keep-me">
  <msup arg="base">
    <mi intent=":variable" custom-attr="v">x</mi>
    <mn>2</mn>
  </msup>
  <mtext><span id="phrasing">in mtext</span></mtext>
  <semantics>
    <mi>a</mi>
    <annotation-xml encoding="text/html"><div id="in-ann">html child</div></annotation-xml>
  </semantics>
  <mrow><mi>before</mi><p id="breakout">outside math</p></mrow>
</math>
</body></html>`
	doc, err := Parse(context.Background(), strings.NewReader(src), DefaultLimits)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	var findByTag func(*node, string) *node
	findByTag = func(n *node, tag string) *node {
		if n.tag == tag {
			return n
		}
		for _, c := range n.children {
			if got := findByTag(c, tag); got != nil {
				return got
			}
		}
		return nil
	}
	var findByID func(*node, string) *node
	findByID = func(n *node, id string) *node {
		if n.attrs["id"] == id {
			return n
		}
		for _, c := range n.children {
			if got := findByID(c, id); got != nil {
				return got
			}
		}
		return nil
	}

	mathNode := findByTag(doc.root, "math")
	if mathNode == nil || !mathNode.mathNS {
		t.Fatalf("expected <math> in MathML namespace, got %+v", mathNode)
	}
	if got := mathNode.attrs["intent"]; got != "power($x,2)" {
		t.Fatalf("math intent = %q, want %q", got, "power($x,2)")
	}
	if got := mathNode.attrs["data-custom"]; got != "keep-me" {
		t.Fatalf("math data-custom = %q, want %q", got, "keep-me")
	}

	msup := findByTag(mathNode, "msup")
	if msup == nil || !msup.mathNS || msup.attrs["arg"] != "base" {
		t.Fatalf("expected msup with arg=base, got %+v", msup)
	}
	mi := findByTag(msup, "mi")
	if mi == nil || mi.attrs["intent"] != ":variable" || mi.attrs["custom-attr"] != "v" {
		t.Fatalf("expected mi attributes preserved, got %+v", mi)
	}

	phrasing := findByID(doc.root, "phrasing")
	if phrasing == nil || phrasing.mathNS {
		t.Fatalf("expected <span> inside <mtext> to be HTML namespace, got %+v", phrasing)
	}
	inAnn := findByID(doc.root, "in-ann")
	if inAnn == nil || inAnn.mathNS {
		t.Fatalf("expected <div> inside annotation-xml[encoding=text/html] to be HTML namespace, got %+v", inAnn)
	}
	breakout := findByID(doc.root, "breakout")
	if breakout == nil || breakout.mathNS {
		t.Fatalf("expected <p> inside <mrow> to break out to HTML, got %+v", breakout)
	}
	for p := breakout.parent; p != nil; p = p.parent {
		if p == mathNode {
			t.Fatalf("expected breakout <p> to be closed out of <math>, but <math> is still an ancestor")
		}
	}
}

func TestMathMLSupportsAndTTY(t *testing.T) {
	cases := []struct {
		cond string
		want bool
	}{
		{"(display: math)", true},
		{"(display: block math)", true},
		{"(display: inline math)", true},
		{"(math-style: normal)", true},
		{"(math-style: compact)", true},
		{"(math-shift: normal)", true},
		{"(math-shift: compact)", true},
		{"(math-depth: 0)", true},
		{"(math-depth: auto-add)", true},
		{"(math-depth: add(-2))", true},
		{"(font-size: math)", true},
		{"(text-transform: math-auto)", true},
		{"(math-style: invalid)", false},
		{"(math-depth: add(1.5))", false},
	}
	for _, tc := range cases {
		if got := Supports(tc.cond); got != tc.want {
			t.Errorf("Supports(%q) = %v, want %v", tc.cond, got, tc.want)
		}
	}

	htmlSrc := `<p>Inline <math><semantics><mrow><mi>x</mi><mo>+</mo><mn>1</mn></mrow><annotation>ignored</annotation></semantics></math> end.</p>`
	doc, err := Parse(context.Background(), strings.NewReader(htmlSrc), DefaultLimits)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	ttyText, err := doc.TTY(context.Background(), 60)
	if err != nil {
		t.Fatalf("TTY: %v", err)
	}
	if strings.Contains(ttyText, "ignored") {
		t.Fatalf("expected secondary <semantics> child hidden in TTY, got %q", ttyText)
	}
	if !strings.Contains(ttyText, "1") {
		t.Fatalf("expected primary <semantics> content in TTY, got %q", ttyText)
	}
}

func TestMathMLOperatorDictionaryMatchesWPT(t *testing.T) {
	raw, err := os.ReadFile("../internal/conformance/testdata/wpt/mathml/support/operator-dictionary.json")
	if err != nil {
		t.Fatalf("ReadFile operator-dictionary.json: %v", err)
	}
	var parsed struct {
		Dictionary map[string]struct {
			LSpace        *float64 `json:"lspace"`
			RSpace        *float64 `json:"rspace"`
			Stretchy      bool     `json:"stretchy"`
			Symmetric     bool     `json:"symmetric"`
			LargeOp       bool     `json:"largeop"`
			MovableLimits bool     `json:"movablelimits"`
			Horizontal    bool     `json:"horizontal"`
		} `json:"dictionary"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if len(parsed.Dictionary) < 900 {
		t.Fatalf("unexpectedly small WPT dictionary: %d entries", len(parsed.Dictionary))
	}
	for key, want := range parsed.Dictionary {
		idx := strings.LastIndexByte(key, ' ')
		if idx < 0 {
			t.Fatalf("malformed key %q", key)
		}
		opStr, form := key[:idx], key[idx+1:]
		if form != "infix" && form != "prefix" && form != "postfix" {
			// Skip legacy "suffix" placeholder on U+00A0 in WPT JSON.
			continue
		}
		if want.LSpace == nil || want.RSpace == nil {
			continue
		}
		cat := lookupOperatorCategory(opStr, form)
		spec := mathOpCategorySpecs[cat]
		gotL := spec.lspaceEM * 18.0
		gotR := spec.rspaceEM * 18.0
		if key == "/ infix" {
			// Current MathML Core Appendix B.1 places U+002F SOLIDUS (infix) in Category K (0, 0),
			// updated from Category B (4, 4) in the older WPT operator-dictionary.json snapshot.
			if cat != opCatK || gotL != 0 || gotR != 0 {
				t.Errorf("%q (%s): got cat=%d (%v, %v), want opCatK (0, 0)", opStr, form, cat, gotL, gotR)
			}
			continue
		}
		if math.Abs(gotL-*want.LSpace) > 1e-6 || math.Abs(gotR-*want.RSpace) > 1e-6 {
			t.Errorf("%q (%s): lspace/rspace = (%v, %v)/18em, want (%v, %v)/18em (cat=%d)", opStr, form, gotL, gotR, *want.LSpace, *want.RSpace, cat)
		}
		if spec.stretchy != want.Stretchy || spec.symmetric != want.Symmetric || spec.largeop != want.LargeOp || spec.movablelimits != want.MovableLimits {
			t.Errorf("%q (%s): flags=(str=%v sym=%v lg=%v mov=%v), want (str=%v sym=%v lg=%v mov=%v)",
				opStr, form,
				spec.stretchy, spec.symmetric, spec.largeop, spec.movablelimits,
				want.Stretchy, want.Symmetric, want.LargeOp, want.MovableLimits)
		}
		r, rw := utf8.DecodeRuneInString(opStr)
		if rw == len(opStr) {
			if gotH := hasInlineStretchAxis(r); gotH != want.Horizontal {
				t.Errorf("%q (U+%04X): hasInlineStretchAxis = %v, want %v", opStr, r, gotH, want.Horizontal)
			}
		}
	}
}

func TestMathMLBOMAndInvisibleOperators(t *testing.T) {
	src := "\xef\xbb\xbf<!doctype html><html><body><math><mo id=\"inv\" style=\"background:red\">&#x2061;</mo></math></body></html>"
	d, err := Parse(context.Background(), strings.NewReader(src), Limits{})
	if err != nil {
		t.Fatal(err)
	}
	r, err := d.Render(context.Background(), Options{Width: 200, ViewportHeight: 100})
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range r.Boxes {
		if b.Anchor == "inv" && (b.Bounds.Dx() != 0 || b.Bounds.Dy() != 0) {
			t.Fatalf("expected 0x0 invisible operator box, got %v", b.Bounds)
		}
		if b.Tag == "math" && b.Bounds.Min.Y > 12 {
			t.Fatalf("expected leading UTF-8 BOM to be stripped without extra line, got math bounds %v", b.Bounds)
		}
	}
}

func TestEmbeddedDefaultMathFontAndTTY(t *testing.T) {
	parsed, mf, err := loadEmbeddedMathFont()
	if err != nil {
		t.Fatalf("loadEmbeddedMathFont: %v", err)
	}
	if parsed == nil || mf == nil || !mf.hasMath || !mf.hasMathConstants || !mf.hasMathVariants {
		t.Fatalf("expected embedded STIX Two Math with full OpenType MATH table, got parsed=%v mf=%+v", parsed != nil, mf)
	}

	quadratic := `<!doctype html><html><body><math display="block"><mrow><mi>x</mi><mo>=</mo><mo stretchy="true">(</mo><mfrac><mrow><mo>&#x2212;</mo><mi>b</mi><mo>&#x00B1;</mo><msqrt><mrow><msup><mi>b</mi><mn>2</mn></msup><mo>&#x2212;</mo><mn>4</mn><mi>a</mi><mi>c</mi></mrow></msqrt></mrow><mrow><mn>2</mn><mi>a</mi></mrow></mfrac><mo stretchy="true">)</mo></mrow></math></body></html>`
	d, err := Parse(context.Background(), strings.NewReader(quadratic), Limits{})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	r, err := d.Render(context.Background(), Options{Width: 400, ViewportHeight: 200})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if r.MissingGlyphs != 0 {
		t.Fatalf("expected 0 missing glyphs with embedded STIX Two Math, got %d", r.MissingGlyphs)
	}
	var openParenH, fracH int
	for _, b := range r.Boxes {
		if b.Tag == "mo" && openParenH == 0 {
			// skip '=' and grab '('
		}
		if b.Tag == "mfrac" {
			fracH = b.Bounds.Dy()
		}
		if b.Tag == "mo" && b.Bounds.Dy() > openParenH {
			openParenH = b.Bounds.Dy()
		}
	}
	if fracH < 24 || openParenH < fracH-2 {
		t.Fatalf("expected stretchy parenthesis (%dpx) to span fraction (%dpx) using STIX Two Math MathVariants", openParenH, fracH)
	}

	ttyOut, err := d.TTY(context.Background(), 80)
	if err != nil {
		t.Fatalf("TTY: %v", err)
	}
	if !strings.Contains(ttyOut, "4") || !strings.Contains(ttyOut, "2") {
		t.Fatalf("expected TTY text extraction to include math token text, got %q", ttyOut)
	}
}

func TestHorizontalStretchyAccentAliasingAndAssembly(t *testing.T) {
	ctx := context.Background()
	src := `<!doctype html><html><body style="font-size:20px">
		<math><mover accent="true"><mrow><mi>a</mi><mi>b</mi><mi>c</mi><mi>d</mi></mrow><mo stretchy="true">&#x02C6;</mo></mover></math>
		<math><mover><mrow><mi>z</mi><mo>+</mo><mi>w</mi></mrow><mo stretchy="true">&#x203E;</mo></mover></math>
	</body></html>`
	d, err := Parse(ctx, strings.NewReader(src), Limits{})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	res, err := d.Render(ctx, Options{Width: 400})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	var moBoxes []Box
	for _, bx := range res.Boxes {
		if bx.Tag == "mo" {
			moBoxes = append(moBoxes, bx)
		}
	}
	// moBoxes: [0] wide circumflex (ˆ), [1] '+', [2] overline assembly (‾)
	if len(moBoxes) != 3 {
		t.Fatalf("expected 3 <mo> boxes, got %d", len(moBoxes))
	}
	if moBoxes[0].Bounds.Dx() < 24 {
		t.Errorf("expected aliased spacing circumflex to stretch horizontally >= 24px, got %dpx", moBoxes[0].Bounds.Dx())
	}
	if moBoxes[2].Bounds.Dx() < 30 {
		t.Errorf("expected U+203E overline assembly to stretch horizontally >= 30px, got %dpx", moBoxes[2].Bounds.Dx())
	}
	if moBoxes[2].Bounds.Dy() > 6 {
		t.Errorf("expected horizontal overline assembly ink box height <= 6px (preserving negative ink descent), got %dpx", moBoxes[2].Bounds.Dy())
	}
}

// A math element whose UA style depends on its position among its siblings
// (in mmultiscripts, semantics, msub, mfrac and the like) finds that position
// in constant time: a wide element costs time linear in its children, in
// pixel and TTY layout alike.
func TestMathWideScriptedElementsStyleInLinearTime(t *testing.T) {
	const n = 9900
	half := strings.Repeat(`<mrow></mrow>`, n/2)
	cases := map[string]string{
		"mmultiscripts": `<math><mmultiscripts><mi>B</mi>` + half + `<mprescripts/>` + half + `</mmultiscripts></math>`,
		"semantics":     `<math><semantics><mi>B</mi>` + half + half + `</semantics></math>`,
		"msub":          `<math><msub><mi>B</mi>` + half + half + `</msub></math>`,
		"mfrac":         `<math><mfrac><mi>B</mi>` + half + half + `</mfrac></math>`,
	}
	bound := 300 * time.Millisecond * timingSlowdown()
	for name, page := range cases {
		t.Run(name, func(t *testing.T) {
			d, err := Parse(context.Background(), strings.NewReader(page), Limits{})
			if err != nil {
				t.Fatal(err)
			}
			start := time.Now()
			if _, err := d.TTYLayout(context.Background(), 80); err != nil {
				t.Fatal(err)
			}
			if elapsed := time.Since(start); elapsed > bound {
				t.Errorf("TTY layout took %v (bound %v)", elapsed, bound)
			}
			start = time.Now()
			if _, err := d.Render(context.Background(), Options{Width: 400}); err != nil {
				t.Fatal(err)
			}
			if elapsed := time.Since(start); elapsed > bound {
				t.Errorf("render took %v (bound %v)", elapsed, bound)
			}
		})
	}
}
