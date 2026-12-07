package document

import (
	"image"
	"image/color"
	"math"
	"strings"
	"unicode/utf8"

	"golang.org/x/image/font/sfnt"
)

type mathStretchAxis uint8

const (
	mathStretchNone mathStretchAxis = iota
	mathStretchInline
	mathStretchBlock
)

type mathStretchConstraint struct {
	axis          mathStretchAxis
	inlineTarget  float64
	ascentTarget  float64
	descentTarget float64
}

type mathRuleRect struct {
	x, y, w, h    float64
	col           color.RGBA
	inMathContent bool
}

type placedMathChild struct {
	item      *mathItem
	dx, dy    float64 // offset of child's margin-box top-left relative to parent's content-box top-left
	outOfFlow bool
}

// mathItem represents a laid-out box inside a MathML formatting context.
// All primary size/baseline fields (inlineSize, ascent, descent, inkAscent,
// inkDescent, minInline, maxInline, italicCorrection, topAccent) describe the
// element's MARGIN BOX as required by MathML Core §3.1.2.
type mathItem struct {
	node  *node
	style style
	anon  bool

	minInline  float64
	maxInline  float64
	inlineSize float64
	ascent     float64
	descent    float64
	inkAscent  float64
	inkDescent float64

	italicCorrection    float64
	hasItalicCorrection bool
	topAccent           float64
	hasTopAccent        bool

	margin  [4]float64 // top, right, bottom, left
	border  [4]float64
	padding [4]float64

	contentW      float64
	contentH      float64
	contentAscent float64
	mathShiftX    float64 // horizontal offset of math content inside content box (e.g. centering)

	children   []placedMathChild
	extraRules []mathRuleRect

	// Token / operator painting
	textStr    string
	textW      float64
	textBase   float64
	glyphPaint *mathGlyphPaintOp

	// Non-math CSS layout operations captured at (0, 0) for HTML integration points,
	// overridden display (block/flex/grid), or <mtable>.
	subOps []operation
	subAbs []capturedAbsBox
}

type capturedAbsBox struct {
	box       absoluteBox
	relAnchor int
}

func (it *mathItem) blockSize() float64 {
	return it.ascent + it.descent
}

func (l *layout) firstMathFont(s style) *mathFont {
	if s.size <= 0 && s.mathFontSize <= 0 {
		s.size = 16
	} else if s.size <= 0 {
		s.size = max(1, int(math.Round(s.mathFontSize)))
	}
	f := l.face(s)
	if rec, ok := l.faceInfo[f]; ok {
		return rec.math
	}
	return nil
}

func (l *layout) mathFontForRune(s style, r rune) *mathFont {
	mf := l.firstMathFont(s)
	if mf != nil && mf.hasMath {
		return mf
	}
	if mf != nil && mf.sfnt != nil {
		if gid, err := mf.sfnt.GlyphIndex(&l.sfntBuf, r); err == nil && gid != 0 {
			return mf
		}
	}
	st := s
	if st.size <= 0 {
		st.size = max(1, int(math.Round(max(1, s.mathFontSize))))
	}
	runs := l.splitText(st, string(r))
	if len(runs) > 0 && runs[0].missing == 0 && !runs[0].basic {
		if f := l.loadFace(runs[0].key, true); f != nil {
			if rec, ok := l.faceInfo[f]; ok && rec.math != nil && rec.math.sfnt != nil {
				return rec.math
			}
		}
	}
	return mf
}

func (l *layout) fallbackMathFontForRune(s style, r rune) *mathFont {
	if r == 0 || r == utf8.RuneError {
		return nil
	}
	sz := s.size
	if sz <= 0 {
		sz = max(1, int(math.Round(max(1, s.mathFontSize))))
	}
	k := l.fontKey(s)
	k.size = sz
	for _, cand := range l.cssFamilies(k) {
		if f := l.loadFace(cand, true); f != nil {
			if rec, ok := l.faceInfo[f]; ok && rec.math != nil && rec.math.sfnt != nil {
				if gid, err := rec.math.sfnt.GlyphIndex(&l.sfntBuf, r); err == nil && gid != 0 {
					return rec.math
				}
			}
		}
	}
	if s.inMath && l.opts.Fonts != MinimalFonts {
		mathCand := faceKey{size: sz, family: defaultMathFontFamily, source: defaultMathFontSourceID}
		if f := l.loadFace(mathCand, true); f != nil {
			if rec, ok := l.faceInfo[f]; ok && rec.math != nil && rec.math.sfnt != nil {
				if gid, err := rec.math.sfnt.GlyphIndex(&l.sfntBuf, r); err == nil && gid != 0 {
					return rec.math
				}
			}
		}
	}
	return nil
}

// Math layout styles an element once per pass and more where operator
// embellishment and form look across it, which nesting multiplies by its
// depth: 160 chains of 57 nested mrow, near the default node limit, cost
// 1.6 million stylings. Untrusted MathFragment content is held to a budget
// per render, sized well above realistic formulas (about 8 stylings per
// element; the demo math page needs under 3,000 in all): past it the render
// fails, as table and flex layout do, with a FragmentError naming the fragment
// being laid out that wraps ErrLimit. Host-written math is not counted.
const (
	fragmentMathWorkFloor   = 500000
	fragmentMathWorkPerNode = 50
)

func (l *layout) fragmentMathWorkLimit() int {
	return max(fragmentMathWorkFloor, l.d.limits.Nodes*fragmentMathWorkPerNode)
}

func (l *layout) mathStyled(n *node, parent style) style {
	if n.fragment != "" {
		l.fragmentMathWork++
		if l.fragmentMathWork > l.fragmentMathWorkLimit() && l.err == nil {
			l.err = &FragmentError{Name: n.fragment, Err: limitError("fragment math layout")}
		}
	}
	parentMF := l.firstMathFont(parent)
	return l.d.styledWithMathFont(n, parent, parentMF, l.firstMathFont)
}

func resolveFloatLength(cl cssLength, basisPx float64) (float64, bool) {
	if cl.expr != nil {
		if cl.unit == lengthPercent && basisPx < 0 {
			return 0, false
		}
		return cl.expr.eval(max(0, basisPx)), true
	}
	switch cl.unit {
	case lengthPX:
		return cl.value, true
	case lengthPercent:
		if basisPx < 0 {
			return 0, false
		}
		return cl.value * basisPx / 100.0, true
	}
	return 0, false
}

func resolveMathBoxEdges(s style, basisW float64) (margin, border, padding [4]float64) {
	for i := range 4 {
		if v, ok := resolveFloatLength(s.margin[i], basisW); ok {
			margin[i] = v
		}
		if v, ok := resolveFloatLength(s.padding[i], basisW); ok && v > 0 {
			padding[i] = v
		}
		border[i] = float64(s.bw[i])
	}
	return margin, border, padding
}

// wrapMathContentBox applies MathML Core §3.1.2 content/padding/border/margin wrapping
// around a raw math content box. centerInContent centers the math content horizontally
// inside a wider definite content box (used by block <math>, <mfrac>, <munder>, <mover>, <munderover>).
func wrapMathContentBox(it *mathItem, s style, basisW, parentH float64, centerInContent bool) {
	m, b, p := resolveMathBoxEdges(s, basisW)
	it.margin, it.border, it.padding = m, b, p
	hExtra := p[1] + p[3] + b[1] + b[3]
	vExtra := p[0] + p[2] + b[0] + b[2]

	cw := it.inlineSize
	if v, ok := resolveFloatLength(s.width, basisW); ok {
		if s.borderBox {
			cw = max(0, v-hExtra)
		} else {
			cw = max(0, v)
		}
	}
	if v, ok := resolveFloatLength(s.maxWidth, basisW); ok {
		if s.borderBox {
			v = max(0, v-hExtra)
		}
		cw = min(cw, max(0, v))
	}
	if v, ok := resolveFloatLength(s.minWidth, basisW); ok {
		if s.borderBox {
			v = max(0, v-hExtra)
		}
		cw = max(cw, max(0, v))
	}

	mathH := it.ascent + it.descent
	ch := mathH
	hasDefiniteH := false
	if v, ok := resolveFloatLength(s.height, parentH); ok {
		hasDefiniteH = true
		if s.borderBox {
			ch = max(0, v-vExtra)
		} else {
			ch = max(0, v)
		}
	}
	if v, ok := resolveFloatLength(s.maxHeight, parentH); ok {
		hasDefiniteH = true
		if s.borderBox {
			v = max(0, v-vExtra)
		}
		ch = min(ch, max(0, v))
	}
	if v, ok := resolveFloatLength(s.minHeight, parentH); ok {
		hasDefiniteH = true
		if s.borderBox {
			v = max(0, v-vExtra)
		}
		ch = max(ch, max(0, v))
	}

	contentAsc := it.ascent
	contentDesc := it.descent
	if hasDefiniteH {
		contentDesc = ch - contentAsc
	}
	contentInkAsc := it.inkAscent
	contentInkDesc := it.inkDescent

	if centerInContent && cw != it.inlineSize {
		it.mathShiftX = (cw - it.inlineSize) / 2.0
	} else if s.direction == "rtl" && cw != it.inlineSize {
		// Align inline-start (right edge in RTL) of math content box with content box.
		it.mathShiftX = cw - it.inlineSize
	}

	it.contentW = cw
	it.contentH = ch
	it.contentAscent = contentAsc

	// Min/max content inline sizes on margin box
	minCW := it.minInline
	maxCW := it.maxInline
	if v, ok := resolveFloatLength(s.width, -1); ok {
		wContent := v
		if s.borderBox {
			wContent = max(0, v-hExtra)
		}
		minCW, maxCW = wContent, wContent
	}
	if v, ok := resolveFloatLength(s.maxWidth, -1); ok {
		if s.borderBox {
			v = max(0, v-hExtra)
		}
		minCW = min(minCW, max(0, v))
		maxCW = min(maxCW, max(0, v))
	}
	if v, ok := resolveFloatLength(s.minWidth, -1); ok {
		if s.borderBox {
			v = max(0, v-hExtra)
		}
		minCW = max(minCW, max(0, v))
		maxCW = max(maxCW, max(0, v))
	}

	inlineMarginExtra := hExtra + m[1] + m[3]
	it.minInline = max(0, minCW+inlineMarginExtra)
	it.maxInline = max(0, maxCW+inlineMarginExtra)
	it.inlineSize = max(0, cw+inlineMarginExtra)

	// Padding box baselines == content box baselines; border box updates ink if border > 0.
	borderAsc := contentAsc + p[0] + b[0]
	borderDesc := contentDesc + p[2] + b[2]
	if hasDefiniteH && borderDesc < 0 {
		borderDesc = 0
	}
	it.ascent = borderAsc + m[0]
	it.descent = borderDesc + m[2]
	it.inkAscent = contentInkAsc + p[0] + b[0] + m[0]
	it.inkDescent = contentInkDesc + p[2] + b[2] + m[2]

	inlineStartExtra := p[3] + b[3] + m[3]
	inlineEndExtra := p[1] + b[1] + m[1]
	if s.direction == "rtl" {
		inlineStartExtra, inlineEndExtra = inlineEndExtra, inlineStartExtra
	}
	if it.hasTopAccent {
		it.topAccent += inlineStartExtra
	}
	if it.hasItalicCorrection && it.italicCorrection != 0 {
		it.italicCorrection += inlineEndExtra
	}
}

func (l *layout) mathIntrinsicWidths(n *node, s style, basis int) (int, int) {
	if n != nil && n.mathNS {
		var parentSt style
		if n.parent != nil {
			parentSt = s
		}
		_ = parentSt
	}
	it := l.layoutMathElement(n, s, float64(basis), -1, mathStretchConstraint{}, true)
	return max(0, int(math.Ceil(it.minInline-1e-6))), max(0, int(math.Ceil(it.maxInline-1e-6)))
}

func (l *layout) measureInlineMath(n *node, s style, basisW int) (outerW, ascent, descent int) {
	// Re-style with exact mathFont metrics if needed.
	it := l.layoutMathElement(n, s, float64(basisW), -1, mathStretchConstraint{}, false)
	asc := int(math.Round(it.ascent))
	desc := int(math.Round(it.descent))
	return max(0, int(math.Round(it.inlineSize))), asc, desc
}

func (l *layout) placeInlineMath(n *node, x, y, basisW, parentH int, s style) (outerW, ascent, descent int) {
	l.inMathEmit++
	defer func() { l.inMathEmit-- }()
	pH := float64(-1)
	if parentH >= 0 {
		pH = float64(parentH)
	}
	rootID := 0
	if n != nil && n.mathNS && n.tag == "math" {
		rootID = n.id
	}
	it := l.layoutMathElement(n, s, float64(basisW), pH, mathStretchConstraint{}, false)
	l.noteFragmentBaseline(n, it)
	l.emitMathItem(it, float64(x), float64(y), 1, rootID, float64(basisW), pH)
	asc := int(math.Round(it.ascent))
	desc := int(math.Round(it.descent))
	return max(0, int(math.Round(it.inlineSize))), asc, desc
}

func (l *layout) layoutBlockMath(n *node, borderX, borderY, borderW, cx, cy, cw, definiteH, basisW, opStart int, s style) int {
	l.inMathEmit++
	defer func() { l.inMathEmit-- }()
	pH := float64(-1)
	if definiteH >= 0 {
		pH = float64(definiteH)
	}
	rootID := 0
	// Mark the <math> root Box emitted by blockStyled with MathDepth = 1.
	if n.mathNS && n.tag == "math" && opStart < len(l.ops) {
		rootID = n.id
		l.ops[opStart].box.MathDepth = 1
		l.ops[opStart].box.MathNodeID = n.id
		l.ops[opStart].box.MathRootID = n.id
	}
	// Lay out the inner math content as an anonymous <mrow> of n's children,
	// then center it horizontally within cw when display is block math.
	inner := l.layoutMathMrow(n, s, float64(cw), pH, mathStretchConstraint{}, true)
	shiftX := 0.0
	if s.display == "block math" {
		shiftX = (float64(cw) - inner.inlineSize) / 2.0
	}
	childDepth := 1
	if n.mathNS && n.tag == "math" {
		childDepth = 2
	}
	for _, ch := range inner.children {
		if ch.outOfFlow {
			l.emitOutOfFlowMathChild(ch.item, float64(cx), float64(cy), childDepth, rootID, float64(cw), pH)
			continue
		}
		l.emitMathItem(ch.item, float64(cx)+shiftX+ch.dx, float64(cy)+ch.dy, childDepth, rootID, float64(cw), pH)
	}
	_ = borderX
	_ = borderY
	_ = borderW
	_ = basisW
	usedH := int(math.Round(inner.ascent + inner.descent))
	return cy + max(0, usedH)
}

func (l *layout) layoutMathElement(n *node, s style, availW, parentH float64, stretch mathStretchConstraint, isRoot bool) *mathItem {
	l.inMathEmit++
	defer func() { l.inMathEmit-- }()
	if l.err != nil {
		return &mathItem{node: n, style: s}
	}
	if e := l.ctx.Err(); e != nil {
		l.err = e
		return &mathItem{node: n, style: s}
	}
	if n.mathNS && n.tag == "mtable" && (s.display == "inline-table" || s.display == "table") {
		return l.layoutMathTable(n, s, availW, parentH)
	}
	// Non-math display override inside <math> (e.g. <mrow style="display: block">)
	if s.display != "block math" && s.display != "inline math" {
		return l.layoutNonMathBoxInMath(n, s, availW, parentH)
	}

	var it *mathItem
	centerInContent := false
	hasFracBar := false
	fracBarY := 0.0
	fracBarH := 0.0
	switch n.tag {
	case "mtext", "mi", "mn", "ms", "annotation", "annotation-xml":
		it = l.layoutMathToken(n, s, availW, parentH)
	case "mo":
		it = l.layoutMathOperator(n, s, availW, parentH, stretch)
	case "mspace":
		it = l.layoutMathSpace(n, s, availW, parentH)
	case "mfrac":
		var validFrac bool
		it, validFrac, hasFracBar, fracBarY, fracBarH = l.layoutMathMfrac(n, s, availW, parentH, stretch)
		centerInContent = validFrac
	case "msqrt":
		it = l.layoutMathSqrt(n, s, availW, parentH)
	case "mroot":
		it = l.layoutMathRoot(n, s, availW, parentH)
	case "msub", "msup", "msubsup":
		it = l.layoutMathSubsup(n, s, availW, parentH, stretch, n.tag)
	case "munder", "mover", "munderover":
		it, centerInContent = l.layoutMathUnderover(n, s, availW, parentH, stretch)
	case "mmultiscripts":
		it = l.layoutMathMultiscripts(n, s, availW, parentH, stretch)
	case "mpadded":
		it = l.layoutMathMpadded(n, s, availW, parentH, stretch)
	default:
		// Grouping elements: math, mrow, mstyle, semantics, maction, merror, mphantom, mprescripts, a, unknown
		it = l.layoutMathMrow(n, s, availW, parentH, stretch, n.tag == "math")
		if n.tag == "math" && s.display == "block math" {
			centerInContent = true
		}
	}
	wrapMathContentBox(it, s, availW, parentH, centerInContent)
	if hasFracBar && it.contentW > 0 {
		it.extraRules = append(it.extraRules, mathRuleRect{
			x:   0,
			y:   fracBarY,
			w:   it.contentW,
			h:   fracBarH,
			col: s.fg,
		})
	}
	_ = isRoot
	return it
}

func (l *layout) layoutNonMathBoxInMath(n *node, s style, availW, parentH float64) *mathItem {
	it := &mathItem{node: n, style: s}
	basis := max(1, int(math.Round(max(1, availW))))
	minW, prefW := l.preferredCell(n, s, basis)
	runStyle := s
	if runStyle.display == "inline-table" {
		runStyle.display = "table"
	} else if runStyle.display == "inline" || runStyle.display == "inline-block" {
		runStyle.display = "inline-block"
	}
	// Zero outer margin/padding/border on the inner capture when we only want its border-box?
	// Easier: run blockStyled directly with zeroed margin and let wrapMathContentBox handle margin,
	// OR capture the inner content directly!
	innerSt := runStyle
	innerSt.margin = [4]cssLength{}
	innerSt.padding = [4]cssLength{}
	innerSt.bw = [4]int{}
	innerSt.borderStyle = [4]string{}
	innerSt.bg = color.RGBA{}
	innerSt.bgImage = ""

	m, b, p := resolveMathBoxEdges(s, availW)
	hExtra := int(math.Round(p[1] + p[3] + b[1] + b[3] + m[1] + m[3]))
	contentTargetW := max(0, prefW-hExtra)
	if v, ok := resolveFloatLength(s.width, availW); ok {
		if s.borderBox {
			contentTargetW = max(0, int(math.Round(v-(p[1]+p[3]+b[1]+b[3]))))
		} else {
			contentTargetW = max(0, int(math.Round(v)))
		}
	}
	innerSt.width = px(contentTargetW)

	savedOps := len(l.ops)
	savedAbs := len(l.absolute)
	savedHidden := l.activeHidden
	l.activeHidden = s.visibilityHidden
	endY := l.blockStyled(n, 0, 0, max(1, contentTargetW), int(math.Round(parentH)), innerSt)
	l.activeHidden = savedHidden
	if savedOps < len(l.ops) {
		// Drop the synthetic outer op at savedOps so emitMathItem emits the single canonical Box{MathDepth: depth}.
		it.subOps = append([]operation(nil), l.ops[savedOps+1:]...)
		l.ops = l.ops[:savedOps]
	}
	if savedAbs < len(l.absolute) {
		for _, ab := range l.absolute[savedAbs:] {
			it.subAbs = append(it.subAbs, capturedAbsBox{
				box:       ab,
				relAnchor: ab.anchor - (savedOps + 1),
			})
		}
		l.absolute = l.absolute[:savedAbs]
	}
	if _, hasW := resolveFloatLength(s.width, availW); !hasW {
		if _, hasMinW := resolveFloatLength(s.minWidth, availW); !hasMinW && len(it.subOps) == 0 && len(it.subAbs) == 0 && prefW <= 1 && hExtra == 0 {
			minW, prefW, contentTargetW = 0, 0, 0
		}
	}

	h := float64(max(0, endY))
	mf := l.firstMathFont(s)
	axisH := 0.0
	if mf != nil {
		axisH = mf.constants(s.mathFontSize).axisHeight
	} else {
		axisH = 0.25 * s.mathFontSize
	}
	it.minInline = max(0, float64(minW)-float64(hExtra))
	it.maxInline = max(0, float64(prefW)-float64(hExtra))
	it.inlineSize = float64(contentTargetW)
	if n.mathNS && n.tag == "mtable" {
		// MathML Core §3.5.1: The center of the table is aligned with the math axis.
		it.ascent = h/2.0 + axisH
		it.descent = h - it.ascent
	} else {
		// Use first text baseline if present, else bottom of box.
		foundBase := false
		for _, op := range it.subOps {
			if op.box.Tag == "text" && op.box.Baseline > 0 {
				it.ascent = float64(op.box.Bounds.Min.Y + op.box.Baseline)
				it.descent = h - it.ascent
				foundBase = true
				break
			}
		}
		if !foundBase {
			it.ascent = h
			it.descent = 0
		}
	}
	it.inkAscent = it.ascent
	it.inkDescent = it.descent
	wrapMathContentBox(it, s, availW, parentH, false)
	return it
}

func collapseMathTokenText(raw string) string {
	var b strings.Builder
	inSpace := false
	for i := 0; i < len(raw); {
		r, w := utf8.DecodeRuneInString(raw[i:])
		i += w
		if r < 0x80 && isASCIISpaceByte(byte(r)) {
			inSpace = true
			continue
		}
		if inSpace && b.Len() > 0 {
			b.WriteByte(' ')
		}
		inSpace = false
		b.WriteRune(r)
	}
	return b.String()
}

func tokenSimpleTextOnly(n *node) (string, bool) {
	var sb strings.Builder
	for _, c := range n.children {
		if c.tag != "" {
			if c.pseudo != "" {
				// ::before / ::after content
				for _, gc := range c.children {
					if gc.tag != "" {
						return "", false
					}
					sb.WriteString(gc.text)
				}
				continue
			}
			return "", false
		}
		sb.WriteString(c.text)
	}
	return collapseMathTokenText(sb.String()), true
}

func (l *layout) layoutMathToken(n *node, s style, availW, parentH float64) *mathItem {
	it := &mathItem{node: n, style: s}
	rawCollapsed, simple := tokenSimpleTextOnly(n)
	if !simple {
		return l.layoutMathTokenComplex(n, s, availW, parentH)
	}
	txt := applyTextTransform(rawCollapsed, s.textTransform)
	if txt == "" || s.mathFontSize <= 0 {
		return it
	}
	mf := l.firstMathFont(s)
	fs := s.mathFontSize

	// Single-rune measurement via mathFont gives exact ink ascent/descent,
	// italic correction, and top accent attachment (§3.2.1.1).
	r, rw := utf8.DecodeRuneInString(txt)
	if rw == len(txt) && r >= 0x2061 && r <= 0x2064 {
		return it
	}
	if rw == len(txt) && r != utf8.RuneError {
		runMF := mf
		var gid sfnt.GlyphIndex
		if runMF != nil && runMF.sfnt != nil {
			g, err := runMF.sfnt.GlyphIndex(&l.sfntBuf, r)
			if err == nil && g != 0 {
				gid = g
			}
		}
		if gid == 0 {
			if altMF := l.fallbackMathFontForRune(s, r); altMF != nil && altMF.sfnt != nil {
				if g, err := altMF.sfnt.GlyphIndex(&l.sfntBuf, r); err == nil && g != 0 {
					runMF = altMF
					gid = g
				}
			}
		}
		if gid != 0 && runMF != nil {
			sh := runMF.measureGlyph(&l.sfntBuf, gid, fs)
			it.minInline = sh.width
			it.maxInline = sh.width
			it.inlineSize = sh.width
			it.ascent = sh.inkAscent
			it.descent = sh.inkDescent
			it.inkAscent = sh.inkAscent
			it.inkDescent = sh.inkDescent
			if sh.italicCorrection != 0 {
				it.italicCorrection = sh.italicCorrection
				it.hasItalicCorrection = true
			}
			if sh.hasTopAccent {
				it.topAccent = sh.topAccent
				it.hasTopAccent = true
			}
			it.glyphPaint = &mathGlyphPaintOp{
				mf:         runMF,
				ppemPx:     fs,
				relX:       0,
				relY:       sh.inkAscent,
				placements: sh.placements,
			}
			return it
		}
	}

	// Multi-character text or fallback font run measurement
	measureAllInMathFont := func(candMF *mathFont) ([]mathGlyphPlacement, float64, float64, float64, bool) {
		if candMF == nil || candMF.sfnt == nil {
			return nil, 0, 0, 0, false
		}
		var placements []mathGlyphPlacement
		penX := 0.0
		maxAsc, maxDesc := 0.0, 0.0
		for _, ch := range txt {
			gid, err := candMF.sfnt.GlyphIndex(&l.sfntBuf, ch)
			if err != nil || gid == 0 {
				return nil, 0, 0, 0, false
			}
			adv, asc, desc := candMF.glyphMetricsDesign(&l.sfntBuf, gid)
			placements = append(placements, mathGlyphPlacement{glyph: gid, dx: penX, dy: 0})
			penX += adv * fs / candMF.upem
			maxAsc = max(maxAsc, asc*fs/candMF.upem)
			maxDesc = max(maxDesc, desc*fs/candMF.upem)
		}
		return placements, penX, maxAsc, maxDesc, true
	}
	runMF := mf
	placements, penX, maxAsc, maxDesc, allFound := measureAllInMathFont(runMF)
	if !allFound && r != utf8.RuneError {
		if altMF := l.fallbackMathFontForRune(s, r); altMF != nil && altMF != runMF {
			if pl, px, ma, md, ok := measureAllInMathFont(altMF); ok {
				runMF, placements, penX, maxAsc, maxDesc, allFound = altMF, pl, px, ma, md, true
			}
		}
	}
	if allFound {
		it.minInline = penX
		it.maxInline = penX
		it.inlineSize = penX
		it.ascent = maxAsc
		it.descent = maxDesc
		it.inkAscent = maxAsc
		it.inkDescent = maxDesc
		it.glyphPaint = &mathGlyphPaintOp{
			mf:         runMF,
			ppemPx:     fs,
			relX:       0,
			relY:       maxAsc,
			placements: placements,
		}
		return it
	}

	// General text run fallback (handles multi-font glyph fallback and Ahem)
	st := s
	st.size = max(1, int(math.Round(fs)))
	f := l.face(st)
	w := float64(l.measureTextStyled(st, f, txt))
	asc := float64(f.Metrics().Ascent.Ceil())
	desc := float64(f.Metrics().Descent.Ceil())
	runs := l.splitText(st, txt)
	if len(runs) > 0 {
		tb := Box{
			Bounds:     image.Rect(0, 0, int(math.Ceil(w)), int(math.Ceil(asc+desc))),
			Baseline:   int(math.Round(asc)),
			FontSize:   st.size,
			FontFamily: st.family,
			Bold:       st.bold,
			Italic:     st.italic,
			Monospace:  st.mono,
		}
		ink := l.runsInk(runs, tb)
		if !ink.Empty() {
			asc = max(0, float64(tb.Baseline-ink.Min.Y))
			desc = max(0, float64(ink.Max.Y-tb.Baseline))
		}
	}
	it.minInline = w
	it.maxInline = w
	it.inlineSize = w
	it.ascent = asc
	it.descent = desc
	it.inkAscent = asc
	it.inkDescent = desc
	it.textStr = txt
	it.textW = w
	it.textBase = asc
	return it
}

func (l *layout) layoutMathTokenComplex(n *node, s style, availW, parentH float64) *mathItem {
	// MathML Core §3.2.1.1: Token containing phrasing elements is laid out as a block box
	// for its math content box (under <mrow>'s min-content / 0 available inline size),
	// and then wrapped once by wrapMathContentBox in layoutMathElement.
	it := &mathItem{node: n, style: s}
	basis := max(1, int(math.Round(max(1, availW))))
	minStyle := s
	minStyle.display = "block"
	minStyle.margin = [4]cssLength{}
	minStyle.padding = [4]cssLength{}
	minStyle.bw = [4]int{}
	minStyle.borderStyle = [4]string{}
	minStyle.width = cssLength{}
	minStyle.minWidth = cssLength{}
	minStyle.maxWidth = cssLength{}
	minStyle.height = cssLength{}
	minStyle.minHeight = cssLength{}
	minStyle.maxHeight = cssLength{}
	minStyle.bg = color.RGBA{}
	minStyle.bgImage = ""

	minW, prefW := l.preferredCell(n, minStyle, basis)
	minChildW := 1
	var inFlowNodes []*node
	var oofNodes []mathStyledChild
	for _, c := range displayedChildren(n) {
		if c.tag != "" {
			cs := l.d.styled(c, minStyle)
			if cs.display == "none" {
				continue
			}
			if cs.position == "absolute" || cs.fixed {
				oofNodes = append(oofNodes, mathStyledChild{node: c, style: cs})
				continue
			}
			cm, _ := l.preferredCell(c, cs, basis)
			minChildW = max(minChildW, cm)
			inFlowNodes = append(inFlowNodes, c)
		} else {
			if strings.TrimSpace(c.text) != "" {
				cm, _ := l.preferredCell(&node{tag: "span", parent: n, children: []*node{c}}, minStyle, basis)
				minChildW = max(minChildW, cm)
			}
			inFlowNodes = append(inFlowNodes, c)
		}
	}
	minStyle.width = px(minChildW)
	cleanNode := *n
	cleanNode.children = inFlowNodes

	savedOps := len(l.ops)
	savedAbs := len(l.absolute)
	savedHidden := l.activeHidden
	l.activeHidden = s.visibilityHidden
	endY := l.blockStyled(&cleanNode, 0, 0, minChildW, int(math.Round(parentH)), minStyle)
	for _, oof := range oofNodes {
		l.queueAbsolute(oof.node, oof.style, 0, 0)
	}
	l.activeHidden = savedHidden
	if savedOps < len(l.ops) {
		it.subOps = append([]operation(nil), l.ops[savedOps+1:]...)
		l.ops = l.ops[:savedOps]
	}
	if savedAbs < len(l.absolute) {
		for _, ab := range l.absolute[savedAbs:] {
			it.subAbs = append(it.subAbs, capturedAbsBox{
				box:       ab,
				relAnchor: ab.anchor - (savedOps + 1),
			})
		}
		l.absolute = l.absolute[:savedAbs]
	}

	actualW := 0
	foundBase := false
	baseAsc := 0.0
	for _, op := range it.subOps {
		if op.box.Tag == "position-anchor" {
			continue
		}
		actualW = max(actualW, op.box.Bounds.Max.X)
		if !foundBase && op.box.Tag == "text" && op.box.Baseline > 0 {
			baseAsc = float64(op.box.Bounds.Min.Y + op.box.Baseline)
			foundBase = true
		}
	}
	h := float64(max(0, endY))
	if !foundBase {
		baseAsc = h
	}
	it.minInline = float64(max(0, min(minW, actualW)))
	if actualW > 0 && it.minInline == 0 {
		it.minInline = float64(actualW)
	}
	it.maxInline = float64(max(actualW, prefW))
	it.inlineSize = float64(actualW)
	it.ascent = baseAsc
	it.descent = h - baseAsc
	it.inkAscent = it.ascent
	it.inkDescent = it.descent
	return it
}

func styleWithDisplay(s style, disp string) style {
	s.display = disp
	return s
}

func (l *layout) layoutMathOperator(n *node, s style, availW, parentH float64, stretch mathStretchConstraint) *mathItem {
	if s.mathFontSize <= 0 {
		return &mathItem{node: n, style: s}
	}
	embNode, _, parentNode, parentStyle := l.outermostEmbellishedContext(n, s)
	props := l.resolveCoreOperatorProps(n, s, embNode, parentNode, parentStyle)
	if !props.isSingleChar {
		return l.layoutMathToken(n, s, availW, parentH)
	}
	if props.singleChar >= 0x2061 && props.singleChar <= 0x2064 {
		return &mathItem{node: n, style: s}
	}

	mf := l.firstMathFont(s)
	fs := s.mathFontSize
	rtl := s.direction == "rtl"
	var gid sfnt.GlyphIndex
	var ok bool
	if mf != nil && mf.sfnt != nil {
		gid, ok = mf.glyphForDirection(&l.sfntBuf, props.singleChar, rtl)
	}
	if !ok {
		if altMF := l.fallbackMathFontForRune(s, props.singleChar); altMF != nil && altMF.sfnt != nil {
			if g2, ok2 := altMF.glyphForDirection(&l.sfntBuf, props.singleChar, rtl); ok2 {
				mf, gid, ok = altMF, g2, true
			}
		}
	}
	if !ok {
		return l.layoutMathToken(n, s, availW, parentH)
	}

	effRune := props.singleChar
	if rtl {
		if mr, mirrored, hasCP := bidiMirroredRune(props.singleChar); mirrored && hasCP {
			effRune = mr
		}
	}

	horizStretchGID := gid
	canStretchHoriz := func() (mathGlyphAssembly, bool, bool) {
		if mf.canStretchGlyph(gid, true) {
			return mathGlyphAssembly{}, false, true
		}
		if aliasR := horizAccentAliasRune(effRune); aliasR != 0 && mf != nil && mf.sfnt != nil {
			if ag, err := mf.sfnt.GlyphIndex(&l.sfntBuf, aliasR); err == nil && ag != 0 && mf.canStretchGlyph(ag, true) {
				horizStretchGID = ag
				return mathGlyphAssembly{}, false, true
			}
		}
		if asm, ok := mf.buildUnicodeFallbackAssembly(&l.sfntBuf, effRune, true); ok {
			return asm, true, true
		}
		return mathGlyphAssembly{}, false, false
	}
	canStretchVert := func() (mathGlyphAssembly, bool, bool) {
		if mf.canStretchGlyph(gid, false) {
			return mathGlyphAssembly{}, false, true
		}
		if asm, ok := mf.buildUnicodeFallbackAssembly(&l.sfntBuf, effRune, false); ok {
			return asm, true, true
		}
		return mathGlyphAssembly{}, false, false
	}
	shapeOp := func(horizontal bool, targetPx float64, fallbackAsm mathGlyphAssembly, useFallbackAsm bool) (shapedMathGlyph, bool) {
		if !useFallbackAsm {
			if horizontal && horizStretchGID != gid {
				base := mf.measureGlyph(&l.sfntBuf, gid, fs)
				if base.width >= targetPx-1e-6 {
					return base, true
				}
				return mf.shapeStretchyGlyph(&l.sfntBuf, horizStretchGID, true, targetPx, fs)
			}
			return mf.shapeStretchyGlyph(&l.sfntBuf, gid, horizontal, targetPx, fs)
		}
		base := mf.measureGlyph(&l.sfntBuf, gid, fs)
		baseSize := base.ascent + base.descent
		if horizontal {
			baseSize = base.width
		}
		if baseSize >= targetPx-1e-6 {
			return base, true
		}
		mfZero := *mf
		mfZero.minConnectorOverlap = 0
		shaped, valid := mfZero.shapeAssembly(&l.sfntBuf, fallbackAsm, horizontal, targetPx*mf.upem/fs, fs)
		if !valid {
			return base, true
		}
		return shaped, true
	}
	prefBlockWidth := func(fallbackAsm mathGlyphAssembly, useFallbackAsm bool) float64 {
		if !useFallbackAsm {
			return mf.preferredBlockStretchWidth(&l.sfntBuf, gid, fs)
		}
		adv, _, _ := mf.glyphMetricsDesign(&l.sfntBuf, gid)
		maxW := adv
		for _, p := range fallbackAsm.parts {
			w, _, _ := mf.glyphMetricsDesign(&l.sfntBuf, p.glyph)
			maxW = max(maxW, w)
		}
		return maxW * fs / mf.upem
	}

	measureUnstretchedGlyph := func() *mathItem {
		sh := mf.measureGlyph(&l.sfntBuf, gid, fs)
		it := &mathItem{
			node:       n,
			style:      s,
			minInline:  sh.width,
			maxInline:  sh.width,
			inlineSize: sh.width,
			ascent:     sh.inkAscent,
			descent:    sh.inkDescent,
			inkAscent:  sh.inkAscent,
			inkDescent: sh.inkDescent,
		}
		if sh.italicCorrection != 0 {
			it.italicCorrection = sh.italicCorrection
			it.hasItalicCorrection = true
		}
		if sh.hasTopAccent {
			it.topAccent = sh.topAccent
			it.hasTopAccent = true
		}
		it.glyphPaint = &mathGlyphPaintOp{
			mf:         mf,
			ppemPx:     fs,
			relX:       0,
			relY:       sh.inkAscent,
			placements: sh.placements,
		}
		return it
	}

	// MathML Core §3.2.4.3 step 2: stretchy operator
	if props.stretchy {
		if props.stretchAxis == mathStretchInline {
			fbAsm, useFB, can := canStretchHoriz()
			if !can {
				return measureUnstretchedGlyph()
			}
			baseIt := measureUnstretchedGlyph()
			if stretch.axis != mathStretchInline {
				return baseIt
			}
			sh, ok := shapeOp(true, stretch.inlineTarget, fbAsm, useFB)
			if !ok {
				return baseIt
			}
			it := &mathItem{
				node:       n,
				style:      s,
				minInline:  baseIt.minInline,
				maxInline:  baseIt.maxInline,
				inlineSize: sh.width,
				ascent:     sh.inkAscent,
				descent:    sh.inkDescent,
				inkAscent:  sh.inkAscent,
				inkDescent: sh.inkDescent,
			}
			if sh.italicCorrection != 0 {
				it.italicCorrection = sh.italicCorrection
				it.hasItalicCorrection = true
			}
			if sh.hasTopAccent {
				it.topAccent = sh.topAccent
				it.hasTopAccent = true
			}
			it.glyphPaint = &mathGlyphPaintOp{
				mf:         mf,
				ppemPx:     fs,
				relX:       0,
				relY:       sh.inkAscent,
				placements: sh.placements,
			}
			return it
		}

		// Block stretch axis
		fbAsm, useFB, can := canStretchVert()
		if !can {
			return measureUnstretchedGlyph()
		}
		prefW := prefBlockWidth(fbAsm, useFB)
		if stretch.axis != mathStretchBlock {
			it := measureUnstretchedGlyph()
			it.minInline = prefW
			it.maxInline = prefW
			return it
		}
		axisH := mf.constants(fs).axisHeight
		tAsc := stretch.ascentTarget
		tDesc := stretch.descentTarget
		if props.symmetric {
			half := max(stretch.ascentTarget-axisH, stretch.descentTarget+axisH)
			tAsc = half + axisH
			tDesc = half - axisH
		}
		baseSh := mf.measureGlyph(&l.sfntBuf, gid, fs)
		baseHeight := baseSh.inkAscent + baseSh.inkDescent
		minSz := baseHeight // default minsize: 100%
		if props.hasMinSize {
			if v, ok := resolveFloatLength(props.minSize, baseHeight); ok {
				minSz = v
			}
		}
		if minSz < 0 {
			minSz = 0
		}
		hasMax := false
		maxSz := math.Inf(1)
		if props.hasMaxSize {
			if v, ok := resolveFloatLength(props.maxSize, baseHeight); ok {
				hasMax = true
				maxSz = v
			}
		}
		if hasMax && maxSz < minSz {
			maxSz = minSz
		}
		T := tAsc + tDesc
		if T <= 0 {
			tAsc = minSz/2.0 + axisH
			tDesc = minSz - tAsc
		} else if T < minSz {
			tAsc = max(0, tAsc-axisH)*minSz/T + axisH
			tDesc = minSz - tAsc
		} else if hasMax && maxSz < T {
			tAsc = max(0, tAsc-axisH)*maxSz/T + axisH
			tDesc = maxSz - tAsc
		}
		sh, ok := shapeOp(false, tAsc+tDesc, fbAsm, useFB)
		if !ok {
			it := measureUnstretchedGlyph()
			it.minInline = prefW
			it.maxInline = prefW
			return it
		}
		delta := ((sh.inkAscent - sh.inkDescent) - (tAsc - tDesc)) / 2.0
		asc := sh.inkAscent - delta
		desc := sh.inkDescent + delta
		it := &mathItem{
			node:       n,
			style:      s,
			minInline:  prefW,
			maxInline:  prefW,
			inlineSize: sh.width,
			ascent:     asc,
			descent:    desc,
			inkAscent:  asc,
			inkDescent: desc,
		}
		if sh.italicCorrection != 0 {
			it.italicCorrection = sh.italicCorrection
			it.hasItalicCorrection = true
		}
		// Painting shifted by Δ towards line-over: baseline is at relY = asc = sh.inkAscent - delta,
		// while glyph's unshifted origin is at sh.inkAscent from glyph top -> shift glyph origin up by delta -> relY = asc + delta?
		// Wait: verify! Unshifted glyph top is at y_baseline - sh.inkAscent, bottom is at y_baseline + sh.inkDescent.
		// After shifting glyph towards line-under by Δ (wait: spec line 1154 says "shifted towards the line-under by a value Δ" AND line 1169 says "at position determined by the previous box metrics shifted by Δ towards the line-over"!).
		// Let's check the algebra!
		// Box top is at y_baseline - asc = y_baseline - (sh.inkAscent - Δ) = y_baseline - sh.inkAscent + Δ.
		// Glyph top MUST match box top (since inkAscent = asc = sh.inkAscent - Δ and inkDescent = desc = sh.inkDescent + Δ, total height = sh.inkAscent + sh.inkDescent)!
		// For glyph top (originY - sh.inkAscent) to equal box top (0 relative to content box!), originY relative to content box top MUST BE sh.inkAscent!!
		it.glyphPaint = &mathGlyphPaintOp{
			mf:         mf,
			ppemPx:     fs,
			relX:       0,
			relY:       sh.inkAscent,
			placements: sh.placements,
		}
		return it
	}

	// MathML Core §3.2.4.3 step 3: largeop when math-style == normal
	if props.largeop && s.mathStyle == "normal" {
		fbAsm, useFB, can := canStretchVert()
		if !can {
			return measureUnstretchedGlyph()
		}
		prefW := prefBlockWidth(fbAsm, useFB)
		mc := mf.constants(fs)
		sh, ok := shapeOp(false, mc.displayOperatorMinHeight, fbAsm, useFB)
		if !ok {
			it := measureUnstretchedGlyph()
			it.minInline = prefW
			it.maxInline = prefW
			return it
		}
		delta := 0.0
		if props.symmetric {
			delta = ((sh.inkAscent - sh.inkDescent) - 2.0*mc.axisHeight) / 2.0
		}
		asc := sh.inkAscent - delta
		desc := sh.inkDescent + delta
		it := &mathItem{
			node:       n,
			style:      s,
			minInline:  prefW,
			maxInline:  prefW,
			inlineSize: sh.width,
			ascent:     asc,
			descent:    desc,
			inkAscent:  asc,
			inkDescent: desc,
		}
		if sh.italicCorrection != 0 {
			it.italicCorrection = sh.italicCorrection
			it.hasItalicCorrection = true
		}
		it.glyphPaint = &mathGlyphPaintOp{
			mf:         mf,
			ppemPx:     fs,
			relX:       0,
			relY:       sh.inkAscent,
			placements: sh.placements,
		}
		return it
	}

	return measureUnstretchedGlyph()
}

func (l *layout) layoutMathSpace(n *node, s style, availW, parentH float64) *mathItem {
	it := &mathItem{node: n, style: s}
	mf := l.firstMathFont(s)
	reqAsc := 0.0
	if hAttr, ok := n.attrs["height"]; ok {
		if hl, valid := parseStrictLength(hAttr, true, false); valid {
			cl := s.computeMathLen(hl, mf)
			if v, ok := resolveFloatLength(cl, -1); ok && v > 0 {
				reqAsc = v
			}
		}
	}
	reqW := 0.0
	if v, ok := resolveFloatLength(s.width, availW); ok && v > 0 {
		reqW = v
	}
	reqBlock := 0.0
	if v, ok := resolveFloatLength(s.height, parentH); ok && v > 0 {
		reqBlock = v
	}
	it.minInline = reqW
	it.maxInline = reqW
	it.inlineSize = reqW
	it.ascent = reqAsc
	it.descent = reqBlock - reqAsc
	it.inkAscent = it.ascent
	it.inkDescent = it.descent
	return it
}

func (l *layout) layoutMathMrow(n *node, s style, availW, parentH float64, stretch mathStretchConstraint, isMathRoot bool) *mathItem {
	it := &mathItem{node: n, style: s}

	addSpace := true
	if !isMathRoot {
		if n != nil && n.mathNS && n.tag == "mtd" {
			foundEmb := false
			validEmb := true
			for _, ch := range l.mathInFlowChildren(n, s) {
				if _, _, ok := l.coreEmbellishedOperator(ch.node, ch.style); ok {
					if foundEmb {
						validEmb = false
						break
					}
					foundEmb = true
				} else if !l.isMathSpaceLike(ch.node, ch.style) {
					validEmb = false
					break
				}
			}
			addSpace = !(foundEmb && validEmb)
		} else {
			_, _, thisIsEmb := l.coreEmbellishedOperator(n, s)
			addSpace = !thisIsEmb
		}
	}

	type inFlowEntry struct {
		node         *node
		style        style
		item         *mathItem
		isEmb        bool
		stretchBlock bool
		lspacePx     float64
		rspacePx     float64
	}
	type rawChild struct {
		item      *mathItem
		inFlowIdx int
		outOfFlow bool
	}
	var all []rawChild
	var inFlow []inFlowEntry

	for _, c := range n.children {
		if c.tag == "" || c.pseudo != "" {
			continue
		}
		cs := l.mathStyled(c, s)
		if cs.display == "none" {
			continue
		}
		if cs.position == "absolute" || cs.fixed {
			oofItem := l.layoutMathElement(c, cs, availW, parentH, mathStretchConstraint{}, false)
			all = append(all, rawChild{item: oofItem, inFlowIdx: -1, outOfFlow: true})
			continue
		}
		coreMo, coreSt, isEmb := l.coreEmbellishedOperator(c, cs)
		var lspacePx, rspacePx float64
		stretchBlock := false
		if isEmb {
			opProps := l.resolveCoreOperatorProps(coreMo, coreSt, c, n, s)
			lspacePx = opProps.lspacePx
			rspacePx = opProps.rspacePx
			stretchBlock = opProps.stretchy && opProps.stretchAxis == mathStretchBlock
		}
		idx := len(inFlow)
		inFlow = append(inFlow, inFlowEntry{
			node:         c,
			style:        cs,
			isEmb:        isEmb,
			stretchBlock: stretchBlock,
			lspacePx:     lspacePx,
			rspacePx:     rspacePx,
		})
		all = append(all, rawChild{inFlowIdx: idx, outOfFlow: false})
	}

	// MathML Core §3.3.1.1: Algorithm for stretching operators along the block axis.
	if stretch.axis != mathStretchNone {
		for i := range inFlow {
			chStretch := mathStretchConstraint{}
			if inFlow[i].isEmb {
				chStretch = stretch
			}
			inFlow[i].item = l.layoutMathElement(inFlow[i].node, inFlow[i].style, availW, parentH, chStretch, false)
		}
	} else {
		var toStretch []int
		var notToStretch []int
		for i := range inFlow {
			if inFlow[i].isEmb && inFlow[i].stretchBlock {
				toStretch = append(toStretch, i)
			} else {
				notToStretch = append(notToStretch, i)
			}
		}
		for _, i := range notToStretch {
			inFlow[i].item = l.layoutMathElement(inFlow[i].node, inFlow[i].style, availW, parentH, mathStretchConstraint{}, false)
		}
		if len(toStretch) > 0 {
			var uAsc, uDesc float64
			if len(notToStretch) == 0 {
				zeroBlock := mathStretchConstraint{axis: mathStretchBlock, ascentTarget: 0, descentTarget: 0}
				for _, i := range toStretch {
					inFlow[i].item = l.layoutMathElement(inFlow[i].node, inFlow[i].style, availW, parentH, zeroBlock, false)
					uAsc = max(uAsc, inFlow[i].item.inkAscent)
					uDesc = max(uDesc, inFlow[i].item.inkDescent)
				}
			} else {
				for _, i := range notToStretch {
					uAsc = max(uAsc, inFlow[i].item.inkAscent)
					uDesc = max(uDesc, inFlow[i].item.inkDescent)
				}
			}
			targetBlock := mathStretchConstraint{axis: mathStretchBlock, ascentTarget: uAsc, descentTarget: uDesc}
			for _, i := range toStretch {
				inFlow[i].item = l.layoutMathElement(inFlow[i].node, inFlow[i].style, availW, parentH, targetBlock, false)
			}
		}
	}
	for i := range all {
		if !all[i].outOfFlow {
			all[i].item = inFlow[all[i].inFlowIdx].item
		}
	}

	maxAsc, maxDesc := 0.0, 0.0
	maxInkAsc, maxInkDesc := 0.0, 0.0
	minW, maxW, curX := 0.0, 0.0, 0.0
	inlineOffsets := make([]float64, len(inFlow))

	for i, ch := range inFlow {
		maxAsc = max(maxAsc, ch.item.ascent)
		maxDesc = max(maxDesc, ch.item.descent)
		maxInkAsc = max(maxInkAsc, ch.item.inkAscent)
		maxInkDesc = max(maxInkDesc, ch.item.inkDescent)

		ls, rs := 0.0, 0.0
		if ch.isEmb && addSpace {
			ls = ch.lspacePx
			rs = ch.rspacePx
		}
		minW += ls + ch.item.minInline + rs
		maxW += ls + ch.item.maxInline + rs

		curX += ls
		inlineOffsets[i] = curX
		curX += ch.item.inlineSize + rs
	}
	totalInline := curX

	if len(inFlow) > 0 {
		last := inFlow[len(inFlow)-1]
		if last.item.hasItalicCorrection && last.item.italicCorrection != 0 && (!last.isEmb || !addSpace || last.rspacePx == 0) {
			it.italicCorrection = last.item.italicCorrection
			it.hasItalicCorrection = true
		} else if !addSpace {
			// Embellished <mrow> with trailing zero-width space-like items: forward core italic correction.
			for idx, ch := range inFlow {
				if ch.isEmb && ch.item.hasItalicCorrection && ch.item.italicCorrection != 0 {
					if inlineOffsets[idx]+ch.item.inlineSize == totalInline {
						it.italicCorrection = ch.item.italicCorrection
						it.hasItalicCorrection = true
					}
					break
				}
			}
		}
	}

	it.minInline = minW
	it.maxInline = maxW
	it.inlineSize = totalInline
	it.ascent = maxAsc
	it.descent = maxDesc
	it.inkAscent = maxInkAsc
	it.inkDescent = maxInkDesc

	for _, rc := range all {
		if rc.outOfFlow {
			it.children = append(it.children, placedMathChild{item: rc.item, outOfFlow: true})
			continue
		}
		ch := inFlow[rc.inFlowIdx]
		off := inlineOffsets[rc.inFlowIdx]
		dx := off
		if s.direction == "rtl" {
			dx = totalInline - (off + ch.item.inlineSize)
		}
		dy := maxAsc - ch.item.ascent
		it.children = append(it.children, placedMathChild{item: ch.item, dx: dx, dy: dy})
	}
	return it
}

func (l *layout) emitOutOfFlowMathChild(it *mathItem, staticX, staticY float64, depth, rootID int, cbW, cbH float64) {
	s := it.style
	mx, my := staticX, staticY
	cb := l.frame.initial
	if s.fixed {
		cb = image.Rect(0, 0, l.opts.Width, viewportHeight(l.opts))
	}
	hasLeft := s.inset[3].unit != lengthUnset && s.inset[3].unit != lengthAuto
	hasRight := s.inset[1].unit != lengthUnset && s.inset[1].unit != lengthAuto
	hasTop := s.inset[0].unit != lengthUnset && s.inset[0].unit != lengthAuto
	hasBottom := s.inset[2].unit != lengthUnset && s.inset[2].unit != lengthAuto
	if hasLeft {
		if v, ok := resolveFloatLength(s.inset[3], float64(cb.Dx())); ok {
			mx = float64(cb.Min.X) + v
		}
	} else if hasRight && cb.Dx() > 0 {
		if v, ok := resolveFloatLength(s.inset[1], float64(cb.Dx())); ok {
			mx = float64(cb.Max.X) - v - it.inlineSize
		}
	}
	if hasTop {
		if v, ok := resolveFloatLength(s.inset[0], float64(cb.Dy())); ok {
			my = float64(cb.Min.Y) + v
		}
	} else if hasBottom && cb.Dy() > 0 {
		if v, ok := resolveFloatLength(s.inset[2], float64(cb.Dy())); ok {
			my = float64(cb.Max.Y) - v - it.blockSize()
		}
	}
	l.emitMathItem(it, mx, my, depth, rootID, cbW, cbH)
}

func (l *layout) emitMathItem(it *mathItem, mx, my float64, depth, rootID int, cbW, cbH float64) {
	if l.err != nil || it == nil {
		return
	}
	s := it.style
	prevHidden := l.activeHidden
	l.activeHidden = s.visibilityHidden
	defer func() { l.activeHidden = prevHidden }()

	if it.node != nil {
		if name := anchorName(it.node); name != "" {
			prevSrc := l.activeSource
			l.activeSource = name
			defer func() { l.activeSource = prevSrc }()
		}
		if f := it.node.fragment; f != "" && l.activeFragment != f {
			prevFragment := l.activeFragment
			l.activeFragment = f
			defer func() { l.activeFragment = prevFragment }()
		}
	}

	m, b, p := it.margin, it.border, it.padding
	bx0 := mx + m[3]
	by0 := my + m[0]
	bw := it.contentW + p[1] + p[3] + b[1] + b[3]
	bh := it.contentH + p[0] + p[2] + b[0] + b[2]

	if s.position == "relative" {
		shift := relativeOffset(s, int(math.Round(cbW)), int(math.Round(cbH)))
		bx0 += float64(shift.X)
		by0 += float64(shift.Y)
	}

	borderRect := image.Rect(
		clampMathPx(bx0),
		clampMathPx(by0),
		clampMathPx(bx0+bw),
		clampMathPx(by0+bh),
	)

	opStart := len(l.ops)
	var elemFrame *positionFrame
	if s.position == "relative" || s.position == "absolute" {
		prevFrame := l.frame
		elemFrame = &positionFrame{
			parent:     prevFrame,
			node:       it.node,
			op:         opStart,
			zIndex:     s.zIndex,
			border:     s.bw,
			containing: true,
			initial:    borderRect,
		}
		prevFrame.children = append(prevFrame.children, elemFrame)
		l.frame = elemFrame
		defer func() { l.frame = prevFrame }()
	}

	nextDepth := depth
	nextRootID := rootID
	if !it.anon && it.node != nil && it.node.mathNS {
		if it.node.tag == "math" {
			depth = 1
			nextRootID = it.node.id
		}
		bg := s.bg
		if s.hidden {
			bg = color.RGBA{}
		}
		anchor := anchorName(it.node)
		srcID := anchor
		if srcID == "" {
			srcID = l.activeSource
		}
		box := Box{
			Bounds:     borderRect,
			Tag:        it.node.tag,
			Anchor:     anchor,
			SourceID:   srcID,
			Color:      bg,
			LinkID:     s.linkID,
			MathDepth:  depth,
			MathNodeID: it.node.id,
			MathRootID: nextRootID,
			radii:      s.rounded(borderRect),
		}
		var bgImg image.Image
		if !s.hidden && s.bgImage != "" && s.bgImage != "none" && borderRect.Dx() > 0 && borderRect.Dy() > 0 {
			bgImg = l.renderBackgroundImage(borderRect.Dx(), borderRect.Dy(), s)
		}
		l.add(box, bgImg)
		nextDepth = depth + 1
	}

	cx := bx0 + b[3] + p[3] + it.mathShiftX
	cy := by0 + b[0] + p[0]

	// Emit token glyphs / text
	if it.glyphPaint != nil && !s.hidden && s.fg.A > 0 {
		gp := *it.glyphPaint
		gp.relX += cx - float64(borderRect.Min.X)
		gp.relY += cy - float64(borderRect.Min.Y)
		inkPadX := int(math.Ceil(gp.ppemPx*0.5)) + 2
		inkRect := image.Rect(borderRect.Min.X-inkPadX, borderRect.Min.Y-1, borderRect.Max.X+inkPadX, borderRect.Max.Y+1)
		l.ops = append(l.ops, operation{
			box: Box{
				Bounds:    borderRect,
				InkBounds: inkRect,
				Tag:       "glyph",
				Color:     s.fg,
				LinkID:    s.linkID,
				SourceID:  l.activeSource,
				Fragment:  l.activeFragment,
			},
			mathGlyphs: &gp,
			owner:      l.frame,
		})
		if s.underline {
			uy := int(math.Round(cy + it.contentAscent + 1))
			l.add(Box{Bounds: image.Rect(int(math.Round(cx)), uy, int(math.Round(cx+it.inlineSize-(m[1]+m[3]+b[1]+b[3]+p[1]+p[3]))), uy+1), Color: s.fg, Tag: "underline", LinkID: s.linkID}, nil)
		}
	} else if it.textStr != "" && !s.hidden && s.fg.A > 0 {
		tx0 := int(math.Round(cx))
		ty0 := int(math.Round(cy))
		tx1 := int(math.Round(cx + it.textW))
		ty1 := int(math.Round(cy + it.contentH))
		l.add(Box{
			Bounds:     image.Rect(tx0, ty0, max(tx0, tx1), max(ty0, ty1)),
			Tag:        "text",
			Text:       it.textStr,
			Baseline:   int(math.Round(it.textBase)),
			FontSize:   max(1, int(math.Round(s.mathFontSize))),
			Bold:       s.bold,
			Italic:     s.italic,
			Underline:  s.underline,
			Strike:     s.strike,
			Monospace:  s.mono,
			FontFamily: s.family,
			Color:      s.fg,
			LinkID:     s.linkID,
		}, nil)
	}

	// Emit captured non-math sub-operations (HTML integration points, <mtable>, etc.)
	if len(it.subOps) > 0 {
		baseOp := len(l.ops)
		dx := int(math.Round(cx))
		dy := int(math.Round(cy))
		for _, op := range it.subOps {
			cpOp := op
			cpOp.box.translate(image.Pt(dx, dy))
			cpOp.owner = l.frame
			l.ops = append(l.ops, cpOp)
		}
		for _, cab := range it.subAbs {
			ab := cab.box
			ab.anchor = max(baseOp, min(len(l.ops)-1, baseOp+cab.relAnchor))
			if !ab.style.fixed && elemFrame != nil {
				ab.scope = elemFrame
			}
			l.absolute = append(l.absolute, ab)
		}
	}

	// Emit children in DOM order
	rawCX := bx0 + b[3] + p[3]
	rawCY := by0 + b[0] + p[0]
	for _, ch := range it.children {
		if ch.outOfFlow {
			l.emitOutOfFlowMathChild(ch.item, rawCX+ch.dx, rawCY+ch.dy, nextDepth, nextRootID, it.contentW, it.contentH)
			continue
		}
		l.emitMathItem(ch.item, cx+ch.dx, cy+ch.dy, nextDepth, nextRootID, it.contentW, it.contentH)
	}

	// Emit extra graphical items (fraction bar, radical overbar) per §3.1.4
	if !s.hidden {
		for _, r := range it.extraRules {
			if r.col.A == 0 || r.w <= 0 || r.h <= 0 {
				continue
			}
			originX := rawCX
			if r.inMathContent {
				originX = cx
			}
			rx0 := int(math.Round(originX + r.x))
			ry0 := int(math.Round(rawCY + r.y))
			rw := max(1, int(math.Round(r.w)))
			rh := max(1, int(math.Round(r.h)))
			l.add(Box{Bounds: image.Rect(rx0, ry0, rx0+rw, ry0+rh), Color: r.col, Tag: "rule", LinkID: s.linkID}, nil)
		}
	}

	// Clip overflow if hidden/clip
	if s.overflow == "hidden" || s.overflow == "clip" {
		clip := image.Rect(
			borderRect.Min.X+s.bw[3],
			borderRect.Min.Y+s.bw[0],
			borderRect.Max.X-s.bw[1],
			borderRect.Max.Y-s.bw[2],
		)
		if clip.Empty() {
			clip = image.Rect(-1, -1, 0, 0)
		}
		for idx := opStart + 1; idx < len(l.ops); idx++ {
			if l.ops[idx].box.Clip.Empty() {
				l.ops[idx].box.Clip = clip
			} else {
				inter := l.ops[idx].box.Clip.Intersect(clip)
				if inter.Empty() {
					inter = image.Rect(-1, -1, 0, 0)
				}
				l.ops[idx].box.Clip = inter
			}
		}
	}

	if !it.anon && !s.hidden && s.hasBorder() {
		l.paintBorders(borderRect, s)
	}
}

// layoutMathMfrac implements MathML Core §3.3.2 (<mfrac> with nonzero and zero linethickness).
func (l *layout) layoutMathMfrac(n *node, s style, availW, parentH float64, stretch mathStretchConstraint) (it *mathItem, validFrac bool, hasBar bool, barY, barH float64) {
	inFlowCount := 0
	for _, c := range n.children {
		if c.tag == "" || c.pseudo != "" {
			continue
		}
		cs := l.mathStyled(c, s)
		if cs.display == "none" || cs.position == "absolute" || cs.fixed {
			continue
		}
		inFlowCount++
	}
	if inFlowCount != 2 {
		return l.layoutMathMrow(n, s, availW, parentH, stretch, false), false, false, 0, 0
	}

	it = &mathItem{node: n, style: s}
	type rawChild struct {
		item      *mathItem
		inFlowIdx int
		outOfFlow bool
	}
	var all []rawChild
	var inFlow []*mathItem

	for _, c := range n.children {
		if c.tag == "" || c.pseudo != "" {
			continue
		}
		cs := l.mathStyled(c, s)
		if cs.display == "none" {
			continue
		}
		if cs.position == "absolute" || cs.fixed {
			oofItem := l.layoutMathElement(c, cs, availW, parentH, mathStretchConstraint{}, false)
			all = append(all, rawChild{item: oofItem, inFlowIdx: -1, outOfFlow: true})
			continue
		}
		chItem := l.layoutMathElement(c, cs, availW, parentH, mathStretchConstraint{}, false)
		idx := len(inFlow)
		inFlow = append(inFlow, chItem)
		all = append(all, rawChild{item: chItem, inFlowIdx: idx, outOfFlow: false})
	}

	num, denom := inFlow[0], inFlow[1]
	mf := l.firstMathFont(s)
	fs := s.mathFontSize
	if fs <= 0 {
		fs = float64(s.size)
	}
	mc := mf.constants(fs)

	ruleThickness := mc.fractionRuleThickness
	if ltAttr, hasLT := n.attrs["linethickness"]; hasLT {
		if ltLen, valid := parseStrictLength(ltAttr, true, false); valid {
			cl := s.computeMathLen(ltLen, mf)
			if v, ok := resolveFloatLength(cl, mc.fractionRuleThickness); ok {
				ruleThickness = max(0, v)
			}
		}
	}

	it.minInline = max(num.minInline, denom.minInline)
	it.maxInline = max(num.maxInline, denom.maxInline)
	it.inlineSize = max(num.inlineSize, denom.inlineSize)

	var asc, desc, numDY, denDY float64
	if ruleThickness > 0 {
		numShiftMin := mc.fractionNumeratorShiftUp
		numGapMin := mc.fractionNumeratorGapMin
		denShiftMin := mc.fractionDenominatorShiftDown
		denGapMin := mc.fractionDenominatorGapMin
		if s.mathStyle == "normal" {
			numShiftMin = mc.fractionNumeratorDisplayStyleShiftUp
			numGapMin = mc.fractionNumDisplayStyleGapMin
			denShiftMin = mc.fractionDenominatorDisplayStyleShiftDown
			denGapMin = mc.fractionDenomDisplayStyleGapMin
		}
		numShift := max(numShiftMin, mc.axisHeight+0.5*ruleThickness+numGapMin+num.inkDescent)
		denShift := max(denShiftMin, 0.5*ruleThickness+denGapMin+denom.inkAscent-mc.axisHeight)

		asc = max(max(numShift+num.ascent, -denShift+denom.ascent), mc.axisHeight+0.5*ruleThickness)
		desc = max(max(-numShift+num.descent, denShift+denom.descent), max(-mc.axisHeight+0.5*ruleThickness, 0.0))

		numDY = asc - numShift - num.ascent
		denDY = asc + denShift - denom.ascent
		hasBar = true
		barY = asc - mc.axisHeight - 0.5*ruleThickness
		barH = ruleThickness
	} else {
		topShift := mc.stackTopShiftUp
		bottomShift := mc.stackBottomShiftDown
		gapMin := mc.stackGapMin
		if s.mathStyle == "normal" {
			topShift = mc.stackTopDisplayStyleShiftUp
			bottomShift = mc.stackBottomDisplayStyleShiftDown
			gapMin = mc.stackDisplayStyleGapMin
		}
		gap := (bottomShift - denom.inkAscent) + (topShift - num.inkDescent)
		if delta := gapMin - gap; delta > 0 {
			topShift += delta / 2.0
			bottomShift += delta - delta/2.0
		}
		asc = max(topShift+num.ascent, -bottomShift+denom.ascent)
		desc = max(max(-topShift+num.descent, bottomShift+denom.descent), 0.0)

		numDY = asc - topShift - num.ascent
		denDY = asc + bottomShift - denom.ascent
	}

	it.ascent = asc
	it.descent = desc
	it.inkAscent = asc
	it.inkDescent = desc

	numDX := (it.inlineSize - num.inlineSize) / 2.0
	denDX := (it.inlineSize - denom.inlineSize) / 2.0

	for _, rc := range all {
		if rc.outOfFlow {
			it.children = append(it.children, placedMathChild{item: rc.item, outOfFlow: true})
			continue
		}
		if rc.inFlowIdx == 0 {
			it.children = append(it.children, placedMathChild{item: num, dx: numDX, dy: numDY})
		} else {
			it.children = append(it.children, placedMathChild{item: denom, dx: denDX, dy: denDY})
		}
	}
	return it, true, hasBar, barY, barH
}

type shapedRadical struct {
	mf      *mathFont
	sh      shapedMathGlyph
	prefW   float64
	hasSurd bool
}

func (l *layout) shapeRadicalSymbol(s style, targetPx float64) shapedRadical {
	fs := s.mathFontSize
	if fs <= 0 {
		fs = float64(s.size)
	}
	rtl := s.direction == "rtl"
	surdMF := l.mathFontForRune(s, 0x221A)
	if surdMF == nil || surdMF.sfnt == nil {
		return shapedRadical{}
	}
	gid, ok := surdMF.glyphForDirection(&l.sfntBuf, 0x221A, rtl)
	if !ok {
		return shapedRadical{}
	}
	prefW := surdMF.preferredBlockStretchWidth(&l.sfntBuf, gid, fs)
	if sh, ok := surdMF.shapeStretchyGlyph(&l.sfntBuf, gid, false, targetPx, fs); ok {
		return shapedRadical{mf: surdMF, sh: sh, prefW: prefW, hasSurd: true}
	}
	sh := surdMF.measureGlyph(&l.sfntBuf, gid, fs)
	return shapedRadical{mf: surdMF, sh: sh, prefW: sh.width, hasSurd: true}
}

// layoutMathSqrt implements MathML Core §3.3.3.1 & §3.3.3.2 (<msqrt>).
func (l *layout) layoutMathSqrt(n *node, s style, availW, parentH float64) *mathItem {
	it := &mathItem{node: n, style: s}
	// Generate anonymous <mrow> box for msqrt base (add-space = true since <msqrt> is never embellished).
	anonStyle := style{
		display:          "block math",
		direction:        s.direction,
		mathStyle:        s.mathStyle,
		mathShift:        s.mathShift,
		mathDepth:        s.mathDepth,
		mathFontSize:     s.mathFontSize,
		inMath:           s.inMath,
		size:             s.size,
		rootSize:         s.rootSize,
		line:             s.line,
		rootLine:         s.rootLine,
		family:           s.family,
		bold:             s.bold,
		italic:           s.italic,
		mono:             s.mono,
		fg:               s.fg,
		explicitFg:       s.explicitFg,
		linkID:           s.linkID,
		vw:               s.vw,
		vh:               s.vh,
		visibilityHidden: s.visibilityHidden,
	}
	base := l.layoutMathMrow(n, anonStyle, availW, parentH, mathStretchConstraint{}, true)
	base.anon = true

	mf := l.firstMathFont(s)
	fs := s.mathFontSize
	if fs <= 0 {
		fs = float64(s.size)
	}
	mc := mf.constants(fs)
	radGap := mc.radicalVerticalGap
	if s.mathStyle == "normal" {
		radGap = mc.radicalDisplayStyleVerticalGap
	}
	ruleThickness := mc.radicalRuleThickness
	extraAsc := mc.radicalExtraAscender

	baseInkH := base.inkAscent + base.inkDescent
	radTarget := ruleThickness + radGap + baseInkH
	rad := l.shapeRadicalSymbol(s, radTarget)

	surdW := rad.sh.width
	surdH := rad.sh.inkAscent + rad.sh.inkDescent
	it.minInline = rad.prefW + base.minInline
	it.maxInline = rad.prefW + base.maxInline
	it.inlineSize = surdW + base.inlineSize

	asc := max(base.ascent, base.inkAscent+radGap+ruleThickness+extraAsc)
	desc := max(base.descent, surdH+extraAsc-asc)
	it.ascent = asc
	it.descent = desc
	it.inkAscent = asc
	it.inkDescent = desc

	rtl := s.direction == "rtl"
	baseDX := surdW
	surdDX := 0.0
	if rtl {
		surdDX = base.inlineSize
		baseDX = 0
	}
	baseDY := asc - base.ascent

	// Flatten anonymous mrow's children into msqrt's placed children so DOM depth stays exact!
	for _, ch := range base.children {
		if ch.outOfFlow {
			it.children = append(it.children, placedMathChild{item: ch.item, outOfFlow: true})
			continue
		}
		it.children = append(it.children, placedMathChild{
			item: ch.item,
			dx:   baseDX + ch.dx,
			dy:   baseDY + ch.dy,
		})
	}

	overbarTopY := extraAsc
	if ruleThickness > 0 && base.inlineSize > 0 {
		it.extraRules = append(it.extraRules, mathRuleRect{
			x:             baseDX,
			y:             overbarTopY,
			w:             base.inlineSize,
			h:             ruleThickness,
			col:           s.fg,
			inMathContent: true,
		})
	}
	if rad.hasSurd {
		it.glyphPaint = &mathGlyphPaintOp{
			mf:         rad.mf,
			ppemPx:     fs,
			relX:       surdDX,
			relY:       overbarTopY + rad.sh.inkAscent,
			placements: rad.sh.placements,
		}
	}
	return it
}

// layoutMathRoot implements MathML Core §3.3.3.3 (<mroot>).
func (l *layout) layoutMathRoot(n *node, s style, availW, parentH float64) *mathItem {
	inFlowCount := 0
	for _, c := range n.children {
		if c.tag == "" || c.pseudo != "" {
			continue
		}
		cs := l.mathStyled(c, s)
		if cs.display == "none" || cs.position == "absolute" || cs.fixed {
			continue
		}
		inFlowCount++
	}
	if inFlowCount != 2 {
		return l.layoutMathMrow(n, s, availW, parentH, mathStretchConstraint{}, false)
	}

	it := &mathItem{node: n, style: s}
	type rawChild struct {
		item      *mathItem
		inFlowIdx int
		outOfFlow bool
	}
	var all []rawChild
	var inFlow []*mathItem

	for _, c := range n.children {
		if c.tag == "" || c.pseudo != "" {
			continue
		}
		cs := l.mathStyled(c, s)
		if cs.display == "none" {
			continue
		}
		if cs.position == "absolute" || cs.fixed {
			oofItem := l.layoutMathElement(c, cs, availW, parentH, mathStretchConstraint{}, false)
			all = append(all, rawChild{item: oofItem, inFlowIdx: -1, outOfFlow: true})
			continue
		}
		chItem := l.layoutMathElement(c, cs, availW, parentH, mathStretchConstraint{}, false)
		idx := len(inFlow)
		inFlow = append(inFlow, chItem)
		all = append(all, rawChild{item: chItem, inFlowIdx: idx, outOfFlow: false})
	}

	base, index := inFlow[0], inFlow[1]
	mf := l.firstMathFont(s)
	fs := s.mathFontSize
	if fs <= 0 {
		fs = float64(s.size)
	}
	mc := mf.constants(fs)
	radGap := mc.radicalVerticalGap
	if s.mathStyle == "normal" {
		radGap = mc.radicalDisplayStyleVerticalGap
	}
	ruleThickness := mc.radicalRuleThickness
	extraAsc := mc.radicalExtraAscender

	// Step 1: lay out base + radical glyph as box B (§3.3.3.2).
	baseInkH := base.inkAscent + base.inkDescent
	radTarget := ruleThickness + radGap + baseInkH
	rad := l.shapeRadicalSymbol(s, radTarget)
	surdW := rad.sh.width
	surdH := rad.sh.inkAscent + rad.sh.inkDescent

	bMinInline := rad.prefW + base.minInline
	bMaxInline := rad.prefW + base.maxInline
	bInline := surdW + base.inlineSize
	bAsc := max(base.ascent, base.inkAscent+radGap+ruleThickness+extraAsc)
	bDesc := max(base.descent, surdH+extraAsc-bAsc)

	// Step 2: place index + B with RadicalKernBeforeDegree / RadicalKernAfterDegree / RadicalDegreeBottomRaisePercent.
	kernBefore := max(0, mc.radicalKernBeforeDegree)
	minKernAfter := max(-index.minInline, mc.radicalKernAfterDegree)
	maxKernAfter := max(-index.maxInline, mc.radicalKernAfterDegree)
	kernAfter := max(-index.inlineSize, mc.radicalKernAfterDegree)

	it.minInline = kernBefore + index.minInline + minKernAfter + bMinInline
	it.maxInline = kernBefore + index.maxInline + maxKernAfter + bMaxInline
	it.inlineSize = kernBefore + index.inlineSize + kernAfter + bInline

	raise := mc.radicalDegreeBottomRaisePercent * surdH
	asc := max(bAsc, -bDesc+raise+index.ascent)
	desc := max(bDesc, bDesc-raise+index.ascent)
	it.ascent = asc
	it.descent = desc
	it.inkAscent = asc
	it.inkDescent = desc

	indexInlineOff := kernBefore
	bInlineOff := kernBefore + index.inlineSize + kernAfter
	surdInlineOff := bInlineOff
	baseInlineOff := bInlineOff + surdW

	rtl := s.direction == "rtl"
	inlineToDX := func(off, w float64) float64 {
		if rtl {
			return it.inlineSize - (off + w)
		}
		return off
	}
	indexDX := inlineToDX(indexInlineOff, index.inlineSize)
	surdDX := inlineToDX(surdInlineOff, surdW)
	baseDX := inlineToDX(baseInlineOff, base.inlineSize)

	baseDY := asc - base.ascent
	indexDY := (asc + desc) - (raise + index.descent) - index.ascent
	overbarTopY := (asc - bAsc) + extraAsc

	for _, rc := range all {
		if rc.outOfFlow {
			it.children = append(it.children, placedMathChild{item: rc.item, outOfFlow: true})
			continue
		}
		if rc.inFlowIdx == 0 {
			it.children = append(it.children, placedMathChild{item: base, dx: baseDX, dy: baseDY})
		} else {
			it.children = append(it.children, placedMathChild{item: index, dx: indexDX, dy: indexDY})
		}
	}

	if ruleThickness > 0 && base.inlineSize > 0 {
		it.extraRules = append(it.extraRules, mathRuleRect{
			x:             baseDX,
			y:             overbarTopY,
			w:             base.inlineSize,
			h:             ruleThickness,
			col:           s.fg,
			inMathContent: true,
		})
	}
	if rad.hasSurd {
		it.glyphPaint = &mathGlyphPaintOp{
			mf:         rad.mf,
			ppemPx:     fs,
			relX:       surdDX,
			relY:       overbarTopY + rad.sh.inkAscent,
			placements: rad.sh.placements,
		}
	}
	return it
}

func clampMathPx(v float64) int {
	if math.IsNaN(v) {
		return 0
	}
	const lim = 1e8
	if v > lim {
		v = lim
	} else if v < -lim {
		v = -lim
	}
	return int(math.Round(v))
}

// layoutMathMpadded implements MathML Core §3.3.6 (<mpadded>).
func (l *layout) layoutMathMpadded(n *node, s style, availW, parentH float64, stretch mathStretchConstraint) *mathItem {
	it := &mathItem{node: n, style: s}
	anonStyle := style{
		display:          "block math",
		direction:        s.direction,
		mathStyle:        s.mathStyle,
		mathShift:        s.mathShift,
		mathDepth:        s.mathDepth,
		mathFontSize:     s.mathFontSize,
		inMath:           s.inMath,
		size:             s.size,
		rootSize:         s.rootSize,
		line:             s.line,
		rootLine:         s.rootLine,
		family:           s.family,
		bold:             s.bold,
		italic:           s.italic,
		mono:             s.mono,
		fg:               s.fg,
		explicitFg:       s.explicitFg,
		linkID:           s.linkID,
		vw:               s.vw,
		vh:               s.vh,
		visibilityHidden: s.visibilityHidden,
	}
	inner := l.layoutMathMrow(n, anonStyle, availW, parentH, stretch, false)
	inner.anon = true

	mf := l.firstMathFont(s)
	_, b, p := resolveMathBoxEdges(s, availW)
	hExtra := p[1] + p[3] + b[1] + b[3]

	reqW := inner.inlineSize
	if v, ok := resolveFloatLength(s.width, availW); ok {
		if s.borderBox {
			reqW = max(0, v-hExtra)
		} else {
			reqW = max(0, v)
		}
	}
	if v, ok := resolveFloatLength(s.maxWidth, availW); ok {
		if s.borderBox {
			v = max(0, v-hExtra)
		}
		reqW = min(reqW, max(0, v))
	}
	if v, ok := resolveFloatLength(s.minWidth, availW); ok {
		if s.borderBox {
			v = max(0, v-hExtra)
		}
		reqW = max(reqW, max(0, v))
	}

	reqAsc := inner.ascent
	if hAttr, ok := n.attrs["height"]; ok {
		if hl, valid := parseStrictLength(hAttr, true, false); valid {
			cl := s.computeMathLen(hl, mf)
			if v, ok := resolveFloatLength(cl, -1); ok {
				reqAsc = max(0, v)
			}
		}
	}

	reqDesc := inner.descent
	if dAttr, ok := n.attrs["depth"]; ok {
		if dl, valid := parseStrictLength(dAttr, true, false); valid {
			cl := s.computeMathLen(dl, mf)
			if v, ok := resolveFloatLength(cl, -1); ok {
				reqDesc = max(0, v)
			}
		}
	}

	reqLSpace := 0.0
	if lsAttr, ok := n.attrs["lspace"]; ok {
		if ll, valid := parseStrictLength(lsAttr, true, false); valid {
			cl := s.computeMathLen(ll, mf)
			if v, ok := resolveFloatLength(cl, -1); ok {
				reqLSpace = max(0, v)
			}
		}
	}

	reqVOffset := 0.0
	if voAttr, ok := n.attrs["voffset"]; ok {
		if vl, valid := parseStrictLength(voAttr, true, false); valid {
			cl := s.computeMathLen(vl, mf)
			if v, ok := resolveFloatLength(cl, -1); ok {
				reqVOffset = v
			}
		}
	}

	it.minInline = inner.minInline
	it.maxInline = inner.maxInline
	it.inlineSize = reqW
	it.ascent = reqAsc
	it.descent = reqDesc
	it.inkAscent = reqAsc
	it.inkDescent = reqDesc

	if inner.hasItalicCorrection {
		it.italicCorrection = inner.italicCorrection
		it.hasItalicCorrection = true
	}
	if inner.hasTopAccent {
		it.topAccent = inner.topAccent
		it.hasTopAccent = true
	}

	innerDX := reqLSpace
	if s.direction == "rtl" {
		innerDX = reqW - (reqLSpace + inner.inlineSize)
	}
	innerDY := reqAsc - reqVOffset - inner.ascent

	for _, ch := range inner.children {
		if ch.outOfFlow {
			it.children = append(it.children, placedMathChild{
				item:      ch.item,
				dx:        innerDX + ch.dx,
				dy:        innerDY + ch.dy,
				outOfFlow: true,
			})
			continue
		}
		it.children = append(it.children, placedMathChild{
			item: ch.item,
			dx:   innerDX + ch.dx,
			dy:   innerDY + ch.dy,
		})
	}
	return it
}
