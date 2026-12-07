package document

import (
	"image/color"
	"math"
	"strconv"
	"strings"

	"golang.org/x/image/font/sfnt"
)

func normalizeDisplayValue(raw string) (string, bool) {
	v := asciiLower(trimASCIIWhitespace(raw))
	fields := strings.Fields(v)
	switch len(fields) {
	case 1:
		switch fields[0] {
		case "none", "contents", "block", "inline", "inline-block", "flex", "inline-flex", "grid", "inline-grid", "table", "inline-table", "table-row", "table-cell":
			return fields[0], true
		case "math":
			return "block math", true
		case "-webkit-box":
			return "block", true
		case "-webkit-inline-box":
			return "inline-block", true
		}
	case 2:
		a, b := fields[0], fields[1]
		if (a == "block" && b == "math") || (a == "math" && b == "block") {
			return "block math", true
		}
		if (a == "inline" && b == "math") || (a == "math" && b == "inline") {
			return "inline math", true
		}
		if (a == "block" && b == "flow") || (a == "flow" && b == "block") {
			return "block", true
		}
		if (a == "inline" && b == "flow") || (a == "flow" && b == "inline") {
			return "inline", true
		}
		if (a == "block" && b == "table") || (a == "table" && b == "block") {
			return "table", true
		}
		if (a == "inline" && b == "table") || (a == "table" && b == "inline") {
			return "inline-table", true
		}
		if (a == "block" && b == "flex") || (a == "flex" && b == "block") {
			return "flex", true
		}
		if (a == "inline" && b == "flex") || (a == "flex" && b == "inline") {
			return "inline-flex", true
		}
		if (a == "block" && b == "grid") || (a == "grid" && b == "block") {
			return "grid", true
		}
		if (a == "inline" && b == "grid") || (a == "grid" && b == "inline") {
			return "inline-grid", true
		}
	}
	return "", false
}

// normalizeElementDisplay implements MathML Core §4.1 & CSS Display 3 Appendix B
// computed display value rules for MathML and non-MathML elements.
func normalizeElementDisplay(n *node, norm string) string {
	if n != nil && n.mathNS {
		if norm == "contents" {
			return "none"
		}
		switch n.tag {
		case "mtable":
			if norm == "block math" {
				return "table"
			}
			if norm == "inline math" {
				return "inline-table"
			}
		case "mtr":
			if norm == "block math" || norm == "inline math" {
				return "table-row"
			}
		case "mtd":
			if norm == "block math" || norm == "inline math" {
				return "table-cell"
			}
		}
		return norm
	}
	switch norm {
	case "block math":
		return "block"
	case "inline math":
		return "inline"
	case "contents":
		return "inline"
	}
	return norm
}

func parseMathDepthValue(raw string, inheritedDepth int, inheritedMathStyle string) (int, bool) {
	v := asciiLower(trimASCIIWhitespace(raw))
	if v == "" {
		return 0, false
	}
	for i := 0; i < len(v); i++ {
		if v[i] >= 0x80 {
			return 0, false
		}
	}
	if v == "auto-add" {
		if inheritedMathStyle == "compact" {
			return clampMathDepth(inheritedDepth + 1), true
		}
		return clampMathDepth(inheritedDepth), true
	}
	if strings.HasPrefix(v, "add(") && strings.HasSuffix(v, ")") {
		inner := trimASCIIWhitespace(v[4 : len(v)-1])
		n, ok := parseCSSInteger(inner, true)
		if !ok {
			return 0, false
		}
		return clampMathDepth(inheritedDepth + n), true
	}
	n, ok := parseCSSInteger(v, true)
	if !ok {
		return 0, false
	}
	return clampMathDepth(n), true
}

// parseScriptLevelAttr implements MathML Core §2.1.6 (+<U>, -<U>, or <U> where <U> is unsigned-integer).
func parseScriptLevelAttr(raw string, inheritedDepth int) (int, bool) {
	v := trimASCIIWhitespace(raw)
	if v == "" {
		return 0, false
	}
	sign := 0
	if v[0] == '+' {
		sign = 1
		v = v[1:]
	} else if v[0] == '-' {
		sign = -1
		v = v[1:]
	}
	u, ok := parseCSSInteger(v, false)
	if !ok {
		return 0, false
	}
	if sign == 1 {
		return clampMathDepth(inheritedDepth + u), true
	}
	if sign == -1 {
		return clampMathDepth(inheritedDepth - u), true
	}
	return clampMathDepth(u), true
}

func parseCSSInteger(s string, allowSign bool) (int, bool) {
	if s == "" || len(s) > 12 {
		return 0, false
	}
	i := 0
	if allowSign && (s[0] == '+' || s[0] == '-') {
		i = 1
	}
	if i >= len(s) {
		return 0, false
	}
	for ; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, false
	}
	return n, true
}

func clampMathDepth(d int) int {
	return max(-100, min(100, d))
}

// mathChildIndexMatters reports the parents whose Appendix A rules in
// applyMathMLUARules depend on a child's position.
func mathChildIndexMatters(parentTag string) bool {
	switch parentTag {
	case "semantics", "maction", "mfrac", "mroot", "msub", "msubsup", "msup", "munder", "mover", "munderover", "mmultiscripts":
		return true
	}
	return false
}

// mathElementChildIndex1 is n's 1-based position among its element siblings
// and whether an mprescripts precedes it, recorded when siblings are linked.
// A node never linked is the first, as it has no previous sibling.
func mathElementChildIndex1(n *node) (idx int, afterPrescripts bool) {
	return max(1, n.elemIndex), n.afterPrescripts
}

// applyMathMLUARules applies all normative rules from MathML Core Appendix A.
func applyMathMLUARules(n *node, parent style, s *style, rawBW *[4]int, uaFontSizeMath *bool, uaPaddingInline *cssLength, hasUAPaddingInline *bool) {
	parentStyle := parent.mathStyle
	if parentStyle == "" {
		parentStyle = "normal"
	}
	parentShift := parent.mathShift
	if parentShift == "" {
		parentShift = "normal"
	}

	// Universal MathML rules: * { font-size: math; display: block math; writing-mode: horizontal-tb !important; }
	s.inMath = true
	*uaFontSizeMath = true
	s.display = "block math"
	mathDepthSpec := ""

	switch n.tag {
	case "math":
		s.direction = "ltr"
		s.textIndent = cssLength{}
		s.letterSpacing = 0
		s.lineMode = 0
		s.wordSpacing = 0
		s.family = "math"
		s.mono = false
		*uaFontSizeMath = false // font-size: inherit
		s.italic = false
		s.bold = false
		s.display = "inline math"
		s.mathShift = "normal"
		s.mathStyle = "compact"
		s.mathDepth = 0
		dispAttr := n.attrs["display"]
		if asciiEqualFold(dispAttr, "block") {
			s.display = "block math"
			s.mathStyle = "normal"
		} else if asciiEqualFold(dispAttr, "inline") {
			s.display = "inline math"
			s.mathStyle = "compact"
		}
	case "merror":
		if n.fragment != "" {
			// A MathFragment brings no styling of its own: its merror is a
			// plain mrow (no border, background or terminal frame) unless
			// host CSS styles it.
			break
		}
		*rawBW = [4]int{1, 1, 1, 1}
		s.borderStyle = [4]string{"solid", "solid", "solid", "solid"}
		red := color.RGBA{255, 0, 0, 255}
		s.border = [4]color.RGBA{red, red, red, red}
		s.borderSet = [4]bool{true, true, true, true}
		s.bg = color.RGBA{255, 255, 224, 255} // lightYellow
	case "mphantom":
		s.hidden = true
	case "mi":
		s.textTransform = "math-auto"
	case "mtable":
		s.display = "inline-table"
		s.mathStyle = "compact"
	case "mtr":
		s.display = "table-row"
	case "mtd":
		s.display = "table-cell"
		s.align = "center"
		s.padding = [4]cssLength{
			{value: 0.5, unit: lengthEX},
			{value: 0.4, unit: lengthEM},
			{value: 0.5, unit: lengthEX},
			{value: 0.4, unit: lengthEM},
		}
	case "mfrac":
		*uaPaddingInline = px(1)
		*hasUAPaddingInline = true
	case "mroot", "msqrt":
		s.mathShift = "compact"
	}

	if n.parent != nil && n.parent.mathNS && mathChildIndexMatters(n.parent.tag) {
		// Only the parents whose rules depend on the child's position.
		childIdx, afterPrescripts := mathElementChildIndex1(n)
		switch n.parent.tag {
		case "semantics", "maction":
			if childIdx > 1 {
				s.display = "none"
			}
		case "mfrac":
			mathDepthSpec = "auto-add"
			s.mathStyle = "compact"
			if childIdx == 2 {
				s.mathShift = "compact"
			}
		case "mroot":
			if childIdx > 1 {
				mathDepthSpec = "add(2)"
				s.mathStyle = "compact"
			}
		case "msub", "msubsup":
			if childIdx > 1 {
				mathDepthSpec = "add(1)"
				s.mathStyle = "compact"
			}
			if childIdx == 2 {
				s.mathShift = "compact"
			}
		case "msup":
			if childIdx > 1 {
				mathDepthSpec = "add(1)"
				s.mathStyle = "compact"
			}
		case "munder":
			if childIdx > 1 {
				mathDepthSpec = "add(1)"
				s.mathStyle = "compact"
			}
			if childIdx == 2 && asciiEqualFold(n.parent.attrs["accentunder"], "true") {
				*uaFontSizeMath = false
			}
		case "mover":
			if childIdx > 1 {
				mathDepthSpec = "add(1)"
				s.mathStyle = "compact"
			}
			if asciiEqualFold(n.parent.attrs["accent"], "true") {
				if childIdx == 1 {
					s.mathShift = "compact"
				} else if childIdx == 2 {
					*uaFontSizeMath = false
				}
			}
		case "munderover":
			if childIdx > 1 {
				mathDepthSpec = "add(1)"
				s.mathStyle = "compact"
			}
			if asciiEqualFold(n.parent.attrs["accentunder"], "true") && childIdx == 2 {
				*uaFontSizeMath = false
			}
			if asciiEqualFold(n.parent.attrs["accent"], "true") {
				if childIdx == 1 {
					s.mathShift = "compact"
				} else if childIdx == 3 {
					*uaFontSizeMath = false
				}
			}
		case "mmultiscripts":
			if childIdx > 1 {
				mathDepthSpec = "add(1)"
				s.mathStyle = "compact"
			}
			if childIdx%2 == 0 {
				s.mathShift = "compact"
			}
			if afterPrescripts {
				if childIdx%2 == 1 {
					s.mathShift = "compact"
				} else {
					s.mathShift = parentShift
				}
			}
		}
	}

	if mathDepthSpec != "" {
		if dVal, ok := parseMathDepthValue(mathDepthSpec, parent.mathDepth, parentStyle); ok {
			s.mathDepth = dVal
		}
	}
}

func applyMathMLPresentationalHints(n *node, parent style, s *style, fgInherited *bool, presMathSize *cssLength, hasPresMathSize *bool) {
	if dirVal, ok := n.attrs["dir"]; ok {
		if asciiEqualFold(dirVal, "rtl") {
			s.direction = "rtl"
		} else if asciiEqualFold(dirVal, "ltr") {
			s.direction = "ltr"
		}
	}
	if mc, ok := n.attrs["mathcolor"]; ok {
		if c, valid := cssColor(trimASCIIWhitespace(mc), parent.fg); valid {
			s.fg = c
			s.explicitFg = true
			*fgInherited = !asciiEqualFold(trimASCIIWhitespace(mc), "currentcolor")
		}
	}
	if mbg, ok := n.attrs["mathbackground"]; ok {
		if c, valid := cssColor(trimASCIIWhitespace(mbg), s.fg); valid {
			s.bg = c
		}
	}
	if msz, ok := n.attrs["mathsize"]; ok {
		if l, valid := parseStrictLength(msz, false, true); valid {
			*presMathSize = l
			*hasPresMathSize = true
		}
	}
	if ds, ok := n.attrs["displaystyle"]; ok {
		if asciiEqualFold(ds, "true") {
			s.mathStyle = "normal"
		} else if asciiEqualFold(ds, "false") {
			s.mathStyle = "compact"
		}
	}
	if sl, ok := n.attrs["scriptlevel"]; ok {
		if dVal, valid := parseScriptLevelAttr(sl, parent.mathDepth); valid {
			s.mathDepth = dVal
		}
	}
	switch n.tag {
	case "mi":
		if mv, ok := n.attrs["mathvariant"]; ok && asciiEqualFold(mv, "normal") {
			s.textTransform = ""
		}
	case "mspace":
		if wAttr, ok := n.attrs["width"]; ok {
			if wl, valid := parseStrictLength(wAttr, true, false); valid {
				if wl.value < 0 && wl.expr == nil {
					wl.value = 0
				}
				s.width = wl
			}
		}
		hLen, hValid := parseStrictLength(n.attrs["height"], true, false)
		dLen, dValid := parseStrictLength(n.attrs["depth"], true, false)
		if hValid && dValid {
			comb := "calc(" + trimASCIIWhitespace(n.attrs["height"]) + " + " + trimASCIIWhitespace(n.attrs["depth"]) + ")"
			if cl, ok := parseStrictLength(comb, true, false); ok {
				s.height = cl
			}
		} else if hValid {
			if hLen.value < 0 && hLen.expr == nil {
				hLen.value = 0
			}
			s.height = hLen
		} else if dValid {
			if dLen.value < 0 && dLen.expr == nil {
				dLen.value = 0
			}
			s.height = dLen
		}
	case "mpadded":
		if wAttr, ok := n.attrs["width"]; ok {
			if wl, valid := parseStrictLength(wAttr, true, false); valid {
				if wl.value < 0 && wl.expr == nil {
					wl.value = 0
				}
				s.width = wl
			}
		}
	}
}

func resolveAuthorMathProps(n *node, parent style, values map[string]string, s *style) {
	parentDir := parent.direction
	if parentDir == "" {
		parentDir = "ltr"
	}
	parentStyle := parent.mathStyle
	if parentStyle == "" {
		parentStyle = "normal"
	}
	parentShift := parent.mathShift
	if parentShift == "" {
		parentShift = "normal"
	}
	if dv, ok := values["direction"]; ok {
		if isCSSKeyword(dv) {
			if resolveCSSKeyword("direction", dv) == "inherit" {
				s.direction = parentDir
			} else {
				s.direction = "ltr"
			}
		} else if ld := asciiLower(dv); ld == "ltr" || ld == "rtl" {
			s.direction = ld
		}
	}
	if msv, ok := values["math-style"]; ok {
		if isCSSKeyword(msv) {
			if resolveCSSKeyword("math-style", msv) == "inherit" {
				s.mathStyle = parentStyle
			} else {
				s.mathStyle = "normal"
			}
		} else if lm := asciiLower(msv); lm == "normal" || lm == "compact" {
			s.mathStyle = lm
		}
	}
	if msh, ok := values["math-shift"]; ok {
		if isCSSKeyword(msh) {
			if resolveCSSKeyword("math-shift", msh) == "inherit" {
				s.mathShift = parentShift
			} else {
				s.mathShift = "normal"
			}
		} else if lm := asciiLower(msh); lm == "normal" || lm == "compact" {
			s.mathShift = lm
		}
	}
	if mdv, ok := values["math-depth"]; ok {
		if isCSSKeyword(mdv) {
			if resolveCSSKeyword("math-depth", mdv) == "inherit" {
				s.mathDepth = parent.mathDepth
			} else {
				s.mathDepth = 0
			}
		} else if dVal, valid := parseMathDepthValue(mdv, parent.mathDepth, parentStyle); valid {
			s.mathDepth = dVal
		}
	}
	_ = n
}

func applyRTLLogicalOverrides(values map[string]string, s *style, rawBW *[4]int, computePropLen func(cssLength) cssLength) {
	if mis, hasIS := values["\x02margin-is"]; hasIS {
		if l, ok := parseInset(mis); ok {
			s.margin[1] = l
			if _, hasLeft := values["\x02margin-ie"]; !hasLeft {
				s.margin[3] = cssLength{}
			}
		}
	}
	if mie, hasIE := values["\x02margin-ie"]; hasIE {
		if l, ok := parseInset(mie); ok {
			s.margin[3] = l
			if _, hasIS := values["\x02margin-is"]; !hasIS {
				s.margin[1] = cssLength{}
			}
		}
	}
	if pis, hasIS := values["\x02padding-is"]; hasIS {
		if l, ok := parseLength(pis, false, false); ok {
			s.padding[1] = l
			if _, hasIE := values["\x02padding-ie"]; !hasIE {
				s.padding[3] = cssLength{}
			}
		}
	}
	if pie, hasIE := values["\x02padding-ie"]; hasIE {
		if l, ok := parseLength(pie, false, false); ok {
			s.padding[3] = l
			if _, hasIS := values["\x02padding-is"]; !hasIS {
				s.padding[1] = cssLength{}
			}
		}
	}
	if bisW, hasIS := values["\x02bis-width"]; hasIS {
		if l, ok := borderWidth(bisW); ok {
			bw := computePropLen(l).resolve(0, 512)
			if bw == 0 && l.value > 0 {
				bw = 1
			}
			rawBW[1] = bw
			if _, hasIE := values["\x02bie-width"]; !hasIE {
				rawBW[3] = 3
			}
		}
	}
	if bieW, hasIE := values["\x02bie-width"]; hasIE {
		if l, ok := borderWidth(bieW); ok {
			bw := computePropLen(l).resolve(0, 512)
			if bw == 0 && l.value > 0 {
				bw = 1
			}
			rawBW[3] = bw
			if _, hasIS := values["\x02bis-width"]; !hasIS {
				rawBW[1] = 3
			}
		}
	}
	if bisS, hasIS := values["\x02bis-style"]; hasIS {
		s.borderStyle[1] = strings.ToLower(bisS)
		if _, hasIE := values["\x02bie-style"]; !hasIE {
			s.borderStyle[3] = "none"
		}
	}
	if bieS, hasIE := values["\x02bie-style"]; hasIE {
		s.borderStyle[3] = strings.ToLower(bieS)
		if _, hasIS := values["\x02bis-style"]; !hasIS {
			s.borderStyle[1] = "none"
		}
	}
	if bisC, hasIS := values["\x02bis-color"]; hasIS {
		if c, ok := cssColor(bisC, s.fg); ok {
			s.border[1], s.borderSet[1] = c, true
			if _, hasIE := values["\x02bie-color"]; !hasIE {
				s.border[3], s.borderSet[3] = color.RGBA{}, false
			}
		}
	}
	if bieC, hasIE := values["\x02bie-color"]; hasIE {
		if c, ok := cssColor(bieC, s.fg); ok {
			s.border[3], s.borderSet[3] = c, true
			if _, hasIS := values["\x02bis-color"]; !hasIS {
				s.border[1], s.borderSet[1] = color.RGBA{}, false
			}
		}
	}
}

func resolveMathFontSizeLength(l cssLength, parentFS float64, rootSize, rootLine, parentLine, vw, vh int, parentMF *mathFont) float64 {
	fs := parentFS
	if fs <= 0 {
		fs = 16
	}
	rl := rootLine
	if rl <= 0 {
		rl = normalLine(rootSize)
	}
	pl := parentLine
	if pl <= 0 {
		pl = normalLine(int(math.Round(fs)))
	}
	cl := computeMathLengthWithMetrics(l, fs, float64(rootSize), float64(pl), float64(rl), vw, vh, parentMF)
	var pxVal float64
	if cl.expr != nil {
		pxVal = cl.expr.eval(fs)
	} else if cl.unit == lengthPercent {
		pxVal = cl.value * fs / 100.0
	} else if cl.unit == lengthPX {
		pxVal = cl.value
	}
	return max(0, min(1024, pxVal))
}

func (s style) computeMathLen(l cssLength, mf *mathFont) cssLength {
	fs := s.mathFontSize
	if fs <= 0 {
		fs = float64(s.size)
	}
	rl := s.rootLine
	if rl <= 0 {
		rl = normalLine(s.rootSize)
	}
	lh := s.line
	if lh <= 0 {
		lh = normalLine(s.size)
	}
	return computeMathLengthWithMetrics(l, fs, float64(s.rootSize), float64(lh), float64(rl), s.vw, s.vh, mf)
}

func computeMathLengthWithMetrics(l cssLength, fs, rootFS, lh, rlh float64, vw, vh int, mf *mathFont) cssLength {
	if vw <= 0 {
		vw = 800
	}
	if vh <= 0 {
		vh = 600
	}
	// Font-relative units read glyphs through a scratch buffer, a few KiB that
	// only they need: every math element computes several lengths.
	var buf *sfnt.Buffer
	unitScale := func(u lengthUnit) (float64, bool) {
		switch u {
		case lengthEX, lengthCH, lengthCAP, lengthIC:
			if buf == nil {
				buf = new(sfnt.Buffer)
			}
		}
		switch u {
		case lengthEM:
			return fs, true
		case lengthREM:
			return rootFS, true
		case lengthEX:
			return mf.exUnit(buf, fs), true
		case lengthCH:
			return mf.chUnit(buf, fs), true
		case lengthCAP:
			return mf.capUnit(buf, fs), true
		case lengthIC:
			return mf.icUnit(buf, fs), true
		case lengthLH:
			return lh, true
		case lengthRLH:
			return rlh, true
		case lengthVW:
			return float64(vw) / 100.0, true
		case lengthVH:
			return float64(vh) / 100.0, true
		case lengthVMin:
			return float64(min(vw, vh)) / 100.0, true
		case lengthVMax:
			return float64(max(vw, vh)) / 100.0, true
		}
		return 1, false
	}
	var convertNode func(*cssMathNode) *cssMathNode
	convertNode = func(n *cssMathNode) *cssMathNode {
		if n == nil {
			return nil
		}
		if n.kind == mathDimension {
			cp := *n
			if mul, ok := unitScale(cp.unit); ok {
				cp.val *= mul
				cp.unit = lengthPX
			}
			return &cp
		}
		if len(n.args) == 0 {
			return n
		}
		cp := *n
		cp.args = make([]*cssMathNode, len(n.args))
		for i, a := range n.args {
			cp.args[i] = convertNode(a)
		}
		return &cp
	}
	if l.expr != nil {
		ce := convertNode(l.expr)
		if !ce.hasPercent() {
			return cssLength{value: ce.eval(0), unit: lengthPX}
		}
		return cssLength{unit: lengthPercent, expr: ce}
	}
	if mul, ok := unitScale(l.unit); ok {
		l.value *= mul
		l.unit = lengthPX
	}
	return l
}
