package nthtml

import (
	"context"
	"image"
	"strings"
	"testing"

	"nimbleterminal.dev/nthtml/document"
)

// In the terminal, a fragment id is hit, and its focus drawn, only on the
// cells of the fragment's own text: host text on the same line, before or
// after the fragment, is the host's.
func TestFragmentTTYHitAndFocusAreCellAccurate(t *testing.T) {
	ctx := context.Background()
	d, err := document.ParseWith(ctx, strings.NewReader(`<p>before <nthtml-fragment name="goal"> after</p>`), document.ParseOptions{
		Fragments: map[string]document.MathFragment{"goal": {MathML: `<math><mrow id="r"><mi id="x">x</mi><mo>+</mo><mi id="y">y</mi></mrow></math>`, IDPrefix: "g1-"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	r, err := d.Render(ctx, document.Options{Width: 400})
	if err != nil {
		t.Fatal(err)
	}
	m := New(r)
	defer m.Close()
	m.SetSize(40, 6)
	m.SetLayoutMode(LayoutTTY)
	line := strings.Split(m.ttyResult.Text, "\n")[0]
	if line != "before x + y after" {
		t.Fatalf("TTY line %q", line)
	}
	// The operator and its spacing are the mrow's own cells.
	want := map[int]string{7: "g1-x", 8: "g1-r", 9: "g1-r", 10: "g1-r", 11: "g1-y"}
	for x := range 40 {
		got, _ := m.SourceAtCell(image.Pt(x, 0).Add(m.origin))
		if id, ok := want[x]; ok {
			if got != id {
				t.Errorf("SourceAtCell(%d,0) on %q = %q, want %q", x, line[x:x+1], got, id)
			}
		} else if strings.HasPrefix(got, "g1-") {
			t.Errorf("SourceAtCell(%d,0) on host cell = fragment id %q", x, got)
		}
	}
	// ActiveSourceID at the top of the view is the host's: column 0 holds
	// host text.
	if id, _ := m.ActiveSourceID(); strings.HasPrefix(id, "g1-") {
		t.Errorf("ActiveSourceID = fragment id %q", id)
	}
	for id, text := range map[string]string{"g1-x": "x", "g1-y": "y", "g1-r": "x + y"} {
		if _, ok := m.FocusSource(id); !ok {
			t.Fatalf("FocusSource(%q) failed", id)
		}
		start := strings.Index(m.ttyResult.Text, text)
		highlight := m.ttyResult.ANSIHighlights([]document.Match{{Start: start, End: start + len(text)}})
		if got := strings.Join(m.ttyLines, "\n"); got != highlight {
			t.Errorf("focus %q highlights\n%q\nwant only %q:\n%q", id, got, text, highlight)
		}
	}
}

// Selecting or finding host text with no id of its own beside a fragment never
// reports the fragment's id, in either layout; selecting fragment text does.
func TestFragmentSelectedSourceIDKeepsHostText(t *testing.T) {
	ctx := context.Background()
	d, err := document.ParseWith(ctx, strings.NewReader(`<p>plain <nthtml-fragment name="goal"> text</p>`), document.ParseOptions{
		// The character the math font lacks makes the token a text run.
		Fragments: map[string]document.MathFragment{"goal": {MathML: "<math><mi id=\"s\">SPOOF偽</mi></math>", IDPrefix: "g1-"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	r, err := d.Render(ctx, document.Options{Width: 400})
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []LayoutMode{LayoutTypeset, LayoutTTY} {
		m := New(r)
		m.SetSize(40, 6)
		m.SetLayoutMode(mode)
		text := m.textIndex().Text
		for _, w := range []string{"plain", "text"} {
			start := strings.Index(text, w)
			m.SelectRange(start, start+len(w))
			if m.SelectedText() != w {
				t.Fatalf("mode %v: selected %q, want %q", mode, m.SelectedText(), w)
			}
			for name, get := range map[string]func() (string, bool){"SelectedSourceID": m.SelectedSourceID, "ActiveSourceID": m.ActiveSourceID} {
				if id, _ := get(); strings.HasPrefix(id, "g1-") {
					t.Errorf("mode %v: %s with host %q selected = fragment id %q", mode, name, w, id)
				}
			}
			m.SelectRange(0, 0)
			m.Search(w)
			if id, _ := m.SelectedSourceID(); strings.HasPrefix(id, "g1-") {
				t.Errorf("mode %v: SelectedSourceID with search match %q = fragment id %q", mode, w, id)
			}
			m.Search("")
		}
		start := strings.Index(text, "SPOOF")
		m.SelectRange(start, start+len("SPOOF"))
		if id, ok := m.SelectedSourceID(); !ok || id != "g1-s" {
			t.Errorf("mode %v: SelectedSourceID with fragment text selected = %q %v, want g1-s", mode, id, ok)
		}
		m.Close()
	}
}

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
