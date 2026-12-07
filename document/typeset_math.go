package document

import (
	"fmt"
	"image"
	"math"
	"strings"
	"unicode/utf8"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
)

const maxTypesetMathBlocks = 512

func (w *blockExtractor) ensureMathLayout() *layout {
	if w.mathLayout == nil {
		w.mathLayout = &layout{
			ctx:       w.ctx,
			d:         w.d,
			opts:      w.opts,
			lim:       w.d.limits,
			maxHeight: max(w.d.limits.LayoutHeight, w.d.limits.Height),
			faces:     map[faceKey]font.Face{},
			fonts:     map[string]*opentype.Font{},
			scale:     1,
		}
	}
	return w.mathLayout
}

func (w *blockExtractor) closeMathLayout() {
	if w.mathLayout == nil {
		return
	}
	for _, f := range w.mathLayout.faces {
		f.Close()
	}
	w.mathLayout = nil
}

func (w *blockExtractor) standaloneMathChild(n *node, parent style) (*node, style, style) {
	var found *node
	var mathParent, mathStyle style
	for _, c := range n.children {
		if c.tag == "" && strings.TrimSpace(c.text) == "" {
			continue
		}
		cs := w.d.styled(c, parent)
		if cs.display == "none" {
			continue
		}
		if ((c.mathNS && c.tag == "math") || cs.display == "block math" || cs.display == "inline math") && found == nil {
			found, mathParent, mathStyle = c, parent, cs
			continue
		}
		if c.tag == "a" && found == nil {
			if sub, sp, ss := w.standaloneMathChild(c, cs); sub != nil {
				found, mathParent, mathStyle = sub, sp, ss
				continue
			}
		}
		return nil, style{}, style{}
	}
	return found, mathParent, mathStyle
}

func (w *blockExtractor) extractMathBlock(n *node, parentSt, s style, indent, availW int, id, parentID string, margin [4]int, pad Insets) error {
	var fallback []Span
	var inlineIDs []string
	w.appendInlineMathSpans(n, parentSt, &fallback, &inlineIDs)
	fallback = mergeSpans(fallback)

	var labelSpans []Span
	if len(fallback) > 0 {
		var sb strings.Builder
		for _, sp := range fallback {
			sb.WriteString(sp.Text)
		}
		labelSpans = []Span{{
			Text:          sb.String(),
			Size:          max(1, s.size),
			Italic:        true,
			Color:         s.fg,
			ExplicitColor: s.explicitFg,
			Href:          w.hrefs[s.linkID],
			Fragment:      n.fragment,
		}}
	}

	align := ""
	if s.display == "block math" {
		align = "center"
	}
	if s.align == "left" || s.align == "center" || s.align == "right" {
		align = s.align
	}

	var img image.Image
	var iw, ih int
	if !w.opts.NoImage && w.mathCount < maxTypesetMathBlocks {
		var err error
		img, iw, ih, err = w.renderMathSubtree(n, parentSt, max(64, min(4096, availW)))
		if err != nil {
			return err
		}
	}

	if img == nil && len(labelSpans) == 0 {
		// An empty formula's id would attach to the next block; a fragment's
		// must not, as that block is the host's.
		if id != "" && n.fragment == "" {
			w.pendingIDs = append(w.pendingIDs, pendingID{id: id, parentID: parentID})
		}
		return nil
	}

	hasMarginTop, hasMarginBottom, hasPadding, hasBg := hasExplicitBoxDecl(n)
	var blkFmt *BlockFormat
	if hasMarginTop || hasMarginBottom || hasPadding || hasBg {
		blkFmt = &BlockFormat{
			LineHeight:  s.line,
			SpaceBefore: max(0, margin[0]),
			SpaceAfter:  max(0, margin[2]),
			Padding:     pad,
			Background:  s.bg,
		}
	}

	w.mathCount++
	key := fmt.Sprintf("math:%d", w.mathCount)
	if id != "" {
		key = "math:" + id
	}
	if err := w.addBlock(StyledBlock{
		Kind:        BlockImage,
		Size:        max(1, s.size),
		Indent:      indent,
		ImageKey:    key,
		Image:       img,
		ImageWidth:  iw,
		ImageHeight: ih,
		ImageAlign:  align,
		Href:        w.hrefs[s.linkID],
		Spans:       labelSpans,
		Format:      blkFmt,
	}); err != nil {
		return err
	}
	w.wrapLeaf(len(w.blocks)-1, id, parentID, s, margin, pad, inlineIDs)
	return nil
}

func (w *blockExtractor) renderMathSubtree(n *node, parentSt style, availW int) (image.Image, int, int, error) {
	ml := w.ensureMathLayout()
	ml.ops = ml.ops[:0]
	ml.absolute = ml.absolute[:0]
	ml.err = nil
	ml.inMathEmit = 0
	ml.activeHidden = false
	ml.rootFrame = &positionFrame{containing: true, op: -1, initial: image.Rect(0, 0, availW, 0)}
	ml.frame = ml.rootFrame

	ms := ml.mathStyled(n, parentSt)
	// Keep tight intrinsic box width when <math display="block"> has auto width so BlockImage
	// alignment centers the compact equation image cleanly inside nttypeset.
	measureSt := ms
	if n.mathNS && n.tag == "math" && measureSt.display == "block math" && (measureSt.width.unit == lengthUnset || measureSt.width.unit == lengthAuto) {
		measureSt.display = "inline math"
	}
	rootID := 0
	if n.mathNS && n.tag == "math" {
		rootID = n.id
	}

	ml.inMathEmit++
	it := ml.layoutMathElement(n, measureSt, float64(availW), -1, mathStretchConstraint{}, true)
	ml.emitMathItem(it, 0, 0, 1, rootID, float64(availW), -1)
	ml.inMathEmit--
	if ml.err != nil {
		return nil, 0, 0, ml.err
	}

	natW := max(1, int(math.Ceil(it.inlineSize)))
	natH := max(1, int(math.Ceil(it.ascent+it.descent)))
	ml.position(natH)
	if ml.err != nil {
		return nil, 0, 0, ml.err
	}

	area := image.Rect(0, 0, natW, natH)
	for _, op := range ml.ops {
		if op.box.hidden {
			continue
		}
		r := op.box.Bounds
		if op.mathGlyphs != nil {
			padX := max(2, int(math.Ceil(op.mathGlyphs.ppemPx*0.15)))
			r = image.Rect(r.Min.X-padX, r.Min.Y-1, r.Max.X+padX, r.Max.Y+1)
		} else if !op.box.InkBounds.Empty() {
			r = r.Union(op.box.InkBounds)
		}
		if !r.Empty() {
			area = area.Union(r)
		}
	}
	if area.Dx() <= 0 || area.Dy() <= 0 {
		return nil, 0, 0, nil
	}

	maxTotalPx := min(8<<20, w.d.limits.Pixels)
	if area.Dx() > 4096 || area.Dy() > 4096 || w.mathPx+area.Dx()*area.Dy() > maxTotalPx {
		return nil, 0, 0, nil
	}

	img := image.NewRGBA(image.Rect(0, 0, area.Dx(), area.Dy()))
	if err := ml.paintOps(img, ml.ops, area, 1.0); err != nil {
		return nil, 0, 0, err
	}
	w.mathPx += area.Dx() * area.Dy()
	return img, area.Dx(), area.Dy(), nil
}

var unicodeSuperscripts = map[rune]rune{
	'0': '⁰', '1': '¹', '2': '²', '3': '³', '4': '⁴',
	'5': '⁵', '6': '⁶', '7': '⁷', '8': '⁸', '9': '⁹',
	'+': '⁺', '-': '⁻', '−': '⁻', '=': '⁼', '(': '⁽', ')': '⁾',
	'′': '′', '″': '″', '‴': '‴',
}

var unicodeSubscripts = map[rune]rune{
	'0': '₀', '1': '₁', '2': '₂', '3': '₃', '4': '₄',
	'5': '₅', '6': '₆', '7': '₇', '8': '₈', '9': '₉',
	'+': '₊', '-': '₋', '−': '₋', '=': '₌', '(': '₍', ')': '₎',
}

func formatFallbackScript(prefix, txt string) string {
	if utf8.RuneCountInString(txt) == 1 {
		return prefix + txt
	}
	return prefix + "(" + txt + ")"
}

func tryMapScriptString(s string, table map[rune]rune) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", false
	}
	var b strings.Builder
	for _, r := range s {
		mr, ok := table[r]
		if !ok {
			return "", false
		}
		b.WriteRune(mr)
	}
	return b.String(), true
}

func normalizeInlineMathText(raw string) (text string, bold, italic, mono bool) {
	var b strings.Builder
	for _, r := range raw {
		switch {
		case r == '‖':
			b.WriteString("||")
		case r == '∶' || r == '≔':
			if r == '≔' {
				b.WriteString(":=")
			} else {
				b.WriteByte(':')
			}
		case r >= 0x1D400 && r <= 0x1D419: // Bold A-Z
			b.WriteRune('A' + (r - 0x1D400))
			bold = true
		case r >= 0x1D41A && r <= 0x1D433: // Bold a-z
			b.WriteRune('a' + (r - 0x1D41A))
			bold = true
		case r >= 0x1D7CE && r <= 0x1D7D7: // Bold 0-9
			b.WriteRune('0' + (r - 0x1D7CE))
			bold = true
		case r >= 0x1D434 && r <= 0x1D44D: // Italic A-Z
			b.WriteRune('A' + (r - 0x1D434))
			italic = true
		case r == 0x210E: // Italic h
			b.WriteByte('h')
			italic = true
		case r >= 0x1D44E && r <= 0x1D467: // Italic a-z
			b.WriteRune('a' + (r - 0x1D44E))
			italic = true
		case r >= 0x1D468 && r <= 0x1D481: // Bold Italic A-Z
			b.WriteRune('A' + (r - 0x1D468))
			bold, italic = true, true
		case r >= 0x1D482 && r <= 0x1D49B: // Bold Italic a-z
			b.WriteRune('a' + (r - 0x1D482))
			bold, italic = true, true
		case r >= 0x1D670 && r <= 0x1D689: // Monospace A-Z
			b.WriteRune('A' + (r - 0x1D670))
			mono = true
		case r >= 0x1D68A && r <= 0x1D6A3: // Monospace a-z
			b.WriteRune('a' + (r - 0x1D68A))
			mono = true
		case r >= 0x1D7F6 && r <= 0x1D7FF: // Monospace 0-9
			b.WriteRune('0' + (r - 0x1D7F6))
			mono = true
		case r == 'ℂ':
			b.WriteByte('C')
			bold = true
		case r == 'ℍ':
			b.WriteByte('H')
			bold = true
		case r == 'ℕ':
			b.WriteByte('N')
			bold = true
		case r == 'ℙ':
			b.WriteByte('P')
			bold = true
		case r == 'ℚ':
			b.WriteByte('Q')
			bold = true
		case r == 'ℝ':
			b.WriteByte('R')
			bold = true
		case r == 'ℤ':
			b.WriteByte('Z')
			bold = true
		case r >= 0x1D538 && r <= 0x1D551: // Double-struck A-Z
			b.WriteRune('A' + (r - 0x1D538))
			bold = true
		case r >= 0x1D552 && r <= 0x1D56B: // Double-struck a-z
			b.WriteRune('a' + (r - 0x1D552))
			bold = true
		case r == 'ℬ':
			b.WriteByte('B')
			italic = true
		case r == 'ℰ':
			b.WriteByte('E')
			italic = true
		case r == 'ℱ':
			b.WriteByte('F')
			italic = true
		case r == 'ℋ':
			b.WriteByte('H')
			italic = true
		case r == 'ℐ':
			b.WriteByte('I')
			italic = true
		case r == 'ℒ':
			b.WriteByte('L')
			italic = true
		case r == 'ℳ':
			b.WriteByte('M')
			italic = true
		case r == 'ℛ':
			b.WriteByte('R')
			italic = true
		case r >= 0x1D49C && r <= 0x1D4B5: // Script A-Z
			b.WriteRune('A' + (r - 0x1D49C))
			italic = true
		case r >= 0x1D4B6 && r <= 0x1D4CF: // Script a-z
			b.WriteRune('a' + (r - 0x1D4B6))
			italic = true
		case r >= 0x1D504 && r <= 0x1D51C: // Fraktur A-Z
			b.WriteRune('A' + (r - 0x1D504))
			bold = true
		case r >= 0x1D51E && r <= 0x1D537: // Fraktur a-z
			b.WriteRune('a' + (r - 0x1D51E))
			bold = true
		default:
			b.WriteRune(r)
		}
	}
	return b.String(), bold, italic, mono
}

func isTightMathFenceOrPunct(op string) (isPrefix, isPostfix bool) {
	switch op {
	case "(", "[", "{", "⟨", "⌈", "⌊", "⌜", "⌞":
		return true, false
	case ")", "]", "}", "⟩", "⌉", "⌋", "⌝", "⌟", ",", ";", ":", "!", "?", "′", "″", "‴", "⁗", "%", "°":
		return false, true
	case "|", "‖", "||", "/", `\`:
		return true, true
	}
	return false, false
}

func (w *blockExtractor) appendInlineMathSpans(n *node, parentSt style, out *[]Span, ids *[]string) {
	if n == nil {
		return
	}
	if n.fragment != "" {
		// Every span of a fragment's formula names the fragment.
		start := len(*out)
		defer func() {
			for i := start; i < len(*out); i++ {
				(*out)[i].Fragment = n.fragment
			}
		}()
	}
	s := w.d.styled(n, parentSt)
	if s.display == "none" {
		return
	}
	if id := anchorName(n); id != "" {
		*ids = append(*ids, id)
	}
	if s.hidden {
		return
	}

	makeSpan := func(txt string, italic bool) Span {
		normTxt, mBold, mItalic, mMono := normalizeInlineMathText(txt)
		return Span{
			Text:          normTxt,
			Size:          max(1, parentSt.size),
			Bold:          s.bold || mBold,
			Italic:        italic || s.italic || mItalic,
			Monospace:     s.mono || mMono,
			Underline:     s.underline,
			Strike:        s.strike,
			Accent:        s.linkID != 0 && !s.explicitFg,
			ExplicitColor: s.explicitFg,
			Color:         s.fg,
			Href:          w.hrefs[s.linkID],
		}
	}

	collectPlain := func(sub *node, st style) string {
		var tmp []Span
		var subIDs []string
		w.appendInlineMathSpans(sub, st, &tmp, &subIDs)
		*ids = append(*ids, subIDs...)
		var sb strings.Builder
		for _, sp := range tmp {
			sb.WriteString(sp.Text)
		}
		return strings.TrimSpace(sb.String())
	}

	visibleMathKids := func(cur *node, st style) []*node {
		var kids []*node
		for _, c := range cur.children {
			if c.tag == "" || c.pseudo != "" {
				continue
			}
			cs := w.d.styled(c, st)
			if cs.display == "none" {
				continue
			}
			kids = append(kids, c)
		}
		return kids
	}

	if !n.mathNS {
		for _, c := range n.children {
			if c.tag == "" {
				txt := collapseSpaces(cleanText(c.text))
				if txt != "" {
					*out = append(*out, makeSpan(txt, false))
				}
				continue
			}
			w.appendInlineMathSpans(c, s, out, ids)
		}
		return
	}

	switch n.tag {
	case "mi":
		raw, simple := tokenSimpleTextOnly(n)
		if !simple {
			for _, c := range n.children {
				w.appendInlineMathSpans(c, s, out, ids)
			}
			return
		}
		if raw == "" {
			return
		}
		r, rw := utf8.DecodeRuneInString(raw)
		isSingleASCII := rw == len(raw) && ((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z'))
		upright := asciiEqualFold(n.attrs["mathvariant"], "normal")
		*out = append(*out, makeSpan(raw, isSingleASCII && !upright))

	case "mn", "mtext", "ms":
		raw, simple := tokenSimpleTextOnly(n)
		if !simple {
			for _, c := range n.children {
				w.appendInlineMathSpans(c, s, out, ids)
			}
			return
		}
		txt := strings.ReplaceAll(raw, "\u00A0", " ")
		if n.tag == "ms" {
			txt = `"` + txt + `"`
		}
		if txt != "" {
			*out = append(*out, makeSpan(txt, false))
		}

	case "mspace":
		if wAttr := strings.TrimSpace(n.attrs["width"]); wAttr != "" && !strings.HasPrefix(wAttr, "0") && !strings.HasPrefix(wAttr, "-") {
			*out = append(*out, makeSpan(" ", false))
		}

	case "mo":
		raw, _ := tokenSimpleTextOnly(n)
		if raw == "" {
			return
		}
		r, rw := utf8.DecodeRuneInString(raw)
		if rw == len(raw) && r >= 0x2061 && r <= 0x2064 {
			return
		}
		isPre, isPost := isTightMathFenceOrPunct(raw)
		form := strings.ToLower(strings.TrimSpace(n.attrs["form"]))
		switch {
		case isPre && isPost:
			*out = append(*out, makeSpan(raw, false))
		case isPre || form == "prefix":
			*out = append(*out, makeSpan(raw, false))
		case isPost:
			if raw == "," || raw == ";" || raw == ":" {
				*out = append(*out, makeSpan(raw+" ", false))
			} else {
				*out = append(*out, makeSpan(raw, false))
			}
		default:
			*out = append(*out, makeSpan(" "+raw+" ", false))
		}

	case "mfrac":
		kids := visibleMathKids(n, s)
		if len(kids) == 2 {
			numTxt := collectPlain(kids[0], s)
			denTxt := collectPlain(kids[1], s)
			if strings.HasPrefix(strings.TrimSpace(n.attrs["linethickness"]), "0") {
				*out = append(*out, makeSpan("("+numTxt+" / "+denTxt+")", false))
				return
			}
			if strings.ContainsAny(numTxt, " +-−") {
				numTxt = "(" + numTxt + ")"
			}
			if strings.ContainsAny(denTxt, " +-−") {
				denTxt = "(" + denTxt + ")"
			}
			*out = append(*out, makeSpan(numTxt+"/"+denTxt, false))
			return
		}
		for _, k := range kids {
			w.appendInlineMathSpans(k, s, out, ids)
		}

	case "msqrt":
		var inner []Span
		for _, k := range visibleMathKids(n, s) {
			w.appendInlineMathSpans(k, s, &inner, ids)
		}
		var sb strings.Builder
		for _, sp := range inner {
			sb.WriteString(sp.Text)
		}
		rad := strings.TrimSpace(sb.String())
		if utf8.RuneCountInString(rad) <= 1 {
			*out = append(*out, makeSpan("√"+rad, false))
		} else {
			*out = append(*out, makeSpan("√("+rad+")", false))
		}

	case "mroot":
		kids := visibleMathKids(n, s)
		if len(kids) == 2 {
			rad := collectPlain(kids[0], s)
			deg := collectPlain(kids[1], s)
			sym := "√"
			switch deg {
			case "3":
				sym = "∛"
			case "4":
				sym = "∜"
			default:
				if sup, ok := tryMapScriptString(deg, unicodeSuperscripts); ok {
					sym = sup + "√"
				} else {
					sym = "root(" + deg + ", "
					*out = append(*out, makeSpan(sym+rad+")", false))
					return
				}
			}
			if utf8.RuneCountInString(rad) <= 1 {
				*out = append(*out, makeSpan(sym+rad, false))
			} else {
				*out = append(*out, makeSpan(sym+"("+rad+")", false))
			}
			return
		}
		for _, k := range kids {
			w.appendInlineMathSpans(k, s, out, ids)
		}

	case "msub", "msup", "msubsup", "munder", "mover", "munderover":
		kids := visibleMathKids(n, s)
		if len(kids) >= 2 {
			w.appendInlineMathSpans(kids[0], s, out, ids)
			if n.tag == "msub" || n.tag == "munder" {
				subTxt := collectPlain(kids[1], s)
				if mapped, ok := tryMapScriptString(subTxt, unicodeSubscripts); ok {
					*out = append(*out, makeSpan(mapped, false))
				} else if subTxt != "" {
					*out = append(*out, makeSpan(formatFallbackScript("_", subTxt), false))
				}
				return
			}
			if n.tag == "msup" || n.tag == "mover" {
				supTxt := collectPlain(kids[1], s)
				if n.tag == "mover" && (supTxt == "ˆ" || supTxt == "^") {
					*out = append(*out, makeSpan("\u0302", false))
					return
				}
				if mapped, ok := tryMapScriptString(supTxt, unicodeSuperscripts); ok {
					*out = append(*out, makeSpan(mapped, false))
				} else if supTxt != "" {
					*out = append(*out, makeSpan(formatFallbackScript("^", supTxt), false))
				}
				return
			}
			if len(kids) >= 3 {
				subTxt := collectPlain(kids[1], s)
				supTxt := collectPlain(kids[2], s)
				if mappedSub, ok := tryMapScriptString(subTxt, unicodeSubscripts); ok {
					*out = append(*out, makeSpan(mappedSub, false))
				} else if subTxt != "" {
					*out = append(*out, makeSpan(formatFallbackScript("_", subTxt), false))
				}
				if mappedSup, ok := tryMapScriptString(supTxt, unicodeSuperscripts); ok {
					*out = append(*out, makeSpan(mappedSup, false))
				} else if supTxt != "" {
					*out = append(*out, makeSpan(formatFallbackScript("^", supTxt), false))
				}
				return
			}
		}
		for _, k := range kids {
			w.appendInlineMathSpans(k, s, out, ids)
		}

	case "mtable":
		var rows []string
		for _, r := range visibleMathKids(n, s) {
			if r.tag != "mtr" {
				continue
			}
			rs := w.d.styled(r, s)
			var cells []string
			for _, c := range visibleMathKids(r, rs) {
				cells = append(cells, collectPlain(c, rs))
			}
			rows = append(rows, strings.Join(cells, ", "))
		}
		*out = append(*out, makeSpan("["+strings.Join(rows, "; ")+"]", false))

	default:
		for _, k := range visibleMathKids(n, s) {
			w.appendInlineMathSpans(k, s, out, ids)
		}
	}
}
