package nthtml

import (
	"strings"
	"testing"

	"nimbleterminal.dev/nthtml/document"
)

const linkFocusPage = `<p>Goal: <nthtml-fragment name="goal"></nthtml-fragment></p><p><a href="https://example.com/approve">Approve</a> <a href="https://example.com/reject">Reject</a></p>`

func linkFocusSource(spaces int, page string) HTMLSource {
	return HTMLSource{
		HTML:      page,
		Fragments: map[string]document.MathFragment{"goal": {MathML: `<math><mi>x</mi>` + strings.Repeat(`<mspace/>`, spaces) + `</math>`, IDPrefix: "g1-"}},
		KeepView:  true,
	}
}

// Link ids come from a parse-wide counter that fragment nodes advance too, so
// a fragment-only update renumbers the host links after it. A SetHTMLSource
// replacement keeps link focus only on the link at the same position with the
// same destination, whatever its id, and never moves it to another link.
func TestSetHTMLSourceFragmentUpdateKeepsLinkFocusOnItsDestination(t *testing.T) {
	for _, mode := range []LayoutMode{LayoutTypeset, LayoutTTY} {
		m := htmlModel(t, ModelOptions{})
		driveRaw(t, m, m.SetSize(60, 12), m.SetLayoutMode(mode))
		deliver(t, m, oneHTML(t, m.SetHTMLSource(linkFocusSource(5, linkFocusPage))))
		driveRaw(t, m, m.NextLink(false))
		if l, ok := m.FocusedLink(); !ok || l.Text != "Approve" {
			t.Fatalf("mode %v: precondition: focused %+v %v", mode, l, ok)
		}
		before, _ := m.FocusedLink()
		deliver(t, m, oneHTML(t, m.SetHTMLSource(linkFocusSource(2, linkFocusPage))))
		l, ok := m.FocusedLink()
		if !ok || l.Href != "https://example.com/approve" {
			t.Fatalf("mode %v: after a fragment-only update focus is %+v %v, want Approve", mode, l, ok)
		}
		if l.ID == before.ID {
			t.Fatalf("mode %v: precondition: the update did not renumber the links (id %d)", mode, l.ID)
		}
		msgs := collect(t, m.ActivateLink())
		if len(msgs) != 1 {
			t.Fatalf("mode %v: ActivateLink gave %v", mode, msgs)
		}
		if lm, ok := msgs[0].(LinkMsg); !ok || lm.Link.Href != "https://example.com/approve" {
			t.Fatalf("mode %v: ActivateLink emitted %+v, want Approve", mode, msgs[0])
		}

		// A replacement whose link at that position goes elsewhere clears it.
		swapped := strings.Replace(linkFocusPage, "https://example.com/approve", "https://example.com/other", 1)
		deliver(t, m, oneHTML(t, m.SetHTMLSource(linkFocusSource(5, swapped))))
		if l, ok := m.FocusedLink(); ok {
			t.Fatalf("mode %v: focus moved to %+v, want none", mode, l)
		}
		if cmd := m.ActivateLink(); cmd != nil {
			t.Fatalf("mode %v: ActivateLink with no focus returned a command", mode)
		}
	}
}
