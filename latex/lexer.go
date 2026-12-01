package latex

import (
	"fmt"
	"unicode/utf8"
)

type tokenKind uint8

const (
	tokEOF tokenKind = iota
	tokLBrace
	tokRBrace
	tokAmp
	tokSup
	tokSub
	tokPrime
	tokTilde
	tokControl // \command or \symbol; value holds name without leading backslash (e.g. "frac", "{", ",", " ")
	tokChar    // single Unicode rune in math mode
)

type token struct {
	kind       tokenKind
	val        string
	r          rune
	offset     int
	spaceAfter bool
}

type lexer struct {
	src    string
	pos    int
	tokens int
	lim    Limits
}

func newLexer(src string, lim Limits) *lexer {
	return &lexer{src: src, lim: lim}
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func isASCIISpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f'
}

func (lx *lexer) skipSpaceAndComments() {
	for lx.pos < len(lx.src) {
		b := lx.src[lx.pos]
		if isASCIISpace(b) {
			lx.pos++
			continue
		}
		if b == '%' {
			lx.pos++
			for lx.pos < len(lx.src) && lx.src[lx.pos] != '\n' {
				lx.pos++
			}
			if lx.pos < len(lx.src) {
				lx.pos++
			}
			continue
		}
		break
	}
}

func (lx *lexer) bumpToken() error {
	lx.tokens++
	if lx.tokens > lx.lim.Tokens {
		return fmt.Errorf("%w: more than %d tokens", ErrLimit, lx.lim.Tokens)
	}
	return nil
}

func (lx *lexer) next() (token, error) {
	lx.skipSpaceAndComments()
	if lx.pos >= len(lx.src) {
		return token{kind: tokEOF, offset: lx.pos}, nil
	}
	if err := lx.bumpToken(); err != nil {
		return token{}, err
	}
	start := lx.pos
	b := lx.src[lx.pos]
	switch b {
	case '{':
		lx.pos++
		return token{kind: tokLBrace, val: "{", r: '{', offset: start}, nil
	case '}':
		lx.pos++
		return token{kind: tokRBrace, val: "}", r: '}', offset: start}, nil
	case '&':
		lx.pos++
		return token{kind: tokAmp, val: "&", r: '&', offset: start}, nil
	case '^':
		lx.pos++
		return token{kind: tokSup, val: "^", r: '^', offset: start}, nil
	case '_':
		lx.pos++
		return token{kind: tokSub, val: "_", r: '_', offset: start}, nil
	case '\'':
		lx.pos++
		return token{kind: tokPrime, val: "'", r: '\'', offset: start}, nil
	case '~':
		lx.pos++
		return token{kind: tokTilde, val: "~", r: '~', offset: start}, nil
	case '\\':
		lx.pos++
		if lx.pos >= len(lx.src) {
			return token{}, syntaxErrorf(start, "trailing backslash")
		}
		nb := lx.src[lx.pos]
		if isASCIIAlpha(nb) {
			wStart := lx.pos
			for lx.pos < len(lx.src) && isASCIIAlpha(lx.src[lx.pos]) {
				lx.pos++
			}
			name := lx.src[wStart:lx.pos]
			// Starred forms such as \operatorname*
			if name == "operatorname" && lx.pos < len(lx.src) && lx.src[lx.pos] == '*' {
				lx.pos++
				name = "operatorname*"
			}
			hadSpace := false
			for lx.pos < len(lx.src) && isASCIISpace(lx.src[lx.pos]) {
				hadSpace = true
				lx.pos++
			}
			return token{kind: tokControl, val: name, offset: start, spaceAfter: hadSpace}, nil
		}
		// Control symbol: single rune after backslash. Newline/tab/space all act as "\ ".
		if isASCIISpace(nb) {
			lx.pos++
			for lx.pos < len(lx.src) && isASCIISpace(lx.src[lx.pos]) {
				lx.pos++
			}
			return token{kind: tokControl, val: " ", r: ' ', offset: start}, nil
		}
		r, width := utf8.DecodeRuneInString(lx.src[lx.pos:])
		if r == utf8.RuneError && width == 1 {
			return token{}, syntaxErrorf(lx.pos, "invalid UTF-8 in control sequence")
		}
		lx.pos += width
		return token{kind: tokControl, val: string(r), r: r, offset: start}, nil
	default:
		r, width := utf8.DecodeRuneInString(lx.src[lx.pos:])
		if r == utf8.RuneError && width == 1 {
			return token{}, syntaxErrorf(lx.pos, "invalid UTF-8 byte 0x%02x", b)
		}
		lx.pos += width
		hasSp := lx.pos < len(lx.src) && isASCIISpace(lx.src[lx.pos])
		return token{kind: tokChar, val: string(r), r: r, offset: start, spaceAfter: hasSp}, nil
	}
}
