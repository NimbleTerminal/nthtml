package document

import (
	"context"
	"image"
	"regexp"
	"strings"
	"testing"
)

const ttyPlaceholder = `<nthtml-fragment name="goal"></nthtml-fragment>`

var (
	ttyInlineMath = `<math><mi id="e">x</mi><mo>+</mo><mfrac><mi>a</mi><mi>b</mi></mfrac><mo>=</mo><mn>12</mn></math>`
	ttyBlockMath  = `<math display="block"><mfrac><mi id="e">a</mi><mi>b</mi></mfrac></math>`
)

// ttyContexts are the places a placeholder can sit; %s is the placeholder.
var ttyContexts = map[string]string{
	"top":       `Before %s after`,
	"paragraph": `<p>Before %s after the formula, then more text to fill the line.</p><p>Next</p>`,
	"list":      `<ul><li>one %s two</li><li>three</li></ul>`,
	"table":     `<table><tr><td>cell %s end</td><td>other</td></tr></table>`,
	"div":       `<div>lead</div>%s<div>tail</div>`,
}

// ttyHostCSS is host CSS on the placeholder that must add no cells or lines.
var ttyHostCSS = []string{
	``,
	`nthtml-fragment{padding:8px 16px;border:2px solid;margin:10px}`,
	`nthtml-fragment{display:inline}`,
	`nthtml-fragment{display:block;width:40px;height:60px}`,
	`nthtml-fragment{display:inline-block;margin:0 100px;padding:30px}`,
	`nthtml-fragment{display:flex;border:5px solid}`,
	`nthtml-fragment{display:table-cell;padding:1em}`,
}

func ttyPair(t *testing.T, css, ctx, mathml string, width int) (with, direct *TTYResult) {
	t.Helper()
	style := ""
	if css != "" {
		style = "<style>" + css + "</style>"
	}
	frags := map[string]MathFragment{"goal": {MathML: mathml, IDPrefix: "g1-"}}
	d, err := parseWith(style+strings.ReplaceAll(ctx, "%s", ttyPlaceholder), frags, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	with, err = d.TTYLayout(context.Background(), width)
	if err != nil {
		t.Fatal(err)
	}
	prefixed := strings.ReplaceAll(mathml, `id="`, `id="g1-`)
	d, err = parseWith(strings.ReplaceAll(ctx, "%s", prefixed), nil, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	direct, err = d.TTYLayout(context.Background(), width)
	if err != nil {
		t.Fatal(err)
	}
	return with, direct
}

func TestFragmentTTYMatchesDirectMathML(t *testing.T) {
	for _, m := range []struct{ name, mathml string }{{"inline", ttyInlineMath}, {"block", ttyBlockMath}} {
		for ctxName, ctx := range ttyContexts {
			for ci, css := range ttyHostCSS {
				for _, width := range []int{20, 80} {
					with, direct := ttyPair(t, css, ctx, m.mathml, width)
					name := m.name + "/" + ctxName + "/css" + string(rune('0'+ci))
					if with.Text != direct.Text {
						t.Errorf("%s width %d: text differs\nwith fragment:\n%q\ndirect:\n%q", name, width, with.Text, direct.Text)
					}
					if with.ANSI() != direct.ANSI() {
						t.Errorf("%s width %d: ANSI differs\n%q\n%q", name, width, with.ANSI(), direct.ANSI())
					}
					if len(with.Spans) != len(direct.Spans) || len(with.Anchors) != len(direct.Anchors) {
						t.Errorf("%s width %d: spans/anchors differ", name, width)
					}
					for id, r := range direct.AnchorRects {
						if with.AnchorRects[id] != r {
							t.Errorf("%s width %d: anchor rect %q = %v, direct %v", name, width, id, with.AnchorRects[id], r)
						}
					}
				}
			}
		}
	}
}

func TestFragmentTTYSourcesRoundTrip(t *testing.T) {
	frags := map[string]MathFragment{
		"a": {MathML: `<math><mi id="e">alpha</mi></math>`, IDPrefix: "a-"},
		"b": {MathML: `<math><mi id="e">beta</mi></math>`, IDPrefix: "b-"},
	}
	page := `<p>x <nthtml-fragment name="a"></nthtml-fragment></p><p>y <nthtml-fragment name="b"></nthtml-fragment></p>`
	d, err := parseWith(page, frags, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	res, err := d.TTYLayout(context.Background(), 40)
	if err != nil {
		t.Fatal(err)
	}
	ra, ok := res.AnchorBounds("a-e")
	if !ok {
		t.Fatal("a-e has no TTY bounds")
	}
	rb, ok := res.AnchorBounds("b-e")
	if !ok {
		t.Fatal("b-e has no TTY bounds")
	}
	if ra == rb {
		t.Fatalf("a-e and b-e share bounds %v", ra)
	}
	for _, c := range []struct{ word, id string }{{"alpha", "a-e"}, {"beta", "b-e"}} {
		found := false
		for y, line := range strings.Split(res.Text, "\n") {
			if x := strings.Index(line, c.word); x >= 0 {
				found = true
				cell := image.Pt(len([]rune(line[:x])), y)
				if got, ok := res.SourceAt(cell); !ok || got != c.id {
					t.Errorf("SourceAt(%v) = %q, %v; want %q", cell, got, ok, c.id)
				}
			}
		}
		if !found {
			t.Fatalf("%q not in output %q", c.word, res.Text)
		}
	}
}

var ttyOSC = regexp.MustCompile("\x1b\\][^\x07]*\x07")

func TestFragmentTTYNoForgedEscapes(t *testing.T) {
	for _, mathml := range []string{
		`<math><mi id="e">plain</mi><mo>+</mo><mn>1</mn></math>`,
		"<math><mi id=\"e\">f\u2061</mi><mo>\u200f+</mo><mi>g\u200f</mi><mtext>text\u2061 \u200f</mtext></math>",
		"<math display=\"block\"><mfrac><mi id=\"e\">a</mi><mi>b\u2061</mi></mfrac></math>",
	} {
		with, direct := ttyPair(t, ``, `<p><a href="#g1-e">link</a> %s tail</p>`, mathml, 40)
		raw := with.ANSI()
		stripped := ttyOSC.ReplaceAllString(raw, "")
		stripped = regexp.MustCompile("\x1b\\[[0-9;]*m").ReplaceAllString(stripped, "")
		if strings.ContainsAny(stripped, "\x1b\x07") {
			t.Errorf("forged escape in %q", raw)
		}
		if got, want := strings.Count(raw, "\x1b")+strings.Count(raw, "\x07"), strings.Count(direct.ANSI(), "\x1b")+strings.Count(direct.ANSI(), "\x07"); got != want {
			t.Errorf("ESC/BEL count %d, host-written page %d", got, want)
		}
		if strings.ContainsAny(with.Text, "\x1b\x07") {
			t.Errorf("escape in Text %q", with.Text)
		}
	}
}

func TestFragmentTTYInlineWraps(t *testing.T) {
	long := `<math>` + strings.Repeat(`<mi>word</mi><mo>+</mo>`, 12) + `<mn>1</mn></math>`
	narrow, _ := ttyPair(t, ``, `<p>Start %s end</p>`, long, 20)
	wide, _ := ttyPair(t, ``, `<p>Start %s end</p>`, long, 80)
	nl, wl := strings.Count(narrow.Text, "\n")+1, strings.Count(wide.Text, "\n")+1
	if nl <= wl {
		t.Fatalf("width 20 gave %d lines, width 80 gave %d:\n%s\n---\n%s", nl, wl, narrow.Text, wide.Text)
	}
}
