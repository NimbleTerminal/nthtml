package typeset

import (
	"context"
	"strings"
	"testing"

	"nimbleterminal.dev/nthtml/document"
)

// fragmentHostContexts are host blocks a placeholder sits in, with the text
// the block shows around formula text f.
var fragmentHostContexts = []struct {
	name, page, text string
}{
	{"heading", `<h2>Equation {f}</h2>`, "Equation {f}"},
	{"heading with id", `<h2 id="host">Equation {f}</h2>`, "Equation {f}"},
	{"paragraph", `<p>Equation {f} holds</p>`, "Equation {f} holds"},
	{"paragraph with id", `<p id="host">Equation {f}</p>`, "Equation {f}"},
	{"formula only paragraph", `<p>{f}</p>`, "{f}"},
	{"formula first", `<p>{f} is the term</p>`, "{f} is the term"},
	{"list item", `<ul><li>item {f}</li></ul>`, "item {f}"},
	{"table cell", `<table><tr><td>cell {f}</td><td>other</td></tr></table>`, "cell {f}"},
	{"link", `<p><a href="#x">see {f}</a></p>`, "see {f}"},
}

// fragmentHostContextsWithCSS is fragmentHostContexts as written and under
// host CSS that lays the formula out as inline or block HTML.
func fragmentHostContextsWithCSS() []struct{ name, page, text string } {
	var out []struct{ name, page, text string }
	for _, css := range []string{"", "math{display:inline} math *{display:inline}", "math{display:inline} math *{display:block}", "math{display:block} math *{display:inline-block}"} {
		for _, c := range fragmentHostContexts {
			if css != "" {
				c.name += " with " + css
				c.page = "<style>" + css + "</style>" + c.page
			}
			out = append(out, c)
		}
	}
	return out
}

// Neither typeset export names a host block after a fragment element: in
// Document.Blocks and in FromResult, the formula's text joins the host
// block's text, but a fragment's id never becomes the SourceID of a block
// holding host text or of a host element's block, whichever host block holds
// it and whichever comes first.
func TestFragmentIDsNeverNameHostBlocksInEitherExport(t *testing.T) {
	ctx := context.Background()
	ph := `<nthtml-fragment name="goal"></nthtml-fragment>`
	for _, f := range []struct{ mathml, text string }{
		{`<math id="m"><mtext id="t">字</mtext></math>`, "字"},
		{`<math id="m"><mi id="a">字</mi><mo>+</mo><mtext id="t">文字</mtext></math>`, "文字"},
	} {
		for _, c := range fragmentHostContextsWithCSS() {
			label := c.name + " " + f.mathml
			d, err := document.ParseWith(ctx, strings.NewReader(strings.ReplaceAll(c.page, "{f}", ph)), document.ParseOptions{
				Fragments: map[string]document.MathFragment{"goal": {MathML: f.mathml, IDPrefix: "one-"}},
			})
			if err != nil {
				t.Fatal(err)
			}
			blocks, err := d.Blocks(ctx, document.Options{Width: 600})
			if err != nil {
				t.Fatal(err)
			}
			for _, b := range blocks {
				if b.Kind != document.BlockImage && strings.HasPrefix(b.SourceID, "one-") {
					t.Errorf("%s: Document.Blocks block %+v has SourceID %q", label, b.Spans, b.SourceID)
				}
			}
			r, err := d.Render(ctx, document.Options{Width: 600})
			if err != nil {
				t.Fatal(err)
			}
			var all strings.Builder
			for _, b := range FromResult(r).Blocks {
				var text strings.Builder
				for _, sp := range b.Spans {
					text.WriteString(sp.Text)
				}
				all.WriteString(text.String())
				if strings.HasPrefix(b.SourceID, "one-") {
					t.Errorf("%s: FromResult block %q has SourceID %q", label, text.String(), b.SourceID)
				}
			}
			if !strings.Contains(all.String(), f.text) {
				t.Errorf("%s: FromResult text %q lacks the formula's %q", label, all.String(), f.text)
			}
		}
	}
}

// A host element's own id is the host's: a block whose element is a host
// element with an id keeps that id in both exports, even when all its text is
// a formula's; only fragment ids are never promoted.
func TestHostIDNamesItsFormulaOnlyBlockInEitherExport(t *testing.T) {
	ctx := context.Background()
	ph := `<nthtml-fragment name="goal"></nthtml-fragment>`
	for _, css := range []string{"", "math{display:inline} math *{display:inline}"} {
		for _, page := range []string{`<p id="pp">{f}</p>`, `<h2 id="pp">{f}</h2>`, `<p id="pp">{f} host</p>`, `<div id="pp"><p>{f}</p></div>`} {
			for _, mathml := range []string{`<math><mtext id="t">字</mtext></math>`, `<math><mtext>字</mtext></math>`} {
				label := page + " " + css + " " + mathml
				d, err := document.ParseWith(ctx, strings.NewReader("<style>"+css+"</style>"+strings.ReplaceAll(page, "{f}", ph)), document.ParseOptions{
					Fragments: map[string]document.MathFragment{"goal": {MathML: mathml, IDPrefix: "one-"}},
				})
				if err != nil {
					t.Fatal(err)
				}
				blocks, err := d.Blocks(ctx, document.Options{Width: 600})
				if err != nil {
					t.Fatal(err)
				}
				if len(blocks) != 1 || blocks[0].SourceID != "pp" && blocks[0].SectionID != "pp" {
					t.Errorf("%s: Document.Blocks %+v, want one block of pp", label, blocks)
				}
				r, err := d.Render(ctx, document.Options{Width: 600})
				if err != nil {
					t.Fatal(err)
				}
				tb := FromResult(r).Blocks
				if len(tb) != 1 || tb[0].SourceID != "pp" {
					t.Errorf("%s: FromResult %+v, want one block with SourceID pp", label, tb)
				}
			}
		}
	}
}

// matrixCSS is the display matrix of the document tests: every display value
// on math and math *, with and without generated content on fragment
// elements and on the placeholder.
func matrixCSS() []string {
	displays := []string{"", "inline", "block", "inline-block", "flex", "inline-flex", "grid", "contents", "table", "list-item"}
	pseudos := []string{
		"",
		`math::before{content:"bef"} math *::before{content:"bef"} math *::after{content:"aft"}`,
		`mi::before{content:"bef"} mtext::after{content:"aft"} mi::marker{content:"m"} nthtml-fragment::before{content:"ph"}`,
	}
	var out []string
	for _, outer := range displays {
		for _, inner := range displays {
			for _, pseudo := range pseudos {
				css := pseudo
				if outer != "" {
					css += "math{display:" + outer + "}"
				}
				if inner != "" {
					css += "math *{display:" + inner + "}"
				}
				out = append(out, css)
			}
		}
	}
	return out
}

// FromResult never puts a fragment element's id on a block, for any cell of
// the display matrix, generated content on fragment elements included, and a
// formula-only block whose element is a host element with an id keeps it.
func TestFromResultNeverNamesABlockAfterAFragmentUnderAnyDisplay(t *testing.T) {
	ctx := context.Background()
	ph := `<nthtml-fragment name="goal"></nthtml-fragment>`
	pages := []string{`<h2>{f} tail</h2>`, `<h2>Equation {f}</h2>`, `<p id="pp">{f}</p>`, `<ul><li>item {f}</li></ul>`, `<table><tr><td>{f}</td><td>x</td></tr></table>`}
	mathml := `<math id="m"><mi id="t">Q</mi><mtext id="u">字</mtext></math>`
	for _, page := range pages {
		for _, css := range matrixCSS() {
			d, err := document.ParseWith(ctx, strings.NewReader("<style>"+css+"</style>"+strings.ReplaceAll(page, "{f}", ph)), document.ParseOptions{
				Fragments: map[string]document.MathFragment{"goal": {MathML: mathml, IDPrefix: "goal-"}},
			})
			if err != nil {
				t.Fatal(err)
			}
			r, err := d.Render(ctx, document.Options{Width: 600})
			if err != nil {
				t.Fatal(err)
			}
			for _, b := range FromResult(r).Blocks {
				if strings.HasPrefix(b.SourceID, "goal-") {
					var text strings.Builder
					for _, sp := range b.Spans {
						text.WriteString(sp.Text)
					}
					t.Errorf("%s with %q: FromResult block %q has SourceID %q", page, css, text.String(), b.SourceID)
				} else if page == `<p id="pp">{f}</p>` && b.SourceID != "pp" {
					t.Errorf("%s with %q: FromResult block has SourceID %q, want pp", page, css, b.SourceID)
				}
			}
		}
	}
}
