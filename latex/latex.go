// Package latex converts a bounded TeX and amsmath math dialect into canonical
// W3C MathML Core markup (<math>...</math>) without CGO, third-party engines,
// or user macro expansion.
package latex

import (
	"bytes"
	"errors"
	"fmt"
	"html"
	"io"
	"strings"
)

// ErrLimit is returned when an input exceeds Limits.
var ErrLimit = errors.New("nthtml/latex: resource limit exceeded")

// Limits bounds resource consumption while lexing, parsing, and emitting a
// single TeX math expression. Zero fields use DefaultLimits; values above
// MaxLimits are clamped to MaxLimits.
type Limits struct {
	// Bytes is the maximum input length in bytes.
	Bytes int
	// Tokens is the maximum number of lexed tokens.
	Tokens int
	// Nodes is the maximum number of AST nodes allocated.
	Nodes int
	// Depth is the maximum group, command, script, or environment nesting depth.
	Depth int
	// Cells is the maximum total number of matrix/array table cells.
	Cells int
}

// DefaultLimits are the default per-expression resource ceilings.
var DefaultLimits = Limits{
	Bytes:  64 << 10,
	Tokens: 16384,
	Nodes:  8192,
	Depth:  64,
	Cells:  4096,
}

// MaxLimits are the hard upper bounds for Limits.
var MaxLimits = Limits{
	Bytes:  1 << 20,
	Tokens: 131072,
	Nodes:  65536,
	Depth:  256,
	Cells:  32768,
}

func (l Limits) normalized() Limits {
	norm := func(v, def, hi int) int {
		if v <= 0 {
			return def
		}
		if v > hi {
			return hi
		}
		return v
	}
	return Limits{
		Bytes:  norm(l.Bytes, DefaultLimits.Bytes, MaxLimits.Bytes),
		Tokens: norm(l.Tokens, DefaultLimits.Tokens, MaxLimits.Tokens),
		Nodes:  norm(l.Nodes, DefaultLimits.Nodes, MaxLimits.Nodes),
		Depth:  norm(l.Depth, DefaultLimits.Depth, MaxLimits.Depth),
		Cells:  norm(l.Cells, DefaultLimits.Cells, MaxLimits.Cells),
	}
}

// SyntaxError reports a TeX math syntax error at a byte offset in the input.
type SyntaxError struct {
	Offset  int
	Message string
}

func (e *SyntaxError) Error() string {
	return fmt.Sprintf("nthtml/latex: syntax error at byte %d: %s", e.Offset, e.Message)
}

func syntaxErrorf(offset int, format string, args ...any) error {
	return &SyntaxError{
		Offset:  offset,
		Message: fmt.Sprintf(format, args...),
	}
}

// Options configures LaTeX-to-MathML Core conversion.
type Options struct {
	// Display emits display="block" on the root <math> element instead of inline math.
	Display bool
	// Annotate wraps the MathML body in <semantics> with an
	// <annotation encoding="application/x-tex"> child containing the input TeX.
	Annotate bool
	// OmitNamespace omits xmlns="http://www.w3.org/1998/Math/MathML" on <math>
	// for compact HTML5 embedding.
	OmitNamespace bool
	// ErrorAsMathML renders *SyntaxError failures as <math><merror><mtext>...</mtext></merror></math>
	// and returns a nil error. Resource limit errors (ErrLimit) are still returned.
	ErrorAsMathML bool
	// Limits overrides DefaultLimits (clamped to MaxLimits).
	Limits Limits
}

// Convert converts a TeX/amsmath math expression into a W3C MathML Core <math>
// element string. The input should be raw math content without outer $...$ or
// \[...\] delimiters.
func Convert(tex string, opts Options) (string, error) {
	var buf bytes.Buffer
	if err := Write(&buf, tex, opts); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// Write converts tex into W3C MathML Core markup and writes it to w.
func Write(w io.Writer, tex string, opts Options) error {
	lim := opts.Limits.normalized()
	if len(tex) > lim.Bytes {
		return fmt.Errorf("%w: input length %d exceeds %d bytes", ErrLimit, len(tex), lim.Bytes)
	}
	p := newParser(tex, lim)
	root, err := p.parseRoot()
	if err != nil {
		var synErr *SyntaxError
		if opts.ErrorAsMathML && errors.As(err, &synErr) {
			return writeErrorMathML(w, synErr.Message, opts)
		}
		return err
	}
	var sb strings.Builder
	emitRoot(&sb, root, tex, opts)
	_, err = io.WriteString(w, sb.String())
	return err
}

func writeErrorMathML(w io.Writer, msg string, opts Options) error {
	var sb strings.Builder
	sb.WriteString("<math")
	if !opts.OmitNamespace {
		sb.WriteString(` xmlns="http://www.w3.org/1998/Math/MathML"`)
	}
	if opts.Display {
		sb.WriteString(` display="block"`)
	}
	sb.WriteString("><merror><mtext>")
	sb.WriteString(html.EscapeString(msg))
	sb.WriteString("</mtext></merror></math>")
	_, err := io.WriteString(w, sb.String())
	return err
}
