package nthtml

import (
	"image"
	"strings"

	tea "charm.land/bubbletea/v2"
	"nimbleterminal.dev/nthtml/document"
)

// FocusSource highlights the element whose Anchor or SourceID is id and scrolls
// it into view only when it is not fully visible. An empty id clears focus. An unknown id returns false without
// changing the view. SetResult and SetResultKeepView clear source focus.
// Whether id can take focus, what is highlighted and where the view scrolls
// come from the active layout's result alone: the TTY layout in TTY mode, the
// rendered Result otherwise. Switching layout mode, a resize and a reflow
// apply source focus again from the new layout, keeping it only when the
// element is still a focus target there.
// In TTY mode, mapped source text runs use reverse video; elements without TTY
// text have no visible highlight. Source focus does not activate links.
func (m *Model) FocusSource(id string) (tea.Cmd, bool) {
	return m.setSourceFocus(id, true)
}

// ShowFocusSource highlights id without changing scroll, selection, or search.
// Hosts can use it to reapply focus after replacing a Result and restoring the
// viewport. Return values and clearing behavior are the same as FocusSource.
func (m *Model) ShowFocusSource(id string) (tea.Cmd, bool) {
	return m.setSourceFocus(id, false)
}

func (m *Model) setSourceFocus(id string, scroll bool) (tea.Cmd, bool) {
	if id == "" {
		m.focusID = 0
		m.clearSourceFocus()
		return m.refreshHighlights(), true
	}
	if m.mode == LayoutTTY {
		return m.setTTYSourceFocus(id, scroll)
	}
	if m.result == nil {
		return nil, false
	}
	var bounds image.Rectangle
	for _, b := range m.result.Boxes {
		if b.Anchor == id || b.SourceID == id {
			r := b.Bounds
			if r.Empty() {
				r = b.InkBounds
			}
			bounds = bounds.Union(r)
		}
	}
	for _, run := range m.result.TextIndex().Runs {
		if run.SourceID == id {
			bounds = bounds.Union(run.Bounds)
		}
	}
	if bounds.Empty() {
		return nil, false
	}
	// AnchorBounds is the same union, less what a MathFragment placeholder
	// clips away: a ring on fragment content stays inside the placeholder.
	if !strings.HasPrefix(id, "#") {
		var ok bool
		if bounds, ok = m.result.AnchorBounds(id); !ok {
			return nil, false
		}
	}
	m.focusID = 0
	m.pressedLink = 0
	if scroll {
		m.clearSelection()
	}
	m.focusSourceID = id
	m.sourceFocusBounds = bounds
	m.sourceFocusInward = m.fragmentSource(id)
	if !scroll {
		return m.refreshHighlights(), true
	}
	if viewport, ok := m.DocumentViewport(); ok && bounds.In(viewport) {
		return m.refreshHighlights(), true
	}
	return m.scrollTo(bounds.Min), true
}

// setTTYSourceFocus is setSourceFocus in TTY mode: id is a focus target when
// the TTY layout places it (an element inside a MathFragment only on cells of
// its own), its highlight is its TTY text (sourceFocusMatches), and the view
// scrolls to its TTY bounds. The pixel result is not consulted.
func (m *Model) setTTYSourceFocus(id string, scroll bool) (tea.Cmd, bool) {
	if m.ttyResult == nil || strings.HasPrefix(id, "#") {
		return nil, false
	}
	cells, ok := m.ttyResult.AnchorBounds(id)
	if !ok {
		return nil, false
	}
	m.focusID = 0
	m.pressedLink = 0
	if scroll {
		m.clearSelection()
	}
	m.focusSourceID = id
	m.sourceFocusBounds = image.Rectangle{}
	m.sourceFocusInward = false
	if scroll && !cells.In(image.Rect(0, m.ttyTop, m.cols, m.ttyTop+m.rows)) {
		m.ttyTop = cells.Min.Y
		m.scrollTTY(0)
	}
	return m.refreshHighlights(), true
}

// refocusSource applies source focus again from the active layout's result,
// after a layout mode switch, a resize or a reflow, and clears it when the
// element is no focus target there. It never scrolls.
func (m *Model) refocusSource() tea.Cmd {
	id := m.focusSourceID
	if id == "" {
		return nil
	}
	if cmd, ok := m.setSourceFocus(id, false); ok {
		return cmd
	}
	m.clearSourceFocus()
	return m.refreshHighlights()
}

func (m *Model) clearSourceFocus() {
	m.focusSourceID = ""
	m.sourceFocusBounds = image.Rectangle{}
	m.sourceFocusInward = false
}

// fragmentSource reports whether id names an element inside a MathFragment,
// read from the rendered result the focus bounds come from: the element's own
// box (the one carrying its anchor) says whose content it is (Box.Fragment).
// The parsed Document's cascade is not consulted: it is the one at the width
// the page was parsed at, where host CSS may hide an element that the render
// width shows. An element with no anchored box is a fragment's when any box
// attributed to it is.
func (m *Model) fragmentSource(id string) bool {
	if m.result == nil {
		return false
	}
	id = strings.TrimPrefix(id, "#")
	attributed := false
	for _, b := range m.result.Boxes {
		if b.Anchor == id {
			return b.Fragment != ""
		}
		attributed = attributed || b.SourceID == id && b.Fragment != ""
	}
	return attributed
}

// Both focus owners feed the same raster overlay; link regions retain their
// individual line rectangles, while source elements use their full bounds.
func (m *Model) focusRegions() []image.Rectangle {
	regions, _ := m.focusRegionsInward()
	return regions
}

// focusRegionsInward is focusRegions and whether the ring around them is drawn
// inside them rather than one pixel outside: for an element inside a
// MathFragment, whose bounds reach its placeholder's clip, so that the ring
// paints nothing outside the fragment's box.
func (m *Model) focusRegionsInward() ([]image.Rectangle, bool) {
	if m.hoverID != 0 {
		for _, link := range m.links() {
			if link.ID == m.hoverID {
				return link.Regions, false
			}
		}
	}
	if m.focusSourceID != "" {
		return []image.Rectangle{m.sourceFocusBounds}, m.sourceFocusInward
	}
	if link, ok := m.FocusedLink(); ok {
		return link.Regions, false
	}
	return nil, false
}

// focusRings are the rectangles whose one-pixel edges the focus ring strokes,
// regions projected by project (when non-nil) and then, unless the ring is
// drawn inward, grown by one pixel.
func (m *Model) focusRings(project func(image.Rectangle) image.Rectangle) []image.Rectangle {
	regions, inward := m.focusRegionsInward()
	rings := make([]image.Rectangle, 0, len(regions))
	for _, r := range regions {
		if project != nil {
			r = project(r)
		}
		if !inward {
			r = r.Inset(-1)
		}
		rings = append(rings, r)
	}
	return rings
}

// ringEdges are the four one-pixel edges of r.
func ringEdges(r image.Rectangle) []image.Rectangle {
	return []image.Rectangle{image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+1), image.Rect(r.Min.X, r.Max.Y-1, r.Max.X, r.Max.Y), image.Rect(r.Min.X, r.Min.Y, r.Min.X+1, r.Max.Y), image.Rect(r.Max.X-1, r.Min.Y, r.Max.X, r.Max.Y)}
}

func (m *Model) sourceFocusMatches() []document.Match {
	if m.focusSourceID == "" || m.ttyResult == nil {
		return nil
	}
	// An element inside a MathFragment is highlighted on the cells of its own
	// text only; a host element on every line it is the source of.
	if ranges, ok := m.ttyResult.AnchorRanges(m.focusSourceID); ok {
		return ranges
	}
	runs := m.ttyResult.TextIndex().Runs
	lines := map[int]bool{}
	for _, run := range runs {
		if run.SourceID == m.focusSourceID {
			lines[run.Bounds.Min.Y] = true
		}
	}
	var spans []document.Match
	for _, run := range runs {
		if lines[run.Bounds.Min.Y] {
			spans = append(spans, document.Match{Start: run.Start, End: run.End})
		}
	}
	return spans
}
