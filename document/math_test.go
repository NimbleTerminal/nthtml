package document

import (
	"context"
	"strings"
	"testing"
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
