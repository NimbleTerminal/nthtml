package nthtml

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"strings"
	"testing"

	"nimbleterminal.dev/nthtml/document"
	"nimbleterminal.dev/ntpicture"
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

// focusClipPage renders a narrow placeholder whose formula overflows it, so a
// fragment element's focus bounds reach the clip on both sides. The page is
// 300 pixels wide and a whole number of 20-pixel rows tall, so a 30-column
// Kitty picture of 10x20 cells shows it at one pixel per terminal pixel.
func focusClipPage(t *testing.T, noImage bool) (*document.Result, image.Rectangle) {
	t.Helper()
	return focusClipPageCSS(t, noImage, "")
}

// focusClipPageCSS is focusClipPage with more host CSS.
func focusClipPageCSS(t *testing.T, noImage bool, css string) (*document.Result, image.Rectangle) {
	t.Helper()
	r, clip := focusClipPageWith(t, noImage, css, `<math><mi id="s">SPOOFSPOOFSPOOF</mi></math>`, "g1-s")
	if b, ok := r.AnchorBounds("g1-s"); !ok || b.Min.X != clip.Min.X || b.Max.X != clip.Max.X {
		t.Fatalf("precondition: focus bounds %v %v do not reach the clip %v on both sides", b, ok, clip)
	}
	return r, clip
}

// focusClipPageWith is focusClipPage with more host CSS and another formula,
// whose element id (namespaced) must reach the clip on some side, so that a
// ring drawn outward would cross it.
func focusClipPageWith(t *testing.T, noImage bool, css, mathml, id string) (*document.Result, image.Rectangle) {
	t.Helper()
	ctx := context.Background()
	render := func(spacer int) *document.Result {
		d, err := document.ParseWith(ctx, strings.NewReader(fmt.Sprintf(`<style>nthtml-fragment{width:40px;padding:0}%s</style><p>verified <nthtml-fragment name="goal"> after</p><div style="height:%dpx"></div>`, css, spacer)), document.ParseOptions{
			Fragments: map[string]document.MathFragment{"goal": {MathML: mathml, IDPrefix: "g1-"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		r, err := d.Render(ctx, document.Options{Width: 300, NoImage: noImage})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	r := render(400)
	if h := r.Bounds().Dy(); h%20 != 0 {
		r = render(400 + 20 - h%20)
	}
	if r.Bounds().Dy()%20 != 0 || r.Bounds().Dx() != 300 {
		t.Fatalf("precondition: page %v is not 300 pixels by whole 20-pixel rows", r.Bounds())
	}
	var clip image.Rectangle
	for _, b := range r.Boxes {
		if b.SourceID == id && !b.Clip.Empty() {
			clip = b.Clip
		}
	}
	if clip.Empty() {
		t.Fatalf("no clipped fragment box for %s", id)
	}
	if b, ok := r.AnchorBounds(id); !ok || b.Min.X != clip.Min.X && b.Max.X != clip.Max.X && b.Min.Y != clip.Min.Y && b.Max.Y != clip.Max.Y {
		t.Fatalf("precondition: focus bounds %v %v of %s do not reach the clip %v", b, ok, id, clip)
	}
	return r, clip
}

// changedOutside counts pixels of focused that differ from plain outside
// clip, both in the same coordinates.
func focusChangedOutside(focused, plain image.Image, clip image.Rectangle, at func(image.Point) image.Point) (int, image.Point) {
	n, first := 0, image.Point{-1, -1}
	b := focused.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			p := image.Pt(x, y)
			q := at(p)
			if q.In(clip) {
				continue
			}
			if color.RGBAModel.Convert(focused.At(x, y)) != color.RGBAModel.Convert(plain.At(q.X, q.Y)) {
				if n == 0 {
					first = q
				}
				n++
			}
		}
	}
	return n, first
}

// A focus ring on an element inside a MathFragment paints nothing outside the
// fragment's clip: it is drawn inside the element's bounds, in the raster
// picture, the Kitty focus patch and the host-painted overlay.
func TestFocusRingInsideFragmentPaintsNothingOutsideClip(t *testing.T) {
	same := func(p image.Point) image.Point { return p }
	t.Run("raster", func(t *testing.T) {
		r, clip := focusClipPage(t, false)
		m := New(r)
		defer m.Close()
		m.SetSize(30, 10)
		plain := m.focusOverlayImage()
		if _, ok := m.ShowFocusSource("g1-s"); !ok {
			t.Fatal("g1-s not focusable")
		}
		focused := m.focusOverlayImage()
		if n, p := focusChangedOutside(focused, plain, clip, same); n > 0 {
			t.Errorf("focus ring changed %d pixels outside the clip %v, first %v", n, clip, p)
		}
		if n, _ := focusChangedOutside(focused, plain, image.Rectangle{}, same); n == 0 {
			t.Error("no focus ring painted at all")
		}
	})
	t.Run("kitty", func(t *testing.T) {
		r, clip := focusClipPage(t, false)
		m := NewWithOptions(r, ModelOptions{Picture: ntpicture.Options{StableID: true, RetireDelay: -1, Render: ntpicture.Config{KittyFormat: ntpicture.KittyFormatPNG}}})
		t.Cleanup(func() { driveRaw(t, m, m.Close()) })
		driveRaw(t, m, m.initial, m.Picture().SetTerminal(true, 10, 20), m.SetSize(30, 10))
		base := decodeFocusPNG(t, driveRaw(t, m, m.presentSource()))
		if base.Bounds().Min != (image.Point{}) || base.Bounds().Dx() != 300 {
			t.Fatalf("precondition: Kitty image %v is not the page at one pixel per terminal pixel", base.Bounds())
		}
		cmd, ok := m.ShowFocusSource("g1-s")
		if !ok {
			t.Fatal("g1-s not focusable")
		}
		patch := decodeFocusPNG(t, driveRaw(t, m, cmd))
		origin := image.Pt(m.focusCellRect.Min.X*10, m.focusCellRect.Min.Y*20)
		at := func(p image.Point) image.Point { return p.Sub(patch.Bounds().Min).Add(origin) }
		if n, p := focusChangedOutside(patch, base, clip, at); n > 0 {
			t.Errorf("Kitty focus patch changed %d pixels outside the clip %v, first %v", n, clip, p)
		}
		if n, _ := focusChangedOutside(patch, base, image.Rectangle{}, at); n == 0 {
			t.Error("no focus ring painted at all")
		}
	})
	t.Run("host-painted", func(t *testing.T) {
		r, clip := focusClipPage(t, true)
		m := NewWithOptions(nil, ModelOptions{HostPainted: true, Picture: ntpicture.Options{StableID: true}})
		defer m.Close()
		driveRaw(t, m, m.Picture().SetTerminal(true, 10, 20), m.SetSize(30, 10))
		frame := paintInitial(t, r, m.PaintViewport(), 1)
		if frame.Plan.Scale != 1 {
			t.Fatalf("precondition: paint scale %v, want 1", frame.Plan.Scale)
		}
		cmd, err := m.SetPaintedResult(frame, false)
		if err != nil {
			t.Fatal(err)
		}
		driveRaw(t, m, cmd)
		if _, ok := m.ShowFocusSource("g1-s"); !ok {
			t.Fatal("g1-s not focusable")
		}
		painted := m.paintRect(clip)
		plain, focused := m.paintedOverlay(false), m.paintedOverlay(true)
		if n, p := focusChangedOutside(focused, plain, painted, same); n > 0 {
			t.Errorf("host-painted focus ring changed %d pixels outside the clip %v (painted %v), first %v", n, clip, painted, p)
		}
		if n, _ := focusChangedOutside(focused, plain, image.Rectangle{}, same); n == 0 {
			t.Error("no focus ring painted at all")
		}
	})
}

// In the terminal, a fragment element that owns no cell (no text, an
// invisible operator only, an mspace) is no navigation or focus target:
// NavigateSource, NavigateFragment, FocusSource and ShowFocusSource return
// false and move nothing, where its anchor would have put it on the host cell
// after it.
func TestFragmentTTYCellLessElementIsNoTarget(t *testing.T) {
	ctx := context.Background()
	page := strings.Repeat("<p>host line</p>", 30) + `<p>A<nthtml-fragment name="goal">B</p>` + strings.Repeat("<p>host line</p>", 30)
	for _, mathml := range []string{
		`<math><mi id="x">x</mi><mtext id="t"></mtext></math>`,
		`<math><mi id="x">x</mi><mtext id="t">&#x2062;</mtext><mi>y</mi></math>`,
		`<math><mi id="x">x</mi><mspace id="t" width="2em"/><mi>y</mi></math>`,
		`<math><mi id="x">x</mi><mspace id="t" width="2em" height="1em" depth="0.5em"/><mi>y</mi></math>`,
	} {
		d, err := document.ParseWith(ctx, strings.NewReader(page), document.ParseOptions{
			Fragments: map[string]document.MathFragment{"goal": {MathML: mathml, IDPrefix: "g1-"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		r, err := d.Render(ctx, document.Options{Width: 400})
		if err != nil {
			t.Fatal(err)
		}
		m := New(r)
		m.SetSize(40, 6)
		m.SetLayoutMode(LayoutTTY)
		for y, line := range strings.Split(m.ttyResult.Text, "\n") {
			for x := range len(line) + 2 {
				if id, _ := m.ttyResult.SourceAt(image.Pt(x, y)); id == "g1-t" {
					t.Fatalf("%s: cell (%d,%d) is g1-t's", mathml, x, y)
				}
			}
		}
		if _, ok := m.FocusSource("g1-x"); !ok {
			t.Fatalf("%s: FocusSource(g1-x) failed", mathml)
		}
		m.ttyTop = 0
		m.scrollTTY(0)
		top, lines := m.ttyTop, strings.Join(m.ttyLines, "\n")
		for name, call := range map[string]func() bool{
			"NavigateSource":    func() bool { _, ok := m.NavigateSource("g1-t"); return ok },
			"NavigateSource(#)": func() bool { _, ok := m.NavigateSource("#g1-t"); return ok },
			"NavigateFragment":  func() bool { _, ok := m.NavigateFragment("#g1-t"); return ok },
			"FocusSource":       func() bool { _, ok := m.FocusSource("g1-t"); return ok },
			"ShowFocusSource":   func() bool { _, ok := m.ShowFocusSource("g1-t"); return ok },
		} {
			if call() {
				t.Errorf("%s: %s(g1-t) = true for an element with no cell", mathml, name)
			}
			if m.ttyTop != top || m.focusSourceID != "g1-x" || strings.Join(m.ttyLines, "\n") != lines {
				t.Errorf("%s: %s(g1-t) moved the view to %d or focus to %q", mathml, name, m.ttyTop, m.focusSourceID)
			}
		}
		m.Close()
	}
}

// In TTY mode focus is decided, highlighted and scrolled to from the TTY
// result alone; in Typeset mode from the pixel result alone. A placeholder
// host CSS shrinks to nothing in pixels still shows its formula in the
// terminal, so its element takes focus there, on its own cells; a host
// element hidden at the terminal's width but shown in pixels takes focus in
// Typeset mode only, and the reverse.
func TestFocusSourceUsesTheActiveLayoutsResult(t *testing.T) {
	ctx := context.Background()
	page := `<style>nthtml-fragment{width:0;height:0;padding:0}
@media (max-width: 500px) { #wide { display: none } }
@media (min-width: 501px) { #narrow { display: none } }</style>` +
		strings.Repeat("<p>host line</p>", 30) +
		`<p>A<nthtml-fragment name="goal">B</p><p id="wide">wide only</p><p id="narrow">narrow only</p><p id="host">both</p>` +
		strings.Repeat("<p>host line</p>", 30)
	d, err := document.ParseWith(ctx, strings.NewReader(page), document.ParseOptions{
		Fragments: map[string]document.MathFragment{"goal": {MathML: `<math><mi id="t">x</mi></math>`, IDPrefix: "g1-"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	r, err := d.Render(ctx, document.Options{Width: 800})
	if err != nil {
		t.Fatal(err)
	}
	m := New(r)
	defer m.Close()
	m.SetSize(40, 6)
	m.SetLayoutMode(LayoutTTY)
	ranges, _ := m.ttyResult.AnchorRanges("g1-t")
	if len(ranges) != 1 || m.ttyResult.Text[ranges[0].Start:ranges[0].End] != "x" {
		t.Fatalf("TTY ranges of g1-t: %v in %q", ranges, m.ttyResult.Text)
	}
	cell, _ := m.ttyResult.AnchorBounds("g1-t")
	for _, show := range []bool{true, false} {
		m.FocusSource("")
		m.ttyTop = 0
		m.scrollTTY(0)
		var ok bool
		if show {
			_, ok = m.ShowFocusSource("g1-t")
		} else {
			_, ok = m.FocusSource("g1-t")
		}
		if !ok {
			t.Fatalf("show=%v: focus on g1-t refused in TTY mode, whose cell %v it owns", show, cell)
		}
		if got, want := strings.Join(m.ttyLines, "\n"), m.ttyResult.ANSIHighlights(ranges); !show && got != want {
			t.Errorf("FocusSource highlights\n%q\nwant\n%q", got, want)
		}
		if !show && (cell.Min.Y < m.ttyTop || cell.Min.Y >= m.ttyTop+6) {
			t.Errorf("FocusSource left the view at %d, the cell at row %d", m.ttyTop, cell.Min.Y)
		}
	}
	for id, inTTY := range map[string]bool{"narrow": true, "wide": false} {
		if _, ok := m.FocusSource(id); ok != inTTY {
			t.Errorf("TTY mode: FocusSource(%q) = %v", id, ok)
		}
	}
	m.SetLayoutMode(LayoutTypeset)
	for id, inPixels := range map[string]bool{"narrow": false, "wide": true, "g1-t": false} {
		m.FocusSource("")
		if _, ok := m.FocusSource(id); ok != inPixels {
			t.Errorf("Typeset mode: FocusSource(%q) = %v", id, ok)
		}
	}
	// Switching mode keeps focus only on an element the new mode can focus.
	for _, c := range []struct {
		id         string
		from, to   LayoutMode
		keep, ring bool
	}{
		{"g1-t", LayoutTTY, LayoutTypeset, false, false},
		{"narrow", LayoutTTY, LayoutTypeset, false, false},
		{"wide", LayoutTypeset, LayoutTTY, false, false},
		{"host", LayoutTTY, LayoutTypeset, true, true},
		{"host", LayoutTypeset, LayoutTTY, true, false},
	} {
		m.SetLayoutMode(c.from)
		m.FocusSource("")
		if _, ok := m.FocusSource(c.id); !ok {
			t.Fatalf("%v: FocusSource(%q) refused", c.from, c.id)
		}
		m.SetLayoutMode(c.to)
		if got := m.focusSourceID == c.id; got != c.keep {
			t.Errorf("%v to %v: focus on %q kept = %v", c.from, c.to, c.id, got)
		}
		if got := !m.sourceFocusBounds.Empty(); got != c.ring {
			t.Errorf("%v to %v: focus on %q has pixel bounds %v", c.from, c.to, c.id, m.sourceFocusBounds)
		}
	}
}

// The ring on a fragment element is drawn inward whatever the parsed
// document's own cascade says: an element host CSS hides at the width the
// document was parsed at (800 pixels) but shows at the width it is rendered
// at is still known to be the fragment's, and its ring paints nothing outside
// the clip.
func TestFocusRingInsideFragmentAtAnotherWidthPaintsNothingOutsideClip(t *testing.T) {
	same := func(p image.Point) image.Point { return p }
	for _, css := range []string{
		`@media (min-width: 500px) { #g1-s { display: none } }`,
		`@media (min-width: 500px) { nthtml-fragment { display: none } }`,
	} {
		r, clip := focusClipPageCSS(t, false, css)
		m := New(r)
		m.SetSize(30, 10)
		plain := m.focusOverlayImage()
		if _, ok := m.ShowFocusSource("g1-s"); !ok {
			t.Fatalf("%s: g1-s not focusable", css)
		}
		focused := m.focusOverlayImage()
		if n, p := focusChangedOutside(focused, plain, clip, same); n > 0 {
			t.Errorf("%s: focus ring changed %d pixels outside the clip %v, first %v", css, n, clip, p)
		}
		if n, _ := focusChangedOutside(focused, plain, image.Rectangle{}, same); n == 0 {
			t.Errorf("%s: no focus ring painted at all", css)
		}
		m.Close()
	}
}

// A fragment element's ring is drawn inward, painting nothing outside the
// clip, in raster, Kitty and host-painted output, when host CSS lays the
// formula out as inline or block HTML rather than as math.
func TestFocusRingInsideFragmentLaidOutAsHTMLPaintsNothingOutsideClip(t *testing.T) {
	same := func(p image.Point) image.Point { return p }
	for _, c := range []struct{ css, mathml, id string }{
		{"math{display:inline} math *{display:inline}", `<math><mi id="s">SPOOFSPOOFSPOOF</mi></math>`, "g1-s"},
		{"math *{display:block} math{display:inline}", `<math id="m"><mi id="s">SPOOFSPOOFSPOOF</mi></math>`, "g1-m"},
	} {
		t.Run("raster "+c.css, func(t *testing.T) {
			r, clip := focusClipPageWith(t, false, c.css, c.mathml, c.id)
			m := New(r)
			defer m.Close()
			m.SetSize(30, 10)
			plain := m.focusOverlayImage()
			if _, ok := m.ShowFocusSource(c.id); !ok {
				t.Fatalf("%s not focusable", c.id)
			}
			focused := m.focusOverlayImage()
			if n, p := focusChangedOutside(focused, plain, clip, same); n > 0 {
				t.Errorf("focus ring changed %d pixels outside the clip %v, first %v", n, clip, p)
			}
		})
		t.Run("kitty "+c.css, func(t *testing.T) {
			r, clip := focusClipPageWith(t, false, c.css, c.mathml, c.id)
			m := NewWithOptions(r, ModelOptions{Picture: ntpicture.Options{StableID: true, RetireDelay: -1, Render: ntpicture.Config{KittyFormat: ntpicture.KittyFormatPNG}}})
			t.Cleanup(func() { driveRaw(t, m, m.Close()) })
			driveRaw(t, m, m.initial, m.Picture().SetTerminal(true, 10, 20), m.SetSize(30, 10))
			base := decodeFocusPNG(t, driveRaw(t, m, m.presentSource()))
			cmd, ok := m.ShowFocusSource(c.id)
			if !ok {
				t.Fatalf("%s not focusable", c.id)
			}
			patch := decodeFocusPNG(t, driveRaw(t, m, cmd))
			origin := image.Pt(m.focusCellRect.Min.X*10, m.focusCellRect.Min.Y*20)
			at := func(p image.Point) image.Point { return p.Sub(patch.Bounds().Min).Add(origin) }
			if n, p := focusChangedOutside(patch, base, clip, at); n > 0 {
				t.Errorf("Kitty focus patch changed %d pixels outside the clip %v, first %v", n, clip, p)
			}
		})
		t.Run("host-painted "+c.css, func(t *testing.T) {
			r, clip := focusClipPageWith(t, true, c.css, c.mathml, c.id)
			m := NewWithOptions(nil, ModelOptions{HostPainted: true, Picture: ntpicture.Options{StableID: true}})
			defer m.Close()
			driveRaw(t, m, m.Picture().SetTerminal(true, 10, 20), m.SetSize(30, 10))
			frame := paintInitial(t, r, m.PaintViewport(), 1)
			cmd, err := m.SetPaintedResult(frame, false)
			if err != nil {
				t.Fatal(err)
			}
			driveRaw(t, m, cmd)
			if _, ok := m.ShowFocusSource(c.id); !ok {
				t.Fatalf("%s not focusable", c.id)
			}
			painted := m.paintRect(clip)
			plain, focused := m.paintedOverlay(false), m.paintedOverlay(true)
			if n, p := focusChangedOutside(focused, plain, painted, same); n > 0 {
				t.Errorf("host-painted focus ring changed %d pixels outside the clip %v, first %v", n, clip, p)
			}
		})
	}
}

// Source focus follows a reflow: after a resize re-renders the page (Typeset
// reflow, the TTY layout), the focus ring or highlight is taken from the new
// layout, so a fragment element's ring moves with the fragment and stays in
// its new clip, and focus on an element the new layout no longer places is
// dropped.
func TestSourceFocusFollowsReflow(t *testing.T) {
	ctx := context.Background()
	page := `<style>nthtml-fragment{padding:0} @media (max-width: 450px) { #gone { display: none } }</style>` +
		`<p>words before the formula that wrap differently at each width so it moves <nthtml-fragment name="goal"> after</p><p id="gone">wide only</p>`
	d, err := document.ParseWith(ctx, strings.NewReader(page), document.ParseOptions{
		Fragments: map[string]document.MathFragment{"goal": {MathML: `<math><mi id="s">SPOOFSPOOF</mi></math>`, IDPrefix: "g1-"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	r, err := d.Render(ctx, document.Options{Width: 300})
	if err != nil {
		t.Fatal(err)
	}
	t.Run("typeset", func(t *testing.T) {
		m := New(r)
		defer m.Close()
		m.SetReflowTypeset(true)
		m.SetSize(30, 10)
		if _, ok := m.ShowFocusSource("g1-s"); !ok {
			t.Fatal("g1-s not focusable")
		}
		before := m.sourceFocusBounds
		m.SetSize(60, 10)
		after, ok := m.result.AnchorBounds("g1-s")
		if !ok || after == before {
			t.Fatalf("precondition: the reflow did not move g1-s (%v, then %v %v)", before, after, ok)
		}
		if m.focusSourceID != "g1-s" || m.sourceFocusBounds != after {
			t.Errorf("after the reflow focus is %q at %v, want g1-s at its new bounds %v", m.focusSourceID, m.sourceFocusBounds, after)
		}
		var clip image.Rectangle
		for _, b := range m.result.Boxes {
			if b.SourceID == "g1-s" && !b.Clip.Empty() {
				clip = b.Clip
			}
		}
		m.FocusSource("")
		plain := m.focusOverlayImage()
		m.ShowFocusSource("g1-s")
		m.SetSize(30, 10)
		m.SetSize(60, 10)
		if n, p := focusChangedOutside(m.focusOverlayImage(), plain, clip, func(p image.Point) image.Point { return p }); n > 0 {
			t.Errorf("after the reflow the ring changed %d pixels outside the clip %v, first %v", n, clip, p)
		}
	})
	t.Run("tty", func(t *testing.T) {
		m := New(r)
		defer m.Close()
		m.SetLayoutMode(LayoutTTY)
		m.SetSize(60, 10)
		if _, ok := m.FocusSource("gone"); !ok {
			t.Fatal("gone not focusable at 60 columns")
		}
		m.SetSize(40, 10)
		if m.focusSourceID != "" {
			t.Errorf("focus %q survived a resize that leaves it unplaced", m.focusSourceID)
		}
		m.SetSize(60, 10)
		if _, ok := m.FocusSource("g1-s"); !ok {
			t.Fatal("g1-s not focusable")
		}
		m.SetSize(40, 10)
		ranges, _ := m.ttyResult.AnchorRanges("g1-s")
		if m.focusSourceID != "g1-s" || strings.Join(m.ttyLines, "\n") != m.ttyResult.ANSIHighlights(ranges) {
			t.Errorf("after the resize focus is %q and the highlight is not g1-s's new cells", m.focusSourceID)
		}
	})
}

// A background reflow of SetHTMLSource content keeps source focus on an
// element the new layout places, with its new bounds, instead of clearing it;
// replacing the page clears it, as before.
func TestSourceFocusFollowsHTMLReflow(t *testing.T) {
	page := `<style>nthtml-fragment{padding:0}</style><p>words before the formula that wrap differently at each width so it moves <nthtml-fragment name="goal"> after</p>`
	src := HTMLSource{HTML: page, Fragments: map[string]document.MathFragment{"goal": {MathML: `<math><mi id="s">SPOOFSPOOF</mi></math>`, IDPrefix: "g1-"}}}
	m := htmlModel(t, ModelOptions{})
	deliver(t, m, oneHTML(t, m.SetHTMLSource(src)))
	if _, ok := m.ShowFocusSource("g1-s"); !ok {
		t.Fatal("g1-s not focusable")
	}
	before := m.sourceFocusBounds
	msgs := collect(t, m.SetSize(60, 8))
	for _, msg := range msgs {
		deliver(t, m, msg)
	}
	after, ok := m.Result().AnchorBounds("g1-s")
	if !ok || after == before {
		t.Fatalf("precondition: the reflow did not move g1-s (%v, then %v %v)", before, after, ok)
	}
	if m.focusSourceID != "g1-s" || m.sourceFocusBounds != after {
		t.Errorf("after the reflow focus is %q at %v, want g1-s at %v", m.focusSourceID, m.sourceFocusBounds, after)
	}
	deliver(t, m, oneHTML(t, m.SetHTMLSource(HTMLSource{HTML: page, Fragments: src.Fragments, KeepView: true})))
	if m.focusSourceID != "" {
		t.Errorf("a new page kept source focus %q", m.focusSourceID)
	}
}
