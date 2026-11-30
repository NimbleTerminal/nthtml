package document

// layoutMathSubsup implements MathML Core §3.4.1 (<msub>, <msup>, <msubsup>)
// as well as compact movablelimits delegation from <munder>, <mover>, <munderover>.
func (l *layout) layoutMathSubsup(n *node, s style, availW, parentH float64, stretch mathStretchConstraint, mode string) *mathItem {
	needInFlow := 2
	if mode == "msubsup" {
		needInFlow = 3
	}
	inFlowNodes := l.mathInFlowChildren(n, s)
	if len(inFlowNodes) != needInFlow {
		return l.layoutMathMrow(n, s, availW, parentH, stretch, false)
	}

	it := &mathItem{node: n, style: s}
	type rawChild struct {
		item      *mathItem
		inFlowIdx int
		outOfFlow bool
	}
	var all []rawChild
	var inFlow []*mathItem

	baseNode := inFlowNodes[0].node
	baseStyle := inFlowNodes[0].style
	coreMo, coreSt, baseIsEmb := l.coreEmbellishedOperator(baseNode, baseStyle)
	var baseProps mathOpProps
	if baseIsEmb {
		baseProps = l.resolveCoreOperatorProps(coreMo, coreSt, baseNode, n, s)
	}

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
		idx := len(inFlow)
		chStretch := mathStretchConstraint{}
		if idx == 0 && baseIsEmb && stretch.axis != mathStretchNone {
			chStretch = stretch
		}
		chItem := l.layoutMathElement(c, cs, availW, parentH, chStretch, false)
		inFlow = append(inFlow, chItem)
		all = append(all, rawChild{item: chItem, inFlowIdx: idx, outOfFlow: false})
	}

	base := inFlow[0]
	largeOpIC := 0.0
	italicCorr := 0.0
	if baseIsEmb && baseProps.largeop {
		if base.hasItalicCorrection {
			largeOpIC = base.italicCorrection
		}
	} else if base.hasItalicCorrection {
		italicCorr = base.italicCorrection
	}

	mf := l.firstMathFont(s)
	fs := s.mathFontSize
	if fs <= 0 {
		fs = float64(s.size)
	}
	mc := mf.constants(fs)
	spaceAfter := mc.spaceAfterScript
	cramped := s.mathShift == "compact"

	var inlineOffsets []float64
	var childDY []float64

	switch mode {
	case "msub":
		sub := inFlow[1]
		subShift := calcMathSubShift(base, sub, mc)

		it.minInline = max(0, base.minInline-largeOpIC+sub.minInline+spaceAfter)
		it.maxInline = max(0, base.maxInline-largeOpIC+sub.maxInline+spaceAfter)
		it.inlineSize = max(0, base.inlineSize-largeOpIC+sub.inlineSize+spaceAfter)

		asc := max(base.ascent, sub.ascent-subShift)
		desc := max(base.descent, sub.descent+subShift)
		it.ascent = asc
		it.descent = desc
		it.inkAscent = max(base.inkAscent, sub.inkAscent-subShift)
		it.inkDescent = max(base.inkDescent, sub.inkDescent+subShift)

		inlineOffsets = []float64{0, base.inlineSize - largeOpIC}
		childDY = []float64{asc - base.ascent, asc + subShift - sub.ascent}

	case "msup":
		sup := inFlow[1]
		supShift := calcMathSupShift(base, sup, mc, cramped)

		it.minInline = max(0, base.minInline+italicCorr+sup.minInline+spaceAfter)
		it.maxInline = max(0, base.maxInline+italicCorr+sup.maxInline+spaceAfter)
		it.inlineSize = max(0, base.inlineSize+italicCorr+sup.inlineSize+spaceAfter)

		asc := max(base.ascent, sup.ascent+supShift)
		desc := max(base.descent, sup.descent-supShift)
		it.ascent = asc
		it.descent = desc
		it.inkAscent = max(base.inkAscent, sup.inkAscent+supShift)
		it.inkDescent = max(base.inkDescent, sup.inkDescent-supShift)

		inlineOffsets = []float64{0, base.inlineSize + italicCorr}
		childDY = []float64{asc - base.ascent, asc - supShift - sup.ascent}

	case "msubsup":
		sub := inFlow[1]
		sup := inFlow[2]
		subShift, supShift := calcMathSubSupShifts(base, sub, sup, mc, cramped)

		it.minInline = max(0, max(
			base.minInline-largeOpIC+sub.minInline+spaceAfter,
			base.minInline+italicCorr+sup.minInline+spaceAfter,
		))
		it.maxInline = max(0, max(
			base.maxInline-largeOpIC+sub.maxInline+spaceAfter,
			base.maxInline+italicCorr+sup.maxInline+spaceAfter,
		))
		it.inlineSize = max(0, max(
			base.inlineSize-largeOpIC+sub.inlineSize+spaceAfter,
			base.inlineSize+italicCorr+sup.inlineSize+spaceAfter,
		))

		asc := max(base.ascent, max(sub.ascent-subShift, sup.ascent+supShift))
		desc := max(base.descent, max(sub.descent+subShift, sup.descent-supShift))
		it.ascent = asc
		it.descent = desc
		it.inkAscent = max(base.inkAscent, max(sub.inkAscent-subShift, sup.inkAscent+supShift))
		it.inkDescent = max(base.inkDescent, max(sub.inkDescent+subShift, sup.inkDescent-supShift))

		inlineOffsets = []float64{0, base.inlineSize - largeOpIC, base.inlineSize + italicCorr}
		childDY = []float64{
			asc - base.ascent,
			asc + subShift - sub.ascent,
			asc - supShift - sup.ascent,
		}
	}

	rtl := s.direction == "rtl"
	for _, rc := range all {
		if rc.outOfFlow {
			it.children = append(it.children, placedMathChild{item: rc.item, outOfFlow: true})
			continue
		}
		ch := inFlow[rc.inFlowIdx]
		off := inlineOffsets[rc.inFlowIdx]
		dx := off
		if rtl {
			dx = it.inlineSize - (off + ch.inlineSize)
		}
		it.children = append(it.children, placedMathChild{
			item: ch,
			dx:   dx,
			dy:   childDY[rc.inFlowIdx],
		})
	}
	return it
}

func calcMathSubShift(base, sub *mathItem, mc mathConstants) float64 {
	return max(
		mc.subscriptShiftDown,
		max(
			sub.inkAscent-mc.subscriptTopMax,
			mc.subscriptBaselineDropMin+base.inkDescent,
		),
	)
}

func calcMathSupShift(base, sup *mathItem, mc mathConstants, cramped bool) float64 {
	initShift := mc.superscriptShiftUp
	if cramped {
		initShift = mc.superscriptShiftUpCramped
	}
	return max(
		initShift,
		max(
			mc.superscriptBottomMin+sup.inkDescent,
			base.inkAscent-mc.superscriptBaselineDropMax,
		),
	)
}

func calcMathSubSupShifts(base, sub, sup *mathItem, mc mathConstants, cramped bool) (subShift, supShift float64) {
	subShift = calcMathSubShift(base, sub, mc)
	supShift = calcMathSupShift(base, sup, mc, cramped)

	subSuperGap := (subShift - sub.inkAscent) + (supShift - sup.inkDescent)
	if subSuperGap < mc.subSuperscriptGapMin {
		delta := mc.superscriptBottomMaxWithSubscript - (supShift - sup.inkDescent)
		if delta > 0 {
			delta = min(delta, mc.subSuperscriptGapMin-subSuperGap)
			supShift += delta
			subSuperGap += delta
		}
		delta = mc.subSuperscriptGapMin - subSuperGap
		if delta > 0 {
			subShift += delta
		}
	}
	return subShift, supShift
}

// layoutMathUnderover implements MathML Core §3.4.2 (<munder>, <mover>, <munderover>).
// Returns centerInContent = true when laid out as a genuine under/overscript stack
// (and false when falling back to <mrow> or compact movablelimits <msub>/<msup>/<msubsup>).
func (l *layout) layoutMathUnderover(n *node, s style, availW, parentH float64, stretch mathStretchConstraint) (*mathItem, bool) {
	needInFlow := 2
	if n.tag == "munderover" {
		needInFlow = 3
	}
	inFlowNodes := l.mathInFlowChildren(n, s)
	if len(inFlowNodes) != needInFlow {
		return l.layoutMathMrow(n, s, availW, parentH, stretch, false), false
	}

	baseNode := inFlowNodes[0].node
	baseStyle := inFlowNodes[0].style
	coreMo, coreSt, baseIsEmb := l.coreEmbellishedOperator(baseNode, baseStyle)
	var baseProps mathOpProps
	if baseIsEmb {
		baseProps = l.resolveCoreOperatorProps(coreMo, coreSt, baseNode, n, s)
	}

	// §3.4.2.1: If math-style is compact and base is an embellished operator with movablelimits,
	// lay out as <msub>, <msup>, or <msubsup>.
	if s.mathStyle == "compact" && baseIsEmb && baseProps.movablelimits {
		mode := "msub"
		switch n.tag {
		case "mover":
			mode = "msup"
		case "munderover":
			mode = "msubsup"
		}
		return l.layoutMathSubsup(n, s, availW, parentH, stretch, mode), false
	}

	// §3.4.2.2: Algorithm for stretching operators along the inline axis.
	inFlow := make([]*mathItem, len(inFlowNodes))
	laidOut := make([]bool, len(inFlowNodes))
	if stretch.axis != mathStretchNone && baseIsEmb {
		inFlow[0] = l.layoutMathElement(baseNode, baseStyle, availW, parentH, stretch, false)
		laidOut[0] = true
	}

	var toStretch []int
	var notToStretch []int
	for i := range inFlowNodes {
		if laidOut[i] {
			continue
		}
		cn, cs := inFlowNodes[i].node, inFlowNodes[i].style
		if cMo, cSt, cEmb := l.coreEmbellishedOperator(cn, cs); cEmb {
			cProps := l.resolveCoreOperatorProps(cMo, cSt, cn, n, s)
			if cProps.stretchy && cProps.stretchAxis == mathStretchInline {
				toStretch = append(toStretch, i)
				continue
			}
		}
		notToStretch = append(notToStretch, i)
	}

	for _, i := range notToStretch {
		inFlow[i] = l.layoutMathElement(inFlowNodes[i].node, inFlowNodes[i].style, availW, parentH, mathStretchConstraint{}, false)
		laidOut[i] = true
	}

	if len(toStretch) > 0 {
		anyLaidOut := false
		for _, ok := range laidOut {
			if ok {
				anyLaidOut = true
				break
			}
		}
		if !anyLaidOut {
			for _, i := range toStretch {
				inFlow[i] = l.layoutMathElement(inFlowNodes[i].node, inFlowNodes[i].style, availW, parentH, mathStretchConstraint{
					axis:         mathStretchInline,
					inlineTarget: 0,
				}, false)
				laidOut[i] = true
			}
		}
		targetT := 0.0
		for i, ok := range laidOut {
			if ok && inFlow[i] != nil {
				targetT = max(targetT, inFlow[i].inlineSize)
			}
		}
		for _, i := range toStretch {
			inFlow[i] = l.layoutMathElement(inFlowNodes[i].node, inFlowNodes[i].style, availW, parentH, mathStretchConstraint{
				axis:         mathStretchInline,
				inlineTarget: targetT,
			}, false)
			laidOut[i] = true
		}
	}

	// Collect all children (including out-of-flow) in DOM order.
	it := &mathItem{node: n, style: s}
	type rawChild struct {
		item      *mathItem
		inFlowIdx int
		outOfFlow bool
	}
	var all []rawChild
	nextInFlow := 0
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
		all = append(all, rawChild{item: inFlow[nextInFlow], inFlowIdx: nextInFlow, outOfFlow: false})
		nextInFlow++
	}

	base := inFlow[0]
	var under, over *mathItem
	hasUnder, hasOver := false, false
	switch n.tag {
	case "munder":
		under = inFlow[1]
		hasUnder = true
	case "mover":
		over = inFlow[1]
		hasOver = true
	case "munderover":
		under = inFlow[1]
		over = inFlow[2]
		hasUnder = true
		hasOver = true
	}

	largeOpIC := 0.0
	if baseIsEmb && baseProps.largeop && base.hasItalicCorrection {
		largeOpIC = base.italicCorrection
	}

	var overTA float64
	hasOverTA := false
	if hasOver && over.hasTopAccent {
		overTA = over.topAccent
		hasOverTA = true
	}

	minUnderW, maxUnderW, curUnderW := 0.0, 0.0, 0.0
	if hasUnder {
		minUnderW, maxUnderW, curUnderW = under.minInline, under.maxInline, under.inlineSize
	}
	minOverW, maxOverW, curOverW := 0.0, 0.0, 0.0
	if hasOver {
		minOverW, maxOverW, curOverW = over.minInline, over.maxInline, over.inlineSize
	}

	it.minInline, _, _, _ = calcMathUnderoverInline(base.minInline, minUnderW, minOverW, hasUnder, hasOver, overTA, hasOverTA, largeOpIC)
	it.maxInline, _, _, _ = calcMathUnderoverInline(base.maxInline, maxUnderW, maxOverW, hasUnder, hasOver, overTA, hasOverTA, largeOpIC)
	var baseOff, underOff, overOff float64
	it.inlineSize, baseOff, underOff, overOff = calcMathUnderoverInline(base.inlineSize, curUnderW, curOverW, hasUnder, hasOver, overTA, hasOverTA, largeOpIC)

	mf := l.firstMathFont(s)
	fs := s.mathFontSize
	if fs <= 0 {
		fs = float64(s.size)
	}
	mc := mf.constants(fs)

	asc := base.ascent
	desc := base.descent
	inkAsc := base.inkAscent
	inkDesc := base.inkDescent

	underBaselineDrop := 0.0
	if hasUnder {
		underExtraDesc := 0.0
		if baseIsEmb && baseProps.largeop {
			underShift := max(mc.lowerLimitBaselineDropMin, mc.lowerLimitGapMin+under.ascent)
			underBaselineDrop = base.inkDescent + underShift
		} else if baseIsEmb && baseProps.stretchy && baseProps.stretchAxis == mathStretchInline {
			underShift := max(mc.stretchStackBottomShiftDown, mc.stretchStackGapBelowMin+under.ascent)
			underBaselineDrop = base.inkDescent + underShift
		} else {
			accentUnder, _ := parseMathBoolAttr(trimASCIIWhitespace(n.attrs["accentunder"]))
			gap := mc.underbarVerticalGap
			if accentUnder {
				gap = 0
			}
			underBaselineDrop = base.inkDescent + gap + under.ascent
			underExtraDesc = mc.underbarExtraDescender
		}
		asc = max(asc, under.ascent-underBaselineDrop)
		desc = max(desc, underBaselineDrop+under.descent+underExtraDesc)
		inkAsc = max(inkAsc, under.inkAscent-underBaselineDrop)
		inkDesc = max(inkDesc, underBaselineDrop+under.inkDescent+underExtraDesc)
	}

	overBaselineRise := 0.0
	if hasOver {
		overExtraAsc := 0.0
		if baseIsEmb && baseProps.largeop {
			overShift := max(mc.upperLimitBaselineRiseMin, mc.upperLimitGapMin+over.descent)
			overBaselineRise = base.inkAscent + overShift
		} else if baseIsEmb && baseProps.stretchy && baseProps.stretchAxis == mathStretchInline {
			overShift := max(mc.stretchStackTopShiftUp, mc.stretchStackGapAboveMin+over.descent)
			overBaselineRise = base.inkAscent + overShift
		} else {
			accent, _ := parseMathBoolAttr(trimASCIIWhitespace(n.attrs["accent"]))
			overShift := mc.overbarVerticalGap
			if accent {
				overShift = max(0, mc.accentBaseHeight-base.ascent)
			}
			overBaselineRise = base.inkAscent + overShift + over.descent
			overExtraAsc = mc.overbarExtraAscender
		}
		asc = max(asc, overBaselineRise+over.ascent+overExtraAsc)
		desc = max(desc, over.descent-overBaselineRise)
		inkAsc = max(inkAsc, overBaselineRise+over.inkAscent+overExtraAsc)
		inkDesc = max(inkDesc, over.inkDescent-overBaselineRise)
	}

	it.ascent = asc
	it.descent = desc
	it.inkAscent = inkAsc
	it.inkDescent = inkDesc

	var inlineOffsets []float64
	var childDY []float64
	switch n.tag {
	case "munder":
		inlineOffsets = []float64{baseOff, underOff}
		childDY = []float64{asc - base.ascent, asc + underBaselineDrop - under.ascent}
	case "mover":
		inlineOffsets = []float64{baseOff, overOff}
		childDY = []float64{asc - base.ascent, asc - overBaselineRise - over.ascent}
	case "munderover":
		inlineOffsets = []float64{baseOff, underOff, overOff}
		childDY = []float64{
			asc - base.ascent,
			asc + underBaselineDrop - under.ascent,
			asc - overBaselineRise - over.ascent,
		}
	}

	rtl := s.direction == "rtl"
	for _, rc := range all {
		if rc.outOfFlow {
			it.children = append(it.children, placedMathChild{item: rc.item, outOfFlow: true})
			continue
		}
		ch := inFlow[rc.inFlowIdx]
		off := inlineOffsets[rc.inFlowIdx]
		dx := off
		if rtl {
			dx = it.inlineSize - (off + ch.inlineSize)
		}
		it.children = append(it.children, placedMathChild{
			item: ch,
			dx:   dx,
			dy:   childDY[rc.inFlowIdx],
		})
	}
	return it, true
}

func calcMathUnderoverInline(baseW, underW, overW float64, hasUnder, hasOver bool, overTA float64, hasOverTA bool, largeOpIC float64) (totalW, baseOff, underOff, overOff float64) {
	maxX := 0.5 * baseW
	minX := -0.5 * baseW
	if hasUnder {
		maxX = max(maxX, 0.5*underW-0.5*largeOpIC)
		minX = min(minX, -0.5*underW-0.5*largeOpIC)
	}
	ta := 0.5 * overW
	if hasOverTA {
		ta = overTA
	}
	if hasOver {
		maxX = max(maxX, overW-ta+0.5*largeOpIC)
		minX = min(minX, -ta+0.5*largeOpIC)
	}
	totalW = max(0, maxX-minX)
	baseOff = -minX - 0.5*baseW
	if hasUnder {
		underOff = -minX - 0.5*underW - 0.5*largeOpIC
	}
	if hasOver {
		overOff = -minX - ta + 0.5*largeOpIC
	}
	return totalW, baseOff, underOff, overOff
}

// layoutMathMultiscripts implements MathML Core §3.4.3 (<mmultiscripts>).
func (l *layout) layoutMathMultiscripts(n *node, s style, availW, parentH float64, stretch mathStretchConstraint) *mathItem {
	inFlowNodes := l.mathInFlowChildren(n, s)
	if len(inFlowNodes) == 0 || (inFlowNodes[0].node.mathNS && inFlowNodes[0].node.tag == "mprescripts") {
		return l.layoutMathMrow(n, s, availW, parentH, stretch, false)
	}

	mpIdx := -1
	for i := 1; i < len(inFlowNodes); i++ {
		if inFlowNodes[i].node.mathNS && inFlowNodes[i].node.tag == "mprescripts" {
			if mpIdx >= 0 {
				// Multiple <mprescripts> -> invalid, lay out as <mrow>.
				return l.layoutMathMrow(n, s, availW, parentH, stretch, false)
			}
			mpIdx = i
		}
	}

	postCount := len(inFlowNodes) - 1
	preCount := 0
	if mpIdx >= 0 {
		postCount = mpIdx - 1
		preCount = len(inFlowNodes) - 1 - mpIdx
	}
	if postCount%2 != 0 || preCount%2 != 0 {
		return l.layoutMathMrow(n, s, availW, parentH, stretch, false)
	}

	baseNode := inFlowNodes[0].node
	baseStyle := inFlowNodes[0].style
	coreMo, coreSt, baseIsEmb := l.coreEmbellishedOperator(baseNode, baseStyle)
	var baseProps mathOpProps
	if baseIsEmb {
		baseProps = l.resolveCoreOperatorProps(coreMo, coreSt, baseNode, n, s)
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
		idx := len(inFlow)
		chStretch := mathStretchConstraint{}
		if idx == 0 && baseIsEmb && stretch.axis != mathStretchNone {
			chStretch = stretch
		}
		chItem := l.layoutMathElement(c, cs, availW, parentH, chStretch, false)
		inFlow = append(inFlow, chItem)
		all = append(all, rawChild{item: chItem, inFlowIdx: idx, outOfFlow: false})
	}

	base := inFlow[0]
	largeOpIC := 0.0
	italicCorr := 0.0
	if baseIsEmb && baseProps.largeop {
		if base.hasItalicCorrection {
			largeOpIC = base.italicCorrection
		}
	} else if base.hasItalicCorrection {
		italicCorr = base.italicCorrection
	}

	type scriptPair struct {
		subIdx int
		supIdx int
		sub    *mathItem
		sup    *mathItem
	}
	var postPairs []scriptPair
	for i := 0; i < postCount; i += 2 {
		subI := 1 + i
		supI := 2 + i
		postPairs = append(postPairs, scriptPair{subIdx: subI, supIdx: supI, sub: inFlow[subI], sup: inFlow[supI]})
	}
	var prePairs []scriptPair
	if mpIdx >= 0 {
		for i := 0; i < preCount; i += 2 {
			subI := mpIdx + 1 + i
			supI := mpIdx + 2 + i
			prePairs = append(prePairs, scriptPair{subIdx: subI, supIdx: supI, sub: inFlow[subI], sup: inFlow[supI]})
		}
	}

	mf := l.firstMathFont(s)
	fs := s.mathFontSize
	if fs <= 0 {
		fs = float64(s.size)
	}
	mc := mf.constants(fs)
	spaceAfter := mc.spaceAfterScript
	cramped := s.mathShift == "compact"

	calcTotalW := func(getW func(*mathItem) float64) float64 {
		off := 0.0
		for _, p := range prePairs {
			off += spaceAfter + max(getW(p.sub), getW(p.sup))
		}
		off += getW(base)
		inlineSz := off
		for _, p := range postPairs {
			inlineSz = max(inlineSz, max(
				off-largeOpIC+getW(p.sub)+spaceAfter,
				off+italicCorr+getW(p.sup)+spaceAfter,
			))
			off += max(getW(p.sub), getW(p.sup)) + spaceAfter
		}
		return max(0, inlineSz)
	}

	it.minInline = calcTotalW(func(m *mathItem) float64 { return m.minInline })
	it.maxInline = calcTotalW(func(m *mathItem) float64 { return m.maxInline })
	it.inlineSize = calcTotalW(func(m *mathItem) float64 { return m.inlineSize })

	subShift, supShift := 0.0, 0.0
	for _, p := range postPairs {
		psub, psup := calcMathSubSupShifts(base, p.sub, p.sup, mc, cramped)
		subShift = max(subShift, psub)
		supShift = max(supShift, psup)
	}
	for _, p := range prePairs {
		psub, psup := calcMathSubSupShifts(base, p.sub, p.sup, mc, cramped)
		subShift = max(subShift, psub)
		supShift = max(supShift, psup)
	}

	asc := base.ascent
	desc := base.descent
	inkAsc := base.inkAscent
	inkDesc := base.inkDescent
	for _, p := range postPairs {
		asc = max(asc, max(p.sub.ascent-subShift, p.sup.ascent+supShift))
		desc = max(desc, max(p.sub.descent+subShift, p.sup.descent-supShift))
		inkAsc = max(inkAsc, max(p.sub.inkAscent-subShift, p.sup.inkAscent+supShift))
		inkDesc = max(inkDesc, max(p.sub.inkDescent+subShift, p.sup.inkDescent-supShift))
	}
	for _, p := range prePairs {
		asc = max(asc, max(p.sub.ascent-subShift, p.sup.ascent+supShift))
		desc = max(desc, max(p.sub.descent+subShift, p.sup.descent-supShift))
		inkAsc = max(inkAsc, max(p.sub.inkAscent-subShift, p.sup.inkAscent+supShift))
		inkDesc = max(inkDesc, max(p.sub.inkDescent+subShift, p.sup.inkDescent-supShift))
	}

	it.ascent = asc
	it.descent = desc
	it.inkAscent = inkAsc
	it.inkDescent = inkDesc

	inlineOffsets := make([]float64, len(inFlow))
	childDY := make([]float64, len(inFlow))

	off := 0.0
	for _, p := range prePairs {
		off += spaceAfter
		pairW := max(p.sub.inlineSize, p.sup.inlineSize)
		inlineOffsets[p.subIdx] = off + pairW - p.sub.inlineSize
		inlineOffsets[p.supIdx] = off + pairW - p.sup.inlineSize
		childDY[p.subIdx] = asc + subShift - p.sub.ascent
		childDY[p.supIdx] = asc - supShift - p.sup.ascent
		off += pairW
	}

	inlineOffsets[0] = off
	childDY[0] = asc - base.ascent
	if mpIdx >= 0 {
		inlineOffsets[mpIdx] = off
		childDY[mpIdx] = asc - inFlow[mpIdx].ascent
	}
	off += base.inlineSize

	for _, p := range postPairs {
		pairW := max(p.sub.inlineSize, p.sup.inlineSize)
		inlineOffsets[p.subIdx] = off - largeOpIC
		inlineOffsets[p.supIdx] = off + italicCorr
		childDY[p.subIdx] = asc + subShift - p.sub.ascent
		childDY[p.supIdx] = asc - supShift - p.sup.ascent
		off += pairW + spaceAfter
	}

	rtl := s.direction == "rtl"
	for _, rc := range all {
		if rc.outOfFlow {
			it.children = append(it.children, placedMathChild{item: rc.item, outOfFlow: true})
			continue
		}
		ch := inFlow[rc.inFlowIdx]
		cOff := inlineOffsets[rc.inFlowIdx]
		dx := cOff
		if rtl {
			dx = it.inlineSize - (cOff + ch.inlineSize)
		}
		it.children = append(it.children, placedMathChild{
			item: ch,
			dx:   dx,
			dy:   childDY[rc.inFlowIdx],
		})
	}
	return it
}
