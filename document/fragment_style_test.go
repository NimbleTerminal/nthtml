package document

import (
	"context"
	"image"
	"image/color"
	"strings"
	"testing"
)

// textColor returns the colour of the first text box holding word.
func textColor(t *testing.T, r *Result, word string) color.RGBA {
	t.Helper()
	for _, b := range r.Boxes {
		if b.Tag == "text" && strings.Contains(b.Text, word) {
			return b.Color
		}
	}
	t.Fatalf("no text box holds %q", word)
	return color.RGBA{}
}

func placeholderBounds(t *testing.T, r *Result) image.Rectangle {
	t.Helper()
	for _, b := range r.Boxes {
		if b.Tag == fragmentTag {
			return b.Bounds
		}
	}
	t.Fatal("no placeholder box")
	return image.Rectangle{}
}

// A host :has() does not look into a fragment: fragment content can neither
// make it match a host element, the placeholder included, nor use up its step
// allowance so that later host content stops matching.
func TestHostHasDoesNotSeeIntoFragments(t *testing.T) {
	render := func(t *testing.T, page, mathml string) *Result {
		t.Helper()
		d, err := parseWith(page, goalFragments(mathml), Limits{})
		if err != nil {
			t.Fatal(err)
		}
		return renderWidth(t, d, Options{})
	}
	red := color.RGBA{0xff, 0, 0, 0xff}
	blue := color.RGBA{0, 0, 0xff, 0xff}

	// An ancestor of the placeholder.
	r := render(t, `<style>div:has(mi){color:#f00}</style><div id="d">host text `+ttyPlaceholder+`</div>`, `<math><mi>x</mi></math>`)
	if got := textColor(t, r, "host"); got == red {
		t.Error("div:has(mi) matched a host div through fragment content")
	}

	// The placeholder itself as the :has anchor.
	page := `<p>host ` + ttyPlaceholder + ` after</p>`
	plain := render(t, page, `<math><mi>x</mi></math>`)
	for _, sel := range []string{`nthtml-fragment:has(mi)`, `nthtml-fragment:has(> math)`, `nthtml-fragment:has(math mi)`} {
		styled := render(t, `<style>`+sel+`{border:3px solid #f00}</style>`+page, `<math><mi>x</mi></math>`)
		if a, b := placeholderBounds(t, plain), placeholderBounds(t, styled); a != b {
			t.Errorf("%s styled the placeholder by fragment content: %v -> %v", sel, a, b)
		}
	}
	for _, sel := range []string{`p:has(> nthtml-fragment > math)`, `p:has(mi)`, `p:has(nthtml-fragment mi)`} {
		r := render(t, `<style>`+sel+`{color:#f00}</style>`+page, `<math><mi>x</mi></math>`)
		if got := textColor(t, r, "after"); got == red {
			t.Errorf("%s matched through fragment content", sel)
		}
	}

	// Fragment nodes cost the host's :has() none of its steps.
	late := `<style>div:has(.late){color:#00f}</style><div>host ` + ttyPlaceholder + `<span class="late">late</span></div>`
	r = render(t, late, `<math>`+strings.Repeat(`<mi>x</mi>`, 70)+`</math>`)
	if got := textColor(t, r, "host"); got != blue {
		t.Errorf("div:has(.late) stopped matching behind a 70-element fragment: host colour %v", got)
	}

	// Host :has() on host content, and host selectors styling fragment
	// elements, still match.
	r = render(t, `<style>div:has(nthtml-fragment){color:#f00} div mi{color:#00f}</style><div>host `+ttyPlaceholder+`</div>`, `<math><mi>x</mi></math>`)
	if got := textColor(t, r, "host"); got != red {
		t.Errorf("div:has(nthtml-fragment) did not match the host placeholder: %v", got)
	}
}

// Whether the page has author colours, which decides if Options.Colors
// supplies the canvas, text and link colours, is the host's alone: a host rule
// that matches only a fragment element does not switch the palette off, so a
// fragment cannot toggle the host page's colours by including or omitting an
// id. The rule still paints inside the fragment.
func TestFragmentDoesNotToggleHostPalette(t *testing.T) {
	const page = `<style>#g1-step2{background:#ff0} #g1-step2::after{content:"!";color:#0f0}</style><p>Host text ` + ttyPlaceholder + `</p><p><a href="/x">link</a></p>`
	palette := Colors{Background: color.RGBA{0x11, 0x11, 0x11, 0xff}, Text: color.RGBA{0xee, 0xee, 0xee, 0xff}, Link: color.RGBA{0x44, 0xaa, 0xff, 0xff}}
	type look struct {
		canvas, text, link color.RGBA
		tsBg, tsFg         color.RGBA
	}
	get := func(t *testing.T, mathml string) (look, *Result) {
		t.Helper()
		d, err := parseWith(page, goalFragments(mathml), Limits{})
		if err != nil {
			t.Fatal(err)
		}
		r := renderWidth(t, d, Options{Colors: palette})
		ts, err := d.ExtractTypeset(context.Background(), Options{Colors: palette})
		if err != nil {
			t.Fatal(err)
		}
		return look{r.Background(), textColor(t, r, "Host"), textColor(t, r, "link"), ts.Background, ts.Foreground}, r
	}
	without, _ := get(t, `<math><mi id="step1">x</mi></math>`)
	with, r := get(t, `<math><mi id="step2">x</mi></math>`)
	if with != without {
		t.Fatalf("a fragment id changed the host page's colours:\n with    %+v\n without %+v", with, without)
	}
	if without.canvas != palette.Background || without.text != palette.Text || without.link != palette.Link {
		t.Fatalf("palette not applied: %+v", without)
	}
	b, ok := r.AnchorBounds("g1-step2")
	if !ok {
		t.Fatal("no bounds for g1-step2")
	}
	yellow := false
	for y := b.Min.Y; y < b.Max.Y && !yellow; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if r.Image.RGBAAt(x, y) == (color.RGBA{0xff, 0xff, 0, 0xff}) {
				yellow = true
				break
			}
		}
	}
	if !yellow {
		t.Error("the host rule no longer paints the fragment element's background")
	}
}
