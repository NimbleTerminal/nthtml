package document

import (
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
