package document

import "strings"

// CSSImport describes a leading @import rule extracted from a stylesheet.
// Layer holds the optional layer(<name>) target; AnonymousLayer is true for
// bare `layer` (`@import "a.css" layer;`). Supports holds the trimmed inner
// condition of an optional `supports(...)` clause, and Media holds any trailing
// media query list.
type CSSImport struct {
	URL            string
	Layer          string
	AnonymousLayer bool
	Supports       string
	Media          string
	// Start and End are byte offsets into the original css string passed to
	// ScanCSSImports (from '@' through ';', accounting for any UTF-8 BOM) so
	// hosts can splice imported sheets in place between @layer statements.
	Start, End int
}

// ScanCSSImports extracts valid leading @import rules (after optional @charset
// and statement @layer declarations) using nthtml's bounded CSS scanner, and
// returns the extracted imports together with the remaining stylesheet with
// leading @import statements removed. @import rules appearing after any style
// rule or block at-rule are ignored per CSS Cascade.
func ScanCSSImports(css string) ([]CSSImport, string, error) {
	if len(css) > MaxLimits.Bytes {
		return nil, "", limitError("stylesheet bytes")
	}
	s := strings.TrimPrefix(css, "\uFEFF")
	bomOffset := len(css) - len(s)
	var imports []CSSImport
	var rest strings.Builder
	rest.Grow(len(s))

	i := 0
	for i < len(s) {
		wsStart := i
		for i < len(s) {
			if cssSpace(rune(s[i])) {
				i++
				continue
			}
			if i+1 < len(s) && s[i] == '/' && s[i+1] == '*' {
				end := strings.Index(s[i+2:], "*/")
				if end < 0 {
					rest.WriteString(s[wsStart:])
					return imports, rest.String(), nil
				}
				i += 2 + end + 2
				continue
			}
			break
		}
		if i >= len(s) {
			rest.WriteString(s[wsStart:])
			break
		}
		if !startsAtKeyword(s, i) {
			rest.WriteString(s[wsStart:])
			break
		}
		stmtEnd, term := scanCSSAtPrelude(s, i)
		if stmtEnd < 0 {
			rest.WriteString(s[wsStart:])
			break
		}
		if term != ';' {
			// Any block at-rule (@media, @supports, @font-face, @layer {...})
			// terminates the @import prologue.
			rest.WriteString(s[wsStart:])
			break
		}
		prelude := strings.TrimSpace(stripCSSComments(s[i+1 : stmtEnd]))
		name, afterName := splitAtKeyword(prelude)
		switch {
		case strings.EqualFold(name, "charset"):
			// Drop or preserve @charset; stripping leading whitespace + @charset is safe,
			// or preserve it in rest. Preserving it keeps encoding hints intact.
			rest.WriteString(s[wsStart : stmtEnd+1])
			i = stmtEnd + 1
		case strings.EqualFold(name, "layer"):
			// Statement @layer a, b; is permitted before @import and must remain in rest
			// so cascade layer order before imported sheets is preserved.
			rest.WriteString(s[wsStart : stmtEnd+1])
			i = stmtEnd + 1
		case strings.EqualFold(name, "import"):
			if len(imports) >= MaxLimits.Rules {
				return nil, "", limitError("CSS @import rules")
			}
			if imp, ok := parseCSSImportPrelude(afterName); ok {
				imp.Start = bomOffset + i
				imp.End = bomOffset + stmtEnd + 1
				imports = append(imports, imp)
			}
			// Strip the @import statement from rest (keeping any comments before it if desired,
			// or dropping its leading trivia cleanly).
			i = stmtEnd + 1
		default:
			// @namespace or unknown statement at-rules terminate the @import prologue.
			rest.WriteString(s[wsStart:])
			return imports, rest.String(), nil
		}
	}
	return imports, rest.String(), nil
}

// RewriteCSSURLs rewrites URL tokens (`url(...)` and `@import "..."` string
// targets) outside CSS comments and unrelated string literals (such as
// `content: "url(...)"`). For each non-empty URL, resolve is called with the
// unescaped, trimmed URL; returning "" or the same string leaves the token
// unchanged. Input and output are bounded by MaxLimits.Bytes.
func RewriteCSSURLs(css string, resolve func(rawURL string) string) (string, error) {
	if len(css) > MaxLimits.Bytes {
		return "", limitError("stylesheet bytes")
	}
	if resolve == nil {
		return css, nil
	}
	var out strings.Builder
	out.Grow(len(css))
	writeChecked := func(chunk string) error {
		if out.Len()+len(chunk) > MaxLimits.Bytes {
			return limitError("stylesheet bytes")
		}
		out.WriteString(chunk)
		return nil
	}

	inImportPrelude := false
	importSawTarget := false
	i := 0
	for i < len(css) {
		c := css[i]
		// Comments are copied verbatim.
		if c == '/' && i+1 < len(css) && css[i+1] == '*' {
			end := strings.Index(css[i+2:], "*/")
			if end < 0 {
				if err := writeChecked(css[i:]); err != nil {
					return "", err
				}
				break
			}
			if err := writeChecked(css[i : i+2+end+2]); err != nil {
				return "", err
			}
			i += 2 + end + 2
			continue
		}
		// Track @import prelude so bare `@import "sheet.css"` string targets are rewritten too.
		if c == '@' {
			kw, next := scanCSSIdent(css, i+1)
			if strings.EqualFold(kw, "import") {
				inImportPrelude = true
				importSawTarget = false
			}
			if err := writeChecked(css[i:next]); err != nil {
				return "", err
			}
			i = next
			continue
		}
		if inImportPrelude && (c == ';' || c == '{') {
			inImportPrelude = false
			importSawTarget = false
		}
		// Quoted strings: rewrite only if it is the target string of `@import "..."`.
		if c == '"' || c == '\'' {
			end := scanCSSQuotedStringEnd(css, i)
			if inImportPrelude && !importSawTarget {
				importSawTarget = true
				raw, ok := unquoteCSSString(css[i:end])
				raw = strings.TrimSpace(raw)
				if ok && raw != "" {
					if nextURL := resolve(raw); nextURL != "" && nextURL != raw {
						if err := writeChecked(quoteCSSString(nextURL, c)); err != nil {
							return "", err
						}
						i = end
						continue
					}
				}
			}
			if err := writeChecked(css[i:end]); err != nil {
				return "", err
			}
			i = end
			continue
		}
		// url(...) function token at an identifier boundary.
		if (c == 'u' || c == 'U') && i+4 <= len(css) && strings.EqualFold(css[i:i+4], "url(") && (i == 0 || !isCSSIdentByte(css[i-1])) {
			end := scanCSSURLTokenEnd(css, i+4)
			if end > 0 {
				if inImportPrelude && !importSawTarget {
					importSawTarget = true
				}
				inner := strings.TrimSpace(stripCSSComments(css[i+4 : end-1]))
				raw, ok := parseCSSURLArgument(inner)
				if ok && raw != "" {
					if nextURL := resolve(raw); nextURL != "" && nextURL != raw {
						if err := writeChecked("url(" + quoteCSSString(nextURL, '"') + ")"); err != nil {
							return "", err
						}
						i = end
						continue
					}
				}
				if err := writeChecked(css[i:end]); err != nil {
					return "", err
				}
				i = end
				continue
			}
		}
		if err := writeChecked(css[i : i+1]); err != nil {
			return "", err
		}
		i++
	}
	return out.String(), nil
}

func scanCSSAtPrelude(s string, start int) (int, byte) {
	parenDepth := 0
	bracketDepth := 0
	var quote byte
	for i := start; i < len(s); i++ {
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
		if c == '/' && i+1 < len(s) && s[i+1] == '*' {
			end := strings.Index(s[i+2:], "*/")
			if end < 0 {
				return -1, 0
			}
			i += 2 + end + 1
			continue
		}
		if c == '\\' {
			if i+1 < len(s) {
				i++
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
		case '[':
			bracketDepth++
		case ']':
			if bracketDepth > 0 {
				bracketDepth--
			}
		case ';', '{':
			if parenDepth == 0 && bracketDepth == 0 {
				return i, c
			}
		}
	}
	return -1, 0
}

func stripCSSComments(s string) string {
	if !strings.Contains(s, "/*") {
		return s
	}
	var out strings.Builder
	out.Grow(len(s))
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			out.WriteByte(c)
			if c == '\\' && i+1 < len(s) {
				i++
				out.WriteByte(s[i])
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			quote = c
			out.WriteByte(c)
			continue
		}
		if c == '/' && i+1 < len(s) && s[i+1] == '*' {
			end := strings.Index(s[i+2:], "*/")
			if end < 0 {
				break
			}
			out.WriteByte(' ')
			i += 2 + end + 1
			continue
		}
		out.WriteByte(c)
	}
	return out.String()
}

// startsAtKeyword reports whether s[i] is an at-keyword: '@' immediately
// followed by an ident. Whitespace or a comment between them is a delim.
func startsAtKeyword(s string, i int) bool {
	return i < len(s) && s[i] == '@' && identStartsAt(s, i+1)
}

func identStartsAt(s string, i int) bool {
	if i >= len(s) {
		return false
	}
	c := s[i]
	switch {
	case c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c == '_' || c >= 0x80:
		return true
	case c == '\\':
		return i+1 < len(s)
	case c == '-':
		if i+1 >= len(s) {
			return false
		}
		n := s[i+1]
		return n == '-' || n == '\\' || n >= 'A' && n <= 'Z' || n >= 'a' && n <= 'z' || n == '_' || n >= 0x80
	default:
		return false
	}
}

func splitAtKeyword(prelude string) (string, string) {
	i := 0
	for i < len(prelude) && isCSSIdentByte(prelude[i]) {
		i++
	}
	return prelude[:i], strings.TrimSpace(prelude[i:])
}

func isCSSIdentByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '-' || b == '_' || b >= 0x80
}

func scanCSSIdent(s string, start int) (string, int) {
	i := start
	for i < len(s) && isCSSIdentByte(s[i]) {
		i++
	}
	return s[start:i], i
}

func scanCSSQuotedStringEnd(s string, start int) int {
	quote := s[start]
	for i := start + 1; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			continue
		}
		if s[i] == quote {
			return i + 1
		}
	}
	return len(s)
}

func scanCSSURLTokenEnd(s string, argStart int) int {
	var quote byte
	parenDepth := 1
	for i := argStart; i < len(s); i++ {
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
		if c == '/' && i+1 < len(s) && s[i+1] == '*' {
			end := strings.Index(s[i+2:], "*/")
			if end < 0 {
				return -1
			}
			i += 2 + end + 1
			continue
		}
		if c == '\\' && i+1 < len(s) {
			i++
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '(':
			parenDepth++
		case ')':
			parenDepth--
			if parenDepth == 0 {
				return i + 1
			}
		}
	}
	return -1
}

func unquoteCSSString(s string) (string, bool) {
	if len(s) < 2 || (s[0] != '"' && s[0] != '\'') || s[len(s)-1] != s[0] {
		return "", false
	}
	var b strings.Builder
	b.Grow(len(s) - 2)
	for i := 1; i < len(s)-1; i++ {
		if s[i] == '\\' && i+1 < len(s)-1 {
			i++
			if s[i] == '\n' {
				continue
			}
			if s[i] == '\r' {
				if i+1 < len(s)-1 && s[i+1] == '\n' {
					i++
				}
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String(), true
}

func quoteCSSString(raw string, quote byte) string {
	if quote != '\'' {
		quote = '"'
	}
	var b strings.Builder
	b.Grow(len(raw) + 4)
	b.WriteByte(quote)
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		switch c {
		case '\\', quote:
			b.WriteByte('\\')
			b.WriteByte(c)
		case '\n':
			b.WriteString(`\a `)
		case '\r':
			b.WriteString(`\d `)
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte(quote)
	return b.String()
}

func parseCSSURLArgument(inner string) (string, bool) {
	inner = strings.TrimSpace(inner)
	if inner == "" {
		return "", false
	}
	if inner[0] == '"' || inner[0] == '\'' {
		u, ok := unquoteCSSString(inner)
		if !ok {
			return "", false
		}
		u = strings.TrimSpace(u)
		if !validExtractedCSSURL(u) {
			return "", false
		}
		return u, true
	}
	var b strings.Builder
	b.Grow(len(inner))
	for i := 0; i < len(inner); i++ {
		c := inner[i]
		if c == '\\' && i+1 < len(inner) {
			i++
			b.WriteByte(inner[i])
			continue
		}
		if c == '"' || c == '\'' || c == '(' || cssSpace(rune(c)) {
			return "", false
		}
		b.WriteByte(c)
	}
	u := b.String()
	if !validExtractedCSSURL(u) {
		return "", false
	}
	return u, true
}

func validExtractedCSSURL(u string) bool {
	if u == "" || len(u) > 2048 {
		return false
	}
	for i := 0; i < len(u); i++ {
		if u[i] < 0x20 || u[i] == 0x7f {
			return false
		}
	}
	return true
}

func parseCSSImportPrelude(rest string) (CSSImport, bool) {
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return CSSImport{}, false
	}
	var imp CSSImport
	if rest[0] == '"' || rest[0] == '\'' {
		end := scanCSSQuotedStringEnd(rest, 0)
		if end > len(rest) || end < 2 || rest[end-1] != rest[0] {
			return CSSImport{}, false
		}
		u, ok := unquoteCSSString(rest[:end])
		u = strings.TrimSpace(u)
		if !ok || !validExtractedCSSURL(u) {
			return CSSImport{}, false
		}
		imp.URL = u
		rest = strings.TrimSpace(rest[end:])
	} else if len(rest) >= 5 && strings.EqualFold(rest[:4], "url(") {
		end := scanCSSURLTokenEnd(rest, 4)
		if end < 0 {
			return CSSImport{}, false
		}
		u, ok := parseCSSURLArgument(rest[4 : end-1])
		if !ok {
			return CSSImport{}, false
		}
		imp.URL = u
		rest = strings.TrimSpace(rest[end:])
	} else {
		return CSSImport{}, false
	}

	// Optional layer or layer(<layer-name>).
	if len(rest) >= 5 && strings.EqualFold(rest[:5], "layer") {
		after := rest[5:]
		if after == "" || cssSpace(rune(after[0])) {
			imp.AnonymousLayer = true
			rest = strings.TrimSpace(after)
		} else if after[0] == '(' {
			closeRel := findMatchingParen(after)
			if closeRel < 0 {
				return CSSImport{}, false
			}
			name, ok := layerName(strings.TrimSpace(after[1:closeRel]))
			if !ok {
				return CSSImport{}, false
			}
			imp.Layer = name
			rest = strings.TrimSpace(after[closeRel+1:])
		}
	}

	// Optional supports(<condition>).
	if len(rest) >= 9 && strings.EqualFold(rest[:8], "supports") && rest[8] == '(' {
		closeRel := findMatchingParen(rest[8:])
		if closeRel < 0 {
			return CSSImport{}, false
		}
		cond := strings.TrimSpace(rest[9 : 8+closeRel])
		if cond == "" {
			return CSSImport{}, false
		}
		imp.Supports = cond
		rest = strings.TrimSpace(rest[8+closeRel+1:])
	}

	if len(rest) > maxMediaPreludeBytes || hasOutOfOrderImportModifier(rest) {
		return CSSImport{}, false
	}
	imp.Media = rest
	return imp, true
}

// hasOutOfOrderImportModifier rejects trailing or duplicate `layer`,
// `layer(...)`, or `supports(...)` tokens appearing at top level in the
// media-query-list tail of an @import prelude.
func hasOutOfOrderImportModifier(media string) bool {
	parenDepth := 0
	var quote byte
	for i := 0; i < len(media); i++ {
		c := media[i]
		if quote != 0 {
			if c == '\\' && i+1 < len(media) {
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
			continue
		case '(':
			parenDepth++
			continue
		case ')':
			if parenDepth > 0 {
				parenDepth--
			}
			continue
		}
		if parenDepth == 0 && isCSSIdentByte(c) && (i == 0 || !isCSSIdentByte(media[i-1])) {
			ident, next := scanCSSIdent(media, i)
			if strings.EqualFold(ident, "layer") {
				if next == len(media) || media[next] == '(' || cssSpace(rune(media[next])) || media[next] == ',' {
					return true
				}
			}
			if strings.EqualFold(ident, "supports") && next < len(media) && media[next] == '(' {
				return true
			}
			i = next - 1
		}
	}
	return false
}
