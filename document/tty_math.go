package document

import (
	"context"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

const (
	maxTTYMathDepth     = 64
	maxTTYMathNodes     = 8192
	maxTTYMathBoxHeight = 128
	maxTTYMathTableCols = 32
	maxTTYMathTableRows = 64
)

var ttyInlineSuperscripts = map[rune]rune{
	'0': '⁰', '1': '¹', '2': '²', '3': '³', '4': '⁴',
	'5': '⁵', '6': '⁶', '7': '⁷', '8': '⁸', '9': '⁹',
	'+': '⁺', '-': '⁻', '−': '⁻', '=': '⁼', '(': '⁽', ')': '⁾',
	'i': 'ⁱ', 'n': 'ⁿ', '′': '′', '″': '″', '‴': '‴', '⁗': '⁗',
}

var ttyInlineSubscripts = map[rune]rune{
	'0': '₀', '1': '₁', '2': '₂', '3': '₃', '4': '₄',
	'5': '₅', '6': '₆', '7': '₇', '8': '₈', '9': '₉',
	'+': '₊', '-': '₋', '−': '₋', '=': '₌', '(': '₍', ')': '₎',
	'a': 'ₐ', 'e': 'ₑ', 'h': 'ₕ', 'i': 'ᵢ', 'j': 'ⱼ',
	'k': 'ₖ', 'l': 'ₗ', 'm': 'ₘ', 'n': 'ₙ', 'o': 'ₒ',
	'p': 'ₚ', 'r': 'ᵣ', 's': 'ₛ', 't': 'ₜ', 'u': 'ᵤ',
	'v': 'ᵥ', 'x': 'ₓ',
}

// In 2D display mode, single-line Unicode superscripts are used for numeric/sign/prime
// powers on height-1 bases (e.g. b², 10⁻³, f′), while letter/compound exponents (e.g. e^(iπ), e^x)
// elevate onto row baseline-1 for genuine 2D mathematical layout.
var ttyDisplaySuperscripts = map[rune]rune{
	'0': '⁰', '1': '¹', '2': '²', '3': '³', '4': '⁴',
	'5': '⁵', '6': '⁶', '7': '⁷', '8': '⁸', '9': '⁹',
	'+': '⁺', '-': '⁻', '−': '⁻', '′': '′', '″': '″', '‴': '‴', '⁗': '⁗',
}

var mathGreekBlockRunes = [58]rune{
	'Α', 'Β', 'Γ', 'Δ', 'Ε', 'Ζ', 'Η', 'Θ', 'Ι', 'Κ', 'Λ', 'Μ', 'Ν',
	'Ξ', 'Ο', 'Π', 'Ρ', 'Θ', 'Σ', 'Τ', 'Υ', 'Φ', 'Χ', 'Ψ', 'Ω', '∇',
	'α', 'β', 'γ', 'δ', 'ε', 'ζ', 'η', 'θ', 'ι', 'κ', 'λ', 'μ', 'ν',
	'ξ', 'ο', 'π', 'ρ', 'ς', 'σ', 'τ', 'υ', 'φ', 'χ', 'ψ', 'ω', '∂',
	'ϵ', 'ϑ', 'ϰ', 'ϕ', 'ϱ', 'ϖ',
}

func normalizeTTYMathText(raw string) (text string, bold, italic, mono bool) {
	var b strings.Builder
	for _, r := range raw {
		if r == '\u00A0' {
			b.WriteByte(' ')
			continue
		}
		if zeroWidth(r) {
			continue
		}
		switch {
		case r >= 0x1D400 && r <= 0x1D419: // Bold A-Z
			b.WriteRune('A' + (r - 0x1D400))
			bold = true
		case r >= 0x1D41A && r <= 0x1D433: // Bold a-z
			b.WriteRune('a' + (r - 0x1D41A))
			bold = true
		case r >= 0x1D434 && r <= 0x1D44D: // Italic A-Z
			b.WriteRune('A' + (r - 0x1D434))
			italic = true
		case r == 0x210E: // Planck / Italic h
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
		case r >= 0x1D49C && r <= 0x1D4B5: // Script A-Z
			b.WriteRune('A' + (r - 0x1D49C))
			italic = true
		case r >= 0x1D4B6 && r <= 0x1D4CF: // Script a-z
			b.WriteRune('a' + (r - 0x1D4B6))
			italic = true
		case r >= 0x1D4D0 && r <= 0x1D4E9: // Bold Script A-Z
			b.WriteRune('A' + (r - 0x1D4D0))
			bold, italic = true, true
		case r >= 0x1D4EA && r <= 0x1D503: // Bold Script a-z
			b.WriteRune('a' + (r - 0x1D4EA))
			bold, italic = true, true
		case r >= 0x1D504 && r <= 0x1D51C: // Fraktur A-Z
			b.WriteRune('A' + (r - 0x1D504))
			bold = true
		case r >= 0x1D51E && r <= 0x1D537: // Fraktur a-z
			b.WriteRune('a' + (r - 0x1D51E))
			bold = true
		case r >= 0x1D538 && r <= 0x1D551: // Double-struck A-Z
			b.WriteRune('A' + (r - 0x1D538))
			bold = true
		case r >= 0x1D552 && r <= 0x1D56B: // Double-struck a-z
			b.WriteRune('a' + (r - 0x1D552))
			bold = true
		case r >= 0x1D56C && r <= 0x1D585: // Bold Fraktur A-Z
			b.WriteRune('A' + (r - 0x1D56C))
			bold = true
		case r >= 0x1D586 && r <= 0x1D59F: // Bold Fraktur a-z
			b.WriteRune('a' + (r - 0x1D586))
			bold = true
		case r >= 0x1D5A0 && r <= 0x1D5B9: // Sans A-Z
			b.WriteRune('A' + (r - 0x1D5A0))
		case r >= 0x1D5BA && r <= 0x1D5D3: // Sans a-z
			b.WriteRune('a' + (r - 0x1D5BA))
		case r >= 0x1D5D4 && r <= 0x1D5ED: // Sans Bold A-Z
			b.WriteRune('A' + (r - 0x1D5D4))
			bold = true
		case r >= 0x1D5EE && r <= 0x1D607: // Sans Bold a-z
			b.WriteRune('a' + (r - 0x1D5EE))
			bold = true
		case r >= 0x1D608 && r <= 0x1D621: // Sans Italic A-Z
			b.WriteRune('A' + (r - 0x1D608))
			italic = true
		case r >= 0x1D622 && r <= 0x1D63B: // Sans Italic a-z
			b.WriteRune('a' + (r - 0x1D622))
			italic = true
		case r >= 0x1D63C && r <= 0x1D655: // Sans Bold Italic A-Z
			b.WriteRune('A' + (r - 0x1D63C))
			bold, italic = true, true
		case r >= 0x1D656 && r <= 0x1D66F: // Sans Bold Italic a-z
			b.WriteRune('a' + (r - 0x1D656))
			bold, italic = true, true
		case r >= 0x1D670 && r <= 0x1D689: // Monospace A-Z
			b.WriteRune('A' + (r - 0x1D670))
			mono = true
		case r >= 0x1D68A && r <= 0x1D6A3: // Monospace a-z
			b.WriteRune('a' + (r - 0x1D68A))
			mono = true
		case r >= 0x1D6A8 && r < 0x1D6A8+58: // Bold Greek
			b.WriteRune(mathGreekBlockRunes[r-0x1D6A8])
			bold = true
		case r >= 0x1D6E2 && r < 0x1D6E2+58: // Italic Greek
			b.WriteRune(mathGreekBlockRunes[r-0x1D6E2])
			italic = true
		case r >= 0x1D71C && r < 0x1D71C+58: // Bold Italic Greek
			b.WriteRune(mathGreekBlockRunes[r-0x1D71C])
			bold, italic = true, true
		case r >= 0x1D756 && r < 0x1D756+58: // Sans Bold Greek
			b.WriteRune(mathGreekBlockRunes[r-0x1D756])
			bold = true
		case r >= 0x1D790 && r < 0x1D790+58: // Sans Bold Italic Greek
			b.WriteRune(mathGreekBlockRunes[r-0x1D790])
			bold, italic = true, true
		case r >= 0x1D7CE && r <= 0x1D7D7: // Bold 0-9
			b.WriteRune('0' + (r - 0x1D7CE))
			bold = true
		case r >= 0x1D7D8 && r <= 0x1D7E1: // Double-struck 0-9
			b.WriteRune('0' + (r - 0x1D7D8))
			bold = true
		case r >= 0x1D7E2 && r <= 0x1D7EB: // Sans 0-9
			b.WriteRune('0' + (r - 0x1D7E2))
		case r >= 0x1D7EC && r <= 0x1D7F5: // Sans Bold 0-9
			b.WriteRune('0' + (r - 0x1D7EC))
			bold = true
		case r >= 0x1D7F6 && r <= 0x1D7FF: // Monospace 0-9
			b.WriteRune('0' + (r - 0x1D7F6))
			mono = true
		default:
			b.WriteRune(r)
		}
	}
	return cleanText(b.String()), bold, italic, mono
}

func isZeroLineThickness(n *node) bool {
	ltAttr, hasLT := n.attrs["linethickness"]
	if !hasLT {
		return false
	}
	if ltLen, valid := parseStrictLength(ltAttr, true, false); valid {
		return ltLen.value <= 0
	}
	t := strings.TrimSpace(ltAttr)
	return t == "0" || strings.HasPrefix(t, "-0") || strings.HasPrefix(t, "0.") && strings.Trim(t, "0.pxemrem%") == ""
}

func isExplicitZeroSpaceAttr(attr string) bool {
	attr = strings.TrimSpace(attr)
	if attr == "" {
		return false
	}
	if l, ok := parseStrictLength(attr, true, false); ok {
		return l.value <= 0
	}
	return attr == "0"
}

func isExplicitPositiveSpaceAttr(attr string) bool {
	attr = strings.TrimSpace(attr)
	if attr == "" {
		return false
	}
	if l, ok := parseStrictLength(attr, true, false); ok {
		return l.value > 0
	}
	return false
}

func (d *Document) ttyVisibleMathChildren(n *node, s style) []*node {
	var kids []*node
	for _, c := range n.children {
		if c.tag == "" || c.pseudo != "" {
			continue
		}
		cs := d.ttyStyled(c, s)
		if cs.display == "none" {
			continue
		}
		kids = append(kids, c)
	}
	return kids
}

func (d *Document) ttyCoreEmbellishedMO(n *node, s style, depth int) (*node, style, bool) {
	if n == nil || !n.mathNS || depth > maxTTYMathDepth {
		return nil, style{}, false
	}
	if n.tag == "mo" {
		return n, s, true
	}
	if isMathScriptedNode(n) || n.tag == "mfrac" {
		kids := d.ttyVisibleMathChildren(n, s)
		if len(kids) == 0 {
			return nil, style{}, false
		}
		cs := d.ttyStyled(kids[0], s)
		return d.ttyCoreEmbellishedMO(kids[0], cs, depth+1)
	}
	if isMathGroupingNode(n) || n.tag == "mpadded" || n.tag == "a" {
		var core *node
		var coreSt style
		for _, c := range d.ttyVisibleMathChildren(n, s) {
			cs := d.ttyStyled(c, s)
			if cMo, cSt, ok := d.ttyCoreEmbellishedMO(c, cs, depth+1); ok {
				if core != nil {
					return nil, style{}, false
				}
				core, coreSt = cMo, cSt
			} else if c.tag != "mspace" && c.tag != "mtext" && c.tag != "mphantom" {
				return nil, style{}, false
			}
		}
		if core != nil {
			return core, coreSt, true
		}
	}
	return nil, style{}, false
}

type ttyMathOpInfo struct {
	text          string
	form          string
	lspace        bool
	rspace        bool
	stretchy      bool
	movablelimits bool
	largeop       bool
	invisible     bool
	inlineStretch bool
}

func inspectTTYMathOp(mo *node, defaultForm string) ttyMathOpInfo {
	raw, _ := tokenSimpleTextOnly(mo)
	txt, _, _, _ := normalizeTTYMathText(raw)
	// Keep invisible operators recognizable before cleanText strips zero-width chars.
	rRaw, wRaw := utf8.DecodeRuneInString(strings.TrimSpace(raw))
	if wRaw == len(strings.TrimSpace(raw)) && rRaw >= 0x2061 && rRaw <= 0x2064 {
		return ttyMathOpInfo{invisible: true, text: string(rRaw)}
	}
	if txt == "" {
		return ttyMathOpInfo{}
	}
	explicitForm := true
	form := strings.ToLower(strings.TrimSpace(mo.attrs["form"]))
	if form != "prefix" && form != "infix" && form != "postfix" {
		form = defaultForm
		explicitForm = false
	}
	cat := lookupOperatorCategory(txt, form)
	if cat == opCatDefault && !explicitForm {
		if c := lookupOperatorCategory(txt, "infix"); c != opCatDefault {
			cat, form = c, "infix"
		} else if c := lookupOperatorCategory(txt, "postfix"); c != opCatDefault {
			cat, form = c, "postfix"
		} else if c := lookupOperatorCategory(txt, "prefix"); c != opCatDefault {
			cat, form = c, "prefix"
		}
	}
	spec := mathOpCategorySpecs[cat]

	lspace := spec.lspaceEM >= 0.12
	rspace := spec.rspaceEM >= 0.12
	if txt == "⋯" || txt == "…" || txt == "⋮" || txt == "⋱" {
		lspace, rspace = false, false
	}
	if isExplicitZeroSpaceAttr(mo.attrs["lspace"]) {
		lspace = false
	} else if isExplicitPositiveSpaceAttr(mo.attrs["lspace"]) {
		lspace = true
	}
	if isExplicitZeroSpaceAttr(mo.attrs["rspace"]) {
		rspace = false
	} else if isExplicitPositiveSpaceAttr(mo.attrs["rspace"]) {
		rspace = true
	}

	stretchy := spec.stretchy
	if v, ok := parseMathBoolAttr(mo.attrs["stretchy"]); ok {
		stretchy = v
	}
	movable := spec.movablelimits
	if v, ok := parseMathBoolAttr(mo.attrs["movablelimits"]); ok {
		movable = v
	}
	largeop := spec.largeop
	if v, ok := parseMathBoolAttr(mo.attrs["largeop"]); ok {
		largeop = v
	}

	r, rw := utf8.DecodeRuneInString(txt)
	inlineAxis := rw == len(txt) && hasInlineStretchAxis(r)
	return ttyMathOpInfo{
		text:          txt,
		form:          form,
		lspace:        lspace,
		rspace:        rspace,
		stretchy:      stretchy,
		movablelimits: movable,
		largeop:       largeop,
		inlineStretch: inlineAxis,
	}
}

func isUnaryPrefixCandidate(op string) bool {
	switch op {
	case "+", "-", "−", "±", "∓":
		return true
	}
	return false
}

func isOpenFenceOrPunct(op string) bool {
	switch op {
	case "(", "[", "{", "⟨", "⌈", "⌊", "⌜", "⌞", ",", ";", ":":
		return true
	}
	return false
}

func isMultiLetterFuncName(n *node) bool {
	if n == nil || !n.mathNS {
		return false
	}
	if n.tag == "mi" {
		raw, ok := tokenSimpleTextOnly(n)
		txt, _, _, _ := normalizeTTYMathText(raw)
		return ok && utf8.RuneCountInString(strings.TrimSpace(txt)) > 1
	}
	return false
}

func startsWithFence(n *node, d *Document, s style) bool {
	if n == nil || !n.mathNS {
		return false
	}
	if n.tag == "mo" {
		raw, _ := tokenSimpleTextOnly(n)
		txt := strings.TrimSpace(raw)
		isPre, _ := isTightMathFenceOrPunct(txt)
		return isPre
	}
	if isMathGroupingNode(n) {
		kids := d.ttyVisibleMathChildren(n, s)
		if len(kids) > 0 {
			return startsWithFence(kids[0], d, d.ttyStyled(kids[0], s))
		}
	}
	return false
}

// extractCompactScriptText inspects at most 16 nodes to check if n is a short,
// link/anchor-free token sequence eligible for single-line Unicode script mapping.
func (d *Document) extractCompactScriptText(n *node, parentSt style) (string, bool) {
	budget := 16
	var sb strings.Builder
	var visit func(*node, style) bool
	visit = func(cur *node, pSt style) bool {
		if cur == nil || budget <= 0 {
			return false
		}
		budget--
		if anchorName(cur) != "" || (cur.tag == "a" && strings.TrimSpace(cur.attrs["href"]) != "") {
			return false
		}
		cs := d.ttyStyled(cur, pSt)
		if cs.display == "none" {
			return true
		}
		if cs.hidden || !cur.mathNS {
			return false
		}
		switch cur.tag {
		case "mn", "mi", "mo":
			raw, simple := tokenSimpleTextOnly(cur)
			if !simple {
				return false
			}
			txt, _, _, _ := normalizeTTYMathText(strings.TrimSpace(raw))
			sb.WriteString(txt)
			return sb.Len() <= 32
		case "mrow", "mstyle", "mpadded", "semantics":
			for _, k := range d.ttyVisibleMathChildren(cur, cs) {
				if !visit(k, cs) {
					return false
				}
			}
			return true
		default:
			return false
		}
	}
	if !visit(n, parentSt) {
		return "", false
	}
	return strings.TrimSpace(sb.String()), true
}

func needsInlineFracParens(s string) bool {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= 1 {
		return false
	}
	depth := 0
	for i, r := range s {
		switch r {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth > 0 {
				depth--
			}
		case ' ', '+', '−', '-', '/', '=', '<', '>', '≤', '≥', '≠':
			if depth == 0 && !(i == 0 && (r == '-' || r == '−' || r == '+')) {
				return true
			}
		}
	}
	return false
}

// --- Inline Single-Line Unicode Math ---

type ttyInlineMathWriter struct {
	ctx    context.Context
	d      *Document
	root   *node
	b      *ttyBuilder
	wrapWS string
	nodes  int
	// outer is the builder the formula is written into, which may hold
	// host text before it, and start and startMarkers what it held then.
	outer               *ttyBuilder
	start, startMarkers int
}

func (d *Document) writeInlineMathTTY(ctx context.Context, n *node, s style, wrapWS string, b *ttyBuilder) error {
	w := &ttyInlineMathWriter{ctx: ctx, d: d, root: n, b: b, wrapWS: wrapWS, outer: b, start: b.counted(), startMarkers: b.markers}
	return w.walk(n, s, s, 0, "")
}

func (w *ttyInlineMathWriter) capture(fn func() error) ([]ttyRun, string, bool, error) {
	saved := w.b
	var sub ttyBuilder
	w.b = &sub
	err := fn()
	w.b = saved
	if err != nil {
		return nil, "", false, err
	}
	raw := sub.String()
	hasEsc := strings.Contains(raw, "\x1b]")
	return sub.runs, ansi.Strip(raw), hasEsc, nil
}

func (w *ttyInlineMathWriter) appendRuns(runs []ttyRun) error {
	for _, r := range runs {
		if w.b.counted()+len(r.text) > maxTTYBytes {
			return w.limit("TTY math output", w.b.counted()+len(r.text), w.start)
		}
		m := ttyMarkerBytes(r.text)
		if w.b.markers+m > maxTTYMarkerBytes {
			return w.limit("TTY output", w.b.markers+m, w.startMarkers)
		}
		w.b.markers += m
		w.b.runs = append(w.b.runs, r)
		w.b.special = w.b.special || r.policy.whiteSpace != "" || r.policy.overflowWrap != ""
		w.b.Builder.WriteString(r.text)
	}
	return nil
}

// fragmentLimit is the error for TTY limit what tripping while laying out
// the formula whose root is n: a fragment's names the fragment.
func fragmentLimit(n *node, what string) error {
	if n.fragment != "" {
		return &ttyLimitError{root: n.id, what: what}
	}
	return limitError(what)
}

// limit is the error for TTY limit what tripping while writing w's formula,
// with total taken in the builder, of which before was there when the formula
// began (when it is the outer builder; a captured one holds the formula's
// alone): a fragment's formula is named when it took more than half.
func (w *ttyInlineMathWriter) limit(what string, total, before int) error {
	own := total
	if w.b == w.outer {
		own -= before
	}
	if w.root.fragment != "" && 2*own > total {
		return &ttyLimitError{root: w.root.id, what: what}
	}
	return limitError(what)
}

func (w *ttyInlineMathWriter) emit(text string, st style) error {
	if w.root.fragment != "" {
		text = ttyFragmentText(text)
	}
	if text == "" {
		return nil
	}
	if w.b.counted()+len(text) > maxTTYBytes {
		return w.limit("TTY math output", w.b.counted()+len(text), w.start)
	}
	if m := ttyMarkerBytes(text); w.b.markers+m > maxTTYMarkerBytes {
		return w.limit("TTY output", w.b.markers+m, w.startMarkers)
	}
	st.whiteSpace = w.wrapWS
	w.b.policy = st
	_, err := w.b.WriteString(text)
	return err
}

func (w *ttyInlineMathWriter) emitNormalized(raw string, st style, forceItalic bool) error {
	txt, mBold, mItalic, mMono := normalizeTTYMathText(raw)
	if txt == "" {
		return nil
	}
	st.bold = st.bold || mBold
	st.italic = st.italic || mItalic || forceItalic
	st.mono = st.mono || mMono
	return w.emit(txt, st)
}

func (w *ttyInlineMathWriter) walkSequence(kids []*node, parentSt style, depth int) error {
	hasPrevOperand := false
	prevWasOpenOrOp := true
	prevSpaceEmitted := false
	var prevNode *node

	for i, k := range kids {
		if err := w.ctx.Err(); err != nil {
			return err
		}
		ks := w.d.ttyStyled(k, parentSt)
		if ks.display == "none" {
			continue
		}
		if ks.hidden {
			continue
		}

		// Empty <mi/> (used by aligned equations before '=') counts as a preceding operand.
		if k.mathNS && k.tag == "mi" {
			if raw, simple := tokenSimpleTextOnly(k); simple && strings.TrimSpace(raw) == "" {
				if k != w.root && anchorName(k) != "" {
					if err := w.emit(anchorMarker(k.id)+anchorEndMarker(k.id), ks); err != nil {
						return err
					}
				}
				hasPrevOperand = true
				prevWasOpenOrOp = false
				prevNode = k
				continue
			}
		}

		if cMo, _, isEmb := w.d.ttyCoreEmbellishedMO(k, ks, depth); isEmb {
			defaultForm := "infix"
			if !hasPrevOperand || prevWasOpenOrOp {
				rawMo, _ := tokenSimpleTextOnly(cMo)
				if len(kids) > 1 && (i == 0 || isUnaryPrefixCandidate(strings.TrimSpace(rawMo))) {
					defaultForm = "prefix"
				}
			} else if i == len(kids)-1 {
				defaultForm = "postfix"
			}
			opInfo := inspectTTYMathOp(cMo, defaultForm)
			if opInfo.invisible {
				if opInfo.text == "\u2061" && isMultiLetterFuncName(prevNode) && i+1 < len(kids) && !startsWithFence(kids[i+1], w.d, parentSt) && !prevSpaceEmitted {
					if err := w.emit(" ", parentSt); err != nil {
						return err
					}
					prevSpaceEmitted = true
				}
				continue
			}

			wantLeft := opInfo.lspace && hasPrevOperand && !prevSpaceEmitted
			wantRight := opInfo.rspace && i+1 < len(kids)
			if defaultForm == "prefix" && isUnaryPrefixCandidate(opInfo.text) {
				wantLeft = hasPrevOperand && !prevWasOpenOrOp && !prevSpaceEmitted
				wantRight = false
			}

			if wantLeft {
				if err := w.emit(" ", parentSt); err != nil {
					return err
				}
			}
			if err := w.walk(k, parentSt, ks, depth+1, defaultForm); err != nil {
				return err
			}
			prevSpaceEmitted = false
			if wantRight {
				if err := w.emit(" ", parentSt); err != nil {
					return err
				}
				prevSpaceEmitted = true
			}
			isPostFence := opInfo.form == "postfix" && !isOpenFenceOrPunct(opInfo.text)
			hasPrevOperand = true
			prevWasOpenOrOp = !isPostFence && (opInfo.lspace || opInfo.rspace || isOpenFenceOrPunct(opInfo.text))
			prevNode = k
			continue
		}

		// Insert space after multi-letter function names (\sin x) or inline fractions (1/2 r²)
		// when followed directly by a non-fence operand.
		if (isMultiLetterFuncName(prevNode) || endsWithInlineMfrac(prevNode, w.d, parentSt)) && !startsWithFence(k, w.d, parentSt) && k.tag != "mspace" && !prevSpaceEmitted {
			if err := w.emit(" ", parentSt); err != nil {
				return err
			}
		}

		if err := w.walk(k, parentSt, ks, depth+1, ""); err != nil {
			return err
		}
		hasPrevOperand = true
		prevWasOpenOrOp = false
		prevSpaceEmitted = k.mathNS && k.tag == "mspace"
		prevNode = k
	}
	return nil
}

// ttyFragmentLimit is the error for fragment content TTY math layout would
// drop at one of its limits: a fragment's formula is shown whole or not at all.
func ttyFragmentLimit(n *node, what string) error {
	return &FragmentError{Name: n.fragment, Err: limitError(what)}
}

func (w *ttyInlineMathWriter) walk(n *node, parentSt, s style, depth int, forcedForm string) error {
	if n == nil {
		return nil
	}
	if depth > maxTTYMathDepth {
		if n.fragment != "" {
			return ttyFragmentLimit(n, "TTY math nesting")
		}
		return nil
	}
	if err := w.ctx.Err(); err != nil {
		return err
	}
	w.nodes++
	if w.nodes > maxTTYMathNodes {
		if n.fragment != "" {
			return ttyFragmentLimit(n, "TTY math nodes")
		}
		return nil
	}
	if s.display == "none" {
		return nil
	}

	if n != w.root && anchorName(n) != "" {
		if err := w.emit(anchorMarker(n.id), s); err != nil {
			return err
		}
		defer func() { _ = w.emit(anchorEndMarker(n.id), s) }()
	}
	if s.hidden {
		return nil
	}

	if n.tag == "a" && s.linkID != 0 {
		if err := w.emit(linkStart(s.linkID), s); err != nil {
			return err
		}
		kids := w.d.ttyVisibleMathChildren(n, s)
		if err := w.walkSequence(kids, s, depth+1); err != nil {
			return err
		}
		if err := w.emit(linkEnd, s); err != nil {
			return err
		}
		if parentSt.linkID != 0 {
			if err := w.emit(linkStart(parentSt.linkID), parentSt); err != nil {
				return err
			}
		}
		return nil
	}

	if !n.mathNS {
		for _, c := range n.children {
			if c.tag == "" {
				txt := collapseSpaces(cleanText(c.text))
				if txt != "" {
					if err := w.emitNormalized(txt, s, false); err != nil {
						return err
					}
				}
				continue
			}
			cs := w.d.ttyStyled(c, s)
			if err := w.walk(c, s, cs, depth+1, ""); err != nil {
				return err
			}
		}
		return nil
	}

	switch n.tag {
	case "mi":
		raw, simple := tokenSimpleTextOnly(n)
		if !simple {
			for _, c := range n.children {
				if c.tag == "" {
					if err := w.emitNormalized(c.text, s, false); err != nil {
						return err
					}
				} else {
					cs := w.d.ttyStyled(c, s)
					if err := w.walk(c, s, cs, depth+1, ""); err != nil {
						return err
					}
				}
			}
			return nil
		}
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return nil
		}
		txt, mBold, mItalic, mMono := normalizeTTYMathText(trimmed)
		singleChar := utf8.RuneCountInString(txt) == 1
		upright := asciiEqualFold(n.attrs["mathvariant"], "normal") || s.textTransform == "none"
		st := s
		st.bold = st.bold || mBold
		st.italic = st.italic || mItalic || (singleChar && !upright)
		st.mono = st.mono || mMono
		return w.emit(txt, st)

	case "mn", "mtext", "ms":
		raw, simple := tokenSimpleTextOnly(n)
		if !simple {
			for _, c := range n.children {
				if c.tag == "" {
					if err := w.emitNormalized(c.text, s, false); err != nil {
						return err
					}
				} else {
					cs := w.d.ttyStyled(c, s)
					if err := w.walk(c, s, cs, depth+1, ""); err != nil {
						return err
					}
				}
			}
			return nil
		}
		if n.tag == "ms" {
			lq := n.attrs["lquote"]
			if lq == "" {
				lq = `"`
			}
			rq := n.attrs["rquote"]
			if rq == "" {
				rq = `"`
			}
			raw = lq + raw + rq
		} else if n.tag != "mtext" {
			raw = strings.TrimSpace(raw)
		}
		return w.emitNormalized(raw, s, false)

	case "mspace":
		wAttr := strings.TrimSpace(n.attrs["width"])
		if wAttr != "" && !isExplicitZeroSpaceAttr(wAttr) {
			return w.emit(" ", s)
		}
		return nil

	case "mo":
		defForm := forcedForm
		if defForm == "" {
			defForm = "infix"
		}
		info := inspectTTYMathOp(n, defForm)
		if info.invisible || info.text == "" {
			return nil
		}
		return w.emitNormalized(info.text, s, false)

	case "mfrac":
		kids := w.d.ttyVisibleMathChildren(n, s)
		if len(kids) == 2 {
			if isZeroLineThickness(n) {
				if err := w.emit("(", s); err != nil {
					return err
				}
				if err := w.walk(kids[0], s, w.d.ttyStyled(kids[0], s), depth+1, ""); err != nil {
					return err
				}
				if err := w.emit(" ¦ ", s); err != nil {
					return err
				}
				if err := w.walk(kids[1], s, w.d.ttyStyled(kids[1], s), depth+1, ""); err != nil {
					return err
				}
				return w.emit(")", s)
			}
			numRuns, numPlain, _, err := w.capture(func() error {
				return w.walk(kids[0], s, w.d.ttyStyled(kids[0], s), depth+1, "")
			})
			if err != nil {
				return err
			}
			denRuns, denPlain, _, err := w.capture(func() error {
				return w.walk(kids[1], s, w.d.ttyStyled(kids[1], s), depth+1, "")
			})
			if err != nil {
				return err
			}
			pNum := needsInlineFracParens(numPlain)
			pDen := needsInlineFracParens(denPlain)
			if pNum {
				if err := w.emit("(", s); err != nil {
					return err
				}
			}
			if err := w.appendRuns(numRuns); err != nil {
				return err
			}
			if pNum {
				if err := w.emit(")", s); err != nil {
					return err
				}
			}
			if err := w.emit("/", s); err != nil {
				return err
			}
			if pDen {
				if err := w.emit("(", s); err != nil {
					return err
				}
			}
			if err := w.appendRuns(denRuns); err != nil {
				return err
			}
			if pDen {
				if err := w.emit(")", s); err != nil {
					return err
				}
			}
			return nil
		}
		return w.walkSequence(kids, s, depth+1)

	case "msqrt":
		kids := w.d.ttyVisibleMathChildren(n, s)
		innerRuns, innerPlain, _, err := w.capture(func() error {
			return w.walkSequence(kids, s, depth+1)
		})
		if err != nil {
			return err
		}
		wrap := utf8.RuneCountInString(strings.TrimSpace(innerPlain)) > 1
		if err := w.emit("√", s); err != nil {
			return err
		}
		if wrap {
			if err := w.emit("(", s); err != nil {
				return err
			}
		}
		if err := w.appendRuns(innerRuns); err != nil {
			return err
		}
		if wrap {
			return w.emit(")", s)
		}
		return nil

	case "mroot":
		kids := w.d.ttyVisibleMathChildren(n, s)
		if len(kids) == 2 {
			degSt := w.d.ttyStyled(kids[1], s)
			degRuns, degPlain, degEsc, err := w.capture(func() error {
				return w.walk(kids[1], s, degSt, depth+1, "")
			})
			if err != nil {
				return err
			}
			radRuns, radPlain, _, err := w.capture(func() error {
				return w.walk(kids[0], s, w.d.ttyStyled(kids[0], s), depth+1, "")
			})
			if err != nil {
				return err
			}
			degPlain = strings.TrimSpace(degPlain)
			radPlain = strings.TrimSpace(radPlain)
			sym := "√"
			switch degPlain {
			case "3":
				if !degEsc {
					sym = "∛"
				} else if err := w.appendRuns(degRuns); err != nil {
					return err
				}
			case "4":
				if !degEsc {
					sym = "∜"
				} else if err := w.appendRuns(degRuns); err != nil {
					return err
				}
			default:
				if sup, ok := tryMapScriptString(degPlain, ttyInlineSuperscripts); ok && !degEsc {
					if err := w.emit(sup, degSt); err != nil {
						return err
					}
				} else {
					if err := w.emit("(", s); err != nil {
						return err
					}
					if err := w.appendRuns(degRuns); err != nil {
						return err
					}
					if err := w.emit(")", s); err != nil {
						return err
					}
				}
			}
			if err := w.emit(sym, s); err != nil {
				return err
			}
			wrap := utf8.RuneCountInString(radPlain) > 1
			if wrap {
				if err := w.emit("(", s); err != nil {
					return err
				}
			}
			if err := w.appendRuns(radRuns); err != nil {
				return err
			}
			if wrap {
				return w.emit(")", s)
			}
			return nil
		}
		return w.walkSequence(kids, s, depth+1)

	case "msub", "msup", "msubsup", "munder", "mover", "munderover":
		kids := w.d.ttyVisibleMathChildren(n, s)
		if len(kids) >= 2 {
			baseSt := w.d.ttyStyled(kids[0], s)
			baseRuns, basePlain, _, err := w.capture(func() error {
				return w.walk(kids[0], s, baseSt, depth+1, forcedForm)
			})
			if err != nil {
				return err
			}
			if err := w.appendRuns(baseRuns); err != nil {
				return err
			}
			baseSingle := utf8.RuneCountInString(strings.TrimSpace(basePlain)) == 1

			type capturedScript struct {
				runs   []ttyRun
				plain  string
				hasEsc bool
				st     style
			}
			captureScript := func(scNode *node) (capturedScript, error) {
				scSt := w.d.ttyStyled(scNode, s)
				runs, pl, esc, err := w.capture(func() error {
					return w.walk(scNode, s, scSt, depth+1, "")
				})
				return capturedScript{runs: runs, plain: strings.TrimSpace(pl), hasEsc: esc, st: scSt}, err
			}
			emitCapturedScript := func(cs capturedScript, prefix string, table map[rune]rune, isOverAccent bool) error {
				if cs.plain == "" && !cs.hasEsc {
					return nil
				}
				if isOverAccent && !cs.hasEsc && baseSingle {
					if comb := inlineCombiningAccent(cs.plain); comb != "" {
						return w.emit(comb, cs.st)
					}
				}
				if mapped, ok := tryMapScriptString(cs.plain, table); ok && !cs.hasEsc {
					return w.emit(mapped, cs.st)
				}
				wrap := utf8.RuneCountInString(cs.plain) != 1
				if err := w.emit(prefix, s); err != nil {
					return err
				}
				if wrap {
					if err := w.emit("(", s); err != nil {
						return err
					}
				}
				if err := w.appendRuns(cs.runs); err != nil {
					return err
				}
				if wrap {
					return w.emit(")", s)
				}
				return nil
			}

			switch n.tag {
			case "msub", "munder":
				cs, err := captureScript(kids[1])
				if err != nil {
					return err
				}
				return emitCapturedScript(cs, "_", ttyInlineSubscripts, false)
			case "msup", "mover":
				cs, err := captureScript(kids[1])
				if err != nil {
					return err
				}
				return emitCapturedScript(cs, "^", ttyInlineSuperscripts, n.tag == "mover")
			case "msubsup", "munderover":
				if len(kids) >= 3 {
					csSub, err := captureScript(kids[1])
					if err != nil {
						return err
					}
					csSup, err := captureScript(kids[2])
					if err != nil {
						return err
					}
					if isPrimeScript(csSup.plain) && !csSup.hasEsc {
						if err := emitCapturedScript(csSup, "^", ttyInlineSuperscripts, false); err != nil {
							return err
						}
						return emitCapturedScript(csSub, "_", ttyInlineSubscripts, false)
					}
					if err := emitCapturedScript(csSub, "_", ttyInlineSubscripts, false); err != nil {
						return err
					}
					return emitCapturedScript(csSup, "^", ttyInlineSuperscripts, n.tag == "munderover")
				}
			}
		}
		return w.walkSequence(kids, s, depth+1)

	case "mmultiscripts":
		kids := w.d.ttyVisibleMathChildren(n, s)
		if len(kids) == 0 {
			return nil
		}
		base := kids[0]
		var post, pre [][2]*node
		inPre := false
		for i := 1; i < len(kids); {
			if kids[i].tag == "mprescripts" {
				inPre = true
				i++
				continue
			}
			var sub, sup *node
			sub = kids[i]
			if i+1 < len(kids) && kids[i+1].tag != "mprescripts" {
				sup = kids[i+1]
				i += 2
			} else {
				i++
			}
			if inPre {
				pre = append(pre, [2]*node{sub, sup})
			} else {
				post = append(post, [2]*node{sub, sup})
			}
		}
		emitPair := func(pair [2]*node) error {
			for idx, sc := range pair {
				if sc == nil || sc.tag == "none" {
					continue
				}
				prefix := "_"
				table := ttyInlineSubscripts
				if idx == 1 {
					prefix = "^"
					table = ttyInlineSuperscripts
				}
				scSt := w.d.ttyStyled(sc, s)
				scRuns, plain, scEsc, err := w.capture(func() error {
					return w.walk(sc, s, scSt, depth+1, "")
				})
				if err != nil {
					return err
				}
				plain = strings.TrimSpace(plain)
				if plain == "" && !scEsc {
					continue
				}
				if mapped, ok := tryMapScriptString(plain, table); ok && !scEsc {
					if err := w.emit(mapped, scSt); err != nil {
						return err
					}
				} else {
					wrap := utf8.RuneCountInString(plain) != 1
					if err := w.emit(prefix, s); err != nil {
						return err
					}
					if wrap {
						if err := w.emit("(", s); err != nil {
							return err
						}
					}
					if err := w.appendRuns(scRuns); err != nil {
						return err
					}
					if wrap {
						if err := w.emit(")", s); err != nil {
							return err
						}
					}
				}
			}
			return nil
		}
		for _, p := range pre {
			if err := emitPair(p); err != nil {
				return err
			}
		}
		if err := w.walk(base, s, w.d.ttyStyled(base, s), depth+1, forcedForm); err != nil {
			return err
		}
		for _, p := range post {
			if err := emitPair(p); err != nil {
				return err
			}
		}
		return nil

	case "mtable":
		kids := w.d.ttyVisibleMathChildren(n, s)
		fenced := mtableParentHasFence(n)
		if !fenced {
			if err := w.emit("[", s); err != nil {
				return err
			}
		}
		firstRow := true
		prevRowEndPunct := false
		for _, r := range kids {
			if r.tag != "mtr" {
				continue
			}
			if !firstRow {
				sep := "; "
				if prevRowEndPunct {
					sep = " "
				}
				if err := w.emit(sep, s); err != nil {
					return err
				}
			}
			firstRow = false
			prevRowEndPunct = false
			rs := w.d.ttyStyled(r, s)
			if r != w.root && anchorName(r) != "" {
				if err := w.emit(anchorMarker(r.id), rs); err != nil {
					return err
				}
			}
			cells := w.d.ttyVisibleMathChildren(r, rs)
			firstCell := true
			prevCellEndPunct := false
			for _, c := range cells {
				if c.tag != "mtd" {
					continue
				}
				if !firstCell {
					sep := ", "
					if prevCellEndPunct {
						sep = " "
					}
					if err := w.emit(sep, rs); err != nil {
						return err
					}
				}
				firstCell = false
				cs := w.d.ttyStyled(c, rs)
				cRuns, cp, _, err := w.capture(func() error {
					return w.walk(c, rs, cs, depth+1, "")
				})
				if err != nil {
					return err
				}
				if err := w.appendRuns(cRuns); err != nil {
					return err
				}
				cp = strings.TrimSpace(cp)
				prevCellEndPunct = strings.HasSuffix(cp, ",") || strings.HasSuffix(cp, ";")
				prevRowEndPunct = strings.HasSuffix(cp, ";")
			}
			if r != w.root && anchorName(r) != "" {
				if err := w.emit(anchorEndMarker(r.id), rs); err != nil {
					return err
				}
			}
		}
		if !fenced {
			return w.emit("]", s)
		}
		return nil

	default:
		return w.walkSequence(w.d.ttyVisibleMathChildren(n, s), s, depth+1)
	}
}

func inlineCombiningAccent(acc string) string {
	switch acc {
	case "^", "ˆ", "\u0302":
		return "\u0302"
	case "~", "˜", "\u0303":
		return "\u0303"
	case "¯", "‾", "\u0304":
		return "\u0304"
	case "˙", "\u0307":
		return "\u0307"
	case "¨", "\u0308":
		return "\u0308"
	case "→", "\u20D7":
		return "\u20D7"
	}
	return ""
}

func isPrimeScript(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r != '′' && r != '″' && r != '‴' && r != '⁗' && r != '\'' {
			return false
		}
	}
	return true
}

// --- 2D Unicode Cell-Grid Display Math ---

type mathCellBox struct {
	lines    []string // every line has ansi.StringWidth(line) == width and self-contained style/link markers
	width    int
	baseline int
}

func (b mathCellBox) height() int { return len(b.lines) }

type ttyMathCanvas struct {
	ctx      context.Context
	d        *Document
	styles   *ttyStyles
	root     *node
	maxWidth int
	nodes    int
	overflow bool
	err      error
}

func endsWithInlineMfrac(n *node, d *Document, s style) bool {
	for cur := n; cur != nil && cur.mathNS; {
		if cur.tag == "mfrac" {
			return true
		}
		if !isMathGroupingNode(cur) {
			return false
		}
		kids := d.ttyVisibleMathChildren(cur, s)
		if len(kids) == 0 {
			return false
		}
		cur = kids[len(kids)-1]
	}
	return false
}

func mtableParentHasFence(n *node) bool {
	p := n.parent
	if p == nil || !p.mathNS || !isMathGroupingNode(p) {
		return false
	}
	for _, c := range p.children {
		if c.mathNS && c.tag == "mo" {
			raw, _ := tokenSimpleTextOnly(c)
			isPre, isPost := isTightMathFenceOrPunct(strings.TrimSpace(raw))
			if isPre || isPost {
				return true
			}
		}
	}
	return false
}

func (d *Document) ttyBlockMath(ctx context.Context, n *node, parentSt, s style, width int, styles *ttyStyles) (string, error) {
	m := &ttyMathCanvas{
		ctx:      ctx,
		d:        d,
		styles:   styles,
		root:     n,
		maxWidth: width,
	}
	box := m.layoutNode(n, s, s, 0, "", false)
	if m.err != nil {
		return "", m.err
	}
	if !m.overflow && box.width > 0 && box.width <= width && len(box.lines) > 0 {
		padLeft := 0
		switch s.align {
		case "center":
			padLeft = (width - box.width) / 2
		case "right":
			padLeft = width - box.width
		default:
			padLeft = min(2, width-box.width)
		}
		fragOpen, fragEnd := "", ""
		var edits [][]ttyEdit
		fits := true
		if n.fragment != "" {
			// A formula line starting with a character that combines with
			// the one before it takes a pad, in the column of its indent:
			// one more indent column if it has none, or the linear layout
			// below if the formula fills the line.
			fragOpen, fragEnd = fragOpenMarker(n.id), fragEndMarker(n.id)
			edits = make([][]ttyEdit, len(box.lines))
			padded := false
			for i, line := range box.lines {
				edits[i] = guardFragmentEdges(fragOpen + line + fragEnd)
				first := len(fragOpen)
				if _, pos := ttyVisible(line); len(pos) > 0 {
					first += pos[0]
				}
				pads := 0
				for _, e := range edits[i] {
					if e.del == 0 && e.ins == string(ttyPad) {
						// Only a pad before the line's first character can
						// take an indent column; one inside the line would
						// widen it out of the formula's columns.
						pads++
						fits = fits && e.pos == first && !e.after
					}
				}
				fits = fits && pads <= 1
				padded = padded || pads > 0
			}
			if padded && padLeft == 0 {
				padLeft = 1
				fits = fits && box.width < width
			}
		}
		if fits {
			prefix := strings.Repeat(" ", padLeft)
			out := make([]string, len(box.lines))
			for i, line := range box.lines {
				indent := prefix
				if edits != nil {
					line = applyTTYEdits(fragOpen+line+fragEnd, edits[i])
					if insertsPad(edits[i]) {
						indent = prefix[1:]
					}
				}
				out[i] = trimTrailingTTYSpaces(indent + line)
			}
			joined := strings.Join(out, "\n")
			m := ttyMarkerBytes(joined)
			if len(joined)-m > maxTTYBytes {
				return "", fragmentLimit(n, "TTY math output")
			}
			if m > maxTTYMarkerBytes {
				return "", fragmentLimit(n, "TTY output")
			}
			return joined, nil
		}
	}

	// Graceful narrow-terminal fallback: single-line Unicode math wrapped to width.
	indent := 0
	if width >= 12 && s.align != "center" && s.align != "right" {
		indent = 2
	}
	wrapPolicy := s
	wrapPolicy.whiteSpace = parentSt.whiteSpace
	sub := &ttyFlow{width: max(2, width-indent), policy: wrapPolicy, styles: styles}
	sub.pending.policy = wrapPolicy
	if n.fragment != "" {
		sub.pending.WriteString(fragOpenMarker(n.id))
	}
	if err := d.writeInlineMathTTY(ctx, n, s, parentSt.whiteSpace, &sub.pending); err != nil {
		return "", err
	}
	if n.fragment != "" {
		sub.pending.policy = wrapPolicy
		sub.pending.WriteString(fragEndMarker(n.id))
	}
	if err := sub.flush(); err != nil {
		return "", err
	}
	joined := sub.joined()
	if indent > 0 && joined != "" {
		lines, err := linkedLines(joined)
		if err != nil {
			return "", err
		}
		pad := strings.Repeat(" ", indent)
		for i := range lines {
			if ansi.StringWidth(lines[i]) > 0 {
				lines[i] = pad + lines[i]
			}
		}
		return strings.Join(lines, "\n"), nil
	}
	return joined, nil
}

func trimTrailingTTYSpaces(line string) string {
	type tok struct {
		raw      string
		isEsc    bool
		isAnchor bool
		isSpace  bool
	}
	var toks []tok
	lastNonSpace := -1
	for s := line; len(s) > 0; {
		if strings.HasPrefix(s, "\x1b]") {
			if end := strings.IndexByte(s, '\x07'); end >= 0 {
				seq := s[:end+1]
				isAnc := strings.HasPrefix(seq, "\x1b]1337;nthtml-anchor=") || strings.HasPrefix(seq, "\x1b]1337;nthtml-anchor-end=") || strings.HasPrefix(seq, fragOpenPrefix) || strings.HasPrefix(seq, fragEndPrefix)
				toks = append(toks, tok{raw: seq, isEsc: true, isAnchor: isAnc})
				s = s[end+1:]
				continue
			}
		}
		_, size := utf8.DecodeRuneInString(s)
		ch := s[:size]
		isSp := ch == " "
		if !isSp {
			lastNonSpace = len(toks)
		}
		toks = append(toks, tok{raw: ch, isSpace: isSp})
		s = s[size:]
	}
	if lastNonSpace < 0 {
		var sb strings.Builder
		for _, t := range toks {
			if t.isAnchor {
				sb.WriteString(t.raw)
			}
		}
		return sb.String()
	}
	var sb strings.Builder
	activeStyle := false
	activeLink := false
	for i := 0; i <= lastNonSpace; i++ {
		t := toks[i]
		if t.isEsc {
			switch {
			case t.raw == ttyStyleEnd:
				activeStyle = false
			case strings.HasPrefix(t.raw, ttyStylePrefix):
				activeStyle = true
			case t.raw == linkEnd:
				activeLink = false
			case strings.HasPrefix(t.raw, "\x1b]8;;"):
				activeLink = true
			}
		}
		sb.WriteString(t.raw)
	}
	if activeLink {
		sb.WriteString(linkEnd)
	}
	if activeStyle {
		sb.WriteString(ttyStyleEnd)
	}
	for i := lastNonSpace + 1; i < len(toks); i++ {
		if toks[i].isAnchor {
			sb.WriteString(toks[i].raw)
		}
	}
	return sb.String()
}

func (m *ttyMathCanvas) checkBox(b mathCellBox) mathCellBox {
	if len(b.lines) > maxTTYMathBoxHeight || b.width > max(m.maxWidth, 256) {
		m.overflow = true
		return mathCellBox{}
	}
	return b
}

func (m *ttyMathCanvas) blankLine(w int, bg style) string {
	if w <= 0 {
		return ""
	}
	sp := strings.Repeat(" ", w)
	if bg.bg.A != 0 {
		return m.styles.mark(sp, style{bg: bg.bg})
	}
	return sp
}

func (m *ttyMathCanvas) singleLineBox(text string, st style) mathCellBox {
	if m.root.fragment != "" {
		text = ttyFragmentText(text)
	}
	if text == "" {
		return mathCellBox{lines: []string{""}, width: 0, baseline: 0}
	}
	w := ansi.StringWidth(text)
	marked := m.styles.mark(text, st)
	return m.checkBox(mathCellBox{lines: []string{marked}, width: w, baseline: 0})
}

func (m *ttyMathCanvas) padHoriz(b mathCellBox, targetW int, align string, bg style) mathCellBox {
	if b.width >= targetW {
		return b
	}
	if len(b.lines) == 0 {
		return mathCellBox{lines: []string{m.blankLine(targetW, bg)}, width: targetW, baseline: 0}
	}
	diff := targetW - b.width
	left := 0
	switch align {
	case "left":
		left = 0
	case "right":
		left = diff
	default:
		left = diff / 2
	}
	right := diff - left
	lPad := m.blankLine(left, bg)
	rPad := m.blankLine(right, bg)
	lines := make([]string, len(b.lines))
	for i, ln := range b.lines {
		lines[i] = lPad + ln + rPad
	}
	return m.checkBox(mathCellBox{lines: lines, width: targetW, baseline: b.baseline})
}

func (m *ttyMathCanvas) joinHoriz(boxes []mathCellBox, bg style) mathCellBox {
	if len(boxes) == 0 {
		return mathCellBox{lines: []string{""}, width: 0, baseline: 0}
	}
	maxAsc, maxDesc, totalW := 0, 0, 0
	for _, b := range boxes {
		if len(b.lines) == 0 {
			continue
		}
		asc := b.baseline
		desc := len(b.lines) - 1 - b.baseline
		if asc > maxAsc {
			maxAsc = asc
		}
		if desc > maxDesc {
			maxDesc = desc
		}
		totalW += b.width
	}
	totalH := maxAsc + 1 + maxDesc
	if totalH > maxTTYMathBoxHeight || totalW > max(m.maxWidth, 256) {
		m.overflow = true
		return mathCellBox{}
	}
	lines := make([]string, totalH)
	for row := 0; row < totalH; row++ {
		var sb strings.Builder
		for _, b := range boxes {
			if len(b.lines) == 0 {
				continue
			}
			localRow := row - (maxAsc - b.baseline)
			if localRow >= 0 && localRow < len(b.lines) {
				sb.WriteString(b.lines[localRow])
			} else {
				sb.WriteString(m.blankLine(b.width, bg))
			}
		}
		lines[row] = sb.String()
	}
	return mathCellBox{lines: lines, width: totalW, baseline: maxAsc}
}

func (m *ttyMathCanvas) stackVert(boxes []mathCellBox, align string, baseline int, bg style) mathCellBox {
	maxW := 0
	totalH := 0
	for _, b := range boxes {
		if b.width > maxW {
			maxW = b.width
		}
		totalH += len(b.lines)
	}
	if totalH == 0 {
		return mathCellBox{lines: []string{""}, width: 0, baseline: 0}
	}
	if totalH > maxTTYMathBoxHeight || maxW > max(m.maxWidth, 256) {
		m.overflow = true
		return mathCellBox{}
	}
	var lines []string
	for _, b := range boxes {
		padded := m.padHoriz(b, maxW, align, bg)
		lines = append(lines, padded.lines...)
	}
	baseline = max(0, min(len(lines)-1, baseline))
	return mathCellBox{lines: lines, width: maxW, baseline: baseline}
}

func (m *ttyMathCanvas) frameBox(inner mathCellBox, s style) mathCellBox {
	if len(inner.lines) == 0 {
		inner = mathCellBox{lines: []string{""}, width: 0, baseline: 0}
	}
	bSt := style{fg: s.borderColor(0), bg: s.bg, bold: s.bold}
	innerW := inner.width + 2
	top := m.styles.mark("┌"+strings.Repeat("─", innerW)+"┐", bSt)
	bot := m.styles.mark("└"+strings.Repeat("─", innerW)+"┘", bSt)
	vBarL := m.styles.mark("│", bSt) + m.blankLine(1, s)
	vBarR := m.blankLine(1, s) + m.styles.mark("│", bSt)
	lines := make([]string, 0, len(inner.lines)+2)
	lines = append(lines, top)
	for _, ln := range inner.lines {
		lines = append(lines, vBarL+ln+vBarR)
	}
	lines = append(lines, bot)
	return m.checkBox(mathCellBox{
		lines:    lines,
		width:    inner.width + 4,
		baseline: inner.baseline + 1,
	})
}

func isBraceFence(op string) bool {
	return op == "{" || op == "}"
}

func canStretchVerticallyTTY(op string) bool {
	switch op {
	case "(", ")", "[", "]", "{", "}", "|", "∣", "‖", "∥", "⌈", "⌉", "⌊", "⌋", "∫", "∬", "∭", "∮":
		return true
	}
	return false
}

func (m *ttyMathCanvas) stretchVertOp(op string, targetH, baseline int, st style) mathCellBox {
	if targetH <= 1 || !canStretchVerticallyTTY(op) {
		return m.singleLineBox(op, st)
	}
	targetH = min(targetH, maxTTYMathBoxHeight)
	baseline = max(0, min(targetH-1, baseline))
	lines := make([]string, targetH)
	piece := func(p string) string { return m.styles.mark(p, st) }
	w := 1

	switch op {
	case "(":
		lines[0] = piece("⎛")
		for i := 1; i < targetH-1; i++ {
			lines[i] = piece("⎜")
		}
		lines[targetH-1] = piece("⎝")
	case ")":
		lines[0] = piece("⎞")
		for i := 1; i < targetH-1; i++ {
			lines[i] = piece("⎟")
		}
		lines[targetH-1] = piece("⎠")
	case "[":
		lines[0] = piece("⎡")
		for i := 1; i < targetH-1; i++ {
			lines[i] = piece("⎢")
		}
		lines[targetH-1] = piece("⎣")
	case "]":
		lines[0] = piece("⎤")
		for i := 1; i < targetH-1; i++ {
			lines[i] = piece("⎥")
		}
		lines[targetH-1] = piece("⎦")
	case "{":
		lines[0] = piece("⎧")
		for i := 1; i < targetH-1; i++ {
			lines[i] = piece("⎪")
		}
		lines[targetH-1] = piece("⎩")
		if targetH >= 3 {
			mid := max(1, min(targetH-2, baseline))
			lines[mid] = piece("⎨")
		}
	case "}":
		lines[0] = piece("⎫")
		for i := 1; i < targetH-1; i++ {
			lines[i] = piece("⎪")
		}
		lines[targetH-1] = piece("⎭")
		if targetH >= 3 {
			mid := max(1, min(targetH-2, baseline))
			lines[mid] = piece("⎬")
		}
	case "|", "∣":
		for i := range lines {
			lines[i] = piece("│")
		}
	case "‖", "∥":
		for i := range lines {
			lines[i] = piece("║")
		}
	case "⌈":
		lines[0] = piece("⎡")
		for i := 1; i < targetH; i++ {
			lines[i] = piece("⎢")
		}
	case "⌉":
		lines[0] = piece("⎤")
		for i := 1; i < targetH; i++ {
			lines[i] = piece("⎥")
		}
	case "⌊":
		for i := 0; i < targetH-1; i++ {
			lines[i] = piece("⎢")
		}
		lines[targetH-1] = piece("⎣")
	case "⌋":
		for i := 0; i < targetH-1; i++ {
			lines[i] = piece("⎥")
		}
		lines[targetH-1] = piece("⎦")
	case "∫", "∬", "∭", "∮":
		rep := 1
		switch op {
		case "∬":
			rep = 2
		case "∭":
			rep = 3
		}
		w = rep
		lines[0] = piece(strings.Repeat("⌠", rep))
		for i := 1; i < targetH-1; i++ {
			if op == "∮" && i == targetH/2 {
				lines[i] = piece("∮")
			} else {
				lines[i] = piece(strings.Repeat("⎮", rep))
			}
		}
		lines[targetH-1] = piece(strings.Repeat("⌡", rep))
	}
	return m.checkBox(mathCellBox{lines: lines, width: w, baseline: baseline})
}

func (m *ttyMathCanvas) stretchHorizOp(op string, targetW int, st style) (mathCellBox, bool) {
	if targetW <= 1 {
		return mathCellBox{}, false
	}
	switch op {
	case "¯", "‾", "_", "─", "\u0304", "\u0305":
		return m.singleLineBox(strings.Repeat("─", targetW), st), true
	case "→", "⟶":
		return m.singleLineBox(strings.Repeat("─", targetW-1)+"→", st), true
	case "←", "⟵":
		return m.singleLineBox("←"+strings.Repeat("─", targetW-1), st), true
	case "↔", "⟷":
		if targetW == 2 {
			return m.singleLineBox("←→", st), true
		}
		return m.singleLineBox("←"+strings.Repeat("─", targetW-2)+"→", st), true
	case "↦", "⟼":
		return m.singleLineBox("├"+strings.Repeat("─", targetW-1)+"→", st), true
	case "↪":
		return m.singleLineBox("↪"+strings.Repeat("─", max(0, targetW-2))+"→", st), true
	case "⇒", "⟹":
		return m.singleLineBox(strings.Repeat("═", targetW-1)+"⇒", st), true
	case "⇐", "⟸":
		return m.singleLineBox("⇐"+strings.Repeat("═", targetW-1), st), true
	case "⇔", "⟺":
		if targetW == 2 {
			return m.singleLineBox("⇐⇒", st), true
		}
		return m.singleLineBox("⇐"+strings.Repeat("═", targetW-2)+"⇒", st), true
	case "⏞", "︵":
		if targetW < 3 {
			return m.padHoriz(m.singleLineBox("⏞", st), targetW, "center", st), true
		}
		left := (targetW - 3) / 2
		right := targetW - 3 - left
		return m.singleLineBox("┌"+strings.Repeat("─", left)+"┴"+strings.Repeat("─", right)+"┐", st), true
	case "⏟", "︶":
		if targetW < 3 {
			return m.padHoriz(m.singleLineBox("⏟", st), targetW, "center", st), true
		}
		left := (targetW - 3) / 2
		right := targetW - 3 - left
		return m.singleLineBox("└"+strings.Repeat("─", left)+"┬"+strings.Repeat("─", right)+"┘", st), true
	}
	return mathCellBox{}, false
}

func (m *ttyMathCanvas) layoutSequence(kids []*node, parentSt style, depth int) mathCellBox {
	if m.overflow || m.err != nil {
		return mathCellBox{}
	}
	type seqItem struct {
		node        *node
		st          style
		box         mathCellBox
		stretchOp   string
		stretchSt   style
		wantStretch bool
		spaceBefore bool
		spaceAfter  bool
	}

	// Detect whether any stretchy curly brace sits in this sequence so 2-row <mtable>
	// (such as \begin{cases}...\end{cases}) or 2-row zero-bar <mfrac> ({n \brace k})
	// leaves a 1-row middle cusp row for '⎨' / '⎬'.
	hasCurlyFence := false
	for _, k := range kids {
		ks := m.d.ttyStyled(k, parentSt)
		if ks.display == "none" || ks.hidden {
			continue
		}
		if k.mathNS && k.tag == "mo" {
			info := inspectTTYMathOp(k, "prefix")
			if info.stretchy && isBraceFence(info.text) {
				hasCurlyFence = true
				break
			}
		}
	}

	var items []seqItem
	hasPrevOperand := false
	prevWasOpenOrOp := true
	prevSpaceAfter := false
	var prevNode *node

	for i, k := range kids {
		if m.overflow || m.err != nil {
			return mathCellBox{}
		}
		if err := m.ctx.Err(); err != nil {
			m.err = err
			return mathCellBox{}
		}
		ks := m.d.ttyStyled(k, parentSt)
		if ks.display == "none" {
			continue
		}

		// Empty <mi/> (TeX '{}=' in aligned environments) establishes a preceding operand.
		if k.mathNS && k.tag == "mi" && !ks.hidden {
			if raw, simple := tokenSimpleTextOnly(k); simple && strings.TrimSpace(raw) == "" {
				if k != m.root && anchorName(k) != "" {
					items = append(items, seqItem{
						node: k,
						st:   ks,
						box:  mathCellBox{lines: []string{anchorMarker(k.id) + anchorEndMarker(k.id)}, width: 0, baseline: 0},
					})
				}
				hasPrevOperand = true
				prevWasOpenOrOp = false
				prevNode = k
				continue
			}
		}

		if cMo, cSt, isEmb := m.d.ttyCoreEmbellishedMO(k, ks, depth); isEmb {
			defaultForm := "infix"
			if !hasPrevOperand || prevWasOpenOrOp {
				rawMo, _ := tokenSimpleTextOnly(cMo)
				if len(kids) > 1 && (i == 0 || isUnaryPrefixCandidate(strings.TrimSpace(rawMo))) {
					defaultForm = "prefix"
				}
			} else if i == len(kids)-1 {
				defaultForm = "postfix"
			}
			opInfo := inspectTTYMathOp(cMo, defaultForm)
			if opInfo.invisible {
				if opInfo.text == "\u2061" && isMultiLetterFuncName(prevNode) && i+1 < len(kids) && !startsWithFence(kids[i+1], m.d, parentSt) && !prevSpaceAfter {
					items = append(items, seqItem{box: m.singleLineBox(" ", parentSt)})
					prevSpaceAfter = true
				}
				continue
			}

			wantLeft := opInfo.lspace && hasPrevOperand && !prevSpaceAfter
			wantRight := opInfo.rspace && i+1 < len(kids)
			if defaultForm == "prefix" && isUnaryPrefixCandidate(opInfo.text) {
				wantLeft = hasPrevOperand && !prevWasOpenOrOp && !prevSpaceAfter
				wantRight = false
			}

			directStretch := k == cMo && opInfo.stretchy && !opInfo.inlineStretch && canStretchVerticallyTTY(opInfo.text)
			var box mathCellBox
			if !directStretch {
				box = m.layoutNode(k, parentSt, ks, depth+1, defaultForm, hasCurlyFence)
			}
			items = append(items, seqItem{
				node:        k,
				st:          ks,
				box:         box,
				stretchOp:   opInfo.text,
				stretchSt:   cSt,
				wantStretch: directStretch,
				spaceBefore: wantLeft,
				spaceAfter:  wantRight,
			})
			isPostFence := opInfo.form == "postfix" && !isOpenFenceOrPunct(opInfo.text)
			hasPrevOperand = true
			prevWasOpenOrOp = !isPostFence && (opInfo.lspace || opInfo.rspace || isOpenFenceOrPunct(opInfo.text))
			prevSpaceAfter = wantRight
			prevNode = k
			continue
		}

		wantWordSpace := isMultiLetterFuncName(prevNode) && !startsWithFence(k, m.d, parentSt) && k.tag != "mspace" && !prevSpaceAfter
		box := m.layoutNode(k, parentSt, ks, depth+1, "", hasCurlyFence)
		items = append(items, seqItem{
			node:        k,
			st:          ks,
			box:         box,
			spaceBefore: wantWordSpace,
		})
		hasPrevOperand = true
		prevWasOpenOrOp = false
		prevSpaceAfter = k.mathNS && k.tag == "mspace" && box.width > 0
		prevNode = k
	}

	if m.overflow || m.err != nil {
		return mathCellBox{}
	}

	maxAsc, maxDesc := 0, 0
	hasNonStretch := false
	for _, it := range items {
		if it.wantStretch || len(it.box.lines) == 0 {
			continue
		}
		hasNonStretch = true
		asc := it.box.baseline
		desc := len(it.box.lines) - 1 - it.box.baseline
		if asc > maxAsc {
			maxAsc = asc
		}
		if desc > maxDesc {
			maxDesc = desc
		}
	}
	targetH := 1
	targetBase := 0
	if hasNonStretch {
		targetH = maxAsc + 1 + maxDesc
		targetBase = maxAsc
	}

	var boxes []mathCellBox
	spBox := m.singleLineBox(" ", parentSt)
	for _, it := range items {
		if it.spaceBefore {
			boxes = append(boxes, spBox)
		}
		b := it.box
		if it.wantStretch {
			// Standalone display integrals stretch to 3 rows even when integrand is height 1.
			h, base := targetH, targetBase
			if h < 3 && parentSt.mathStyle == "normal" && (it.stretchOp == "∫" || it.stretchOp == "∬" || it.stretchOp == "∭" || it.stretchOp == "∮") {
				h, base = 3, 1
			}
			b = m.stretchVertOp(it.stretchOp, h, base, it.stretchSt)
			b = m.wrapNodeMarkers(it.node, parentSt, it.st, b)
		}
		boxes = append(boxes, b)
		if it.spaceAfter {
			boxes = append(boxes, spBox)
		}
	}
	return m.joinHoriz(boxes, parentSt)
}

func (m *ttyMathCanvas) wrapNodeMarkers(n *node, parentSt, s style, b mathCellBox) mathCellBox {
	if n == nil || len(b.lines) == 0 {
		return b
	}
	if n.tag == "a" && s.linkID != 0 {
		ls := linkStart(s.linkID)
		le := linkEnd
		if parentSt.linkID != 0 {
			le += linkStart(parentSt.linkID)
		}
		for i := range b.lines {
			b.lines[i] = ls + b.lines[i] + le
		}
	}
	if n != m.root && anchorName(n) != "" {
		b.lines[0] = anchorMarker(n.id) + b.lines[0]
		b.lines[len(b.lines)-1] = b.lines[len(b.lines)-1] + anchorEndMarker(n.id)
	}
	return b
}

func (m *ttyMathCanvas) maskPhantomBox(b mathCellBox, s style) mathCellBox {
	if len(b.lines) == 0 {
		return mathCellBox{lines: []string{""}, width: 0, baseline: 0}
	}
	blank := m.blankLine(b.width, s)
	lines := make([]string, len(b.lines))
	for i := range lines {
		lines[i] = blank
	}
	return mathCellBox{lines: lines, width: b.width, baseline: b.baseline}
}

func (m *ttyMathCanvas) layoutNode(n *node, parentSt, s style, depth int, forcedForm string, oddBraceHint bool) (box mathCellBox) {
	if n == nil || m.overflow || m.err != nil || depth > maxTTYMathDepth {
		if depth > maxTTYMathDepth {
			m.overflow = true
		}
		return mathCellBox{}
	}
	if err := m.ctx.Err(); err != nil {
		m.err = err
		return mathCellBox{}
	}
	m.nodes++
	if m.nodes > maxTTYMathNodes {
		m.overflow = true
		return mathCellBox{}
	}
	if s.display == "none" {
		return mathCellBox{}
	}

	defer func() {
		if m.overflow || m.err != nil {
			return
		}
		if s.hidden {
			box = m.maskPhantomBox(box, parentSt)
		} else if n != m.root && s.bw[0] > 0 && s.bw[1] > 0 && s.bw[2] > 0 && s.bw[3] > 0 && n.tag != "mtd" && n.tag != "mtr" && n.tag != "mtable" {
			box = m.frameBox(box, s)
		}
		box = m.wrapNodeMarkers(n, parentSt, s, box)
	}()

	if n.tag == "a" {
		return m.layoutSequence(m.d.ttyVisibleMathChildren(n, s), s, depth+1)
	}

	if !n.mathNS {
		var parts []mathCellBox
		for _, c := range n.children {
			if c.tag == "" {
				txt := collapseSpaces(cleanText(c.text))
				if txt != "" {
					norm, mB, mI, mM := normalizeTTYMathText(txt)
					st := s
					st.bold = st.bold || mB
					st.italic = st.italic || mI
					st.mono = st.mono || mM
					parts = append(parts, m.singleLineBox(norm, st))
				}
				continue
			}
			cs := m.d.ttyStyled(c, s)
			parts = append(parts, m.layoutNode(c, s, cs, depth+1, "", false))
		}
		return m.joinHoriz(parts, s)
	}

	switch n.tag {
	case "mi":
		raw, simple := tokenSimpleTextOnly(n)
		if !simple {
			box = m.layoutNonSimpleToken(n, s, depth+1)
			break
		}
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			box = mathCellBox{lines: []string{""}, width: 0, baseline: 0}
			break
		}
		txt, mBold, mItalic, mMono := normalizeTTYMathText(trimmed)
		singleChar := utf8.RuneCountInString(txt) == 1
		upright := asciiEqualFold(n.attrs["mathvariant"], "normal") || s.textTransform == "none"
		st := s
		st.bold = st.bold || mBold
		st.italic = st.italic || mItalic || (singleChar && !upright)
		st.mono = st.mono || mMono
		box = m.singleLineBox(txt, st)

	case "mn", "mtext", "ms":
		raw, simple := tokenSimpleTextOnly(n)
		if !simple {
			box = m.layoutNonSimpleToken(n, s, depth+1)
			break
		}
		if n.tag == "ms" {
			lq := n.attrs["lquote"]
			if lq == "" {
				lq = `"`
			}
			rq := n.attrs["rquote"]
			if rq == "" {
				rq = `"`
			}
			raw = lq + raw + rq
		} else if n.tag != "mtext" {
			raw = strings.TrimSpace(raw)
		}
		txt, mBold, mItalic, mMono := normalizeTTYMathText(raw)
		st := s
		st.bold = st.bold || mBold
		st.italic = st.italic || mItalic
		st.mono = st.mono || mMono
		box = m.singleLineBox(txt, st)

	case "mspace":
		wAttr := strings.TrimSpace(n.attrs["width"])
		cells := 0
		if wAttr != "" && !isExplicitZeroSpaceAttr(wAttr) {
			cells = 1
			if l, ok := parseStrictLength(wAttr, true, false); ok && l.unit == lengthEM && l.value >= 1.5 {
				cells = min(4, int(l.value+0.5))
			}
		}
		box = mathCellBox{lines: []string{m.blankLine(cells, s)}, width: cells, baseline: 0}

	case "mo":
		defForm := forcedForm
		if defForm == "" {
			defForm = "infix"
		}
		info := inspectTTYMathOp(n, defForm)
		if info.invisible || info.text == "" {
			box = mathCellBox{lines: []string{""}, width: 0, baseline: 0}
			break
		}
		if s.mathStyle == "normal" && (info.text == "∫" || info.text == "∬" || info.text == "∭" || info.text == "∮") {
			box = m.stretchVertOp(info.text, 3, 1, s)
			break
		}
		box = m.singleLineBox(info.text, s)

	case "mfrac":
		kids := m.d.ttyVisibleMathChildren(n, s)
		if len(kids) != 2 {
			box = m.layoutSequence(kids, s, depth+1)
			break
		}
		num := m.layoutNode(kids[0], s, m.d.ttyStyled(kids[0], s), depth+1, "", false)
		den := m.layoutNode(kids[1], s, m.d.ttyStyled(kids[1], s), depth+1, "", false)
		if m.overflow || m.err != nil {
			return mathCellBox{}
		}
		if isZeroLineThickness(n) {
			w := max(num.width, den.width)
			var parts []mathCellBox
			parts = append(parts, m.padHoriz(num, w, "center", s))
			if oddBraceHint && num.height() == 1 && den.height() == 1 {
				parts = append(parts, mathCellBox{lines: []string{m.blankLine(w, s)}, width: w, baseline: 0})
			}
			parts = append(parts, m.padHoriz(den, w, "center", s))
			totalH := 0
			for _, p := range parts {
				totalH += len(p.lines)
			}
			box = m.stackVert(parts, "center", max(0, (totalH-1)/2), s)
			break
		}
		barW := max(1, max(num.width, den.width))
		if num.height() > 1 || den.height() > 1 {
			barW += 2
		}
		bar := m.singleLineBox(strings.Repeat("─", barW), s)
		box = m.stackVert([]mathCellBox{num, bar, den}, "center", num.height(), s)

	case "msqrt":
		inner := m.layoutSequence(m.d.ttyVisibleMathChildren(n, s), s, depth+1)
		if m.overflow || m.err != nil {
			return mathCellBox{}
		}
		box = m.buildRadicalBox(inner, mathCellBox{}, s)

	case "mroot":
		kids := m.d.ttyVisibleMathChildren(n, s)
		if len(kids) != 2 {
			box = m.layoutSequence(kids, s, depth+1)
			break
		}
		inner := m.layoutNode(kids[0], s, m.d.ttyStyled(kids[0], s), depth+1, "", false)
		deg := m.layoutNode(kids[1], s, m.d.ttyStyled(kids[1], s), depth+1, "", false)
		if m.overflow || m.err != nil {
			return mathCellBox{}
		}
		box = m.buildRadicalBox(inner, deg, s)

	case "msub", "msup", "msubsup":
		box = m.layoutScripts2D(n, s, depth, forcedForm)

	case "munder", "mover", "munderover":
		box = m.layoutUnderOver2D(n, s, depth, forcedForm)

	case "mmultiscripts":
		box = m.layoutMultiscripts2D(n, s, depth, forcedForm)

	case "mpadded":
		inner := m.layoutSequence(m.d.ttyVisibleMathChildren(n, s), s, depth+1)
		if m.overflow || m.err != nil {
			return mathCellBox{}
		}
		// Honor zero-width (\vphantom) and hidden zero-height (\hphantom) adjustments without clipping visible text.
		if isExplicitZeroSpaceAttr(n.attrs["width"]) && (s.hidden || innerContainsHiddenOnly(n, m.d, s)) {
			lines := make([]string, max(1, len(inner.lines)))
			box = mathCellBox{lines: lines, width: 0, baseline: inner.baseline}
			break
		}
		if isExplicitZeroSpaceAttr(n.attrs["height"]) && isExplicitZeroSpaceAttr(n.attrs["depth"]) && (s.hidden || innerContainsHiddenOnly(n, m.d, s)) {
			box = mathCellBox{lines: []string{m.blankLine(inner.width, s)}, width: inner.width, baseline: 0}
			break
		}
		box = inner

	case "mtable":
		box = m.layoutTable2D(n, s, depth+1, oddBraceHint)

	default:
		box = m.layoutSequence(m.d.ttyVisibleMathChildren(n, s), s, depth+1)
	}

	return box
}

func innerContainsHiddenOnly(n *node, d *Document, s style) bool {
	kids := d.ttyVisibleMathChildren(n, s)
	if len(kids) == 0 {
		return false
	}
	for _, k := range kids {
		ks := d.ttyStyled(k, s)
		if !ks.hidden {
			return false
		}
	}
	return true
}

func (m *ttyMathCanvas) layoutNonSimpleToken(n *node, s style, depth int) mathCellBox {
	var parts []mathCellBox
	for _, c := range n.children {
		if c.tag == "" {
			txt, mB, mI, mM := normalizeTTYMathText(c.text)
			if txt != "" {
				st := s
				st.bold = st.bold || mB
				st.italic = st.italic || mI
				st.mono = st.mono || mM
				parts = append(parts, m.singleLineBox(txt, st))
			}
			continue
		}
		cs := m.d.ttyStyled(c, s)
		parts = append(parts, m.layoutNode(c, s, cs, depth+1, "", false))
	}
	return m.joinHoriz(parts, s)
}

func (m *ttyMathCanvas) buildRadicalBox(inner, deg mathCellBox, s style) mathCellBox {
	if len(inner.lines) == 0 || inner.width == 0 {
		inner = m.singleLineBox(" ", s)
	}
	degW := deg.width
	degPad := m.blankLine(degW, s)
	totalH := 1 + len(inner.lines)
	degH := len(deg.lines)
	extraTop := 0
	// Place degree index directly above the surd hook (row totalH - 2).
	degBottomRow := totalH - 2
	if degW > 0 && degH-1 > degBottomRow {
		extraTop = (degH - 1) - degBottomRow
		totalH += extraTop
		degBottomRow += extraTop
	}
	degStartRow := degBottomRow - degH + 1

	lines := make([]string, totalH)
	barRow := extraTop
	for row := 0; row < totalH; row++ {
		leftDeg := degPad
		if degW > 0 && row >= degStartRow && row < degStartRow+degH {
			leftDeg = deg.lines[row-degStartRow]
		}
		switch {
		case row < barRow:
			lines[row] = leftDeg + m.blankLine(1+inner.width, s)
		case row == barRow:
			lines[row] = leftDeg + m.styles.mark("┌"+strings.Repeat("─", inner.width), s)
		case row < totalH-1:
			innerRow := row - barRow - 1
			lines[row] = leftDeg + m.styles.mark("│", s) + inner.lines[innerRow]
		default:
			innerRow := row - barRow - 1
			lines[row] = leftDeg + m.styles.mark("√", s) + inner.lines[innerRow]
		}
	}
	return m.checkBox(mathCellBox{
		lines:    lines,
		width:    degW + 1 + inner.width,
		baseline: barRow + 1 + inner.baseline,
	})
}

func (m *ttyMathCanvas) attachSideScripts2D(base mathCellBox, sub, sup *mathCellBox, leftSide bool, bg style) mathCellBox {
	if sub == nil && sup == nil {
		return base
	}
	if len(base.lines) == 0 {
		base = mathCellBox{lines: []string{""}, width: 0, baseline: 0}
	}
	supH, subH, scW := 0, 0, 0
	if sup != nil {
		supH = len(sup.lines)
		scW = max(scW, sup.width)
	}
	if sub != nil {
		subH = len(sub.lines)
		scW = max(scW, sub.width)
	}
	if scW == 0 {
		return base
	}

	// Base occupies rows [topShift .. topShift + len(base.lines) - 1].
	// For height-1 bases: sup sits directly above row 0, sub sits directly below row 0.
	// For taller bases (e.g. integrals or tall delimiters): sup aligns near the top of base
	// and sub aligns near the bottom of base, separated by at least 1 row if both exist.
	var supStart, subStart int
	if len(base.lines) == 1 {
		supStart = -supH
		subStart = 1
	} else {
		supStart = 1 - supH
		subStart = len(base.lines) - 1
		if sup != nil && sub != nil && supStart+supH > subStart {
			subStart = supStart + supH
		}
	}

	minRow := 0
	maxRow := len(base.lines) - 1
	if sup != nil && supH > 0 {
		minRow = min(minRow, supStart)
		maxRow = max(maxRow, supStart+supH-1)
	}
	if sub != nil && subH > 0 {
		minRow = min(minRow, subStart)
		maxRow = max(maxRow, subStart+subH-1)
	}

	totalH := maxRow - minRow + 1
	totalW := base.width + scW
	if totalH > maxTTYMathBoxHeight || totalW > max(m.maxWidth, 256) {
		m.overflow = true
		return mathCellBox{}
	}

	align := "left"
	if leftSide {
		align = "right"
	}
	var supPad, subPad mathCellBox
	if sup != nil {
		supPad = m.padHoriz(*sup, scW, align, bg)
	}
	if sub != nil {
		subPad = m.padHoriz(*sub, scW, align, bg)
	}
	blankBase := m.blankLine(base.width, bg)
	blankSc := m.blankLine(scW, bg)

	lines := make([]string, totalH)
	for i := 0; i < totalH; i++ {
		r := minRow + i
		bPart := blankBase
		if r >= 0 && r < len(base.lines) {
			bPart = base.lines[r]
		}
		sPart := blankSc
		if sup != nil && r >= supStart && r < supStart+supH {
			sPart = supPad.lines[r-supStart]
		} else if sub != nil && r >= subStart && r < subStart+subH {
			sPart = subPad.lines[r-subStart]
		}
		if leftSide {
			lines[i] = sPart + bPart
		} else {
			lines[i] = bPart + sPart
		}
	}
	return mathCellBox{
		lines:    lines,
		width:    totalW,
		baseline: base.baseline - minRow,
	}
}

func (m *ttyMathCanvas) layoutScripts2D(n *node, s style, depth int, forcedForm string) mathCellBox {
	kids := m.d.ttyVisibleMathChildren(n, s)
	if len(kids) < 2 {
		return m.layoutSequence(kids, s, depth+1)
	}
	baseSt := m.d.ttyStyled(kids[0], s)
	base := m.layoutNode(kids[0], s, baseSt, depth+1, forcedForm, false)
	if m.overflow || m.err != nil {
		return mathCellBox{}
	}

	tryCompactScript := func(scNode *node, table map[rune]rune) (mathCellBox, string, bool) {
		scSt := m.d.ttyStyled(scNode, s)
		if scSt.hidden {
			return mathCellBox{}, "", false
		}
		plain, ok := m.d.extractCompactScriptText(scNode, s)
		if !ok || plain == "" {
			return mathCellBox{}, "", false
		}
		if mapped, ok := tryMapScriptString(plain, table); ok {
			return m.singleLineBox(mapped, scSt), plain, true
		}
		return mathCellBox{}, "", false
	}

	switch n.tag {
	case "msub":
		if base.height() == 1 {
			if cSub, _, ok := tryCompactScript(kids[1], ttyInlineSubscripts); ok {
				return m.joinHoriz([]mathCellBox{base, cSub}, s)
			}
		}
		sub := m.layoutNode(kids[1], s, m.d.ttyStyled(kids[1], s), depth+1, "", false)
		return m.attachSideScripts2D(base, &sub, nil, false, s)

	case "msup":
		if base.height() == 1 {
			if cSup, _, ok := tryCompactScript(kids[1], ttyDisplaySuperscripts); ok {
				return m.joinHoriz([]mathCellBox{base, cSup}, s)
			}
		}
		sup := m.layoutNode(kids[1], s, m.d.ttyStyled(kids[1], s), depth+1, "", false)
		return m.attachSideScripts2D(base, nil, &sup, false, s)

	case "msubsup":
		if len(kids) < 3 {
			return m.layoutSequence(kids, s, depth+1)
		}
		if base.height() == 1 {
			cSub, _, okSub := tryCompactScript(kids[1], ttyInlineSubscripts)
			cSup, supPlain, okSup := tryCompactScript(kids[2], ttyDisplaySuperscripts)
			if okSub && okSup {
				if isPrimeScript(supPlain) {
					return m.joinHoriz([]mathCellBox{base, cSup, cSub}, s)
				}
				return m.joinHoriz([]mathCellBox{base, cSub, cSup}, s)
			}
		}
		sub := m.layoutNode(kids[1], s, m.d.ttyStyled(kids[1], s), depth+1, "", false)
		sup := m.layoutNode(kids[2], s, m.d.ttyStyled(kids[2], s), depth+1, "", false)
		return m.attachSideScripts2D(base, &sub, &sup, false, s)
	}
	return base
}

func (m *ttyMathCanvas) layoutUnderOver2D(n *node, s style, depth int, forcedForm string) mathCellBox {
	kids := m.d.ttyVisibleMathChildren(n, s)
	if len(kids) < 2 {
		return m.layoutSequence(kids, s, depth+1)
	}

	// MathML Core §3.4.4 / §3.4.6: when math-style is compact and base is an embellished
	// operator with movablelimits=true, delegate to side-script layout.
	baseSt := m.d.ttyStyled(kids[0], s)
	if s.mathStyle == "compact" {
		if cMo, _, isEmb := m.d.ttyCoreEmbellishedMO(kids[0], baseSt, depth); isEmb {
			if inspectTTYMathOp(cMo, "prefix").movablelimits {
				clone := *n
				switch n.tag {
				case "munder":
					clone.tag = "msub"
				case "mover":
					clone.tag = "msup"
				case "munderover":
					clone.tag = "msubsup"
				}
				return m.layoutScripts2D(&clone, s, depth, forcedForm)
			}
		}
	}

	base := m.layoutNode(kids[0], s, baseSt, depth+1, forcedForm, false)
	if m.overflow || m.err != nil {
		return mathCellBox{}
	}

	var underNode, overNode *node
	switch n.tag {
	case "munder":
		underNode = kids[1]
	case "mover":
		overNode = kids[1]
	case "munderover":
		if len(kids) < 3 {
			return m.layoutSequence(kids, s, depth+1)
		}
		underNode = kids[1]
		overNode = kids[2]
	}

	// Single-char non-stretchy combining accents (e.g. \hat{x}, \dot{x}, \vec{v}) stay 1 row high.
	if n.tag == "mover" && base.height() == 1 && base.width == 1 && anchorName(overNode) == "" {
		if overNode.mathNS && overNode.tag == "mo" {
			info := inspectTTYMathOp(overNode, "postfix")
			if !info.stretchy {
				if comb := inlineCombiningAccent(info.text); comb != "" {
					rawBase := ansi.Strip(base.lines[0])
					return m.singleLineBox(rawBase+comb, baseSt)
				}
			}
		}
	}

	var underBox, overBox mathCellBox
	hasUnder, hasOver := underNode != nil, overNode != nil
	if hasUnder {
		uSt := m.d.ttyStyled(underNode, s)
		underBox = m.layoutNode(underNode, s, uSt, depth+1, "", false)
		if underNode.mathNS && underNode.tag == "mo" && !uSt.hidden {
			info := inspectTTYMathOp(underNode, "postfix")
			if info.stretchy || info.inlineStretch {
				if stretched, ok := m.stretchHorizOp(info.text, base.width, uSt); ok {
					underBox = m.wrapNodeMarkers(underNode, s, uSt, stretched)
				}
			}
		}
	}
	if hasOver {
		oSt := m.d.ttyStyled(overNode, s)
		overBox = m.layoutNode(overNode, s, oSt, depth+1, "", false)
		if overNode.mathNS && overNode.tag == "mo" && !oSt.hidden {
			info := inspectTTYMathOp(overNode, "postfix")
			if info.stretchy || info.inlineStretch {
				if stretched, ok := m.stretchHorizOp(info.text, base.width, oSt); ok {
					overBox = m.wrapNodeMarkers(overNode, s, oSt, stretched)
				}
			}
		}
	}

	// Stretch extensible horizontal arrows in base (e.g. \xrightarrow{f \circ g}).
	if kids[0].mathNS && kids[0].tag == "mo" && !baseSt.hidden {
		info := inspectTTYMathOp(kids[0], forcedForm)
		if info.stretchy || info.inlineStretch {
			targetW := max(base.width, max(underBox.width, overBox.width)+2)
			if stretched, ok := m.stretchHorizOp(info.text, targetW, baseSt); ok {
				base = m.wrapNodeMarkers(kids[0], s, baseSt, stretched)
			}
		}
	}

	var parts []mathCellBox
	baseRowOffset := 0
	if hasOver && overBox.height() > 0 {
		parts = append(parts, overBox)
		baseRowOffset = overBox.height()
	}
	parts = append(parts, base)
	if hasUnder && underBox.height() > 0 {
		parts = append(parts, underBox)
	}
	return m.stackVert(parts, "center", baseRowOffset+base.baseline, s)
}

func (m *ttyMathCanvas) layoutMultiscripts2D(n *node, s style, depth int, forcedForm string) mathCellBox {
	kids := m.d.ttyVisibleMathChildren(n, s)
	if len(kids) == 0 {
		return mathCellBox{lines: []string{""}, width: 0, baseline: 0}
	}
	base := m.layoutNode(kids[0], s, m.d.ttyStyled(kids[0], s), depth+1, forcedForm, false)
	if m.overflow || m.err != nil {
		return mathCellBox{}
	}

	var post, pre [][2]*node
	inPre := false
	for i := 1; i < len(kids); {
		if kids[i].tag == "mprescripts" {
			inPre = true
			i++
			continue
		}
		var sub, sup *node
		sub = kids[i]
		if i+1 < len(kids) && kids[i+1].tag != "mprescripts" {
			sup = kids[i+1]
			i += 2
		} else {
			i++
		}
		if inPre {
			pre = append(pre, [2]*node{sub, sup})
		} else {
			post = append(post, [2]*node{sub, sup})
		}
	}

	buildPair := func(pair [2]*node) (*mathCellBox, *mathCellBox) {
		var subPtr, supPtr *mathCellBox
		if pair[0] != nil && pair[0].tag != "none" {
			b := m.layoutNode(pair[0], s, m.d.ttyStyled(pair[0], s), depth+1, "", false)
			if b.width > 0 {
				subPtr = &b
			}
		}
		if pair[1] != nil && pair[1].tag != "none" {
			b := m.layoutNode(pair[1], s, m.d.ttyStyled(pair[1], s), depth+1, "", false)
			if b.width > 0 {
				supPtr = &b
			}
		}
		return subPtr, supPtr
	}

	cur := base
	for i := len(pre) - 1; i >= 0; i-- {
		subPtr, supPtr := buildPair(pre[i])
		cur = m.attachSideScripts2D(cur, subPtr, supPtr, true, s)
	}
	for _, p := range post {
		subPtr, supPtr := buildPair(p)
		cur = m.attachSideScripts2D(cur, subPtr, supPtr, false, s)
	}
	return cur
}

// ttyMathTablePlace returns the first column at or after col where span cells
// of row are free, and the span to use there. Past the last column that can
// hold the whole span, the span shrinks to the free run at the first free
// column; a returned column of len(row) means the row is full.
func ttyMathTablePlace[T any](row []*T, col, span int) (int, int) {
	free := func(c, n int) int {
		k := 0
		for k < n && c+k < len(row) && row[c+k] == nil {
			k++
		}
		return k
	}
	for c := col; c+span <= len(row); c++ {
		if free(c, span) == span {
			return c, span
		}
	}
	for c := col; c < len(row); c++ {
		if k := free(c, span); k > 0 {
			return c, k
		}
	}
	return len(row), 1
}

func (m *ttyMathCanvas) layoutTable2D(n *node, s style, depth int, oddBraceHint bool) mathCellBox {
	type mtdCell struct {
		box        mathCellBox
		align      string
		colSpan    int
		rowSpan    int
		zeroPadL   bool
		zeroPadR   bool
		borderTop  bool
		borderBot  bool
		borderLeft bool
		borderRgt  bool
	}

	var rowNodes []*node
	for _, c := range m.d.ttyVisibleMathChildren(n, s) {
		if c.tag != "mtr" {
			continue
		}
		if len(rowNodes) >= maxTTYMathTableRows {
			if n.fragment != "" {
				m.err = ttyFragmentLimit(n, "TTY math table rows")
				return mathCellBox{}
			}
			break
		}
		rowNodes = append(rowNodes, c)
	}
	if len(rowNodes) == 0 {
		return mathCellBox{lines: []string{""}, width: 0, baseline: 0}
	}

	colAlignAttr := strings.Fields(strings.ToLower(n.attrs["columnalign"]))
	grid := make([][]*mtdCell, len(rowNodes))
	for r := range grid {
		grid[r] = make([]*mtdCell, maxTTYMathTableCols)
	}
	rowAnchors := make([][2]string, len(rowNodes))
	numCols := 0
	anyMultiLineCell := false

	for r, rn := range rowNodes {
		rs := m.d.ttyStyled(rn, s)
		if rn != m.root && anchorName(rn) != "" {
			rowAnchors[r] = [2]string{anchorMarker(rn.id), anchorEndMarker(rn.id)}
		}
		col := 0
		for _, cn := range m.d.ttyVisibleMathChildren(rn, rs) {
			if cn.tag != "mtd" {
				continue
			}
			cSpan := 1
			if v, err := strconv.Atoi(strings.TrimSpace(cn.attrs["columnspan"])); err == nil && v > 1 {
				cSpan = min(v, maxTTYMathTableCols)
			}
			// Place the cell where its whole span is free in this row, as the
			// pixel placer does: a cell carried down by rowspan must never be
			// partly overwritten. Columns are filled in rows from each cell's
			// origin, so a free row r means a free rectangle below it too.
			col, cSpan = ttyMathTablePlace(grid[r], col, cSpan)
			if col >= maxTTYMathTableCols {
				if n.fragment != "" {
					m.err = ttyFragmentLimit(n, "TTY math table columns")
					return mathCellBox{}
				}
				break
			}
			cs := m.d.ttyStyled(cn, rs)
			rSpan := 1
			if v, err := strconv.Atoi(strings.TrimSpace(cn.attrs["rowspan"])); err == nil && v > 1 {
				rSpan = min(v, len(rowNodes)-r)
			}

			align := cs.align
			if ca := strings.ToLower(strings.TrimSpace(cn.attrs["columnalign"])); ca == "left" || ca == "center" || ca == "right" {
				align = ca
			} else if align == "" && col < len(colAlignAttr) {
				align = colAlignAttr[col]
			}
			if align != "left" && align != "right" {
				align = "center"
			}

			b := m.layoutSequence(m.d.ttyVisibleMathChildren(cn, cs), cs, depth+1)
			if cs.hidden {
				b = m.maskPhantomBox(b, rs)
			}
			b = m.wrapNodeMarkers(cn, rs, cs, b)
			if m.overflow || m.err != nil {
				return mathCellBox{}
			}
			if b.height() > 1 {
				anyMultiLineCell = true
			}

			mc := &mtdCell{
				box:        b,
				align:      align,
				colSpan:    cSpan,
				rowSpan:    rSpan,
				zeroPadL:   cs.padding[3].unit != lengthUnset && cs.padding[3].value <= 0,
				zeroPadR:   cs.padding[1].unit != lengthUnset && cs.padding[1].value <= 0,
				borderTop:  cs.bw[0] > 0 || rs.bw[0] > 0,
				borderBot:  cs.bw[2] > 0 || rs.bw[2] > 0,
				borderLeft: cs.bw[3] > 0,
				borderRgt:  cs.bw[1] > 0,
			}
			for dr := 0; dr < rSpan; dr++ {
				for dc := 0; dc < cSpan; dc++ {
					grid[r+dr][col+dc] = mc
				}
			}
			col += cSpan
			if col > numCols {
				numCols = col
			}
		}
	}

	if numCols == 0 {
		return mathCellBox{lines: []string{""}, width: 0, baseline: 0}
	}

	colWidths := make([]int, numCols)
	colZeroRight := make([]bool, numCols)
	colZeroLeft := make([]bool, numCols)
	for c := 0; c < numCols; c++ {
		colZeroRight[c] = true
		colZeroLeft[c] = true
	}
	vBarBefore := make([]bool, numCols+1)
	hBarBefore := make([]bool, len(rowNodes)+1)

	for r := 0; r < len(rowNodes); r++ {
		for c := 0; c < numCols; c++ {
			mc := grid[r][c]
			if mc == nil {
				continue
			}
			isOrigin := (r == 0 || grid[r-1][c] != mc) && (c == 0 || grid[r][c-1] != mc)
			if !isOrigin {
				continue
			}
			if mc.colSpan == 1 {
				colWidths[c] = max(colWidths[c], mc.box.width)
				colZeroRight[c] = colZeroRight[c] && mc.zeroPadR
				colZeroLeft[c] = colZeroLeft[c] && mc.zeroPadL
			}
			if mc.borderTop {
				hBarBefore[r] = true
			}
			if mc.borderBot {
				hBarBefore[r+mc.rowSpan] = true
			}
			if mc.borderLeft {
				vBarBefore[c] = true
			}
			if mc.borderRgt {
				vBarBefore[c+mc.colSpan] = true
			}
		}
	}

	colSep := func(c int) string {
		if c == 0 {
			if vBarBefore[0] {
				return m.styles.mark("│ ", s)
			}
			return ""
		}
		if c == numCols {
			if vBarBefore[numCols] {
				return m.styles.mark(" │", s)
			}
			return ""
		}
		if vBarBefore[c] {
			return m.styles.mark(" │ ", s)
		}
		if colZeroRight[c-1] && colZeroLeft[c] {
			return ""
		}
		return m.blankLine(2, s)
	}
	colSepWidth := func(c int) int {
		if c == 0 {
			if vBarBefore[0] {
				return 2
			}
			return 0
		}
		if c == numCols {
			if vBarBefore[numCols] {
				return 2
			}
			return 0
		}
		if vBarBefore[c] {
			return 3
		}
		if colZeroRight[c-1] && colZeroLeft[c] {
			return 0
		}
		return 2
	}

	// Second pass for colspan > 1 widths.
	for r := 0; r < len(rowNodes); r++ {
		for c := 0; c < numCols; c++ {
			mc := grid[r][c]
			if mc == nil || mc.colSpan <= 1 {
				continue
			}
			if (r > 0 && grid[r-1][c] == mc) || (c > 0 && grid[r][c-1] == mc) {
				continue
			}
			spanW := 0
			for dc := 0; dc < mc.colSpan; dc++ {
				spanW += colWidths[c+dc]
				if dc > 0 {
					spanW += colSepWidth(c + dc)
				}
			}
			if mc.box.width > spanW {
				extra := mc.box.width - spanW
				perCol := extra / mc.colSpan
				rem := extra % mc.colSpan
				for dc := 0; dc < mc.colSpan; dc++ {
					colWidths[c+dc] += perCol
					if dc < rem {
						colWidths[c+dc]++
					}
				}
			}
		}
	}

	totalW := colSepWidth(0) + colSepWidth(numCols)
	for c := 0; c < numCols; c++ {
		totalW += colWidths[c]
		if c > 0 {
			totalW += colSepWidth(c)
		}
	}
	if totalW > max(m.maxWidth, 256) {
		m.overflow = true
		return mathCellBox{}
	}

	buildRuleLine := func() string {
		var sb strings.Builder
		if vBarBefore[0] {
			sb.WriteString("├─")
		}
		for c := 0; c < numCols; c++ {
			if c > 0 {
				switch colSepWidth(c) {
				case 3:
					sb.WriteString("─┼─")
				case 2:
					sb.WriteString("──")
				}
			}
			sb.WriteString(strings.Repeat("─", colWidths[c]))
		}
		if vBarBefore[numCols] {
			sb.WriteString("─┤")
		}
		return m.styles.mark(sb.String(), s)
	}

	wantBlankRowSep := anyMultiLineCell || (oddBraceHint && len(rowNodes) == 2 && !hBarBefore[1])
	var outLines []string

	if hBarBefore[0] {
		outLines = append(outLines, buildRuleLine())
	}
	for r := 0; r < len(rowNodes); r++ {
		if r > 0 {
			if hBarBefore[r] {
				outLines = append(outLines, buildRuleLine())
			} else if wantBlankRowSep {
				var sb strings.Builder
				sb.WriteString(colSep(0))
				for c := 0; c < numCols; c++ {
					if c > 0 {
						sb.WriteString(colSep(c))
					}
					sb.WriteString(m.blankLine(colWidths[c], s))
				}
				sb.WriteString(colSep(numCols))
				outLines = append(outLines, sb.String())
			}
		}

		maxAsc, maxDesc := 0, 0
		for c := 0; c < numCols; {
			mc := grid[r][c]
			if mc == nil || mc.rowSpan > 1 {
				c++
				continue
			}
			asc := mc.box.baseline
			desc := max(0, len(mc.box.lines)-1-mc.box.baseline)
			maxAsc = max(maxAsc, asc)
			maxDesc = max(maxDesc, desc)
			c += mc.colSpan
		}
		rowH := maxAsc + 1 + maxDesc
		if len(outLines)+rowH > maxTTYMathBoxHeight {
			m.overflow = true
			return mathCellBox{}
		}

		for subRow := 0; subRow < rowH; subRow++ {
			var sb strings.Builder
			if subRow == 0 && rowAnchors[r][0] != "" {
				sb.WriteString(rowAnchors[r][0])
			}
			sb.WriteString(colSep(0))
			for c := 0; c < numCols; {
				if c > 0 {
					sb.WriteString(colSep(c))
				}
				mc := grid[r][c]
				if mc == nil {
					sb.WriteString(m.blankLine(colWidths[c], s))
					c++
					continue
				}
				span := mc.colSpan
				cellTargetW := 0
				for dc := 0; dc < span; dc++ {
					cellTargetW += colWidths[c+dc]
					if dc > 0 {
						cellTargetW += colSepWidth(c + dc)
					}
				}
				padded := m.padHoriz(mc.box, cellTargetW, mc.align, s)
				localRow := subRow - (maxAsc - padded.baseline)
				if mc.rowSpan > 1 {
					// Top-align rowspanned cells starting at their origin row.
					originR := r
					for originR > 0 && grid[originR-1][c] == mc {
						originR--
					}
					localRow = (r - originR) + subRow
				}
				if localRow >= 0 && localRow < len(padded.lines) {
					sb.WriteString(padded.lines[localRow])
				} else {
					sb.WriteString(m.blankLine(cellTargetW, s))
				}
				c += span
			}
			sb.WriteString(colSep(numCols))
			if subRow == rowH-1 && rowAnchors[r][1] != "" {
				sb.WriteString(rowAnchors[r][1])
			}
			outLines = append(outLines, sb.String())
		}
	}
	if hBarBefore[len(rowNodes)] {
		outLines = append(outLines, buildRuleLine())
	}

	if len(outLines) == 0 {
		return mathCellBox{lines: []string{""}, width: 0, baseline: 0}
	}
	return m.checkBox(mathCellBox{
		lines:    outLines,
		width:    totalW,
		baseline: (len(outLines) - 1) / 2,
	})
}
