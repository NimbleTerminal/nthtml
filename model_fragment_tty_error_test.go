package nthtml

import (
	"errors"
	"strings"
	"testing"

	"nimbleterminal.dev/nthtml/document"
)

// ttyFailSource is a page whose fragment renders in pixels but whose TTY
// layout at a narrow width exceeds the TTY fragment span limit: each wrapped
// word of the fragment's text is a span of its own.
func ttyFailSource() HTMLSource {
	return HTMLSource{
		HTML: `<style>nthtml-fragment{max-width:100%}</style><p>Host intro</p><nthtml-fragment name="goal"></nthtml-fragment><p>Host outro</p>`,
		Fragments: map[string]document.MathFragment{"goal": {
			MathML:   `<math><mtext id="s">` + strings.Repeat("abcdef ", 110000) + `</mtext></math>`,
			IDPrefix: "g1-",
		}},
	}
}

// A replacement whose TTY layout fails is not installed: the previous page
// stays on screen and the failure is reported, not a blank view and success.
func TestSetHTMLSourceTTYFailureKeepsPreviousPage(t *testing.T) {
	m := htmlModel(t, ModelOptions{})
	driveRaw(t, m, m.SetSize(12, 6), m.SetLayoutMode(LayoutTTY))
	deliver(t, m, oneHTML(t, m.SetHTML(`<p>benign page</p>`)))
	prev, view := m.Result(), m.View()
	if m.Err() != nil || !strings.Contains(view, "benign") {
		t.Fatalf("precondition: err %v view %q", m.Err(), view)
	}
	rendered := deliver(t, m, oneHTML(t, m.SetHTMLSource(ttyFailSource())))
	if len(rendered) != 1 || rendered[0].Err == nil {
		t.Fatalf("rendered = %+v, want one RenderedMsg with an error", rendered)
	}
	if !errors.Is(rendered[0].Err, document.ErrLimit) || !errors.Is(m.Err(), document.ErrLimit) {
		t.Fatalf("RenderedMsg.Err = %v, Err() = %v; want ErrLimit in both", rendered[0].Err, m.Err())
	}
	if m.Result() != prev {
		t.Fatal("a replacement whose TTY layout failed was installed")
	}
	if got := m.View(); got != view {
		t.Fatalf("view changed to %q, want the previous page %q", got, view)
	}
}

// A resize whose TTY reflow fails keeps the previous lines and reports it.
func TestTTYResizeFailureKeepsPreviousLines(t *testing.T) {
	m := htmlModel(t, ModelOptions{})
	driveRaw(t, m, m.SetSize(40, 6), m.SetLayoutMode(LayoutTTY))
	rendered := deliver(t, m, oneHTML(t, m.SetHTMLSource(ttyFailSource())))
	if len(rendered) != 1 || rendered[0].Err != nil || m.Err() != nil {
		t.Fatalf("precondition at 40 cols: rendered = %+v err = %v", rendered, m.Err())
	}
	view := m.View()
	if !strings.Contains(view, "Host intro") {
		t.Fatalf("precondition: view %q", view)
	}
	rendered = drive(t, m, m.SetSize(12, 6))
	if got := m.View(); got == "" || !strings.Contains(got, "Host intro") {
		t.Fatalf("view after a failed reflow = %q, want the previous lines", got)
	}
	if !errors.Is(m.Err(), document.ErrLimit) {
		t.Fatalf("Err() = %v after a failed reflow, want ErrLimit", m.Err())
	}
	if len(rendered) == 0 {
		t.Fatal("the resize started no background reflow")
	}
	for _, r := range rendered {
		if r.Err == nil {
			t.Fatalf("a background reflow whose TTY layout failed reported success: %+v", rendered)
		}
	}
}
