package document

import (
	"context"
	"strings"
	"testing"
)

// Typeset extraction never names a host block or section after a fragment
// element: the formula's text joins the host block's text, but its ids do not
// become the block's SourceID or a section on it, whatever host block holds
// it, and an empty formula's id does not attach to the next host block.
func TestTypesetFragmentIDsNeverNameHostBlocks(t *testing.T) {
	ph := `<nthtml-fragment name="goal"></nthtml-fragment>`
	inline := `<math id="m"><mi id="term">x</mi></math>`
	cases := []struct {
		name, page, mathml, text string
	}{
		{"heading", `<h2>Equation ` + ph + `</h2>`, inline, "Equation x"},
		{"paragraph with id", `<p id="host">Equation ` + ph + `</p>`, inline, "Equation x"},
		{"formula only paragraph", `<p>` + ph + `</p>`, inline, "x"},
		{"list item", `<ul><li>item ` + ph + `</li></ul>`, inline, "item x"},
		{"table cell", `<table><tr><td>cell ` + ph + `</td></tr></table>`, inline, "cell x"},
		{"empty display formula", `<div>` + ph + `</div><p>next</p>`, `<math display="block" id="m"></math>`, "next"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, err := ParseWith(context.Background(), strings.NewReader(c.page), ParseOptions{Fragments: map[string]MathFragment{"goal": {MathML: c.mathml, IDPrefix: "one-"}}})
			if err != nil {
				t.Fatal(err)
			}
			for _, noImage := range []bool{false, true} {
				td, err := d.ExtractTypeset(context.Background(), Options{NoImage: noImage})
				if err != nil {
					t.Fatal(err)
				}
				var all strings.Builder
				for _, b := range td.Blocks {
					for _, sp := range b.Spans {
						all.WriteString(sp.Text)
					}
					if b.Kind == BlockImage {
						continue // the display formula's own block, made of the fragment alone
					}
					if strings.HasPrefix(b.SourceID, "one-") || strings.HasPrefix(b.SectionID, "one-") {
						t.Errorf("NoImage %v: host block %+v has SourceID %q, SectionID %q", noImage, b.Spans, b.SourceID, b.SectionID)
					}
				}
				for _, s := range td.Sections {
					if strings.HasPrefix(s.SourceID, "one-") || strings.HasPrefix(s.ParentID, "one-") {
						t.Errorf("NoImage %v: section %+v names a fragment element", noImage, s)
					}
				}
				if !strings.Contains(all.String(), c.text) {
					t.Errorf("NoImage %v: block text %q lacks %q", noImage, all.String(), c.text)
				}
				blocks, err := d.Blocks(context.Background(), Options{NoImage: noImage})
				if err != nil {
					t.Fatal(err)
				}
				for _, b := range blocks {
					if b.Kind != BlockImage && strings.HasPrefix(b.SourceID, "one-") {
						t.Errorf("NoImage %v: Document.Blocks block has SourceID %q", noImage, b.SourceID)
					}
				}
			}
		})
	}
	// A host id still names its block.
	d, err := ParseWith(context.Background(), strings.NewReader(`<p id="host">Equation `+ph+`</p>`), ParseOptions{Fragments: map[string]MathFragment{"goal": {MathML: inline, IDPrefix: "one-"}}})
	if err != nil {
		t.Fatal(err)
	}
	blocks, err := d.Blocks(context.Background(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(blocks) != 1 || blocks[0].SourceID != "host" {
		t.Fatalf("blocks = %+v, want one block with SourceID host", blocks)
	}
}

// A display formula is a block of its own, made of the fragment alone; it may
// carry the fragment's ids, as host-written MathML does.
func TestTypesetFragmentDisplayFormulaKeepsItsIDs(t *testing.T) {
	d, err := ParseWith(context.Background(), strings.NewReader(`<div id="host"><nthtml-fragment name="goal"></nthtml-fragment></div>`), ParseOptions{Fragments: map[string]MathFragment{"goal": {MathML: `<math display="block" id="m"><mi id="term">x</mi></math>`, IDPrefix: "one-"}}})
	if err != nil {
		t.Fatal(err)
	}
	blocks, err := d.Blocks(context.Background(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(blocks) != 1 || blocks[0].Kind != BlockImage || blocks[0].SourceID != "one-m" {
		t.Fatalf("blocks = %+v, want the formula's image block with SourceID one-m", blocks)
	}
}
