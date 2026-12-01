package latex

import (
	"fmt"
	"strings"
)

// HTMLOptions configures TeX math delimiter expansion inside HTML documents.
type HTMLOptions struct {
	// Options configures per-expression TeX-to-MathML Core conversion.
	Options
	// DisableDollar disables single-$ ($...$) inline math delimiters, keeping
	// only $$...$$, \(...\), and \[...\].
	DisableDollar bool
	// MaxHTMLBytes bounds total HTML input size in bytes (0 defaults to 1 MiB, max 16 MiB).
	MaxHTMLBytes int
}

const (
	defaultMaxHTMLBytes = 1 << 20
	hardMaxHTMLBytes    = 16 << 20
)

func isSkippedHTMLTag(tag string) bool {
	switch tag {
	case "script", "style", "code", "pre", "kbd", "samp", "textarea", "svg", "math", "annotation", "annotation-xml":
		return true
	}
	return false
}

// ConvertHTML scans htmlSrc for TeX math delimiters ($$...$$, \[...\], \(...\),
// and—unless DisableDollar is true—Pandoc-style inline $...$) outside HTML
// tags, comments, and skipped raw/code/math elements (<script>, <style>,
// <code>, <pre>, <kbd>, <samp>, <textarea>, <svg>, <math>), replacing each math
// expression with canonical W3C MathML Core <math> markup.
func ConvertHTML(htmlSrc string, opts HTMLOptions) (string, error) {
	maxBytes := opts.MaxHTMLBytes
	if maxBytes <= 0 {
		maxBytes = defaultMaxHTMLBytes
	} else if maxBytes > hardMaxHTMLBytes {
		maxBytes = hardMaxHTMLBytes
	}
	if len(htmlSrc) > maxBytes {
		return "", fmt.Errorf("%w: HTML length %d exceeds %d bytes", ErrLimit, len(htmlSrc), maxBytes)
	}
	maxOutBytes := min(hardMaxHTMLBytes, max(maxBytes*8, 64<<10))

	var out strings.Builder
	out.Grow(len(htmlSrc))
	writeExpanded := func(s string) error {
		if out.Len()+len(s) > maxOutBytes {
			return fmt.Errorf("%w: expanded HTML exceeds %d bytes", ErrLimit, maxOutBytes)
		}
		out.WriteString(s)
		return nil
	}

	var skipStack []string
	i := 0
	n := len(htmlSrc)

	for i < n {
		// 1. HTML comments <!-- ... -->
		if strings.HasPrefix(htmlSrc[i:], "<!--") {
			end := strings.Index(htmlSrc[i+4:], "-->")
			if end < 0 {
				if err := writeExpanded(htmlSrc[i:]); err != nil {
					return "", err
				}
				break
			}
			if err := writeExpanded(htmlSrc[i : i+4+end+3]); err != nil {
				return "", err
			}
			i += 4 + end + 3
			continue
		}

		// 2. HTML tags <tag ...> or </tag>
		if htmlSrc[i] == '<' && i+1 < n && (isASCIIAlpha(htmlSrc[i+1]) || htmlSrc[i+1] == '/' || htmlSrc[i+1] == '!') {
			tagEnd := scanHTMLTagEnd(htmlSrc, i)
			rawTag := htmlSrc[i:tagEnd]
			tagName, isClose, isSelfClose := parseHTMLTagName(rawTag)
			if tagName != "" && isSkippedHTMLTag(tagName) {
				if isClose {
					for k := len(skipStack) - 1; k >= 0; k-- {
						if skipStack[k] == tagName {
							skipStack = skipStack[:k]
							break
						}
					}
				} else if !isSelfClose {
					skipStack = append(skipStack, tagName)
				}
			}
			if err := writeExpanded(rawTag); err != nil {
				return "", err
			}
			i = tagEnd
			continue
		}

		// Inside skipped elements (<code>, <pre>, <script>, <style>, <svg>, <math>, ...), copy verbatim.
		if len(skipStack) > 0 {
			if err := writeExpanded(htmlSrc[i : i+1]); err != nil {
				return "", err
			}
			i++
			continue
		}

		// 3. Escaped \$ when dollar delimiters are active
		if !opts.DisableDollar && htmlSrc[i] == '\\' && i+1 < n && htmlSrc[i+1] == '$' {
			if err := writeExpanded("$"); err != nil {
				return "", err
			}
			i += 2
			continue
		}

		// 4. \[ ... \] display math or \( ... \) inline math
		if htmlSrc[i] == '\\' && i+1 < n && (htmlSrc[i+1] == '[' || htmlSrc[i+1] == '(') {
			isDisplay := htmlSrc[i+1] == '['
			closeSeq := `\)`
			if isDisplay {
				closeSeq = `\]`
			}
			end := findClosingBackslashDelim(htmlSrc, i+2, closeSeq)
			if end < 0 {
				return "", syntaxErrorf(i, "unclosed %s math delimiter", htmlSrc[i:i+2])
			}
			subOpts := opts.Options
			subOpts.Display = isDisplay
			mml, err := Convert(htmlSrc[i+2:end], subOpts)
			if err != nil {
				return "", err
			}
			if err := writeExpanded(mml); err != nil {
				return "", err
			}
			i = end + 2
			continue
		}

		// 5. $$ ... $$ display math
		if htmlSrc[i] == '$' && i+1 < n && htmlSrc[i+1] == '$' {
			end := findClosingDoubleDollar(htmlSrc, i+2)
			if end < 0 {
				return "", syntaxErrorf(i, "unclosed $$ math delimiter")
			}
			subOpts := opts.Options
			subOpts.Display = true
			mml, err := Convert(htmlSrc[i+2:end], subOpts)
			if err != nil {
				return "", err
			}
			if err := writeExpanded(mml); err != nil {
				return "", err
			}
			i = end + 2
			continue
		}

		// 6. Inline $ ... $ (Pandoc rules to avoid currency false positives like "$10 to $20")
		if !opts.DisableDollar && htmlSrc[i] == '$' {
			if end, ok := findClosingInlineDollar(htmlSrc, i+1); ok {
				subOpts := opts.Options
				subOpts.Display = false
				mml, err := Convert(htmlSrc[i+1:end], subOpts)
				if err != nil {
					return "", err
				}
				if err := writeExpanded(mml); err != nil {
					return "", err
				}
				i = end + 1
				continue
			}
		}

		if out.Len()+1 > maxOutBytes {
			return "", fmt.Errorf("%w: expanded HTML exceeds %d bytes", ErrLimit, maxOutBytes)
		}
		out.WriteByte(htmlSrc[i])
		i++
	}
	return out.String(), nil
}

func scanHTMLTagEnd(s string, start int) int {
	i := start + 1
	var quote byte
	for i < len(s) {
		b := s[i]
		if quote != 0 {
			if b == quote {
				quote = 0
			}
			i++
			continue
		}
		if b == '"' || b == '\'' {
			quote = b
			i++
			continue
		}
		if b == '>' {
			return i + 1
		}
		i++
	}
	return len(s)
}

func parseHTMLTagName(raw string) (name string, isClose, isSelfClose bool) {
	if len(raw) < 3 || raw[0] != '<' || raw[1] == '!' {
		return "", false, false
	}
	idx := 1
	if raw[idx] == '/' {
		isClose = true
		idx++
	}
	start := idx
	for idx < len(raw) && (isASCIIAlpha(raw[idx]) || (raw[idx] >= '0' && raw[idx] <= '9') || raw[idx] == '-') {
		idx++
	}
	if start == idx {
		return "", false, false
	}
	name = strings.ToLower(raw[start:idx])
	trimmed := strings.TrimSpace(raw[:len(raw)-1])
	isSelfClose = !isClose && strings.HasSuffix(trimmed, "/")
	return name, isClose, isSelfClose
}

func findClosingBackslashDelim(s string, start int, closeSeq string) int {
	i := start
	for i+1 < len(s) {
		if s[i] == '\\' {
			if s[i:i+2] == closeSeq {
				return i
			}
			i += 2
			continue
		}
		i++
	}
	return -1
}

func findClosingDoubleDollar(s string, start int) int {
	i := start
	for i+1 < len(s) {
		if s[i] == '\\' {
			i += 2
			continue
		}
		if s[i] == '$' && s[i+1] == '$' {
			return i
		}
		i++
	}
	return -1
}

func findClosingInlineDollar(s string, start int) (int, bool) {
	// Opening '$' cannot be followed immediately by whitespace or EOF.
	if start >= len(s) || isASCIISpace(s[start]) {
		return -1, false
	}
	i := start
	prevNewline := false
	for i < len(s) {
		b := s[i]
		if b == '\\' {
			prevNewline = false
			i += 2
			continue
		}
		if b == '\n' {
			if prevNewline {
				// Blank line inside inline $...$ is not math.
				return -1, false
			}
			prevNewline = true
			i++
			continue
		}
		if !isASCIISpace(b) {
			prevNewline = false
		}
		if b == '<' && i+1 < len(s) && (isASCIIAlpha(s[i+1]) || s[i+1] == '/') {
			// HTML tag boundary terminates candidate inline $ scan.
			return -1, false
		}
		if b == '$' {
			// Closing '$' cannot be preceded by whitespace and cannot be followed by an ASCII digit or '$'.
			if isASCIISpace(s[i-1]) {
				return -1, false
			}
			if i+1 < len(s) && ((s[i+1] >= '0' && s[i+1] <= '9') || s[i+1] == '$') {
				return -1, false
			}
			return i, true
		}
		i++
	}
	return -1, false
}
