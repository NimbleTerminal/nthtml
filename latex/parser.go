package latex

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type limitMode uint8

const (
	limitsAuto limitMode = iota
	limitsAlways
	limitsNever
)

type mathStyleOverride uint8

const (
	styleInherit      mathStyleOverride = iota
	styleDisplay                        // \displaystyle: displaystyle="true" scriptlevel="0"
	styleText                           // \textstyle: displaystyle="false" scriptlevel="0"
	styleScript                         // \scriptstyle: displaystyle="false" scriptlevel="1"
	styleScriptScript                   // \scriptscriptstyle: displaystyle="false" scriptlevel="2"
)

type nodeKind uint8

const (
	kindRow nodeKind = iota
	kindToken
	kindSpace
	kindFrac
	kindSqrt
	kindScript
	kindAccent
	kindUnderOver
	kindFenced
	kindStyle
	kindFont
	kindPhantom
	kindMpadded
	kindBoxed
	kindColorBox
	kindTable
	kindText
	kindClassOverride
	kindRule
)

type textFont uint8

const (
	textRoman textFont = iota
	textBold
	textItalic
	textSans
	textMono
)

type mathNode struct {
	kind  nodeKind
	class atomClass

	// kindToken
	tag           symTag
	text          string
	upright       bool
	largeop       bool
	movablelimits bool
	hasMovable    bool
	stretchy      bool
	hasStretchy   bool
	symmetric     bool
	hasSymmetric  bool
	minSize       string
	maxSize       string
	form          string
	lspace        string
	rspace        string

	isAutoDots bool

	// kindRow / children
	children []*mathNode

	// kindFrac
	num, denom    *mathNode
	zeroBar       bool
	lineThickness string
	openDelim     string
	closeDelim    string
	fracDispStyle int8 // 0 inherit, 1 display (\dfrac), -1 compact (\tfrac), 2 \cfrac, -2 script, -3 scriptscript

	// kindSqrt
	radicand *mathNode
	degree   *mathNode

	// kindScript / kindUnderOver
	base      *mathNode
	sub, sup  *mathNode
	limits    limitMode
	isOverBr  bool
	isUnderBr bool

	// kindAccent
	accent accentSpec

	// kindFenced (\left ... \middle ... \right)
	fencedOpen  string
	fencedClose string
	fencedParts []*fencedSegment // len >= 1; middle delimiters between segments

	// kindStyle
	mathStyle mathStyleOverride
	color     string
	bgColor   string
	padding   string

	// kindFont
	variant mathVariant

	// kindPhantom / kindMpadded / kindRule
	phantomMode uint8 // 0 full, 1 hphantom (zero height/depth), 2 vphantom (zero width), 3 smash
	width       string
	height      string
	depth       string
	voffset     string

	// kindText (\text, \textbf, ...)
	textStyle textFont
	textRuns  []textRun

	// kindTable
	tableEnv     string
	tableRows    [][]*tableCell
	colAligns    []string // "left", "center", "right"
	colLeftBars  [][]bool // vertical bars before col j (len = maxCols + 1)
	rowTopBars   []bool   // \hline before row i (len = numRows + 1)
	tightSpacing bool     // smallmatrix / substack
	alignedPairs bool     // aligned / align / split alternating r-l pairs
}

type fencedSegment struct {
	items       []*mathNode
	middleAfter string // non-empty if followed by \middle<delim>
}

type tableCell struct {
	content  *mathNode
	colSpan  int
	align    string // optional override from \multicolumn
	leftBar  int
	rightBar int
}

type textRun struct {
	isMath bool
	text   string
	math   *mathNode
}

type stopCond uint8

const (
	stopEOF stopCond = iota
	stopRBrace
	stopRight    // \right
	stopEndEnv   // \end{...} or & or \\
	stopSubstack // EOF or \\ (inside \substack{...})
)

type infixKind uint8

const (
	infixNone infixKind = iota
	infixOver
	infixAtop
	infixChoose
	infixBrace
	infixBrack
)

type parser struct {
	lx      *lexer
	peekTok token
	hasPeek bool
	nodes   int
	depth   int
	cells   int
	lim     Limits
}

func newParser(src string, lim Limits) *parser {
	return &parser{
		lx:  newLexer(src, lim),
		lim: lim,
	}
}

func (p *parser) allocNode(k nodeKind, cls atomClass) (*mathNode, error) {
	p.nodes++
	if p.nodes > p.lim.Nodes {
		return nil, fmt.Errorf("%w: more than %d AST nodes", ErrLimit, p.lim.Nodes)
	}
	return &mathNode{kind: k, class: cls}, nil
}

func (p *parser) enter() error {
	p.depth++
	if p.depth > p.lim.Depth {
		return fmt.Errorf("%w: nesting depth exceeds %d", ErrLimit, p.lim.Depth)
	}
	return nil
}

func (p *parser) leave() {
	p.depth--
}

func (p *parser) peek() (token, error) {
	if !p.hasPeek {
		tok, err := p.lx.next()
		if err != nil {
			return token{}, err
		}
		p.peekTok = tok
		p.hasPeek = true
	}
	return p.peekTok, nil
}

func (p *parser) next() (token, error) {
	if p.hasPeek {
		p.hasPeek = false
		return p.peekTok, nil
	}
	return p.lx.next()
}

func (p *parser) parseRoot() (*mathNode, error) {
	n, _, err := p.parseList(stopEOF)
	if err != nil {
		return nil, err
	}
	return n, nil
}

// parseList parses a sequence of math items until stop condition is met,
// handling group-scoped declarations (\displaystyle, \bf, \color{...}) and
// TeX infix fraction primitives (\over, \atop, \choose, \brace, \brack).
func (p *parser) parseList(stop stopCond) (*mathNode, string, error) {
	if err := p.enter(); err != nil {
		return nil, "", err
	}
	defer p.leave()

	var beforeItems []*mathNode
	var afterItems []*mathNode
	infix := infixNone
	curList := &beforeItems
	var endReason string

	// Stack of group-scoped style/font wrappers opened by declarations like \displaystyle or \bf
	type declWrap struct {
		isFont    bool
		variant   mathVariant
		mathStyle mathStyleOverride
		color     string
		startIdx  int
		inAfter   bool
	}
	var decls []declWrap

	applyDecls := func(items []*mathNode, inAfter bool) ([]*mathNode, error) {
		for i := len(decls) - 1; i >= 0; i-- {
			d := decls[i]
			if d.inAfter != inAfter || d.startIdx > len(items) {
				continue
			}
			tail := append([]*mathNode(nil), items[d.startIdx:]...)
			var wrap *mathNode
			var err error
			if d.isFont {
				wrap, err = p.allocNode(kindFont, atomOrd)
				if err != nil {
					return nil, err
				}
				wrap.variant = d.variant
				wrap.children = tail
			} else {
				wrap, err = p.allocNode(kindStyle, atomOrd)
				if err != nil {
					return nil, err
				}
				wrap.mathStyle = d.mathStyle
				wrap.color = d.color
				wrap.children = tail
			}
			items = append(items[:d.startIdx], wrap)
		}
		return items, nil
	}

	var fencedSegs []*fencedSegment

	for {
		tok, err := p.peek()
		if err != nil {
			return nil, "", err
		}
		if tok.kind == tokEOF {
			if stop != stopEOF && stop != stopSubstack {
				switch stop {
				case stopRBrace:
					return nil, "", syntaxErrorf(tok.offset, "unclosed '{'")
				case stopRight:
					return nil, "", syntaxErrorf(tok.offset, `missing \right`)
				case stopEndEnv:
					return nil, "", syntaxErrorf(tok.offset, `missing \end`)
				}
			}
			break
		}
		if tok.kind == tokRBrace {
			if stop == stopRBrace {
				_, _ = p.next()
				break
			}
			return nil, "", syntaxErrorf(tok.offset, "unexpected '}'")
		}
		if tok.kind == tokAmp {
			if stop == stopEndEnv {
				_, _ = p.next()
				endReason = "&"
				break
			}
			return nil, "", syntaxErrorf(tok.offset, "misplaced alignment tab '&'")
		}
		if tok.kind == tokControl {
			switch tok.val {
			case `\`:
				if stop == stopEndEnv || stop == stopSubstack {
					_, _ = p.next()
					// Optional \\[len] row spacing argument: skip if present
					if err := p.skipOptionalBracketLen(); err != nil {
						return nil, "", err
					}
					endReason = `\\`
					break
				}
				// Outside environments, \\ can act as newline spacer or error; treat as space
			case "cr":
				if stop == stopEndEnv || stop == stopSubstack {
					_, _ = p.next()
					endReason = `\\`
					break
				}
			case "end":
				if stop == stopEndEnv {
					endReason = "end"
					break
				}
				return nil, "", syntaxErrorf(tok.offset, `unexpected \end`)
			case "right":
				if stop == stopRight {
					_, _ = p.next()
					delim, err := p.parseDelimiter(tok.offset)
					if err != nil {
						return nil, "", err
					}
					endReason = delim
					break
				}
				return nil, "", syntaxErrorf(tok.offset, `unexpected \right`)
			case "middle":
				if stop != stopRight {
					return nil, "", syntaxErrorf(tok.offset, `\middle must be inside \left...\right`)
				}
				_, _ = p.next()
				delim, err := p.parseDelimiter(tok.offset)
				if err != nil {
					return nil, "", err
				}
				if infix != infixNone {
					return nil, "", syntaxErrorf(tok.offset, `cannot mix \middle and infix \over in same group`)
				}
				beforeItems, err = applyDecls(beforeItems, false)
				if err != nil {
					return nil, "", err
				}
				decls = nil
				fencedSegs = append(fencedSegs, &fencedSegment{
					items:       beforeItems,
					middleAfter: delim,
				})
				beforeItems = nil
				curList = &beforeItems
				continue
			case "over", "atop", "choose", "brace", "brack":
				_, _ = p.next()
				if infix != infixNone {
					return nil, "", syntaxErrorf(tok.offset, "ambiguous infix fraction in group")
				}
				switch tok.val {
				case "over":
					infix = infixOver
				case "atop":
					infix = infixAtop
				case "choose":
					infix = infixChoose
				case "brace":
					infix = infixBrace
				case "brack":
					infix = infixBrack
				}
				curList = &afterItems
				continue
			case "displaystyle", "textstyle", "scriptstyle", "scriptscriptstyle":
				_, _ = p.next()
				var ms mathStyleOverride
				switch tok.val {
				case "displaystyle":
					ms = styleDisplay
				case "textstyle":
					ms = styleText
				case "scriptstyle":
					ms = styleScript
				case "scriptscriptstyle":
					ms = styleScriptScript
				}
				decls = append(decls, declWrap{
					mathStyle: ms,
					startIdx:  len(*curList),
					inAfter:   infix != infixNone,
				})
				continue
			case "rm", "bf", "it", "sf", "tt", "cal", "Bbb", "frak":
				_, _ = p.next()
				var mv mathVariant
				switch tok.val {
				case "rm":
					mv = variantNormal
				case "bf":
					mv = variantBold
				case "it":
					mv = variantItalic
				case "sf":
					mv = variantSansSerif
				case "tt":
					mv = variantMonospace
				case "cal":
					mv = variantScript
				case "Bbb":
					mv = variantDoubleStruck
				case "frak":
					mv = variantFraktur
				}
				decls = append(decls, declWrap{
					isFont:   true,
					variant:  mv,
					startIdx: len(*curList),
					inAfter:  infix != infixNone,
				})
				continue
			case "color":
				_, _ = p.next()
				col, err := p.readColorArg(tok.offset)
				if err != nil {
					return nil, "", err
				}
				// Check if followed by an explicit braced group {\color{red}{x}} vs declaration {\color{red} x + y}:
				// In LaTeX \color{red} is always a declaration for the rest of the current group!
				decls = append(decls, declWrap{
					color:    col,
					startIdx: len(*curList),
					inAfter:  infix != infixNone,
				})
				continue
			}
			if endReason != "" {
				break
			}
		}

		item, err := p.parseScriptedAtom()
		if err != nil {
			return nil, "", err
		}
		if item != nil {
			*curList = append(*curList, item)
		}
	}

	var err error
	beforeItems, err = applyDecls(beforeItems, false)
	if err != nil {
		return nil, "", err
	}
	if infix != infixNone {
		afterItems, err = applyDecls(afterItems, true)
		if err != nil {
			return nil, "", err
		}
		numRow, err := p.wrapRow(beforeItems)
		if err != nil {
			return nil, "", err
		}
		denRow, err := p.wrapRow(afterItems)
		if err != nil {
			return nil, "", err
		}
		fn, err := p.allocNode(kindFrac, atomInner)
		if err != nil {
			return nil, "", err
		}
		fn.num = numRow
		fn.denom = denRow
		switch infix {
		case infixAtop:
			fn.zeroBar = true
		case infixChoose:
			fn.zeroBar = true
			fn.openDelim = "("
			fn.closeDelim = ")"
		case infixBrace:
			fn.zeroBar = true
			fn.openDelim = "{"
			fn.closeDelim = "}"
		case infixBrack:
			fn.zeroBar = true
			fn.openDelim = "["
			fn.closeDelim = "]"
		}
		return fn, endReason, nil
	}

	if len(fencedSegs) > 0 {
		fencedSegs = append(fencedSegs, &fencedSegment{items: beforeItems})
		holder, err := p.allocNode(kindFenced, atomInner)
		if err != nil {
			return nil, "", err
		}
		holder.fencedParts = fencedSegs
		return holder, endReason, nil
	}

	row, err := p.wrapRow(beforeItems)
	if err != nil {
		return nil, "", err
	}
	return row, endReason, nil
}

func (p *parser) wrapRow(items []*mathNode) (*mathNode, error) {
	if len(items) == 1 {
		return items[0], nil
	}
	r, err := p.allocNode(kindRow, atomOrd)
	if err != nil {
		return nil, err
	}
	r.children = items
	return r, nil
}

func (p *parser) parseScriptedAtom() (*mathNode, error) {
	if err := p.enter(); err != nil {
		return nil, err
	}
	defer p.leave()

	var base *mathNode
	pk, err := p.peek()
	if err != nil {
		return nil, err
	}
	if pk.kind == tokSub || pk.kind == tokSup || pk.kind == tokPrime {
		// Implicit empty base (e.g. {}_1^2 or bare ^2 at start)
		base, err = p.allocNode(kindRow, atomOrd)
		if err != nil {
			return nil, err
		}
	} else {
		base, err = p.parseAtom()
		if err != nil {
			return nil, err
		}
		if base == nil {
			return nil, nil
		}
	}

	var sub, sup *mathNode
	var primes int
	hasExplicitSup := false
	limMode := limitsAuto

	for {
		tok, err := p.peek()
		if err != nil {
			return nil, err
		}
		if tok.kind == tokControl && (tok.val == "limits" || tok.val == "nolimits") {
			if base.class != atomOp && !base.isOverBr && !base.isUnderBr {
				return nil, syntaxErrorf(tok.offset, `\%s is only allowed after an operator`, tok.val)
			}
			_, _ = p.next()
			if tok.val == "limits" {
				limMode = limitsAlways
			} else {
				limMode = limitsNever
			}
			continue
		}
		if tok.kind == tokPrime {
			if hasExplicitSup {
				return nil, syntaxErrorf(tok.offset, "double superscript")
			}
			for {
				pt, err := p.peek()
				if err != nil {
					return nil, err
				}
				if pt.kind != tokPrime {
					break
				}
				_, _ = p.next()
				primes++
			}
			continue
		}
		if tok.kind == tokSub {
			if sub != nil {
				return nil, syntaxErrorf(tok.offset, "double subscript")
			}
			_, _ = p.next()
			sub, err = p.parseRequiredArg(tok.offset)
			if err != nil {
				return nil, err
			}
			continue
		}
		if tok.kind == tokSup {
			if hasExplicitSup || primes > 0 {
				return nil, syntaxErrorf(tok.offset, "double superscript")
			}
			_, _ = p.next()
			sup, err = p.parseRequiredArg(tok.offset)
			if err != nil {
				return nil, err
			}
			hasExplicitSup = true
			continue
		}
		break
	}

	if primes > 0 {
		primeNode, err := p.makePrimeNode(primes)
		if err != nil {
			return nil, err
		}
		if sup == nil {
			sup = primeNode
		} else {
			comb, err := p.allocNode(kindRow, atomOrd)
			if err != nil {
				return nil, err
			}
			comb.children = []*mathNode{primeNode, sup}
			sup = comb
		}
	}

	if sub == nil && sup == nil {
		return base, nil
	}

	// Special case: \overbrace{...}^{k} and \underbrace{...}_{k} place scripts over/under the brace!
	if base.isOverBr && sup != nil && limMode != limitsNever {
		uo, err := p.allocNode(kindUnderOver, atomOrd)
		if err != nil {
			return nil, err
		}
		uo.base = base
		uo.sup = sup
		uo.sub = sub
		uo.limits = limitsAlways
		return uo, nil
	}
	if base.isUnderBr && sub != nil && limMode != limitsNever {
		uo, err := p.allocNode(kindUnderOver, atomOrd)
		if err != nil {
			return nil, err
		}
		uo.base = base
		uo.sub = sub
		uo.sup = sup
		uo.limits = limitsAlways
		return uo, nil
	}

	// Operator limits placement:
	useUnderOver := false
	if base.class == atomOp {
		switch limMode {
		case limitsAlways:
			useUnderOver = true
		case limitsNever:
			useUnderOver = false
		case limitsAuto:
			useUnderOver = base.movablelimits
		}
	}
	if useUnderOver {
		uo, err := p.allocNode(kindUnderOver, base.class)
		if err != nil {
			return nil, err
		}
		uo.base = base
		uo.sub = sub
		uo.sup = sup
		uo.limits = limMode
		return uo, nil
	}

	sc, err := p.allocNode(kindScript, base.class)
	if err != nil {
		return nil, err
	}
	sc.base = base
	sc.sub = sub
	sc.sup = sup
	return sc, nil
}

func (p *parser) makePrimeNode(count int) (*mathNode, error) {
	var glyph string
	switch count {
	case 1:
		glyph = "′"
	case 2:
		glyph = "″"
	case 3:
		glyph = "‴"
	case 4:
		glyph = "⁗"
	default:
		glyph = strings.Repeat("′", count)
	}
	n, err := p.allocNode(kindToken, atomOrd)
	if err != nil {
		return nil, err
	}
	n.tag = symMO
	n.text = glyph
	return n, nil
}

func (p *parser) parseRequiredArg(cmdOffset int) (*mathNode, error) {
	tok, err := p.peek()
	if err != nil {
		return nil, err
	}
	if tok.kind == tokEOF || tok.kind == tokRBrace || tok.kind == tokAmp {
		return nil, syntaxErrorf(cmdOffset, "missing required argument")
	}
	if tok.kind == tokLBrace {
		_, _ = p.next()
		n, _, err := p.parseList(stopRBrace)
		return n, err
	}
	// Single unbraced token/atom (note: in TeX, \frac12 or x^2 takes a single atom, NOT a scripted atom)
	if tok.kind == tokSub || tok.kind == tokSup {
		return nil, syntaxErrorf(tok.offset, "unexpected '%s' as unbraced argument", tok.val)
	}
	// Single digit in \frac12 should NOT coalesce "12" into one number!
	if tok.kind == tokChar && tok.r >= '0' && tok.r <= '9' {
		_, _ = p.next()
		n, err := p.allocNode(kindToken, atomOrd)
		if err != nil {
			return nil, err
		}
		n.tag = symMN
		n.text = tok.val
		return n, nil
	}
	return p.parseAtom()
}

func (p *parser) parseOptionalBracketMath() (*mathNode, bool, error) {
	tok, err := p.peek()
	if err != nil {
		return nil, false, err
	}
	if tok.kind != tokChar || tok.r != '[' {
		return nil, false, nil
	}
	_, _ = p.next()
	if err := p.enter(); err != nil {
		return nil, false, err
	}
	defer p.leave()

	var items []*mathNode
	braceDepth := 0
	for {
		t, err := p.peek()
		if err != nil {
			return nil, false, err
		}
		if t.kind == tokEOF {
			return nil, false, syntaxErrorf(tok.offset, "unclosed '[' optional argument")
		}
		if braceDepth == 0 && t.kind == tokChar && t.r == ']' {
			_, _ = p.next()
			break
		}
		if t.kind == tokLBrace {
			braceDepth++
		}
		it, err := p.parseScriptedAtom()
		if err != nil {
			return nil, false, err
		}
		if t.kind == tokLBrace {
			braceDepth--
		}
		if it != nil {
			items = append(items, it)
		}
	}
	n, err := p.wrapRow(items)
	if err != nil {
		return nil, false, err
	}
	return n, true, nil
}

func (p *parser) parseAtom() (*mathNode, error) {
	tok, err := p.next()
	if err != nil {
		return nil, err
	}
	switch tok.kind {
	case tokEOF:
		return nil, nil
	case tokLBrace:
		n, _, err := p.parseList(stopRBrace)
		if err != nil {
			return nil, err
		}
		// Braced subformula has class Ord in TeX (except when it wraps a single Op/Inner etc. —
		// in TeX {...} actually makes ANY subformula Ord, e.g. {+} has zero spacing!)
		if n.kind != kindFrac {
			n.class = atomOrd
		}
		return n, nil
	case tokTilde:
		sp, err := p.allocNode(kindSpace, atomSpace)
		if err != nil {
			return nil, err
		}
		sp.width = "0.25em"
		return sp, nil
	case tokChar:
		return p.parseCharAtom(tok)
	case tokControl:
		return p.parseControlAtom(tok)
	default:
		return nil, syntaxErrorf(tok.offset, "unexpected token %q", tok.val)
	}
}

func (p *parser) parseCharAtom(tok token) (*mathNode, error) {
	r := tok.r
	// Coalesce contiguous digits and decimal point (e.g. 3.14, 42) in free math lists
	if r >= '0' && r <= '9' {
		var sb strings.Builder
		sb.WriteRune(r)
		seenDot := false
		prevSpace := tok.spaceAfter
		for !prevSpace {
			pk, err := p.peek()
			if err != nil {
				return nil, err
			}
			if pk.kind == tokChar && pk.r >= '0' && pk.r <= '9' {
				_, _ = p.next()
				sb.WriteRune(pk.r)
				prevSpace = pk.spaceAfter
				continue
			}
			if !seenDot && pk.kind == tokChar && pk.r == '.' && !pk.spaceAfter {
				// Look one byte ahead in lexer to ensure '.' is followed immediately by an ASCII digit
				if p.lx.pos < len(p.lx.src) && p.lx.src[p.lx.pos] >= '0' && p.lx.src[p.lx.pos] <= '9' {
					_, _ = p.next()
					sb.WriteByte('.')
					seenDot = true
					prevSpace = false
					continue
				}
			}
			break
		}
		n, err := p.allocNode(kindToken, atomOrd)
		if err != nil {
			return nil, err
		}
		n.tag = symMN
		n.text = sb.String()
		return n, nil
	}

	if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
		n, err := p.allocNode(kindToken, atomOrd)
		if err != nil {
			return nil, err
		}
		n.tag = symMI
		n.text = string(r)
		return n, nil
	}

	n, err := p.allocNode(kindToken, atomOrd)
	if err != nil {
		return nil, err
	}
	switch r {
	case '+':
		n.tag, n.class, n.text = symMO, atomBin, "+"
	case '-':
		n.tag, n.class, n.text = symMO, atomBin, "−"
	case '*':
		n.tag, n.class, n.text = symMO, atomBin, "∗"
	case '=', '<', '>':
		n.tag, n.class, n.text = symMO, atomRel, string(r)
	case ':':
		n.tag, n.class, n.text = symMO, atomRel, ":"
	case '(', '[':
		n.tag, n.class, n.text = symMO, atomOpen, string(r)
		n.hasStretchy, n.stretchy = true, false
	case ')', ']':
		n.tag, n.class, n.text = symMO, atomClose, string(r)
		n.hasStretchy, n.stretchy = true, false
	case ',', ';':
		n.tag, n.class, n.text = symMO, atomPunct, string(r)
	case '!', '?':
		n.tag, n.class, n.text = symMO, atomClose, string(r)
	case '/':
		n.tag, n.class, n.text = symMO, atomOrd, "/"
		n.hasStretchy, n.stretchy = true, false
	case '|':
		n.tag, n.class, n.text = symMO, atomOrd, "|"
		n.hasStretchy, n.stretchy = true, false
		n.lspace, n.rspace = "0em", "0em"
	case '.':
		n.tag, n.class, n.text = symMO, atomOrd, "."
	default:
		if unicode.IsLetter(r) {
			n.tag, n.class, n.text = symMI, atomOrd, string(r)
		} else if unicode.IsDigit(r) {
			n.tag, n.class, n.text = symMN, atomOrd, string(r)
		} else {
			n.tag, n.class, n.text = symMO, atomOrd, string(r)
		}
	}
	return n, nil
}

func (p *parser) parseControlAtom(tok token) (*mathNode, error) {
	name := tok.val

	// 1. Spacing commands
	switch name {
	case ",", "thinspace":
		return p.makeSpace("0.1667em")
	case ":", ">", "medspace":
		return p.makeSpace("0.2222em")
	case ";", "thickspace":
		return p.makeSpace("0.2778em")
	case "!", "negthinspace", "negmedspace", "negthickspace":
		w := "-0.1667em"
		if name == "negmedspace" {
			w = "-0.2222em"
		} else if name == "negthickspace" {
			w = "-0.2778em"
		}
		return p.makeSpace(w)
	case " ":
		return p.makeSpace("0.25em")
	case "enspace":
		return p.makeSpace("0.5em")
	case "quad":
		return p.makeSpace("1em")
	case "qquad":
		return p.makeSpace("2em")
	case `\`:
		return p.makeSpace("0.25em")
	case "hspace", "hspace*":
		dim, err := p.readDimBraced(tok.offset)
		if err != nil {
			return nil, err
		}
		return p.makeSpace(dim)
	case "kern", "mkern":
		dim, err := p.readBareOrBracedDim(tok.offset, name == "mkern")
		if err != nil {
			return nil, err
		}
		return p.makeSpace(dim)
	}

	// 2. Fractions and binomials
	switch name {
	case "frac", "dfrac", "tfrac", "cfrac", "binom", "dbinom", "tbinom":
		// \cfrac supports optional [l] / [r] / [c] alignment
		if name == "cfrac" {
			_, _, err := p.parseOptionalBracketMath()
			if err != nil {
				return nil, err
			}
		}
		num, err := p.parseRequiredArg(tok.offset)
		if err != nil {
			return nil, err
		}
		den, err := p.parseRequiredArg(tok.offset)
		if err != nil {
			return nil, err
		}
		fn, err := p.allocNode(kindFrac, atomInner)
		if err != nil {
			return nil, err
		}
		fn.num = num
		fn.denom = den
		switch name {
		case "dfrac":
			fn.fracDispStyle = 1
		case "tfrac":
			fn.fracDispStyle = -1
		case "cfrac":
			fn.fracDispStyle = 2
		case "binom":
			fn.zeroBar = true
			fn.openDelim, fn.closeDelim = "(", ")"
		case "dbinom":
			fn.zeroBar = true
			fn.openDelim, fn.closeDelim = "(", ")"
			fn.fracDispStyle = 1
		case "tbinom":
			fn.zeroBar = true
			fn.openDelim, fn.closeDelim = "(", ")"
			fn.fracDispStyle = -1
		}
		return fn, nil
	case "genfrac":
		openD, err := p.readGenfracDelim(tok.offset)
		if err != nil {
			return nil, err
		}
		closeD, err := p.readGenfracDelim(tok.offset)
		if err != nil {
			return nil, err
		}
		thickRaw, err := p.readRawBraced(tok.offset)
		if err != nil {
			return nil, err
		}
		var lt string
		if strings.TrimSpace(thickRaw) != "" {
			lt, err = convertTeXDimension(thickRaw, tok.offset, true)
			if err != nil {
				return nil, err
			}
		}
		styleRaw, err := p.readRawBraced(tok.offset)
		if err != nil {
			return nil, err
		}
		var disp int8
		switch strings.TrimSpace(styleRaw) {
		case "":
			disp = 0
		case "0":
			disp = 1
		case "1":
			disp = -1
		case "2":
			disp = -2
		case "3":
			disp = -3
		default:
			return nil, syntaxErrorf(tok.offset, `invalid \genfrac style %q`, styleRaw)
		}
		num, err := p.parseRequiredArg(tok.offset)
		if err != nil {
			return nil, err
		}
		den, err := p.parseRequiredArg(tok.offset)
		if err != nil {
			return nil, err
		}
		fn, err := p.allocNode(kindFrac, atomInner)
		if err != nil {
			return nil, err
		}
		fn.num, fn.denom = num, den
		fn.openDelim, fn.closeDelim = openD, closeD
		fn.lineThickness = lt
		fn.fracDispStyle = disp
		return fn, nil
	}

	// 3. Radicals (\sqrt[n]{x})
	if name == "sqrt" {
		deg, hasDeg, err := p.parseOptionalBracketMath()
		if err != nil {
			return nil, err
		}
		rad, err := p.parseRequiredArg(tok.offset)
		if err != nil {
			return nil, err
		}
		sn, err := p.allocNode(kindSqrt, atomOrd)
		if err != nil {
			return nil, err
		}
		sn.radicand = rad
		if hasDeg {
			sn.degree = deg
		}
		return sn, nil
	}

	// 4. Stretchy delimiters (\left ... \middle ... \right)
	if name == "left" {
		openD, err := p.parseDelimiter(tok.offset)
		if err != nil {
			return nil, err
		}
		inner, closeD, err := p.parseList(stopRight)
		if err != nil {
			return nil, err
		}
		if inner.kind == kindFenced && len(inner.fencedParts) > 0 {
			inner.fencedOpen = openD
			inner.fencedClose = closeD
			return inner, nil
		}
		fn, err := p.allocNode(kindFenced, atomInner)
		if err != nil {
			return nil, err
		}
		fn.fencedOpen = openD
		fn.fencedClose = closeD
		var segItems []*mathNode
		if inner.kind == kindRow {
			segItems = inner.children
		} else {
			segItems = []*mathNode{inner}
		}
		fn.fencedParts = []*fencedSegment{{items: segItems}}
		return fn, nil
	}

	// 5. Fixed-size delimiters (\big, \Bigl, \biggr, \Biggm, ...)
	if bSpec, ok := bigDelimiterCommands[name]; ok {
		d, err := p.parseDelimiter(tok.offset)
		if err != nil {
			return nil, err
		}
		if d == "" {
			return p.allocNode(kindRow, bSpec.class)
		}
		n, err := p.allocNode(kindToken, bSpec.class)
		if err != nil {
			return nil, err
		}
		n.tag = symMO
		n.text = d
		n.hasStretchy, n.stretchy = true, true
		n.hasSymmetric, n.symmetric = true, true
		n.minSize = bSpec.size
		n.maxSize = bSpec.size
		n.form = bSpec.form
		return n, nil
	}

	// 6. Accents and over/under braces/bars/arrows
	if acc, ok := accentCommands[name]; ok {
		arg, err := p.parseRequiredArg(tok.offset)
		if err != nil {
			return nil, err
		}
		if name == "overbrace" || name == "underbrace" {
			uo, err := p.allocNode(kindAccent, atomOrd)
			if err != nil {
				return nil, err
			}
			uo.base = arg
			uo.accent = acc
			uo.isOverBr = name == "overbrace"
			uo.isUnderBr = name == "underbrace"
			return uo, nil
		}
		an, err := p.allocNode(kindAccent, atomOrd)
		if err != nil {
			return nil, err
		}
		an.base = arg
		an.accent = acc
		return an, nil
	}

	// 7. \overset, \underset, \stackrel
	switch name {
	case "overset", "stackrel":
		over, err := p.parseRequiredArg(tok.offset)
		if err != nil {
			return nil, err
		}
		base, err := p.parseRequiredArg(tok.offset)
		if err != nil {
			return nil, err
		}
		cls := base.class
		if name == "stackrel" {
			cls = atomRel
		}
		uo, err := p.allocNode(kindUnderOver, cls)
		if err != nil {
			return nil, err
		}
		uo.base = base
		uo.sup = over
		uo.limits = limitsAlways
		return uo, nil
	case "underset":
		under, err := p.parseRequiredArg(tok.offset)
		if err != nil {
			return nil, err
		}
		base, err := p.parseRequiredArg(tok.offset)
		if err != nil {
			return nil, err
		}
		uo, err := p.allocNode(kindUnderOver, base.class)
		if err != nil {
			return nil, err
		}
		uo.base = base
		uo.sub = under
		uo.limits = limitsAlways
		return uo, nil
	}

	// 8. Extensible arrows (\xrightarrow[sub]{sup}, ...)
	if arrowGlyph, ok := extensibleArrows[name]; ok {
		sub, hasSub, err := p.parseOptionalBracketMath()
		if err != nil {
			return nil, err
		}
		sup, err := p.parseRequiredArg(tok.offset)
		if err != nil {
			return nil, err
		}
		arrowBase, err := p.allocNode(kindToken, atomRel)
		if err != nil {
			return nil, err
		}
		arrowBase.tag = symMO
		arrowBase.text = arrowGlyph
		arrowBase.hasStretchy, arrowBase.stretchy = true, true

		padLabel := func(lbl *mathNode) (*mathNode, error) {
			pad, err := p.allocNode(kindStyle, atomOrd)
			if err != nil {
				return nil, err
			}
			pad.padding = "0 0.4em"
			pad.children = []*mathNode{lbl}
			return pad, nil
		}

		uo, err := p.allocNode(kindUnderOver, atomRel)
		if err != nil {
			return nil, err
		}
		uo.base = arrowBase
		uo.limits = limitsAlways
		uo.sup, err = padLabel(sup)
		if err != nil {
			return nil, err
		}
		if hasSub {
			uo.sub, err = padLabel(sub)
			if err != nil {
				return nil, err
			}
		}
		return uo, nil
	}

	// 9. Math alphabet commands (\mathbb, \mathbf, \mathcal, \mathfrak, \mathrm, \mathit, \mathsf, \mathtt, \boldsymbol, \bm)
	switch name {
	case "mathrm", "mathnormal", "mathit", "mathbf", "boldsymbol", "bm", "mathbb", "mathcal", "mathscr", "mathfrak", "mathsf", "mathtt":
		arg, err := p.parseRequiredArg(tok.offset)
		if err != nil {
			return nil, err
		}
		fn, err := p.allocNode(kindFont, arg.class)
		if err != nil {
			return nil, err
		}
		switch name {
		case "mathrm":
			fn.variant = variantNormal
		case "mathnormal":
			fn.variant = variantDefault
		case "mathit":
			fn.variant = variantItalic
		case "mathbf":
			fn.variant = variantBold
		case "boldsymbol", "bm":
			fn.variant = variantBoldItalic
		case "mathbb":
			fn.variant = variantDoubleStruck
		case "mathcal", "mathscr":
			fn.variant = variantScript
		case "mathfrak":
			fn.variant = variantFraktur
		case "mathsf":
			fn.variant = variantSansSerif
		case "mathtt":
			fn.variant = variantMonospace
		}
		fn.children = []*mathNode{arg}
		return fn, nil
	}

	// 10. Text-mode commands (\text, \textbf, \textit, \textrm, \textsf, \texttt, \mbox, \hbox)
	switch name {
	case "text", "textrm", "textnormal", "textbf", "textit", "textsf", "texttt", "mbox", "hbox":
		var tf textFont
		switch name {
		case "textbf":
			tf = textBold
		case "textit":
			tf = textItalic
		case "textsf":
			tf = textSans
		case "texttt":
			tf = textMono
		default:
			tf = textRoman
		}
		return p.parseTextCommand(tok.offset, tf)
	}

	// 11. \operatorname and \operatorname*
	if name == "operatorname" || name == "operatorname*" {
		arg, err := p.parseOperatorName(tok.offset, name == "operatorname*")
		if err != nil {
			return nil, err
		}
		return arg, nil
	}

	// 12. \not negation prefix
	if name == "not" {
		target, err := p.parseAtom()
		if err != nil {
			return nil, err
		}
		if target == nil {
			return nil, syntaxErrorf(tok.offset, `missing symbol after \not`)
		}
		if target.kind == kindToken {
			if neg, ok := negatedSymbolMap[target.text]; ok {
				target.text = neg
				target.tag = symMO
				target.class = atomRel
				target.hasStretchy = false
				return target, nil
			}
		}
		// Fallback for unrecognized symbol after \not: preprend ̸ or \not glyph
		n, err := p.allocNode(kindToken, atomRel)
		if err != nil {
			return nil, err
		}
		n.tag = symMO
		if target.kind == kindToken {
			n.text = "¬" + target.text
		} else {
			n.text = "¬"
		}
		return n, nil
	}

	// 13. Phantoms, smash, mathstrut, boxed, colorbox, textcolor, rule
	switch name {
	case "phantom", "hphantom", "vphantom", "smash":
		if name == "smash" {
			_, _, err := p.parseOptionalBracketMath()
			if err != nil {
				return nil, err
			}
		}
		arg, err := p.parseRequiredArg(tok.offset)
		if err != nil {
			return nil, err
		}
		pn, err := p.allocNode(kindPhantom, arg.class)
		if err != nil {
			return nil, err
		}
		switch name {
		case "hphantom":
			pn.phantomMode = 1
		case "vphantom":
			pn.phantomMode = 2
		case "smash":
			pn.phantomMode = 3
		}
		pn.children = []*mathNode{arg}
		return pn, nil
	case "mathstrut":
		par, err := p.allocNode(kindToken, atomOrd)
		if err != nil {
			return nil, err
		}
		par.tag = symMO
		par.text = "("
		par.hasStretchy, par.stretchy = true, false
		pn, err := p.allocNode(kindPhantom, atomOrd)
		if err != nil {
			return nil, err
		}
		pn.phantomMode = 2 // vphantom
		pn.children = []*mathNode{par}
		return pn, nil
	case "boxed":
		arg, err := p.parseRequiredArg(tok.offset)
		if err != nil {
			return nil, err
		}
		bn, err := p.allocNode(kindBoxed, atomOrd)
		if err != nil {
			return nil, err
		}
		bn.children = []*mathNode{arg}
		return bn, nil
	case "textcolor":
		col, err := p.readColorArg(tok.offset)
		if err != nil {
			return nil, err
		}
		arg, err := p.parseRequiredArg(tok.offset)
		if err != nil {
			return nil, err
		}
		sn, err := p.allocNode(kindStyle, arg.class)
		if err != nil {
			return nil, err
		}
		sn.color = col
		sn.children = []*mathNode{arg}
		return sn, nil
	case "colorbox":
		col, err := p.readColorArg(tok.offset)
		if err != nil {
			return nil, err
		}
		arg, err := p.parseTextCommand(tok.offset, textRoman)
		if err != nil {
			return nil, err
		}
		cb, err := p.allocNode(kindColorBox, atomOrd)
		if err != nil {
			return nil, err
		}
		cb.bgColor = col
		cb.children = []*mathNode{arg}
		return cb, nil
	case "rule":
		_ = p.skipOptionalBracketLen()
		w, err := p.readDimBraced(tok.offset)
		if err != nil {
			return nil, err
		}
		h, err := p.readDimBraced(tok.offset)
		if err != nil {
			return nil, err
		}
		rn, err := p.allocNode(kindRule, atomOrd)
		if err != nil {
			return nil, err
		}
		rn.width = w
		rn.height = h
		return rn, nil
	}

	// 14. Modular arithmetic (\pmod, \pod, \mod)
	switch name {
	case "pmod", "pod", "mod":
		arg, err := p.parseRequiredArg(tok.offset)
		if err != nil {
			return nil, err
		}
		return p.buildModNode(name, arg)
	}

	// 15. Atom class wrappers (\mathord, \mathop, \mathbin, \mathrel, \mathopen, \mathclose, \mathpunct, \mathinner)
	switch name {
	case "mathord", "mathop", "mathbin", "mathrel", "mathopen", "mathclose", "mathpunct", "mathinner":
		arg, err := p.parseRequiredArg(tok.offset)
		if err != nil {
			return nil, err
		}
		var cls atomClass
		switch name {
		case "mathord":
			cls = atomOrd
		case "mathop":
			cls = atomOp
		case "mathbin":
			cls = atomBin
		case "mathrel":
			cls = atomRel
		case "mathopen":
			cls = atomOpen
		case "mathclose":
			cls = atomClose
		case "mathpunct":
			cls = atomPunct
		case "mathinner":
			cls = atomInner
		}
		cn, err := p.allocNode(kindClassOverride, cls)
		if err != nil {
			return nil, err
		}
		cn.children = []*mathNode{arg}
		return cn, nil
	}

	// 16. \substack{a \\ b}
	if name == "substack" {
		return p.parseSubstack(tok.offset)
	}

	// 17. Environments (\begin{...} ... \end{...})
	if name == "begin" {
		return p.parseEnvironment(tok.offset)
	}

	// 18. Symbol table lookup
	if spec, ok := controlSymbols[name]; ok {
		n, err := p.allocNode(kindToken, spec.class)
		if err != nil {
			return nil, err
		}
		n.tag = spec.tag
		n.text = spec.text
		n.upright = spec.upright
		n.largeop = spec.largeop
		n.movablelimits = spec.movablelimits
		if spec.movablelimits {
			n.hasMovable = true
		}
		if spec.nonStretchy {
			n.hasStretchy, n.stretchy = true, false
		}
		if spec.zeroSpace {
			n.lspace, n.rspace = "0em", "0em"
		}
		if name == "dots" {
			n.isAutoDots = true
		}
		return n, nil
	}

	return nil, syntaxErrorf(tok.offset, `unknown command \%s`, name)
}

func (p *parser) makeSpace(w string) (*mathNode, error) {
	sp, err := p.allocNode(kindSpace, atomSpace)
	if err != nil {
		return nil, err
	}
	sp.width = w
	return sp, nil
}

func (p *parser) buildModNode(kind string, arg *mathNode) (*mathNode, error) {
	row, err := p.allocNode(kindRow, atomInner)
	if err != nil {
		return nil, err
	}
	sp1, err := p.makeSpace("1em")
	if err != nil {
		return nil, err
	}
	row.children = append(row.children, sp1)
	if kind == "pmod" || kind == "pod" {
		lp, err := p.allocNode(kindToken, atomOpen)
		if err != nil {
			return nil, err
		}
		lp.tag, lp.text, lp.hasStretchy, lp.stretchy = symMO, "(", true, false
		row.children = append(row.children, lp)
	}
	if kind == "pmod" || kind == "mod" {
		m, err := p.allocNode(kindToken, atomOrd)
		if err != nil {
			return nil, err
		}
		m.tag, m.text, m.upright = symMI, "mod", true
		sp2, err := p.makeSpace("0.3333em")
		if err != nil {
			return nil, err
		}
		row.children = append(row.children, m, sp2)
	}
	row.children = append(row.children, arg)
	if kind == "pmod" || kind == "pod" {
		rp, err := p.allocNode(kindToken, atomClose)
		if err != nil {
			return nil, err
		}
		rp.tag, rp.text, rp.hasStretchy, rp.stretchy = symMO, ")", true, false
		row.children = append(row.children, rp)
	}
	return row, nil
}

func (p *parser) readGenfracDelim(cmdOffset int) (string, error) {
	pk, err := p.peek()
	if err != nil {
		return "", err
	}
	if pk.kind == tokLBrace {
		raw, err := p.readRawBraced(cmdOffset)
		if err != nil {
			return "", err
		}
		s := strings.TrimSpace(raw)
		if s == "" {
			return "", nil
		}
		sub := newParser(s, p.lim)
		return sub.parseDelimiter(cmdOffset)
	}
	return p.parseDelimiter(cmdOffset)
}

func (p *parser) parseDelimiter(cmdOffset int) (string, error) {
	tok, err := p.next()
	if err != nil {
		return "", err
	}
	if tok.kind == tokEOF {
		return "", syntaxErrorf(cmdOffset, "missing delimiter")
	}
	if tok.kind == tokChar {
		if d, ok := delimiterTable[tok.val]; ok {
			return d, nil
		}
		return "", syntaxErrorf(tok.offset, "invalid delimiter %q", tok.val)
	}
	if tok.kind == tokControl {
		key := tok.val
		if key == "|" {
			key = "|_ctrl"
		}
		if d, ok := delimiterTable[key]; ok {
			return d, nil
		}
		return "", syntaxErrorf(tok.offset, `invalid delimiter \%s`, tok.val)
	}
	return "", syntaxErrorf(tok.offset, "invalid delimiter %q", tok.val)
}

func (p *parser) parseOperatorName(cmdOffset int, movable bool) (*mathNode, error) {
	raw, err := p.readRawBraced(cmdOffset)
	if err != nil {
		return nil, err
	}
	// Parse simple operator name text (collapsing spaces, converting '-' to '-', etc.)
	subP := newParser(raw, p.lim)
	subP.nodes = p.nodes
	subP.depth = p.depth
	inner, err := subP.parseRoot()
	p.nodes = subP.nodes
	if err != nil {
		return nil, err
	}
	// If simple letters/hyphens/spaces, emit a single clean <mo> or <mi>
	var simple strings.Builder
	isSimple := extractSimpleOpText(inner, &simple)
	if isSimple && simple.Len() > 0 {
		n, err := p.allocNode(kindToken, atomOp)
		if err != nil {
			return nil, err
		}
		if movable {
			n.tag = symMO
			n.text = simple.String()
			n.movablelimits = true
			n.hasMovable = true
		} else {
			n.tag = symMI
			n.text = simple.String()
			n.upright = true
		}
		return n, nil
	}
	fn, err := p.allocNode(kindFont, atomOp)
	if err != nil {
		return nil, err
	}
	fn.variant = variantNormal
	fn.movablelimits = movable
	fn.children = []*mathNode{inner}
	return fn, nil
}

func extractSimpleOpText(n *mathNode, sb *strings.Builder) bool {
	if n == nil {
		return true
	}
	switch n.kind {
	case kindRow:
		for _, ch := range n.children {
			if !extractSimpleOpText(ch, sb) {
				return false
			}
		}
		return true
	case kindToken:
		if n.tag == symMI || n.tag == symMN {
			sb.WriteString(n.text)
			return true
		}
		if n.text == "−" || n.text == "-" {
			sb.WriteByte('-')
			return true
		}
		if n.text == "′" {
			sb.WriteString("′")
			return true
		}
		return false
	case kindSpace:
		sb.WriteRune('\u2009')
		return true
	}
	return false
}

// readRawBraced reads a balanced {...} raw string starting at the current lexer position.
func (p *parser) readRawBraced(cmdOffset int) (string, error) {
	if p.hasPeek {
		if p.peekTok.kind != tokLBrace {
			return "", syntaxErrorf(p.peekTok.offset, "expected '{'")
		}
		p.hasPeek = false
	} else {
		p.lx.skipSpaceAndComments()
		if p.lx.pos >= len(p.lx.src) || p.lx.src[p.lx.pos] != '{' {
			return "", syntaxErrorf(cmdOffset, "expected '{'")
		}
		p.lx.pos++
	}
	start := p.lx.pos
	depth := 1
	for p.lx.pos < len(p.lx.src) {
		if err := p.lx.bumpToken(); err != nil {
			return "", err
		}
		b := p.lx.src[p.lx.pos]
		if b == '\\' {
			p.lx.pos++
			if p.lx.pos < len(p.lx.src) {
				_, w := utf8.DecodeRuneInString(p.lx.src[p.lx.pos:])
				p.lx.pos += w
			}
			continue
		}
		if b == '%' {
			// Skip comment to end of line
			for p.lx.pos < len(p.lx.src) && p.lx.src[p.lx.pos] != '\n' {
				p.lx.pos++
			}
			continue
		}
		if b == '{' {
			depth++
			if depth > p.lim.Depth {
				return "", fmt.Errorf("%w: brace depth exceeds %d", ErrLimit, p.lim.Depth)
			}
			p.lx.pos++
			continue
		}
		if b == '}' {
			depth--
			if depth == 0 {
				raw := p.lx.src[start:p.lx.pos]
				p.lx.pos++
				return raw, nil
			}
			p.lx.pos++
			continue
		}
		_, w := utf8.DecodeRuneInString(p.lx.src[p.lx.pos:])
		p.lx.pos += w
	}
	return "", syntaxErrorf(cmdOffset, "unclosed '{'")
}

func (p *parser) parseTextCommand(cmdOffset int, tf textFont) (*mathNode, error) {
	if err := p.enter(); err != nil {
		return nil, err
	}
	defer p.leave()

	raw, err := p.readRawBraced(cmdOffset)
	if err != nil {
		return nil, err
	}
	tn, err := p.allocNode(kindText, atomOrd)
	if err != nil {
		return nil, err
	}
	tn.textStyle = tf

	var cur strings.Builder
	flushText := func() {
		if cur.Len() > 0 {
			tn.textRuns = append(tn.textRuns, textRun{text: cur.String()})
			cur.Reset()
		}
	}

	i := 0
	inSpace := false
	for i < len(raw) {
		b := raw[i]
		if b == '$' {
			flushText()
			inSpace = false
			i++
			mStart := i
			for i < len(raw) && raw[i] != '$' {
				if raw[i] == '\\' && i+1 < len(raw) {
					i += 2
					continue
				}
				i++
			}
			if i >= len(raw) {
				return nil, syntaxErrorf(cmdOffset, `unclosed '$' inside \text`)
			}
			mathSrc := raw[mStart:i]
			i++ // consume closing '$'
			subP := newParser(mathSrc, p.lim)
			subP.nodes = p.nodes
			subP.depth = p.depth
			mNode, err := subP.parseRoot()
			p.nodes = subP.nodes
			if err != nil {
				return nil, err
			}
			tn.textRuns = append(tn.textRuns, textRun{isMath: true, math: mNode})
			continue
		}
		if b == '\\' {
			inSpace = false
			i++
			if i >= len(raw) {
				break
			}
			nb := raw[i]
			switch nb {
			case '{', '}', '$', '%', '&', '#', '_':
				cur.WriteByte(nb)
				i++
			case ' ', '\t', '\n', '\r':
				cur.WriteRune('\u00A0')
				i++
			case ',':
				cur.WriteRune('\u2009')
				i++
			default:
				if isASCIIAlpha(nb) {
					wStart := i
					for i < len(raw) && isASCIIAlpha(raw[i]) {
						i++
					}
					word := raw[wStart:i]
					for i < len(raw) && isASCIISpace(raw[i]) {
						i++
					}
					switch word {
					case "ldots", "dots":
						cur.WriteRune('…')
					case "textbackslash":
						cur.WriteByte('\\')
					case "quad":
						cur.WriteString("\u00A0\u00A0")
					default:
						if spec, ok := controlSymbols[word]; ok {
							cur.WriteString(spec.text)
						} else {
							return nil, syntaxErrorf(cmdOffset, `unknown command \%s in \text`, word)
						}
					}
				} else {
					r, w := utf8.DecodeRuneInString(raw[i:])
					cur.WriteRune(r)
					i += w
				}
			}
			continue
		}
		if b == '~' {
			inSpace = false
			cur.WriteRune('\u00A0')
			i++
			continue
		}
		if b == '{' || b == '}' {
			i++
			continue
		}
		if isASCIISpace(b) {
			if !inSpace {
				cur.WriteRune('\u00A0')
				inSpace = true
			}
			i++
			continue
		}
		inSpace = false
		if b == '-' && i+1 < len(raw) && raw[i+1] == '-' {
			if i+2 < len(raw) && raw[i+2] == '-' {
				cur.WriteRune('—')
				i += 3
				continue
			}
			cur.WriteRune('–')
			i += 2
			continue
		}
		r, w := utf8.DecodeRuneInString(raw[i:])
		if r == utf8.RuneError && w == 1 {
			return nil, syntaxErrorf(cmdOffset, "invalid UTF-8 inside text")
		}
		cur.WriteRune(r)
		i += w
	}
	flushText()
	return tn, nil
}

func (p *parser) parseSubstack(cmdOffset int) (*mathNode, error) {
	raw, err := p.readRawBraced(cmdOffset)
	if err != nil {
		return nil, err
	}
	subP := newParser(raw, p.lim)
	subP.nodes = p.nodes
	subP.depth = p.depth
	subP.cells = p.cells

	tn, err := p.allocNode(kindTable, atomOrd)
	if err != nil {
		return nil, err
	}
	tn.tableEnv = "substack"
	tn.tightSpacing = true

	for {
		cellContent, endReason, err := subP.parseList(stopSubstack)
		p.nodes = subP.nodes
		if err != nil {
			return nil, err
		}
		if endReason == "&" {
			return nil, syntaxErrorf(cmdOffset, `'&' is not allowed inside \substack`)
		}
		if endReason == "end" {
			return nil, syntaxErrorf(cmdOffset, `unexpected \end inside \substack`)
		}
		if endReason == "" && len(tn.tableRows) > 0 && cellContent.kind == kindRow && len(cellContent.children) == 0 {
			break
		}
		p.cells++
		if p.cells > p.lim.Cells {
			return nil, fmt.Errorf("%w: more than %d table cells", ErrLimit, p.lim.Cells)
		}
		tn.tableRows = append(tn.tableRows, []*tableCell{{content: cellContent, colSpan: 1, align: "center"}})
		if endReason == "" {
			break
		}
	}
	return tn, nil
}

func (p *parser) parseEnvironment(beginOffset int) (*mathNode, error) {
	if err := p.enter(); err != nil {
		return nil, err
	}
	defer p.leave()

	envRaw, err := p.readRawBraced(beginOffset)
	if err != nil {
		return nil, err
	}
	env := strings.TrimSpace(envRaw)

	tn, err := p.allocNode(kindTable, atomInner)
	if err != nil {
		return nil, err
	}
	tn.tableEnv = env

	defaultColAlign := "center"
	switch env {
	case "matrix", "pmatrix", "bmatrix", "Bmatrix", "vmatrix", "Vmatrix", "smallmatrix":
		if env == "smallmatrix" {
			tn.tightSpacing = true
		}
	case "matrix*", "pmatrix*", "bmatrix*", "Bmatrix*", "vmatrix*", "Vmatrix*":
		alignOpt, err := p.readOptionalBracketRaw()
		if err != nil {
			return nil, err
		}
		switch strings.TrimSpace(alignOpt) {
		case "", "c":
			defaultColAlign = "center"
		case "l":
			defaultColAlign = "left"
		case "r":
			defaultColAlign = "right"
		default:
			return nil, syntaxErrorf(beginOffset, "invalid matrix* alignment %q", alignOpt)
		}
	case "cases", "dcases", "rcases":
		defaultColAlign = "left"
	case "aligned", "align", "align*", "split":
		if env == "aligned" {
			_, _ = p.readOptionalBracketRaw() // optional [t]/[c]/[b]
		}
		tn.alignedPairs = true
	case "gathered", "gather", "gather*":
		if env == "gathered" {
			_, _ = p.readOptionalBracketRaw()
		}
		defaultColAlign = "center"
	case "array":
		_, _ = p.readOptionalBracketRaw() // optional [t]/[c]/[b]
		specRaw, err := p.readRawBraced(beginOffset)
		if err != nil {
			return nil, err
		}
		aligns, bars, err := parseArrayColSpec(specRaw, beginOffset)
		if err != nil {
			return nil, err
		}
		tn.colAligns = aligns
		tn.colLeftBars = bars
	default:
		return nil, syntaxErrorf(beginOffset, "unknown environment %q", env)
	}

	var curRow []*tableCell
	var rowTopBars []bool
	pendingTopBar := false

	for {
		// Check for leading \hline(s) at start of row
		if len(curRow) == 0 {
			for {
				pk, err := p.peek()
				if err != nil {
					return nil, err
				}
				if pk.kind == tokControl && pk.val == "hline" {
					_, _ = p.next()
					pendingTopBar = true
					continue
				}
				break
			}
		}

		// Check for \multicolumn{n}{spec}{content}
		pk, err := p.peek()
		if err != nil {
			return nil, err
		}
		if pk.kind == tokControl && pk.val == "multicolumn" {
			_, _ = p.next()
			mcCell, endReason, err := p.parseMulticolumn(pk.offset)
			if err != nil {
				return nil, err
			}
			p.cells++
			if p.cells > p.lim.Cells {
				return nil, fmt.Errorf("%w: more than %d table cells", ErrLimit, p.lim.Cells)
			}
			curRow = append(curRow, mcCell)
			if endReason == "&" {
				continue
			}
			rowTopBars = append(rowTopBars, pendingTopBar)
			pendingTopBar = false
			tn.tableRows = append(tn.tableRows, curRow)
			curRow = nil
			if endReason == "end" {
				break
			}
			continue
		}

		cellNode, endReason, err := p.parseList(stopEndEnv)
		if err != nil {
			return nil, err
		}
		if endReason == "end" {
			// Skip trailing empty row after \\ \end{...} unless curRow already has cells or no rows exist yet
			isEmptyCell := cellNode.kind == kindRow && len(cellNode.children) == 0
			if len(curRow) > 0 || !isEmptyCell || len(tn.tableRows) == 0 {
				p.cells++
				if p.cells > p.lim.Cells {
					return nil, fmt.Errorf("%w: more than %d table cells", ErrLimit, p.lim.Cells)
				}
				curRow = append(curRow, &tableCell{content: cellNode, colSpan: 1, align: defaultColAlign})
				rowTopBars = append(rowTopBars, pendingTopBar)
				pendingTopBar = false
				tn.tableRows = append(tn.tableRows, curRow)
				curRow = nil
			}
			break
		}

		p.cells++
		if p.cells > p.lim.Cells {
			return nil, fmt.Errorf("%w: more than %d table cells", ErrLimit, p.lim.Cells)
		}
		curRow = append(curRow, &tableCell{content: cellNode, colSpan: 1, align: defaultColAlign})
		if endReason == `\\` {
			rowTopBars = append(rowTopBars, pendingTopBar)
			pendingTopBar = false
			tn.tableRows = append(tn.tableRows, curRow)
			curRow = nil
		}
	}
	rowTopBars = append(rowTopBars, pendingTopBar)
	tn.rowTopBars = rowTopBars

	// Consume \end{env}
	endTok, err := p.next()
	if err != nil {
		return nil, err
	}
	if endTok.kind != tokControl || endTok.val != "end" {
		return nil, syntaxErrorf(beginOffset, `expected \end{%s}`, env)
	}
	endEnvRaw, err := p.readRawBraced(endTok.offset)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(endEnvRaw) != env {
		return nil, syntaxErrorf(endTok.offset, `mismatched \end{%s} for \begin{%s}`, strings.TrimSpace(endEnvRaw), env)
	}
	return tn, nil
}

func (p *parser) parseMulticolumn(offset int) (*tableCell, string, error) {
	nRaw, err := p.readRawBraced(offset)
	if err != nil {
		return nil, "", err
	}
	span, err := strconv.Atoi(strings.TrimSpace(nRaw))
	if err != nil || span < 1 || span > 1000 {
		return nil, "", syntaxErrorf(offset, `invalid \multicolumn span %q`, nRaw)
	}
	specRaw, err := p.readRawBraced(offset)
	if err != nil {
		return nil, "", err
	}
	aligns, bars, err := parseArrayColSpec(specRaw, offset)
	if err != nil || len(aligns) != 1 {
		return nil, "", syntaxErrorf(offset, `invalid \multicolumn alignment spec %q`, specRaw)
	}
	contentArg, err := p.parseRequiredArg(offset)
	if err != nil {
		return nil, "", err
	}
	// Advance to cell delimiter (&, \\, or \end)
	tail, endReason, err := p.parseList(stopEndEnv)
	if err != nil {
		return nil, "", err
	}
	var full *mathNode
	if tail.kind == kindRow && len(tail.children) == 0 {
		full = contentArg
	} else {
		full, err = p.wrapRow([]*mathNode{contentArg, tail})
		if err != nil {
			return nil, "", err
		}
	}
	cell := &tableCell{
		content: full,
		colSpan: span,
		align:   aligns[0],
	}
	if len(bars) >= 2 {
		if len(bars[0]) > 0 {
			cell.leftBar = len(bars[0])
		}
		if len(bars[1]) > 0 {
			cell.rightBar = len(bars[1])
		}
	}
	return cell, endReason, nil
}

func parseArrayColSpec(spec string, offset int) ([]string, [][]bool, error) {
	var aligns []string
	var bars [][]bool
	var curBars []bool
	for i := 0; i < len(spec); i++ {
		switch spec[i] {
		case ' ', '\t', '\n', '\r':
			continue
		case '|':
			curBars = append(curBars, true)
		case 'l':
			bars = append(bars, curBars)
			curBars = nil
			aligns = append(aligns, "left")
		case 'c':
			bars = append(bars, curBars)
			curBars = nil
			aligns = append(aligns, "center")
		case 'r':
			bars = append(bars, curBars)
			curBars = nil
			aligns = append(aligns, "right")
		default:
			return nil, nil, syntaxErrorf(offset, "unsupported array column specifier %q", string(spec[i]))
		}
	}
	bars = append(bars, curBars)
	return aligns, bars, nil
}

func (p *parser) readOptionalBracketRaw() (string, error) {
	tok, err := p.peek()
	if err != nil {
		return "", err
	}
	if tok.kind != tokChar || tok.r != '[' {
		return "", nil
	}
	p.hasPeek = false
	start := p.lx.pos
	for p.lx.pos < len(p.lx.src) {
		if p.lx.src[p.lx.pos] == ']' {
			out := p.lx.src[start:p.lx.pos]
			p.lx.pos++
			return out, nil
		}
		p.lx.pos++
	}
	return "", syntaxErrorf(tok.offset, "unclosed '['")
}

func (p *parser) skipOptionalBracketLen() error {
	_, err := p.readOptionalBracketRaw()
	return err
}

func (p *parser) readColorArg(offset int) (string, error) {
	raw, err := p.readRawBraced(offset)
	if err != nil {
		return "", err
	}
	c := strings.TrimSpace(raw)
	if !isSafeCSSColor(c) {
		return "", syntaxErrorf(offset, "invalid or disallowed color %q", c)
	}
	return normalizeTeXColor(c), nil
}

func isSafeCSSColor(s string) bool {
	if s == "" || len(s) > 32 {
		return false
	}
	if s[0] == '#' {
		if len(s) != 4 && len(s) != 7 {
			return false
		}
		for i := 1; i < len(s); i++ {
			b := s[i]
			if !((b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')) {
				return false
			}
		}
		return true
	}
	for i := 0; i < len(s); i++ {
		if !isASCIIAlpha(s[i]) {
			return false
		}
	}
	return true
}

func normalizeTeXColor(c string) string {
	switch strings.ToLower(c) {
	case "darkgray":
		return "#404040"
	case "lightgray":
		return "#c0c0c0"
	default:
		return strings.ToLower(c)
	}
}

func (p *parser) readDimBraced(offset int) (string, error) {
	raw, err := p.readRawBraced(offset)
	if err != nil {
		return "", err
	}
	return convertTeXDimension(raw, offset, true)
}

func (p *parser) readBareOrBracedDim(offset int, allowMu bool) (string, error) {
	pk, err := p.peek()
	if err != nil {
		return "", err
	}
	if pk.kind == tokLBrace {
		raw, err := p.readRawBraced(offset)
		if err != nil {
			return "", err
		}
		return convertTeXDimension(raw, offset, allowMu)
	}
	// Bare dimension right in lexer stream (e.g. \kern 0.5em or \mkern-3mu)
	// First restore peek token offset if we already peeked!
	if p.hasPeek {
		p.lx.pos = p.peekTok.offset
		p.hasPeek = false
	}
	p.lx.skipSpaceAndComments()
	start := p.lx.pos
	if p.lx.pos < len(p.lx.src) && (p.lx.src[p.lx.pos] == '+' || p.lx.src[p.lx.pos] == '-') {
		p.lx.pos++
	}
	for p.lx.pos < len(p.lx.src) && ((p.lx.src[p.lx.pos] >= '0' && p.lx.src[p.lx.pos] <= '9') || p.lx.src[p.lx.pos] == '.') {
		p.lx.pos++
	}
	for p.lx.pos < len(p.lx.src) && isASCIISpace(p.lx.src[p.lx.pos]) {
		p.lx.pos++
	}
	uStart := p.lx.pos
	for p.lx.pos < len(p.lx.src) && isASCIIAlpha(p.lx.src[p.lx.pos]) {
		p.lx.pos++
	}
	if uStart == p.lx.pos {
		return "", syntaxErrorf(offset, "expected dimension with unit")
	}
	return convertTeXDimension(p.lx.src[start:p.lx.pos], offset, allowMu)
}

func convertTeXDimension(raw string, offset int, allowMu bool) (string, error) {
	s := strings.ReplaceAll(strings.TrimSpace(raw), " ", "")
	if s == "" {
		return "", syntaxErrorf(offset, "empty dimension")
	}
	unitIdx := len(s)
	for unitIdx > 0 && isASCIIAlpha(s[unitIdx-1]) {
		unitIdx--
	}
	numStr, unit := s[:unitIdx], strings.ToLower(s[unitIdx:])
	val, err := strconv.ParseFloat(numStr, 64)
	if err != nil {
		return "", syntaxErrorf(offset, "invalid dimension number %q", raw)
	}
	switch unit {
	case "em", "ex", "px", "pt", "pc", "in", "cm", "mm":
		return strconv.FormatFloat(val, 'f', -1, 64) + unit, nil
	case "mu":
		if !allowMu {
			return "", syntaxErrorf(offset, "mu unit only allowed in \\mkern or \\hspace")
		}
		emVal := val / 18.0
		return strconv.FormatFloat(emVal, 'f', 4, 64) + "em", nil
	default:
		return "", syntaxErrorf(offset, "unsupported dimension unit %q", unit)
	}
}
