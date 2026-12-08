package document

import (
	"context"
	"fmt"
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

// Box.Fragment names the fragment on every box of its content, inline and
// display, text and glyphs alike, and on no host box: not the placeholder's
// own, not host ::before and ::after content on it, not text beside it.
func TestBoxFragmentNamesFragmentContentOnly(t *testing.T) {
	for _, display := range []string{"", "block"} {
		page := `<style>nthtml-fragment::before{content:"BEFORE"}nthtml-fragment::after{content:"AFTER"}</style><p id="p">host <nthtml-fragment name="goal"></nthtml-fragment> tail</p>`
		d, err := ParseWith(context.Background(), strings.NewReader(page), ParseOptions{Fragments: map[string]MathFragment{"goal": {MathML: `<math><mtext id="t">字</mtext><mi>x</mi><mfrac><mn>1</mn><mn>2</mn></mfrac></math>`, IDPrefix: "one-", Display: display}}})
		if err != nil {
			t.Fatal(err)
		}
		r, err := d.Render(context.Background(), Options{Width: 600})
		if err != nil {
			t.Fatal(err)
		}
		inside := map[string]bool{}
		for _, b := range r.Boxes {
			host := b.Tag == "nthtml-fragment" || strings.Contains(b.Text, "BEFORE") || strings.Contains(b.Text, "AFTER") || strings.Contains(b.Text, "host") || strings.Contains(b.Text, "tail") || b.Tag == "p"
			switch {
			case host && b.Fragment != "":
				t.Errorf("display %q: host box %s %q has Fragment %q", display, b.Tag, b.Text, b.Fragment)
			case b.strictClip && !host && b.Fragment != "goal":
				t.Errorf("display %q: fragment box %s %q has Fragment %q", display, b.Tag, b.Text, b.Fragment)
			}
			if b.Fragment == "goal" {
				inside[b.Tag] = true
			}
		}
		for _, tag := range []string{"math", "text", "glyph", "mfrac"} {
			if !inside[tag] {
				t.Errorf("display %q: no %s box named goal: %v", display, tag, inside)
			}
		}
	}
}

// Typeset extraction keeps a fragment's text in the host block it sits in,
// but every span of it says so: Span.Fragment names the fragment on the
// formula's spans and on no host span, in headings, paragraphs, list items,
// table cells and links, inline and as a display formula, and host and
// fragment text are never merged into one span.
func TestTypesetSpansNameTheirFragment(t *testing.T) {
	ph := `<nthtml-fragment name="goal"></nthtml-fragment>`
	for _, c := range []struct {
		name, page, mathml string
		host, frag         []string // texts of host spans, formula texts
	}{
		{"review", `<h2 id="h">Equation ` + ph + `</h2>`, `<math><mi id="t">x</mi></math>`, []string{"Equation"}, []string{"x"}},
		{"heading", `<h2>Equation ` + ph + ` holds</h2>`, `<math><mi>x</mi><mo>+</mo><mn>1</mn></math>`, []string{"Equation", "holds"}, []string{"x"}},
		{"bold host", `<p><b>Bold ` + ph + ` text</b></p>`, `<math><mi>y</mi></math>`, []string{"Bold", "text"}, []string{"y"}},
		{"list item", `<ul><li>item ` + ph + `</li></ul>`, `<math><mi>z</mi></math>`, []string{"item"}, []string{"z"}},
		{"table cell", `<table><tr><td>cell ` + ph + `</td><td>other</td></tr></table>`, `<math><mi>w</mi></math>`, []string{"cell", "other"}, []string{"w"}},
		{"link", `<p><a href="#x">see ` + ph + `</a></p>`, `<math><mi>v</mi></math>`, []string{"see"}, []string{"v"}},
		{"display", `<p>before</p>` + ph + `<p>after</p>`, `<math display="block"><mi>u</mi></math>`, []string{"before", "after"}, []string{"u"}},
		{"upright text", `<p>plain ` + ph + ` prose</p>`, `<math><mtext>WORD</mtext></math>`, []string{"plain", "prose"}, []string{"WORD"}},
	} {
		for _, noImage := range []bool{false, true} {
			d, err := ParseWith(context.Background(), strings.NewReader(c.page), ParseOptions{Fragments: map[string]MathFragment{"goal": {MathML: c.mathml, IDPrefix: "one-"}}})
			if err != nil {
				t.Fatal(err)
			}
			blocks, err := d.Blocks(context.Background(), Options{NoImage: noImage})
			if err != nil {
				t.Fatal(err)
			}
			var spans []Span
			for _, b := range blocks {
				spans = append(spans, b.Spans...)
				for _, row := range b.Rows {
					for _, cell := range row {
						spans = append(spans, cell...)
					}
				}
			}
			label := fmt.Sprintf("%s NoImage %v", c.name, noImage)
			seen := map[string]bool{}
			for _, sp := range spans {
				for _, h := range c.host {
					if strings.Contains(sp.Text, h) {
						seen[h] = true
						if sp.Fragment != "" {
							t.Errorf("%s: span %q holding host text %q has Fragment %q", label, sp.Text, h, sp.Fragment)
						}
					}
				}
				for _, f := range c.frag {
					if strings.Contains(sp.Text, f) {
						seen[f] = true
						if sp.Fragment != "goal" {
							t.Errorf("%s: span %q holding formula text %q has Fragment %q", label, sp.Text, f, sp.Fragment)
						}
					}
				}
			}
			for _, want := range append(append([]string{}, c.host...), c.frag...) {
				if !seen[want] {
					t.Errorf("%s: no span holds %q: %+v", label, want, spans)
				}
			}
			if c.name == "review" && (len(blocks) != 1 || blocks[0].SourceID != "h") {
				t.Errorf("%s: blocks %+v, want the heading named h", label, blocks)
			}
		}
	}
}

// fragmentBoxContexts are the host blocks of the typeset taint tests.
var fragmentBoxContexts = []string{
	`<h2>Equation {f}</h2>`,
	`<h2 id="host">Equation {f}</h2>`,
	`<p>Equation {f} holds</p>`,
	`<p>{f}</p>`,
	`<p>{f} is the term</p>`,
	`<ul><li>item {f}</li></ul>`,
	`<table><tr><td>cell {f}</td><td>other</td></tr></table>`,
	`<p><a href="#x">see {f}</a></p>`,
	`<div>{f}</div>`,
}

// fragmentMatrixCSS is the host CSS of the display matrix: every display
// value on math and on math *, each with no generated content, with
// ::before, ::after and ::marker content on math, math * and specific
// fragment tags (text "PSF"), and with ::before content on the placeholder
// (text "PHB", the host's).
func fragmentMatrixCSS() []string {
	displays := []string{"", "inline", "block", "inline-block", "flex", "inline-flex", "grid", "contents", "table", "list-item"}
	pseudos := []string{
		"",
		`math::before{content:"PSF"} math *::before{content:"PSF"} math *::after{content:"PSF"}`,
		`mi::before{content:"PSF"} mtext::after{content:"PSF"} mfrac::before{content:"PSF"} mi::marker{content:"PSF"} nthtml-fragment::before{content:"PHB"}`,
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

// Box.Fragment is set from the node a box comes from, whatever host CSS makes
// of the formula's layout: under every display value on math and math *, in
// every host context, a box of fragment content (its text, its glyphs, an
// element's own box and its anchor, generated content on a fragment element,
// anonymous boxes) names the fragment, and a host box does not. No box
// carries a fragment element's id as its SourceID without naming the
// fragment.
func TestBoxFragmentFollowsTheNodeUnderAnyDisplay(t *testing.T) {
	mathml := `<math id="m"><mrow id="r"><mtext id="t">字</mtext><mi id="i">文</mi></mrow><mfrac><mn id="n">1</mn><mn>2</mn></mfrac></math>`
	markers := map[string]int{}
	defer func() {
		if len(markers) == 0 {
			t.Errorf("no marker box checked")
		}
	}()
	for _, page := range fragmentBoxContexts {
		for _, css := range fragmentMatrixCSS() {
			src := `<style>` + css + `</style>` + strings.ReplaceAll(page, "{f}", `<nthtml-fragment name="goal"></nthtml-fragment>`)
			d, err := ParseWith(context.Background(), strings.NewReader(src), ParseOptions{Fragments: map[string]MathFragment{"goal": {MathML: mathml, IDPrefix: "one-"}}})
			if err != nil {
				t.Fatal(err)
			}
			r, err := d.Render(context.Background(), Options{Width: 600})
			if err != nil {
				t.Fatal(err)
			}
			byID := map[int]*node{}
			walk(d.root, func(n *node) { byID[n.id] = n })
			label := fmt.Sprintf("%s with %q", page, css)
			for _, b := range r.Boxes {
				if strings.HasPrefix(b.SourceID, "one-") && b.Fragment != "goal" {
					t.Errorf("%s: box %s %q has the fragment's SourceID %q but Fragment %q", label, b.Tag, b.Text, b.SourceID, b.Fragment)
				}
				want, known := "", true
				switch {
				case strings.Contains(b.Text, "PHB"):
					want = ""
				case strings.ContainsAny(b.Text, "字文12") || strings.Contains(b.Text, "PSF"):
					want = "goal"
				case b.Tag == "marker":
					// Layout makes a marker box only for an li of a ul or ol,
					// host elements: a fragment holds MathML alone, and
					// display: list-item on it adds no marker (nor does
					// ::marker, a selector nthtml does not support, so the
					// matrix's ::marker rules are ignored). Every marker box
					// is the host's.
					markers[b.Text]++
					want = ""
				case b.Text != "":
					want = ""
				case strings.HasPrefix(b.Anchor, "one-"):
					want = "goal"
				case b.Anchor != "":
					want = ""
				case b.Tag == "glyph":
					want = "goal"
				case b.MathNodeID != 0 && byID[b.MathNodeID] != nil:
					want = byID[b.MathNodeID].fragment
				default:
					known = false
				}
				if known && b.Fragment != want {
					t.Errorf("%s: box %s %q (anchor %q) has Fragment %q, want %q", label, b.Tag, b.Text, b.Anchor, b.Fragment, want)
				}
			}
		}
	}
}

// Host ::before and ::after content on an element inside a fragment may be
// marked as the fragment's (it joins the element's span, and its text box in
// math layout), but fragment text is never left unmarked, and host text
// outside the fragment never marked: the mark errs toward the fragment only.
func TestHostGeneratedContentInFragmentErrsTowardTheFragment(t *testing.T) {
	for _, css := range []string{"", "math{display:inline} math *{display:inline}"} {
		page := `<style>mtext::before{content:"bef"} mtext::after{content:"aft"}` + css + `</style><p>Host <nthtml-fragment name="goal"></nthtml-fragment> tail</p>`
		d, err := ParseWith(context.Background(), strings.NewReader(page), ParseOptions{Fragments: map[string]MathFragment{"goal": {MathML: `<math><mtext id="t">字</mtext></math>`, IDPrefix: "one-"}}})
		if err != nil {
			t.Fatal(err)
		}
		blocks, err := d.Blocks(context.Background(), Options{})
		if err != nil {
			t.Fatal(err)
		}
		r, err := d.Render(context.Background(), Options{Width: 600})
		if err != nil {
			t.Fatal(err)
		}
		check := func(kind, text, frag string) {
			switch {
			case strings.Contains(text, "字") && frag != "goal":
				t.Errorf("%q: %s %q holding fragment text has Fragment %q", css, kind, text, frag)
			case (strings.Contains(text, "Host") || strings.Contains(text, "tail")) && frag != "":
				t.Errorf("%q: %s %q holding host text has Fragment %q", css, kind, text, frag)
			}
		}
		for _, b := range blocks {
			for _, sp := range b.Spans {
				check("span", sp.Text, sp.Fragment)
			}
		}
		for _, b := range r.Boxes {
			check("box", b.Text, b.Fragment)
		}
	}
}
