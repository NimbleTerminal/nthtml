package document

import (
	"context"
	"image"
	"image/color"
	"math"
	"strings"
	"unicode/utf8"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
)

// Box describes a painted rectangle or text run in document pixel coordinates.
// Text and bounds can also be consumed by a host's text renderer (e.g. nttypeset).
type Box struct {
	radii, innerRadii [4][2]float64
	roundInner        image.Rectangle
	Bounds, Clip      image.Rectangle
	// Baseline is the font baseline offset from Bounds.Min.Y. InkBounds encloses visible glyph overflow.
	Baseline, WordSpacing, LetterSpacing int
	InkBounds                            image.Rectangle
	Tag, Text                            string
	Anchor, SourceID, TextPrefix         string
	// Fragment names the MathFragment (its placeholder's name) whose content
	// this box shows, or is "" for host content: the placeholder's own box
	// and host ::before and ::after content on it included.
	Fragment                  string
	FontSize                  int
	Bold, SmallCaps           bool
	FontFamily                string
	Italic, Underline, Strike bool
	Monospace                 bool
	LinkID                    int
	MathDepth                 int
	MathNodeID                int
	MathRootID                int
	hidden                    bool
	// strictClip makes Clip bound hit testing as well as paint: the box is
	// inside a MathFragment placeholder.
	strictClip bool
	Color      color.RGBA
}
type Result struct {
	rootStyles      [2]rootStyleSnapshot
	inspectedStyles map[string]rootStyleSnapshot
	// MissingGlyphs counts visible characters with no glyph after font fallback.
	MissingGlyphs int
	// Warnings describe diagrams replaced by readable fallbacks or skipped SVG tags.
	Warnings []string
	// WarningItems carries typed Warning entries corresponding 1:1 to Warnings.
	WarningItems []Warning
	Anchors      map[string]image.Point
	document     *Document
	// Image is the whole page, unless Options.NoImage left it to Paint.
	Image *image.RGBA
	Boxes []Box
	Links []Link
	// Replaced holds the elements with an entry in Options.Replaced that have a
	// box, hidden ones included, in the order they are painted. One with
	// display: none, or inside such an element, has no box.
	Replaced []ReplacedBox
	ops      []operation
	opts     Options
	limits   Limits
	bg       color.RGBA
	size     image.Point
}
type mathGlyphPaintOp struct {
	mf         *mathFont
	ppemPx     float64
	relX, relY float64
	placements []mathGlyphPlacement
}

type operation struct {
	runs       []glyphRun
	mathGlyphs *mathGlyphPaintOp
	owner      *positionFrame
	box        Box
	source     image.Image
	// frag is the placeholder this op was laid out in; fragBox marks the
	// placeholder's own box, whose padding box clips the rest.
	frag    *fragmentClip
	fragBox bool
	// replaced is the host's content of the element whose own box this is.
	replaced *replacedOp
}
type layout struct {
	rootStyles                  [2]rootStyleSnapshot
	floats                      *floatArea
	floatWork, flexWork         int
	frame, rootFrame            *positionFrame
	canvasNode                  *node
	canvasBg                    color.RGBA
	activeSource                string
	activeFragment              string            // the MathFragment owning the node being laid out, "" for host nodes (enterNode)
	fragmentIDs                 map[string]string // fragment element id to fragment, built on first use (stampFragment)
	activeHidden                bool
	inMathEmit                  int
	curFrag                     *fragmentClip // placeholder being laid out
	hasFragments                bool
	fragBaselines               map[*node]int
	absolute                    []absoluteBox
	diagramCount, diagramPixels int
	iconCount                   int
	warnings                    []string
	warningItems                []Warning
	tableWork                   int
	fragmentMathWork            int // MathFragment elements styled for math layout
	intrinsic                   map[intrinsicKey][]intrinsicEntry
	intrinsicCount              int
	marginWork                  int
	ctx                         context.Context
	d                           *Document
	opts                        Options
	lim                         Limits
	maxHeight                   int
	ops                         []operation
	primary                     map[faceKey]font.Face
	faceInfo                    map[font.Face]faceRecord
	layoutFaces                 map[faceKey]font.Face // 1x faces a scaled paint measures with, keyed like faces
	textFallbacks               map[textFallbackKey][]faceKey
	coverage                    map[coverageKey]bool
	splits                      map[splitKey][]glyphRun
	splitBytes                  int
	fontStopped                 bool
	faces                       map[faceKey]font.Face
	fonts                       map[string]*opentype.Font
	mathFonts                   map[string]*mathFont
	sfntBuf                     sfnt.Buffer
	fontBytes                   int
	err                         error
	// scale is device pixels per CSS pixel for the faces drawn; zero is one.
	scale float64
}

func (l *layout) pageHeightLimit() int {
	if l.maxHeight > 0 {
		return l.maxHeight
	}
	return l.d.limits.Height
}

// enterNode makes n the node whose boxes are being added, for Box.Fragment,
// and returns the function that restores the one before: every walk that
// adds boxes for a node (block, inline and math layout) enters it, so a box
// names the fragment that owns the node it comes from (fragmentOf).
func (l *layout) addWarning(kind WarningKind, target, msg string) {
	l.warnings = append(l.warnings, msg)
	l.warningItems = append(l.warningItems, Warning{Kind: kind, Target: target, Message: msg})
}

func (l *layout) enterNode(n *node) func() {
	prev := l.activeFragment
	l.activeFragment = fragmentOf(n)
	return func() { l.activeFragment = prev }
}

// fragmentOf returns the fragment that owns n: its own, or, for a node the
// cascade or layout generates (::before and ::after content, an anonymous
// flex or grid item, generated text, all with no source id of their own), the
// fragment that owns the element it was generated for. Generated content on
// a fragment element is the fragment's.
func fragmentOf(n *node) string {
	for m := n; m != nil; m = m.parent {
		if m.fragment != "" {
			return m.fragment
		}
		if m.pseudo == "" && m.id != 0 {
			return ""
		}
	}
	return ""
}

// stampFragment sets b.Fragment: the fragment owning the node being laid out,
// or, when b's SourceID is a fragment element's id, that fragment.
func (l *layout) stampFragment(b *Box) {
	if b.Fragment == "" {
		b.Fragment = l.activeFragment
	}
	if b.Fragment == "" && b.SourceID != "" && l.hasFragments {
		if l.fragmentIDs == nil {
			l.fragmentIDs = map[string]string{}
			var visit func(*node)
			visit = func(n *node) {
				if n.fragment != "" {
					if id := anchorName(n); id != "" {
						l.fragmentIDs[id] = n.fragment
					}
				}
				for _, c := range n.children {
					visit(c)
				}
			}
			visit(l.d.root)
		}
		b.Fragment = l.fragmentIDs[b.SourceID]
	}
}

func (l *layout) add(b Box, src image.Image) {
	b.hidden = l.activeHidden
	if b.hidden {
		src = nil // visibility:hidden keeps the box, never its pixels
	}
	if l.err != nil {
		return
	}
	if e := l.ctx.Err(); e != nil {
		l.err = e
		return
	}
	if b.SourceID == "" {
		if b.Anchor != "" {
			b.SourceID = b.Anchor
		} else {
			b.SourceID = l.activeSource
		}
	}
	l.stampFragment(&b)
	var runs []glyphRun
	if b.Text != "" && b.FontSize > 0 {
		bs := boxStyle(b)
		bs.inMath = l.inMathEmit > 0
		runs = l.splitText(bs, b.Text)
		b.InkBounds = l.runsInk(runs, b)
	}
	if b.paintBottom() > l.pageHeightLimit() {
		l.err = limitError("height")
		return
	}
	if len(l.ops) >= max(250000, l.d.limits.Nodes*25) {
		l.err = limitError("paint operations")
		return
	}
	l.ops = append(l.ops, operation{box: b, source: src, owner: l.frame, runs: runs})
}
func (l *layout) rect(r image.Rectangle, c color.RGBA, tag string) {
	if c.A > 0 && !r.Empty() {
		l.add(Box{Bounds: r, Color: c, Tag: tag}, nil)
	}
}

func compositeOverWhite(c color.RGBA) color.RGBA {
	if c.A == 255 {
		return c
	}
	if c.A == 0 {
		return color.RGBA{255, 255, 255, 255}
	}
	add := 255 - int(c.A)
	return color.RGBA{
		R: uint8(min(255, int(c.R)+add)),
		G: uint8(min(255, int(c.G)+add)),
		B: uint8(min(255, int(c.B)+add)),
		A: 255,
	}
}

func (l *layout) resolveCanvasBackground(rootStyle style) (color.RGBA, *node) {
	var htmlNode, bodyNode *node
	for _, c := range l.d.root.children {
		if c.tag == "html" && htmlNode == nil {
			htmlNode = c
		} else if c.tag == "body" && bodyNode == nil {
			bodyNode = c
		}
	}
	if htmlNode != nil {
		hs := l.d.styled(htmlNode, rootStyle)
		if hs.display != "none" {
			if hs.bg.A > 0 {
				return compositeOverWhite(hs.bg), htmlNode
			}
			for _, c := range htmlNode.children {
				if c.tag == "body" {
					bs := l.d.styled(c, hs)
					if bs.display != "none" && bs.bg.A > 0 {
						return compositeOverWhite(bs.bg), c
					}
					break
				}
			}
		}
	} else if bodyNode != nil {
		bs := l.d.styled(bodyNode, rootStyle)
		if bs.display != "none" && bs.bg.A > 0 {
			return compositeOverWhite(bs.bg), bodyNode
		}
	}
	if !l.d.hasAuthorColors && l.opts.Colors.Background.A > 0 {
		return compositeOverWhite(l.opts.Colors.Background), nil
	}
	return color.RGBA{255, 255, 255, 255}, nil
}

func (d *Document) Render(ctx context.Context, o Options) (*Result, error) {
	if d == nil || d.root == nil {
		return nil, limitError("nil document")
	}
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	if o.Width == 0 {
		o.Width = 800
	}
	if o.Width < MinWidth || o.Width > MaxWidth {
		return nil, limitError("width")
	}
	origDoc := d
	d, err := d.forInteraction(ctx, o.Width, o.ColorScheme, o.HoverSource, o.State)
	if err != nil {
		return nil, err
	}
	o.State = d.state
	if d, err = d.withReplaced(o.Replaced); err != nil {
		return nil, err
	}
	lim := d.limits
	if o.Limits != (Limits{}) {
		ol, err := limits(o.Limits)
		if err != nil {
			return nil, err
		}
		if o.Limits.Pixels != 0 {
			lim.Pixels = ol.Pixels
		}
		if o.Limits.Height != 0 {
			lim.Height = ol.Height
		}
		if o.Limits.LayoutHeight != 0 {
			lim.LayoutHeight = ol.LayoutHeight
		}
	}
	maxH := lim.Height
	if o.NoImage {
		maxH = max(lim.LayoutHeight, lim.Height)
	}
	l := &layout{ctx: ctx, d: d, opts: o, lim: lim, maxHeight: maxH, faces: map[faceKey]font.Face{}}
	l.fonts = map[string]*opentype.Font{}
	l.rootFrame = &positionFrame{containing: true, op: -1, initial: image.Rect(0, 0, o.Width, 0)}
	l.frame = l.rootFrame
	defer func() {
		for _, f := range l.faces {
			f.Close()
		}
	}()
	fg := color.RGBA{0, 0, 0, 255}
	var linkColor color.RGBA
	if !d.hasAuthorColors {
		if o.Colors.Text.A > 0 {
			fg = o.Colors.Text
		}
		linkColor = o.Colors.Link
	}
	rootStyle := style{rootSize: 16, size: 16, line: 22, spacing: [2]int{2, 2}, fg: fg, defaultFg: fg, defaultLink: linkColor, explicitFg: !d.hasAuthorColors && o.Colors.Text.A > 0, vw: o.Width, vh: viewportHeight(o)}
	inspectedStyles, err := d.snapshotInspectedStyles(ctx, o.InspectIDs, lim, rootStyle)
	if err != nil {
		return nil, err
	}
	l.canvasBg, l.canvasNode = l.resolveCanvasBackground(rootStyle)
	h := l.block(d.root, 0, 0, o.Width, -1, rootStyle)
	if l.err != nil {
		return nil, l.err
	}
	l.position(h)
	if l.err != nil {
		return nil, l.err
	}
	if l.hasFragments {
		l.clipFragments()
	}
	// Visible overflow contributes to the exported canvas, not normal flow.
	for _, op := range l.ops {
		h = max(h, op.box.paintBottom())
	}
	h = max(1, h)
	if h > maxH {
		return nil, limitError("height")
	}
	if !o.NoImage && o.Width > lim.Pixels/h {
		return nil, limitError("pixels")
	}
	page := image.Rect(0, 0, o.Width, h)
	result := &Result{rootStyles: l.rootStyles, inspectedStyles: inspectedStyles, Anchors: map[string]image.Point{}, Warnings: l.warnings, WarningItems: l.warningItems, document: origDoc, Boxes: make([]Box, 0, len(l.ops)), ops: l.ops, opts: o, limits: lim, bg: l.canvasBg, size: page.Max}
	links, err := d.Links(ctx)
	if err != nil {
		return nil, err
	}
	linkIndex := map[int]int{}
	for i, link := range links {
		linkIndex[link.ID] = i
	}
	for _, op := range l.ops {
		b := op.box
		if b.Color.A > 0 && b.FontSize > 0 && (b.Clip.Empty() || b.Bounds.Union(b.InkBounds).Overlaps(b.Clip)) {
			for _, run := range op.runs {
				result.MissingGlyphs += run.missing
			}
		}
		result.Boxes = append(result.Boxes, b)
		if op.replaced != nil {
			result.Replaced = append(result.Replaced, op.replaced.box(b, page))
		}
		if b.Anchor != "" {
			if _, exists := result.Anchors[b.Anchor]; !exists {
				if p, ok := anchorPoint(b); ok {
					result.Anchors[b.Anchor] = p
				}
			}
		}
		if i, ok := linkIndex[b.LinkID]; ok && b.LinkID != 0 && !b.hidden {
			region := b.Bounds
			if region.Empty() {
				region = b.InkBounds
			}
			region = region.Intersect(page)
			if !b.Clip.Empty() {
				region = region.Intersect(b.Clip)
			}
			if !region.Empty() {
				appendLinkRegion(&links[i], region)
			}
		}
	}
	if !o.NoImage {
		result.Image = image.NewRGBA(page)
		if err := l.paint(result.Image, l.ops, page, 1); err != nil {
			return nil, err
		}
	}
	for _, link := range links {
		if len(link.Regions) > 0 {
			result.Links = append(result.Links, link)
		}
	}
	if l.err != nil {
		return nil, l.err
	}
	return result, nil
}

func (l *layout) block(n *node, x, y, w, parentHeight int, parent style) int {
	if l.err != nil {
		return y
	}
	if e := l.ctx.Err(); e != nil {
		l.err = e
		return y
	}
	return l.blockStyled(n, x, y, w, parentHeight, l.d.styled(n, parent))
}

func (l *layout) blockStyled(n *node, x, y, w, parentHeight int, s style) int {
	if n.tag == "html" && n.parent == l.d.root {
		l.rootStyles[0] = snapshotNodeStyle(n, s)
	} else if n.tag == "body" && (n.parent == l.d.root || n.parent != nil && n.parent.tag == "html" && n.parent.parent == l.d.root) {
		l.rootStyles[1] = snapshotNodeStyle(n, s)
	}
	s = l.controlSize(n, s)
	previousHidden := l.activeHidden
	l.activeHidden = s.visibilityHidden
	defer func() { l.activeHidden = previousHidden }()
	if l.err != nil {
		return y
	}
	if s.display == "none" {
		return y
	}
	replaced := l.d.replacedEntry(n)
	if replaced != nil {
		s = l.replacedStyle(n, s, w, parentHeight)
		// It overflows a narrower container instead of shrinking.
		margin := resolveEdges(s.margin, w)
		w = max(w, l.replacedWidth(n, s, w, parentHeight)+margin[1]+margin[3])
	}
	if name := anchorName(n); name != "" {
		prevSource := l.activeSource
		l.activeSource = name
		defer func() { l.activeSource = prevSource }()
	}

	previousFloats := l.floats
	containsFloats := floatContext(n, s)
	if containsFloats {
		l.floats = &floatArea{l: l}
		defer func() { l.floats = previousFloats }()
	}
	basisWidth := w
	tableStyle := s
	if n.tag == "table" {
		s.minWidth = cssLength{}
		if s.collapse {
			s.bw = [4]int{}
		}
	}
	if s.aspectRatio > 0 && n.tag != "img" && !s.width.definite(w) && s.height.definite(parentHeight) {
		hVal := s.height.resolve(parentHeight, l.d.limits.Height)
		s.width = px(int(math.Round(float64(hVal) * s.aspectRatio)))
	}
	profile := l.margins(n, s, w, parentHeight)
	margin, padding, target := boxWidth(s, w)
	if n.fragmentHost && s.display == "block" && !s.width.definite(w) && !s.maxWidth.definite(w) {
		// A placeholder holds its whole formula, not only what fits the
		// container: the clip would otherwise cut a formula wider than the
		// pane, where the same MathML written directly overflows it.
		target = max(target, l.fragmentWidth(n, s, w)-margin[1]-margin[3])
	}
	margin[0], margin[2] = profile.before, profile.after
	extra := padding[1] + padding[3] + s.borderH()
	x += margin[3]
	y += margin[0]
	if n.tag == "fieldset" {
		for _, c := range n.children {
			if c.tag == "legend" {
				ls := l.d.styled(c, s)
				if ls.display != "none" {
					y += ls.line / 2
					break
				}
			}
		}
	}
	w = target
	height := -1
	if s.height.definite(parentHeight) {
		height = s.height.resolve(parentHeight, l.d.limits.Height)
		if s.borderBox {
			height = max(0, height-padding[0]-padding[2]-s.borderV())
		}
	} else if s.aspectRatio > 0 && n.tag != "img" {
		if s.borderBox {
			boxH := int(math.Round(float64(w) / s.aspectRatio))
			height = min(l.d.limits.Height, max(0, boxH-padding[0]-padding[2]-s.borderV()))
		} else {
			cw := max(0, w-extra)
			height = min(l.d.limits.Height, max(0, int(math.Round(float64(cw)/s.aspectRatio))))
		}
	}
	kind, _ := diagramSource(n)
	constrainHeight := kind == "" && n.tag != "img" && n.tag != "table" && n.tag != "tr" && n.tag != "td" && n.tag != "th" && n.tag != "thead" && n.tag != "tbody" && n.tag != "tfoot"
	clampHeight := func(h int) int {
		content := func(v cssLength) int {
			size := v.resolve(parentHeight, l.d.limits.Height)
			if s.borderBox {
				size = max(0, size-padding[0]-padding[2]-s.borderV())
			}
			return size
		}
		if s.maxHeight.definite(parentHeight) {
			h = min(h, content(s.maxHeight))
		}
		if s.minHeight.definite(parentHeight) {
			h = max(h, content(s.minHeight))
		}
		return h
	}
	if height >= 0 && constrainHeight {
		height = clampHeight(height)
	}
	start := y
	opStart := len(l.ops)
	defer l.enterNode(n)()
	l.add(Box{Tag: n.tag}, nil)
	var frag *fragmentClip
	if n.fragmentHost {
		frag = &fragmentClip{border: s.bw}
		l.hasFragments = true
		previousFrag := l.curFrag
		l.curFrag = frag
		defer func() { l.curFrag = previousFrag }()
	}
	if s.position == "relative" || s.position == "absolute" || s.floatSide == "left" || s.floatSide == "right" {
		previous := l.frame
		zIdx := 0
		if s.position == "relative" || s.position == "absolute" {
			zIdx = s.zIndex
		}
		frame := &positionFrame{parent: previous, node: n, op: opStart, zIndex: zIdx, border: s.bw, containing: s.position == "relative" || s.position == "absolute", floating: s.position != "relative" && s.position != "absolute"}
		if s.position == "relative" {
			frame.shift = relativeOffset(s, basisWidth, parentHeight)
		}
		previous.children = append(previous.children, frame)
		l.frame = frame
		if opStart < len(l.ops) {
			l.ops[opStart].owner = frame
		}
		defer func() { l.frame = previous }()
	}
	cx, cy, cw := x+padding[3]+s.bw[3], y+padding[0]+s.bw[0], max(1, w-extra)
	contentY := cy
	var legendBounds image.Rectangle
	if kind, source := diagramSource(n); kind != "" {
		cy = l.diagram(n, kind, source, cx, cy, cw, height, s)
	} else if n.tag == "table" {
		minContent := 0
		if s.minWidth.definite(basisWidth) {
			minContent = s.minWidth.resolve(basisWidth, 16384)
			if s.borderBox {
				minContent = max(0, minContent-extra)
			}
		}
		cy, cw = l.table(n, cx, cy, cw, height, !tableStyle.width.definite(basisWidth), minContent, tableStyle)
		used := min(w, cw+extra)
		if !tableStyle.width.definite(basisWidth) && s.margin[3].unit == lengthAuto {
			spare := max(0, w-used)
			if s.margin[1].unit == lengthAuto {
				spare /= 2
			}
			x += spare
			for i := opStart + 1; i < len(l.ops); i++ {
				l.ops[i].box.translate(image.Pt(spare, 0))
			}
		}
		w = used
	} else if s.display == "block math" || s.display == "inline math" {
		cy = l.layoutBlockMath(n, x, start, w, cx, cy, cw, height, basisWidth, opStart, s)
	} else if s.display == "flex" || s.display == "inline-flex" {
		cy = l.flex(n, cx, cy, cw, height, s)
	} else if s.display == "grid" || s.display == "inline-grid" {
		cy = l.grid(n, cx, cy, cw, height, s)
	} else if n.tag == "ul" || n.tag == "ol" {
		index := listStart(n)
		step := listStep(n)
		for _, child := range displayedChildren(n) {
			if child.tag != "li" {
				continue
			}
			cs := l.d.styled(child, s)
			if cs.display == "none" {
				continue
			}
			if n.tag == "ol" {
				index = listNumber(child.attrs["value"], index)
			}
			marker := formatListMarker(resolveListStyleType(n, child, cs), index)
			index += step
			indent := min(max(0, cw-1), max(24, font.MeasureString(l.face(s), marker+" ").Ceil()))
			markerY := cy
			firstOp := len(l.ops)
			cy = l.block(child, cx+indent, cy, max(1, cw-indent), height, s)
			for _, op := range l.ops[firstOp:] {
				// Fragment text can sit anywhere; the marker follows host text.
				if op.box.Tag == "text" && op.frag == nil {
					markerY = op.box.Bounds.Min.Y
					break
				}
			}
			if marker != "" && !cs.hidden {
				l.add(Box{Bounds: image.Rect(cx, markerY, cx+indent, markerY+s.line), Tag: "marker", Text: marker, Baseline: l.baseline(s), WordSpacing: s.wordSpacing, LetterSpacing: s.letterSpacing, FontSize: s.size, Bold: s.bold, SmallCaps: s.smallCaps, FontFamily: s.family, Italic: s.italic, Color: s.fg}, nil)
			}
			cy = max(cy, markerY+s.line)
		}
	} else if n.tag == "img" {
		src := l.opts.Images[n.attrs["src"]]
		if src != nil && !src.Bounds().Empty() {
			iw, h := imageSizeStyled(n, s, src.Bounds().Size(), s.width.definite(cw), cw, height)
			h = min(h, l.d.limits.Height)
			imgSrc := prepareImageSource(src, iw, h, s)
			l.add(Box{Bounds: image.Rect(cx, cy, cx+iw, cy+h), Tag: "img", LinkID: s.linkID}, imgSrc)
			cy += h
			if !s.width.definite(basisWidth) {
				w = min(w, iw+extra)
			}
		} else if alt := cleanText(n.attrs["alt"]); alt != "" {
			altNode := &node{text: "[image: " + alt + "]"}
			textStyle := s
			textStyle.width, textStyle.minWidth, textStyle.maxWidth = cssLength{}, cssLength{}, cssLength{}
			textStyle.margin, textStyle.padding, textStyle.bw = [4]cssLength{}, [4]cssLength{}, [4]int{}
			altMin, _ := l.preferredCell(&node{children: []*node{altNode}}, textStyle, cw)
			if iw, ih, ok := altClipBox(n, s, cw, height, l.d.limits.Height); ok && altMin > iw {
				// A sized placeholder narrower than its alt text keeps the
				// image box and clips one line of alt text to it, as browsers
				// do, instead of stacking characters and growing the line.
				altStyle := s
				altStyle.whiteSpace = "nowrap"
				clip := image.Rect(cx, cy, cx+iw, cy+ih)
				start := len(l.ops)
				l.flow([]*node{altNode}, cx, cy, iw, altStyle, altStyle)
				for i := start; i < len(l.ops); i++ {
					inter := clip
					if !l.ops[i].box.Clip.Empty() {
						inter = l.ops[i].box.Clip.Intersect(clip)
					}
					if inter.Empty() {
						inter = image.Rect(-1, -1, 0, 0)
					}
					l.ops[i].box.Clip = inter
				}
				cy += ih
				if !s.width.definite(basisWidth) {
					w = min(w, iw+extra)
				}
			} else {
				cy = l.flow([]*node{altNode}, cx, cy, cw, s, s)
			}
		} else if iw, ih, ok := missingImageSpacer(n, s, cw, height, l.d.limits.Height); ok {
			l.add(Box{Bounds: image.Rect(cx, cy, cx+iw, cy+ih), Tag: "img", LinkID: s.linkID}, nil)
			cy += ih
			if !s.width.definite(basisWidth) {
				w = min(w, iw+extra)
			}
		}
	} else if replaced != nil {
		// The host's content is painted with the box.
	} else if n.tag == "tr" {
		cells := []*node{}
		for _, c := range displayedChildren(n) {
			if c.tag == "td" || c.tag == "th" {
				cells = append(cells, c)
			}
		}
		for i, c := range cells {
			left := cw * i / len(cells)
			right := cw * (i + 1) / len(cells)
			cy = max(cy, l.block(c, cx+left, contentY, max(1, right-left), height, s))
		}
	} else {
		var inline []*node
		pending, atTop := 0, true
		var pendingStrut marginStrut
		flush := func() {
			if len(inline) > 0 {
				before := cy
				firstStyle := s
				if atTop && len(n.firstLineDecl) > 0 {
					firstStyle = l.d.styled(&node{tag: "span", decl: n.firstLineDecl}, s)
				}
				cy = l.flow(inline, cx, cy, cw, s, firstStyle)
				if cy != before {
					pending = 0
					pendingStrut = marginStrut{}
					atTop = false
				}
				inline = nil
			}
		}
		for _, c := range displayedChildren(n) {
			cs := l.d.styled(c, s)
			if cs.display == "none" {
				continue
			}
			if n.tag == "fieldset" && c.tag == "legend" && legendBounds.Empty() {
				flush()
				ls, lw := l.resolveInlineBlock(c, cs, cw)
				first := len(l.ops)
				bottom := l.blockStyled(c, cx, cy, lw, height, ls)
				h := bottom - cy
				delta := image.Pt(0, start-h/2-cy)
				for i := first; i < len(l.ops); i++ {
					l.ops[i].box.translate(delta)
				}
				if first < len(l.ops) {
					legendBounds = l.ops[first].box.Bounds
				}
				cy += h / 2
				continue
			}
			if cs.position == "absolute" {
				flush()
				l.queueAbsolute(c, cs, cx, cy)
				continue
			}
			if cs.floatSide == "left" || cs.floatSide == "right" {
				flush()
				l.floats.place(c, cs, cx, cy, cw, height)
				continue
			}
			if kind, source := diagramSource(c); kind != "" {
				if inlineLevelDiagram(kind, source, cs.display) {
					inline = append(inline, c)
					continue
				}
			} else if c.tag == "" || cs.display == "inline" || cs.display == "inline-block" || cs.display == "inline-flex" || cs.display == "inline-grid" || cs.display == "inline math" || cs.display == "inline-table" || c.tag == "br" {
				inline = append(inline, c)
				continue
			}
			flush()
			childMargins := l.margins(c, cs, cw, height)
			collapsed := pendingStrut.join(childMargins.beforeStrut).value()
			input := cy - pending + collapsed - childMargins.before
			if atTop && profile.top {
				input = cy - childMargins.before
			}
			if l.floats != nil {
				input = max(input, l.floats.clear(input+childMargins.before, cs.clear)-childMargins.before)
			}
			cy = l.blockStyled(c, cx, input, cw, height, cs)
			if atTop && profile.top && childMargins.through {
				pending = 0
				pendingStrut = marginStrut{}
				continue
			}
			if childMargins.through {
				pendingStrut = pendingStrut.join(childMargins.afterStrut)
				pending = pendingStrut.value()
			} else {
				pendingStrut = childMargins.afterStrut
				pending = childMargins.after
				atTop = false
			}
		}
		flush()
		if profile.bottom {
			cy -= pending
		}
	}
	if containsFloats && len(l.floats.boxes) > 0 {
		cy = max(cy, l.floats.bottom())
	}
	// Definite block heights size the box even when content overflows.
	// Tables/cells retain their minimum-height rules; replaced content keeps
	// the size chosen by its image/diagram layout.
	if height >= 0 && constrainHeight {
		cy = contentY + height
	} else {
		cy = max(cy, contentY+max(0, height))
	}
	if constrainHeight {
		cy = contentY + clampHeight(cy-contentY)
	}
	cy += padding[2] + s.bw[2]
	if l.err != nil {
		return cy
	}
	if opStart < len(l.ops) {
		bg := s.bg
		if n == l.canvasNode || s.hidden {
			bg = color.RGBA{}
		}
		anchor := anchorName(n)
		srcID := anchor
		if srcID == "" {
			srcID = l.activeSource
		}
		mDepth := l.ops[opStart].box.MathDepth
		mNodeID := l.ops[opStart].box.MathNodeID
		mRootID := l.ops[opStart].box.MathRootID
		l.ops[opStart].box = Box{Bounds: image.Rect(x, start, x+w, cy), Tag: n.tag, Anchor: anchor, SourceID: srcID, Color: bg, LinkID: s.linkID, MathDepth: mDepth, MathNodeID: mNodeID, MathRootID: mRootID, hidden: s.visibilityHidden, radii: s.rounded(image.Rect(x, start, x+w, cy))}
		l.stampFragment(&l.ops[opStart].box)
		if !s.hidden && s.bgImage != "" && s.bgImage != "none" {
			l.ops[opStart].source = l.renderBackgroundImage(w, cy-start, s)
		}
		if replaced != nil {
			l.ops[opStart].replaced = l.replacedOp(replaced, s, w)
		}
	}
	// A placeholder clips its fragment whatever its overflow; clipFragments
	// later narrows the clip to where the placeholder finally lands.
	if s.overflow == "hidden" || s.overflow == "clip" || frag != nil {
		clip := image.Rect(x+s.bw[3], start+s.bw[0], x+w-s.bw[1], cy-s.bw[2])
		if clip.Empty() {
			clip = image.Rect(-1, -1, 0, 0)
		}
		for i := opStart + 1; i < len(l.ops); i++ {
			if l.ops[i].box.Clip.Empty() {
				l.ops[i].box.Clip = clip
			} else {
				inter := l.ops[i].box.Clip.Intersect(clip)
				if inter.Empty() {
					inter = image.Rect(-1, -1, 0, 0)
				}
				l.ops[i].box.Clip = inter
			}
			if frag != nil {
				l.ops[i].frag = frag
			}
		}
	}
	l.paintControl(n, image.Rect(cx, contentY, cx+cw, cy-padding[2]-s.bw[2]), s)
	if !s.hidden {
		if n.tag == "input" && inputType(n) == "radio" {
			l.paintRadio(image.Rect(x, start, x+w, cy), n, s)
		} else if !legendBounds.Empty() {
			top := s
			s.bw[0] = 0
			l.paintBorders(image.Rect(x, start, x+w, cy), s)
			top.bw[1], top.bw[2], top.bw[3] = 0, 0, 0
			l.paintBorders(image.Rect(x, start, max(x, legendBounds.Min.X-2), cy), top)
			l.paintBorders(image.Rect(min(x+w, legendBounds.Max.X+2), start, x+w, cy), top)
		} else {
			l.paintBorders(image.Rect(x, start, x+w, cy), s)
		}
	}
	if frag != nil && opStart < len(l.ops) {
		frag.ops = len(l.ops) - opStart
		l.ops[opStart].frag, l.ops[opStart].fragBox = frag, true
	}
	if cy+margin[2] > l.pageHeightLimit() {
		l.err = limitError("height")
	}
	if profile.through {
		return cy
	}
	return cy + margin[2]
}

func (l *layout) paintBorders(r image.Rectangle, s style) {
	if !s.hasBorder() || r.Empty() {
		return
	}
	radii := s.rounded(r)
	uniform := true
	for i := range 4 {
		if s.bw[i] != s.bw[0] || s.borderColor(i) != s.borderColor(0) || s.borderStyle[i] != "solid" {
			uniform = false
		}
	}
	if radii != ([4][2]float64{}) && uniform {
		inner := r.Inset(s.bw[0])
		ir := radii
		for i := range 4 {
			for j := range 2 {
				ir[i][j] = max(0, ir[i][j]-float64(s.bw[0]))
			}
		}
		l.add(Box{Bounds: r, Color: s.borderColor(0), Tag: "border", radii: radii, roundInner: inner, innerRadii: ir}, nil)
		return
	}
	bTop, bBottom := s.bw[0], s.bw[2]
	if bTop+bBottom > r.Dy() {
		sides := apportion([]int{bTop, bBottom}, r.Dy())
		bTop, bBottom = sides[0], sides[1]
	}
	bLeft, bRight := s.bw[3], s.bw[1]
	if bLeft+bRight > r.Dx() {
		sides := apportion([]int{bLeft, bRight}, r.Dx())
		bLeft, bRight = sides[0], sides[1]
	}
	paintEdge := func(side int, seg image.Rectangle, horizontal bool) {
		if s.bw[side] <= 0 {
			return
		}
		c := s.borderColor(side)
		st := s.borderStyle[side]
		if st == "dashed" || st == "dotted" {
			if seg.Empty() {
				return
			}
			if horizontal {
				t := max(1, seg.Dy())
				dash, step := t, 2*t
				if st == "dashed" {
					dash, step = 2*t, 3*t
				}
				for x := seg.Min.X; x < seg.Max.X && l.err == nil; x += step {
					l.add(Box{Bounds: image.Rect(x, seg.Min.Y, min(seg.Max.X, x+dash), seg.Max.Y), Color: c, Tag: "border"}, nil)
				}
			} else {
				t := max(1, seg.Dx())
				dash, step := t, 2*t
				if st == "dashed" {
					dash, step = 2*t, 3*t
				}
				for y := seg.Min.Y; y < seg.Max.Y && l.err == nil; y += step {
					l.add(Box{Bounds: image.Rect(seg.Min.X, y, seg.Max.X, min(seg.Max.Y, y+dash)), Color: c, Tag: "border"}, nil)
				}
			}
			return
		}
		l.add(Box{Bounds: seg, Color: c, Tag: "border"}, nil)
	}
	paintEdge(0, image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+bTop), true)
	paintEdge(2, image.Rect(r.Min.X, r.Max.Y-bBottom, r.Max.X, r.Max.Y), true)
	paintEdge(3, image.Rect(r.Min.X, r.Min.Y+bTop, r.Min.X+bLeft, r.Max.Y-bBottom), false)
	paintEdge(1, image.Rect(r.Max.X-bRight, r.Min.Y+bTop, r.Max.X, r.Max.Y-bBottom), false)
}

// inlineLevelDiagram reports a diagram that flows with surrounding text: a CSS
// inline-block (GitHub octicons), or an icon-sized SVG left at its default
// inline display, which browsers lay out as an inline replaced box. A
// full-size SVG at inline display still breaks the line, as it did before.
func inlineLevelDiagram(kind, source, display string) bool {
	switch display {
	case "inline-block", "inline-flex", "inline-grid":
		return true
	case "inline":
		return isIconSVG(kind, source)
	}
	return false
}

func (l *layout) resolveInlineBlock(n *node, ib style, baseW int) (style, int) {
	ib = l.controlSize(n, ib)
	for i := range ib.margin {
		if ib.margin[i].unit == lengthPercent {
			ib.margin[i] = px(ib.margin[i].resolveSigned(baseW, 256))
		}
		if ib.margin[i].unit == lengthAuto {
			ib.margin[i] = px(0)
		}
		if ib.padding[i].unit == lengthPercent {
			ib.padding[i] = px(ib.padding[i].resolve(baseW, 256))
		}
	}
	for _, v := range []*cssLength{&ib.width, &ib.minWidth, &ib.maxWidth} {
		if v.unit == lengthPercent {
			*v = px(v.resolve(baseW, 4096))
		}
	}
	if !ib.width.definite(baseW) {
		minimum, preferred := l.preferredCell(n, ib, baseW)
		m, p := resolveEdges(ib.margin, baseW), resolveEdges(ib.padding, baseW)
		avail := max(0, baseW-m[1]-m[3])
		size := max(0, min(preferred, max(minimum, avail))-m[1]-m[3])
		if n.fragmentHost && !ib.maxWidth.definite(baseW) {
			// A placeholder holds its whole formula, not the line width.
			size = max(0, l.fragmentWidth(n, ib, baseW)-m[1]-m[3])
		}
		if !ib.borderBox {
			size = max(0, size-p[1]-p[3]-ib.borderH())
		}
		ib.width = px(size)
	}
	widthBasis := baseW
	if (isControl(n) || placeholderSizeKnown(n) || n.fragmentHost || l.d.replacedEntry(n) != nil) && ib.width.definite(baseW) {
		m, p := resolveEdges(ib.margin, baseW), resolveEdges(ib.padding, baseW)
		outer := ib.width.resolve(baseW, 16384)
		if !ib.borderBox {
			outer += p[1] + p[3] + ib.borderH()
		}
		widthBasis = max(baseW, outer+m[1]+m[3])
	}
	m, _, target := boxWidth(ib, widthBasis)
	return ib, target + m[1] + m[3]
}

func (l *layout) flow(nodes []*node, x, y, w int, normalStyle, firstLineStyle style) int {
	s := firstLineStyle
	baseX, baseW := x, w
	lineHeight := 0
	px := x
	lineStart := len(l.ops)
	hasText, lineReady, firstLine := false, false, true
	type activeSpan struct {
		node    *node
		st      style
		bg      color.RGBA
		margin  [4]int
		padding [4]int
		startOp int
	}
	type lineItemSpan struct {
		startOp, endOp  int
		ascent, descent int
		isMath          bool
	}
	var lineItems []lineItemSpan
	hasLineMath := false
	var activeSpans []*activeSpan
	paintSpanBorder := func(sp *activeSpan) {
		if !sp.st.hasBorder() || sp.st.hidden {
			return
		}
		minX, maxX := px, px
		hasSpanBox := false
		for i := max(sp.startOp, lineStart); i < len(l.ops); i++ {
			op := &l.ops[i]
			if op.frag != nil && !op.fragBox {
				continue // fragment content counts as its placeholder's box
			}
			b := op.box
			if b.Tag == "text" || b.Tag == "img" || op.fragBox {
				if !hasSpanBox {
					minX, maxX = b.Bounds.Min.X, b.Bounds.Max.X
					hasSpanBox = true
				} else {
					minX = min(minX, b.Bounds.Min.X)
					maxX = max(maxX, b.Bounds.Max.X)
				}
			}
		}
		if hasSpanBox {
			l.paintBorders(image.Rect(minX-sp.padding[3]-sp.st.bw[3], y, maxX+sp.padding[1]+sp.st.bw[1], y+sp.st.line), sp.st)
		}
	}
	prepareLine := func() {
		if lineReady {
			return
		}
		old := image.Pt(x, y)
		if l.floats != nil && len(l.floats.boxes) > 0 {
			x, y, w = l.floats.line(baseX, y, baseW, max(lineHeight, s.line))
		}
		delta := image.Pt(x, y).Sub(old)
		for i := lineStart; i < len(l.ops); i++ {
			op := &l.ops[i]
			if op.owner == l.frame && (op.box.Tag == "anchor" || op.box.Tag == "position-anchor") {
				op.box.translate(delta)
			}
		}
		px = x
		if firstLine {
			indent := max(-w, min(w, s.textIndent.offset(baseW)))
			px = max(x, min(x+w, x+indent))
		}
		lineReady = true
	}
	pendingSpace := false
	var pendingSpaceStyle style
	var pendingSpaceBg color.RGBA
	pendingLeft := 0
	spaceWraps := false
	preStart := true
	preColumn := 0
	prefix := "\n"
	paintSpace := func(px, space int) {
		if space <= 0 || pendingSpaceStyle.hidden {
			return
		}
		if pendingSpaceBg.A > 0 {
			l.rect(image.Rect(px, y, px+space, y+pendingSpaceStyle.line), pendingSpaceBg, "span")
		}
		if (pendingSpaceStyle.underline || pendingSpaceStyle.strike) && pendingSpaceStyle.size > 0 && pendingSpaceStyle.fg.A > 0 {
			sf := l.face(pendingSpaceStyle)
			base := l.baseline(pendingSpaceStyle)
			if pendingSpaceStyle.vertical == "sub" {
				base += max(2, pendingSpaceStyle.size/4)
			} else if pendingSpaceStyle.vertical == "sup" || pendingSpaceStyle.vertical == "super" {
				base = max(pendingSpaceStyle.size, base-max(2, pendingSpaceStyle.size/3))
			}
			if pendingSpaceStyle.strike {
				yy := y + base - sf.Metrics().Ascent.Ceil()/3
				l.add(Box{Bounds: image.Rect(px, yy, px+space, yy+1), Color: pendingSpaceStyle.fg, Tag: "strike", LinkID: pendingSpaceStyle.linkID}, nil)
			}
			if pendingSpaceStyle.underline {
				l.add(Box{Bounds: image.Rect(px, y+base+1, px+space, y+base+2), Color: pendingSpaceStyle.fg, Tag: "underline", LinkID: pendingSpaceStyle.linkID}, nil)
			}
		}
	}
	finishLine := func(wrapped bool) {
		prepareLine()
		if hasLineMath && len(lineItems) > 0 {
			// Align alphabetic baselines of inline math, inline-blocks, and text runs on this line.
			maxAsc, maxDesc := 0, 0
			covered := make([]bool, len(l.ops)-lineStart)
			for _, it := range lineItems {
				maxAsc = max(maxAsc, it.ascent)
				maxDesc = max(maxDesc, it.descent)
				for idx := max(lineStart, it.startOp); idx < min(len(l.ops), it.endOp); idx++ {
					covered[idx-lineStart] = true
				}
			}
			for idx := lineStart; idx < len(l.ops); idx++ {
				if covered[idx-lineStart] || l.ops[idx].owner != l.frame {
					continue
				}
				b := l.ops[idx].box
				if b.Tag == "text" && b.Baseline > 0 {
					asc := (b.Bounds.Min.Y - y) + b.Baseline
					desc := b.Bounds.Max.Y - (y + asc)
					maxAsc = max(maxAsc, asc)
					maxDesc = max(maxDesc, desc)
				}
			}
			if maxAsc > 0 {
				for _, it := range lineItems {
					dy := maxAsc - it.ascent
					if dy != 0 {
						for idx := max(lineStart, it.startOp); idx < min(len(l.ops), it.endOp); idx++ {
							if l.ops[idx].owner == l.frame {
								l.ops[idx].box.translate(image.Pt(0, dy))
							}
						}
					}
				}
				for idx := lineStart; idx < len(l.ops); idx++ {
					if covered[idx-lineStart] || l.ops[idx].owner != l.frame {
						continue
					}
					b := l.ops[idx].box
					if b.Tag == "text" && b.Baseline > 0 {
						asc := (b.Bounds.Min.Y - y) + b.Baseline
						dy := maxAsc - asc
						if dy != 0 {
							l.ops[idx].box.translate(image.Pt(0, dy))
						}
					} else if b.Tag == "span" || b.Tag == "underline" || b.Tag == "strike" {
						asc := l.baseline(s)
						dy := maxAsc - asc
						if dy > 0 {
							l.ops[idx].box.translate(image.Pt(0, dy))
						}
					}
				}
				lineHeight = max(lineHeight, maxAsc+maxDesc)
			}
		}
		lineItems = nil
		hasLineMath = false
		for _, sp := range activeSpans {
			paintSpanBorder(sp)
		}
		used := px - x
		shift := 0
		if s.align == "center" {
			shift = max(0, (w-used)/2)
		} else if s.align == "right" {
			shift = max(0, w-used)
		} else if wrapped && s.align == "justify" && used < w {
			var textOps []int
			for i := lineStart; i < len(l.ops); i++ {
				// A placeholder spreads as one unit: its text neither moves
				// alone nor counts as a gap.
				op := &l.ops[i]
				if op.owner == l.frame && (op.fragBox || op.frag == nil && op.box.Tag == "text") {
					textOps = append(textOps, i)
				}
			}
			if len(textOps) > 1 {
				spare := w - used
				gaps := len(textOps) - 1
				for idx := 1; idx < len(textOps); idx++ {
					dx := spare * idx / gaps
					i := textOps[idx]
					end := i + 1
					if l.ops[i].fragBox {
						end = min(len(l.ops), i+l.ops[i].frag.ops)
					}
					for j := i; j < end; j++ {
						if l.ops[j].owner == l.frame {
							l.ops[j].box.translate(image.Pt(dx, 0))
						}
					}
				}
			}
		}
		for i := lineStart; i < len(l.ops); i++ {
			if l.ops[i].owner == l.frame {
				l.ops[i].box.translate(image.Pt(shift, 0))
			}
		}
		y += lineHeight
		if y > l.pageHeightLimit() {
			l.err = limitError("height")
		}
		lineHeight = 0
		x, w = baseX, baseW
		px = x
		firstLine = false
		s = normalStyle
		lineReady = false
		lineStart = len(l.ops)
		hasText = false
		pendingSpace = false
		pendingSpaceBg = color.RGBA{}
		pendingLeft = 0
		spaceWraps = false
		parentSt := s
		var parentBg color.RGBA
		for _, sp := range activeSpans {
			sp.st = l.d.styled(sp.node, parentSt)
			sp.bg = parentBg
			if sp.st.hidden {
				sp.bg = color.RGBA{}
			} else if sp.st.bg.A > 0 {
				sp.bg = sp.st.bg
			}
			sp.margin, sp.padding = resolveEdges(sp.st.margin, baseW), resolveEdges(sp.st.padding, baseW)
			sp.startOp = len(l.ops)
			pendingLeft += sp.margin[3] + sp.st.bw[3] + sp.padding[3]
			parentSt = sp.st
			parentBg = sp.bg
		}
	}
	newline := func() { finishLine(false) }
	wrapLine := func() { finishLine(true) }
	parentH := -1
	if s.height.definite(-1) {
		parentH = s.height.resolve(-1, l.d.limits.Height)
	}
	curContext := func(sp *activeSpan) (style, color.RGBA) {
		if sp != nil {
			return sp.st, sp.bg
		}
		return s, color.RGBA{}
	}
	var visit func(*node, *activeSpan)
	visit = func(n *node, parentSpan *activeSpan) {
		if l.err != nil {
			return
		}
		st, inlineBg := curContext(parentSpan)
		previousHidden := l.activeHidden
		l.activeHidden = st.visibilityHidden
		defer func() { l.activeHidden = previousHidden }()
		defer l.enterNode(n)()
		var computed style
		if n.tag != "" {
			computed = l.d.styled(n, st)
			l.activeHidden = computed.visibilityHidden
			if computed.display == "none" {
				return
			}
			if computed.floatSide == "left" || computed.floatSide == "right" {
				if hasText {
					newline()
				}
				l.floats.place(n, computed, baseX, y, baseW, parentH)
				lineReady = false
				return
			}
			if computed.position == "absolute" {
				l.queueAbsolute(n, computed, px, y)
				return
			}
		}
		if n.tag == "br" {
			lineHeight = max(lineHeight, computed.line)
			prefix += "\n"
			newline()
			return
		}
		if kind, source := diagramSource(n); kind != "" {
			if computed.display == "none" {
				return
			}
			// Inline-level diagrams take the inline-block path below and stay
			// in the line; everything else breaks it.
			if inlineLevelDiagram(kind, source, computed.display) {
				if computed.display == "inline" {
					computed.display = "inline-block"
				}
			} else {
				if hasText {
					newline()
				}
				y = l.block(n, x, y, w, parentH, st)
				px = x
				lineStart = len(l.ops)
				lineHeight = 0
				hasText = false
				pendingSpace = false
				pendingSpaceBg = color.RGBA{}
				return
			}
		}
		if n.tag != "" {
			st = computed
			if n.fragmentHost && (st.display == "inline" || st.display == "inline math") {
				// Never laid out without a box: the box clips the fragment.
				st.display = "inline-block"
			}
			if st.position == "absolute" {
				l.queueAbsolute(n, st, px, y)
				return
			}
			if st.display == "none" {
				return
			}
			if n.tag == "img" {
				src := l.opts.Images[n.attrs["src"]]
				margin, padding := resolveEdges(st.margin, baseW), resolveEdges(st.padding, baseW)
				imgH := -1
				if st.height.definite(parentH) {
					imgH = st.height.resolve(parentH, l.d.limits.Height)
					if st.borderBox {
						imgH = max(0, imgH-padding[0]-padding[2]-st.borderV())
					}
				}
				if imgH >= 0 {
					if st.maxHeight.definite(parentH) {
						mh := st.maxHeight.resolve(parentH, l.d.limits.Height)
						if st.borderBox {
							mh = max(0, mh-padding[0]-padding[2]-st.borderV())
						}
						imgH = min(imgH, mh)
					}
					if st.minHeight.definite(parentH) {
						mh := st.minHeight.resolve(parentH, l.d.limits.Height)
						if st.borderBox {
							mh = max(0, mh-padding[0]-padding[2]-st.borderV())
						}
						imgH = max(imgH, mh)
					}
				}
				availW := max(1, baseW-margin[1]-margin[3]-padding[1]-padding[3]-st.borderH())
				var iw, ih int
				if src == nil || src.Bounds().Empty() {
					if alt := cleanText(n.attrs["alt"]); alt != "" {
						sp := &activeSpan{node: n, st: st, bg: inlineBg}
						if st.bg.A > 0 {
							sp.bg = st.bg
						}
						visit(&node{text: "[image: " + alt + "]"}, sp)
						return
					}
					var ok bool
					iw, ih, ok = missingImageSpacer(n, st, availW, parentH, l.d.limits.Height)
					if !ok {
						if name := anchorName(n); name != "" || st.linkID != 0 {
							l.add(Box{Tag: "anchor", Anchor: name, SourceID: name, LinkID: st.linkID, Bounds: image.Rect(px, y, px+1, y+st.line)}, nil)
						}
						return
					}
					src = nil
				} else {
					hasCSSW := st.width.definite(baseW)
					targetW := availW
					if hasCSSW {
						targetW = st.width.resolve(baseW, 16384)
						if st.borderBox {
							targetW = max(0, targetW-padding[1]-padding[3]-st.borderH())
						}
					}
					if st.maxWidth.definite(baseW) {
						mw := st.maxWidth.resolve(baseW, 16384)
						if st.borderBox {
							mw = max(0, mw-padding[1]-padding[3]-st.borderH())
						}
						targetW = min(targetW, mw)
					}
					if st.minWidth.definite(baseW) {
						mw := st.minWidth.resolve(baseW, 16384)
						if st.borderBox {
							mw = max(0, mw-padding[1]-padding[3]-st.borderH())
						}
						targetW = max(targetW, mw)
					}
					targetW = max(1, min(availW, targetW))
					iw, ih = imageSizeStyled(n, st, src.Bounds().Size(), hasCSSW || st.maxWidth.definite(baseW) || st.minWidth.definite(baseW), targetW, imgH)
					ih = min(ih, l.d.limits.Height)
				}
				outerW := iw + padding[1] + padding[3] + st.borderH() + margin[1] + margin[3]
				outerH := ih + padding[0] + padding[2] + st.borderV() + margin[0] + margin[2]
				prepareLine()
				if pendingSpace && prefix == "" {
					prefix = " "
				}
				space := 0
				if pendingSpace && hasText {
					space = l.glyphAdvanceStyled(pendingSpaceStyle, l.face(pendingSpaceStyle), ' ')
				}
				if (st.whiteSpace != "nowrap" && !st.pre || spaceWraps) && px > x && px+space+pendingLeft+outerW > x+w {
					wrapLine()
					prepareLine()
					space = 0
				}
				paintSpace(px, space)
				px += space + pendingLeft
				pendingLeft = 0
				pendingSpace = false
				pendingSpaceBg = color.RGBA{}
				spaceWraps = false
				lh := max(max(lineHeight, st.line), outerH)
				vOff := 0
				switch st.vertical {
				case "bottom":
					vOff = lh - outerH
				case "middle":
					vOff = (lh - outerH) / 2
				}
				ix := px + margin[3] + st.bw[3] + padding[3]
				iy := y + vOff + margin[0] + st.bw[0] + padding[0]
				var shift image.Point
				if st.position == "relative" {
					shift = relativeOffset(st, baseW, parentH)
				}
				imgSrc := prepareImageSource(src, iw, ih, st)
				l.add(Box{Bounds: image.Rect(ix, iy, ix+iw, iy+ih).Add(shift), Tag: "img", Anchor: anchorName(n), LinkID: st.linkID}, imgSrc)
				if st.hasBorder() && !st.hidden {
					bRect := image.Rect(px+margin[3], y+vOff+margin[0], px+margin[3]+iw+padding[1]+padding[3]+st.borderH(), y+vOff+margin[0]+ih+padding[0]+padding[2]+st.borderV()).Add(shift)
					l.paintBorders(bRect, st)
				}
				px += outerW
				lineHeight = max(lineHeight, outerH)
				hasText = true
				prefix = ""
				return
			}
			if st.display == "inline math" {
				prepareLine()
				if pendingSpace && prefix == "" {
					prefix = " "
				}
				space := 0
				if pendingSpace && hasText {
					space = l.glyphAdvanceStyled(pendingSpaceStyle, l.face(pendingSpaceStyle), ' ')
				}
				outerW, asc, desc := l.measureInlineMath(n, st, baseW)
				if (s.whiteSpace != "nowrap" && !s.pre || spaceWraps) && px > x && px+space+pendingLeft+outerW > x+w {
					wrapLine()
					prepareLine()
					space = 0
				}
				paintSpace(px, space)
				px += space + pendingLeft
				pendingLeft = 0
				pendingSpace = false
				pendingSpaceBg = color.RGBA{}
				spaceWraps = false
				startOp := len(l.ops)
				usedW, usedAsc, usedDesc := l.placeInlineMath(n, px, y, baseW, parentH, st)
				lineItems = append(lineItems, lineItemSpan{
					startOp: startOp,
					endOp:   len(l.ops),
					ascent:  usedAsc,
					descent: usedDesc,
					isMath:  true,
				})
				hasLineMath = true
				_ = asc
				_ = desc
				px += usedW
				lineHeight = max(lineHeight, usedAsc+usedDesc)
				hasText = true
				prefix = ""
				return
			}
			if st.display == "inline-block" || st.display == "inline-flex" || st.display == "inline-grid" || st.display == "inline-table" {
				ibStyle := st
				if st.display == "inline-table" {
					ibStyle.display = "inline-block"
				}
				ib, outerW := l.resolveInlineBlock(n, l.replacedStyle(n, ibStyle, baseW, parentH), baseW)
				if st.display == "inline-flex" {
					ib.display = "flex"
				} else if st.display == "inline-grid" {
					ib.display = "grid"
				} else if st.display == "inline-table" {
					ib.display = "table"
				}
				prepareLine()
				if pendingSpace && prefix == "" {
					prefix = " "
				}
				space := 0
				if pendingSpace && hasText {
					space = l.glyphAdvanceStyled(pendingSpaceStyle, l.face(pendingSpaceStyle), ' ')
				}
				if (st.whiteSpace != "nowrap" && !st.pre || spaceWraps) && px > x && px+space+pendingLeft+outerW > x+w {
					wrapLine()
					prepareLine()
					space = 0
				}
				paintSpace(px, space)
				px += space + pendingLeft
				pendingLeft = 0
				pendingSpace = false
				pendingSpaceBg = color.RGBA{}
				spaceWraps = false
				startOp := len(l.ops)
				endY := l.blockStyled(n, px, y, max(1, outerW), parentH, ib)
				ibAsc := endY - y
				ibDesc := 0
				for idx := len(l.ops) - 1; idx >= startOp; idx-- {
					tb := l.ops[idx].box
					if tb.Tag == "text" && tb.Baseline > 0 {
						ibAsc = (tb.Bounds.Min.Y - y) + tb.Baseline
						ibDesc = (endY - y) - ibAsc
						break
					}
				}
				if n.fragmentHost {
					// Its formula sits on the baseline, as inline math does.
					ibAsc = l.fragmentBaseline(n, startOp, y, endY)
					ibDesc = (endY - y) - ibAsc
					hasLineMath = true
				}
				lineItems = append(lineItems, lineItemSpan{
					startOp: startOp,
					endOp:   len(l.ops),
					ascent:  ibAsc,
					descent: ibDesc,
				})
				px += outerW
				lineHeight = max(lineHeight, endY-y)
				hasText = true
				prefix = ""
				return
			}
			if st.display != "inline" {
				if hasText {
					newline()
				}
				y = l.blockStyled(n, x, y, w, parentH, st)
				px = x
				lineStart = len(l.ops)
				lineHeight = 0
				hasText = false
				pendingSpace = false
				pendingSpaceBg = color.RGBA{}
				return
			}
			if st.hidden {
				inlineBg = color.RGBA{}
			} else if st.bg.A > 0 {
				inlineBg = st.bg
			}
			margin, padding := resolveEdges(st.margin, baseW), resolveEdges(st.padding, baseW)
			pendingLeft += margin[3] + st.bw[3] + padding[3]
			anchorOp := -1
			if name := anchorName(n); name != "" {
				prevSource := l.activeSource
				l.activeSource = name
				defer func() { l.activeSource = prevSource }()
				anchorOp = len(l.ops)
				l.add(Box{Tag: "anchor", Anchor: name, SourceID: name, Bounds: image.Rect(px, y, px+1, y+st.line)}, nil)
			}
			sp := &activeSpan{node: n, st: st, bg: inlineBg, margin: margin, padding: padding, startOp: len(l.ops)}
			activeSpans = append(activeSpans, sp)
			for _, c := range displayedChildren(n) {
				visit(c, sp)
			}
			activeSpans = activeSpans[:len(activeSpans)-1]
			if n.tag == "a" && st.linkID != 0 && anchorOp >= 0 {
				hasLinkBox := false
				for i := sp.startOp; i < len(l.ops); i++ {
					if l.ops[i].box.LinkID == st.linkID {
						hasLinkBox = true
						break
					}
				}
				if !hasLinkBox {
					l.ops[anchorOp].box.LinkID = st.linkID
				}
			}
			paintSpanBorder(sp)
			if pendingSpace && (sp.st.underline || sp.st.strike || sp.st.linkID != 0) {
				pendingSpaceStyle, _ = curContext(parentSpan)
			}
			if hasText && !pendingSpace {
				px += sp.padding[1] + sp.st.bw[1] + sp.margin[1]
			} else {
				pendingLeft += sp.padding[1] + sp.st.bw[1] + sp.margin[1]
			}
			return
		}
		if st.size == 0 {
			if strings.TrimSpace(n.text) != "" || st.pre {
				l.add(Box{Bounds: image.Rect(px, y, px, y+st.line), Tag: "text", Text: n.text, TextPrefix: prefix, FontSize: 0, FontFamily: st.family, Color: st.fg, LinkID: st.linkID}, nil)
				prefix = ""
				hasText = true
				lineHeight = max(lineHeight, st.line)
			}
			return
		}
		var f font.Face
		baseOffset := 0
		refreshTextStyle := func() {
			st, inlineBg = curContext(parentSpan)
			if st.size == 0 {
				return
			}
			f = l.face(st)
			baseOffset = l.baseline(st)
			if st.lineMode == 0 && s.lineMode == 0 && s.size > st.size {
				baseOffset = max(baseOffset, l.baseline(s))
			}
			if st.vertical == "sub" {
				baseOffset += max(2, st.size/4)
			} else if st.vertical == "sup" || st.vertical == "super" {
				baseOffset = max(st.size, baseOffset-max(2, st.size/3))
			}
		}
		refreshTextStyle()
		rawText := applyTextTransform(n.text, st.textTransform)
		if st.pre {
			text, nextColumn := preTextAt(rawText, preColumn)
			preColumn = nextColumn
			if preStart {
				if n.parent != nil && n.parent.tag == "pre" {
					text = strings.TrimPrefix(text, "\n")
				}
				preStart = false
			}
			clusters := textClusters(text)
			for index, cluster := range clusters {
				r, _ := utf8.DecodeRuneInString(cluster)
				if l.err != nil {
					return
				}
				if e := l.ctx.Err(); e != nil {
					l.err = e
					return
				}
				if r == '\n' {
					lineHeight = max(lineHeight, st.line)
					prefix += "\n"
					newline()
					refreshTextStyle()
					continue
				}
				lineHeight = max(lineHeight, st.line)
				prepareLine()
				if pendingSpace && hasText {
					space := l.glyphAdvanceStyled(pendingSpaceStyle, l.face(pendingSpaceStyle), ' ')
					paintSpace(px, space)
					px += space
					pendingSpace = false
					pendingSpaceBg = color.RGBA{}
					spaceWraps = false
				}
				px += pendingLeft
				pendingLeft = 0
				if st.whiteSpace != "pre" && !cssSpace(r) && (index == 0 || clusterSpace(clusters[index-1])) {
					end := index + 1
					for end < len(clusters) && !clusterSpace(clusters[end]) {
						end++
					}
					ww := l.measureTextStyled(st, f, strings.Join(clusters[index:end], ""))
					if px > x && px+ww > x+w {
						wrapLine()
						refreshTextStyle()
						prepareLine()
					}
				}
				adv := l.measureTextStyled(st, f, cluster)
				if st.whiteSpace != "pre" && (cssSpace(r) || st.overflowWrap != "normal") && px > x && px+adv > x+w {
					wrapLine()
					refreshTextStyle()
					prepareLine()
				}
				fgColor := st.fg
				if st.hidden {
					fgColor = color.RGBA{}
				}
				if inlineBg.A > 0 && adv > 0 && !st.hidden {
					l.rect(image.Rect(px, y, px+adv, y+st.line), inlineBg, "span")
				}
				l.add(Box{Bounds: image.Rect(px, y, px+adv, y+st.line), Tag: "text", Text: cluster, Baseline: baseOffset, WordSpacing: st.wordSpacing, LetterSpacing: st.letterSpacing, TextPrefix: prefix, FontSize: st.size, Bold: st.bold, SmallCaps: st.smallCaps, FontFamily: st.family, Italic: st.italic, Underline: st.underline && !st.hidden, Strike: st.strike && !st.hidden, Monospace: st.mono, Color: fgColor, LinkID: st.linkID}, nil)
				prefix = ""
				px += adv
				hasText = true
				lineHeight = max(lineHeight, st.line)
			}
			return
		}
		// Words wrap at whitespace; oversized words break at rune boundaries.
		text := strings.ReplaceAll(strings.ReplaceAll(rawText, "\r\n", "\n"), "\r", "\n")
		for len(text) > 0 {
			if e := l.ctx.Err(); e != nil {
				l.err = e
				return
			}
			i := strings.IndexFunc(text, cssSpace)
			word := text
			if i >= 0 {
				word = text[:i]
			}
			if word != "" {
				lineHeight = max(lineHeight, st.line)
				prepareLine()
				if pendingSpace && prefix == "" {
					prefix = " "
				}
				space := 0
				if pendingSpace && hasText {
					space = l.glyphAdvanceStyled(pendingSpaceStyle, l.face(pendingSpaceStyle), ' ')
				}
				ww := l.measureTextStyled(st, f, word)
				checkW := ww
				if st.whiteSpace == "nowrap" && spaceWraps {
					checkW = l.measureTextStyled(st, f, strings.Join(strings.Fields(text), " "))
				}
				if (st.whiteSpace != "nowrap" || spaceWraps) && px > x && px+space+pendingLeft+checkW > x+w {
					wrapLine()
					refreshTextStyle()
					prepareLine()
					space = 0
				}
				paintSpace(px, space)
				px += space + pendingLeft
				pendingLeft = 0
				var run strings.Builder
				runX := px
				emit := func() {
					if run.Len() > 0 {
						fgColor := st.fg
						if st.hidden {
							fgColor = color.RGBA{}
						}
						if inlineBg.A > 0 && px > runX && !st.hidden {
							l.rect(image.Rect(runX, y, px, y+st.line), inlineBg, "span")
						}
						l.add(Box{Bounds: image.Rect(runX, y, px, y+st.line), Tag: "text", Text: run.String(), Baseline: baseOffset, WordSpacing: st.wordSpacing, LetterSpacing: st.letterSpacing, TextPrefix: prefix, FontSize: st.size, Bold: st.bold, SmallCaps: st.smallCaps, FontFamily: st.family, Italic: st.italic, Underline: st.underline && !st.hidden, Strike: st.strike && !st.hidden, Color: fgColor, Monospace: st.mono, LinkID: st.linkID}, nil)
						run.Reset()
						prefix = ""
						hasText = true
					}
				}
				useEllipsis := s.textOverflow == "ellipsis" && (s.overflow == "hidden" || s.overflow == "clip") && st.whiteSpace == "nowrap"
				ellW := 0
				willTruncate := false
				if useEllipsis {
					ellW = l.glyphAdvanceStyled(st, f, '…')
					restW := ww
					if i >= 0 {
						restW = l.measureTextStyled(st, f, strings.Join(strings.Fields(text), " "))
					}
					willTruncate = px+restW > x+w
				}
				truncated := false
				if !willTruncate && (st.whiteSpace == "nowrap" || st.overflowWrap == "normal" || px+ww <= x+w) {
					run.WriteString(word)
					px = runX + ww
					lineHeight = max(lineHeight, st.line)
				} else {
					for _, cluster := range textClusters(word) {
						nextW := l.measureTextStyled(st, f, run.String()+cluster)
						if willTruncate && runX+nextW+ellW > x+w {
							run.WriteRune('…')
							px = min(x+w, runX+l.measureTextStyled(st, f, run.String()))
							truncated = true
							break
						}
						if st.whiteSpace != "nowrap" && st.overflowWrap != "normal" && px > x && runX+nextW > x+w {
							emit()
							wrapLine()
							refreshTextStyle()
							prepareLine()
							px += pendingLeft
							pendingLeft = 0
							runX = px
							nextW = l.measureTextStyled(st, f, cluster)
						}
						run.WriteString(cluster)
						px = runX + nextW
						lineHeight = max(lineHeight, st.line)
					}
				}
				emit()
				if truncated {
					return
				}
				pendingSpace = false
				pendingSpaceBg = color.RGBA{}
				spaceWraps = false
			}
			if i < 0 {
				break
			}
			text = text[i:]
			for len(text) > 0 && cssSpace(rune(text[0])) {
				if text[0] == '\n' && st.whiteSpace == "pre-line" {
					lineHeight = max(lineHeight, st.line)
					prefix += "\n"
					newline()
					refreshTextStyle()
				} else if hasText {
					if !pendingSpace {
						pendingSpace = true
						pendingSpaceStyle = st
						pendingSpaceBg = inlineBg
					}
					if st.whiteSpace != "nowrap" {
						spaceWraps = true
					}
				}
				text = text[1:]
			}
		}
	}
	for _, n := range nodes {
		visit(n, nil)
	}
	if hasText {
		newline()
	}
	return y
}

// HasHoverStyles reports whether this result's source contains hover rules.
func (r *Result) HasHoverStyles() bool { return r != nil && r.document != nil && r.document.hasHover }
