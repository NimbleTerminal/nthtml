package document

import (
	"image/color"
	"math"
	"sort"
	"strconv"
	"strings"
)

const (
	maxMediaDepth        = 8
	maxMediaPreludeBytes = 1024
	// TTYWidthPxPerColumn is the CSS pixel width assumed per terminal column when
	// evaluating @media width queries in TTY and TTYLayout modes (80 cols = 800 px).
	ttyWidthPxPerColumn = 10
	maxCustomProps      = 4096
	maxVarSubstDepth    = 16
	maxMediaParenDepth  = 3
	maxVarValueBytes    = 1024
)

type rule struct {
	layer       *cssLayer
	selector    selector
	decl        map[string]string
	media       []string
	specificity int
	pseudo      string
}
type style struct {
	radii                                      [4][2]cssLength
	lineMode                                   uint8 // 0: document default; 1: absolute; 2: font-size multiplier
	wordSpacing, letterSpacing                 int
	zIndex                                     int
	floatSide, clear                           string
	position                                   string
	fixed                                      bool
	inset                                      [4]cssLength
	borderSet                                  [4]bool
	borderStyle                                [4]string
	rootSize, rootLine                         int
	direction, mathStyle, mathShift            string
	mathDepth                                  int
	mathFontSize                               float64
	inMath                                     bool
	minWidth, minHeight, maxHeight             cssLength
	textIndent                                 cssLength
	whiteSpace, overflowWrap, textTransform    string
	listStyleType, captionSide                 string
	overflow, textOverflow                     string
	flexDirection, flexWrap                    string
	justifyContent, alignItems                 string
	justifyItems, justifySelf                  string // grid inline-axis alignment
	svgFill, svgStroke                         string // CSS fill/stroke, inherited; applied to an inline SVG's root
	lineClamp                                  int    // -webkit-line-clamp: lines shown before the block is cut
	offCanvas                                  bool   // transform moves the box fully out of view
	masked                                     bool   // mask-image set: the background is the mask's fill, not a box
	flexGrow, flexShrink                       float64
	flexBasis, rowGap, colGap                  cssLength
	spacing                                    [2]int
	cellPadding                                int
	hasCellPadding, tableCellBorder            bool
	centerBlock                                bool
	collapse                                   bool
	size, line                                 int
	fg, bg, cssFg, cssBg                       color.RGBA
	defaultFg, defaultLink                     color.RGBA
	border                                     [4]color.RGBA
	margin, padding                            [4]cssLength // top, right, bottom, left
	bw                                         [4]int       // top, right, bottom, left
	width, height, maxWidth                    cssLength
	borderBox                                  bool
	vertical                                   string
	display, align, family                     string
	bold, italic, underline, strike, smallCaps bool
	mono, pre, hidden, explicitFg              bool
	visibilityHidden                           bool
	linkID                                     int
	lineMultiplier                             float64
	vw, vh                                     int
	opacity, ownOpacity                        float64
	opacitySet                                 bool
	aspectRatio                                float64
	aspectAuto                                 bool // aspectRatio gives way to a natural ratio
	objectFit                                  string
	gridCols                                   []gridTrack
	gridColStart, gridColSpan                  int
	gridColEnd, gridColEndSpan                 int
	bgImage, bgSizeMode, bgRepeat              string
	bgSize, bgPos                              [2]cssLength
	bgPosSet                                   bool
}

func (s style) effectiveOpacity() float64 {
	if !s.opacitySet {
		return 1
	}
	return s.opacity
}

func (s style) computeLen(l cssLength) cssLength {
	return l.computedViewport(s.size, s.rootSize, s.vw, s.vh)
}

func scaleColorAlpha(c color.RGBA, alpha float64) color.RGBA {
	if alpha >= 1 || c.A == 0 {
		return c
	}
	if alpha <= 0 {
		return color.RGBA{}
	}
	scale := func(v uint8) uint8 {
		return uint8(max(0, min(255, int(math.Round(float64(v)*alpha)))))
	}
	return color.RGBA{R: scale(c.R), G: scale(c.G), B: scale(c.B), A: scale(c.A)}
}

func parseOpacity(v string) (float64, bool) {
	v = strings.TrimSpace(v)
	isPct := strings.HasSuffix(v, "%")
	if isPct {
		v = strings.TrimSpace(strings.TrimSuffix(v, "%"))
	}
	if len(v) > 64 || !cssNumber.MatchString(v) {
		return 0, false
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	if isPct {
		f /= 100
	}
	return max(0, min(1, f)), true
}

func parseAspectRatio(v string) (float64, bool) {
	v = strings.ToLower(strings.TrimSpace(v))
	if v == "auto" {
		return 0, true
	}
	fields := strings.Fields(v)
	if len(fields) >= 2 {
		if fields[0] == "auto" {
			v = strings.Join(fields[1:], " ")
		} else if fields[len(fields)-1] == "auto" {
			v = strings.Join(fields[:len(fields)-1], " ")
		}
	}
	if numStr, denStr, ok := strings.Cut(v, "/"); ok {
		numStr = strings.TrimSpace(numStr)
		denStr = strings.TrimSpace(denStr)
		if !cssNumber.MatchString(numStr) || !cssNumber.MatchString(denStr) {
			return 0, false
		}
		num, err1 := strconv.ParseFloat(numStr, 64)
		den, err2 := strconv.ParseFloat(denStr, 64)
		if err1 != nil || err2 != nil || !(num > 0 && num <= 16384) || !(den > 0 && den <= 16384) {
			return 0, false
		}
		return num / den, true
	}
	if !cssNumber.MatchString(v) {
		return 0, false
	}
	r, err := strconv.ParseFloat(v, 64)
	if err != nil || !(r > 0 && r <= 16384) {
		return 0, false
	}
	return r, true
}

func isObjectFit(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "fill", "contain", "cover", "none", "scale-down":
		return true
	}
	return false
}

func (s style) borderH() int { return s.bw[1] + s.bw[3] }
func (s style) borderV() int { return s.bw[0] + s.bw[2] }
func (s style) hasBorder() bool {
	return s.bw[0] > 0 || s.bw[1] > 0 || s.bw[2] > 0 || s.bw[3] > 0
}
func (s style) borderColor(side int) color.RGBA {
	if s.borderSet[side] {
		return s.border[side]
	}
	return s.fg
}

var borderSides = [4]string{"top", "right", "bottom", "left"}

func isCSSKeyword(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "inherit", "initial", "unset":
		return true
	}
	return false
}

func isInheritedProperty(k string) bool {
	switch k {
	case "color", "direction", "font-family", "font-size", "font-style", "font-variant", "font-weight", "line-height", "math-depth", "math-shift", "math-style", "word-spacing", "letter-spacing", "text-indent", "text-transform", "list-style-type", "caption-side", "white-space", "overflow-wrap", "word-wrap", "border-collapse", "border-spacing", "text-align", "visibility":
		return true
	}
	return false
}

func resolveCSSKeyword(k, v string) string {
	kw := strings.ToLower(strings.TrimSpace(v))
	if kw == "unset" {
		if isInheritedProperty(k) {
			return "inherit"
		}
		return "initial"
	}
	return kw
}

func splitDeclarations(s string) []string {
	var out []string
	parenDepth := 0
	var quote byte
	start := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' && i+1 < len(s) {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '(':
			parenDepth++
		case ')':
			if parenDepth > 0 {
				parenDepth--
			}
		case ';':
			if parenDepth == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

// logicalAliases maps the CSS logical properties the renderer does not model
// separately onto their physical equivalents for horizontal-tb, left-to-right
// writing: inline is horizontal and block is vertical. Two-sided shorthands
// expand to both physical sides. margin/padding logical properties keep their
// own value handling further on.
func logicalAliases(k string) []string {
	switch k {
	case "inline-size":
		return []string{"width"}
	case "block-size":
		return []string{"height"}
	case "min-inline-size":
		return []string{"min-width"}
	case "max-inline-size":
		return []string{"max-width"}
	case "min-block-size":
		return []string{"min-height"}
	case "max-block-size":
		return []string{"max-height"}
	case "inset-block-start":
		return []string{"top"}
	case "inset-block-end":
		return []string{"bottom"}
	case "inset-inline-start":
		return []string{"left"}
	case "inset-inline-end":
		return []string{"right"}
	case "inset-block":
		return []string{"top", "bottom"}
	case "inset-inline":
		return []string{"left", "right"}
	}
	for _, m := range [...]struct{ logical, physical string }{{"border-block-start", "border-top"}, {"border-block-end", "border-bottom"}} {
		if rest, ok := strings.CutPrefix(k, m.logical); ok && (rest == "" || rest == "-width" || rest == "-style" || rest == "-color") {
			return []string{m.physical + rest}
		}
	}
	for _, m := range [...]struct {
		logical  string
		physical [2]string
	}{{"border-block", [2]string{"border-top", "border-bottom"}}} {
		if rest, ok := strings.CutPrefix(k, m.logical); ok && (rest == "" || rest == "-width" || rest == "-style" || rest == "-color") {
			return []string{m.physical[0] + rest, m.physical[1] + rest}
		}
	}
	return nil
}

// expandLogicalDeclarations rewrites logical-property declarations as their
// physical equivalents before the usual parsing. A two-sided inset shorthand
// with two values gives the first to the start side and the second to the end.
func expandLogicalDeclarations(parts []string) []string {
	out := parts[:0:0]
	for _, p := range parts {
		rawKey, v, ok := strings.Cut(p, ":")
		if !ok {
			out = append(out, p)
			continue
		}
		phys := logicalAliases(strings.ToLower(strings.TrimSpace(rawKey)))
		if phys == nil {
			out = append(out, p)
			continue
		}
		if len(phys) == 2 && strings.HasPrefix(strings.TrimSpace(strings.ToLower(rawKey)), "inset-") {
			val, imp := importance(strings.TrimSpace(v))
			if toks, ok := cssTokens(val); ok && len(toks) == 2 {
				suffix := ""
				if imp {
					suffix = " !important"
				}
				out = append(out, phys[0]+":"+toks[0]+suffix, phys[1]+":"+toks[1]+suffix)
				continue
			}
		}
		for _, k := range phys {
			out = append(out, k+":"+v)
		}
	}
	return out
}

func isCustomPropertyName(s string) bool {
	if len(s) < 3 || !strings.HasPrefix(s, "--") || len(s) > 128 {
		return false
	}
	for i := 2; i < len(s); i++ {
		c := s[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// indexVar finds an ASCII-case-insensitive CSS var() token in the original
// bytes. Unicode case conversion can change byte lengths (including invalid
// UTF-8), so offsets into a lowercased copy cannot be used to slice the input.
func indexVar(s string) int {
	for i := 0; i+4 <= len(s); i++ {
		if (s[i]|0x20) == 'v' && (s[i+1]|0x20) == 'a' && (s[i+2]|0x20) == 'r' && s[i+3] == '(' && (i == 0 || !isMediaIdentChar(s[i-1])) {
			return i
		}
	}
	return -1
}

func containsVar(s string) bool { return indexVar(s) >= 0 }

func expandVarDeclaration(k, v string, put func(string, string)) {
	marker := "\x00" + k + ":" + v
	switch k {
	case "border-radius":
		for _, name := range radiusNames {
			put(name, marker)
		}
	case "font":
		for _, sub := range []string{"font-family", "font-size", "font-style", "font-variant", "font-weight", "line-height"} {
			put(sub, marker)
		}
	case "list-style":
		put("list-style-type", marker)
	case "gap", "grid-gap":
		put("row-gap", "\x00gap:"+v)
		put("column-gap", "\x00gap:"+v)
	case "grid-row-gap":
		put("row-gap", "\x00row-gap:"+v)
	case "grid-column-gap":
		put("column-gap", "\x00column-gap:"+v)
	case "grid-column":
		put("grid-column-start", marker)
		put("grid-column-end", marker)
	case "flex":
		put("flex-grow", marker)
		put("flex-shrink", marker)
		put("flex-basis", marker)
	case "margin", "padding":
		for _, side := range borderSides {
			put(k+"-"+side, marker)
		}
	case "inset":
		for _, side := range borderSides {
			put(side, marker)
		}
	case "margin-block", "padding-block":
		base := strings.TrimSuffix(k, "-block")
		put(base+"-top", marker)
		put(base+"-bottom", marker)
	case "margin-inline", "padding-inline":
		base := strings.TrimSuffix(k, "-inline")
		put(base+"-left", marker)
		put(base+"-right", marker)
	case "margin-block-start", "padding-block-start":
		target := strings.TrimSuffix(k, "-block-start") + "-top"
		put(target, "\x00"+target+":"+v)
	case "margin-block-end", "padding-block-end":
		target := strings.TrimSuffix(k, "-block-end") + "-bottom"
		put(target, "\x00"+target+":"+v)
	case "margin-inline-start", "padding-inline-start":
		target := strings.TrimSuffix(k, "-inline-start") + "-left"
		put(target, "\x00"+target+":"+v)
	case "margin-inline-end", "padding-inline-end":
		target := strings.TrimSuffix(k, "-inline-end") + "-right"
		put(target, "\x00"+target+":"+v)
	case "border":
		for _, side := range borderSides {
			for _, sub := range []string{"width", "style", "color"} {
				put("border-"+side+"-"+sub, marker)
			}
		}
	case "border-top", "border-right", "border-bottom", "border-left":
		for _, sub := range []string{"width", "style", "color"} {
			put(k+"-"+sub, marker)
		}
	case "border-width", "border-style", "border-color":
		sub := strings.TrimPrefix(k, "border-")
		for _, side := range borderSides {
			put("border-"+side+"-"+sub, marker)
		}
	case "word-wrap":
		put("overflow-wrap", "\x00overflow-wrap:"+v)
	case "background":
		for _, sub := range []string{"background-color", "background-image", "background-size", "background-position", "background-repeat"} {
			put(sub, marker)
		}
	case "text-decoration":
		put("text-decoration-line", "\x00text-decoration-line:"+v)
	default:
		put(k, marker)
	}
}

// varScope is one element's custom properties layered over its ancestors'.
// Children that declare their own properties share the ancestor scopes
// instead of copying them, so a utility reset that sets dozens of
// properties on every element costs one small map per element rather than
// the whole inherited set each time (yahoo.com needed 1.25 million copied
// entries for 1,280 elements). Lookups walk the chain, bounded by the
// document's depth limit.
type varScope struct {
	own    map[string]string // this element's declarations; varUnset records --x: initial
	parent *varScope
}

const varUnset = "\x00unset"

func (s *varScope) lookup(k string) (string, bool) {
	for ; s != nil; s = s.parent {
		if v, ok := s.own[k]; ok {
			if v == varUnset {
				return "", false
			}
			return v, true
		}
	}
	return "", false
}

// resolveElementVars returns the scope for an element whose cascaded
// declarations are decl: the parent's scope when it declares no custom
// property, or none that differs from an inherited value, else a new scope
// holding only the differing ones with var() references inside them
// resolved against the new scope. An invalid reference unsets the property.
func resolveElementVars(decl map[string]string, parent *varScope) *varScope {
	var customKeys []string
	for k := range decl {
		if strings.HasPrefix(k, "--") {
			customKeys = append(customKeys, k)
		}
	}
	if len(customKeys) == 0 {
		return parent
	}
	sort.Strings(customKeys)
	own := map[string]string{}
	for _, k := range customKeys {
		if len(own) >= maxCustomProps {
			break
		}
		v := decl[k]
		pv, inherited := parent.lookup(k)
		if isCSSKeyword(v) {
			if strings.ToLower(strings.TrimSpace(v)) == "initial" && inherited {
				own[k] = varUnset
			}
			continue // inherit, unset and revert keep the inherited value
		}
		if inherited && pv == v {
			continue
		}
		own[k] = v
	}
	if len(own) == 0 {
		return parent
	}
	scope := &varScope{own: own, parent: parent}
	var resolved map[string]string
	for k, v := range own {
		if v == varUnset || !containsVar(v) {
			continue
		}
		if resolved == nil {
			resolved = map[string]string{}
		}
		if sub, valid := substituteVars(v, scope, 0); valid && !containsVar(sub) {
			resolved[k] = sub
		} else {
			resolved[k] = varUnset
		}
	}
	for k, v := range resolved {
		own[k] = v
	}
	return scope
}

// resolveDeclaredValues substitutes custom properties into an element's
// declarations and resolves light-dark() for the element's used color scheme
// before each value is parsed, so a token such as
// --rule: light-dark(#c6cec8, #39443d) is a plain colour by the time a border
// shorthand validates it.
func resolveDeclaredValues(decl map[string]string, vars *varScope, scheme string) map[string]string {
	needsResolve := false
	for k, v := range decl {
		if strings.HasPrefix(k, "--") || strings.HasPrefix(v, "\x00") || containsVar(v) || strings.Contains(v, lightDarkFn) {
			needsResolve = true
			break
		}
	}
	if !needsResolve {
		return decl
	}
	out := make(map[string]string, len(decl))
	keys := make([]string, 0, len(decl))
	for k := range decl {
		if !strings.HasPrefix(k, "--") {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := decl[k]
		if strings.HasPrefix(v, "\x00") {
			origProp, rawVal, ok := strings.Cut(v[1:], ":")
			if !ok {
				continue
			}
			resolved, ok := substituteVars(rawVal, vars, 0)
			if !ok || containsVar(resolved) {
				continue
			}
			resolved = resolveLightDarkValue(resolved, scheme)
			parsed := declarations(origProp + ":" + resolved)
			if pv, ok := parsed[k]; ok && !strings.HasPrefix(pv, "\x00") {
				out[k] = pv
			}
			continue
		}
		if containsVar(v) || strings.Contains(v, lightDarkFn) {
			resolved := v
			if containsVar(v) {
				var ok bool
				resolved, ok = substituteVars(v, vars, 0)
				if !ok || containsVar(resolved) {
					continue
				}
			}
			resolved = resolveLightDarkValue(resolved, scheme)
			parsed := declarations(k + ":" + resolved)
			if pv, ok := parsed[k]; ok && !strings.HasPrefix(pv, "\x00") {
				out[k] = pv
			}
			continue
		}
		out[k] = v
	}
	return out
}

func substituteVars(s string, vars *varScope, depth int) (string, bool) {
	if depth > maxVarSubstDepth {
		return "", false
	}
	var out strings.Builder
	for len(s) > 0 {
		pos := indexVar(s)
		if pos < 0 {
			out.WriteString(s)
			if out.Len() > maxVarValueBytes {
				return "", false
			}
			return out.String(), true
		}
		out.WriteString(s[:pos])
		closeRel := findMatchingParen(s[pos+3:])
		if closeRel < 0 {
			return "", false
		}
		inner := s[pos+4 : pos+3+closeRel]
		s = s[pos+3+closeRel+1:]
		name, fallback, hasFallback := splitVarArgs(inner)
		name = strings.TrimSpace(name)
		if !isCustomPropertyName(name) {
			return "", false
		}
		val, exists := vars.lookup(name)
		if exists && containsVar(val) {
			resolvedVal, ok := substituteVars(val, vars, depth+1)
			if !ok {
				exists = false
			} else {
				val = resolvedVal
			}
		}
		if !exists {
			if !hasFallback {
				return "", false
			}
			fallback = strings.TrimSpace(fallback)
			if containsVar(fallback) {
				resolvedFallback, ok := substituteVars(fallback, vars, depth+1)
				if !ok {
					return "", false
				}
				val = resolvedFallback
			} else {
				val = fallback
			}
		}
		out.WriteString(val)
		if out.Len() > maxVarValueBytes {
			return "", false
		}
	}
	return out.String(), true
}

func findMatchingParen(s string) int {
	depth := 0
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' && i+1 < len(s) {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func splitVarArgs(s string) (string, string, bool) {
	parenDepth := 0
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' && i+1 < len(s) {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '(':
			parenDepth++
		case ')':
			if parenDepth > 0 {
				parenDepth--
			}
		case ',':
			if parenDepth == 0 {
				return s[:i], s[i+1:], true
			}
		}
	}
	return s, "", false
}

func declarations(s string) map[string]string {
	m := map[string]string{}
	important := false
	put := func(k, v string) {
		_, old := importance(m[k])
		if old && !important {
			return
		}
		if important {
			v += " !important"
		}
		m[k] = v
	}
	for i, p := range expandLogicalDeclarations(splitDeclarations(s)) {
		if i >= 1024 {
			break
		}
		rawKey, v, ok := strings.Cut(p, ":")
		if !ok {
			continue
		}
		rawKey = strings.TrimSpace(rawKey)
		v, important = importance(strings.TrimSpace(v))
		if isCustomPropertyName(rawKey) {
			if len(v) <= maxVarValueBytes {
				put(rawKey, v)
			}
			continue
		}
		k := strings.ToLower(rawKey)
		if containsVar(v) || strings.Contains(v, lightDarkFn) {
			// Deferred to the element: var() needs its custom properties and
			// light-dark() the element's colour scheme before parsing.
			if len(v) <= maxVarValueBytes {
				expandVarDeclaration(k, v, put)
			}
			continue
		}
		if isCSSKeyword(v) {
			kw := strings.ToLower(v)
			switch k {
			case "font":
				for _, sub := range []string{"font-family", "font-size", "font-style", "font-variant", "font-weight", "line-height"} {
					put(sub, kw)
				}
			case "list-style":
				put("list-style-type", kw)
			case "gap", "grid-gap":
				put("row-gap", kw)
				put("column-gap", kw)
			case "grid-row-gap":
				put("row-gap", kw)
			case "grid-column-gap":
				put("column-gap", kw)
			case "grid-column":
				put("grid-column-start", kw)
				put("grid-column-end", kw)
			case "flex":
				put("flex-grow", kw)
				put("flex-shrink", kw)
				put("flex-basis", kw)
			case "margin", "padding":
				for _, side := range borderSides {
					put(k+"-"+side, kw)
				}
			case "inset":
				for _, side := range borderSides {
					put(side, kw)
				}
			case "margin-block", "padding-block":
				base := strings.TrimSuffix(k, "-block")
				put(base+"-top", kw)
				put(base+"-bottom", kw)
			case "margin-inline", "padding-inline":
				base := strings.TrimSuffix(k, "-inline")
				put(base+"-left", kw)
				put(base+"-right", kw)
			case "margin-block-start", "padding-block-start":
				put(strings.TrimSuffix(k, "-block-start")+"-top", kw)
			case "margin-block-end", "padding-block-end":
				put(strings.TrimSuffix(k, "-block-end")+"-bottom", kw)
			case "margin-inline-start", "padding-inline-start":
				put(strings.TrimSuffix(k, "-inline-start")+"-left", kw)
			case "margin-inline-end", "padding-inline-end":
				put(strings.TrimSuffix(k, "-inline-end")+"-right", kw)
			case "border":
				for _, side := range borderSides {
					for _, sub := range []string{"width", "style", "color"} {
						put("border-"+side+"-"+sub, kw)
					}
				}
			case "border-top", "border-right", "border-bottom", "border-left":
				for _, sub := range []string{"width", "style", "color"} {
					put(k+"-"+sub, kw)
				}
			case "border-width", "border-style", "border-color":
				sub := strings.TrimPrefix(k, "border-")
				for _, side := range borderSides {
					put("border-"+side+"-"+sub, kw)
				}
			case "word-wrap":
				put("overflow-wrap", kw)
			case "border-radius":
				for _, name := range radiusNames {
					put(name, kw)
				}
			case "background":
				for _, sub := range []string{"background-color", "background-image", "background-size", "background-position", "background-repeat"} {
					put(sub, kw)
				}
			case "text-decoration":
				put("text-decoration-line", kw)
			default:
				put(k, kw)
			}
			continue
		}
		if k == "border-radius" {
			_, ok := radiusValues(v, true)
			if !ok {
				continue
			}
			parts := strings.Split(v, "/")
			a, _ := cssTokens(parts[0])
			b := a
			if len(parts) == 2 {
				b, _ = cssTokens(parts[1])
			}
			expand := func(t []string) [4]string {
				switch len(t) {
				case 1:
					return [4]string{t[0], t[0], t[0], t[0]}
				case 2:
					return [4]string{t[0], t[1], t[0], t[1]}
				case 3:
					return [4]string{t[0], t[1], t[2], t[1]}
				default:
					return [4]string{t[0], t[1], t[2], t[3]}
				}
			}
			x, y := expand(a), expand(b)
			for i, name := range radiusNames {
				put(name, x[i]+" "+y[i])
			}
			continue
		}
		radiusInvalid := false
		for _, name := range radiusNames {
			if k == name {
				_, ok := radiusValues(v, false)
				radiusInvalid = !ok
			}
		}
		if radiusInvalid {
			continue
		}
		if k == "color" || k == "background-color" {
			if _, ok := cssColor(v, color.RGBA{}); !ok && !strings.Contains(v, "light-dark(") {
				continue
			}
		}
		if k == "float" {
			v = strings.ToLower(v)
			if v != "none" && v != "left" && v != "right" {
				continue
			}
		}
		if k == "clear" {
			v = strings.ToLower(v)
			if v != "none" && v != "left" && v != "right" && v != "both" {
				continue
			}
		}
		if k == "position" {
			v = strings.ToLower(v)
			if v != "static" && v != "relative" && v != "absolute" && v != "fixed" {
				continue
			}
		}
		if k == "top" || k == "right" || k == "bottom" || k == "left" {
			if _, ok := parseInset(v); !ok {
				continue
			}
		}
		if k == "word-spacing" || k == "letter-spacing" {
			if _, ok := wordSpacingValue(v); !ok {
				continue
			}
		}
		if k == "text-indent" {
			if _, ok := parseInset(v); !ok {
				continue
			}
		}
		if k == "font-size" {
			if !asciiEqualFold(v, "math") {
				if _, ok := fontSizeKeyword(v, 16); !ok {
					if _, ok := parseLength(v, false, false); !ok {
						continue
					}
				}
			}
		}
		if k == "direction" {
			v = asciiLower(v)
			if v != "ltr" && v != "rtl" {
				continue
			}
		}
		if k == "math-style" || k == "math-shift" {
			v = asciiLower(v)
			if v != "normal" && v != "compact" {
				continue
			}
		}
		if k == "math-depth" {
			if _, ok := parseMathDepthValue(v, 0, "normal"); !ok {
				continue
			}
		}
		if k == "line-height" {
			v = strings.ToLower(v)
			if v != "normal" {
				if _, ok := parseLength(v, false, false); !ok {
					continue
				}
			}
		}
		if k == "white-space" {
			v = strings.ToLower(v)
			if v != "normal" && v != "nowrap" && v != "pre" && v != "pre-wrap" && v != "pre-line" && v != "break-spaces" {
				continue
			}
		}
		if k == "overflow-wrap" || k == "word-wrap" {
			v = strings.ToLower(v)
			if v != "normal" && v != "break-word" && v != "anywhere" {
				continue
			}
		}
		if k == "border-spacing" {
			parts, ok := cssTokens(v)
			valid := ok && (len(parts) == 1 || len(parts) == 2)
			for _, p := range parts {
				l, ok := parseLength(p, false, false)
				valid = valid && ok && l.absolute()
			}
			if !valid {
				continue
			}
		}
		switch k {
		case "font":
			if values, ok := fontValues(v); ok {
				for key, value := range values {
					put(key, value)
				}
			}
		case "margin", "padding", "inset":
			parts, ok := cssTokens(v)
			if !ok {
				continue
			}
			sides, ok := expandFour(parts)
			if !ok {
				continue
			}
			valid := true
			for _, part := range parts {
				if k == "margin" || k == "inset" {
					_, ok = parseInset(part)
				} else {
					_, ok = parseLength(part, false, false)
				}
				if !ok {
					valid = false
				}
			}
			if !valid {
				continue
			}
			for j, side := range borderSides {
				if k == "inset" {
					put(side, sides[j])
				} else {
					put(k+"-"+side, sides[j])
					if j == 1 || j == 3 {
						delete(m, "\x02"+k+"-is")
						delete(m, "\x02"+k+"-ie")
					}
				}
			}
		case "margin-block", "padding-block", "margin-inline", "padding-inline":
			parts, ok := cssTokens(v)
			if !ok || len(parts) < 1 || len(parts) > 2 {
				continue
			}
			isMargin := strings.HasPrefix(k, "margin")
			valid := true
			for _, part := range parts {
				if isMargin {
					_, ok = parseInset(part)
				} else {
					_, ok = parseLength(part, false, false)
				}
				if !ok {
					valid = false
				}
			}
			if !valid {
				continue
			}
			first, second := parts[0], parts[0]
			if len(parts) == 2 {
				second = parts[1]
			}
			base := "padding"
			if isMargin {
				base = "margin"
			}
			if strings.HasSuffix(k, "-block") {
				put(base+"-top", first)
				put(base+"-bottom", second)
			} else {
				put(base+"-left", first)
				put(base+"-right", second)
				put("\x02"+base+"-is", first)
				put("\x02"+base+"-ie", second)
			}
		case "margin-block-start", "margin-block-end", "margin-inline-start", "margin-inline-end":
			if _, ok := parseInset(v); !ok {
				continue
			}
			switch k {
			case "margin-block-start":
				put("margin-top", v)
			case "margin-block-end":
				put("margin-bottom", v)
			case "margin-inline-start":
				put("margin-left", v)
				put("\x02margin-is", v)
			case "margin-inline-end":
				put("margin-right", v)
				put("\x02margin-ie", v)
			}
		case "padding-block-start", "padding-block-end", "padding-inline-start", "padding-inline-end":
			if _, ok := parseLength(v, false, false); !ok {
				continue
			}
			switch k {
			case "padding-block-start":
				put("padding-top", v)
			case "padding-block-end":
				put("padding-bottom", v)
			case "padding-inline-start":
				put("padding-left", v)
				put("\x02padding-is", v)
			case "padding-inline-end":
				put("padding-right", v)
				put("\x02padding-ie", v)
			}
		case "border-inline", "border-inline-start", "border-inline-end":
			if values, ok := borderValues(v); ok {
				for sub, value := range values {
					if k == "border-inline" || k == "border-inline-start" {
						put("border-left-"+sub, value)
						put("\x02bis-"+sub, value)
					}
					if k == "border-inline" || k == "border-inline-end" {
						put("border-right-"+sub, value)
						put("\x02bie-"+sub, value)
					}
				}
			}
		case "border-inline-width", "border-inline-style", "border-inline-color",
			"border-inline-start-width", "border-inline-start-style", "border-inline-start-color",
			"border-inline-end-width", "border-inline-end-style", "border-inline-end-color":
			sub := "color"
			if strings.HasSuffix(k, "-width") {
				sub = "width"
				if _, ok := borderWidth(v); !ok {
					continue
				}
			} else if strings.HasSuffix(k, "-style") {
				sub = "style"
				if !isBorderStyle(v) {
					continue
				}
				v = strings.ToLower(v)
			} else {
				if _, ok := cssColor(v, color.RGBA{}); !ok {
					continue
				}
			}
			if strings.HasPrefix(k, "border-inline-start-") {
				put("border-left-"+sub, v)
				put("\x02bis-"+sub, v)
			} else if strings.HasPrefix(k, "border-inline-end-") {
				put("border-right-"+sub, v)
				put("\x02bie-"+sub, v)
			} else {
				parts, ok := cssTokens(v)
				if !ok || len(parts) < 1 || len(parts) > 2 {
					continue
				}
				first, second := parts[0], parts[0]
				if len(parts) == 2 {
					second = parts[1]
				}
				put("border-left-"+sub, first)
				put("border-right-"+sub, second)
				put("\x02bis-"+sub, first)
				put("\x02bie-"+sub, second)
			}
		case "border":
			if values, ok := borderValues(v); ok {
				for _, side := range borderSides {
					for sub, value := range values {
						put("border-"+side+"-"+sub, value)
					}
				}
				for _, sub := range []string{"width", "style", "color"} {
					delete(m, "\x02bis-"+sub)
					delete(m, "\x02bie-"+sub)
				}
			}
		case "border-top", "border-right", "border-bottom", "border-left":
			if values, ok := borderValues(v); ok {
				for sub, value := range values {
					put(k+"-"+sub, value)
				}
			}
		case "border-width":
			parts, ok := cssTokens(v)
			if !ok {
				continue
			}
			sides, ok := expandFour(parts)
			if !ok {
				continue
			}
			valid := true
			for _, part := range parts {
				if _, ok := borderWidth(part); !ok {
					valid = false
				}
			}
			if valid {
				for j, side := range borderSides {
					put("border-"+side+"-width", sides[j])
				}
			}
		case "border-style":
			parts := strings.Fields(v)
			sides, ok := expandFour(parts)
			if !ok {
				continue
			}
			valid := true
			for _, part := range parts {
				if !isBorderStyle(part) {
					valid = false
				}
			}
			if valid {
				for j, side := range borderSides {
					put("border-"+side+"-style", strings.ToLower(sides[j]))
				}
			}
		case "border-color":
			parts, ok := cssTokens(v)
			if !ok {
				continue
			}
			sides, ok := expandFour(parts)
			if !ok {
				continue
			}
			valid := true
			for _, part := range parts {
				if _, ok := cssColor(part, color.RGBA{}); !ok {
					valid = false
				}
			}
			if valid {
				for j, side := range borderSides {
					put("border-"+side+"-color", sides[j])
				}
			}
		case "word-wrap":
			put("overflow-wrap", v)
		case "background":
			if bgVals, ok := parseBackgroundShorthand(v); ok {
				for bk, bv := range bgVals {
					put(bk, bv)
				}
			}
		case "background-image":
			if img, ok := parseBackgroundImage(v); ok {
				put(k, img)
			}
		case "background-size":
			if _, _, ok := parseBackgroundSize(v); ok {
				put(k, v)
			}
		case "background-position":
			if _, ok := parseBackgroundPosition(v); ok {
				put(k, v)
			}
		case "background-position-x", "background-position-y":
			if _, ok := parseBackgroundPosition(v); ok {
				put(k, v)
			}
		case "background-repeat":
			if rep, ok := parseBackgroundRepeat(v); ok {
				put(k, rep)
			}
		case "text-decoration":
			put("text-decoration-line", v)
		case "list-style":
			for _, tok := range strings.Fields(strings.ToLower(v)) {
				switch tok {
				case "none", "disc", "circle", "square", "decimal", "decimal-leading-zero", "lower-alpha", "lower-latin", "upper-alpha", "upper-latin", "lower-roman", "upper-roman":
					put("list-style-type", tok)
				}
			}
		case "gap", "grid-gap":
			parts, ok := cssTokens(v)
			if !ok {
				continue
			}
			if len(parts) == 1 {
				if _, ok := parseLength(parts[0], false, false); ok {
					put("row-gap", parts[0])
					put("column-gap", parts[0])
				}
			} else if len(parts) == 2 {
				_, ok1 := parseLength(parts[0], false, false)
				_, ok2 := parseLength(parts[1], false, false)
				if ok1 && ok2 {
					put("row-gap", parts[0])
					put("column-gap", parts[1])
				}
			}
		case "grid-row-gap":
			if _, ok := parseLength(v, false, false); ok {
				put("row-gap", v)
			}
		case "grid-column-gap":
			if _, ok := parseLength(v, false, false); ok {
				put("column-gap", v)
			}
		case "flex":
			lv := strings.ToLower(strings.TrimSpace(v))
			if lv == "none" {
				put("flex-grow", "0")
				put("flex-shrink", "0")
				put("flex-basis", "auto")
			} else if lv == "auto" {
				put("flex-grow", "1")
				put("flex-shrink", "1")
				put("flex-basis", "auto")
			} else {
				parts, ok := cssTokens(lv)
				if !ok {
					continue
				}
				if len(parts) == 1 {
					if _, err := strconv.ParseFloat(parts[0], 64); err == nil {
						put("flex-grow", parts[0])
						put("flex-shrink", "1")
						put("flex-basis", "0px")
					} else if _, ok := parseLength(parts[0], true, false); ok {
						put("flex-grow", "1")
						put("flex-shrink", "1")
						put("flex-basis", parts[0])
					}
				} else if len(parts) == 2 {
					if _, err := strconv.ParseFloat(parts[0], 64); err == nil {
						put("flex-grow", parts[0])
						if _, err2 := strconv.ParseFloat(parts[1], 64); err2 == nil {
							put("flex-shrink", parts[1])
							put("flex-basis", "0px")
						} else if _, ok := parseLength(parts[1], true, false); ok {
							put("flex-shrink", "1")
							put("flex-basis", parts[1])
						}
					}
				} else if len(parts) == 3 {
					_, err1 := strconv.ParseFloat(parts[0], 64)
					_, err2 := strconv.ParseFloat(parts[1], 64)
					_, ok3 := parseLength(parts[2], true, false)
					if err1 == nil && err2 == nil && ok3 {
						put("flex-grow", parts[0])
						put("flex-shrink", parts[1])
						put("flex-basis", parts[2])
					}
				}
			}
		case "opacity":
			if _, ok := parseOpacity(v); ok {
				put(k, v)
			}
		case "aspect-ratio":
			if _, ok := parseAspectRatio(v); ok {
				put(k, v)
			}
		case "object-fit":
			if isObjectFit(v) {
				put(k, strings.ToLower(strings.TrimSpace(v)))
			}
		case "grid-template-columns":
			if _, ok := parseGridTemplateColumns(v); ok {
				put(k, v)
			}
		case "grid-column":
			if sVal, eVal, ok := parseGridColumnShorthand(v); ok {
				put("grid-column-start", sVal)
				put("grid-column-end", eVal)
			}
		case "grid-column-start", "grid-column-end":
			if _, _, ok := parseGridLineOrSpan(v); ok {
				put(k, v)
			}
		case "z-index":
			if strings.EqualFold(v, "auto") {
				put(k, "auto")
			} else if _, err := strconv.Atoi(v); err == nil {
				put(k, v)
			}
		case "content":
			if parsed, ok := parseContentValue(v); ok {
				put(k, parsed)
			}
		default:
			if strings.HasPrefix(k, "margin-") {
				if _, ok := parseInset(v); !ok {
					continue
				}
			} else if strings.HasPrefix(k, "padding-") || k == "width" || k == "height" || k == "max-width" || k == "min-width" || k == "min-height" || k == "max-height" || k == "row-gap" || k == "column-gap" || k == "flex-basis" {
				if _, ok := parseLength(v, k == "width" || k == "height" || k == "flex-basis", k == "max-width" || k == "max-height"); !ok {
					continue
				}
			} else if strings.HasPrefix(k, "border-") {
				if strings.HasSuffix(k, "-width") {
					if _, ok := borderWidth(v); !ok {
						continue
					}
				} else if strings.HasSuffix(k, "-style") {
					if !isBorderStyle(v) {
						continue
					}
					v = strings.ToLower(v)
				} else if strings.HasSuffix(k, "-color") {
					if _, ok := cssColor(v, color.RGBA{}); !ok {
						continue
					}
				}
			}
			if k == "margin-left" {
				delete(m, "\x02margin-is")
			} else if k == "margin-right" {
				delete(m, "\x02margin-ie")
			} else if k == "padding-left" {
				delete(m, "\x02padding-is")
			} else if k == "padding-right" {
				delete(m, "\x02padding-ie")
			} else if rest, ok := strings.CutPrefix(k, "border-left-"); ok {
				delete(m, "\x02bis-"+rest)
			} else if rest, ok := strings.CutPrefix(k, "border-right-"); ok {
				delete(m, "\x02bie-"+rest)
			}
			put(k, v)
		}
	}
	return m
}
func parseContentValue(v string) (string, bool) {
	v = strings.TrimSpace(v)
	if strings.EqualFold(v, "none") || strings.EqualFold(v, "normal") {
		return "none", true
	}
	var out strings.Builder
	out.WriteByte('\x01')
	for len(v) > 0 {
		v = strings.TrimLeftFunc(v, cssSpace)
		if len(v) == 0 {
			break
		}
		if v[0] != '"' && v[0] != '\'' {
			return "", false
		}
		quote := v[0]
		v = v[1:]
		closed := false
		for i := 0; i < len(v); i++ {
			if v[i] == '\\' && i+1 < len(v) {
				i++
				out.WriteByte(v[i])
				continue
			}
			if v[i] == quote {
				v = v[i+1:]
				closed = true
				break
			}
			out.WriteByte(v[i])
		}
		if !closed || out.Len()-1 > 256 {
			return "", false
		}
	}
	return out.String(), true
}

func resolveContent(v string) (string, bool) {
	if strings.HasPrefix(v, "\x01") {
		return v[1:], true
	}
	return "", false
}

// parseCSS parses style rules and bounded @media blocks from s, counting all
// parsed rules against budget. Statement at-rules (@import, @charset,
// @namespace) are skipped up to ';'. Cascade layers preserve document-wide
// order. @supports evaluates bounded renderer capabilities. Other block
// at-rules are skipped with brace matching.
// FontURL describes a single src: url(...) candidate and optional format(...)
// hint inside a @font-face rule.
type FontURL struct {
	URL    string
	Format string
}

// FontFaceSource describes a parsed @font-face rule and its candidate font URLs.
// Weight and Style hold the normalized CSS font-weight (for example "",
// "normal", "bold", "700", or a variable-font range "100 900") and font-style
// ("", "normal", "italic", or "oblique").
type FontFaceSource struct {
	Family  string
	Weight  string
	Style   string
	Sources []FontURL
}

type fontFaceRule struct {
	family  string
	weight  string
	style   string
	sources []FontURL
}

func (ff fontFaceRule) matchesWeight(wantBold bool) (exact, Range bool) {
	w := strings.TrimSpace(strings.ToLower(ff.weight))
	if w == "" {
		return !wantBold, false
	}
	parts := strings.Fields(w)
	parseW := func(tok string) (int, bool) {
		switch tok {
		case "normal":
			return 400, true
		case "bold":
			return 700, true
		}
		n, err := strconv.Atoi(tok)
		if err != nil || n < 1 || n > 1000 {
			return 0, false
		}
		return n, true
	}
	target := 400
	if wantBold {
		target = 700
	}
	if len(parts) == 1 {
		n, ok := parseW(parts[0])
		if !ok {
			return false, false
		}
		if wantBold {
			return n >= 600, false
		}
		return n < 600, false
	}
	if len(parts) == 2 {
		lo, ok1 := parseW(parts[0])
		hi, ok2 := parseW(parts[1])
		if ok1 && ok2 {
			if lo > hi {
				lo, hi = hi, lo
			}
			if target >= lo && target <= hi {
				return true, true
			}
		}
	}
	return false, false
}

func (ff fontFaceRule) matchesStyle(wantItalic bool) bool {
	st := strings.TrimSpace(strings.ToLower(ff.style))
	isItalic := strings.HasPrefix(st, "italic") || strings.HasPrefix(st, "oblique")
	return isItalic == wantItalic
}

func parseFontFaceRule(body string) (fontFaceRule, bool) {
	var ff fontFaceRule
	for _, part := range splitDeclarations(body) {
		rawK, rawV, ok := strings.Cut(part, ":")
		if !ok {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(rawK))
		v, _ := importance(strings.TrimSpace(rawV))
		switch k {
		case "font-family":
			fam := strings.Trim(strings.TrimSpace(v), "'\"")
			if fam != "" && len(fam) <= 256 {
				ff.family = fam
			}
		case "font-weight":
			w := strings.ToLower(strings.Join(strings.Fields(v), " "))
			if w != "" && len(w) <= 64 {
				ff.weight = w
			}
		case "font-style":
			fields := strings.Fields(strings.ToLower(v))
			if len(fields) > 0 {
				switch fields[0] {
				case "normal", "italic", "oblique":
					ff.style = fields[0]
				}
			}
		case "src":
			items, ok := splitSelectorList(v)
			if !ok {
				items = []string{v}
			}
			for _, item := range items {
				rest := item
				for len(rest) > 0 && len(ff.sources) < 8 {
					idx := strings.Index(strings.ToLower(rest), "url(")
					if idx < 0 {
						break
					}
					rest = rest[idx:]
					end := closingParen(rest, 3)
					if end < 0 {
						break
					}
					u, ok := parseCSSURLArgument(rest[4:end])
					if !ok {
						u = strings.Trim(strings.TrimSpace(rest[4:end]), "'\"")
					}
					rest = rest[end+1:]
					format := ""
					trimmedAfter := strings.TrimSpace(rest)
					if len(trimmedAfter) >= 8 && strings.EqualFold(trimmedAfter[:7], "format(") {
						fEnd := closingParen(trimmedAfter, 6)
						if fEnd > 7 {
							format = strings.ToLower(strings.Trim(strings.TrimSpace(trimmedAfter[7:fEnd]), "'\""))
							rest = trimmedAfter[fEnd+1:]
						}
					}
					if validExtractedCSSURL(u) {
						ff.sources = append(ff.sources, FontURL{URL: u, Format: format})
					}
				}
			}
		}
	}
	return ff, ff.family != "" && len(ff.sources) > 0
}

func parseCSS(s string, budget int) ([]rule, error) {
	return parseCSSLayers(s, budget, &cssLayers{})
}

func parseCSSLayers(s string, budget int, layers *cssLayers) ([]rule, error) {
	return parseCSSLayersWithFaces(s, budget, layers, nil)
}

func parseCSSLayersWithFaces(s string, budget int, layers *cssLayers, fontFaces *[]fontFaceRule) ([]rule, error) {
	for {
		a := strings.Index(s, "/*")
		if a < 0 {
			break
		}
		b := strings.Index(s[a+2:], "*/")
		if b < 0 {
			s = s[:a]
			break
		}
		s = s[:a] + s[a+2+b+2:]
	}
	var out []rule
	if err := parseCSSBlock(s, nil, 0, &out, budget, layers, nil, fontFaces); err != nil {
		return nil, err
	}
	return out, nil
}

func parseCSSBlock(s string, media []string, depth int, out *[]rule, budget int, layers *cssLayers, layer *cssLayer, fontFaces *[]fontFaceRule) error {
	for {
		s = strings.TrimLeftFunc(s, cssSpace)
		if len(s) == 0 {
			break
		}
		if s[0] == '@' {
			idx := scanPreludeEnd(s)
			if idx < 0 {
				break
			}
			if s[idx] == ';' {
				prelude := strings.TrimSpace(s[1:idx])
				if len(prelude) > 5 && strings.EqualFold(prelude[:5], "layer") && cssSpace(rune(prelude[5])) && len(prelude) <= maxMediaPreludeBytes {
					names := strings.Split(strings.TrimSpace(prelude[5:]), ",")
					valid := true
					for i, name := range names {
						var ok bool
						names[i], ok = layerName(name)
						valid = valid && ok
					}
					if valid {
						for _, name := range names {
							if _, err := layers.register(layer, name, media); err != nil {
								return err
							}
						}
					}
				}
				s = s[idx+1:]
				continue
			}
			closeRel := findMatchingBrace(s[idx:])
			if closeRel < 0 {
				break
			}
			prelude := strings.TrimSpace(s[1:idx])
			inner := s[idx+1 : idx+closeRel]
			s = s[idx+closeRel+1:]
			if strings.EqualFold(prelude, "font-face") && fontFaces != nil && len(*fontFaces) < 128 {
				if ff, ok := parseFontFaceRule(inner); ok {
					*fontFaces = append(*fontFaces, ff)
				}
				continue
			}
			if isSupportsAtRule(prelude) && depth < maxMediaDepth && Supports(strings.TrimSpace(prelude[8:])) {
				if err := parseCSSBlock(inner, media, depth+1, out, budget, layers, layer, fontFaces); err != nil {
					return err
				}
			}
			if isMediaAtRule(prelude) {
				query := strings.TrimSpace(prelude[5:])
				if depth < maxMediaDepth && len(prelude) <= maxMediaPreludeBytes {
					nextMedia := make([]string, len(media)+1)
					copy(nextMedia, media)
					nextMedia[len(media)] = query
					if err := parseCSSBlock(inner, nextMedia, depth+1, out, budget, layers, layer, fontFaces); err != nil {
						return err
					}
				}
			}
			if (strings.EqualFold(prelude, "layer") || len(prelude) > 5 && strings.EqualFold(prelude[:5], "layer") && cssSpace(rune(prelude[5]))) && depth < maxMediaDepth && len(prelude) <= maxMediaPreludeBytes {
				name := strings.TrimSpace(prelude[5:])
				valid := name == ""
				if name != "" {
					name, valid = layerName(name)
				}
				if valid {
					next, err := layers.register(layer, name, media)
					if err != nil {
						return err
					}
					if err := parseCSSBlock(inner, media, depth+1, out, budget, layers, next, fontFaces); err != nil {
						return err
					}
				}
			}
			continue
		}
		openIdx := scanRuleOpenBrace(s)
		if openIdx < 0 {
			break
		}
		closeRel := findMatchingBrace(s[openIdx:])
		if closeRel < 0 {
			break
		}
		sel := s[:openIdx]
		body := s[openIdx+1 : openIdx+closeRel]
		s = s[openIdx+closeRel+1:]
		selList, valid := splitSelectorList(sel)
		if !valid {
			continue
		}
		if err := emitStyleRule(selList, body, media, depth, out, budget, layers, layer); err != nil {
			return err
		}
	}
	return nil
}

// Nesting is bounded like media nesting: a style rule may hold nested rules
// maxMediaDepth deep, each nesting level expands to at most
// maxNestedSelectors selectors, and every expanded rule counts against the
// stylesheet's rule budget.
const (
	maxNestedRules     = 256
	maxNestedSelectors = 64
)

type nestedRule struct{ prelude, body string }

// emitStyleRule compiles one style rule, its declarations and the rules nested
// inside it (CSS Nesting). A nested selector with & substitutes each parent
// selector for it; one without is a descendant of each parent. A nested
// @media block applies its declarations to the parent selectors under the
// extra query. Other nested at-rules are skipped, and declarations after a
// nested block still belong to the parent, which is how design tokens are
// commonly declared.
func emitStyleRule(selList []string, body string, media []string, depth int, out *[]rule, budget int, layers *cssLayers, layer *cssLayer) error {
	declText, nested := splitNestedRules(body)
	var group []rule
	for _, v := range selList {
		compiled, sp, pe, ok := parseSelectorWithPseudo(strings.TrimSpace(v))
		if !ok {
			return nil // an unparsable selector drops the rule and everything nested in it
		}
		group = append(group, rule{layer: layer, selector: compiled, media: media, specificity: sp, pseudo: pe})
		if len(*out)+len(group) > budget {
			return limitError("more CSS rules than the budget")
		}
	}
	decl := declarations(declText)
	for _, r := range group {
		r.decl = decl
		*out = append(*out, r)
	}
	if len(*out) > budget {
		return limitError("more CSS rules than the budget")
	}
	if depth >= maxMediaDepth {
		return nil
	}
	for _, nr := range nested {
		if strings.HasPrefix(nr.prelude, "@") {
			prelude := strings.TrimSpace(nr.prelude[1:])
			if isSupportsAtRule(prelude) && Supports(strings.TrimSpace(prelude[8:])) {
				if err := emitStyleRule(selList, nr.body, media, depth+1, out, budget, layers, layer); err != nil {
					return err
				}
			}
			if isMediaAtRule(prelude) && len(prelude) <= maxMediaPreludeBytes {
				next := make([]string, len(media)+1)
				copy(next, media)
				next[len(media)] = strings.TrimSpace(prelude[5:])
				if err := emitStyleRule(selList, nr.body, next, depth+1, out, budget, layers, layer); err != nil {
					return err
				}
			}
			continue
		}
		parts, ok := splitSelectorList(nr.prelude)
		if !ok {
			continue
		}
		var expanded []string
		for _, p := range selList {
			p = strings.TrimSpace(p)
			for _, q := range parts {
				q = strings.TrimSpace(q)
				if len(expanded) >= maxNestedSelectors {
					break
				}
				if strings.Contains(q, "&") {
					expanded = append(expanded, strings.ReplaceAll(q, "&", p))
				} else {
					expanded = append(expanded, p+" "+q)
				}
			}
		}
		if err := emitStyleRule(expanded, nr.body, media, depth+1, out, budget, layers, layer); err != nil {
			return err
		}
	}
	return nil
}

// splitNestedRules separates a rule body into its declarations and the rules
// nested in it: a brace outside quotes and parentheses opens a nested rule
// whose prelude is the text since the previous declaration. The declarations
// before and after nested blocks are returned joined.
func splitNestedRules(body string) (string, []nestedRule) {
	var nested []nestedRule
	var decls strings.Builder
	parenDepth := 0
	var quote byte
	segStart := 0
	for i := 0; i < len(body); i++ {
		c := body[i]
		if quote != 0 {
			if c == '\\' && i+1 < len(body) {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '(':
			parenDepth++
		case ')':
			if parenDepth > 0 {
				parenDepth--
			}
		case ';':
			if parenDepth == 0 {
				decls.WriteString(body[segStart : i+1])
				segStart = i + 1
			}
		case '{':
			if parenDepth != 0 {
				continue
			}
			closeRel := findMatchingBrace(body[i:])
			if closeRel < 0 {
				decls.WriteString(body[segStart:i])
				return decls.String(), nested
			}
			if len(nested) < maxNestedRules {
				nested = append(nested, nestedRule{prelude: strings.TrimSpace(body[segStart:i]), body: body[i+1 : i+closeRel]})
			}
			i += closeRel
			segStart = i + 1
		}
	}
	decls.WriteString(body[segStart:])
	return decls.String(), nested
}

func isMediaAtRule(prelude string) bool {
	if len(prelude) < 5 || !strings.EqualFold(prelude[:5], "media") {
		return false
	}
	if len(prelude) == 5 {
		return true
	}
	c := prelude[5]
	return cssSpace(rune(c)) || c == '('
}

func splitSelectorList(s string) ([]string, bool) {
	var out []string
	parenDepth, bracketDepth := 0, 0
	var quote byte
	start := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' && i+1 < len(s) {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '\\' {
			_, n, ok := cssEscape(s[i:])
			if !ok {
				return nil, false
			}
			i += n - 1
			continue
		}

		switch c {
		case '"', '\'':
			quote = c
		case '(':
			parenDepth++
		case ')':
			if parenDepth == 0 {
				return nil, false
			}
			parenDepth--
		case '[':
			bracketDepth++
		case ']':
			if bracketDepth == 0 {
				return nil, false
			}
			bracketDepth--
		case ',':
			if parenDepth == 0 && bracketDepth == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	if parenDepth != 0 || bracketDepth != 0 || quote != 0 {
		return nil, false
	}
	out = append(out, s[start:])
	return out, true
}

func scanPreludeEnd(s string) int {
	parenDepth := 0
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' && i+1 < len(s) {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '\\' {
			_, n, ok := cssEscape(s[i:])
			if !ok {
				return -1
			}
			i += n - 1
			continue
		}

		switch c {
		case '"', '\'':
			quote = c
		case '(':
			parenDepth++
		case ')':
			if parenDepth > 0 {
				parenDepth--
			}
		case ';', '{':
			if parenDepth == 0 {
				return i
			}
		}
	}
	return -1
}

func scanRuleOpenBrace(s string) int {
	parenDepth, bracketDepth := 0, 0
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' && i+1 < len(s) {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '\\' {
			_, n, ok := cssEscape(s[i:])
			if !ok {
				return -1
			}
			i += n - 1
			continue
		}

		switch c {
		case '"', '\'':
			quote = c
		case '(':
			parenDepth++
		case ')':
			if parenDepth > 0 {
				parenDepth--
			}
		case '[':
			bracketDepth++
		case ']':
			if bracketDepth > 0 {
				bracketDepth--
			}
		case '{':
			if parenDepth == 0 && bracketDepth == 0 {
				return i
			}
		}
	}
	return -1
}

func findMatchingBrace(s string) int {
	depth := 0
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' && i+1 < len(s) {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '\\' {
			_, n, ok := cssEscape(s[i:])
			if !ok {
				return -1
			}
			i += n - 1
			continue
		}

		switch c {
		case '"', '\'':
			quote = c
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func (r rule) matchesMedia(width int, scheme string, preferences ...MediaPreferences) bool {
	for _, m := range r.media {
		if !evalMediaQueryList(m, width, scheme, preferences...) {
			return false
		}
	}
	return true
}

func evalMediaQueryList(prelude string, width int, scheme string, preferences ...MediaPreferences) bool {
	prelude = strings.TrimSpace(prelude)
	if prelude == "" {
		return true
	}
	parts, ok := splitMediaQueries(prelude)
	if !ok || len(parts) == 0 {
		return false
	}
	for _, part := range parts {
		if evalSingleMediaQuery(part, width, scheme, preferences...) {
			return true
		}
	}
	return false
}

func splitMediaQueries(s string) ([]string, bool) {
	var out []string
	parenDepth := 0
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			parenDepth++
		case ')':
			if parenDepth == 0 {
				return nil, false
			}
			parenDepth--
		case ',':
			if parenDepth == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	if parenDepth != 0 {
		return nil, false
	}
	out = append(out, s[start:])
	return out, true
}

func evalSingleMediaQuery(q string, width int, scheme string, preferences ...MediaPreferences) bool {
	tokens, ok := tokenizeMediaQuery(q)
	if !ok || len(tokens) == 0 {
		return false
	}
	negate := false
	if strings.EqualFold(tokens[0], "not") {
		negate = true
		tokens = tokens[1:]
	} else if strings.EqualFold(tokens[0], "only") {
		tokens = tokens[1:]
	}
	if len(tokens) == 0 {
		return false
	}
	var result bool
	if strings.HasPrefix(tokens[0], "(") {
		val, valid := evalMediaFeature(tokens[0], width, scheme, preferences...)
		if !valid {
			return false
		}
		result = val
	} else {
		switch strings.ToLower(tokens[0]) {
		case "and", "not", "only", "or":
			return false
		case "screen", "all":
			result = true
		default:
			result = false
		}
	}
	tokens = tokens[1:]
	for len(tokens) > 0 {
		if len(tokens) < 2 || !strings.EqualFold(tokens[0], "and") || !strings.HasPrefix(tokens[1], "(") {
			return false
		}
		val, valid := evalMediaFeature(tokens[1], width, scheme, preferences...)
		if !valid {
			return false
		}
		result = result && val
		tokens = tokens[2:]
	}
	if negate {
		return !result
	}
	return result
}

func tokenizeMediaQuery(q string) ([]string, bool) {
	var tokens []string
	for i := 0; i < len(q); {
		if cssSpace(rune(q[i])) {
			i++
			continue
		}
		if q[i] == '(' {
			// Allow bounded nesting for math functions in feature values,
			// e.g. (width <= calc(48rem - .02px)); deeper nesting is rejected.
			depth, j := 1, i+1
			for j < len(q) && depth > 0 {
				switch q[j] {
				case '(':
					depth++
					if depth > maxMediaParenDepth {
						return nil, false
					}
				case ')':
					depth--
				}
				j++
			}
			if depth != 0 {
				return nil, false
			}
			tokens = append(tokens, q[i:j])
			i = j
			continue
		}
		if isMediaIdentChar(q[i]) {
			j := i + 1
			for j < len(q) && isMediaIdentChar(q[j]) {
				j++
			}
			tokens = append(tokens, q[i:j])
			i = j
			continue
		}
		return nil, false
	}
	return tokens, true
}

func isMediaIdentChar(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_'
}

func evalMediaFeature(expr string, width int, scheme string, preferences ...MediaPreferences) (bool, bool) {
	if len(expr) < 2 || expr[0] != '(' || expr[len(expr)-1] != ')' {
		return false, false
	}
	inner := strings.TrimSpace(expr[1 : len(expr)-1])
	m := MediaPreferences{}
	if len(preferences) > 0 {
		m = preferences[0]
	}
	if value, valid, known := mediaPreferenceFeature(inner, m); known {
		return value, valid
	}
	name, valStr, ok := strings.Cut(inner, ":")
	if !ok {
		return evalMediaWidthRange(inner, width)
	}
	name = strings.ToLower(strings.TrimSpace(name))
	valStr = strings.TrimSpace(valStr)
	if name == "prefers-color-scheme" {
		v := strings.ToLower(valStr)
		if v != "light" && v != "dark" {
			return false, false
		}
		return v == normalizeColorScheme(scheme), true
	}
	if name != "width" && name != "min-width" && name != "max-width" {
		return false, false
	}
	l, ok := parseLength(valStr, false, false)
	if !ok || !l.absolute() {
		return false, false
	}
	pxVal := l.computed(16, 16).value
	switch name {
	case "width":
		return math.Abs(float64(width)-pxVal) < 1e-6, true
	case "min-width":
		return float64(width)+1e-9 >= pxVal, true
	case "max-width":
		return float64(width)-1e-9 <= pxVal, true
	default:
		return false, false
	}
}
func htmlFontSize(s string) (int, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	relative := strings.HasPrefix(s, "+") || strings.HasPrefix(s, "-")
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, false
	}
	if relative {
		n = 3 + n
	}
	n = max(1, min(7, n))
	sizes := [8]int{0, 10, 13, 16, 18, 24, 32, 48}
	return sizes[n], true
}

func (d *Document) styled(n *node, parent style) style {
	return d.styledWithMathFont(n, parent, nil, nil)
}

func (d *Document) styledWithMathFont(n *node, parent style, parentMF *mathFont, resolveSelfMF func(style) *mathFont) style {
	vw, vh := parent.vw, parent.vh
	if vw <= 0 {
		if d != nil && d.cascadedWidth > 0 {
			vw = d.cascadedWidth
		} else {
			vw = 800
		}
	}
	if vh <= 0 {
		vh = 600
	}
	parentDir := parent.direction
	if parentDir == "" {
		parentDir = "ltr"
	}
	parentMathStyle := parent.mathStyle
	if parentMathStyle == "" {
		parentMathStyle = "normal"
	}
	parentMathShift := parent.mathShift
	if parentMathShift == "" {
		parentMathShift = "normal"
	}
	parentMathFS := parent.mathFontSize
	if parentMathFS <= 0 && parent.size > 0 {
		parentMathFS = float64(parent.size)
	}
	s := style{lineMode: parent.lineMode, wordSpacing: parent.wordSpacing, letterSpacing: parent.letterSpacing, textIndent: parent.textIndent, textTransform: parent.textTransform, smallCaps: parent.smallCaps, listStyleType: parent.listStyleType, captionSide: parent.captionSide, rootSize: parent.rootSize, rootLine: parent.rootLine, direction: parentDir, mathStyle: parentMathStyle, mathShift: parentMathShift, mathDepth: parent.mathDepth, mathFontSize: parentMathFS, inMath: parent.inMath, whiteSpace: parent.whiteSpace, overflowWrap: parent.overflowWrap, spacing: parent.spacing, cellPadding: parent.cellPadding, hasCellPadding: parent.hasCellPadding, tableCellBorder: parent.tableCellBorder, centerBlock: parent.centerBlock, collapse: parent.collapse, family: parent.family, italic: parent.italic, underline: parent.underline, strike: parent.strike, lineMultiplier: parent.lineMultiplier, mono: parent.mono, pre: parent.pre, hidden: parent.visibilityHidden, explicitFg: parent.explicitFg, linkID: parent.linkID, size: parent.size, line: parent.line, fg: parent.fg, defaultFg: parent.defaultFg, defaultLink: parent.defaultLink, bold: parent.bold, align: parent.align, flexShrink: 1, display: "inline", vw: vw, vh: vh, opacity: parent.effectiveOpacity(), ownOpacity: 1, opacitySet: parent.opacitySet, svgFill: parent.svgFill, svgStroke: parent.svgStroke}
	fgInherited := true
	rawBW := [4]int{3, 3, 3, 3}
	uaFontSizeMath := false
	var uaPaddingInline cssLength
	var hasUAPaddingInline bool
	var presMathSize cssLength
	var hasPresMathSize bool

	if asciiEqualFold(n.attrs["dir"], "rtl") {
		s.direction = "rtl"
	} else if asciiEqualFold(n.attrs["dir"], "ltr") {
		s.direction = "ltr"
	}

	if n.mathNS {
		applyMathMLUARules(n, parent, &s, &rawBW, &uaFontSizeMath, &uaPaddingInline, &hasUAPaddingInline)
		applyMathMLPresentationalHints(n, parent, &s, &fgInherited, &presMathSize, &hasPresMathSize)
		if n.tag == "a" {
			s.linkID = 0
			if SafeURL(n.attrs["href"]) != "" {
				s.linkID = n.id
				s.underline = true
				fgInherited = false
				if s.defaultLink.A > 0 {
					s.fg = s.defaultLink
					s.explicitFg = true
				} else {
					s.fg = color.RGBA{40, 92, 186, 255}
					s.explicitFg = false
				}
			}
		}
		if value, ok := n.attrs["hidden"]; ok && !strings.EqualFold(value, "until-found") {
			s.display = "none"
		}
		if hasAttr(n, "popover") && !n.popoverOpen {
			s.display = "none"
		}
	} else {
		if n.tag == "svg" {
			s.width, _ = parseLength(n.attrs["width"], true, false)
			s.height, _ = parseLength(n.attrs["height"], true, false)
		}
		switch n.tag {
		case "document", "html", "body", "address", "article", "aside", "blockquote", "center", "dd", "details", "dialog", "dir", "div", "dl", "dt", "fieldset", "figcaption", "figure", "footer", "form", "h1", "h2", "h3", "h4", "h5", "h6", "header", "hgroup", "hr", "legend", "li", "listing", "main", "menu", "nav", "ol", "p", "plaintext", "pre", "search", "section", "summary", "ul", "xmp", "table", "thead", "tbody", "tfoot", "tr", "td", "th", "caption":
			s.display = "block"
		case "area", "base", "basefont", "datalist", "head", "link", "meta", "noembed", "noframes", "param", "rp", "script", "style", "template", "title", "colgroup", "col":
			s.display = "none"
		}
		if n.fragmentHost {
			fragmentHostDefaults(n, &s)
		}
		switch n.tag {
		case "h1":
			s.size = 32
			if parent.lineMode == 0 {
				s.line = 40
			}
			s.bold = true
			s.margin = [4]cssLength{px(12), {}, px(12), {}}
		case "h2":
			s.size = 24
			if parent.lineMode == 0 {
				s.line = 32
			}
			s.bold = true
			s.margin = [4]cssLength{px(10), {}, px(10), {}}
		case "h3":
			s.size = 20
			if parent.lineMode == 0 {
				s.line = 28
			}
			s.bold = true
			s.margin = [4]cssLength{px(8), {}, px(8), {}}
		case "h4":
			s.size = 16
			if parent.lineMode == 0 {
				s.line = 22
			}
			s.bold = true
			s.margin = [4]cssLength{px(8), {}, px(8), {}}
		case "h5":
			s.size = 14
			if parent.lineMode == 0 {
				s.line = 20
			}
			s.bold = true
			s.margin = [4]cssLength{px(8), {}, px(8), {}}
		case "h6":
			s.size = 12
			if parent.lineMode == 0 {
				s.line = 18
			}
			s.bold = true
			s.margin = [4]cssLength{px(8), {}, px(8), {}}
		case "body":
			s.margin = uniform(8)
		case "p", "dl":
			s.margin = [4]cssLength{{value: 1, unit: lengthEM}, {}, {value: 1, unit: lengthEM}, {}}
		case "blockquote":
			s.margin = [4]cssLength{{value: 1, unit: lengthEM}, px(40), {value: 1, unit: lengthEM}, px(40)}
		case "dt":
			s.bold = true
		case "dd":
			s.margin = [4]cssLength{{}, {}, {}, px(40)}
		case "hr":
			s.margin = [4]cssLength{px(8), {}, px(8), {}}
			s.height = px(1)
			s.bg = color.RGBA{180, 188, 200, 255}
		case "ul", "ol":
			s.margin = [4]cssLength{px(8), {}, px(8), {}}
		case "center":
			s.align = "center"
			s.centerBlock = true
		case "table":
			s.align = ""
			s.centerBlock = false
			s.vertical = "middle"
			s.hasCellPadding = false
			s.cellPadding = 0
			s.tableCellBorder = false
			if cs := strings.TrimSpace(n.attrs["cellspacing"]); cs != "" {
				if v, err := strconv.Atoi(strings.TrimSuffix(strings.ToLower(cs), "px")); err == nil && v >= 0 && v <= 256 {
					s.spacing = [2]int{v, v}
				}
			}
			if cp := strings.TrimSpace(n.attrs["cellpadding"]); cp != "" {
				if v, err := strconv.Atoi(strings.TrimSuffix(strings.ToLower(cp), "px")); err == nil && v >= 0 && v <= 256 {
					s.hasCellPadding = true
					s.cellPadding = v
				}
			}
			if bAttr, hasB := n.attrs["border"]; hasB {
				bTrim := strings.TrimSpace(strings.TrimSuffix(strings.ToLower(strings.TrimSpace(bAttr)), "px"))
				v, err := strconv.Atoi(bTrim)
				if bTrim == "" || (err == nil && v > 0) {
					s.tableCellBorder = true
					rawBW = [4]int{1, 1, 1, 1}
					s.borderStyle = [4]string{"solid", "solid", "solid", "solid"}
				}
			}
		case "thead", "tbody", "tfoot", "tr":
			s.vertical = parent.vertical
		case "td", "th":
			s.vertical = parent.vertical
			if parent.hasCellPadding {
				s.padding = uniform(parent.cellPadding)
			} else {
				s.padding = [4]cssLength{{}, px(4), {}, px(4)}
			}
			if parent.tableCellBorder {
				rawBW = [4]int{1, 1, 1, 1}
				s.borderStyle = [4]string{"solid", "solid", "solid", "solid"}
			}
		}
		if d.replacedEntry(n) != nil {
			replacedHints(n, &s)
		} else {
			replacedDefaults(n, &s, &rawBW)
		}
		controlDefaults(n, &s, &rawBW)
		if value, ok := n.attrs["hidden"]; ok && !strings.EqualFold(value, "until-found") {
			s.display = "none"
		}
		if hasAttr(n, "popover") && !n.popoverOpen && !(n.tag == "dialog" && hasAttr(n, "open")) {
			s.display = "none"
		}
		if n.tag == "dialog" || n.popoverOpen {
			if !hasAttr(n, "open") && !n.popoverOpen {
				s.display = "none"
			}
			rawBW = [4]int{1, 1, 1, 1}
			s.borderStyle = [4]string{"solid", "solid", "solid", "solid"}
			s.padding = uniform(16)
		}
		if parent.centerBlock && s.display == "block" {
			s.margin[1] = cssLength{unit: lengthAuto}
			s.margin[3] = cssLength{unit: lengthAuto}
		}
		// Presentational HTML attributes (§15.3) apply below any author CSS rule.
		switch n.tag {
		case "body", "table", "thead", "tbody", "tfoot", "tr", "td", "th":
			if c, ok := htmlColor(n.attrs["bgcolor"]); ok {
				s.bg = c
			}
		}
		if n.tag == "body" {
			if c, ok := htmlColor(n.attrs["text"]); ok {
				s.fg = c
				s.defaultFg = c
				s.explicitFg = true
				fgInherited = false
			}
			if c, ok := htmlColor(n.attrs["link"]); ok {
				s.defaultLink = c
			}
		}
		switch n.tag {
		case "div", "p", "h1", "h2", "h3", "h4", "h5", "h6", "td", "th", "tr", "thead", "tbody", "tfoot", "caption":
			switch al := strings.ToLower(strings.TrimSpace(n.attrs["align"])); al {
			case "left", "right", "justify":
				s.align = al
				s.centerBlock = false
			case "center":
				s.align = "center"
				s.centerBlock = true
			}
		case "table":
			switch strings.ToLower(strings.TrimSpace(n.attrs["align"])) {
			case "center":
				s.margin[1] = cssLength{unit: lengthAuto}
				s.margin[3] = cssLength{unit: lengthAuto}
			case "left":
				s.margin[1] = cssLength{unit: lengthAuto}
				s.margin[3] = cssLength{}
			case "right":
				s.margin[1] = cssLength{}
				s.margin[3] = cssLength{unit: lengthAuto}
			}
		}
		switch n.tag {
		case "td", "th", "tr", "thead", "tbody", "tfoot":
			switch val := strings.ToLower(strings.TrimSpace(n.attrs["valign"])); val {
			case "top", "middle", "bottom", "baseline":
				s.vertical = val
			}
		}
		switch n.tag {
		case "table", "td", "th":
			if w, ok := htmlLength(n.attrs["width"]); ok {
				s.width = w
			}
			if h, ok := htmlLength(n.attrs["height"]); ok {
				s.height = h
			}
		case "tr":
			if h, ok := htmlLength(n.attrs["height"]); ok {
				s.height = h
			}
		}
		if n.tag == "font" {
			if c, ok := htmlColor(n.attrs["color"]); ok {
				s.fg = c
				s.explicitFg = true
				fgInherited = false
			}
			if face := strings.TrimSpace(n.attrs["face"]); face != "" {
				s.family = face
				s.mono = strings.EqualFold(face, "monospace") || strings.EqualFold(face, "Go Mono") || strings.EqualFold(face, "IBM Plex Mono")
			}
			if sz, ok := htmlFontSize(n.attrs["size"]); ok {
				s.size = sz
			}
		}
		if n.tag == "big" {
			s.size = max(1, parent.size*6/5)
		}
		if n.tag == "small" && parent.size > 0 {
			s.size = max(1, (parent.size*85+50)/100)
		}
		if (n.tag == "sub" || n.tag == "sup") && parent.size > 0 {
			s.size = max(1, (parent.size*80+50)/100)
			s.vertical = n.tag
		}
		if n.tag == "mark" {
			s.bg = color.RGBA{255, 243, 163, 255}
			s.fg = color.RGBA{0, 0, 0, 255}
			s.explicitFg = true
			fgInherited = false
		}
		if n.tag == "em" || n.tag == "i" || n.tag == "cite" || n.tag == "dfn" || n.tag == "var" || n.tag == "address" {
			s.italic = true
		}
		if n.tag == "u" || n.tag == "ins" || n.tag == "abbr" && hasAttr(n, "title") {
			s.underline = true
		}
		if n.tag == "s" || n.tag == "del" || n.tag == "strike" {
			s.strike = true
		}
		if n.tag == "pre" {
			s.family = "Go Mono"
			s.mono = true
			s.pre = true
			s.whiteSpace = "pre-wrap"
			s.margin = [4]cssLength{px(8), {}, px(8), {}}
		}
		if n.tag == "code" || n.tag == "kbd" || n.tag == "samp" || n.tag == "tt" {
			s.family = "Go Mono"
			s.mono = true
		}
		if n.tag == "a" {
			s.linkID = 0
			if SafeURL(n.attrs["href"]) != "" {
				s.linkID = n.id
				s.underline = true
				fgInherited = false
				if s.defaultLink.A > 0 {
					s.fg = s.defaultLink
					s.explicitFg = true
				} else {
					s.fg = color.RGBA{40, 92, 186, 255}
					s.explicitFg = false
				}
			}
		}
		if n.tag == "strong" || n.tag == "b" || n.tag == "th" {
			s.bold = true
		}
		s.mathFontSize = float64(s.size)
	}
	values := n.decl
	resolveAuthorMathProps(n, parent, values, &s)
	if hasUAPaddingInline {
		if s.direction == "rtl" {
			s.padding[1] = uaPaddingInline
			s.padding[3] = uaPaddingInline
		} else {
			s.padding[3] = uaPaddingInline
			s.padding[1] = uaPaddingInline
		}
	}
	if cv := values["color"]; isCSSKeyword(cv) {
		if resolveCSSKeyword("color", cv) == "inherit" {
			s.fg = parent.fg
			s.explicitFg = parent.explicitFg
			fgInherited = true
		} else if s.defaultFg.A > 0 {
			s.fg = s.defaultFg
			s.explicitFg = true
			fgInherited = false
		} else {
			s.fg = color.RGBA{0, 0, 0, 255}
			s.explicitFg = false
			fgInherited = false
		}
	} else if c, ok := cssColor(cv, parent.fg); ok {
		s.fg = c
		s.explicitFg = true
		fgInherited = strings.EqualFold(strings.TrimSpace(cv), "currentcolor")
	}
	cssSized := false // font-size set by the cascade: line-height: normal follows the new size
	if fsv, hasFSV := values["font-size"]; hasFSV {
		if isCSSKeyword(fsv) {
			if resolveCSSKeyword("font-size", fsv) == "inherit" {
				s.size = parent.size
				s.mathFontSize = parentMathFS
			} else {
				s.size = 16
				s.mathFontSize = 16
				cssSized = true
			}
		} else if asciiEqualFold(fsv, "math") {
			s.mathFontSize = scaleMathFontSize(parentMathFS, parent.mathDepth, s.mathDepth, parentMF)
			s.size = max(1, int(math.Round(s.mathFontSize)))
			cssSized = true
		} else if sz, ok := fontSizeKeyword(fsv, parent.size); ok {
			s.size = sz
			s.mathFontSize = float64(sz)
			cssSized = true
		} else if value, ok := parseLength(fsv, false, false); ok {
			if n.mathNS {
				s.mathFontSize = resolveMathFontSizeLength(value, parentMathFS, s.rootSize, s.rootLine, parent.line, s.vw, s.vh, parentMF)
				if s.mathFontSize <= 0 {
					s.size = 0
				} else {
					s.size = max(1, int(math.Round(s.mathFontSize)))
				}
			} else {
				value = value.computedViewport(parent.size, s.rootSize, s.vw, s.vh)
				s.size = value.resolve(parent.size, 128)
				s.mathFontSize = float64(s.size)
			}
			cssSized = true
		}
	} else if hasPresMathSize {
		s.mathFontSize = resolveMathFontSizeLength(presMathSize, parentMathFS, s.rootSize, s.rootLine, parent.line, s.vw, s.vh, parentMF)
		if s.mathFontSize <= 0 {
			s.size = 0
		} else {
			s.size = max(1, int(math.Round(s.mathFontSize)))
		}
		cssSized = true
	} else if uaFontSizeMath {
		s.mathFontSize = scaleMathFontSize(parentMathFS, parent.mathDepth, s.mathDepth, parentMF)
		if s.mathFontSize <= 0 {
			s.size = 0
		} else {
			s.size = max(1, int(math.Round(s.mathFontSize)))
		}
		cssSized = true
	}
	if n.tag == "html" && !n.mathNS {
		s.rootSize = s.size
	}
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := values[k]
		kw := ""
		if isCSSKeyword(v) {
			kw = resolveCSSKeyword(k, v)
		}
		switch k {
		case "font-size": // Resolved before all font-relative properties.

		case "font-family":
			if kw == "inherit" {
				s.family, s.mono = parent.family, parent.mono
			} else if kw == "initial" {
				s.family, s.mono = "", false
			} else {
				s.family = v
				s.mono = false
			}
		case "font-style":
			if kw == "inherit" {
				s.italic = parent.italic
			} else if kw == "initial" {
				s.italic = false
			} else {
				switch strings.ToLower(v) {
				case "italic", "oblique":
					s.italic = true
				case "normal":
					s.italic = false
				}
			}
		case "font-variant":
			if kw == "inherit" {
				s.smallCaps = parent.smallCaps
			} else if kw == "initial" {
				s.smallCaps = false
			} else {
				switch strings.ToLower(v) {
				case "small-caps":
					s.smallCaps = true
				case "normal":
					s.smallCaps = false
				}
			}
		case "font-weight":
			if kw == "inherit" {
				s.bold = parent.bold
			} else if kw == "initial" {
				s.bold = false
			} else if strings.EqualFold(v, "bold") || strings.EqualFold(v, "bolder") {
				s.bold = true
			} else if strings.EqualFold(v, "normal") || strings.EqualFold(v, "lighter") {
				s.bold = false
			} else if weight, e := strconv.Atoi(v); e == nil && weight >= 1 && weight <= 1000 {
				s.bold = weight >= 600
			}
		case "line-height":
			if kw == "inherit" {
				s.line, s.lineMode, s.lineMultiplier = parent.line, parent.lineMode, parent.lineMultiplier
			} else if kw == "initial" || v == "normal" {
				s.lineMultiplier = 1.375
				s.lineMode = 2
			} else if cssNumber.MatchString(v) {
				if l, ok := parseLength(v, false, false); ok {
					s.lineMultiplier = min(l.value, 16)
					s.lineMode = 2
				}
			} else if l, ok := parseLength(v, false, false); ok {
				s.line = s.computeLen(l).resolve(s.size, 256)
				s.lineMultiplier = 0
				s.lineMode = 1
			}
		case "word-spacing":
			if kw == "inherit" {
				s.wordSpacing = parent.wordSpacing
			} else if kw == "initial" {
				s.wordSpacing = 0
			} else if l, ok := wordSpacingValue(v); ok {
				s.wordSpacing = max(-256, min(256, s.computeLen(l).offset(0)))
			}
		case "letter-spacing":
			if kw == "inherit" {
				s.letterSpacing = parent.letterSpacing
			} else if kw == "initial" {
				s.letterSpacing = 0
			} else if l, ok := wordSpacingValue(v); ok {
				s.letterSpacing = max(-256, min(256, s.computeLen(l).offset(0)))
			}
		case "text-indent":
			if kw == "inherit" {
				s.textIndent = parent.textIndent
			} else if kw == "initial" {
				s.textIndent = cssLength{}
			} else if l, ok := parseInset(v); ok && l.unit != lengthAuto {
				s.textIndent = s.computeLen(l)
			}
		case "text-transform":
			if kw == "inherit" {
				s.textTransform = parent.textTransform
			} else if kw == "initial" {
				s.textTransform = ""
			} else {
				switch asciiLower(v) {
				case "uppercase", "lowercase", "capitalize", "math-auto":
					s.textTransform = asciiLower(v)
				case "none":
					s.textTransform = ""
				}
			}
		case "direction", "math-style", "math-shift", "math-depth":
			// Resolved in resolveAuthorMathProps before font-size.
		case "list-style-type":
			if kw == "inherit" {
				s.listStyleType = parent.listStyleType
			} else if kw == "initial" {
				s.listStyleType = ""
			} else {
				switch strings.ToLower(v) {
				case "none", "disc", "circle", "square", "decimal", "decimal-leading-zero", "lower-alpha", "lower-latin", "upper-alpha", "upper-latin", "lower-roman", "upper-roman":
					s.listStyleType = strings.ToLower(v)
				}
			}
		case "caption-side":
			if kw == "inherit" {
				s.captionSide = parent.captionSide
			} else if kw == "initial" {
				s.captionSide = ""
			} else {
				switch strings.ToLower(v) {
				case "top", "bottom":
					s.captionSide = strings.ToLower(v)
				}
			}
		case "overflow", "overflow-x", "overflow-y":
			if kw == "inherit" {
				s.overflow = parent.overflow
			} else if kw == "initial" {
				s.overflow = ""
			} else {
				switch strings.ToLower(v) {
				case "visible", "hidden", "clip", "auto", "scroll":
					s.overflow = strings.ToLower(v)
				}
			}
		case "text-overflow":
			if kw == "inherit" {
				s.textOverflow = parent.textOverflow
			} else if kw == "initial" {
				s.textOverflow = ""
			} else {
				switch strings.ToLower(v) {
				case "clip", "ellipsis":
					s.textOverflow = strings.ToLower(v)
				}
			}
		case "flex-direction":
			if kw == "inherit" {
				s.flexDirection = parent.flexDirection
			} else if kw == "initial" {
				s.flexDirection = "row"
			} else {
				switch strings.ToLower(v) {
				case "row", "row-reverse", "column", "column-reverse":
					s.flexDirection = strings.ToLower(v)
				}
			}
		case "flex-wrap":
			if kw == "inherit" {
				s.flexWrap = parent.flexWrap
			} else if kw == "initial" {
				s.flexWrap = "nowrap"
			} else {
				switch strings.ToLower(v) {
				case "nowrap", "wrap":
					s.flexWrap = strings.ToLower(v)
				}
			}
		case "justify-content":
			if kw == "inherit" {
				s.justifyContent = parent.justifyContent
			} else if kw == "initial" {
				s.justifyContent = "flex-start"
			} else {
				switch strings.ToLower(v) {
				case "flex-start", "flex-end", "center", "space-between", "space-around", "space-evenly", "start", "end":
					s.justifyContent = strings.ToLower(v)
				}
			}
		case "justify-items", "justify-self":
			target := &s.justifyItems
			if k == "justify-self" {
				target = &s.justifySelf
			}
			if kw == "inherit" {
				if k == "justify-self" {
					*target = parent.justifySelf
				} else {
					*target = parent.justifyItems
				}
			} else if kw == "initial" {
				*target = ""
			} else {
				switch strings.ToLower(v) {
				case "start", "end", "center", "stretch", "left", "right", "flex-start", "flex-end", "self-start", "self-end", "normal", "auto":
					*target = strings.ToLower(v)
				}
			}
		case "align-items":
			if kw == "inherit" {
				s.alignItems = parent.alignItems
			} else if kw == "initial" {
				s.alignItems = "stretch"
			} else {
				switch strings.ToLower(v) {
				case "stretch", "flex-start", "flex-end", "center", "baseline", "start", "end":
					s.alignItems = strings.ToLower(v)
				}
			}
		case "flex-grow":
			if kw == "inherit" {
				s.flexGrow = parent.flexGrow
			} else if kw == "initial" {
				s.flexGrow = 0
			} else if g, err := strconv.ParseFloat(v, 64); err == nil && g >= 0 && g <= 1000 {
				s.flexGrow = g
			}
		case "flex-shrink":
			if kw == "inherit" {
				s.flexShrink = parent.flexShrink
			} else if kw == "initial" {
				s.flexShrink = 1
			} else if sh, err := strconv.ParseFloat(v, 64); err == nil && sh >= 0 && sh <= 1000 {
				s.flexShrink = sh
			}
		case "flex-basis":
			if kw == "inherit" {
				s.flexBasis = parent.flexBasis
			} else if kw == "initial" {
				s.flexBasis = cssLength{}
			} else if l, ok := parseLength(v, true, false); ok {
				s.flexBasis = s.computeLen(l)
			}
		case "row-gap":
			if kw == "inherit" {
				s.rowGap = parent.rowGap
			} else if kw == "initial" {
				s.rowGap = cssLength{}
			} else if l, ok := parseLength(v, false, false); ok {
				s.rowGap = s.computeLen(l)
			}
		case "column-gap":
			if kw == "inherit" {
				s.colGap = parent.colGap
			} else if kw == "initial" {
				s.colGap = cssLength{}
			} else if l, ok := parseLength(v, false, false); ok {
				s.colGap = s.computeLen(l)
			}
		case "text-decoration-line":
			if kw == "inherit" {
				s.underline, s.strike = parent.underline, parent.strike
				continue
			} else if kw == "initial" {
				s.underline, s.strike = false, false
				continue
			}
			underline, strike, valid := false, false, true
			tokens := strings.Fields(v)
			if len(tokens) == 0 {
				valid = false
			}
			for _, token := range tokens {
				switch token {
				case "underline":
					underline = true
				case "line-through":
					strike = true
				case "none":
					if len(tokens) != 1 {
						valid = false
					}
				default:
					valid = false
				}
			}
			if valid {
				s.underline, s.strike = underline, strike
			}
		case "color":
			// Color resolves first so currentColor is independent of key order.
		case "border-top-left-radius", "border-top-right-radius", "border-bottom-right-radius", "border-bottom-left-radius":
			for i, name := range radiusNames {
				if k != name {
					continue
				}
				if kw == "inherit" {
					s.radii[i] = parent.radii[i]
				} else if kw == "initial" {
					s.radii[i] = [2]cssLength{}
				} else if v, ok := radiusValues(v, false); ok {
					for j := range 2 {
						s.radii[i][j] = s.computeLen(v[0][j])
					}
				}
			}
		case "background-color":
			if kw == "inherit" {
				s.bg = parent.bg
			} else if kw == "initial" {
				s.bg = color.RGBA{}
			} else {
				s.bg, _ = cssColor(v, s.fg)
			}
		case "background-image":
			if kw == "inherit" {
				s.bgImage = parent.bgImage
			} else if kw == "initial" {
				s.bgImage = ""
			} else if img, ok := parseBackgroundImage(v); ok {
				if img == "none" {
					s.bgImage = ""
				} else {
					s.bgImage = img
				}
			}
		case "background-size":
			if kw == "inherit" {
				s.bgSizeMode, s.bgSize = parent.bgSizeMode, parent.bgSize
			} else if kw == "initial" {
				s.bgSizeMode, s.bgSize = "", [2]cssLength{}
			} else if mode, sz, ok := parseBackgroundSize(v); ok {
				s.bgSizeMode = mode
				s.bgSize = [2]cssLength{s.computeLen(sz[0]), s.computeLen(sz[1])}
			}
		case "background-position":
			if kw == "inherit" {
				s.bgPos, s.bgPosSet = parent.bgPos, parent.bgPosSet
			} else if kw == "initial" {
				s.bgPos, s.bgPosSet = [2]cssLength{}, false
			} else if pos, ok := parseBackgroundPosition(v); ok {
				s.bgPos = [2]cssLength{s.computeLen(pos[0]), s.computeLen(pos[1])}
				s.bgPosSet = true
			}
		case "background-position-x":
			if kw == "inherit" {
				s.bgPos[0], s.bgPosSet = parent.bgPos[0], parent.bgPosSet
			} else if kw == "initial" {
				s.bgPos[0] = cssLength{}
			} else if pos, ok := parseBackgroundPosition(v); ok {
				s.bgPos[0] = s.computeLen(pos[0])
				s.bgPosSet = true
			}
		case "background-position-y":
			if kw == "inherit" {
				s.bgPos[1], s.bgPosSet = parent.bgPos[1], parent.bgPosSet
			} else if kw == "initial" {
				s.bgPos[1] = cssLength{}
			} else if pos, ok := parseBackgroundPosition(v); ok {
				lv := strings.ToLower(strings.TrimSpace(v))
				if lv == "top" || lv == "bottom" || lv == "center" {
					s.bgPos[1] = s.computeLen(pos[1])
				} else {
					s.bgPos[1] = s.computeLen(pos[0])
				}
				s.bgPosSet = true
			}
		case "background-repeat":
			if kw == "inherit" {
				s.bgRepeat = parent.bgRepeat
			} else if kw == "initial" {
				s.bgRepeat = ""
			} else if rep, ok := parseBackgroundRepeat(v); ok {
				s.bgRepeat = rep
			}
		case "border-collapse":
			if kw == "inherit" {
				s.collapse = parent.collapse
			} else if kw == "initial" || v == "separate" {
				s.collapse = false
			} else if v == "collapse" {
				s.collapse = true
			}
		case "width":
			if kw == "inherit" {
				s.width = parent.width
			} else if kw == "initial" {
				s.width = cssLength{}
			} else {
				s.width, _ = parseLength(v, true, false)
			}
		case "height":
			if kw == "inherit" {
				s.height = parent.height
			} else if kw == "initial" {
				s.height = cssLength{}
			} else {
				s.height, _ = parseLength(v, true, false)
			}
		case "max-width":
			if kw == "inherit" {
				s.maxWidth = parent.maxWidth
			} else if kw == "initial" {
				s.maxWidth = cssLength{}
			} else {
				s.maxWidth, _ = parseLength(v, false, true)
			}
		case "min-width":
			if kw == "inherit" {
				s.minWidth = parent.minWidth
			} else if kw == "initial" {
				s.minWidth = cssLength{}
			} else {
				s.minWidth, _ = parseLength(v, false, false)
			}
		case "min-height":
			if kw == "inherit" {
				s.minHeight = parent.minHeight
			} else if kw == "initial" {
				s.minHeight = cssLength{}
			} else {
				s.minHeight, _ = parseLength(v, false, false)
			}
		case "max-height":
			if kw == "inherit" {
				s.maxHeight = parent.maxHeight
			} else if kw == "initial" {
				s.maxHeight = cssLength{}
			} else {
				s.maxHeight, _ = parseLength(v, false, true)
			}
		case "float":
			if kw == "inherit" {
				s.floatSide = parent.floatSide
			} else if kw == "initial" {
				s.floatSide = "none"
			} else {
				s.floatSide = v
			}
		case "clear":
			if kw == "inherit" {
				s.clear = parent.clear
			} else if kw == "initial" {
				s.clear = "none"
			} else {
				s.clear = v
			}
		case "position":
			if kw == "inherit" {
				s.position = parent.position
				if parent.fixed {
					s.position = "fixed"
				}
			} else if kw == "initial" {
				s.position = "static"
			} else if supportedPosition(v) {
				s.position = v
			}
		case "z-index":
			if kw == "inherit" {
				s.zIndex = parent.zIndex
			} else if kw == "initial" || strings.EqualFold(v, "auto") {
				s.zIndex = 0
			} else if z, err := strconv.Atoi(v); err == nil {
				s.zIndex = max(-1000000, min(1000000, z))
			}
		case "top", "right", "bottom", "left":
			for i, side := range borderSides {
				if k == side {
					if kw == "inherit" {
						s.inset[i] = parent.inset[i]
					} else if kw == "initial" {
						s.inset[i] = cssLength{}
					} else {
						s.inset[i], _ = parseInset(v)
					}
				}
			}
		case "box-sizing":
			if kw == "inherit" {
				s.borderBox = parent.borderBox
			} else if kw == "initial" || v == "content-box" {
				s.borderBox = false
			} else if v == "border-box" {
				s.borderBox = true
			}
		case "display":
			if kw == "inherit" {
				s.display = normalizeElementDisplay(n, parent.display)
			} else if kw == "initial" {
				s.display = normalizeElementDisplay(n, "inline")
			} else if norm, ok := normalizeDisplayValue(v); ok {
				s.display = normalizeElementDisplay(n, norm)
			}
		case "-webkit-line-clamp", "line-clamp":
			if kw != "" {
				s.lineClamp = 0
			} else if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n > 0 {
				s.lineClamp = min(n, 64)
			}
		case "transform":
			s.offCanvas = offCanvasTransform(v)
		case "mask-image", "-webkit-mask-image", "mask", "-webkit-mask":
			s.masked = kw == "" && !strings.EqualFold(strings.TrimSpace(v), "none")
		case "grid-template-columns":
			if kw == "inherit" {
				if len(parent.gridCols) > 0 {
					s.gridCols = append([]gridTrack(nil), parent.gridCols...)
				} else {
					s.gridCols = nil
				}
			} else if kw == "initial" {
				s.gridCols = nil
			} else if cols, ok := parseGridTemplateColumns(v); ok {
				for i := range cols {
					cols[i].minLen = s.computeLen(cols[i].minLen)
					cols[i].maxLen = s.computeLen(cols[i].maxLen)
				}
				s.gridCols = cols
			}
		case "grid-column-start":
			if kw == "inherit" {
				s.gridColStart, s.gridColSpan = parent.gridColStart, parent.gridColSpan
			} else if kw == "initial" {
				s.gridColStart, s.gridColSpan = 0, 0
			} else if line, span, ok := parseGridLineOrSpan(v); ok {
				s.gridColStart, s.gridColSpan = line, span
			}
		case "grid-column-end":
			if kw == "inherit" {
				s.gridColEnd, s.gridColEndSpan = parent.gridColEnd, parent.gridColEndSpan
			} else if kw == "initial" {
				s.gridColEnd, s.gridColEndSpan = 0, 0
			} else if line, span, ok := parseGridLineOrSpan(v); ok {
				s.gridColEnd, s.gridColEndSpan = line, span
			}
		case "white-space":
			if kw == "inherit" {
				s.whiteSpace, s.pre = parent.whiteSpace, parent.pre
			} else if kw == "initial" {
				s.whiteSpace, s.pre = "normal", false
			} else {
				switch v {
				case "normal", "nowrap", "pre", "pre-wrap", "pre-line", "break-spaces":
					s.whiteSpace = v
					s.pre = v == "pre" || v == "pre-wrap" || v == "break-spaces"
				}
			}
		case "overflow-wrap", "word-wrap":
			if kw == "inherit" {
				s.overflowWrap = parent.overflowWrap
			} else if kw == "initial" {
				s.overflowWrap = "normal"
			} else {
				switch v {
				case "normal", "break-word", "anywhere":
					s.overflowWrap = v
				}
			}
		case "border-spacing":
			if kw == "inherit" {
				s.spacing = parent.spacing
			} else if kw == "initial" {
				s.spacing = [2]int{2, 2}
			} else {
				parts, ok := cssTokens(v)
				if ok && (len(parts) == 1 || len(parts) == 2) {
					a, ok := parseLength(parts[0], false, false)
					b := a
					valid := ok && a.absolute()
					if len(parts) == 2 {
						b, ok = parseLength(parts[1], false, false)
						valid = valid && ok && b.absolute()
					}
					if valid {
						s.spacing = [2]int{s.computeLen(a).resolve(0, 256), s.computeLen(b).resolve(0, 256)}
					}
				}
			}
		case "opacity":
			if kw == "inherit" {
				own := 1.0
				if parent.opacitySet {
					own = parent.ownOpacity
				}
				s.ownOpacity = own
				s.opacity = parent.effectiveOpacity() * own
				s.opacitySet = parent.opacitySet
			} else if kw == "initial" {
				s.ownOpacity = 1
				s.opacity = parent.effectiveOpacity()
				s.opacitySet = parent.opacitySet
			} else if op, ok := parseOpacity(v); ok {
				s.ownOpacity = op
				s.opacity = parent.effectiveOpacity() * op
				s.opacitySet = true
			}
		case "aspect-ratio":
			if kw == "inherit" {
				s.aspectRatio, s.aspectAuto = parent.aspectRatio, parent.aspectAuto
			} else if kw == "initial" {
				s.aspectRatio, s.aspectAuto = 0, false
			} else if ar, ok := parseAspectRatio(v); ok {
				s.aspectRatio, s.aspectAuto = ar, strings.Contains(strings.ToLower(v), "auto")
			}
		case "fill", "stroke":
			// SVG paint set from CSS (Tailwind's fill-white on an <svg
			// fill="none">) wins over the presentation attribute and is
			// inherited by descendants without their own, as in a browser.
			target := &s.svgFill
			inherited := parent.svgFill
			if k == "stroke" {
				target, inherited = &s.svgStroke, parent.svgStroke
			}
			if kw == "inherit" {
				*target = inherited
			} else if kw == "initial" {
				*target = ""
			} else if paint := strings.TrimSpace(v); svgPaintValue(paint) {
				*target = paint
			}
		case "object-fit":
			if kw == "inherit" {
				s.objectFit = parent.objectFit
			} else if kw == "initial" {
				s.objectFit = ""
			} else if isObjectFit(v) {
				s.objectFit = strings.ToLower(strings.TrimSpace(v))
			}
		case "vertical-align":
			if kw == "inherit" {
				s.vertical = parent.vertical
			} else if kw == "initial" {
				s.vertical = ""
			} else if v == "top" || v == "middle" || v == "bottom" || v == "sub" || v == "super" || v == "baseline" {
				s.vertical = v
			}
		case "text-align":
			if kw == "inherit" {
				s.align = parent.align
				s.centerBlock = parent.centerBlock
			} else if kw == "initial" {
				s.align = ""
				s.centerBlock = false
			} else {
				switch strings.ToLower(v) {
				case "left", "right", "center", "justify":
					s.align = strings.ToLower(v)
				case "start":
					s.align = "left"
				case "end":
					s.align = "right"
				}
				if s.align != "center" {
					s.centerBlock = false
				}
			}
		case "visibility":
			if kw == "inherit" {
				s.hidden = parent.visibilityHidden
			} else if kw == "initial" {
				s.hidden = false
			} else {
				switch strings.ToLower(v) {
				case "hidden", "collapse":
					s.hidden = true
				case "visible":
					s.hidden = false
				}
			}
		default:
			for i, side := range borderSides {
				if k == "margin-"+side {
					if kw == "inherit" {
						s.margin[i] = parent.margin[i]
					} else if kw == "initial" {
						s.margin[i] = cssLength{}
					} else {
						s.margin[i], _ = parseInset(v)
					}
				}
				if k == "padding-"+side {
					if kw == "inherit" {
						s.padding[i] = parent.padding[i]
					} else if kw == "initial" {
						s.padding[i] = cssLength{}
					} else {
						s.padding[i], _ = parseLength(v, false, false)
					}
				}
				if k == "border-"+side+"-width" {
					if kw == "inherit" {
						rawBW[i] = parent.bw[i]
					} else if kw == "initial" {
						rawBW[i] = 3
					} else if l, ok := borderWidth(v); ok {
						rawBW[i] = s.computeLen(l).resolve(0, 256)
						if rawBW[i] == 0 && l.value > 0 {
							rawBW[i] = 1 // a hairline: browsers never draw a positive width as nothing
						}
					}
				}
				if k == "border-"+side+"-style" {
					if kw == "inherit" {
						s.borderStyle[i] = parent.borderStyle[i]
					} else if kw == "initial" {
						s.borderStyle[i] = "none"
					} else if isBorderStyle(v) {
						s.borderStyle[i] = strings.ToLower(v)
					}
				}
				if k == "border-"+side+"-color" {
					if kw == "inherit" {
						s.border[i], s.borderSet[i] = parent.border[i], parent.borderSet[i]
					} else if kw == "initial" {
						s.border[i], s.borderSet[i] = color.RGBA{}, false
					} else if c, ok := cssColor(v, s.fg); ok {
						s.border[i], s.borderSet[i] = c, true
					}
				}
			}
		}
	}
	s.visibilityHidden = s.hidden
	s.cssFg, s.cssBg = s.fg, s.bg
	if fgInherited && parent.cssFg != (color.RGBA{}) {
		s.cssFg = parent.cssFg
	}
	if s.opacitySet {
		eff := s.effectiveOpacity()
		if eff <= 0 {
			s.hidden = true
		} else if eff < 1 {
			if fgInherited {
				s.fg = scaleColorAlpha(s.fg, s.ownOpacity)
			} else {
				s.fg = scaleColorAlpha(s.fg, eff)
			}
			s.bg = scaleColorAlpha(s.bg, eff)
			for i := range s.border {
				if s.borderSet[i] {
					s.border[i] = scaleColorAlpha(s.border[i], eff)
				}
			}
		}
	}
	var selfMF *mathFont
	if n.mathNS && resolveSelfMF != nil {
		selfMF = resolveSelfMF(s)
	}
	if s.lineMode == 2 {
		s.line = min(512, int(float64(s.size)*s.lineMultiplier))
	} else if s.lineMode == 1 && n.mathNS {
		if lhv, ok := values["line-height"]; ok && !isCSSKeyword(lhv) && lhv != "normal" && !cssNumber.MatchString(lhv) {
			if l, ok := parseLength(lhv, false, false); ok {
				s.line = s.computeMathLen(l, selfMF).resolve(s.size, 512)
			}
		}
	} else if s.lineMode == 0 {
		switch {
		case s.size == 0:
			s.line = 0
		case cssSized:
			s.line = normalLine(s.size)
		default:
			s.line = max(s.line, s.size+2)
		}
	}
	if n.tag == "html" && !n.mathNS {
		s.rootLine = s.line
	}
	computePropLen := func(l cssLength) cssLength {
		if n.mathNS {
			return s.computeMathLen(l, selfMF)
		}
		return s.computeLen(l)
	}
	if s.direction == "rtl" && len(values) > 0 {
		applyRTLLogicalOverrides(values, &s, &rawBW, computePropLen)
	}
	for i := range s.inset {
		s.inset[i] = computePropLen(s.inset[i])
	}
	if !n.mathNS && (n.tag == "document" || n.tag == "html" || n.tag == "li" || n.tag == "caption" || n.tag == "tr" || n.tag == "td" || n.tag == "th" || n.tag == "thead" || n.tag == "tbody" || n.tag == "tfoot") {
		s.position = "static"
		s.floatSide = "none"
	}
	if n.mathNS && (n.tag == "mtr" || n.tag == "mtd") {
		s.position = "static"
		s.floatSide = "none"
	}
	if parent.display == "block math" || parent.display == "inline math" {
		// MathML Core §2.2.2: float does not apply to children of math layout containers.
		s.floatSide = "none"
	}
	if n.fragmentHost {
		// After the author cascade: no host rule may make a placeholder
		// boxless, as its box is what clips the fragment.
		s.display = fragmentHostDisplay(s.display)
	}
	if d.replacedEntry(n) != nil {
		s.display = replacedDisplay(s.display)
	}
	if s.position == "relative" && s.display == "inline" && n.tag != "img" {
		s.position = "static"
	}
	if s.position == "fixed" {
		s.fixed = true
		s.position = "absolute"
	}
	if s.position == "absolute" {
		s.floatSide = "none"
	}
	if (s.position == "absolute" || s.floatSide == "left" || s.floatSide == "right") && s.display != "none" {
		switch s.display {
		case "inline math", "block math":
			s.display = "block math"
		case "inline-table", "table":
			s.display = "table"
		default:
			s.display = "block"
		}
	}
	if n.mathNS {
		// MathML Core §2.2.2: white-space is treated as nowrap on MathML elements.
		s.whiteSpace = "nowrap"
		s.pre = false
	}
	for i := range s.bw {
		switch s.borderStyle[i] {
		case "solid", "dashed", "dotted":
			s.bw[i] = rawBW[i]
		default:
			s.bw[i] = 0
		}
	}
	// Recompute rawBW via computePropLen for MathML when font-relative border-width was set.
	if n.mathNS {
		for i, side := range borderSides {
			k := "border-" + side + "-width"
			if s.direction == "rtl" {
				if i == 1 && values["\x02bis-width"] != "" {
					k = "\x02bis-width"
				} else if i == 3 && values["\x02bie-width"] != "" {
					k = "\x02bie-width"
				}
			}
			if bv, ok := values[k]; ok && !isCSSKeyword(bv) {
				if l, ok := borderWidth(bv); ok {
					bw := computePropLen(l).resolve(0, 512)
					if bw == 0 && l.value > 0 {
						bw = 1
					}
					if s.borderStyle[i] == "solid" || s.borderStyle[i] == "dashed" || s.borderStyle[i] == "dotted" {
						s.bw[i] = bw
					}
				}
			}
		}
	}
	for _, p := range []*cssLength{&s.width, &s.height, &s.maxWidth, &s.minWidth, &s.minHeight, &s.maxHeight} {
		*p = computePropLen(*p)
	}
	for i := range s.margin {
		s.margin[i] = computePropLen(s.margin[i])
		s.padding[i] = computePropLen(s.padding[i])
	}

	if s.lineClamp > 0 && s.line > 0 {
		// -webkit-line-clamp: the block shows at most that many lines.
		// Approximated as a maximum height with hidden overflow; the
		// ellipsis is not drawn.
		s.maxHeight = px(s.lineClamp * s.line)
		s.overflow = "hidden"
	}
	if s.masked {
		// A masked element's background colour is the icon's fill, shaped by
		// a mask the renderer does not apply; painting it unmasked gives a
		// solid square (Wikipedia's Codex icons). Paint nothing instead.
		s.bg = color.RGBA{}
		s.bgImage = ""
	}
	if s.offCanvas && (s.position == "fixed" || s.position == "absolute") && s.display != "none" {
		// An off-canvas drawer: positioned and translated fully out of
		// view until a script or :checked state brings it back. The
		// renderer has no transforms, so it would otherwise paint the
		// drawer open on top of the page (duckduckgo.com's side menu).
		s.display = "none"
	}
	return s
}

// offCanvasTransform reports a translate() that moves the box by at least
// its own size, or the viewport, along one axis: translate(100%),
// translateX(-100%), translate3d(0, 100%, 0), translateY(100vh).
func offCanvasTransform(v string) bool {
	v = strings.ToLower(v)
	for _, fn := range []string{"translate3d(", "translatex(", "translatey(", "translate("} {
		i := strings.Index(v, fn)
		if i < 0 {
			continue
		}
		end := strings.Index(v[i:], ")")
		if end < 0 {
			return false
		}
		args := strings.Split(v[i+len(fn):i+end], ",")
		axes := args
		if fn == "translate3d(" && len(args) >= 2 {
			axes = args[:2]
		}
		for _, a := range axes {
			a = strings.TrimSpace(a)
			for _, unit := range []string{"%", "vw", "vh"} {
				if n, ok := strings.CutSuffix(a, unit); ok {
					if f, err := strconv.ParseFloat(strings.TrimSpace(n), 64); err == nil && (f >= 100 || f <= -100) {
						return true
					}
				}
			}
		}
	}
	return false
}

// normalLine is the renderer's line-height: normal, the 22px-at-16px ratio
// of the document default, never under the glyph height plus leading.
func normalLine(size int) int {
	return max(size+2, (size*11+4)/8)
}

func (d *Document) cascade(n *node) map[string]string {
	return d.cascadePseudo(n, "")
}

func (d *Document) cascadePseudo(n *node, pseudo string) map[string]string {
	return d.cascadeCandidates(n, pseudo, d.candidateRules(n))
}
func (d *Document) cascadeCandidates(n *node, pseudo string, candidates []int) map[string]string {
	values := map[string]string{}
	if content := defaultPseudo(n, pseudo); content != "" {
		values["content"] = "\x01" + content
		if n.tag == "details" && pseudo == "before" {
			values["display"] = "block"
		}
	}
	scores := map[string]cascadeScore{}
	w := d.cascadedWidth
	if w <= 0 {
		w = 800
	}
	scheme := normalizeColorScheme(d.cascadedScheme)
	for _, ri := range candidates {
		r := d.rules[ri]
		if r.pseudo == pseudo && r.matchesMedia(w, scheme, d.state.Media) && r.selector.matches(n) {
			for k, v := range r.decl {
				v, important := importance(v)
				score := cascadeScore{important: important, layer: d.layerOrder[r.layer], specificity: r.specificity}
				if sc, ok := scores[k]; !ok || score.atLeast(sc) {
					values[k] = v
					scores[k] = score
				}
			}
		}
	}
	if pseudo == "" {
		for k, v := range declarations(n.attrs["style"]) {
			v, important := importance(v)
			score := cascadeScore{important: important, inline: true}
			if sc, ok := scores[k]; !ok || score.atLeast(sc) {
				values[k] = v
			}
		}
	}
	return values
}

func isSupportsAtRule(s string) bool {
	return len(s) > 8 && strings.EqualFold(s[:8], "supports") && cssSpace(rune(s[8]))
}
