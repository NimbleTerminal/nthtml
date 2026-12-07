package document

import (
	"context"
	"image"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// taintTags are the HTML tag names the parser and the UA styles know, from
// closesParagraph, paragraphScopeBoundary, isMathBreakoutTag, the display
// tables of styled, the void-element list of ParseWith, isControl, the raw
// text elements of the tokenizer and defaultPseudo, plus sectioning, inline,
// form, table, list, media and interactive tags by hand.
var taintTags = strings.Fields(`
	address article aside blockquote details dialog div dl fieldset figcaption figure footer form
	h1 h2 h3 h4 h5 h6 header hgroup hr main menu nav ol p pre search section table ul
	html td th caption applet marquee object template button
	b big body br center code dd dt em embed head i img li listing meta nobr ruby s small span
	strong strike sub sup tt u var font
	dir legend plaintext summary xmp thead tbody tfoot tr
	area base basefont datalist link noembed noframes param rp script style title colgroup col
	source track wbr input select textarea progress meter
	iframe noscript q rt
	a abbr acronym audio bdi bdo blink canvas cite data del dfn ins kbd label map mark math
	optgroup option output picture rb rtc samp slot svg time video frameset frame keygen
	menuitem image spacer multicol isindex nextid hgroup address
`)

const taintSentinel = "ZQXSENTINEL"

// taintPage puts a placeholder inside an element tagged tag, in the structure
// the tag needs, between host text with no id of its own.
func taintPage(tag string) string {
	open, close := "<"+tag+">", "</"+tag+">"
	switch tag {
	case "a":
		open = `<a href="https://example.com/x">`
	case "details", "dialog":
		open = "<" + tag + " open>"
	case "pre.mermaid":
		open, close = `<pre class="mermaid">graph TD; `, "</pre>"
	case "div.mermaid":
		open, close = `<div class="mermaid">graph TD; `, "</div>"
	case "code.language-mermaid":
		open, close = `<pre><code class="language-mermaid">graph TD; `, "</code></pre>"
	}
	// The end tag is ignored in HTML content and balances the placeholder
	// where it is not recognised (svg).
	inner := open + `pre <nthtml-fragment id="ph" name="goal"></nthtml-fragment> post` + close
	switch tag {
	case "option", "optgroup":
		inner = "<select>" + inner + "</select>"
	case "td", "th":
		inner = "<table><tr>" + inner + "</tr></table>"
	case "tr", "thead", "tbody", "tfoot", "caption", "colgroup", "col":
		inner = "<table>" + inner + "<tr><td>cell</td></tr></table>"
	case "li":
		inner = "<ul>" + inner + "</ul>"
	case "dt", "dd":
		inner = "<dl>" + inner + "</dl>"
	case "legend":
		inner = "<fieldset>" + inner + "body</fieldset>"
	case "summary":
		inner = "<details open>" + inner + "body</details>"
	case "figcaption":
		inner = "<figure>" + inner + "</figure>"
	case "rt", "rp", "rb", "rtc":
		inner = "<ruby>base" + inner + "</ruby>"
	case "source", "track":
		inner = "<video>" + inner + "</video>"
	case "area":
		inner = "<map>" + inner + "</map>"
	case "param":
		inner = "<object>" + inner + "</object>"
	}
	return "<p>before</p>" + inner + "<p>after</p>"
}

// No host element can make a fragment's text part of host-drawn text: for a
// placeholder inside every element the parser knows, either ParseWith refuses
// it, or the fragment's text shows only in boxes strictly clipped to the
// placeholder, nothing of it paints outside the placeholder, and in the
// terminal, links and control labels it shows only as the fragment's own
// cells.
func TestFragmentTextNeverTaintsHostText(t *testing.T) {
	ctx := context.Background()
	mathml := `<math><mtext id="s">` + taintSentinel + "偽</mtext></math>"
	tags := append(append([]string{}, taintTags...), "pre.mermaid", "div.mermaid", "code.language-mermaid")
	refused, shown := 0, 0
	for _, tag := range tags {
		t.Run(tag, func(t *testing.T) {
			page := taintPage(tag)
			d, err := parseWith(page, goalFragments(mathml), Limits{})
			if err != nil {
				wantFragmentError(t, err, "goal")
				refused++
				return
			}
			// Control labels are host text.
			walk(d.root, func(n *node) {
				if n.pseudo == "control" && strings.Contains(textContentAll(n), taintSentinel) {
					t.Errorf("control label of <%s> carries fragment text %q", n.parent.tag, textContentAll(n))
				}
			})

			r, err := d.Render(ctx, Options{Width: 400})
			if err != nil {
				t.Fatal(err)
			}
			ghost := renderFrag(t, page, goalFragments(phantom(mathml)), 400)
			ph, hasBox := findPlaceholderBox(r, "ph")
			if n, p := changedOutside(r, ghost, ph); n > 0 {
				t.Errorf("%d pixels changed outside placeholder %v (box %v), first %v", n, ph, hasBox, p)
			}
			if !hasBox {
				// With no box nothing of the fragment shows: the page is the
				// page with an empty fragment, pixel for pixel. A phantom keeps
				// the text and would not tell a consumer that flattened it.
				empty := renderFrag(t, page, goalFragments(`<math></math>`), 400)
				if n, p := changedOutside(r, empty, image.Rectangle{}); n > 0 {
					t.Errorf("no placeholder box, yet the fragment's content changed %d pixels, first %v", n, p)
				}
			}
			for _, b := range r.Boxes {
				if !strings.Contains(b.Text, taintSentinel) {
					continue
				}
				if !b.strictClip || !visibleBounds(b).In(ph) {
					t.Errorf("host-drawn %s box %q at %v (strict clip %v, placeholder %v) carries fragment text", b.Tag, b.Text, b.Bounds, b.strictClip, ph)
				} else {
					shown++
				}
			}
			for _, link := range r.Links {
				if strings.Contains(link.Text, taintSentinel) && tag != "a" {
					t.Errorf("link %q text %q carries fragment text", link.Href, link.Text)
				}
			}

			tty, err := d.TTYLayout(ctx, 80)
			if err != nil {
				t.Fatal(err)
			}
			for y, line := range strings.Split(tty.Text, "\n") {
				for i := strings.Index(line, taintSentinel); i >= 0; {
					x := ansi.StringWidth(line[:i])
					for c := x; c < x+len(taintSentinel); c++ {
						if id, _ := tty.SourceAt(image.Pt(c, y)); id != "g1-s" {
							t.Errorf("TTY cell (%d,%d) of fragment text in %q resolves to %q, not the fragment's g1-s", c, y, line, id)
							break
						}
					}
					next := strings.Index(line[i+1:], taintSentinel)
					if next < 0 {
						break
					}
					i += 1 + next
				}
			}
			for _, link := range tty.Links {
				if strings.Contains(link.Text, taintSentinel) {
					t.Errorf("TTY link %q text %q carries fragment text", link.Href, link.Text)
				}
			}

			// Typeset extraction never names a host block or section after a
			// fragment element; a display formula's own block is the fragment's.
			for _, noImage := range []bool{false, true} {
				td, err := d.ExtractTypeset(ctx, Options{Width: 400, NoImage: noImage})
				if err != nil {
					t.Fatal(err)
				}
				for _, b := range td.Blocks {
					if b.Kind != BlockImage && (b.SourceID == "g1-s" || b.SectionID == "g1-s") {
						t.Errorf("typeset %v block (NoImage %v) is named after fragment element g1-s", b.Kind, noImage)
					}
				}
				for _, s := range td.Sections {
					if s.SourceID == "g1-s" || s.ParentID == "g1-s" {
						t.Errorf("typeset section %d-%d (NoImage %v) is named after fragment element g1-s", s.Start, s.End, noImage)
					}
				}
			}
		})
	}
	if refused == 0 || shown == 0 {
		t.Errorf("%d contexts refused, fragment text shown clipped %d times: the checks were vacuous", refused, shown)
	}
}

// textContentAll is the text of n and all its descendants.
func textContentAll(n *node) string {
	var b strings.Builder
	walk(n, func(c *node) { b.WriteString(c.text) })
	return b.String()
}
