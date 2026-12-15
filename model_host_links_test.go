package nthtml

import (
	"context"
	"image"
	"image/color"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"nimbleterminal.dev/nthtml/document"
)

func TestHostLinkActivationInterceptsFragmentsOnEnterAndClick(t *testing.T) {
	const page = `<style>body{margin:0}#dest{margin-top:900px}</style><p><a href="#dest">Jump</a></p><h2 id="dest">Target</h2>`
	r, err := document.Render(context.Background(), strings.NewReader(page), document.Options{Width: 400})
	if err != nil {
		t.Fatal(err)
	}
	m := NewWithOptions(r, ModelOptions{HostLinkActivation: true})
	t.Cleanup(func() { _ = m.Close() })
	mouseCommands(t, m, m.Init(), m.SetSize(40, 12))

	if !m.HostLinkActivation() {
		t.Fatal("expected HostLinkActivation enabled")
	}

	// Keyboard Enter on #dest emits LinkMsg without scrolling until host calls NavigateFragment.
	mouseCommands(t, m, m.NextLink(false))
	beforeVP, ok := m.DocumentViewport()
	if !ok {
		t.Fatal("missing initial viewport")
	}
	msgs := mouseCommands(t, m, m.Update(tea.KeyPressMsg{Code: tea.KeyEnter}))
	if len(msgs) != 1 || msgs[0].Owner != m || msgs[0].Link.Href != "#dest" {
		t.Fatalf("Enter LinkMsg = %+v, want #dest", msgs)
	}
	afterVP, _ := m.DocumentViewport()
	if afterVP.Min.Y != beforeVP.Min.Y {
		t.Fatalf("viewport scrolled on intercepted Enter: %v -> %v", beforeVP, afterVP)
	}

	// Pointer click-release on #dest also emits LinkMsg without scrolling.
	m.focusID = 0
	var clickCell image.Point
	found := false
	for y := 0; y < 12 && !found; y++ {
		for x := 0; x < 40; x++ {
			if l, hit := m.LinkAtCell(image.Pt(x, y)); hit && l.Href == "#dest" {
				clickCell = image.Pt(x, y)
				found = true
				break
			}
		}
	}
	if !found {
		t.Fatal("failed to locate #dest link cell")
	}
	mouseCommands(t, m, m.Update(tea.MouseClickMsg{X: clickCell.X, Y: clickCell.Y, Button: tea.MouseLeft}))
	msgs = mouseCommands(t, m, m.Update(tea.MouseReleaseMsg{X: clickCell.X, Y: clickCell.Y, Button: tea.MouseLeft}))
	if len(msgs) != 1 || msgs[0].Link.Href != "#dest" {
		t.Fatalf("click LinkMsg = %+v, want #dest", msgs)
	}
	afterClickVP, _ := m.DocumentViewport()
	if afterClickVP.Min.Y != beforeVP.Min.Y {
		t.Fatalf("viewport scrolled on intercepted click: %v -> %v", beforeVP, afterClickVP)
	}

	// Host permits default navigation explicitly.
	navCmd, navOK := m.NavigateFragment("#dest")
	if !navOK {
		t.Fatal("NavigateFragment(#dest) returned false")
	}
	mouseCommands(t, m, navCmd)
	scrolledVP, _ := m.DocumentViewport()
	if scrolledVP.Min.Y <= beforeVP.Min.Y {
		t.Fatalf("NavigateFragment did not scroll: %v -> %v", beforeVP, scrolledVP)
	}

	// Toggling HostLinkActivation back to false restores built-in #fragment scrolling.
	m.SetHostLinkActivation(false)
	mouseCommands(t, m, m.Reset(), m.NextLink(false))
	msgs = mouseCommands(t, m, m.Update(tea.KeyPressMsg{Code: tea.KeyEnter}))
	if len(msgs) != 0 {
		t.Fatalf("expected direct fragment scroll without LinkMsg, got %+v", msgs)
	}
	directVP, _ := m.DocumentViewport()
	if directVP.Min.Y <= beforeVP.Min.Y {
		t.Fatalf("direct fragment Enter did not scroll: %v -> %v", beforeVP, directVP)
	}
}

func TestCancelPressClearsLinkPressAndDragWithoutActivation(t *testing.T) {
	const page = `<style>body{margin:0}</style><p><a href="https://example.com">Visit example site</a> and more text here</p>`
	r, err := document.Render(context.Background(), strings.NewReader(page), document.Options{Width: 400})
	if err != nil {
		t.Fatal(err)
	}
	m := New(r)
	t.Cleanup(func() { _ = m.Close() })
	mouseCommands(t, m, m.Init(), m.SetSize(40, 12))

	var linkCell image.Point
	found := false
	for y := 0; y < 12 && !found; y++ {
		for x := 0; x < 40; x++ {
			if _, hit := m.LinkAtCell(image.Pt(x, y)); hit {
				linkCell = image.Pt(x, y)
				found = true
				break
			}
		}
	}
	if !found {
		t.Fatal("failed to locate link cell")
	}

	mouseCommands(t, m, m.Update(tea.MouseClickMsg{X: linkCell.X, Y: linkCell.Y, Button: tea.MouseLeft}))
	if m.pressedLink == 0 || !m.mouseDown {
		t.Fatalf("expected active press and mouseDown, got pressedLink=%d mouseDown=%v", m.pressedLink, m.mouseDown)
	}
	if m.linkFeedbackColor() != (color.RGBA{235, 155, 35, 255}) {
		t.Fatal("expected amber pressed color")
	}
	hoverBefore := m.hoverID

	mouseCommands(t, m, m.CancelPress())
	if m.pressedLink != 0 || m.mouseDown || m.dragging {
		t.Fatalf("CancelPress left state: pressedLink=%d mouseDown=%v dragging=%v", m.pressedLink, m.mouseDown, m.dragging)
	}
	if m.hoverID != hoverBefore {
		t.Fatalf("CancelPress cleared hoverID: got %d, want %d", m.hoverID, hoverBefore)
	}
	if m.linkFeedbackColor() != (color.RGBA{30, 190, 230, 255}) {
		t.Fatal("expected cyan hover color after CancelPress")
	}

	// Forwarding the matching MouseReleaseMsg afterwards must neither emit LinkMsg
	// nor wipe hover at the stationary pointer cell.
	msgs := mouseCommands(t, m, m.Update(tea.MouseReleaseMsg{X: linkCell.X, Y: linkCell.Y, Button: tea.MouseLeft}))
	if len(msgs) != 0 {
		t.Fatalf("unexpected LinkMsg after CancelPress: %+v", msgs)
	}
	if m.hoverID != hoverBefore {
		t.Fatalf("MouseReleaseMsg after CancelPress wiped hoverID: got %d, want %d", m.hoverID, hoverBefore)
	}
}
