package document

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
)

// MathFragment is untrusted MathML to embed in a host document. It is parsed
// on its own, never through the host document's tokenizer, and only allowlisted
// elements and attributes reach the tree.
type MathFragment struct {
	// MathML is the fragment source; its single root element is <math>.
	MathML string
	// IDPrefix is prepended to every id in the fragment so that fragment ids
	// cannot collide with host ids. It must match [A-Za-z][A-Za-z0-9_-]{0,63}.
	IDPrefix string
	// Display, when "block" or "inline", overrides the root display attribute.
	// Empty keeps the source value.
	Display string
}

// ErrFragment is satisfied by every error a MathFragment can produce.
var ErrFragment = errors.New("nthtml: invalid fragment")

// FragmentError reports why the fragment called Name was rejected. Limit
// failures also satisfy errors.Is(err, ErrLimit).
type FragmentError struct {
	Name string
	Err  error
}

func (e *FragmentError) Error() string {
	return fmt.Sprintf("%v %q: %v", ErrFragment, e.Name, e.Err)
}

func (e *FragmentError) Unwrap() error { return e.Err }

func (e *FragmentError) Is(target error) bool { return target == ErrFragment }

// parseBudget holds the running totals of one parse; zero limits take the
// defaults Parse applies.
type parseBudget struct {
	bytes, nodes int
	limits       Limits
}

const (
	fragmentMaxID     = 128
	fragmentMaxPrefix = 64
)

const fragmentElements = " math mrow mi mn mo mtext ms mspace mfrac msqrt mroot msub msup msubsup munder mover munderover mmultiscripts mprescripts mtable mtr mtd mstyle merror mpadded mphantom semantics "

const fragmentAttributes = " id display displaystyle scriptlevel mathvariant dir form fence separator stretchy symmetric largeop movablelimits lspace rspace minsize maxsize accent accentunder linethickness columnspan rowspan columnalign width height depth voffset lquote rquote "

func validFragmentID(s string) bool {
	if len(s) < 1 || len(s) > fragmentMaxID {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case c == '_', c == '.', c == ':', c == '-':
		default:
			return false
		}
	}
	return true
}

func validFragmentPrefix(s string) bool {
	if len(s) < 1 || len(s) > fragmentMaxPrefix {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z':
		case i > 0 && (c >= '0' && c <= '9' || c == '_' || c == '-'):
		default:
			return false
		}
	}
	return true
}

// rejectedFragmentRune reports code points that could drive a terminal or
// reorder text: C0 controls other than tab, LF, FF and CR, DEL, C1 controls,
// and the bidirectional embedding, override and isolate controls.
func rejectedFragmentRune(r rune) bool {
	switch {
	case r < 0x20:
		return r != '\t' && r != '\n' && r != '\f' && r != '\r'
	case r == 0x7f, r >= 0x80 && r <= 0x9f:
		return true
	case r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
		return true
	}
	return false
}

// checkFragmentText rejects invalid UTF-8 first: a raw 0x9B, 0x9D or 0x9C byte
// is an 8-bit CSI, OSC or ST to many terminals but decodes to U+FFFD here.
func checkFragmentText(s string) error {
	if !utf8.ValidString(s) {
		return errors.New("text is not valid UTF-8")
	}
	for _, r := range s {
		if rejectedFragmentRune(r) {
			return fmt.Errorf("text contains disallowed character U+%04X", r)
		}
	}
	return nil
}

// parseMathFragment parses f into a <math> node tree. depth is the nesting
// depth of the placeholder the fragment replaces, so the root counts as
// depth+1. Elements outside the allowlist and malformed structure are errors,
// never repaired; disallowed attributes are dropped.
func parseMathFragment(ctx context.Context, name string, f MathFragment, b *parseBudget, depth int) (*node, error) {
	fail := func(err error) (*node, error) { return nil, &FragmentError{Name: name, Err: err} }
	l, err := limits(b.limits)
	if err != nil {
		return fail(err)
	}
	if !validFragmentPrefix(f.IDPrefix) {
		return fail(fmt.Errorf("invalid id prefix %q", f.IDPrefix))
	}
	if f.Display != "" && f.Display != "block" && f.Display != "inline" {
		return fail(fmt.Errorf("invalid display %q", f.Display))
	}
	b.bytes += len(f.MathML)
	if b.bytes > l.Bytes {
		return fail(limitError(fmt.Sprintf("input over %d bytes", l.Bytes)))
	}
	z := html.NewTokenizer(strings.NewReader(f.MathML))
	z.SetMaxBuf(l.Bytes)
	var root *node
	var stack []*node
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		tt := z.Next()
		if tt == html.ErrorToken {
			if err := z.Err(); err != io.EOF {
				if errors.Is(err, html.ErrBufferExceeded) {
					err = limitError(fmt.Sprintf("token over %d bytes", l.Bytes))
				}
				return fail(err)
			}
			break
		}
		switch tt {
		case html.StartTagToken, html.SelfClosingTagToken:
			t := z.Token()
			if !strings.Contains(fragmentElements, " "+t.Data+" ") {
				return fail(fmt.Errorf("element %q is not allowed", t.Data))
			}
			if root != nil && len(stack) == 0 {
				return fail(fmt.Errorf("content %q after the root element", t.Data))
			}
			if root == nil && t.Data != "math" {
				return fail(fmt.Errorf("root element is %q, not \"math\"", t.Data))
			}
			b.nodes++
			if b.nodes > l.Nodes {
				return fail(limitError(fmt.Sprintf("more than %d nodes", l.Nodes)))
			}
			if depth+len(stack)+1 > l.Depth {
				return fail(limitError(fmt.Sprintf("nesting deeper than %d", l.Depth)))
			}
			n := &node{mathNS: true, id: b.nodes, tag: t.Data, attrs: map[string]string{}, fragment: name}
			for _, a := range t.Attr {
				if !strings.Contains(fragmentAttributes, " "+a.Key+" ") {
					continue
				}
				if err := checkFragmentText(a.Val); err != nil {
					return fail(fmt.Errorf("attribute %q of %q: %w", a.Key, t.Data, err))
				}
				if a.Key == "id" {
					if !validFragmentID(a.Val) {
						return fail(fmt.Errorf("invalid id %q on %q", a.Val, t.Data))
					}
					a.Val = f.IDPrefix + a.Val
				}
				n.attrs[a.Key] = a.Val
			}
			if root == nil {
				root = n
			} else {
				parent := stack[len(stack)-1]
				n.parent = parent
				parent.children = append(parent.children, n)
			}
			if tt == html.StartTagToken {
				stack = append(stack, n)
			}
		case html.EndTagToken:
			t := z.Token()
			if len(stack) == 0 {
				return fail(fmt.Errorf("unexpected end tag %q", t.Data))
			}
			if top := stack[len(stack)-1]; top.tag != t.Data {
				return fail(fmt.Errorf("end tag %q does not match open %q", t.Data, top.tag))
			}
			stack = stack[:len(stack)-1]
		case html.TextToken:
			t := z.Token()
			if len(stack) == 0 {
				if strings.Trim(t.Data, " \t\n\f\r") != "" {
					return fail(errors.New("text outside the root element"))
				}
				continue
			}
			if err := checkFragmentText(t.Data); err != nil {
				return fail(err)
			}
			b.nodes++
			if b.nodes > l.Nodes {
				return fail(limitError(fmt.Sprintf("more than %d nodes", l.Nodes)))
			}
			parent := stack[len(stack)-1]
			parent.children = append(parent.children, &node{parent: parent, text: t.Data, fragment: name})
		}
		// Comments and doctypes are skipped.
	}
	if root == nil {
		return fail(errors.New("no <math> root element"))
	}
	if len(stack) > 0 {
		return fail(fmt.Errorf("unclosed element %q", stack[len(stack)-1].tag))
	}
	if f.Display != "" {
		root.attrs["display"] = f.Display
	}
	return root, nil
}
