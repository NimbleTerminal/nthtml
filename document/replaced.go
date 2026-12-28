package document

import (
	"image"
	"image/color"
	"image/draw"
	"math"

	xdraw "golang.org/x/image/draw"
)

// MaxReplacedSize bounds each side of ReplacedContent.Size, in CSS pixels.
const MaxReplacedSize = 16384

// maxPicture bounds each side of ReplacedBox.Picture, so that a host may scale
// it in 32 bits.
const maxPicture = 1 << 20

// ReplacedContent is what a host puts in the place of an element whose content
// is not HTML: a <video>, <canvas>, <iframe>, <object> or <embed>. The host
// decodes and draws; the page's CSS decides where. An element with content has
// a box of its own even without a width or height, and shows neither its
// fallback content nor the outline that a sized element without content gets.
//
// Its size follows the CSS rules for replaced elements, with one difference: an
// element without a width of its own is never wider than its container.
type ReplacedContent struct {
	// Size is the content's natural size in CSS pixels, each side at most
	// MaxReplacedSize. Zero means unknown: then the size of Still counts, else
	// for a <canvas> its attributes, else the element is 300×150 where CSS
	// leaves its size open.
	Size image.Point
	// Still is painted in the content's place, fitted by its own size, until
	// the host draws over it. Nil paints nothing there. It must not change
	// while the Result is in use.
	Still image.Image
}

// ReplacedBox is where a page shows an element that has ReplacedContent, in
// document pixels. Picture∩Content∩Clip is the part of the content to be seen.
type ReplacedBox struct {
	ID string // the key in Options.Replaced
	// Bounds is the border box, the same as the element's in Result.Boxes, and
	// Content is what its border and padding leave free.
	Bounds, Content image.Rectangle
	// Picture is where object-fit puts the whole of the content. It is the
	// same as Content when the natural size is unknown, and can be larger, for
	// one with object-fit: cover.
	Picture image.Rectangle
	// Clip is the part of Bounds that the page lets through: its own area and
	// every overflow count, the host's scroll position does not. It is empty
	// when nothing shows, for one with visibility: hidden or opacity: 0.
	Clip image.Rectangle
}

// replacedEntry is a ReplacedContent with its element.
type replacedEntry struct {
	id    string
	size  image.Point // zero when unknown
	still image.Image
}

func replaceable(n *node) bool {
	switch n.tag {
	case "video", "canvas", "iframe", "object", "embed":
		return n.fragment == "" && !n.mathNS
	}
	return false
}

// withReplaced returns d with the host's content at its elements, for one
// render. An entry is for the first element with its ID, whatever that is.
func (d *Document) withReplaced(contents map[string]ReplacedContent) (*Document, error) {
	if len(contents) == 0 {
		return d, nil
	}
	if len(contents) > d.limits.Nodes {
		return nil, limitError("replaced content")
	}
	for _, c := range contents {
		if s := c.Size; s != (image.Point{}) && (s.X < 1 || s.Y < 1 || s.X > MaxReplacedSize || s.Y > MaxReplacedSize) {
			return nil, limitError("replaced content size")
		}
	}
	cp := *d
	cp.replaced = map[*node]*replacedEntry{}
	seen := make(map[string]bool, len(contents))
	var visit func(*node)
	visit = func(n *node) {
		if id := n.attrs["id"]; id != "" && n.fragment == "" && !seen[id] {
			if c, ok := contents[id]; ok {
				seen[id] = true
				if replaceable(n) {
					cp.replaced[n] = newReplacedEntry(n, id, c)
				}
			}
		}
		for _, c := range n.children {
			visit(c)
		}
	}
	visit(d.root)
	return &cp, nil
}

func newReplacedEntry(n *node, id string, c ReplacedContent) *replacedEntry {
	e := &replacedEntry{id: id, size: c.Size, still: c.Still}
	if e.still != nil && e.still.Bounds().Empty() {
		e.still = nil
	}
	if e.size == (image.Point{}) && e.still != nil {
		e.size = e.still.Bounds().Size()
		e.size.X, e.size.Y = min(e.size.X, MaxReplacedSize), min(e.size.Y, MaxReplacedSize)
	}
	if e.size == (image.Point{}) && n.tag == "canvas" {
		e.size = image.Pt(300, 150)
		if w := pixelAttr(n.attrs["width"]); w > 0 {
			e.size.X = w
		}
		if h := pixelAttr(n.attrs["height"]); h > 0 {
			e.size.Y = h
		}
	}
	return e
}

func (d *Document) replacedEntry(n *node) *replacedEntry {
	if d == nil {
		return nil
	}
	return d.replaced[n]
}

// replacedHints are the styles of an element with host content that its
// attributes and the browser's own style sheet give, below any author rule.
func replacedHints(n *node, s *style) {
	s.display = "inline-block"
	if n.tag == "video" {
		s.objectFit = "contain"
	}
	if n.tag == "canvas" {
		return // its attributes are the size of its content
	}
	w, okW := htmlLength(n.attrs["width"])
	h, okH := htmlLength(n.attrs["height"])
	if okW {
		s.width = w
	}
	if okH {
		s.height = h
	}
	if n.tag == "video" && okW && okH && w.unit == lengthPX && h.unit == lengthPX && w.value > 0 && h.value > 0 {
		s.aspectRatio, s.aspectAuto = w.value/h.value, true
	}
}

// replacedDisplay leaves of an author's display only what it is outside.
func replacedDisplay(display string) string {
	switch display {
	case "none":
		return "none"
	case "inline", "inline-block", "inline-flex", "inline-grid", "inline-table", "inline math":
		return "inline-block"
	}
	return "block"
}

// replacedSizing is what the size of a replaced element's box depends on: CSS
// 2.2 §10.3.2, §10.4 and §10.6.2, with the ratio of CSS Sizing 4 §5.1. All of
// it is in the box that the ratio is for. A negative width or height is auto.
type replacedSizing struct {
	width, height          float64
	minW, maxW, minH, maxH float64
	naturalW, naturalH     float64 // 0 when unknown
	ratioW, ratioH         float64 // 0 when it has none
	available              float64
}

func (r replacedSizing) used() (w, h float64) {
	ratio := 0.0
	if r.ratioW > 0 && r.ratioH > 0 {
		ratio = r.ratioW / r.ratioH
	}
	clampW := func(w float64) float64 { return max(r.minW, min(r.maxW, w)) }
	clampH := func(h float64) float64 { return max(r.minH, min(r.maxH, h)) }
	tall := func(w float64) float64 { return w * r.ratioH / r.ratioW }
	otherwise := func(natural, def float64) float64 {
		if natural > 0 {
			return natural
		}
		return def
	}
	w, h = r.width, r.height
	switch {
	case w >= 0 && h >= 0:
	case w >= 0:
		if w = clampW(w); ratio > 0 {
			h = tall(w)
		} else {
			h = otherwise(r.naturalH, 150)
		}
	case h >= 0:
		if h = clampH(h); ratio > 0 {
			w = h * ratio
		} else {
			w = otherwise(r.naturalW, 300)
		}
	case ratio <= 0:
		w, h = otherwise(r.naturalW, 300), otherwise(r.naturalH, 150)
	default:
		w = otherwise(r.naturalW, r.available)
		h = tall(w)
		// The table of §10.4: keep the ratio unless the limits contradict it.
		maxW, maxH := max(r.minW, r.maxW), max(r.minH, r.maxH)
		switch wide, high := w > maxW, h > maxH; {
		case wide && high:
			if maxW/w <= maxH/h {
				return maxW, max(r.minH, tall(maxW))
			}
			return max(r.minW, maxH*ratio), maxH
		case w < r.minW && h < r.minH:
			if r.minW/w <= r.minH/h {
				return min(maxW, r.minH*ratio), r.minH
			}
			return r.minW, min(maxH, tall(r.minW))
		case w < r.minW && high:
			return r.minW, maxH
		case wide && h < r.minH:
			return maxW, r.minH
		case wide:
			return maxW, max(r.minH, tall(maxW))
		case w < r.minW:
			return r.minW, min(maxH, tall(r.minW))
		case high:
			return max(r.minW, maxH*ratio), maxH
		case h < r.minH:
			return min(maxW, r.minH*ratio), r.minH
		}
		return w, h
	}
	return clampW(w), clampH(h)
}

// replacedStyle gives an element with host content its used size, after which
// it is laid out like any box of that size. w and parentHeight are its
// containing block's, parentHeight negative when that depends on its content.
func (l *layout) replacedStyle(n *node, s style, w, parentHeight int) style {
	e := l.d.replacedEntry(n)
	if e == nil {
		return s
	}
	for i := range 4 {
		if s.margin[i].unit == lengthPercent {
			s.margin[i] = px(s.margin[i].resolveSigned(w, 256))
		}
		if s.padding[i].unit == lengthPercent {
			s.padding[i] = px(s.padding[i].resolve(w, 256))
		}
	}
	margin, edges := resolveEdges(s.margin, w), l.replacedEdges(s, w)
	edgeX, edgeY := float64(edges[1]+edges[3]), float64(edges[0]+edges[2])
	length := func(v cssLength, base, ceiling int, edge, otherwise float64) float64 {
		if !v.definite(base) {
			return otherwise
		}
		size := float64(v.resolve(base, ceiling))
		if s.borderBox {
			size = max(0, size-edge)
		}
		return size
	}
	height := l.d.limits.Height
	r := replacedSizing{
		width: length(s.width, w, MaxReplacedSize, edgeX, -1), height: length(s.height, parentHeight, height, edgeY, -1),
		minW: length(s.minWidth, w, MaxReplacedSize, edgeX, 0), maxW: length(s.maxWidth, w, MaxReplacedSize, edgeX, MaxReplacedSize),
		minH: length(s.minHeight, parentHeight, height, edgeY, 0), maxH: length(s.maxHeight, parentHeight, height, edgeY, float64(height)),
		naturalW: float64(e.size.X), naturalH: float64(e.size.Y),
		ratioW: float64(e.size.X), ratioH: float64(e.size.Y),
		available: max(0, float64(w-margin[1]-margin[3])-edgeX),
	}
	if r.width < 0 && r.available > 0 {
		r.maxW = min(r.maxW, r.available)
	}
	inBorderBox := false
	if s.aspectRatio > 0 && (!s.aspectAuto || r.ratioW == 0) {
		r.ratioW, r.ratioH = s.aspectRatio, 1
		inBorderBox = s.borderBox && !s.aspectAuto
	}
	if inBorderBox {
		for _, v := range []*float64{&r.width, &r.minW, &r.maxW, &r.available} {
			if *v >= 0 {
				*v += edgeX
			}
		}
		for _, v := range []*float64{&r.height, &r.minH, &r.maxH} {
			if *v >= 0 {
				*v += edgeY
			}
		}
		if r.naturalW > 0 {
			r.naturalW, r.naturalH = r.naturalW+edgeX, r.naturalH+edgeY
		}
	}
	usedW, usedH := r.used()
	if inBorderBox {
		usedW, usedH = usedW-edgeX, usedH-edgeY
	}
	s.width = px(int(math.Round(max(0, min(MaxReplacedSize, usedW)))))
	s.height = px(int(math.Round(max(0, min(float64(height), usedH)))))
	s.minWidth, s.maxWidth, s.minHeight, s.maxHeight = cssLength{}, cssLength{}, cssLength{}, cssLength{}
	s.borderBox, s.aspectRatio, s.aspectAuto = false, 0, false
	return s
}

// replacedEdges are the widths of the border and padding on each side.
func (l *layout) replacedEdges(s style, w int) [4]int {
	edges := resolveEdges(s.padding, w)
	for i := range edges {
		edges[i] += s.bw[i]
	}
	return edges
}

// replacedWidth is the width of the border box of an element with host content.
func (l *layout) replacedWidth(n *node, s style, w, parentHeight int) int {
	s = l.replacedStyle(n, s, w, parentHeight)
	edges := l.replacedEdges(s, w)
	return s.width.resolve(w, MaxReplacedSize) + edges[1] + edges[3]
}

// replacedIntrinsic are the widths of an element with host content that its
// container's own width depends on. A percentage of that container counts as
// auto there, and lets the element shrink to nothing; so does a width of its
// content that does not fit.
func (l *layout) replacedIntrinsic(n *node, s style, basis int) (minimum, preferred int) {
	margin, edges := resolveEdges(s.margin, basis), l.replacedEdges(s, basis)
	percent := s.width.unit == lengthPercent || s.maxWidth.unit == lengthPercent
	for _, v := range []*cssLength{&s.width, &s.maxWidth} {
		if v.unit == lengthPercent {
			*v = cssLength{}
		}
	}
	preferred = max(1, min(4096, l.replacedWidth(n, s, basis, -1)+margin[1]+margin[3]))
	if percent || isAuto(s.width) && preferred >= basis {
		return max(1, min(preferred, margin[1]+margin[3]+edges[1]+edges[3])), preferred
	}
	return preferred, preferred
}

// replacedItemStyle is the style of an item with host content once its flex or
// grid container has decided the width of its border box.
func (l *layout) replacedItemStyle(s style, width, cw int) style {
	s.margin = [4]cssLength{}
	s.minWidth, s.maxWidth = cssLength{}, cssLength{}
	s.width = l.fromBorderBox(s, width, 1, cw)
	return s
}

// fromBorderBox is the length that gives a border box the size on an axis, 0
// for the height and 1 for the width.
func (l *layout) fromBorderBox(s style, size, axis, cw int) cssLength {
	if !s.borderBox {
		edges := l.replacedEdges(s, cw)
		size -= edges[axis] + edges[axis+2]
	}
	return px(max(0, size))
}

// toBorderBox is the reverse for a definite length.
func (l *layout) toBorderBox(s style, v cssLength, axis, base, cw int) int {
	size, edges := v.resolve(base, MaxReplacedSize), l.replacedEdges(s, cw)
	if !s.borderBox {
		size += edges[axis] + edges[axis+2]
	}
	return max(size, edges[axis]+edges[axis+2])
}

func isAuto(v cssLength) bool { return v.unit == lengthUnset || v.unit == lengthAuto }

func stretches(alignItems string) bool { return alignItems == "" || alignItems == "stretch" }

// replacedRowItem sizes an item with host content for a row: CSS Flexbox §4.5
// and §9.2, with its automatic minimum width.
func (l *layout) replacedRowItem(it *flexItem, cw, height int, s style) {
	if stretches(s.alignItems) && s.flexWrap != "wrap" && height >= 0 && isAuto(it.cs.height) &&
		it.cs.margin[0].unit != lengthAuto && it.cs.margin[2].unit != lengthAuto {
		it.cs.height = l.fromBorderBox(it.cs, height-it.margin[0]-it.margin[2], 0, cw)
	}
	cs := it.cs
	it.replaced = true
	it.maxW = MaxReplacedSize
	if cs.maxWidth.definite(cw) {
		it.maxW = l.toBorderBox(cs, cs.maxWidth, 1, cw, cw)
	}
	it.baseW = l.replacedWidth(it.node, cs, cw, height)
	byContent := cs
	byContent.width = cssLength{}
	it.minW = min(it.baseW, l.replacedWidth(it.node, byContent, cw, height))
	if cs.minWidth.definite(cw) {
		it.minW = l.toBorderBox(cs, cs.minWidth, 1, cw, cw)
	}
	it.maxW = max(it.minW, it.maxW)
	if cs.flexBasis.definite(cw) {
		it.baseW = l.toBorderBox(cs, cs.flexBasis, 1, cw, cw)
	}
	it.prefW, it.finalW = it.baseW, it.baseW
}

// settleReplaced fixes the items with host content whose width is out of
// their limits, and reports whether the others have to share again.
func settleReplaced(line []*flexItem) bool {
	again := false
	for _, it := range line {
		if w := max(it.minW, min(it.maxW, it.finalW)); it.replaced && w != it.finalW {
			it.baseW, it.finalW, again = w, w, true
			it.cs.flexGrow, it.cs.flexShrink = 0, 0
		}
	}
	return again
}

// replacedColumnItem lays out an item with host content in a column, and
// returns the height of its border box before any space is shared.
func (l *layout) replacedColumnItem(it *flexItem, cw, height int, s style) int {
	cs := it.cs
	if stretches(s.alignItems) && isAuto(cs.width) && it.cs.margin[1].unit != lengthAuto && it.cs.margin[3].unit != lengthAuto {
		cs.width = l.fromBorderBox(cs, cw-it.margin[1]-it.margin[3], 1, cw)
	}
	it.finalW = l.replacedWidth(it.node, cs, cw, height)
	cs = l.replacedItemStyle(cs, it.finalW, cw)
	it.replaced = true
	it.opStart = len(l.ops)
	it.innerH = l.blockStyled(it.node, 0, 0, max(1, it.finalW), height, cs)
	it.opEnd = len(l.ops)
	it.minH = it.innerH
	if cs.minHeight.definite(height) {
		it.minH = l.toBorderBox(cs, cs.minHeight, 0, height, cw)
	}
	if cs.flexBasis.definite(height) {
		l.setItemHeight(it, max(it.minH, l.toBorderBox(cs, cs.flexBasis, 0, height, cw)))
	}
	return it.innerH
}

func (l *layout) setItemHeight(it *flexItem, h int) {
	it.innerH = h
	if it.opStart < it.opEnd {
		l.ops[it.opStart].box.Bounds.Max.Y = h
	}
}

// shrinkReplaced takes what a column lacks from its items with host content.
func (l *layout) shrinkReplaced(items []*flexItem, deficit int) {
	total := 0.0
	for _, it := range items {
		if it.replaced {
			total += it.cs.flexShrink * float64(it.innerH)
		}
	}
	if deficit <= 0 || total <= 0 {
		return
	}
	acc, previous := 0.0, 0
	for _, it := range items {
		if it.replaced {
			acc += it.cs.flexShrink * float64(it.innerH)
			next := int(math.Round(float64(deficit) * acc / total))
			l.setItemHeight(it, max(min(it.innerH, it.minH), it.innerH-(next-previous)))
			previous = next
		}
	}
}

// replacedOp is the content of an element, on the operation of its box.
type replacedOp struct {
	*replacedEntry
	fit     string
	edges   [4]int
	hidden  bool
	opacity float64
}

func (l *layout) replacedOp(e *replacedEntry, s style, w int) *replacedOp {
	return &replacedOp{replacedEntry: e, fit: s.objectFit, edges: l.replacedEdges(s, w), hidden: s.hidden || l.activeHidden, opacity: s.effectiveOpacity()}
}

// content is what the edges leave of the border box at bounds.
func (r *replacedOp) content(bounds image.Rectangle) image.Rectangle {
	c := image.Rectangle{Min: bounds.Min.Add(image.Pt(r.edges[3], r.edges[0])), Max: bounds.Max.Sub(image.Pt(r.edges[1], r.edges[2]))}
	c.Max.X, c.Max.Y = max(c.Min.X, c.Max.X), max(c.Min.Y, c.Max.Y)
	return c
}

// box reports the element whose operation has b, on a page of the size given.
func (r *replacedOp) box(b Box, page image.Rectangle) ReplacedBox {
	out := ReplacedBox{ID: r.id, Bounds: b.Bounds, Content: r.content(b.Bounds)}
	out.Picture = fitPicture(r.fit, r.size, out.Content)
	if !r.hidden {
		out.Clip = b.Bounds.Intersect(page)
		if !b.Clip.Empty() {
			out.Clip = out.Clip.Intersect(b.Clip)
		}
	}
	return out
}

func (o operation) still() bool {
	return o.replaced != nil && o.replaced.still != nil && !o.replaced.hidden
}

// paint draws the still of the element with the border box at bounds. rect maps
// the page to dst.
func (r *replacedOp) paint(dst *image.RGBA, bounds image.Rectangle, rect func(image.Rectangle) image.Rectangle) {
	content := r.content(bounds)
	at := rect(content).Intersect(dst.Bounds())
	if content.Empty() || at.Empty() {
		return
	}
	size := r.still.Bounds()
	picture := rect(fitPicture(r.fit, size.Size(), content))
	if r.opacity >= 1 {
		xdraw.ApproxBiLinear.Scale(dst.SubImage(at).(*image.RGBA), picture, r.still, size, draw.Over, nil)
		return
	}
	faded := image.NewRGBA(at)
	xdraw.ApproxBiLinear.Scale(faded, picture, r.still, size, draw.Over, nil)
	draw.DrawMask(dst, at, faded, at.Min, image.NewUniform(color.Alpha{uint8(math.Round(255 * max(0, r.opacity)))}), image.Point{}, draw.Over)
}

// fitPicture is where object-fit puts a picture of the natural size given in a
// box, in its middle. Without a size it fills the box.
func fitPicture(fit string, natural image.Point, box image.Rectangle) image.Rectangle {
	w, h := box.Dx(), box.Dy()
	if natural.X <= 0 || natural.Y <= 0 || w <= 0 || h <= 0 {
		return box
	}
	scaled := func(scale float64) (int, int) {
		side := func(n int) int { return max(1, min(maxPicture, int(math.Round(float64(n)*scale)))) }
		return side(natural.X), side(natural.Y)
	}
	x, y := float64(w)/float64(natural.X), float64(h)/float64(natural.Y)
	if fit == "scale-down" {
		if fit = "contain"; x >= 1 && y >= 1 {
			fit = "none"
		}
	}
	switch fit {
	case "contain":
		w, h = scaled(min(x, y))
		w, h = min(w, box.Dx()), min(h, box.Dy())
	case "cover":
		w, h = scaled(max(x, y))
		w, h = max(w, box.Dx()), max(h, box.Dy())
	case "none":
		w, h = natural.X, natural.Y
	}
	at := box.Min.Add(image.Pt((box.Dx()-w)/2, (box.Dy()-h)/2))
	return image.Rectangle{Min: at, Max: at.Add(image.Pt(w, h))}
}

func placeholderSizeKnown(n *node) bool {
	switch n.tag {
	case "iframe":
		return true
	case "audio":
		return hasAttr(n, "controls")
	case "video", "canvas", "object", "embed":
		for _, key := range []string{"width", "height"} {
			for _, value := range []string{n.attrs[key], n.decl[key]} {
				if v, ok := parseLength(value, false, false); ok && v.unit != lengthAuto && v.unit != lengthNone {
					return true
				}
			}
		}
	}
	return false
}

func replacedDefaults(n *node, s *style, bw *[4]int) {
	if n.tag == "audio" && !hasAttr(n, "controls") {
		s.display = "none"
		return
	}
	if !placeholderSizeKnown(n) {
		return
	}
	s.display = "inline-block"
	s.width, s.height = px(300), px(150)
	s.borderBox = true
	if n.tag == "audio" {
		s.height = px(32)
	}
	for key, target := range map[string]*cssLength{"width": &s.width, "height": &s.height} {
		if v, ok := parseLength(n.attrs[key], false, false); ok {
			*target = v
		}
	}
	*bw = [4]int{1, 1, 1, 1}
	s.borderStyle = [4]string{"solid", "solid", "solid", "solid"}
	for i := range s.border {
		s.border[i] = color.RGBA{200, 200, 200, 255}
		s.borderSet[i] = true
	}
}
