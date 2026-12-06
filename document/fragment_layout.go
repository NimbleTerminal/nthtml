package document

import (
	"image"
	"math"
)

// FragmentDefaultPadding is the padding nthtml's built-in stylesheet gives an
// <nthtml-fragment> placeholder that holds a MathFragment. Everything the
// fragment paints, and everything in it that can be hit, is clipped to the
// placeholder's padding box. This padding is the smallest multiple of 0.05em
// that, after em lengths are truncated to whole pixels, covers the ink
// overhang of the embedded math font at every font size measured, 6px to
// 24px and 28, 32, 40, 48, 56, 64, 72 and 96px: there, a formula of italic,
// bold-italic, script, bold-script or fraktur letters, Greek letters, large
// operators (with limits and scripts) or radicals, with no host CSS on the
// placeholder, paints in Render's image the same pixels as the same MathML
// written directly. Host CSS overrides it, to zero included; a host that
// draws decoration inside a fragment adds padding to match.
const FragmentDefaultPadding = "0.2em"

var fragmentPadding, _ = parseLength(FragmentDefaultPadding, false, false)

// fragmentHostDefaults applies the placeholder's built-in style, below any
// author rule: inline-block, or block when its formula is display="block",
// with FragmentDefaultPadding on every side.
func fragmentHostDefaults(n *node, s *style) {
	s.display = "inline-block"
	if root := fragmentRoot(n); root != nil && asciiEqualFold(root.attrs["display"], "block") {
		s.display = "block"
	}
	s.padding = [4]cssLength{fragmentPadding, fragmentPadding, fragmentPadding, fragmentPadding}
}

// fragmentHostDisplay is the display a placeholder takes whatever display the
// host gives it. The fragment's clip is applied by blockStyled, so the
// placeholder must be laid out as a box by blockStyled in every context:
// block, table-row, table-cell, table, flex and grid are block-level boxes
// (flex and grid items are blockified; table parents never lay out a
// placeholder, as they pick rows and cells by tag), inline-block,
// inline-flex, inline-grid and inline-table are atomic inline boxes. Every
// other value, inline (which contents, inline math, inline flow, initial and
// unset compute to) and any value added later, becomes inline-block; none
// stays none.
func fragmentHostDisplay(d string) string {
	switch d {
	case "none", "block", "table-row", "table-cell", "table", "flex", "grid", "inline-block", "inline-flex", "inline-grid", "inline-table":
		return d
	}
	return "inline-block"
}

// fragmentRoot is the <math> root a placeholder holds. Generated content a
// host rule gives the placeholder (::before, ::after) is not its formula.
func fragmentRoot(n *node) *node {
	if !n.fragmentHost {
		return nil
	}
	var root *node
	for _, c := range n.children {
		if c.pseudo != "" {
			continue
		}
		if root != nil {
			return nil
		}
		root = c
	}
	if root != nil && root.mathNS && root.tag == "math" {
		return root
	}
	return nil
}

// fragmentClip is the strict clip of one laid-out placeholder. Ops inside
// the placeholder can move separately from its own box (line alignment,
// positioning, floats), so the clip is not taken from where the box was laid
// out but from where its op ends up: clipFragments reads that op after
// positioning and clips every op of the fragment to its padding box.
type fragmentClip struct {
	border [4]int // the placeholder's border widths: top, right, bottom, left
	ops    int    // ops the placeholder produced, its own box and borders included
	final  image.Rectangle
	placed bool
}

// intersectClip narrows an op's clip to r and never widens it. An empty
// result is the off-page sentinel, since an empty Clip means no clip.
func intersectClip(clip, r image.Rectangle) image.Rectangle {
	if !clip.Empty() {
		r = clip.Intersect(r)
	}
	if r.Empty() {
		return image.Rect(-1, -1, 0, 0)
	}
	return r
}

// clipFragments clips every op laid out inside a placeholder to the final
// padding box of that placeholder and marks it strictly clipped, so that hit
// testing honours the clip too. It runs once all ops are in place.
func (l *layout) clipFragments() {
	for i := range l.ops {
		if op := &l.ops[i]; op.fragBox {
			b, bw := op.box.Bounds, op.frag.border
			op.frag.final = image.Rect(b.Min.X+bw[3], b.Min.Y+bw[0], b.Max.X-bw[1], b.Max.Y-bw[2])
			op.frag.placed = true
		}
	}
	for i := range l.ops {
		op := &l.ops[i]
		if op.frag == nil || op.fragBox {
			continue
		}
		clip := image.Rectangle{}
		if op.frag.placed {
			clip = op.frag.final
		}
		op.box.Clip = intersectClip(op.box.Clip, clip)
		op.box.strictClip = true
	}
}

// visibleBounds is the part of b that can be seen and hit: its bounds (ink
// when it has no bounds), less what a strict clip cuts away.
func visibleBounds(b Box) image.Rectangle {
	r := b.Bounds
	if r.Empty() {
		r = b.InkBounds
	}
	if b.strictClip {
		r = r.Intersect(b.Clip)
	}
	return r
}

// anchorPoint is where a scroll to b's anchor lands, and false when a strict
// clip hides all of b.
func anchorPoint(b Box) (image.Point, bool) {
	if !b.strictClip {
		return b.Bounds.Min, true
	}
	if b.Bounds.Empty() {
		return b.Bounds.Min, b.Bounds.Min.In(b.Clip)
	}
	r := b.Bounds.Intersect(b.Clip)
	return r.Min, !r.Empty()
}

// fragmentWidth is the margin-box width at which the placeholder n, styled
// s, holds its whole formula: its preferred width, or the formula's own
// width where preferredCell's 4096px line cap would cut it.
func (l *layout) fragmentWidth(n *node, s style, basis int) int {
	_, pref := l.preferredCell(n, s, basis)
	if root := fragmentRoot(n); root != nil {
		rs := l.d.styled(root, s)
		if rs.display == "inline math" || rs.display == "block math" {
			_, w := l.preferredCell(root, rs, basis)
			m, p := resolveEdges(s.margin, basis), resolveEdges(s.padding, basis)
			pref = max(pref, w+m[1]+m[3]+p[1]+p[3]+s.borderH())
		}
	}
	return pref
}

// noteFragmentBaseline records, for a placeholder's inline formula, its
// baseline below the top of the formula's root box.
func (l *layout) noteFragmentBaseline(root *node, it *mathItem) {
	if root.parent == nil || !root.parent.fragmentHost {
		return
	}
	if l.fragBaselines == nil {
		l.fragBaselines = map[*node]int{}
	}
	l.fragBaselines[root] = int(math.Round(it.ascent - it.margin[0]))
}

// fragmentBaseline is the baseline, below y, of an inline-level placeholder
// laid out from y to endY whose ops start at startOp: its formula's
// baseline, so the formula sits on the line as when written directly, kept
// within the box so a fragment can move the line by no more than the
// placeholder's own height. With no inline formula it is the box bottom.
func (l *layout) fragmentBaseline(n *node, startOp, y, endY int) int {
	asc := endY - y
	if root := fragmentRoot(n); root != nil {
		if off, ok := l.fragBaselines[root]; ok {
			for i := startOp; i < len(l.ops); i++ {
				if b := l.ops[i].box; b.Tag == "math" && b.MathDepth == 1 && b.MathNodeID == root.id {
					asc = b.Bounds.Min.Y + off - y
					break
				}
			}
		}
	}
	return max(0, min(endY-y, asc))
}
