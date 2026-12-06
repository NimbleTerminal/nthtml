package nthtml

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

func keysModel(t *testing.T, disable bool) *Model {
	t.Helper()
	r := tallFocusResult(t)
	m := NewWithOptions(r, ModelOptions{DisableKeys: disable})
	t.Cleanup(func() { driveRaw(t, m, m.Close()) })
	driveRaw(t, m, m.initial, m.Picture().SetTerminal(false, 10, 20), m.SetSize(30, 8))
	return m
}

func TestDisableKeysIgnoresBindings(t *testing.T) {
	m := keysModel(t, true)
	for _, k := range []rune{'j', 't', '/', '+'} {
		driveRaw(t, m, m.Update(tea.KeyPressMsg{Code: k, Text: string(k)}))
	}
	if m.y != 0 || m.zoom != 0 || m.LayoutMode() != LayoutTypeset || m.SearchInputActive() {
		t.Fatalf("keys acted: y=%d zoom=%d mode=%v searching=%v", m.y, m.zoom, m.LayoutMode(), m.SearchInputActive())
	}
	driveRaw(t, m, m.Update(tea.PasteMsg{Content: "x"}))
	if m.SearchInput() != "" {
		t.Fatal("paste reached search input")
	}
}

func TestDisableKeysKeepsWheelAndMethods(t *testing.T) {
	m := keysModel(t, true)
	driveRaw(t, m, m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown}))
	if m.y == 0 {
		t.Fatal("wheel ignored")
	}
	y := m.y
	driveRaw(t, m, m.Pan(0, 40))
	if m.y == y {
		t.Fatal("Pan ignored")
	}
}

func TestKeysEnabledByDefault(t *testing.T) {
	m := keysModel(t, false)
	driveRaw(t, m, m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"}))
	if m.y == 0 {
		t.Fatal("j did not pan")
	}
}
