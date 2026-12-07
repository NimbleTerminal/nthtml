package document

import (
	"context"
	"errors"
	"strings"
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

// A TTY limit names a fragment only when that fragment's own content (its
// text and the lines it spans) is more than half of what the budget took: a
// small formula in a page of host text that trips a limit is not blamed for
// it, and a table line of two fragments' text names neither.
func TestFragmentTTYLimitBlameNeedsAMajority(t *testing.T) {
	host := strings.Repeat("aaaa ", 100000)
	for _, c := range []struct {
		name, page string
		frags      map[string]MathFragment
		width      int
	}{
		{"host-heavy paragraph", `<p style="color:#c00">` + host + ttyPlaceholder + host + `</p>`, goalFragments(`<math><mtext>` + strings.Repeat("w ", 200) + `</mtext></math>`), 6},
		{"host-heavy list", `<ul><li><b>` + host + ttyPlaceholder + host + `</b></li></ul>`, goalFragments(`<math><mtext>` + strings.Repeat("w ", 200) + `</mtext></math>`), 6},
		{"two fragments in a table line", `<table><tr><td><nthtml-fragment name="f1"></nthtml-fragment></td><td><nthtml-fragment name="f2"></nthtml-fragment></td></tr></table>`, map[string]MathFragment{
			"f1": {MathML: `<math><mtext>` + strings.Repeat("word ", 300000) + `</mtext></math>`, IDPrefix: "f1-"},
			"f2": {MathML: `<math><mtext>` + strings.Repeat("word ", 300000) + `</mtext></math>`, IDPrefix: "f2-"},
		}, 40},
	} {
		d, err := parseWith(c.page, c.frags, Limits{Bytes: 16 << 20, Nodes: 200000})
		if err != nil {
			t.Fatal(err)
		}
		_, err = d.TTYLayout(context.Background(), c.width)
		var fe *FragmentError
		if !errors.Is(err, ErrLimit) || errors.As(err, &fe) {
			t.Errorf("%s: %v, want a plain ErrLimit", c.name, err)
		}
	}
}
