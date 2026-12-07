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
