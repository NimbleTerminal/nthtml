package document

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

// ttyTruncatingMath are formulas TTY math layout cannot show whole: past its
// nesting depth, past its node count, or past its table rows and columns.
func ttyTruncatingMath() map[string]string {
	nest := func(n int, display string) string {
		return `<math` + display + `>` + strings.Repeat(`<mrow>`, n) + `<mi id="deep">Z</mi>` + strings.Repeat(`</mrow>`, n) + `</math>`
	}
	table := func(rows, cols int) string {
		row := `<mtr>` + strings.Repeat(`<mtd><mn>1</mn></mtd>`, cols-1) + `<mtd><mi>Z</mi></mtd></mtr>`
		return `<math display="block"><mtable>` + strings.Repeat(row, rows) + `</mtable></math>`
	}
	return map[string]string{
		"inline nested 32":    nest(32, ""),
		"block nested 33":     nest(33, ` display="block"`),
		"8200 siblings":       `<math>` + strings.Repeat(`<mrow></mrow>`, 8200) + `<mi>Z</mi></math>`,
		"block table 70 rows": table(70, 2),
		"block table 40 cols": table(2, 40),
	}
}

// TTY layout never publishes part of a fragment's formula: content its limits
// would drop fails the layout with a FragmentError naming the fragment and
// wrapping ErrLimit, as pixel layout does when a fragment exceeds its budget.
func TestFragmentTTYLimitsFailNotTruncate(t *testing.T) {
	for name, mathml := range ttyTruncatingMath() {
		t.Run(name, func(t *testing.T) {
			d, err := parseWith(`<p>A `+ttyPlaceholder+` B</p>`, map[string]MathFragment{"goal": {MathML: mathml, IDPrefix: "g1-"}}, Limits{})
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range []int{80, 40} {
				res, err := d.TTYLayout(context.Background(), w)
				var fe *FragmentError
				if !errors.As(err, &fe) || fe.Name != "goal" || !errors.Is(err, ErrLimit) {
					text := ""
					if res != nil {
						text = res.Text
					}
					t.Fatalf("width %d: TTYLayout err = %v, want a FragmentError for goal wrapping ErrLimit; text %q", w, err, text)
				}
				if _, err := d.TTY(context.Background(), w); !errors.As(err, &fe) {
					t.Fatalf("width %d: TTY err = %v, want a FragmentError", w, err)
				}
			}
		})
	}
}

// Host MathML keeps its TTY limits: nothing new fails.
func TestHostMathTTYLimitsUnchanged(t *testing.T) {
	for name, mathml := range ttyTruncatingMath() {
		t.Run(name, func(t *testing.T) {
			d, err := Parse(context.Background(), strings.NewReader(`<p>A `+mathml+` B</p>`), Limits{})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := d.TTYLayout(context.Background(), 80); err != nil {
				t.Fatalf("host MathML: %v", err)
			}
		})
	}
}

// The bound TTY layout puts on its internal fragment extent markers counts
// those markers only: a page without fragments is bounded as at 82ebd3e, by
// the 4 MiB limit on its text, whatever its style and link markers reopened on
// every line cost. 700,000 linked bold words at 40 columns are 3.5 MB of text
// on 87,500 lines; each of these pages rendered at 82ebd3e.
func TestTTYMarkerBoundLeavesFragmentFreePagesAlone(t *testing.T) {
	for _, page := range []string{
		`<p><a href="#x"><b>` + strings.Repeat("word ", 700000) + `</b></a></p>`,
		`<p style="white-space:pre-wrap"><a href="#x"><b>` + strings.Repeat("word ", 700000) + `</b></a></p>`,
		`<div><blockquote><a href="#x"><i>` + strings.Repeat("word ", 700000) + `</i></a></blockquote></div>`,
	} {
		d, err := parseWith(page, nil, Limits{Bytes: 16 << 20})
		if err != nil {
			t.Fatal(err)
		}
		res, err := d.TTYLayout(context.Background(), 40)
		if err != nil {
			t.Fatalf("%.40s…: %v", page, err)
		}
		if n := strings.Count(res.Text, "word"); n != 700000 {
			t.Errorf("%.40s…: %d words", page, n)
		}
	}
}

// A TTY limit that trips on a fragment's text names the fragment: TTY layout
// fails with a FragmentError for it, wrapping ErrLimit, whichever limit it is
// (a list's or a table's output, style or fragment spans). The same pages
// with host text instead fail, if at all, with a plain limit error.
func TestFragmentTTYLimitsNameTheFragment(t *testing.T) {
	words := func(n int) string { return strings.Repeat("a ", n) }
	for _, c := range []struct {
		name, page, mathml string
		width              int
	}{
		{"list output", `<ul><li><a href="#x"><b><i><u><s>{f}</s></u></i></b></a></li></ul>`, `<math><mtext>` + words(300000) + `</mtext></math>`, 4},
		{"style spans", `<p><a href="#x"><b><i><u><s>{f}</s></u></i></b></a></p>`, `<math><mtext>` + words(310000) + `</mtext></math>`, 6},
		{"fragment spans", `<ul><li>{f}</li></ul>`, `<math id="m"><mtext>` + words(110000) + `</mtext></math>`, 4},
		{"table output", `<table><tr><td>{f}</td><td>x</td></tr></table>`, `<math><mtext>` + strings.Repeat("word ", 420000) + `</mtext></math>`, 80},
	} {
		d, err := parseWith(strings.ReplaceAll(c.page, "{f}", ttyPlaceholder), goalFragments(c.mathml), Limits{Bytes: 16 << 20, Nodes: 200000})
		if err != nil {
			t.Fatal(err)
		}
		_, err = d.TTYLayout(context.Background(), c.width)
		var fe *FragmentError
		if !errors.As(err, &fe) || fe.Name != "goal" || !errors.Is(err, ErrLimit) {
			t.Errorf("%s: %v, want a FragmentError for goal wrapping ErrLimit", c.name, err)
		}
		text := strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(c.mathml, `<math id="m">`), `<math>`), `</math>`)
		host, err := parseWith(strings.ReplaceAll(c.page, "{f}", strings.TrimSuffix(strings.TrimPrefix(text, `<mtext>`), `</mtext>`)), nil, Limits{Bytes: 16 << 20, Nodes: 200000})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := host.TTYLayout(context.Background(), c.width); errors.As(err, &fe) {
			t.Errorf("%s with host text: %v names a fragment", c.name, err)
		}
	}
}

// ttyLimitLayout lays page out with frags at width.
func ttyLimitLayout(t *testing.T, page string, frags map[string]MathFragment, width int) error {
	t.Helper()
	d, err := parseWith(page, frags, Limits{Bytes: 16 << 20, Nodes: 200000})
	if err != nil {
		t.Fatal(err)
	}
	_, err = d.TTYLayout(context.Background(), width)
	return err
}

// ttyWithout returns frags with the named fragments (all when names is nil)
// replaced by a one-letter formula.
func ttyWithout(frags map[string]MathFragment, names ...string) map[string]MathFragment {
	out := map[string]MathFragment{}
	for name, f := range frags {
		out[name] = f
		if names == nil || slices.Contains(names, name) {
			out[name] = MathFragment{MathML: `<math><mi>x</mi></math>`, IDPrefix: f.IDPrefix}
		}
	}
	return out
}

// checkTTYLimitBlame lays page out and checks the blame of a TTY limit
// error counterfactually: (a) when it names a fragment, the page with that
// fragment replaced by a one-letter formula renders, names another fragment,
// or fails plainly with every fragment replaced too; (b) when it is plain,
// the page with every fragment replaced fails too. It returns the error.
func checkTTYLimitBlame(t *testing.T, label, page string, frags map[string]MathFragment, width int) error {
	t.Helper()
	err := ttyLimitLayout(t, page, frags, width)
	if err == nil {
		return nil
	}
	if !errors.Is(err, ErrLimit) {
		t.Fatalf("%s: %v", label, err)
	}
	var fe *FragmentError
	if errors.As(err, &fe) {
		err2 := ttyLimitLayout(t, page, ttyWithout(frags, fe.Name), width)
		var fe2 *FragmentError
		switch {
		case err2 == nil:
		case errors.As(err2, &fe2) && fe2.Name != fe.Name:
		case errors.As(err2, &fe2):
			t.Errorf("%s: names %q, and still does with it replaced: %v", label, fe.Name, err2)
		case ttyLimitLayout(t, page, ttyWithout(frags), width) == nil:
			t.Errorf("%s: names %q; with it replaced the page fails plainly (%v) but renders with every fragment replaced", label, fe.Name, err2)
		}
		return err
	}
	if ttyLimitLayout(t, page, ttyWithout(frags), width) == nil {
		t.Errorf("%s: plain %v, but the page renders with every fragment replaced", label, err)
	}
	return err
}

// A TTY limit error names a fragment exactly when the page would not have
// failed without fragments: when the host's own content alone has reached
// the limit, the error is plain; otherwise it names the fragment that took
// most of that limit (the first, on a tie). Composition on a line (its
// indentation, borders, padding, line break, style and link reopens) is the
// host's when the line holds host text, else that of the fragment with most
// text on it, which caused the line.
func TestFragmentTTYLimitBlameIsCounterfactual(t *testing.T) {
	words := func(w string, n int) string { return strings.Repeat(w, n) }
	mtext := func(n int) string { return `<math><mtext>` + words("a ", n) + `</mtext></math>` }
	named := func(names ...string) map[string]MathFragment {
		out := map[string]MathFragment{}
		for i, name := range names {
			out[name] = MathFragment{MathML: `<math><mi>x</mi></math>`, IDPrefix: fmt.Sprintf("p%d-", i)}
		}
		return out
	}
	set := func(m map[string]MathFragment, name, mathml string) map[string]MathFragment {
		f := m[name]
		f.MathML = mathml
		m[name] = f
		return m
	}
	ph := func(name string) string { return `<nthtml-fragment name="` + name + `"></nthtml-fragment>` }
	hostCols := strings.Repeat(`<td>`+words("aaaa ", 80000)+`</td>`, 9)
	five := func(sizes ...int) (string, map[string]MathFragment) {
		page, frags := `<ul>`, named("f1", "f2", "f3", "f4", "f5")
		for i, n := range sizes {
			name := fmt.Sprintf("f%d", i+1)
			page += `<li>` + ph(name) + `</li>`
			set(frags, name, mtext(n))
		}
		return page + `</ul>`, frags
	}
	fivePage, fiveFrags := five(90000, 90000, 95000, 90000, 90000)
	tiePage, tieFrags := five(90000, 90000, 90000, 90000, 90000)
	cases := []struct {
		name, page string
		frags      map[string]MathFragment
		width      int
		want       string // the fragment named, "" for a plain error
	}{
		// Host cells alone are past the 4 MiB table output: plain.
		{"host-heavy table", `<table><tr>` + hostCols + `<td>` + ph("goal") + `</td></tr></table>`, set(named("goal"), "goal", mtext(200000)), 200, ""},
		{"fragment beside a 3.1 MB host column", `<table><tr><td>` + words("aaaa ", 620000) + `</td><td>` + ph("goal") + `</td></tr></table>`, set(named("goal"), "goal", mtext(450000)), 80, ""},
		// 2.6 MB of host text renders alone, 1.8 MB of formula alone too;
		// together they pass the limit: the formula made the difference.
		{"host text and a large formula", `<p>` + words("host ", 520000) + `</p><p>` + ph("goal") + `</p>`, set(named("goal"), "goal", mtext(900000)), 80, "goal"},
		// The marker bound: the fragment with the most text is named, the
		// first of equals in document order (not the one whose longer root
		// id makes its markers longer).
		{"five list fragments", fivePage, fiveFrags, 4, "f3"},
		{"five equal list fragments", tiePage, tieFrags, 4, "f1"},
		// 200,000 lines of styled host text are 200,000 style spans, past
		// the 100,000 span limit without the formula: plain.
		{"host style lines past the span limit", `<p style="color:#c00">` + words("aaaa ", 100000) + ph("goal") + words("aaaa ", 100000) + `</p>`, set(named("goal"), "goal", mtext(200)), 6, ""},
		// 50,000 host style lines are under it; the formula's 60,000 lines
		// take the page past it: the formula is named.
		{"host style lines under the span limit", `<p style="color:#c00">` + words("aaaa ", 50000) + ph("goal") + `</p>`, set(named("goal"), "goal", mtext(180000)), 6, "goal"},
		// A table line of two fragments' text: the larger is named.
		{"two fragments in a table line", `<table><tr><td>` + ph("f1") + `</td><td>` + ph("f2") + `</td></tr></table>`,
			set(set(named("f1", "f2"), "f1", `<math><mtext>`+words("word ", 300000)+`</mtext></math>`), "f2", `<math><mtext>`+words("word ", 250000)+`</mtext></math>`), 40, "f1"},
	}
	for _, c := range cases {
		err := checkTTYLimitBlame(t, c.name, c.page, c.frags, c.width)
		var fe *FragmentError
		switch {
		case err == nil:
			t.Errorf("%s: no limit error", c.name)
		case c.want == "" && errors.As(err, &fe):
			t.Errorf("%s: %v, want a plain ErrLimit", c.name, err)
		case c.want != "" && (!errors.As(err, &fe) || fe.Name != c.want):
			t.Errorf("%s: %v, want a FragmentError for %s", c.name, err, c.want)
		}
	}
}

// Generated pages that fail with a TTY limit, each blamed counterfactually:
// host text of several sizes beside formulas of several sizes, in a
// paragraph, a list and a table.
func TestFragmentTTYLimitBlamePropertyOnGeneratedPages(t *testing.T) {
	ph := func(name string) string { return `<nthtml-fragment name="` + name + `"></nthtml-fragment>` }
	frag := func(n int) MathFragment {
		return MathFragment{MathML: `<math><mtext>` + strings.Repeat("ab ", n) + `</mtext></math>`}
	}
	failed := 0
	for _, hostWords := range []int{0, 300000, 900000} {
		for _, fragWords := range []int{150000, 600000} {
			host := strings.Repeat("host ", hostWords)
			for _, tpl := range []struct {
				name, page string
				width      int
			}{
				{"paragraph", `<p style="color:#c00">` + host + ph("g1") + `</p><p>` + ph("g2") + `</p>`, 40},
				{"list", `<ul><li><b>` + host + `</b></li><li>` + ph("g1") + `</li><li>` + ph("g2") + `</li></ul>`, 12},
				{"table", `<table><tr><td>` + host + `</td><td>` + ph("g1") + `</td><td>` + ph("g2") + `</td></tr></table>`, 60},
			} {
				g1, g2 := frag(fragWords), frag(fragWords/3)
				g1.IDPrefix, g2.IDPrefix = "g1-", "g2-"
				label := fmt.Sprintf("%s, %d host words, formulas of %d and %d words", tpl.name, hostWords, fragWords, fragWords/3)
				if checkTTYLimitBlame(t, label, tpl.page, map[string]MathFragment{"g1": g1, "g2": g2}, tpl.width) != nil {
					failed++
				}
			}
		}
	}
	t.Logf("%d of 18 pages failed with a TTY limit", failed)
	if failed < 6 {
		t.Errorf("only %d generated pages failed with a TTY limit", failed)
	}
}

// A budget blames the fragment with the most text of its own in it (escape
// sequences, markers, pads and the composition around its lines left out),
// the first met of equals, however much the host's own content took
// (whether the page fails without its fragments is for blameLimit).
func TestTTYBudgetBlame(t *testing.T) {
	line := func(id int, text string) string { return fragOpenMarker(id) + text + fragEndMarker(id) }
	var b ttyBudget
	b.add("│ " + line(7, "aaaa\x1b]1337;nthtml-style=3\x07\u00a0") + " │\n") // 4 bytes of text: the style and the pad are not 7's text
	b.add("│ " + line(9, "bbbb") + " │\n")
	b.add("host " + line(9, "cc") + "\n") // 9 has 6
	if got := b.blame(0, 0); got != 9 {
		t.Errorf("blame = %d, want 9 (most text)", got)
	}
	var tie ttyBudget
	tie.add(line(7, "aaaa") + "\n" + line(9, "bbbb") + "\n")
	if got := tie.blame(0, 0); got != 7 {
		t.Errorf("blame of equals = %d, want 7 (first met)", got)
	}
	if got := tie.blame(9, 1); got != 9 {
		t.Errorf("blame with a pending byte of 9 = %d, want 9", got)
	}
	var host ttyBudget
	host.add("host text " + strings.Repeat("h", 1000) + line(7, "a") + "\n")
	if got := host.blame(0, 0); got != 7 {
		t.Errorf("blame beside much host text = %d, want 7", got)
	}
}

// A fragment that only changes how host content is laid out (a wide formula
// that narrows the host column beside it, so the host text takes more lines)
// is blamed when the page renders with it replaced, however much of the
// limit the host's own content took: the host's count never settles it alone.
func TestFragmentTTYLimitBlameWhenAFormulaReshapesHostContent(t *testing.T) {
	wide := goalFragments(`<math><mtext>` + strings.Repeat("A", 60) + `</mtext></math>`)
	for _, c := range []struct {
		name, page string
		width      int
	}{
		{"table output, 360,000 host words", `<p>` + strings.Repeat("word ", 360000) + `</p><table><tr><td>` + ttyPlaceholder + `</td><td>` + strings.Repeat("word ", 150000) + `</td></tr></table>`, 80},
		{"table output, 380,000 host words", `<p>` + strings.Repeat("word ", 380000) + `</p><table><tr><td>` + ttyPlaceholder + `</td><td>` + strings.Repeat("word ", 150000) + `</td></tr></table>`, 80},
	} {
		if err := ttyLimitLayout(t, c.page, ttyWithout(wide), c.width); err != nil {
			t.Fatalf("%s: precondition: with the formula replaced the page fails: %v", c.name, err)
		}
		err := checkTTYLimitBlame(t, c.name, c.page, wide, c.width)
		var fe *FragmentError
		if !errors.As(err, &fe) || fe.Name != "goal" || !errors.Is(err, ErrLimit) {
			t.Errorf("%s: %v, want a FragmentError for goal wrapping ErrLimit", c.name, err)
		}
	}
}

// flipContext reports no error for its first n Err calls and
// context.DeadlineExceeded after.
type flipContext struct {
	context.Context
	calls *atomic.Int64
	n     int64
}

func (c flipContext) Err() error {
	if c.calls.Add(1) > c.n {
		return context.DeadlineExceeded
	}
	return nil
}

// A deadline reached while TTY layout re-lays the page out without its
// fragments, to decide a limit's blame, is the error TTY layout returns: it
// never turns into a FragmentError.
func TestFragmentTTYLimitBlameKeepsACancellationInTheRelayout(t *testing.T) {
	page := `<table><tr>` + strings.Repeat(`<td>`+strings.Repeat("aaaa ", 80000)+`</td>`, 9) + `<td>` + ttyPlaceholder + `</td></tr></table>`
	d, err := parseWith(page, goalFragments(`<math><mtext>`+strings.Repeat("a ", 200000)+`</mtext></math>`), Limits{Bytes: 16 << 20, Nodes: 200000})
	if err != nil {
		t.Fatal(err)
	}
	count := func(fn func(ctx context.Context)) int64 {
		var calls atomic.Int64
		fn(flipContext{Context: context.Background(), calls: &calls, n: 1 << 62})
		return calls.Load()
	}
	total := count(func(ctx context.Context) { d.TTYLayout(ctx, 200) })
	relayout := count(func(ctx context.Context) { d.ttyLayout(ctx, 200, true) })
	if relayout == 0 || total <= relayout {
		t.Fatalf("precondition: %d context checks in all, %d in the re-layout", total, relayout)
	}
	var calls atomic.Int64
	_, err = d.TTYLayout(flipContext{Context: context.Background(), calls: &calls, n: total - relayout/2}, 200)
	var fe *FragmentError
	if errors.As(err, &fe) || err != context.DeadlineExceeded {
		t.Errorf("a deadline in the re-layout gave %v, want context.DeadlineExceeded", err)
	}
}

// The fragment named is the one with the most text of its own in the limit
// that tripped, not the most marker or escape bytes: of equal formulas the
// first in document order is named, however many host elements before them
// lengthen their node ids.
func TestFragmentTTYLimitBlameRanksByText(t *testing.T) {
	for _, hostParas := range []int{0, 3, 40} {
		page, frags := strings.Repeat("<p>h</p>", hostParas)+`<ul>`, map[string]MathFragment{}
		for i := 0; i < 5; i++ {
			name := fmt.Sprintf("f%d", i)
			page += `<li><nthtml-fragment name="` + name + `"></nthtml-fragment></li>`
			frags[name] = MathFragment{MathML: `<math><mtext>` + strings.Repeat("a ", 90000) + `</mtext></math>`, IDPrefix: name + "-"}
		}
		err := checkTTYLimitBlame(t, fmt.Sprintf("%d host paragraphs", hostParas), page+`</ul>`, frags, 4)
		var fe *FragmentError
		if !errors.As(err, &fe) || fe.Name != "f0" {
			t.Errorf("%d host paragraphs before five equal formulas: %v, want a FragmentError for f0", hostParas, err)
		}
	}
}
