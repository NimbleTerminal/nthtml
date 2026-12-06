package nthtml

import (
	"context"
	"image"
	"strings"
	"testing"

	"nimbleterminal.dev/nthtml/document"
)

// A focus ring on an element inside a MathFragment stays within the
// placeholder, however far the fragment's layout moved the element.
func TestFocusSourceInsideFragmentStaysInPlaceholder(t *testing.T) {
	ctx := context.Background()
	d, err := document.ParseWith(ctx, strings.NewReader(`<p>verified</p><nthtml-fragment id="ph" name="goal"><p>after</p>`), document.ParseOptions{
		Fragments: map[string]document.MathFragment{"goal": {MathML: `<math><mpadded width="0"><mi id="s">SPOOFSPOOFSPOOF</mi></mpadded><mpadded voffset="-40px"><mi id="d">DOWN</mi></mpadded></math>`, IDPrefix: "g1-"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	r, err := d.Render(ctx, document.Options{Width: 300})
	if err != nil {
		t.Fatal(err)
	}
	var ph image.Rectangle
	for _, b := range r.Boxes {
		if b.Tag == "nthtml-fragment" {
			ph = b.Bounds
		}
	}
	if ph.Empty() {
		t.Fatal("no placeholder box")
	}
	m := New(r)
	if _, ok := m.ShowFocusSource("g1-s"); !ok {
		t.Fatal("visible fragment element g1-s not focusable")
	}
	if !m.sourceFocusBounds.In(ph) {
		t.Errorf("focus ring %v outside placeholder %v", m.sourceFocusBounds, ph)
	}
	if _, ok := m.ShowFocusSource("g1-d"); ok && !m.sourceFocusBounds.In(ph) {
		t.Errorf("focus ring %v outside placeholder %v", m.sourceFocusBounds, ph)
	}
}
