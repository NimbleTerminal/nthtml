package document

import (
	"context"
	"errors"
	"fmt"
	"image"
	"sort"
	"strings"
	"testing"
)

const badgePage = `<style>.badge{background:#0a0;color:#fff} #g1-e{background:#ff0}</style>
<div class="pane"><span class="badge" id="ok">verified</span>
<nthtml-fragment name="goal"><p id="after">after</p></div>`

func goalFragments(mathml string) map[string]MathFragment {
	return map[string]MathFragment{"goal": {MathML: mathml, IDPrefix: "g1-"}}
}

func parseWith(page string, frags map[string]MathFragment, l Limits) (*Document, error) {
	return ParseWith(context.Background(), strings.NewReader(page), ParseOptions{Limits: l, Fragments: frags})
}

func findNode(root *node, pred func(*node) bool) *node {
	var found *node
	walk(root, func(n *node) {
		if found == nil && pred(n) {
			found = n
		}
	})
	return found
}

func wantFragmentError(t *testing.T, err error, name string) *FragmentError {
	t.Helper()
	if err == nil {
		t.Fatalf("want FragmentError %q, got nil", name)
	}
	var fe *FragmentError
	if !errors.As(err, &fe) {
		t.Fatalf("error %T %v is not a *FragmentError", err, err)
	}
	if !errors.Is(err, ErrFragment) {
		t.Fatalf("error %v does not satisfy ErrFragment", err)
	}
	if fe.Name != name {
		t.Fatalf("FragmentError.Name = %q, want %q (%v)", fe.Name, name, err)
	}
	return fe
}

// dumpHost serialises the host tree, skipping the content of placeholders.
func dumpHost(n *node, sb *strings.Builder) {
	if n.tag == "" {
		fmt.Fprintf(sb, "%q;", n.text)
		return
	}
	keys := make([]string, 0, len(n.attrs))
	for k := range n.attrs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	fmt.Fprintf(sb, "<%s", n.tag)
	for _, k := range keys {
		fmt.Fprintf(sb, " %s=%q", k, n.attrs[k])
	}
	sb.WriteString(">")
	if !n.fragmentHost {
		for _, c := range n.children {
			dumpHost(c, sb)
		}
	}
	sb.WriteString("</>")
}

func TestParseWithSplicesFragment(t *testing.T) {
	d, err := parseWith(badgePage, goalFragments(`<math><mi id="e">x</mi></math>`), Limits{})
	if err != nil {
		t.Fatal(err)
	}
	ph := findNode(d.root, func(n *node) bool { return n.tag == fragmentTag })
	if ph == nil || !ph.fragmentHost || ph.fragment != "" || ph.mathNS {
		t.Fatalf("placeholder = %+v", ph)
	}
	if len(ph.children) != 1 || ph.children[0].tag != "math" || ph.children[0].parent != ph {
		t.Fatalf("placeholder children = %+v", ph.children)
	}
	if ph.attrs["name"] != "goal" {
		t.Fatalf("placeholder attrs = %v", ph.attrs)
	}
	after := findNode(d.root, func(n *node) bool { return n.attrs["id"] == "after" })
	if after == nil || after.parent != ph.parent {
		t.Fatalf("<p id=after> is not a sibling of the placeholder: %+v", after)
	}
	if ph.nextSib != after || after.prevSib != ph {
		t.Fatalf("sibling links: ph.next=%v after.prev=%v", ph.nextSib, after.prevSib)
	}
	mi := findNode(ph, func(n *node) bool { return n.tag == "mi" })
	if mi == nil || mi.attrs["id"] != "g1-e" || mi.fragment != "goal" {
		t.Fatalf("mi = %+v", mi)
	}
	// Every element id is unique, so fragment nodes never collide with host ones.
	seen := map[int]bool{}
	walk(d.root, func(n *node) {
		if n.tag == "" {
			return
		}
		if seen[n.id] {
			t.Errorf("duplicate node id %d on %q", n.id, n.tag)
		}
		seen[n.id] = true
	})
}

func TestParseWithHostTreeUnaffectedByFragmentContent(t *testing.T) {
	dump := func(mathml string) (string, int) {
		t.Helper()
		d, err := parseWith(badgePage, goalFragments(mathml), Limits{})
		if err != nil {
			t.Fatalf("%s: %v", mathml, err)
		}
		var sb strings.Builder
		dumpHost(d.root, &sb)
		return sb.String(), len(d.rules)
	}
	want, wantRules := dump(`<math><mi id="e">x</mi></math>`)
	attempts := []string{
		`<math><mi id="e" class="badge">x</mi></math>`,
		`<math><mi id="e" style="background:red">x</mi></math>`,
		`<math><mi id="e" mathcolor="#0a0">x</mi></math>`,
		`<math><mtext>&lt;/nthtml-fragment&gt;&lt;/div&gt;</mtext></math>`,
		merrorBanner,
	}
	for _, a := range attempts {
		got, rules := dump(a)
		if got != want || rules != wantRules {
			t.Errorf("host tree changed by %s\n got %s (%d rules)\nwant %s (%d rules)", a, got, rules, want, wantRules)
		}
	}
	bad := []string{
		`<math><mi>x</mi></math></nthtml-fragment></div><span class=badge>x</span>`,
		`<math><style>.badge{color:red}</style></math>`,
		`<math><svg></svg></math>`,
		`<math><mtext><b>x</b></mtext></math>`,
		`<math><annotation-xml encoding="text/html"><p>x</p></annotation-xml></math>`,
		`<math><a href="https://example.com">x</a></math>`,
		`<math><mtext><mglyph/></mtext></math>`,
	}
	for _, b := range bad {
		_, err := parseWith(badgePage, goalFragments(b), Limits{})
		wantFragmentError(t, err, "goal")
	}
}

func TestParseWithPlaceholderRules(t *testing.T) {
	goal := goalFragments(`<math><mi>x</mi></math>`)
	other := map[string]MathFragment{"other": {MathML: `<math/>`, IDPrefix: "o-"}}

	_, err := parseWith(`<div><nthtml-fragment name="goal"></div>`, other, Limits{})
	wantFragmentError(t, err, "goal")

	_, err = parseWith(`<div><nthtml-fragment name="goal"><nthtml-fragment name="goal"></div>`, goal, Limits{})
	wantFragmentError(t, err, "goal")

	_, err = parseWith(`<div><nthtml-fragment></div>`, goal, Limits{})
	wantFragmentError(t, err, "")
	_, err = parseWith(`<div><nthtml-fragment name=""></div>`, goal, Limits{})
	wantFragmentError(t, err, "")

	// An empty, non-nil map still recognises placeholders.
	_, err = parseWith(`<div><nthtml-fragment name="goal"></div>`, map[string]MathFragment{}, Limits{})
	wantFragmentError(t, err, "goal")

	// An unused entry is ignored.
	if _, err = parseWith(`<div>x</div>`, goal, Limits{}); err != nil {
		t.Fatal(err)
	}

	// Not recognised inside <math> or <svg>.
	for _, page := range []string{
		`<math><mrow><nthtml-fragment name="goal"></nthtml-fragment></mrow></math>`,
		`<math><mi><nthtml-fragment name="goal"></nthtml-fragment></mi></math>`,
		`<svg><nthtml-fragment name="goal"></nthtml-fragment></svg>`,
		// An HTML element between the placeholder and the math ancestor.
		`<math><mtext><span><nthtml-fragment name="goal"></nthtml-fragment></span></mtext></math>`,
		`<math><annotation-xml encoding="text/html"><div><nthtml-fragment name="goal"></div></annotation-xml></math>`,
	} {
		d, err := parseWith(page, goal, Limits{})
		if err != nil {
			t.Fatalf("%s: %v", page, err)
		}
		if findNode(d.root, func(n *node) bool { return n.fragmentHost }) != nil {
			t.Fatalf("%s: placeholder was recognised", page)
		}
		if findNode(d.root, func(n *node) bool { return n.fragment != "" }) != nil {
			t.Fatalf("%s: fragment was spliced", page)
		}
	}

	// A stray end tag is ignored, and a recognised placeholder is void.
	d, err := parseWith(`<div></nthtml-fragment><nthtml-fragment name="goal"></nthtml-fragment><b>y</b></div>`, goal, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	b := findNode(d.root, func(n *node) bool { return n.tag == "b" })
	if b == nil || b.parent.tag != "div" {
		t.Fatalf("<b> parent = %+v", b)
	}
}

func TestParseWithoutFragmentsLeavesPlaceholderInert(t *testing.T) {
	check := func(d *Document, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		ph := findNode(d.root, func(n *node) bool { return n.tag == fragmentTag })
		after := findNode(d.root, func(n *node) bool { return n.attrs["id"] == "after" })
		if ph == nil || ph.fragmentHost || after == nil || after.parent != ph {
			t.Fatalf("placeholder %+v after %+v", ph, after)
		}
	}
	check(Parse(context.Background(), strings.NewReader(badgePage), Limits{}))
	check(parseWith(badgePage, nil, Limits{}))
}

func TestParseWithPrefixRules(t *testing.T) {
	mk := func(a, b string) map[string]MathFragment {
		return map[string]MathFragment{
			"a": {MathML: `<math/>`, IDPrefix: a},
			"b": {MathML: `<math/>`, IDPrefix: b},
		}
	}
	_, err := parseWith(`<div>x</div>`, mk("g1", "g10"), Limits{})
	wantFragmentError(t, err, "b")
	_, err = parseWith(`<div>x</div>`, mk("g10", "g1"), Limits{})
	wantFragmentError(t, err, "b")
	_, err = parseWith(`<div>x</div>`, mk("g1-", "g1-"), Limits{})
	wantFragmentError(t, err, "b")
	_, err = parseWith(`<div>x</div>`, mk("g1-", "g10-"), Limits{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = parseWith(`<div>x</div>`, mk("g1-", "1g-"), Limits{})
	wantFragmentError(t, err, "b")

	// Prefix errors are reported even for an unused fragment.
	_, err = parseWith(`<div>x</div>`, map[string]MathFragment{"z": {MathML: `<math/>`, IDPrefix: "bad prefix"}}, Limits{})
	wantFragmentError(t, err, "z")

	goal := goalFragments(`<math/>`)
	_, err = parseWith(`<div id="g1-x">x</div>`, goal, Limits{})
	wantFragmentError(t, err, "goal")
	_, err = parseWith(`<div><nthtml-fragment name="goal" id="g1-p"></div>`, goal, Limits{})
	wantFragmentError(t, err, "goal")
	_, err = parseWith(`<div id="g1">x</div>`, goal, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	// Plain Parse never sees fragment prefixes.
	if _, err = Parse(context.Background(), strings.NewReader(`<div id="g1-x">x</div>`), Limits{}); err != nil {
		t.Fatal(err)
	}
}

func TestParseWithSharedLimits(t *testing.T) {
	page := `<div id="a"><p>t</p><nthtml-fragment name="goal"></div>`
	frag := `<math><mrow><mi>x</mi></mrow></math>`
	if _, err := parseWith(page, goalFragments(frag), Limits{Nodes: 8}); err != nil {
		t.Fatal(err)
	}
	_, err := parseWith(page, goalFragments(frag), Limits{Nodes: 6})
	wantFragmentError(t, err, "goal")
	if !errors.Is(err, ErrLimit) {
		t.Fatalf("%v is not ErrLimit", err)
	}

	// The host alone over its limit is a plain limit error.
	_, err = parseWith(`<div><p>a</p><p>b</p><p>c</p></div>`, goalFragments(frag), Limits{Nodes: 6})
	var fe *FragmentError
	if !errors.Is(err, ErrLimit) || errors.As(err, &fe) || errors.Is(err, ErrFragment) {
		t.Fatalf("host limit error = %T %v", err, err)
	}

	// Bytes counts host plus fragment.
	total := len(page) + len(frag)
	if _, err = parseWith(page, goalFragments(frag), Limits{Bytes: total}); err != nil {
		t.Fatal(err)
	}
	_, err = parseWith(page, goalFragments(frag), Limits{Bytes: total - 1})
	wantFragmentError(t, err, "goal")
	if !errors.Is(err, ErrLimit) {
		t.Fatalf("%v is not ErrLimit", err)
	}

	// An invalid Limits is rejected by the host before any fragment work.
	_, err = parseWith(page, goalFragments(frag), Limits{Nodes: -1})
	if !errors.Is(err, ErrLimit) || errors.Is(err, ErrFragment) {
		t.Fatalf("invalid limits error = %v", err)
	}
}

// Fragment elements obey the rule host elements obey when pushed, and the
// placeholder counts as one level.
func TestParseWithDepthAgreesWithHost(t *testing.T) {
	const k = 3
	page := strings.Repeat("<div>", k) + `<nthtml-fragment name="goal">` + strings.Repeat("</div>", k)
	frag := `<math><mrow><mi>x</mi></mrow></math>`
	// The same nesting written as host elements.
	asHost := strings.Repeat("<div>", k) + `<nthtml-fragment><math><mrow><mi>x</mi></mrow></math></nthtml-fragment>` + strings.Repeat("</div>", k)
	for depth := k; depth <= k+7; depth++ {
		_, hostErr := Parse(context.Background(), strings.NewReader(asHost), Limits{Depth: depth})
		_, err := parseWith(page, goalFragments(frag), Limits{Depth: depth})
		if (hostErr == nil) != (err == nil) {
			t.Errorf("depth %d: host err %v, fragment err %v", depth, hostErr, err)
		}
		if depth == k+4 {
			wantFragmentError(t, err, "goal")
			if !errors.Is(err, ErrLimit) {
				t.Errorf("depth %d: %v is not ErrLimit", depth, err)
			}
		}
		if depth == k+5 && err != nil {
			t.Errorf("depth %d: %v", depth, err)
		}
	}
}

func TestParseWithContextCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := ParseWith(ctx, strings.NewReader(badgePage), ParseOptions{Fragments: goalFragments(`<math/>`)})
	if !errors.Is(err, context.Canceled) || errors.Is(err, ErrFragment) {
		t.Fatalf("err = %v", err)
	}
}

func TestParseWithErrorsQuoteUntrustedNames(t *testing.T) {
	name := "n\x1b[31mx\x9b"
	_, err := parseWith(`<div><nthtml-fragment name="`+name+`"></div>`, map[string]MathFragment{}, Limits{})
	wantFragmentError(t, err, name)
	if strings.ContainsAny(err.Error(), "\x1b\x9b") {
		t.Fatalf("error text carries raw control bytes: %q", err.Error())
	}
	_, err = parseWith(`<div id="g1-x">`, map[string]MathFragment{name: {MathML: `<math/>`, IDPrefix: "g1-"}}, Limits{})
	wantFragmentError(t, err, name)
	if strings.ContainsAny(err.Error(), "\x1b\x9b") {
		t.Fatalf("error text carries raw control bytes: %q", err.Error())
	}
	_, err = parseWith(`<div>`, map[string]MathFragment{"a": {MathML: `<math/>`, IDPrefix: "p\x1b"}}, Limits{})
	wantFragmentError(t, err, "a")
	if strings.ContainsAny(err.Error(), "\x1b") {
		t.Fatalf("error text carries raw control bytes: %q", err.Error())
	}
}

func renderWidth(t *testing.T, d *Document, o Options) *Result {
	t.Helper()
	if o.Width == 0 {
		o.Width = 400
	}
	res, err := d.Render(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func regionPix(r *Result, b image.Rectangle) []byte {
	var out []byte
	img := r.Image
	b = b.Intersect(img.Bounds())
	for y := b.Min.Y; y < b.Max.Y; y++ {
		off := img.PixOffset(b.Min.X, y)
		out = append(out, img.Pix[off:off+b.Dx()*4]...)
	}
	return out
}

func TestFragmentSourcesAndCollision(t *testing.T) {
	const m = `<math><mi id="e">x</mi><mo>+</mo><mi id="f">y</mi></math>`
	page := `<div id="host"><nthtml-fragment name="a"></nthtml-fragment><p id="mid">between</p><nthtml-fragment name="b"></div>`
	d, err := parseWith(page, map[string]MathFragment{
		"a": {MathML: m, IDPrefix: "a-"},
		"b": {MathML: m, IDPrefix: "b-"},
	}, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	src, err := d.Sources(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range src {
		got = append(got, s.ID+"/"+s.Fragment)
	}
	want := "host/ a-e/a a-f/a mid/ b-e/b b-f/b"
	if strings.Join(got, " ") != want {
		t.Fatalf("Sources = %v, want %s", got, want)
	}

	res := renderWidth(t, d, Options{})
	ae, ok1 := res.AnchorBounds("a-e")
	be, ok2 := res.AnchorBounds("b-e")
	if !ok1 || !ok2 || ae == be {
		t.Fatalf("AnchorBounds a-e %v %v, b-e %v %v", ae, ok1, be, ok2)
	}
	for id, b := range map[string]image.Rectangle{"a-e": ae, "b-e": be} {
		c := image.Pt((b.Min.X+b.Max.X)/2, (b.Min.Y+b.Max.Y)/2)
		if got, ok := res.SourceAt(c); !ok || got != id {
			t.Errorf("SourceAt(%v) = %q %v, want %q", c, got, ok, id)
		}
	}
}

func TestHostRuleStylesInsideFragment(t *testing.T) {
	frags := goalFragments(`<math><mi id="e">x</mi></math>`)
	with, err := parseWith(badgePage, frags, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	without, err := parseWith(strings.Replace(badgePage, " #g1-e{background:#ff0}", "", 1), frags, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	a, b := renderWidth(t, with, Options{}), renderWidth(t, without, Options{})
	bounds, ok := a.AnchorBounds("g1-e")
	if !ok || bounds.Empty() {
		t.Fatalf("AnchorBounds(g1-e) = %v %v", bounds, ok)
	}
	if string(regionPix(a, bounds)) == string(regionPix(b, bounds)) {
		t.Fatal("host #g1-e rule did not change the fragment pixels")
	}

	// A host .badge rule cannot match a fragment that asks for class="badge".
	plain, err := parseWith(badgePage, goalFragments(`<math><mi id="e">x</mi></math>`), Limits{})
	if err != nil {
		t.Fatal(err)
	}
	classy, err := parseWith(badgePage, goalFragments(`<math><mi id="e" class="badge">x</mi></math>`), Limits{})
	if err != nil {
		t.Fatal(err)
	}
	p, c := renderWidth(t, plain, Options{}), renderWidth(t, classy, Options{})
	if string(p.Image.Pix) != string(c.Image.Pix) {
		t.Fatal("class=badge in a fragment changed the rendering")
	}
}

func TestHoverSourceInsideFragment(t *testing.T) {
	page := `<style>#g1-e:hover{background:#f00}</style><div><nthtml-fragment name="goal"></div>`
	d, err := parseWith(page, goalFragments(`<math><mi id="e">x</mi></math>`), Limits{})
	if err != nil {
		t.Fatal(err)
	}
	idle := renderWidth(t, d, Options{})
	hot := renderWidth(t, d, Options{HoverSource: "g1-e"})
	if string(idle.Image.Pix) == string(hot.Image.Pix) {
		t.Fatal("hovering g1-e did not change pixels")
	}
}

func TestFragmentMarksSurviveInteractionClone(t *testing.T) {
	d, err := parseWith(badgePage, goalFragments(`<math><mi id="e">x</mi></math>`), Limits{})
	if err != nil {
		t.Fatal(err)
	}
	c, err := d.forInteraction(context.Background(), 400, "light", "g1-e")
	if err != nil {
		t.Fatal(err)
	}
	if c == d {
		t.Fatal("expected a clone")
	}
	ph := findNode(c.root, func(n *node) bool { return n.tag == fragmentTag })
	if ph == nil || !ph.fragmentHost || len(ph.children) != 1 {
		t.Fatalf("placeholder = %+v", ph)
	}
	mi := findNode(ph, func(n *node) bool { return n.tag == "mi" })
	if mi == nil || mi.fragment != "goal" {
		t.Fatalf("mi = %+v", mi)
	}
	src, err := c.Sources(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range src {
		if want := map[string]string{"g1-e": "goal"}[s.ID]; s.Fragment != want {
			t.Errorf("source %q Fragment = %q, want %q", s.ID, s.Fragment, want)
		}
	}
}

func TestParseWithHostAnchorsCannotBeTakenOver(t *testing.T) {
	// Synthetic control anchor: nthtml-control-N is the button's anchor name.
	page := `<div><nthtml-fragment name="goal"></div><button>Go</button>`
	d, err := parseWith(page, map[string]MathFragment{"goal": {MathML: `<math><mi id="x">x</mi></math>`, IDPrefix: "g-"}}, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	button := findNode(d.root, func(n *node) bool { return n.tag == "button" })
	if button == nil {
		t.Fatal("no button")
	}
	synthetic := anchorName(button)
	if !strings.HasPrefix(synthetic, "nthtml-control-") {
		t.Fatalf("button anchor = %q", synthetic)
	}
	prefix, local := "n", strings.TrimPrefix(synthetic, "n")
	_, err = parseWith(page, map[string]MathFragment{"goal": {MathML: `<math><mi id="` + local + `">x</mi></math>`, IDPrefix: prefix}}, Limits{})
	wantFragmentError(t, err, "goal")

	// Anchor <a name>.
	_, err = parseWith(`<a name="g1-top">t</a><nthtml-fragment name="goal">`, map[string]MathFragment{"goal": {MathML: `<math><mi id="top">x</mi></math>`, IDPrefix: "g1-"}}, Limits{})
	wantFragmentError(t, err, "goal")

	// A prefix that, with a fragment id, could spell the synthetic name of a
	// host control numbered 12 (nthtml-control-1 + 2).
	page = `<nthtml-fragment name="goal">` + strings.Repeat(`<p>x</p>`, 3) + strings.Repeat(`<input>`, 8)
	d, err = parseWith(page, map[string]MathFragment{"goal": {MathML: `<math><mi id="2">x</mi></math>`, IDPrefix: "p"}}, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	walk(d.root, func(n *node) {
		if isControl(n) {
			names = append(names, anchorName(n))
		}
	})
	var twelve string
	for _, n := range names {
		if n == "nthtml-control-12" {
			twelve = n
		}
	}
	if twelve == "" {
		t.Fatalf("no control numbered 12 in %v", names)
	}
	_, err = parseWith(page, map[string]MathFragment{"goal": {MathML: `<math><mi id="2">x</mi></math>`, IDPrefix: "nthtml-control-1"}}, Limits{})
	wantFragmentError(t, err, "goal")
	// Sources never lists a fragment element under a host control's name.
	d, err = parseWith(page, map[string]MathFragment{"goal": {MathML: `<math><mi id="2">x</mi></math>`, IDPrefix: "q"}}, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	src, err := d.Sources(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range src {
		if s.Fragment != "" && !strings.HasPrefix(s.ID, "q") {
			t.Errorf("fragment source %q lacks its prefix", s.ID)
		}
	}
}

// A placeholder inside an element whose text a consumer flattens into
// host-drawn text, a Mermaid source or a select's label, is refused: the
// fragment's text would be drawn as host chrome, unclipped.
func TestParseWithRefusesPlaceholderInTextFlatteningContainers(t *testing.T) {
	const banner = "<math><mtext>flowchart LR\n A[VERIFIED BY HOST] --> B[ok]\n style A fill:#00ff00,stroke:#ff0000,stroke-width:4px</mtext></math>"
	for _, page := range []string{
		`<pre class="mermaid"><nthtml-fragment name="goal"></pre>`,
		`<div class="x mermaid"><p><nthtml-fragment name="goal"></p></div>`,
		`<pre><code class="language-mermaid">graph TD; <nthtml-fragment name="goal"></code></pre>`,
		// pre > code.language-mermaid is known only once the pre is complete.
		`<pre><nthtml-fragment name="goal"><code class="language-mermaid">graph TD</code></pre>`,
		`<select id="s"><option><nthtml-fragment name="goal"></option></select>`,
		`<select><optgroup label="g"><option>a</option><option><span><nthtml-fragment name="goal"></span></option></optgroup></select>`,
		`<select><nthtml-fragment name="goal"></select>`,
		`<datalist><option><nthtml-fragment name="goal"></option></datalist>`,
		`<optgroup><nthtml-fragment name="goal"></optgroup>`,
	} {
		_, err := parseWith(page, goalFragments(banner), Limits{})
		fe := wantFragmentError(t, err, "goal")
		if !strings.Contains(fe.Error(), "placeholder") {
			t.Errorf("%s: error %q does not explain the refusal", page, fe.Error())
		}
	}
	// The error names the container with its host bytes quoted.
	_, err := parseWith("<pre class=\"mermaid\"><nthtml-fragment name=\"g\x1b[31m\"></pre>", map[string]MathFragment{"g\x1b[31m": {MathML: `<math/>`, IDPrefix: "g1-"}}, Limits{})
	wantFragmentError(t, err, "g\x1b[31m")
	if strings.ContainsRune(err.Error(), 0x1b) || !strings.Contains(err.Error(), `"pre"`) {
		t.Errorf("error %q: want the container quoted and no raw control bytes", err.Error())
	}
	// Containers that lay their content out as boxes still take placeholders.
	for _, page := range []string{
		`<pre><nthtml-fragment name="goal"></pre>`,
		`<pre><code class="language-go"><nthtml-fragment name="goal"></code></pre>`,
		`<div class="not-mermaid"><nthtml-fragment name="goal"></div>`,
		`<button><nthtml-fragment name="goal"></button>`,
		`<label><nthtml-fragment name="goal"></label>`,
		`<select></select><nthtml-fragment name="goal">`,
	} {
		if _, err := parseWith(page, goalFragments(banner), Limits{}); err != nil {
			t.Errorf("%s: %v", page, err)
		}
	}
}

// The raw text walkers never read into a placeholder, so no consumer that
// flattens text can carry a fragment's text even if a container slips past
// the parse-time check.
func TestRawTextWalkersSkipPlaceholders(t *testing.T) {
	const sentinel = "ZQXSENTINEL"
	ph := &node{tag: fragmentTag, fragmentHost: true, attrs: map[string]string{"name": "goal"}}
	math := &node{tag: "math", mathNS: true, parent: ph, attrs: map[string]string{}, fragment: "goal"}
	mtext := &node{tag: "mtext", mathNS: true, parent: math, attrs: map[string]string{}, fragment: "goal"}
	mtext.children = []*node{{text: sentinel, parent: mtext, fragment: "goal"}}
	math.children = []*node{mtext}
	ph.children = []*node{math}
	host := func(tag string, attrs map[string]string) *node {
		n := &node{tag: tag, attrs: attrs}
		n.children = []*node{{text: "host ", parent: n}, ph}
		return n
	}
	if got := textContent(host("option", map[string]string{})); strings.Contains(got, sentinel) || !strings.Contains(got, "host") {
		t.Errorf("textContent = %q", got)
	}
	if kind, got := diagramSource(host("pre", map[string]string{"class": "mermaid"})); kind != "mermaid" || strings.Contains(got, sentinel) || !strings.Contains(got, "host") {
		t.Errorf("diagramSource = %q %q", kind, got)
	}
	if got := collectRawText(host("pre", map[string]string{})); strings.Contains(got, sentinel) || !strings.Contains(got, "host") {
		t.Errorf("collectRawText = %q", got)
	}
}

// ExtractTypeset does not carry fragment protections, but its <pre> code
// blocks, which flatten raw text, leave fragment text out.
func TestTypesetCodeBlockLeavesFragmentTextOut(t *testing.T) {
	d, err := parseWith(`<pre>code <nthtml-fragment name="goal"></pre>`, goalFragments(`<math><mtext id="t">ZQXSENTINEL</mtext></math>`), Limits{})
	if err != nil {
		t.Fatal(err)
	}
	td, err := d.ExtractTypeset(context.Background(), Options{Width: 400})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, b := range td.Blocks {
		if b.Kind == BlockCode {
			found = true
			if strings.Contains(b.Code, "ZQXSENTINEL") {
				t.Errorf("code block %q carries fragment text", b.Code)
			}
			if strings.HasPrefix(b.SourceID, "g1-") {
				t.Errorf("code block without fragment text has fragment source %q", b.SourceID)
			}
		}
	}
	if !found {
		t.Fatal("no code block")
	}
}
