package document

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"unicode"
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

// fragmentPrepend are the Grapheme_Cluster_Break=Prepend characters, which
// join the character after them.
var fragmentPrepend = &unicode.RangeTable{
	R16: []unicode.Range16{
		{0x0600, 0x0605, 1}, {0x06dd, 0x06dd, 1}, {0x070f, 0x070f, 1}, {0x0890, 0x0891, 1},
		{0x08e2, 0x08e2, 1}, {0x0d4e, 0x0d4e, 1},
	},
	R32: []unicode.Range32{
		{0x110bd, 0x110bd, 1}, {0x110cd, 0x110cd, 1}, {0x111c2, 0x111c3, 1}, {0x1193f, 0x1193f, 1},
		{0x11941, 0x11941, 1}, {0x11a3a, 0x11a3a, 1}, {0x11a84, 0x11a89, 1}, {0x11d46, 0x11d46, 1},
		{0x11f02, 0x11f02, 1},
	},
}

// joinsBefore reports whether r, first in a text, would join the grapheme of
// the character before it: a combining mark (variation selectors are Mn), a
// spacing mark, another Grapheme_Extend character, an emoji modifier, a
// joiner, or a Hangul vowel or trailing consonant jamo.
func joinsBefore(r rune) bool {
	switch {
	case unicode.In(r, unicode.Mn, unicode.Me, unicode.Mc):
		return true
	case r == 0x200c, r == 0x200d, r == 0x0e33, r == 0x0eb3, r >= 0xff9e && r <= 0xff9f:
		return true
	case r >= 0xe0020 && r <= 0xe007f, r >= 0x1f3fb && r <= 0x1f3ff:
		return true
	case r >= 0x1160 && r <= 0x11ff, r >= 0xd7b0 && r <= 0xd7ff:
		return true
	}
	return false
}

// joinsAfter reports whether r, last in a text, would join the grapheme of the
// character after it: a joiner, a Prepend character, or a Hangul leading
// consonant jamo.
func joinsAfter(r rune) bool {
	return r == 0x200d || unicode.Is(fragmentPrepend, r) || r >= 0x1100 && r <= 0x115f || r >= 0xa960 && r <= 0xa97f
}

// checkFragmentGraphemes rejects text that could form one grapheme with text
// outside the fragment, which a terminal would draw across the boundary and
// cell-accurate hit testing could not split: text that, less the whitespace
// renderers trim, starts with a character that joins the one before it or
// ends with one that joins the one after it, and any regional indicator, as
// two of them pair into a flag wherever they meet.
func checkFragmentGraphemes(s string) error {
	for _, r := range s {
		if r >= 0x1f1e6 && r <= 0x1f1ff {
			return fmt.Errorf("text contains regional indicator U+%04X", r)
		}
	}
	s = strings.Trim(s, " \t\n\f\r")
	if s == "" {
		return nil
	}
	if r, _ := utf8.DecodeRuneInString(s); joinsBefore(r) {
		return fmt.Errorf("text starts with U+%04X, which joins the character before it", r)
	}
	if r, _ := utf8.DecodeLastRuneInString(s); joinsAfter(r) {
		return fmt.Errorf("text ends with U+%04X, which joins the character after it", r)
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
				if a.Key == "lquote" || a.Key == "rquote" {
					// ms shows its quotes as text at the token's edges.
					if err := checkFragmentGraphemes(a.Val); err != nil {
						return fail(fmt.Errorf("attribute %q of %q: %w", a.Key, t.Data, err))
					}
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
			if err := checkFragmentGraphemes(t.Data); err != nil {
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

// fragmentTag is the placeholder element ParseWith replaces with a fragment.
const fragmentTag = "nthtml-fragment"

// fragmentPrefixes validates every IDPrefix up front, used or not, and returns
// the prefix to fragment name table. Two prefixes where one starts the other,
// equal ones included, are rejected, naming the later fragment in sorted name
// order.
func fragmentPrefixes(frags map[string]MathFragment) (map[string]string, error) {
	names := make([]string, 0, len(frags))
	for name := range frags {
		names = append(names, name)
	}
	sort.Strings(names)
	owner := make(map[string]string, len(frags))
	covered := map[string]bool{} // every prefix of every earlier prefix
	for _, name := range names {
		p := frags[name].IDPrefix
		if !validFragmentPrefix(p) {
			return nil, &FragmentError{Name: name, Err: fmt.Errorf("invalid id prefix %q", p)}
		}
		conflict := covered[p]
		for i := 1; i < len(p) && !conflict; i++ {
			_, conflict = owner[p[:i]]
		}
		if conflict {
			return nil, &FragmentError{Name: name, Err: fmt.Errorf("id prefix %q overlaps the id prefix of another fragment", p)}
		}
		owner[p] = name
		for i := 1; i <= len(p); i++ {
			covered[p[:i]] = true
		}
	}
	return owner, nil
}

// checkHostIDs fails if any host element, placeholders included, has an anchor
// name starting with a fragment's prefix. Fragment content is not host content.
func checkHostIDs(root *node, prefixes map[string]string) error {
	if len(prefixes) == 0 {
		return nil
	}
	var walk func(*node) error
	walk = func(n *node) error {
		// Every anchor name a host node answers to, not only its id attribute:
		// <a name> and the synthetic nthtml-control-N names are final by now.
		if id := anchorName(n); id != "" {
			for i := 1; i <= len(id) && i <= fragmentMaxPrefix; i++ {
				if name, ok := prefixes[id[:i]]; ok {
					return &FragmentError{Name: name, Err: fmt.Errorf("host anchor %q starts with the id prefix %q", id, id[:i])}
				}
			}
		}
		if n.fragmentHost {
			return nil
		}
		for _, c := range n.children {
			if err := walk(c); err != nil {
				return err
			}
		}
		return nil
	}
	return walk(root)
}

// checkPlaceholderContainers fails if a placeholder sits inside an element
// whose descendant text a consumer flattens into text nthtml draws as host
// chrome, unclipped: a Mermaid diagram source or a select's label. It runs on
// the finished tree, as pre > code.language-mermaid is known only once the pre
// is complete, and asks the predicates those consumers use.
func checkPlaceholderContainers(root *node) error {
	var walk func(n, container *node) error
	walk = func(n, container *node) error {
		if n.fragmentHost {
			if container == nil {
				return nil
			}
			what := "a select control's label"
			if isMermaidSource(container) {
				what = "a Mermaid diagram's source"
			}
			return &FragmentError{Name: n.attrs["name"], Err: fmt.Errorf("placeholder is inside %q, whose text is drawn as %s", container.tag, what)}
		}
		if container == nil && (isMermaidSource(n) || isSelectLabelSource(n)) {
			container = n
		}
		for _, c := range n.children {
			if err := walk(c, container); err != nil {
				return err
			}
		}
		return nil
	}
	return walk(root, nil)
}

// spliceFragment parses the fragment named by the placeholder n and makes its
// root the placeholder's only child. depth is the nesting depth of the first
// fragment element, in the units parseMathFragment checks.
func spliceFragment(ctx context.Context, n *node, frags map[string]MathFragment, used map[string]bool, b *parseBudget, depth int) error {
	n.fragmentHost = true
	name := n.attrs["name"]
	if name == "" {
		return &FragmentError{Err: errors.New("placeholder has no name")}
	}
	f, ok := frags[name]
	if !ok {
		return &FragmentError{Name: name, Err: errors.New("no fragment with this name was supplied")}
	}
	if used[name] {
		return &FragmentError{Name: name, Err: errors.New("fragment is used by more than one placeholder")}
	}
	used[name] = true
	root, err := parseMathFragment(ctx, name, f, b, depth)
	if err != nil {
		return err
	}
	root.parent = n
	n.children = []*node{root}
	return nil
}

// inMathContent reports whether any open element is in the MathML namespace,
// so HTML nested inside math integration points is still not host HTML content.
func inMathContent(stack []*node) bool {
	for _, n := range stack {
		if n.mathNS {
			return true
		}
	}
	return false
}
