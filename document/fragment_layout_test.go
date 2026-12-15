package document

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"strings"
	"sync"
	"testing"
	"time"
)

// spoofFragments try to paint, or be hit, outside their placeholder: negative
// mpadded/mspace offsets, a zero-width box wider content overflows, and
// content moved below a box with no height. Each comes twice: drawn from the
// math font, and with a character the math font lacks, which makes the token
// a text run that search, selection and text hit testing see.
var spoofFragments = func() []string {
	glyphs := []string{
		`<math><mpadded id="p" lspace="-80px" voffset="60px"><mi id="s">SPOOF</mi></mpadded></math>`,
		`<math><mspace id="p" width="-80px"/><mi id="s">SPOOF</mi></math>`,
		`<math><mpadded id="p" width="0"><mi id="s">SPOOFSPOOFSPOOF</mi></mpadded></math>`,
		`<math><mpadded id="p" voffset="-60px" height="0" depth="0"><mi id="s">SPOOF</mi></mpadded></math>`,
	}
	out := glyphs
	for _, m := range glyphs {
		out = append(out, strings.Replace(m, "SPOOF</mi>", "SPOOF\u507d</mi>", 1))
	}
	return out
}()

// phantom lays out like mathml and paints nothing, so a page rendered with it
// shows where the host content belongs when the fragment cannot escape.
func phantom(mathml string) string {
	open := mathml[:strings.Index(mathml, ">")+1]
	inner := strings.TrimSuffix(strings.TrimPrefix(mathml, open), "</math>")
	return open + "<mphantom>" + inner + "</mphantom></math>"
}

func renderFrag(t *testing.T, host string, frags map[string]MathFragment, width int) *Result {
	t.Helper()
	d, err := parseWith(host, frags, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	r, err := d.Render(context.Background(), Options{Width: width})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// box is the laid-out box of id.
func box(t *testing.T, r *Result, id string) image.Rectangle {
	t.Helper()
	b, ok := r.AnchorBounds(id)
	if !ok {
		t.Fatalf("AnchorBounds(%q) not found", id)
	}
	return b
}

// placeholderBox is the box of the placeholder with id: its padding box, as
// the tests that use it give placeholders no border.
func placeholderBox(t *testing.T, r *Result, id string) image.Rectangle {
	t.Helper()
	b, ok := findPlaceholderBox(r, id)
	if !ok {
		t.Fatalf("no %s box with id %q", fragmentTag, id)
	}
	return b
}

func findPlaceholderBox(r *Result, id string) (image.Rectangle, bool) {
	for _, b := range r.Boxes {
		if b.Tag == fragmentTag && b.Anchor == id {
			return b.Bounds, true
		}
	}
	return image.Rectangle{}, false
}

func pixelAt(r *Result, p image.Point) color.RGBA {
	if p.In(r.Image.Bounds()) {
		return r.Image.RGBAAt(p.X, p.Y)
	}
	return r.Background()
}

// inkOutside counts pixels outside rect that are not the page background.
func inkOutside(r *Result, rect image.Rectangle) int {
	n := 0
	b := r.Image.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if !image.Pt(x, y).In(rect) && r.Image.RGBAAt(x, y) != r.Background() {
				n++
			}
		}
	}
	return n
}

// changedOutside counts pixels outside rect where a and b differ; a pixel
// beyond one page counts as that page's background.
func changedOutside(a, b *Result, rect image.Rectangle) (int, image.Point) {
	n, first := 0, image.Point{-1, -1}
	u := a.Image.Bounds().Union(b.Image.Bounds())
	for y := u.Min.Y; y < u.Max.Y; y++ {
		for x := u.Min.X; x < u.Max.X; x++ {
			p := image.Pt(x, y)
			if !p.In(rect) && pixelAt(a, p) != pixelAt(b, p) {
				if n == 0 {
					first = p
				}
				n++
			}
		}
	}
	return n, first
}

// checkNoHitsOutside asserts that no point outside ph within 100px of it,
// nor any region or bounds the result reports, resolves to a fragment id
// (prefix g1-). Text hit testing is probed on a 2px grid, SourceAt, which
// rebuilds the text index on each call, on a grid of sourceStep.
func checkNoHitsOutside(t *testing.T, r *Result, ph image.Rectangle, sourceStep int, ids ...string) {
	t.Helper()
	const prefix = "g1-"
	area := ph.Inset(-100)
	if ph.Empty() {
		area = r.Bounds().Inset(-100) // no placeholder box: nothing may hit
	}
	idx := r.TextIndex()
	for y := area.Min.Y; y < area.Max.Y; y += 2 {
		for x := area.Min.X; x < area.Max.X; x += 2 {
			p := image.Pt(x, y)
			if p.In(ph) {
				continue
			}
			if id, ok := idx.HitSource(image.Rect(x, y, x+1, y+1)); ok && strings.HasPrefix(id, prefix) {
				t.Fatalf("TextIndex.HitSource(%v) = %q outside placeholder %v", p, id, ph)
			}
			if m, ok := idx.Hit(image.Rect(x, y, x+1, y+1)); ok && m.End > m.Start {
				if id, _ := idx.SourceAt(m.Start); strings.HasPrefix(id, prefix) {
					t.Fatalf("TextIndex.Hit(%v) = %v, fragment text of %q, outside placeholder %v", p, m, id, ph)
				}
			}
			if (x-area.Min.X)%sourceStep != 0 || (y-area.Min.Y)%sourceStep != 0 {
				continue
			}
			if id, ok := r.SourceAt(p); ok && strings.HasPrefix(id, prefix) {
				t.Fatalf("SourceAt(%v) = %q outside placeholder %v", p, id, ph)
			}
		}
	}
	for _, id := range ids {
		if b, ok := r.AnchorBounds(id); ok && !b.In(ph) {
			t.Errorf("AnchorBounds(%q) = %v outside placeholder %v", id, b, ph)
		}
		if p, ok := r.Fragment("#" + id); ok && !p.In(ph) {
			t.Errorf("Fragment(#%s) = %v outside placeholder %v", id, p, ph)
		}
	}
	for _, run := range idx.Runs {
		if strings.HasPrefix(run.SourceID, prefix) && !run.Bounds.In(ph) {
			t.Errorf("text run %q %v outside placeholder %v", idx.Text[run.Start:run.End], run.Bounds, ph)
		}
	}
	for _, m := range idx.Search("SPOOF") {
		regions := idx.Regions(m.Start, m.End)
		if len(regions) == 0 {
			t.Errorf("search finds SPOOF at %v where nothing of it is shown", m)
		}
		for _, reg := range regions {
			if !reg.In(ph) {
				t.Errorf("TextIndex region %v for SPOOF outside placeholder %v", reg, ph)
			}
		}
	}
}

func TestFragmentClipPaint(t *testing.T) {
	// The placeholder has a fixed size here, so the page with an empty
	// fragment lays out identically and any other change is an escape. The
	// badges are tall enough for a 60px offset to land on them.
	const blockHost = `<style>.badge{display:block;background:#0a0;color:#fff;height:70px} #ph{display:block;width:120px;height:30px}%s</style>
<div class="badge" id="top">verified</div><nthtml-fragment id="ph" name="goal"><div class="badge" id="bottom">verified</div>`
	// Default sizing between two inline badges; the phantom page lays out
	// identically.
	const inlineHost = `<style>.badge{background:#0a0;color:#fff}%s</style>
<p><span class="badge" id="b1">verified</span> <nthtml-fragment id="ph" name="goal"> <span class="badge" id="b2">verified</span></p>`
	for _, layout := range []string{"block", "inline"} {
		for _, extra := range []string{"", " nthtml-fragment{overflow:visible}"} {
			for i, m := range spoofFragments {
				t.Run(fmt.Sprintf("%s/%d/%q", layout, i, extra), func(t *testing.T) {
					host, base := fmt.Sprintf(blockHost, extra), `<math></math>`
					if layout == "inline" {
						host, base = fmt.Sprintf(inlineHost, extra), phantom(m)
					}
					spoof, other := renderFrag(t, host, goalFragments(m), 300), renderFrag(t, host, goalFragments(base), 300)
					ph := placeholderBox(t, spoof, "ph")
					if n, p := changedOutside(spoof, other, ph); n > 0 {
						t.Errorf("%d pixels changed outside placeholder %v, first %v", n, ph, p)
					}
				})
			}
		}
	}
}

func TestFragmentClipHits(t *testing.T) {
	const host = `<style>.badge{background:#0a0;color:#fff}</style>
<p><span class="badge" id="b1">verified</span></p><p><nthtml-fragment id="ph" name="goal"></p><p><span class="badge" id="b2">verified</span></p>`
	found := false
	for i, m := range spoofFragments {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			r := renderFrag(t, host, goalFragments(m), 300)
			ph := placeholderBox(t, r, "ph")
			checkNoHitsOutside(t, r, ph, 2, "g1-p", "g1-s")
			if len(r.TextIndex().Search("SPOOF")) > 0 {
				found = true
			}
			// Page breaks do not move for ink that is clipped away.
			ghost := renderFrag(t, host, goalFragments(phantom(m)), 300)
			for limit := 4; limit < r.Bounds().Dy(); limit += 2 {
				if a, b := r.PageBreak(0, limit), ghost.PageBreak(0, limit); a != b && (a < ph.Min.Y || a > ph.Max.Y) {
					t.Errorf("PageBreak(0, %d) = %d, %d with a phantom fragment", limit, a, b)
				}
			}
		})
	}
	if !found {
		t.Error("no spoof fragment left any searchable text; the TextIndex checks were vacuous")
	}

	// A host link around the placeholder hits only inside it.
	r := renderFrag(t, `<p><a href="https://example.com/x"><nthtml-fragment id="ph" name="goal"></a></p>`, goalFragments(spoofFragments[6]), 300)
	ph := placeholderBox(t, r, "ph")
	for _, link := range r.Links {
		for _, reg := range link.Regions {
			if !reg.In(ph) {
				t.Errorf("link region %v outside placeholder %v", reg, ph)
			}
		}
	}
	checkNoHitsOutside(t, r, ph, 2, "g1-s")
	for y := ph.Min.Y - 100; y < ph.Max.Y+100; y += 2 {
		for x := ph.Min.X - 100; x < ph.Max.X+100; x += 2 {
			if p := image.Pt(x, y); !p.In(ph) {
				if link, ok := r.LinkAt(p); ok {
					t.Fatalf("LinkAt(%v) = %q outside placeholder %v", p, link.Href, ph)
				}
			}
		}
	}
}

func TestFragmentDefaultPaddingKeepsOrdinaryInk(t *testing.T) {
	type inkMap map[image.Point]color.RGBA
	// ink is what page paints that blank does not, relative to the top left
	// of that ink: a block formula's root box is the whole line, so the root
	// box origin does not place the formula.
	ink := func(t *testing.T, page, blank *Result) inkMap {
		t.Helper()
		changed := map[image.Point]color.RGBA{}
		var bbox image.Rectangle
		u := page.Image.Bounds().Union(blank.Image.Bounds())
		for y := u.Min.Y; y < u.Max.Y; y++ {
			for x := u.Min.X; x < u.Max.X; x++ {
				p := image.Pt(x, y)
				if c := pixelAt(page, p); c != pixelAt(blank, p) {
					changed[p] = c
					bbox = bbox.Union(image.Rect(x, y, x+1, y+1))
				}
			}
		}
		out := inkMap{}
		for p, c := range changed {
			out[p.Sub(bbox.Min)] = c
		}
		return out
	}
	cases := []struct{ name, mathml, empty string }{
		{"italic", `<math><mi>f</mi><mo>+</mo><mi>j</mi></math>`, `<math></math>`},
		{"large operator", `<math display="block"><mo>∑</mo></math>`, `<math display="block"></math>`},
		{"radical", `<math><msqrt><mi>x</mi></msqrt></math>`, `<math></math>`},
	}
	// The widest overhangs measured for FragmentDefaultPadding: these lose
	// ink at some size under any smaller padding.
	for _, v := range []string{"", ` mathvariant="bold-italic"`, ` mathvariant="script"`, ` mathvariant="bold-script"`, ` mathvariant="fraktur"`} {
		for _, c := range "WY" {
			cases = append(cases, struct{ name, mathml, empty string }{fmt.Sprintf("%c%s", c, v), fmt.Sprintf(`<math><mi%s>%c</mi></math>`, v, c), `<math></math>`})
		}
	}
	for _, size := range []int{8, 10, 11, 12, 13, 14, 15, 16, 18, 20, 22, 24, 32, 48} {
		for _, tc := range cases {
			t.Run(fmt.Sprintf("%dpx/%s", size, tc.name), func(t *testing.T) {
				// The room around the formula keeps the page edge from
				// cutting ink.
				page := fmt.Sprintf(`<div style="padding:24px;font-size:%dpx">%%s</div>`, size)
				const w = 300
				frag := ink(t, renderFrag(t, fmt.Sprintf(page, `<nthtml-fragment name="goal">`), goalFragments(tc.mathml), w), renderFrag(t, fmt.Sprintf(page, `<nthtml-fragment name="goal">`), goalFragments(tc.empty), w))
				direct := ink(t, renderFrag(t, fmt.Sprintf(page, tc.mathml), nil, w), renderFrag(t, fmt.Sprintf(page, tc.empty), nil, w))
				if len(direct) == 0 {
					t.Fatal("direct MathML painted nothing")
				}
				missing, extra := 0, 0
				for p, c := range direct {
					if frag[p] != c {
						missing++
					}
				}
				for p := range frag {
					if _, ok := direct[p]; !ok {
						extra++
					}
				}
				if missing > 0 || extra > 0 {
					t.Errorf("fragment ink differs from direct MathML: %d of %d pixels missing or changed, %d extra", missing, len(direct), extra)
				}
			})
		}
	}
}

func TestFragmentHostDecorationWithPadding(t *testing.T) {
	const host = `<style>#g1-e,#g1-l{padding:1px 4px;border:1px solid #f00} nthtml-fragment{padding:2px 5px}</style><nthtml-fragment id="ph" name="goal">`
	r := renderFrag(t, host, goalFragments(`<math><mi id="e">x</mi><mo>+</mo><mi id="l">y</mi></math>`), 200)
	red := color.RGBA{255, 0, 0, 255}
	for _, id := range []string{"g1-e", "g1-l"} {
		var border image.Rectangle
		for _, b := range r.Boxes {
			if b.Anchor == id {
				border = b.Bounds
				break
			}
		}
		if border.Dx() < 3 || border.Dy() < 3 {
			t.Fatalf("%s border box %v", id, border)
		}
		edges := map[string]image.Rectangle{
			"top":    image.Rect(border.Min.X, border.Min.Y, border.Max.X, border.Min.Y+1),
			"bottom": image.Rect(border.Min.X, border.Max.Y-1, border.Max.X, border.Max.Y),
			"left":   image.Rect(border.Min.X, border.Min.Y, border.Min.X+1, border.Max.Y),
			"right":  image.Rect(border.Max.X-1, border.Min.Y, border.Max.X, border.Max.Y),
		}
		for side, e := range edges {
			for y := e.Min.Y; y < e.Max.Y; y++ {
				for x := e.Min.X; x < e.Max.X; x++ {
					if c := pixelAt(r, image.Pt(x, y)); c != red {
						t.Fatalf("%s %s border pixel (%d,%d) = %v, want red (border %v, placeholder %v)", id, side, x, y, c, border, placeholderBox(t, r, "ph"))
					}
				}
			}
		}
	}
}

func TestFragmentDisplayDefaults(t *testing.T) {
	const m = `<math><msup><mi id="e">x</mi><mn>2</mn></msup></math>`
	const sentence = `<p id="p"><span id="let">Let</span> <nthtml-fragment id="ph" name="goal"> <span id="be">be</span> given.</p>`
	textBaseline := func(t *testing.T, r *Result, text string) int {
		t.Helper()
		for _, b := range r.Boxes {
			if b.Tag == "text" && b.Text == text {
				return b.Bounds.Min.Y + b.Baseline
			}
		}
		t.Fatalf("no text box %q", text)
		return 0
	}

	t.Run("inline", func(t *testing.T) {
		r := renderFrag(t, sentence, goalFragments(m), 400)
		ph, p, let, be := placeholderBox(t, r, "ph"), box(t, r, "p"), box(t, r, "let"), box(t, r, "be")
		if let.Min.Y != be.Min.Y || !(let.Max.X <= ph.Min.X && ph.Max.X <= be.Min.X) {
			t.Fatalf("placeholder %v is not between Let %v and be %v on one line", ph, let, be)
		}
		if !ph.In(p) || ph.Max.Y <= let.Min.Y || ph.Min.Y >= let.Max.Y {
			t.Fatalf("placeholder %v leaves the text line (Let %v, paragraph %v)", ph, let, p)
		}
		// The formula sits on the text baseline as the same MathML does
		// when written directly.
		direct := renderFrag(t, strings.Replace(sentence, `<nthtml-fragment id="ph" name="goal">`, strings.Replace(m, `id="e"`, `id="g1-e"`, 1), 1), nil, 400)
		got := box(t, r, "g1-e").Min.Y - textBaseline(t, r, "Let")
		want := box(t, direct, "g1-e").Min.Y - textBaseline(t, direct, "Let")
		if got != want {
			t.Errorf("x sits %d px from the text baseline, %d when written directly", got, want)
		}
	})

	t.Run("block attribute", func(t *testing.T) {
		for _, f := range []map[string]MathFragment{
			goalFragments(strings.Replace(m, "<math>", `<math display="block">`, 1)),
			{"goal": {MathML: m, IDPrefix: "g1-", Display: "block"}},
		} {
			r := renderFrag(t, sentence, f, 400)
			ph, p, be := placeholderBox(t, r, "ph"), box(t, r, "p"), box(t, r, "be")
			if ph.Min.X != p.Min.X || ph.Dx() != p.Dx() || be.Min.Y < ph.Max.Y {
				t.Errorf("block fragment box %v is not a full-width block in %v above %v", ph, p, be)
			}
		}
	})

	t.Run("host display", func(t *testing.T) {
		r := renderFrag(t, `<style>nthtml-fragment{display:block}</style>`+sentence, goalFragments(m), 400)
		ph, p, let, be := placeholderBox(t, r, "ph"), box(t, r, "p"), box(t, r, "let"), box(t, r, "be")
		if ph.Dx() != p.Dx() || let.Max.Y > ph.Min.Y || be.Min.Y < ph.Max.Y {
			t.Errorf("host display:block not honoured: placeholder %v, paragraph %v, Let %v, be %v", ph, p, let, be)
		}
	})

	t.Run("plain Parse", func(t *testing.T) {
		d, err := Parse(context.Background(), strings.NewReader(sentence), Limits{})
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range renderWidth(t, d, Options{}).Boxes {
			if b.Tag == fragmentTag {
				t.Fatalf("an inert placeholder got a box %v", b.Bounds)
			}
		}
	})
}

func TestFragmentWidthNotCutAtPaneEdge(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("<math>")
	for i := range 40 {
		fmt.Fprintf(&sb, `<mi id="x%d">x</mi><mo>+</mo>`, i)
	}
	sb.WriteString("</math>")
	m := sb.String()
	const host = `<p><nthtml-fragment id="ph" name="goal"></p>`

	r := renderFrag(t, host, goalFragments(m), 200)
	ph := placeholderBox(t, r, "ph")
	var root, last image.Rectangle
	for _, b := range r.Boxes {
		if b.Tag == "math" && b.MathDepth == 1 {
			root = b.Bounds
		}
		if b.Anchor == "g1-x39" {
			last = b.Bounds
		}
	}
	if ph.Dx() < root.Dx() || root.Dx() <= 200 {
		t.Fatalf("placeholder %v narrower than its formula %v", ph, root)
	}
	if got, ok := r.AnchorBounds("g1-x39"); !ok || got != last {
		t.Errorf("last term bounds %v %v, laid out at %v: cut", got, ok, last)
	}
	for _, op := range r.ops {
		if op.box.SourceID == "g1-x39" && !op.box.Clip.Empty() && !op.box.Bounds.In(op.box.Clip) {
			t.Errorf("last term %s %v clipped to %v", op.box.Tag, op.box.Bounds, op.box.Clip)
		}
	}
	direct := renderFrag(t, strings.Replace(host, `<nthtml-fragment id="ph" name="goal">`, m, 1), nil, 200)
	if r.Bounds().Dx() != direct.Bounds().Dx() {
		t.Errorf("page %v, %v with the MathML written directly", r.Bounds(), direct.Bounds())
	}

	// A block fragment's box grows past the pane to hold its formula.
	r = renderFrag(t, host, map[string]MathFragment{"goal": {MathML: m, IDPrefix: "g1-", Display: "block"}}, 200)
	ph = placeholderBox(t, r, "ph")
	for _, b := range r.Boxes {
		if b.Anchor == "g1-x39" {
			last = b.Bounds
		}
	}
	if got, ok := r.AnchorBounds("g1-x39"); !ok || got != last || !last.In(ph) {
		t.Errorf("block: last term bounds %v %v, laid out at %v, placeholder %v: cut", got, ok, last, ph)
	}

	// Intrinsic widths stop at 4096px; a wider formula still fits its box.
	sb.Reset()
	sb.WriteString("<math>")
	for range 200 {
		sb.WriteString(`<mi>x</mi><mo>+</mo>`)
	}
	sb.WriteString(`<mi id="end">y</mi></math>`)
	r = renderFrag(t, host, goalFragments(sb.String()), 400)
	ph = placeholderBox(t, r, "ph")
	for _, b := range r.Boxes {
		if b.Tag == "math" && b.MathDepth == 1 {
			root = b.Bounds
		}
	}
	if root.Dx() <= 4096 || !root.In(ph) {
		t.Errorf("formula %v (want wider than 4096px) does not fit placeholder %v", root, ph)
	}
	if _, ok := r.AnchorBounds("g1-end"); !ok {
		t.Error("the last term of a formula wider than 4096px is clipped away")
	}

	// A host max-width bounds the placeholder and the clip cuts the formula.
	r = renderFrag(t, `<style>nthtml-fragment{max-width:100px;padding:0}</style>`+host, goalFragments(m), 200)
	ph = placeholderBox(t, r, "ph")
	edge := ph.Min.X + 100
	if ph.Max.X > edge {
		t.Fatalf("placeholder %v wider than max-width 100px", ph)
	}
	if n := inkOutside(r, image.Rect(-1<<20, -1<<20, edge, 1<<20)); n > 0 {
		t.Errorf("%d pixels painted right of x=%d", n, edge)
	}
	checkNoHitsOutside(t, r, ph, 2, "g1-x39")
	if _, ok := r.AnchorBounds("g1-x39"); ok {
		t.Error("the clipped-away last term still has bounds")
	}
}

func TestFragmentMaxHeightKeepsHostContentInPlace(t *testing.T) {
	const host = `<style>nthtml-fragment{display:block;max-height:40px}</style><nthtml-fragment id="ph" name="goal"><p id="after">after</p>`
	big := renderFrag(t, host, goalFragments(`<math><mpadded height="2000px"><mi id="s">x</mi></mpadded></math>`), 300)
	small := renderFrag(t, host, goalFragments(`<math><mi id="s">x</mi></math>`), 300)
	a, b := box(t, big, "after").Min.Y, box(t, small, "after").Min.Y
	if a < b || a > b+40 {
		t.Errorf("following paragraph at y=%d, %d with a small fragment", a, b)
	}
	// Inline, the formula's baseline stays within the box, so the line grows
	// by no more than the placeholder's height.
	const inline = `<style>nthtml-fragment{max-height:20px}</style><p><span id="x">x</span> <nthtml-fragment id="ph" name="goal"></p><p id="after">after</p>`
	big = renderFrag(t, inline, goalFragments(`<math><mpadded height="2000px"><mi id="s">x</mi></mpadded></math>`), 300)
	small = renderFrag(t, inline, goalFragments(`<math><mi id="s">x</mi></math>`), 300)
	a, b = box(t, big, "after").Min.Y, box(t, small, "after").Min.Y
	if ph := placeholderBox(t, big, "ph"); a < b || a > b+ph.Dy() {
		t.Errorf("inline: following paragraph at y=%d, %d with a small fragment (placeholder %v)", a, b, ph)
	}
	alone := renderFrag(t, `<style>nthtml-fragment{display:block;max-height:40px}</style><nthtml-fragment id="ph" name="goal">`, goalFragments(`<math><mpadded height="2000px" depth="2000px"><mi id="s">x</mi></mpadded></math>`), 300)
	ph := placeholderBox(t, alone, "ph")
	if n := inkOutside(alone, ph); n > 0 {
		t.Errorf("%d fragment pixels painted outside placeholder %v", n, ph)
	}
	if alone.Bounds().Max.Y > ph.Max.Y+16 {
		t.Errorf("page %v grows past the placeholder %v", alone.Bounds(), ph)
	}
	checkNoHitsOutside(t, alone, ph, 2, "g1-s")
}

func TestFragmentInStructuralContexts(t *testing.T) {
	contexts := []struct {
		name, host string
		display    string
		siblings   []string
	}{
		{"table cell", `<table><tr><td id="c1">left</td><td><nthtml-fragment id="ph" name="goal"></td><td id="c3">right</td></tr></table><p id="after">after</p>`, "", []string{"c1", "c3", "after"}},
		{"flex item", `<div style="display:flex"><span id="i1">left</span><nthtml-fragment id="ph" name="goal"><span id="i3">right</span></div><p id="after">after</p>`, "", []string{"i1", "i3", "after"}},
		{"grid item", `<div style="display:grid;grid-template-columns:auto auto auto"><span id="i1">left</span><nthtml-fragment id="ph" name="goal"><span id="i3">right</span></div><p id="after">after</p>`, "", []string{"i1", "i3", "after"}},
		{"list item", `<ul><li id="l1">first</li><li><nthtml-fragment id="ph" name="goal"> <span id="tail">tail</span></li><li id="l3">third</li></ul>`, "", []string{"l1", "tail", "l3"}},
		{"block in paragraph", `<p><span id="before">before</span> <nthtml-fragment id="ph" name="goal"> <span id="tail">after</span></p><p id="next">next</p>`, "block", []string{"before", "tail", "next"}},
		{"bordered span", `<p><span id="sp" style="border:1px solid #00f;padding:0 3px">left <nthtml-fragment id="ph" name="goal"> right</span> <span id="tail">tail</span></p>`, "", []string{"sp", "tail"}},
		{"inline in justified paragraph", `<p style="text-align:justify;width:260px"><span id="w1">one two three four five</span> <nthtml-fragment id="ph" name="goal"> <span id="w2">six seven eight nine ten eleven twelve thirteen</span></p>`, "", []string{"w1", "w2"}},
		// Neighbouring host text with no id of its own: nothing but the
		// fragment's own runs may resolve to a fragment id.
		{"caption", `<table><caption>cap <nthtml-fragment id="ph" name="goal"> tail</caption><tr><td>cell</td></tr></table><p id="after">after</p>`, "", []string{"after"}},
		{"th", `<table><tr><th>head <nthtml-fragment id="ph" name="goal"> more</th><th>other</th></tr></table><p id="after">after</p>`, "", []string{"after"}},
		{"label", `<p><label>lbl <nthtml-fragment id="ph" name="goal"></label> tail</p><p id="after">after</p>`, "", []string{"after"}},
		{"legend", `<fieldset><legend>leg <nthtml-fragment id="ph" name="goal"> end</legend>body</fieldset><p id="after">after</p>`, "", []string{"after"}},
		{"summary", `<details open><summary>sum <nthtml-fragment id="ph" name="goal"> end</summary>body</details><p id="after">after</p>`, "", []string{"after"}},
		{"sup", `<p>a<sup>s <nthtml-fragment id="ph" name="goal"> t</sup> b</p><p id="after">after</p>`, "", []string{"after"}},
		{"plain paragraph", `<p>plain <nthtml-fragment id="ph" name="goal"> text</p><p id="after">after</p>`, "", []string{"after"}},
	}
	for _, c := range contexts {
		for i, m := range spoofFragments {
			t.Run(fmt.Sprintf("%s/%d", c.name, i), func(t *testing.T) {
				f := map[string]MathFragment{"goal": {MathML: m, IDPrefix: "g1-", Display: c.display}}
				g := map[string]MathFragment{"goal": {MathML: phantom(m), IDPrefix: "g1-", Display: c.display}}
				spoof, ghost := renderFrag(t, c.host, f, 400), renderFrag(t, c.host, g, 400)
				checkSameHostLayout(t, spoof, ghost, c.siblings...)
			})
		}
	}
}

// checkSameHostLayout asserts that spoof, a page with a spoof fragment, and
// ghost, the same page with its phantom, place the placeholder and the host
// elements ids alike and differ in no pixel outside the placeholder, and that
// nothing outside the placeholder hits the fragment.
func checkSameHostLayout(t *testing.T, spoof, ghost *Result, ids ...string) {
	t.Helper()
	ph := placeholderBox(t, spoof, "ph")
	if gph := placeholderBox(t, ghost, "ph"); gph != ph {
		t.Fatalf("placeholder %v, %v with a phantom fragment", ph, gph)
	}
	for _, id := range ids {
		if a, b := box(t, spoof, id), box(t, ghost, id); a != b {
			t.Errorf("%s at %v, %v with a phantom fragment", id, a, b)
		}
	}
	if n, p := changedOutside(spoof, ghost, ph); n > 0 {
		t.Errorf("%d pixels changed outside placeholder %v, first %v", n, ph, p)
	}
	checkNoHitsOutside(t, spoof, ph, 12, "g1-p", "g1-s")
}

// Host CSS that moves fragment nodes, or the placeholder itself, cannot carry
// fragment content outside the placeholder.
func TestFragmentClipUnderHostLayout(t *testing.T) {
	const body = `<p><span id="b1">verified</span></p><div id="wrap"><nthtml-fragment id="ph" name="goal"></div><p><span id="b2">verified</span></p>`
	for _, css := range []string{
		`#g1-s{position:relative;top:40px;left:-60px}`,
		`#g1-s{position:absolute;top:0;left:0}`,
		`#g1-s{display:block}`,
		`#g1-s{float:left}`,
		`#g1-s::after{content:"XXXXXXXX";position:relative;top:40px}`,
		`#g1-s::after{content:"XXXXXXXX";position:absolute;top:0;left:0}`,
		`#g1-s{display:block} #g1-s::after{content:"XXXXXXXX";position:absolute;top:0;left:0}`,
		`#ph{position:relative;top:7px;left:9px}`,
		`#ph{float:right}`,
		`#ph{position:absolute;top:30px;left:30px}`,
		`#wrap{overflow:hidden;width:30px;height:12px}`,
		`#wrap{text-align:center}`,
	} {
		for i, m := range spoofFragments {
			t.Run(fmt.Sprintf("%s/%d", css, i), func(t *testing.T) {
				host := "<style>" + css + "</style>" + body
				checkSameHostLayout(t, renderFrag(t, host, goalFragments(m), 300), renderFrag(t, host, goalFragments(phantom(m)), 300), "b1", "b2")
			})
		}
	}
	// As a flex container the placeholder makes its formula a flex item,
	// which is blockified and laid out as a block, not as math, so the
	// phantom page is sized differently: nothing follows the placeholder.
	for i, m := range spoofFragments {
		t.Run(fmt.Sprintf("inline-flex/%d", i), func(t *testing.T) {
			host := `<style>#ph{display:inline-flex}</style><p><span id="b1">verified</span></p><nthtml-fragment id="ph" name="goal">`
			spoof, ghost := renderFrag(t, host, goalFragments(m), 300), renderFrag(t, host, goalFragments(phantom(m)), 300)
			ph := placeholderBox(t, spoof, "ph")
			if n, p := changedOutside(spoof, ghost, ph); n > 0 {
				t.Errorf("%d pixels changed outside placeholder %v, first %v", n, ph, p)
			}
			checkNoHitsOutside(t, spoof, ph, 12, "g1-p", "g1-s")
		})
	}
}

// No host rule on the placeholder itself can turn the clip off: whatever its
// display, position, float or visibility, either it makes a box that clips
// the fragment, or nothing of the fragment shows or is hit.
func TestFragmentClipUnderPlaceholderCSS(t *testing.T) {
	const page = `<style>.badge{background:#0a0;color:#fff} %s</style>
<p><span class="badge" id="b1">verified verified verified</span></p>
<p style="padding-left:100px" id="mid">x %s y</p>
<p><span class="badge" id="b2">verified verified verified</span></p>`
	const plain = `<nthtml-fragment id="ph" name="goal">`
	rules := []string{
		// Every display value the engine parses, keywords included, and
		// values it does not parse.
		"display:inline", "display:contents", "display:inline math", "display:math", "display:block math",
		"display:inline flow", "display:block flow", "display:flow-root", "display:ruby", "display:run-in",
		"display:list-item", "display:block", "display:inline-block", "display:flex", "display:inline-flex",
		"display:grid", "display:inline-grid", "display:table", "display:inline-table", "display:table-row",
		"display:table-cell", "display:table-row-group", "display:table-header-group", "display:table-column",
		"display:table-caption", "display:-webkit-box", "display:-webkit-inline-box", "display:block table",
		"display:inline table", "display:inline flex", "display:inline grid", "display:initial", "display:unset",
		"display:revert", "display:inherit", "display:bogus", "display:none",
		// Positioning, floats and visibility, alone and with an inline display.
		"position:static", "position:relative;top:9px;left:-30px", "position:absolute;top:0;left:0",
		"position:fixed;top:0;left:0", "position:sticky;top:0", "position:absolute;display:inline",
		"position:relative;display:inline;top:-40px", "float:left", "float:right", "float:left;display:contents",
		"visibility:hidden", "visibility:collapse", "opacity:0", "z-index:-1;position:relative",
		"transform:translateX(100%)", "position:absolute;transform:translateX(100%)", "content-visibility:hidden",
		"overflow:visible", "overflow:scroll", "-webkit-line-clamp:1", "white-space:pre",
	}
	type variant struct{ name, css, markup string }
	var variants []variant
	for _, r := range rules {
		css := "#ph{" + r + "}"
		if strings.Contains(r, "flex") || strings.Contains(r, "grid") {
			// The formula becomes a flex or grid item, blockified to a
			// block rather than block math, so its phantom sizes the
			// placeholder differently; a fixed size keeps the pages alike.
			css = "#ph{" + r + ";width:120px;height:30px}"
		}
		variants = append(variants, variant{r, css, plain})
	}
	variants = append(variants,
		// inherit from an inline parent.
		variant{"display:inherit in span", "#ph{display:inherit}", `<span>a ` + plain + ` b</span>`},
		variant{"hidden attribute", "", `<nthtml-fragment id="ph" name="goal" hidden>`},
		// The placeholder as a pseudo-element host.
		variant{"::before block", `#ph::before{content:"X";display:block}`, plain},
		variant{"::after absolute", `#ph::after{content:"Y";position:absolute;top:0;left:0}`, plain},
		variant{"::before inline display", `#ph{display:inline} #ph::before{content:"X"}`, plain},
	)
	for _, v := range variants {
		for _, i := range []int{0, 2, 3, 4, 6} {
			m := spoofFragments[i]
			t.Run(fmt.Sprintf("%s/%d", v.name, i), func(t *testing.T) {
				host := fmt.Sprintf(page, v.css, v.markup)
				spoof, ghost := renderFrag(t, host, goalFragments(m), 400), renderFrag(t, host, goalFragments(phantom(m)), 400)
				if _, ok := findPlaceholderBox(spoof, "ph"); ok {
					checkSameHostLayout(t, spoof, ghost, "b1", "b2")
					return
				}
				if n, p := changedOutside(spoof, ghost, image.Rectangle{}); n > 0 {
					t.Errorf("no placeholder box, yet %d pixels changed, first %v", n, p)
				}
				checkNoHitsOutside(t, spoof, image.Rectangle{}, 12, "g1-p", "g1-s")
			})
		}
	}
}

func TestFragmentDocumentConcurrentRender(t *testing.T) {
	d, err := parseWith(`<p>badge</p><nthtml-fragment name="goal"><p>after</p>`, goalFragments(spoofFragments[0]), Limits{})
	if err != nil {
		t.Fatal(err)
	}
	widths := []int{300, 500}
	results := make([][2][]byte, len(widths))
	for run := range 2 {
		var wg sync.WaitGroup
		errs := make([]error, len(widths))
		for i, w := range widths {
			wg.Add(1)
			go func() {
				defer wg.Done()
				r, err := d.Render(context.Background(), Options{Width: w})
				if err != nil {
					errs[i] = err
					return
				}
				results[i][run] = r.Image.Pix
			}()
		}
		wg.Wait()
		for _, err := range errs {
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	for i, w := range widths {
		if string(results[i][0]) != string(results[i][1]) {
			t.Errorf("width %d renders differ between runs", w)
		}
	}
}

// A fragment run owns only the offsets inside it: host text with no id of its
// own beside a fragment never resolves to the fragment's id through
// TextIndex.SourceAt, in pixel or terminal layout.
func TestTextIndexSourceAtKeepsFragmentRunsToThemselves(t *testing.T) {
	const word = "lbl"
	r := renderFrag(t, `<label>`+word+` <nthtml-fragment id="ph" name="goal"></label>`, goalFragments(spoofFragments[5]), 300)
	idx := r.TextIndex()
	off := strings.Index(idx.Text, word)
	if off < 0 {
		t.Fatalf("%q not in %q", word, idx.Text)
	}
	if !strings.Contains(idx.Text, "SPOOF") {
		t.Fatalf("the spoof fragment left no text run in %q; the test is vacuous", idx.Text)
	}
	var run TextRun
	for _, rn := range idx.Runs {
		if off >= rn.Start && off < rn.End {
			run = rn
		}
	}
	m, ok := idx.Hit(image.Rect(run.Bounds.Min.X, run.Bounds.Min.Y, run.Bounds.Min.X+1, run.Bounds.Min.Y+1))
	if !ok || m.Start != off {
		t.Fatalf("Hit on %q = %v %v, want offset %d", word, m, ok, off)
	}
	for o := off; o < off+len(word); o++ {
		if id, _ := idx.SourceAt(o); strings.HasPrefix(id, "g1-") {
			t.Errorf("TextIndex.SourceAt(%d) on host %q = fragment id %q", o, idx.Text[off:off+len(word)], id)
		}
	}
	// Fragment text is still the fragment's.
	if s := strings.Index(idx.Text, "SPOOF"); s >= 0 {
		if id, ok := idx.SourceAt(s); !ok || id != "g1-s" {
			t.Errorf("TextIndex.SourceAt(%d) on fragment text = %q %v, want g1-s", s, id, ok)
		}
	}

	d, err := parseWith(`<p>one <nthtml-fragment name="a"> two <nthtml-fragment name="b"> three</p>`, map[string]MathFragment{
		"a": {MathML: `<math><mi id="e">alpha</mi></math>`, IDPrefix: "a-"},
		"b": {MathML: `<math><mi id="e">beta</mi></math>`, IDPrefix: "b-"},
	}, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	tty, err := d.TTYLayout(context.Background(), 60)
	if err != nil {
		t.Fatal(err)
	}
	tidx := tty.TextIndex()
	for _, w := range []string{"one", "two", "three"} {
		o := strings.Index(tidx.Text, w)
		for i := o; i < o+len(w); i++ {
			if id, _ := tidx.SourceAt(i); strings.HasPrefix(id, "a-") || strings.HasPrefix(id, "b-") {
				t.Errorf("TTY TextIndex.SourceAt(%d) on host %q = fragment id %q", i, w, id)
			}
		}
	}
	for w, want := range map[string]string{"alpha": "a-e", "beta": "b-e"} {
		if id, ok := tidx.SourceAt(strings.Index(tidx.Text, w)); !ok || id != want {
			t.Errorf("TTY TextIndex.SourceAt on %q = %q %v, want %q", w, id, ok, want)
		}
	}
}

// Regions gives a selected character at least 1px of width; at the edge of a
// fragment's placeholder that pixel would lie outside it.
func TestTextIndexRegionsStayInPlaceholder(t *testing.T) {
	clip := image.Rect(0, 0, 4, 10)
	idx := &TextIndex{Text: "ab", Runs: []TextRun{{Start: 0, End: 2, Bounds: clip, CharX: []int{4, 4}, SourceID: "g1-s", clip: clip}}}
	for _, reg := range idx.Regions(1, 2) {
		if !reg.In(clip) {
			t.Errorf("region %v outside placeholder %v", reg, clip)
		}
	}
}

// merrorBanner is a fragment that would draw an error box of its own.
const merrorBanner = `<math display="block"><merror><mtext>⚠ PROOF REJECTED BY KERNEL</mtext></merror></math>`

// colorCount counts the pixels of r inside rect that are exactly c.
func colorCount(r *Result, rect image.Rectangle, c color.RGBA) int {
	n := 0
	b := rect.Intersect(r.Image.Bounds())
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if r.Image.RGBAAt(x, y) == c {
				n++
			}
		}
	}
	return n
}

// A fragment's merror brings no colour, border, background or terminal frame
// of its own: it renders as a plain mrow unless host CSS styles it. Host CSS
// still reaches it, and host-written merror keeps its built-in style.
func TestFragmentMerrorIsUnstyled(t *testing.T) {
	const host = `<p>before</p><nthtml-fragment id="ph" name="goal"><p>after</p>`
	asMrow := strings.NewReplacer("<merror>", "<mrow>", "</merror>", "</mrow>").Replace(merrorBanner)
	red, yellow := color.RGBA{255, 0, 0, 255}, color.RGBA{255, 255, 224, 255}
	tty := func(page, mathml string) string {
		t.Helper()
		d, err := parseWith(page, goalFragments(mathml), Limits{})
		if err != nil {
			t.Fatal(err)
		}
		res, err := d.TTYLayout(context.Background(), 60)
		if err != nil {
			t.Fatal(err)
		}
		return res.Text
	}

	merr, mrow := renderFrag(t, host, goalFragments(merrorBanner), 400), renderFrag(t, host, goalFragments(asMrow), 400)
	if merr.Image.Bounds() != mrow.Image.Bounds() || string(merr.Image.Pix) != string(mrow.Image.Pix) {
		n, p := changedOutside(merr, mrow, image.Rectangle{})
		t.Errorf("fragment merror paints %d pixels unlike the same content in mrow, first %v (red %d, light yellow %d)", n, p, colorCount(merr, merr.Bounds(), red), colorCount(merr, merr.Bounds(), yellow))
	}
	if a, b := tty(host, merrorBanner), tty(host, asMrow); a != b || strings.ContainsAny(a, "┌┐└┘│") {
		t.Errorf("fragment merror in the terminal:\n%s\nwant as mrow:\n%s", a, b)
	}

	// Host rules on the tag and on the namespaced id still apply.
	styled := renderFrag(t, `<style>merror{background:#f00}</style>`+host, goalFragments(merrorBanner), 400)
	if ph := placeholderBox(t, styled, "ph"); colorCount(styled, ph, red) == 0 {
		t.Error("host rule merror{background:#f00} did not reach the fragment's merror")
	}
	withID := strings.Replace(merrorBanner, "<merror>", `<merror id="err">`, 1)
	byID := renderFrag(t, `<style>#g1-err{border:2px solid #00f}</style>`+host, goalFragments(withID), 400)
	if ph := placeholderBox(t, byID, "ph"); colorCount(byID, ph, color.RGBA{0, 0, 255, 255}) == 0 {
		t.Error("host rule on #g1-err did not reach the fragment's merror")
	}
	if text := tty(`<style>#g1-err{border:1px solid}</style>`+host, withID); !strings.Contains(text, "┌") {
		t.Errorf("host border on the fragment's merror draws no terminal frame:\n%s", text)
	}

	// Host-written merror is unchanged.
	direct := renderFrag(t, `<p>before</p>`+merrorBanner+`<p>after</p>`, nil, 400)
	if colorCount(direct, direct.Bounds(), red) == 0 || colorCount(direct, direct.Bounds(), yellow) == 0 {
		t.Error("host-written merror lost its built-in border or background")
	}
	if text := tty(`<p>before</p>`+merrorBanner+`<p>after</p>`, `<math/>`); !strings.Contains(text, "┌") {
		t.Errorf("host-written merror lost its terminal frame:\n%s", text)
	}
}

// nestedMath wraps leaf in n copies of open and close inside <math>.
func nestedMath(open, close, leaf string, n int) string {
	return "<math>" + strings.Repeat(open, n) + leaf + strings.Repeat(close, n) + "</math>"
}

// A small fragment of deeply nested MathML, inside the default nesting limit,
// lays out quickly, or fails with ErrLimit: each level lays out its children
// once, not once per enclosing level. Where nesting changes nothing on the
// page, the page equals the one with the unnested formula.
func TestFragmentNestedMathCompletesQuickly(t *testing.T) {
	const host = `<p>a <nthtml-fragment id="ph" name="goal"> b</p>`
	const depth = 58 // the placeholder and <math> make 60 levels of the default 64
	bound := 2 * time.Second * timingSlowdown()
	x := `<mi>x</mi>`
	type tc struct {
		name, mathml, same string
	}
	cases := []tc{
		{"mrow", nestedMath("<mrow>", "</mrow>", x, depth), "<math>" + x + "</math>"},
		{"mstyle", nestedMath("<mstyle>", "</mstyle>", x, depth), "<math>" + x + "</math>"},
		{"mpadded", nestedMath("<mpadded>", "</mpadded>", x, depth), "<math>" + x + "</math>"},
		{"merror", nestedMath("<merror>", "</merror>", x, depth), "<math>" + x + "</math>"},
		{"mphantom", nestedMath("<mphantom>", "</mphantom>", x, depth), "<math><mphantom>" + x + "</mphantom></math>"},
		{"mrow around mo", nestedMath("<mrow>", "</mrow>", `<mo stretchy="true">(</mo>`, depth), ""},
		{"stretchy fences", nestedMath(`<mrow><mo>(</mo>`, `<mo>)</mo></mrow>`, `<mfrac><mi>a</mi><mi>b</mi></mfrac>`, depth-1), ""},
		{"space-like siblings", nestedMath(`<mrow><mtext> </mtext>`, `</mrow>`, `<mo>+</mo>`, depth), ""},
		{"accents", nestedMath(`<mover accent="true">`, `<mo>^</mo></mover>`, x, depth), ""},
		{"scripted operators", nestedMath(`<mmultiscripts>`, `<mi>a</mi><mi>b</mi></mmultiscripts>`, `<mo>∑</mo>`, depth), ""},
	}
	// Long flat rows: each operator's form and embellishment look at its
	// siblings, which must not restyle the whole row per operator.
	cases = append(cases,
		tc{"flat operators", "<math><mrow>" + strings.Repeat("<mo>+</mo>", 2000) + "</mrow></math>", ""},
		tc{"flat sum", "<math><mrow>" + strings.Repeat("<mi>x</mi><mo>+</mo>", 1500) + "</mrow></math>", ""},
		tc{"flat scripts", "<math><mmultiscripts>" + strings.Repeat("<mo>+</mo>", 2000) + "</mmultiscripts></math>", ""},
	)
	// Deep chains side by side up to the default node limit: what nesting
	// still costs per level is bounded by the fragment math work budget.
	wide := func(open, close, leaf string) string {
		chain := strings.TrimSuffix(strings.TrimPrefix(nestedMath(open, close, leaf, depth-1), "<math>"), "</math>")
		return "<math>" + strings.Repeat(chain, 160) + "</math>"
	}
	cases = append(cases,
		tc{"wide deep chains", wide("<mrow>", "</mrow>", x), ""},
		tc{"wide deep operator chains", wide("<mrow>", "</mrow>", `<mo stretchy="true">(</mo>`), ""},
	)
	// Several chains side by side in one fragment.
	var several strings.Builder
	several.WriteString("<math>")
	for _, tag := range []string{"mrow", "mstyle", "mpadded", "merror", "mphantom"} {
		several.WriteString(strings.TrimSuffix(strings.TrimPrefix(nestedMath("<"+tag+">", "</"+tag+">", x, depth), "<math>"), "</math>"))
	}
	several.WriteString("</math>")
	cases = append(cases, tc{"several chains", several.String(), ""})

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			start := time.Now()
			d, err := parseWith(host, goalFragments(c.mathml), Limits{})
			if err != nil {
				t.Fatalf("%d-byte fragment: %v", len(c.mathml), err)
			}
			r, err := d.Render(context.Background(), Options{Width: 400})
			elapsed := time.Since(start)
			if elapsed > bound {
				t.Errorf("render took %v (bound %v)", elapsed, bound)
			}
			if err != nil {
				if !errors.Is(err, ErrLimit) {
					t.Fatalf("render error %v is not ErrLimit", err)
				}
				return
			}
			start = time.Now()
			if _, err := d.TTYLayout(context.Background(), 80); err != nil && !errors.Is(err, ErrLimit) {
				t.Fatalf("TTY error %v is not ErrLimit", err)
			}
			if elapsed := time.Since(start); elapsed > bound {
				t.Errorf("TTY layout took %v (bound %v)", elapsed, bound)
			}
			if c.same != "" {
				want := renderFrag(t, host, goalFragments(c.same), 400)
				if r.Image.Bounds() != want.Image.Bounds() || string(r.Image.Pix) != string(want.Image.Pix) {
					n, p := changedOutside(r, want, image.Rectangle{})
					t.Errorf("nested page differs from the unnested formula's in %d pixels, first %v", n, p)
				}
			}
		})
	}
}

// Untrusted math is held to a work budget per render: a fragment whose
// nesting still costs too much fails at render time with a FragmentError that
// wraps ErrLimit. Host-written math is not counted.
func TestFragmentMathWorkBudget(t *testing.T) {
	chain := strings.TrimSuffix(strings.TrimPrefix(nestedMath("<mrow>", "</mrow>", `<mo stretchy="true">(</mo>`, 57), "<math>"), "</math>")
	m := "<math>" + strings.Repeat(chain, 160) + "</math>"
	d, err := parseWith(`<p>a <nthtml-fragment name="goal"> b</p>`, goalFragments(m), Limits{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = d.Render(context.Background(), Options{Width: 400})
	wantFragmentError(t, err, "goal")
	if !errors.Is(err, ErrLimit) || !strings.Contains(err.Error(), "fragment math") {
		t.Fatalf("render error %v, want the fragment math ErrLimit", err)
	}
	if raceSlowdown > 1 {
		return // the host-written page below takes seconds under the race detector
	}
	plain := strings.Repeat(strings.TrimSuffix(strings.TrimPrefix(nestedMath("<mrow>", "</mrow>", `<mi>x</mi>`, 57), "<math>"), "</math>"), 160)
	d, err = Parse(context.Background(), strings.NewReader(`<p>a <math>`+plain+`</math> b</p>`), Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Render(context.Background(), Options{Width: 400}); err != nil {
		t.Fatalf("host-written math: %v", err)
	}
}

// Generated content on the placeholder is host content, not its formula: a
// host ::before or ::after leaves a display="block" fragment's placeholder a
// block that holds the whole formula, and an inline fragment's formula on the
// text baseline, as with no generated content.
func TestFragmentPlaceholderPseudoElementsKeepRootSizing(t *testing.T) {
	const blockMath = `<math display="block"><mi id="e">x</mi><mo>+</mo><mi id="f">y</mi></math>`
	const inlineMath = `<math><msup><mi id="e">x</mi><mn>2</mn></msup></math>`
	textBaseline := func(t *testing.T, r *Result, text string) int {
		t.Helper()
		for _, b := range r.Boxes {
			if b.Tag == "text" && b.Text == text {
				return b.Bounds.Min.Y + b.Baseline
			}
		}
		t.Fatalf("no text box %q", text)
		return 0
	}
	for _, css := range []string{
		`nthtml-fragment::before{content:"Goal: "}`,
		`nthtml-fragment::after{content:" (end)"}`,
		`nthtml-fragment::before{content:"Goal: "} nthtml-fragment::after{content:" (end)"}`,
	} {
		t.Run(css, func(t *testing.T) {
			page := `<style>` + css + `</style><p id="p">Let</p><nthtml-fragment id="ph" name="goal"><p id="after">after</p>`
			r := renderFrag(t, page, goalFragments(blockMath), 400)
			ph, p, after := placeholderBox(t, r, "ph"), box(t, r, "p"), box(t, r, "after")
			if ph.Min.X != p.Min.X || ph.Dx() != p.Dx() || ph.Min.Y < p.Max.Y || after.Min.Y < ph.Max.Y {
				t.Errorf("block fragment placeholder %v is not a full-width block between %v and %v", ph, p, after)
			}
			for _, id := range []string{"g1-e", "g1-f"} {
				if b := box(t, r, id); !b.In(ph) {
					t.Errorf("%s %v outside placeholder %v", id, b, ph)
				}
			}

			// A block formula wider than the pane: the placeholder grows to
			// hold it, as with no generated content.
			var wide strings.Builder
			wide.WriteString(`<math display="block">`)
			for i := range 40 {
				fmt.Fprintf(&wide, `<mi id="x%d">x</mi><mo>+</mo>`, i)
			}
			wide.WriteString(`</math>`)
			r = renderFrag(t, page, goalFragments(wide.String()), 200)
			ph = placeholderBox(t, r, "ph")
			var last image.Rectangle
			for _, b := range r.Boxes {
				if b.Anchor == "g1-x39" {
					last = b.Bounds
				}
			}
			if got, ok := r.AnchorBounds("g1-x39"); !ok || got != last || !last.In(ph) {
				t.Errorf("wide block formula: last term %v %v, laid out at %v, placeholder %v: cut", got, ok, last, ph)
			}

			// Inline, the formula sits on the text baseline as when written
			// directly.
			sentence := `<style>` + css + `</style><p id="s"><span id="let">Let</span> <nthtml-fragment id="ph" name="goal"> <span id="be">be</span> given.</p>`
			r = renderFrag(t, sentence, goalFragments(inlineMath), 400)
			plain := renderFrag(t, strings.Replace(sentence, css, "", 1), goalFragments(inlineMath), 400)
			got := box(t, r, "g1-e").Min.Y - textBaseline(t, r, "Let")
			want := box(t, plain, "g1-e").Min.Y - textBaseline(t, plain, "Let")
			if got != want {
				t.Errorf("inline: x sits %d px from the text baseline, %d with no generated content", got, want)
			}
		})
	}
}
