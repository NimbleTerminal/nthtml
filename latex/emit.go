package latex

import (
	"html"
	"strings"
	"unicode/utf8"
)

type emitCtx struct {
	variant mathVariant
}

func emitRoot(sb *strings.Builder, root *mathNode, rawTeX string, opts Options) {
	sb.WriteString("<math")
	if !opts.OmitNamespace {
		sb.WriteString(` xmlns="http://www.w3.org/1998/Math/MathML"`)
	}
	if opts.Display {
		sb.WriteString(` display="block"`)
	}
	sb.WriteByte('>')

	ctx := emitCtx{variant: variantDefault}
	if opts.Annotate {
		sb.WriteString("<semantics>")
		if root == nil {
			sb.WriteString("<mrow></mrow>")
		} else if root.kind == kindRow {
			sb.WriteString("<mrow>")
			emitMathList(sb, root.children, ctx)
			sb.WriteString("</mrow>")
		} else {
			emitSingleNode(sb, root, ctx, false)
		}
		sb.WriteString(`<annotation encoding="application/x-tex">`)
		sb.WriteString(html.EscapeString(rawTeX))
		sb.WriteString("</annotation></semantics>")
	} else if root != nil {
		if root.kind == kindRow {
			emitMathList(sb, root.children, ctx)
		} else {
			emitSingleNode(sb, root, ctx, false)
		}
	}
	sb.WriteString("</math>")
}

// emitMathList emits a horizontal sequence of math items inside a grouping box
// (<math>, <mrow>, <mstyle>, <mtd>, etc.), applying TeX unary operator
// reclassification (Appendix G Rule 5) and thinmuskip around word operators.
func emitMathList(sb *strings.Builder, items []*mathNode, ctx emitCtx) {
	if len(items) == 0 {
		return
	}
	n := len(items)
	effClass := make([]atomClass, n)
	forceUnary := make([]bool, n)
	for i, it := range items {
		if it != nil {
			effClass[i] = it.class
		}
	}

	prevNonSpace := func(idx int) (atomClass, bool) {
		for j := idx - 1; j >= 0; j-- {
			if effClass[j] == atomSpace {
				continue
			}
			return effClass[j], true
		}
		return atomOrd, false
	}
	nextNonSpace := func(idx int) (atomClass, bool) {
		for j := idx + 1; j < n; j++ {
			if effClass[j] == atomSpace {
				continue
			}
			return effClass[j], true
		}
		return atomOrd, false
	}

	// TeX Rule 5 & 6: a Bin atom becomes Ord if at start/end of list, or preceded
	// by Bin/Op/Rel/Open/Punct, or followed by Rel/Close/Punct.
	for i := 0; i < n; i++ {
		if effClass[i] != atomBin {
			continue
		}
		prev, hasPrev := prevNonSpace(i)
		if !hasPrev || prev == atomBin || prev == atomOp || prev == atomRel || prev == atomOpen || prev == atomPunct {
			effClass[i] = atomOrd
			forceUnary[i] = true
		}
	}
	for i := n - 1; i >= 0; i-- {
		if effClass[i] != atomBin {
			continue
		}
		next, hasNext := nextNonSpace(i)
		if !hasNext || next == atomRel || next == atomClose || next == atomPunct {
			effClass[i] = atomOrd
			forceUnary[i] = true
		}
	}

	for i, it := range items {
		if it == nil {
			continue
		}
		// Insert TeX thinmuskip (3mu = 0.1667em) before word/non-dictionary Op
		// when immediately preceded (without explicit space) by Ord, Close, or Inner.
		if effClass[i] == atomOp && needsExplicitOpSpace(it) && i > 0 && effClass[i-1] != atomSpace {
			prev := effClass[i-1]
			if prev == atomOrd || prev == atomClose || prev == atomInner {
				sb.WriteString(`<mspace width="0.1667em"/>`)
			}
		}

		if it.isAutoDots {
			prev, hasPrev := prevNonSpace(i)
			next, hasNext := nextNonSpace(i)
			if (hasPrev && (prev == atomBin || prev == atomRel)) || (hasNext && (next == atomBin || next == atomRel)) {
				cp := *it
				cp.text = "⋯"
				cp.isAutoDots = false
				it = &cp
			}
		}

		emitSingleNode(sb, it, ctx, forceUnary[i])

		// Insert TeX thinmuskip after word/non-dictionary Op (or any Op before another word Op)
		// when immediately followed (without explicit space) by Ord, Op, or Inner.
		if effClass[i] == atomOp && i+1 < n && effClass[i+1] != atomSpace {
			next := effClass[i+1]
			if needsExplicitOpSpace(it) && (next == atomOrd || next == atomOp || next == atomInner) {
				sb.WriteString(`<mspace width="0.1667em"/>`)
			}
		}
	}
}

// needsExplicitOpSpace reports whether an atomOp node does not already receive
// MathML Core Operator Dictionary Category H/J lspace/rspace (e.g. \sin, \lim,
// \operatorname{Tr}, \overbrace).
func needsExplicitOpSpace(n *mathNode) bool {
	if n == nil {
		return false
	}
	core := unwrapScriptBase(n)
	if core.isOverBr || core.isUnderBr {
		return true
	}
	if core.kind == kindFont || core.kind == kindClassOverride {
		return true
	}
	if core.kind == kindToken {
		if core.tag == symMI {
			return true
		}
		// Multi-character <mo> such as "lim", "max", "det" sets lspace="0em" rspace="0em"
		if utf8.RuneCountInString(core.text) > 1 {
			return true
		}
	}
	return false
}

func unwrapScriptBase(n *mathNode) *mathNode {
	for n != nil && (n.kind == kindScript || n.kind == kindUnderOver) && n.base != nil {
		n = n.base
	}
	return n
}

// emitChildSlot emits a node into a positional MathML element slot (<mfrac> num/denom,
// <msub> base/sub, <msqrt> child, etc.) that expects a SINGLE MathML element.
func emitChildSlot(sb *strings.Builder, n *mathNode, ctx emitCtx) {
	if n == nil {
		sb.WriteString("<mrow></mrow>")
		return
	}
	if n.kind == kindRow {
		if len(n.children) == 1 {
			emitChildSlot(sb, n.children[0], ctx)
			return
		}
		sb.WriteString("<mrow>")
		emitMathList(sb, n.children, ctx)
		sb.WriteString("</mrow>")
		return
	}
	emitSingleNode(sb, n, ctx, false)
}

func emitSingleNode(sb *strings.Builder, n *mathNode, ctx emitCtx, unaryBin bool) {
	if n == nil {
		return
	}
	switch n.kind {
	case kindRow:
		sb.WriteString("<mrow>")
		emitMathList(sb, n.children, ctx)
		sb.WriteString("</mrow>")

	case kindToken:
		emitToken(sb, n, ctx, unaryBin, nil)

	case kindSpace:
		if strings.HasPrefix(n.width, "-") {
			sb.WriteString(`<mspace style="margin-left:`)
			sb.WriteString(html.EscapeString(n.width))
			sb.WriteString(`"/>`)
		} else {
			sb.WriteString(`<mspace width="`)
			sb.WriteString(html.EscapeString(n.width))
			sb.WriteString(`"/>`)
		}

	case kindFrac:
		emitFrac(sb, n, ctx)

	case kindSqrt:
		if n.degree != nil {
			sb.WriteString("<mroot>")
			emitChildSlot(sb, n.radicand, ctx)
			emitChildSlot(sb, n.degree, ctx)
			sb.WriteString("</mroot>")
		} else {
			sb.WriteString("<msqrt>")
			if n.radicand != nil && n.radicand.kind == kindRow {
				emitMathList(sb, n.radicand.children, ctx)
			} else if n.radicand != nil {
				emitSingleNode(sb, n.radicand, ctx, false)
			}
			sb.WriteString("</msqrt>")
		}

	case kindScript:
		switch {
		case n.sub != nil && n.sup != nil:
			sb.WriteString("<msubsup>")
			emitChildSlot(sb, n.base, ctx)
			emitChildSlot(sb, n.sub, ctx)
			emitChildSlot(sb, n.sup, ctx)
			sb.WriteString("</msubsup>")
		case n.sub != nil:
			sb.WriteString("<msub>")
			emitChildSlot(sb, n.base, ctx)
			emitChildSlot(sb, n.sub, ctx)
			sb.WriteString("</msub>")
		case n.sup != nil:
			sb.WriteString("<msup>")
			emitChildSlot(sb, n.base, ctx)
			emitChildSlot(sb, n.sup, ctx)
			sb.WriteString("</msup>")
		}

	case kindUnderOver:
		// If \limits was explicitly requested on a movablelimits operator (e.g. \sum\limits_i^n),
		// override movablelimits="false" on the core <mo> so compact mode keeps under/over layout!
		var forceMovable *bool
		if n.limits == limitsAlways {
			f := false
			forceMovable = &f
		}
		switch {
		case n.sub != nil && n.sup != nil:
			sb.WriteString("<munderover>")
			emitBaseWithMovable(sb, n.base, ctx, forceMovable)
			emitChildSlot(sb, n.sub, ctx)
			emitChildSlot(sb, n.sup, ctx)
			sb.WriteString("</munderover>")
		case n.sub != nil:
			sb.WriteString("<munder>")
			emitBaseWithMovable(sb, n.base, ctx, forceMovable)
			emitChildSlot(sb, n.sub, ctx)
			sb.WriteString("</munder>")
		case n.sup != nil:
			sb.WriteString("<mover>")
			emitBaseWithMovable(sb, n.base, ctx, forceMovable)
			emitChildSlot(sb, n.sup, ctx)
			sb.WriteString("</mover>")
		}

	case kindAccent:
		acc := n.accent
		if acc.under {
			if acc.isAccent {
				sb.WriteString(`<munder accentunder="true">`)
			} else {
				sb.WriteString("<munder>")
			}
		} else {
			if acc.isAccent {
				sb.WriteString(`<mover accent="true">`)
			} else {
				sb.WriteString("<mover>")
			}
		}
		emitChildSlot(sb, n.base, ctx)
		if acc.stretchy {
			sb.WriteString(`<mo stretchy="true">`)
		} else {
			sb.WriteString(`<mo stretchy="false">`)
		}
		sb.WriteString(html.EscapeString(acc.glyph))
		sb.WriteString("</mo>")
		if acc.under {
			sb.WriteString("</munder>")
		} else {
			sb.WriteString("</mover>")
		}

	case kindFenced:
		sb.WriteString("<mrow>")
		if n.fencedOpen != "" {
			sb.WriteString(`<mo stretchy="true" symmetric="true" form="prefix">`)
			sb.WriteString(html.EscapeString(n.fencedOpen))
			sb.WriteString("</mo>")
		}
		for _, seg := range n.fencedParts {
			emitMathList(sb, seg.items, ctx)
			if seg.middleAfter != "" {
				sb.WriteString(`<mo stretchy="true" symmetric="true" form="infix">`)
				sb.WriteString(html.EscapeString(seg.middleAfter))
				sb.WriteString("</mo>")
			}
		}
		if n.fencedClose != "" {
			sb.WriteString(`<mo stretchy="true" symmetric="true" form="postfix">`)
			sb.WriteString(html.EscapeString(n.fencedClose))
			sb.WriteString("</mo>")
		}
		sb.WriteString("</mrow>")

	case kindStyle:
		sb.WriteString("<mstyle")
		switch n.mathStyle {
		case styleDisplay:
			sb.WriteString(` displaystyle="true" scriptlevel="0"`)
		case styleText:
			sb.WriteString(` displaystyle="false" scriptlevel="0"`)
		case styleScript:
			sb.WriteString(` displaystyle="false" scriptlevel="1"`)
		case styleScriptScript:
			sb.WriteString(` displaystyle="false" scriptlevel="2"`)
		}
		var styleParts []string
		if n.color != "" {
			styleParts = append(styleParts, "color:"+n.color)
		}
		if n.padding != "" {
			styleParts = append(styleParts, "padding:"+n.padding)
		}
		if len(styleParts) > 0 {
			sb.WriteString(` style="`)
			sb.WriteString(html.EscapeString(strings.Join(styleParts, ";")))
			sb.WriteByte('"')
		}
		sb.WriteByte('>')
		emitMathList(sb, n.children, ctx)
		sb.WriteString("</mstyle>")

	case kindFont:
		subCtx := ctx
		subCtx.variant = n.variant
		flat := flattenFontChildren(n.children)
		if len(flat) == 1 && flat[0].kind != kindRow {
			emitSingleNode(sb, flat[0], subCtx, false)
		} else {
			sb.WriteString("<mrow>")
			emitMathList(sb, flat, subCtx)
			sb.WriteString("</mrow>")
		}

	case kindPhantom:
		switch n.phantomMode {
		case 0:
			sb.WriteString("<mphantom>")
			emitMathList(sb, n.children, ctx)
			sb.WriteString("</mphantom>")
		case 1: // \hphantom
			sb.WriteString(`<mpadded height="0px" depth="0px"><mphantom>`)
			emitMathList(sb, n.children, ctx)
			sb.WriteString("</mphantom></mpadded>")
		case 2: // \vphantom
			sb.WriteString(`<mpadded width="0px"><mphantom>`)
			emitMathList(sb, n.children, ctx)
			sb.WriteString("</mphantom></mpadded>")
		case 3: // \smash
			sb.WriteString(`<mpadded height="0px" depth="0px">`)
			emitMathList(sb, n.children, ctx)
			sb.WriteString("</mpadded>")
		}

	case kindMpadded:
		sb.WriteString("<mpadded")
		if n.width != "" {
			sb.WriteString(` width="`)
			sb.WriteString(html.EscapeString(n.width))
			sb.WriteByte('"')
		}
		if n.height != "" {
			sb.WriteString(` height="`)
			sb.WriteString(html.EscapeString(n.height))
			sb.WriteByte('"')
		}
		if n.depth != "" {
			sb.WriteString(` depth="`)
			sb.WriteString(html.EscapeString(n.depth))
			sb.WriteByte('"')
		}
		if n.lspace != "" {
			sb.WriteString(` lspace="`)
			sb.WriteString(html.EscapeString(n.lspace))
			sb.WriteByte('"')
		}
		if n.voffset != "" {
			sb.WriteString(` voffset="`)
			sb.WriteString(html.EscapeString(n.voffset))
			sb.WriteByte('"')
		}
		sb.WriteByte('>')
		emitMathList(sb, n.children, ctx)
		sb.WriteString("</mpadded>")

	case kindBoxed:
		sb.WriteString(`<mrow style="border:1px solid currentColor;padding:0.2em">`)
		emitMathList(sb, n.children, ctx)
		sb.WriteString("</mrow>")

	case kindColorBox:
		sb.WriteString(`<mrow style="background-color:`)
		sb.WriteString(html.EscapeString(n.bgColor))
		sb.WriteString(`;padding:0.15em">`)
		emitMathList(sb, n.children, ctx)
		sb.WriteString("</mrow>")

	case kindRule:
		sb.WriteString(`<mspace width="`)
		sb.WriteString(html.EscapeString(n.width))
		sb.WriteString(`" height="`)
		sb.WriteString(html.EscapeString(n.height))
		sb.WriteString(`" style="background-color:currentColor"/>`)

	case kindClassOverride:
		if len(n.children) == 1 && n.children[0].kind != kindRow {
			emitSingleNode(sb, n.children[0], ctx, false)
		} else {
			sb.WriteString("<mrow>")
			emitMathList(sb, n.children, ctx)
			sb.WriteString("</mrow>")
		}

	case kindText:
		emitTextNode(sb, n, ctx)

	case kindTable:
		emitTable(sb, n, ctx)
	}
}

func emitBaseWithMovable(sb *strings.Builder, n *mathNode, ctx emitCtx, forceMovable *bool) {
	if n == nil {
		sb.WriteString("<mrow></mrow>")
		return
	}
	if n.kind == kindToken && forceMovable != nil {
		emitToken(sb, n, ctx, false, forceMovable)
		return
	}
	emitChildSlot(sb, n, ctx)
}

func emitToken(sb *strings.Builder, n *mathNode, ctx emitCtx, unaryBin bool, forceMovable *bool) {
	switch n.tag {
	case symMI:
		runes := []rune(n.text)
		if len(runes) == 1 {
			mapped, needNormal := applyMathVariant(runes[0], ctx.variant, n.upright)
			if needNormal {
				sb.WriteString(`<mi mathvariant="normal">`)
			} else {
				sb.WriteString("<mi>")
			}
			sb.WriteString(html.EscapeString(string(mapped)))
			sb.WriteString("</mi>")
			return
		}
		// Multi-char <mi> (e.g. "sin", "cos", or \mathit{abc}, \mathbb{R})
		if ctx.variant != variantDefault && ctx.variant != variantNormal && !n.upright {
			var mappedBuf strings.Builder
			for _, r := range runes {
				mr, _ := applyMathVariant(r, ctx.variant, false)
				mappedBuf.WriteRune(mr)
			}
			sb.WriteString("<mi>")
			sb.WriteString(html.EscapeString(mappedBuf.String()))
			sb.WriteString("</mi>")
			return
		}
		sb.WriteString("<mi>")
		sb.WriteString(html.EscapeString(n.text))
		sb.WriteString("</mi>")

	case symMN:
		if ctx.variant != variantDefault && ctx.variant != variantNormal {
			var mappedBuf strings.Builder
			for _, r := range n.text {
				mr, _ := applyMathVariant(r, ctx.variant, false)
				mappedBuf.WriteRune(mr)
			}
			sb.WriteString("<mn>")
			sb.WriteString(html.EscapeString(mappedBuf.String()))
			sb.WriteString("</mn>")
			return
		}
		sb.WriteString("<mn>")
		sb.WriteString(html.EscapeString(n.text))
		sb.WriteString("</mn>")

	case symMO:
		sb.WriteString("<mo")
		if unaryBin {
			sb.WriteString(` form="prefix" lspace="0em" rspace="0em"`)
		} else {
			if n.form != "" {
				sb.WriteString(` form="`)
				sb.WriteString(n.form)
				sb.WriteByte('"')
			}
			// Multi-character word operators (\lim, \max, \det, \bmod) need explicit spacing
			isMultiWordOp := n.class == atomOp && utf8.RuneCountInString(n.text) > 1
			if n.text == "mod" && n.class == atomBin {
				sb.WriteString(` lspace="0.2222em" rspace="0.2222em"`)
			} else if n.text == ":" && n.class == atomPunct {
				sb.WriteString(` lspace="0em" rspace="0.2778em"`)
			} else if isMultiWordOp {
				sb.WriteString(` lspace="0em" rspace="0em"`)
			} else {
				if n.lspace != "" {
					sb.WriteString(` lspace="`)
					sb.WriteString(n.lspace)
					sb.WriteByte('"')
				}
				if n.rspace != "" {
					sb.WriteString(` rspace="`)
					sb.WriteString(n.rspace)
					sb.WriteByte('"')
				}
			}
		}
		if forceMovable != nil {
			if *forceMovable {
				sb.WriteString(` movablelimits="true"`)
			} else {
				sb.WriteString(` movablelimits="false"`)
			}
		} else if n.hasMovable {
			if n.movablelimits {
				sb.WriteString(` movablelimits="true"`)
			} else {
				sb.WriteString(` movablelimits="false"`)
			}
		}
		if n.hasStretchy {
			if n.stretchy {
				sb.WriteString(` stretchy="true"`)
			} else {
				sb.WriteString(` stretchy="false"`)
			}
		}
		if n.hasSymmetric {
			if n.symmetric {
				sb.WriteString(` symmetric="true"`)
			} else {
				sb.WriteString(` symmetric="false"`)
			}
		}
		if n.minSize != "" {
			sb.WriteString(` minsize="`)
			sb.WriteString(n.minSize)
			sb.WriteByte('"')
		}
		if n.maxSize != "" {
			sb.WriteString(` maxsize="`)
			sb.WriteString(n.maxSize)
			sb.WriteByte('"')
		}
		sb.WriteByte('>')
		sb.WriteString(html.EscapeString(n.text))
		sb.WriteString("</mo>")
	}
}

func emitFrac(sb *strings.Builder, n *mathNode, ctx emitCtx) {
	switch n.fracDispStyle {
	case 1, 2:
		sb.WriteString(`<mstyle displaystyle="true">`)
		defer sb.WriteString("</mstyle>")
	case -1:
		sb.WriteString(`<mstyle displaystyle="false">`)
		defer sb.WriteString("</mstyle>")
	case -2:
		sb.WriteString(`<mstyle displaystyle="false" scriptlevel="1">`)
		defer sb.WriteString("</mstyle>")
	case -3:
		sb.WriteString(`<mstyle displaystyle="false" scriptlevel="2">`)
		defer sb.WriteString("</mstyle>")
	}

	if n.openDelim != "" || n.closeDelim != "" {
		sb.WriteString("<mrow>")
		if n.openDelim != "" {
			sb.WriteString(`<mo stretchy="true" symmetric="true" form="prefix">`)
			sb.WriteString(html.EscapeString(n.openDelim))
			sb.WriteString("</mo>")
		}
		defer func() {
			if n.closeDelim != "" {
				sb.WriteString(`<mo stretchy="true" symmetric="true" form="postfix">`)
				sb.WriteString(html.EscapeString(n.closeDelim))
				sb.WriteString("</mo>")
			}
			sb.WriteString("</mrow>")
		}()
	}

	if n.lineThickness != "" {
		sb.WriteString(`<mfrac linethickness="`)
		sb.WriteString(html.EscapeString(n.lineThickness))
		sb.WriteString(`">`)
	} else if n.zeroBar {
		sb.WriteString(`<mfrac linethickness="0px">`)
	} else {
		sb.WriteString("<mfrac>")
	}
	if n.fracDispStyle == 2 {
		// \cfrac keeps numerator and denominator in display style
		sb.WriteString(`<mstyle displaystyle="true">`)
		emitChildSlot(sb, n.num, ctx)
		sb.WriteString(`</mstyle><mstyle displaystyle="true">`)
		emitChildSlot(sb, n.denom, ctx)
		sb.WriteString("</mstyle>")
	} else {
		emitChildSlot(sb, n.num, ctx)
		emitChildSlot(sb, n.denom, ctx)
	}
	sb.WriteString("</mfrac>")
}

func emitTextNode(sb *strings.Builder, n *mathNode, ctx emitCtx) {
	var styleAttr string
	switch n.textStyle {
	case textBold:
		styleAttr = ` style="font-weight:bold"`
	case textItalic:
		styleAttr = ` style="font-style:italic"`
	case textSans:
		styleAttr = ` style="font-family:sans-serif"`
	case textMono:
		styleAttr = ` style="font-family:monospace"`
	}

	if len(n.textRuns) == 0 {
		sb.WriteString("<mtext")
		sb.WriteString(styleAttr)
		sb.WriteString("></mtext>")
		return
	}
	if len(n.textRuns) == 1 && !n.textRuns[0].isMath {
		sb.WriteString("<mtext")
		sb.WriteString(styleAttr)
		sb.WriteByte('>')
		sb.WriteString(html.EscapeString(n.textRuns[0].text))
		sb.WriteString("</mtext>")
		return
	}
	sb.WriteString("<mrow>")
	for _, run := range n.textRuns {
		if run.isMath {
			if run.math != nil {
				if run.math.kind == kindRow {
					emitMathList(sb, run.math.children, ctx)
				} else {
					emitSingleNode(sb, run.math, ctx, false)
				}
			}
			continue
		}
		sb.WriteString("<mtext")
		sb.WriteString(styleAttr)
		sb.WriteByte('>')
		sb.WriteString(html.EscapeString(run.text))
		sb.WriteString("</mtext>")
	}
	sb.WriteString("</mrow>")
}

func emitTable(sb *strings.Builder, n *mathNode, ctx emitCtx) {
	var openFence, closeFence string
	cellDisplay := false
	switch n.tableEnv {
	case "pmatrix", "pmatrix*":
		openFence, closeFence = "(", ")"
	case "bmatrix", "bmatrix*":
		openFence, closeFence = "[", "]"
	case "Bmatrix", "Bmatrix*":
		openFence, closeFence = "{", "}"
	case "vmatrix", "vmatrix*":
		openFence, closeFence = "|", "|"
	case "Vmatrix", "Vmatrix*":
		openFence, closeFence = "‖", "‖"
	case "cases":
		openFence = "{"
	case "dcases":
		openFence = "{"
		cellDisplay = true
	case "rcases":
		closeFence = "}"
	case "aligned", "align", "align*", "split", "gathered", "gather", "gather*":
		cellDisplay = true
	}

	if n.tableEnv == "smallmatrix" {
		sb.WriteString(`<mstyle displaystyle="false" scriptlevel="1">`)
		defer sb.WriteString("</mstyle>")
	}

	if openFence != "" || closeFence != "" {
		sb.WriteString("<mrow>")
		if openFence != "" {
			sb.WriteString(`<mo stretchy="true" symmetric="true" form="prefix">`)
			sb.WriteString(html.EscapeString(openFence))
			sb.WriteString("</mo>")
		}
		defer func() {
			if closeFence != "" {
				sb.WriteString(`<mo stretchy="true" symmetric="true" form="postfix">`)
				sb.WriteString(html.EscapeString(closeFence))
				sb.WriteString("</mo>")
			}
			sb.WriteString("</mrow>")
		}()
	}

	sb.WriteString("<mtable>")
	numRows := len(n.tableRows)
	for ri, row := range n.tableRows {
		sb.WriteString("<mtr>")
		colIdx := 0
		for ci, cell := range row {
			sb.WriteString("<mtd")
			if cell.colSpan > 1 {
				sb.WriteString(` columnspan="`)
				sb.WriteString(itoa(cell.colSpan))
				sb.WriteByte('"')
			}

			var styles []string
			align := cell.align
			if n.alignedPairs {
				if colIdx%2 == 0 {
					align = "right"
					styles = append(styles, "padding-right:0")
					if colIdx >= 2 {
						styles = append(styles, "padding-left:1em")
					}
				} else {
					align = "left"
					styles = append(styles, "padding-left:0")
				}
			} else if colIdx < len(n.colAligns) && cell.colSpan == 1 {
				align = n.colAligns[colIdx]
			}
			if align == "left" || align == "right" {
				styles = append(styles, "text-align:"+align)
			}
			if n.tightSpacing {
				if n.tableEnv == "substack" {
					styles = append(styles, "padding:0.05ex 0.1em")
				} else {
					styles = append(styles, "padding:0.1ex 0.2em")
				}
			}

			// Array borders (\hline and column '|')
			if ri < len(n.rowTopBars) && n.rowTopBars[ri] {
				styles = append(styles, "border-top:1px solid currentColor")
			}
			if ri == numRows-1 && ri+1 < len(n.rowTopBars) && n.rowTopBars[ri+1] {
				styles = append(styles, "border-bottom:1px solid currentColor")
			}
			if cell.leftBar > 0 || (cell.colSpan == 1 && colIdx < len(n.colLeftBars) && len(n.colLeftBars[colIdx]) > 0) {
				styles = append(styles, "border-left:1px solid currentColor")
			}
			isLastCell := ci == len(row)-1
			nextBarIdx := colIdx + cell.colSpan
			if cell.rightBar > 0 || (isLastCell && nextBarIdx < len(n.colLeftBars) && len(n.colLeftBars[nextBarIdx]) > 0) {
				styles = append(styles, "border-right:1px solid currentColor")
			}

			if len(styles) > 0 {
				sb.WriteString(` style="`)
				sb.WriteString(strings.Join(styles, ";"))
				sb.WriteByte('"')
			}
			sb.WriteByte('>')

			isEmpty := cell.content == nil || (cell.content.kind == kindRow && len(cell.content.children) == 0)
			if !isEmpty {
				if cellDisplay {
					sb.WriteString(`<mstyle displaystyle="true">`)
				}
				if n.alignedPairs && colIdx%2 == 1 {
					// Prepend an empty <mi/> (TeX's "{}=") so leading relation/binary operators
					// in the RHS column get proper infix spacing.
					sb.WriteString("<mi></mi>")
				}
				if cell.content.kind == kindRow {
					emitMathList(sb, cell.content.children, ctx)
				} else {
					emitSingleNode(sb, cell.content, ctx, false)
				}
				if cellDisplay {
					sb.WriteString("</mstyle>")
				}
			}
			sb.WriteString("</mtd>")
			colIdx += max(1, cell.colSpan)
		}
		sb.WriteString("</mtr>")
	}
	sb.WriteString("</mtable>")
}

func flattenFontChildren(children []*mathNode) []*mathNode {
	var raw []*mathNode
	for _, ch := range children {
		if ch == nil {
			continue
		}
		if ch.kind == kindRow {
			raw = append(raw, ch.children...)
		} else {
			raw = append(raw, ch)
		}
	}
	var out []*mathNode
	for _, it := range raw {
		if it == nil {
			continue
		}
		if it.kind == kindToken && it.tag == symMI && it.class == atomOrd && !it.upright && len(out) > 0 {
			prev := out[len(out)-1]
			if prev.kind == kindToken && prev.tag == symMI && prev.class == atomOrd && !prev.upright {
				merged := *prev
				merged.text += it.text
				out[len(out)-1] = &merged
				continue
			}
		}
		out = append(out, it)
	}
	return out
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
