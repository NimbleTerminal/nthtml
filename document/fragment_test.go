package document

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

func frag(t *testing.T, src string) (*node, error) {
	t.Helper()
	return parseMathFragment(context.Background(), "f", MathFragment{MathML: src, IDPrefix: "p-"}, &parseBudget{}, 0)
}

func walk(n *node, fn func(*node)) {
	fn(n)
	for _, c := range n.children {
		walk(c, fn)
	}
}

func mustFragError(t *testing.T, err error) *FragmentError {
	t.Helper()
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	var fe *FragmentError
	if !errors.As(err, &fe) {
		t.Fatalf("error %T %v is not a *FragmentError", err, err)
	}
	if !errors.Is(err, ErrFragment) {
		t.Fatalf("error %v does not satisfy ErrFragment", err)
	}
	if fe.Name != "f" {
		t.Fatalf("FragmentError.Name = %q, want f", fe.Name)
	}
	return fe
}

func TestFragmentAllowlistedTree(t *testing.T) {
	root, err := frag(t, `<math display="block"><mrow id="a"><mi>x</mi><mo>+</mo><mn>1</mn></mrow></math>`)
	if err != nil {
		t.Fatal(err)
	}
	if root.tag != "math" {
		t.Fatalf("root tag %q", root.tag)
	}
	var texts []string
	var mrow *node
	walk(root, func(n *node) {
		if n.fragment != "f" {
			t.Errorf("node %q/%q fragment = %q", n.tag, n.text, n.fragment)
		}
		if n.tag != "" && !n.mathNS {
			t.Errorf("element %q not mathNS", n.tag)
		}
		if n.tag == "mrow" {
			mrow = n
		}
		if n.tag == "" {
			texts = append(texts, n.text)
		}
	})
	if mrow == nil || len(mrow.attrs) != 1 || mrow.attrs["id"] != "p-a" {
		t.Fatalf("mrow attrs = %v", mrow)
	}
	if got := strings.Join(texts, "|"); got != "x|+|1" {
		t.Fatalf("texts = %q", got)
	}
	if root.attrs["display"] != "block" {
		t.Fatalf("root attrs = %v", root.attrs)
	}
}

func TestFragmentDropsStylingAttributes(t *testing.T) {
	bad := []string{"class", "style", "mathcolor", "mathbackground", "mathsize", "href", "name", "hidden", "popover", "intent", "onclick", "data-pos"}
	var attrs strings.Builder
	for _, a := range bad {
		attrs.WriteString(" " + a + `="v"`)
	}
	root, err := frag(t, `<math`+attrs.String()+`><mi mathvariant="bold"`+attrs.String()+`>x</mi></math>`)
	if err != nil {
		t.Fatal(err)
	}
	seenVariant := false
	walk(root, func(n *node) {
		for _, a := range bad {
			if _, ok := n.attrs[a]; ok {
				t.Errorf("%s kept attribute %s", n.tag, a)
			}
		}
		if n.tag == "mi" && n.attrs["mathvariant"] == "bold" {
			seenVariant = true
		}
	})
	if !seenVariant {
		t.Fatal("mathvariant was dropped")
	}
}

func TestFragmentRejectsDisallowedElements(t *testing.T) {
	cases := []struct{ tag, src string }{
		{"annotation", `<math><semantics><mi>x</mi><annotation encoding="text/plain">x</annotation></semantics></math>`},
		{"annotation-xml", `<math><semantics><mi>x</mi><annotation-xml encoding="text/html"><span>x</span></annotation-xml></semantics></math>`},
		{"maction", `<math><maction><mi>x</mi></maction></math>`},
		{"a", `<math><a href="https://example.com">x</a></math>`},
		{"mglyph", `<math><mi><mglyph src="x"></mglyph></mi></math>`},
		{"malignmark", `<math><mtext><malignmark></malignmark></mtext></math>`},
		{"svg", `<math><svg></svg></math>`},
		{"style", `<math><style>mi{color:red}</style></math>`},
		{"script", `<math><script>alert(1)</script></math>`},
		{"span", `<math><mtext><span>x</span></mtext></math>`},
		{"div", `<math><mrow><mrow><div>x</div></mrow></mrow></math>`},
		{"menclose", `<math><menclose>x</menclose></math>`},
	}
	for _, c := range cases {
		t.Run(c.tag, func(t *testing.T) {
			_, err := frag(t, c.src)
			fe := mustFragError(t, err)
			if !strings.Contains(fe.Error(), strconv.Quote(c.tag)) {
				t.Fatalf("message %q does not name %q", fe.Error(), c.tag)
			}
		})
	}
}

func TestFragmentRootRules(t *testing.T) {
	for _, src := range []string{
		"", "   ", "text<math></math>", "<mrow></mrow>", "<math></math><math></math>",
		"<math></math>trailing", "<math><mi>x</mi>", "<math><mi>x</mn></math>", "</math>",
		"<math></math></math>", "<math></mi></math>",
	} {
		if _, err := frag(t, src); err == nil {
			t.Errorf("%q: expected error", src)
		} else {
			mustFragError(t, err)
		}
	}
	for _, src := range []string{"<!-- c --> <math></math>\n", "<!doctype html><math></math>", "<math/>"} {
		if _, err := frag(t, src); err != nil {
			t.Errorf("%q: %v", src, err)
		}
	}
}

func TestFragmentIDRules(t *testing.T) {
	for _, id := range []string{"a b", "", "é", strings.Repeat("a", 129)} {
		_, err := frag(t, `<math><mi id="`+id+`">x</mi></math>`)
		mustFragError(t, err)
	}
	root, err := frag(t, `<math><mi id="a.b:c_d-1">x</mi></math>`)
	if err != nil {
		t.Fatal(err)
	}
	if got := root.children[0].attrs["id"]; got != "p-a.b:c_d-1" {
		t.Fatalf("id = %q", got)
	}
	if _, err := frag(t, `<math><mi id="`+strings.Repeat("a", 128)+`">x</mi></math>`); err != nil {
		t.Fatalf("128-char id: %v", err)
	}
	for _, prefix := range []string{"", "1x", "a b", strings.Repeat("a", 65)} {
		_, err := parseMathFragment(context.Background(), "f", MathFragment{MathML: `<math><mi id="a">x</mi></math>`, IDPrefix: prefix}, &parseBudget{}, 0)
		mustFragError(t, err)
	}
	root, err = parseMathFragment(context.Background(), "f", MathFragment{MathML: `<math><mi id="a">x</mi></math>`, IDPrefix: "g1--"}, &parseBudget{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := root.children[0].attrs["id"]; got != "g1--a" {
		t.Fatalf("id = %q", got)
	}
}

func TestFragmentTextRules(t *testing.T) {
	rejected := []string{
		"\x1b]8;;x\x07", "\x1b[31m", "\x00", "\x07", "\x7f", "\u0085", "‮", "⁦", "&#27;", "&#x202E;",
		"⁩", "‪", "\u009f", "\x0b", "\x1f",
	}
	accepted := []string{"⁡", "⁢", "‏", "؜", "a\tb\nc", "&lt;", "\f\r"}
	for _, tag := range []string{"mtext", "mi"} {
		for _, s := range rejected {
			_, err := frag(t, "<math><"+tag+">"+s+"</"+tag+"></math>")
			if err == nil {
				t.Errorf("<%s>%q accepted", tag, s)
				continue
			}
			mustFragError(t, err)
		}
		for _, s := range accepted {
			if _, err := frag(t, "<math><"+tag+">"+s+"</"+tag+"></math>"); err != nil {
				t.Errorf("<%s>%q rejected: %v", tag, s, err)
			}
		}
	}
	// Kept attribute values get the same check.
	for _, v := range []string{"a\x1bb", "&#x202E;", "\x9b2J", "\xff"} {
		_, err := frag(t, `<math><mi mathvariant="`+v+`">x</mi></math>`)
		mustFragError(t, err)
	}
	// A dropped attribute is never examined.
	if _, err := frag(t, "<math><mi class=\"a\x1bb\">x</mi></math>"); err != nil {
		t.Errorf("dropped attribute with control char rejected: %v", err)
	}
}

func TestFragmentDisplayOverride(t *testing.T) {
	run := func(src, display string) (*node, error) {
		return parseMathFragment(context.Background(), "f", MathFragment{MathML: src, IDPrefix: "p-", Display: display}, &parseBudget{}, 0)
	}
	root, err := run(`<math display="block"></math>`, "inline")
	if err != nil || root.attrs["display"] != "inline" {
		t.Fatalf("inline over block: %v %v", root, err)
	}
	root, err = run(`<math></math>`, "block")
	if err != nil || root.attrs["display"] != "block" {
		t.Fatalf("block over none: %v %v", root, err)
	}
	root, err = run(`<math display="block"></math>`, "")
	if err != nil || root.attrs["display"] != "block" {
		t.Fatalf("empty keeps source: %v %v", root, err)
	}
	_, err = run(`<math></math>`, "flex")
	mustFragError(t, err)
}

func TestFragmentCaseFolding(t *testing.T) {
	root, err := frag(t, `<MATH CLASS=x><MI ID=a>x</MI></MATH>`)
	if err != nil {
		t.Fatal(err)
	}
	if root.tag != "math" {
		t.Fatalf("root tag %q", root.tag)
	}
	if _, ok := root.attrs["class"]; ok {
		t.Fatal("class kept")
	}
	mi := root.children[0]
	if mi.tag != "mi" || mi.attrs["id"] != "p-a" {
		t.Fatalf("mi = %q %v", mi.tag, mi.attrs)
	}
}

func TestFragmentLimits(t *testing.T) {
	ten := "<math>" + strings.Repeat("<mi>x</mi>", 9) + "</math>"
	deep := strings.Repeat("<mrow>", 10) + strings.Repeat("</mrow>", 10)
	cases := []struct {
		name string
		src  string
		l    Limits
	}{
		{"nodes", ten, Limits{Nodes: 5}},
		{"depth", "<math>" + deep + "</math>", Limits{Depth: 5}},
		{"bytes", ten, Limits{Bytes: 20}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := parseMathFragment(context.Background(), "f", MathFragment{MathML: c.src, IDPrefix: "p-"}, &parseBudget{limits: c.l}, 0)
			mustFragError(t, err)
			if !errors.Is(err, ErrLimit) {
				t.Fatalf("not an ErrLimit: %v", err)
			}
		})
	}
	// The placeholder's depth counts against the budget, root at depth+1.
	b := &parseBudget{limits: Limits{Depth: 3}}
	if _, err := parseMathFragment(context.Background(), "f", MathFragment{MathML: "<math><mi>x</mi></math>", IDPrefix: "p-"}, b, 1); err != nil {
		t.Fatalf("depth 3 at placeholder depth 1: %v", err)
	}
	b = &parseBudget{limits: Limits{Depth: 3}}
	if _, err := parseMathFragment(context.Background(), "f", MathFragment{MathML: "<math><mi>x</mi></math>", IDPrefix: "p-"}, b, 2); !errors.Is(err, ErrLimit) {
		t.Fatalf("placeholder depth 2 should exceed Depth 3: %v", err)
	}
	// Totals are shared across fragments through the budget.
	b = &parseBudget{limits: Limits{Nodes: 5}}
	one := MathFragment{MathML: "<math><mi>x</mi></math>", IDPrefix: "p-"}
	if _, err := parseMathFragment(context.Background(), "f", one, b, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := parseMathFragment(context.Background(), "f", one, b, 0); !errors.Is(err, ErrLimit) {
		t.Fatalf("shared node budget not enforced: %v", err)
	}
}

func TestFragmentContextCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := parseMathFragment(ctx, "f", MathFragment{MathML: "<math></math>", IDPrefix: "p-"}, &parseBudget{}, 0)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
}

func TestFragmentErrorUnwrap(t *testing.T) {
	cause := errors.New("boom")
	err := error(&FragmentError{Name: "n", Err: cause})
	if !errors.Is(err, ErrFragment) || !errors.Is(err, cause) {
		t.Fatal("Is/Unwrap")
	}
	if !strings.Contains(err.Error(), "n") || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("message %q", err.Error())
	}
}

func TestFragmentErrorMessagesAreTerminalSafe(t *testing.T) {
	hostile := []string{
		"<math><m\x1b]8;;https://evil\x07></math>",
		"<math></m\x1b[2J></math>",
		"<math><mi></m\x07i></mi></math>",
		"<m\x1b[31m></m\x1b[31m>",
		"<math></m\x9b2J>",
		"<math><m\x9d8;;x\x9c></math>",
		"<math><m\u202eab></math>",
		"<math><m\u2066ab/></math>",
		"<math></m\xff></math>",
		"<math><mi id=\"\x1b]8;;x\x07\">x</mi></math>",
		"<math><mi id=\"\x9b2J\">x</mi></math>",
		"<math><mi id=\"a\u202eb\">x</mi></math>",
		"<math><mi mathvariant=\"\x1b[2J\">x</mi></math>",
		"<math><mi mathvariant=\"\x9b2J\">x</mi></math>",
		"<math><mi dir=\"a\u2067b\">x</mi></math>",
		"<math><mi>\x1b[2J</mi></math>",
		"<math><mi>\x9b2J</mi></math>",
		"<math></math>\x1b[2J",
		"<math><mi>x</mi></math><m\x1b[2J>",
	}
	for _, src := range hostile {
		_, err := frag(t, src)
		if err == nil {
			t.Errorf("%q accepted", src)
			continue
		}
		mustFragError(t, err)
		msg := err.Error()
		if !utf8.ValidString(msg) {
			t.Errorf("%q: message %q is not valid UTF-8", src, msg)
		}
		for _, r := range msg {
			if rejectedFragmentRune(r) {
				t.Errorf("%q: message %q contains U+%04X", src, msg, r)
			}
		}
	}
	for _, prefix := range []string{"\x1b[2J", "a\x9bb", "a\u202eb"} {
		_, err := parseMathFragment(context.Background(), "f", MathFragment{MathML: "<math></math>", IDPrefix: prefix}, &parseBudget{}, 0)
		if err == nil {
			t.Errorf("prefix %q accepted", prefix)
			continue
		}
		for _, r := range err.Error() {
			if rejectedFragmentRune(r) || r == utf8.RuneError {
				t.Errorf("prefix %q: message %q contains U+%04X", prefix, err.Error(), r)
			}
		}
	}
	_, err := parseMathFragment(context.Background(), "f", MathFragment{MathML: "<math></math>", IDPrefix: "p-", Display: "\x1b[2J"}, &parseBudget{}, 0)
	if err == nil || strings.ContainsRune(err.Error(), 0x1b) {
		t.Errorf("display message %v", err)
	}
}

// A fragment's text cannot join a grapheme with host text beside it: a text
// node may not start with a character that extends the grapheme before it,
// start or end with a joiner, or hold a regional indicator, which pairs with
// one next to it. Inside its own text a fragment combines as usual.
func TestFragmentTextGraphemeEdges(t *testing.T) {
	rejected := []string{
		"&#x338;SPOOF",   // combining long solidus overlay (Mn)
		" &#x338;SPOOF ", // ... after whitespace the renderers trim
		"&#x20DD;",       // combining enclosing circle (Me)
		"&#x903;x",       // Devanagari sign visarga (Mc)
		"&#xFE0F;",       // variation selector 16
		"&#xE0100;x",     // variation selector 17
		"&#x1F3FD;",      // emoji modifier
		"&#x200D;💻",      // zero width joiner first
		"👩&#x200D;",      // ... and last
		"🇸",              // regional indicator
		"x🇺🇸y",           // ... anywhere
		"&#x200C;x",      // zero width non-joiner (Grapheme_Extend)
		"&#xE0041;",      // tag character (Grapheme_Extend)
		"&#xFF9E;",       // halfwidth katakana voiced sound mark (Grapheme_Extend)
		"&#x0E33;",       // Thai sara am (SpacingMark)
		"&#x11A8;",       // Hangul trailing consonant jamo, joins a syllable before it
		"&#x1161;",       // Hangul vowel jamo
		"x&#x1100;",      // Hangul leading consonant jamo last, joins a syllable after it
		"x&#x600;",       // Arabic number sign last (Prepend)
	}
	accepted := []string{
		"a&#x338;", "e&#x301;", "x&#xFE0E;", "👍🏽", "👩&#x200D;💻", "  x  ", "가", "&#x1100;&#x1161;x", "&#x600;1",
	}
	for _, tag := range []string{"mtext", "mi", "mo", "ms"} {
		for _, s := range rejected {
			_, err := frag(t, "<math><"+tag+">"+s+"</"+tag+"></math>")
			if err == nil {
				t.Errorf("<%s>%q accepted", tag, s)
				continue
			}
			mustFragError(t, err)
		}
		for _, s := range accepted {
			if _, err := frag(t, "<math><"+tag+">"+s+"</"+tag+"></math>"); err != nil {
				t.Errorf("<%s>%q rejected: %v", tag, s, err)
			}
		}
	}
	// ms quotes are shown as text at the token's edges.
	for _, a := range []string{`lquote="&#x338;"`, `rquote="&#x200D;"`, `lquote="🇺"`} {
		_, err := frag(t, `<math><ms `+a+`>x</ms></math>`)
		if err == nil {
			t.Errorf("<ms %s> accepted", a)
			continue
		}
		mustFragError(t, err)
	}
	if _, err := frag(t, `<math><ms lquote="«" rquote="»">x</ms></math>`); err != nil {
		t.Errorf("ordinary ms quotes rejected: %v", err)
	}

	// The repro: a combining mark after host text is refused by ParseWith.
	_, err := parseWith(`<p>verified`+ttyPlaceholder+`</p>`, goalFragments(`<math><mtext id="s">&#x338;SPOOF</mtext></math>`), Limits{})
	wantFragmentError(t, err, "goal")
}
