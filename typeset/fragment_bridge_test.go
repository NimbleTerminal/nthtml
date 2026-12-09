package typeset

import (
	"context"
	"strings"
	"testing"

	"nimbleterminal.dev/ntfonts"
	"nimbleterminal.dev/nttypeset"

	"nimbleterminal.dev/nthtml/document"
)

// RenderResult's text boxes must keep a formula's text apart from the host
// text of its block, marked with Box.Fragment, as Document.Blocks does.
func TestRenderResultKeepsFragmentTextApartFromHostText(t *testing.T) {
	ctx := context.Background()
	eng, err := nttypeset.NewEngine(nttypeset.WithFonts(ntfonts.Embedded))
	if err != nil {
		t.Fatal(err)
	}
	frags := map[string]document.MathFragment{"f": {MathML: `<math><mtext>kg</mtext></math>`, IDPrefix: "f-"}}
	for _, tc := range []struct{ name, page, host string }{
		{"heading", `<h2 id="heading">Unit <nthtml-fragment name="f"></h2>`, "Unit"},
		{"paragraph", `<p id="heading">Unit <nthtml-fragment name="f"> each</p>`, "Unit each"},
		{"table cell", `<table><tr><td>Unit <nthtml-fragment name="f"></td><td>other</td></tr></table>`, "Unit other"},
		{"formula only", `<p id="heading"><nthtml-fragment name="f"></p>`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := document.ParseWith(ctx, strings.NewReader(tc.page), document.ParseOptions{Fragments: frags})
			if err != nil {
				t.Fatal(err)
			}
			res, _, _, err := RenderResult(ctx, eng, doc, 400, Options{})
			if err != nil {
				t.Fatal(err)
			}
			var host, frag []string
			for _, b := range res.Boxes {
				if b.Tag != "text" {
					continue
				}
				if b.Fragment != "" {
					if b.Fragment != "f" || b.SourceID != "" {
						t.Fatalf("fragment box = %+v", b)
					}
					frag = append(frag, b.Text)
					continue
				}
				if strings.Contains(b.Text, "kg") {
					t.Fatalf("host box %q (SourceID %q) carries fragment text", b.Text, b.SourceID)
				}
				host = append(host, strings.TrimSpace(b.Text))
			}
			if got := strings.Join(strings.Fields(strings.Join(host, " ")), " "); got != tc.host {
				t.Fatalf("host text = %q, want %q", got, tc.host)
			}
			if got := strings.Join(frag, ""); got != "kg" {
				t.Fatalf("fragment text = %q, want kg", got)
			}
		})
	}
}

// A document without fragments gets the same single text box per block.
func TestRenderResultTextBoxesUnchangedWithoutFragments(t *testing.T) {
	ctx := context.Background()
	eng, err := nttypeset.NewEngine(nttypeset.WithFonts(ntfonts.Embedded))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := document.Parse(ctx, strings.NewReader(`<h2 id="h">Unit <b>kg</b></h2><p>tail</p>`), document.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	res, _, _, err := RenderResult(ctx, eng, doc, 400, Options{})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, b := range res.Boxes {
		if b.Tag == "text" {
			got = append(got, b.TextPrefix+b.Text+"|"+b.SourceID)
		}
	}
	if strings.Join(got, ";") != "\nUnit kg|h;\ntail|" {
		t.Fatalf("text boxes = %q", got)
	}
}
