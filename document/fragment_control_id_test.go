package document

import (
	"context"
	"strings"
	"testing"
)

// A host that saves a control's synthetic ID must find the same control after
// only a formula's markup changes.
func TestFragmentEditKeepsHostControlIDs(t *testing.T) {
	const page = `<p><nthtml-fragment name="goal"> <input value="A"> <input value="B"></p>`
	ids := func(mathml string) []string {
		t.Helper()
		d, err := parseWith(page, goalFragments(mathml), Limits{})
		if err != nil {
			t.Fatal(err)
		}
		src, err := d.Sources(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, s := range src {
			if s.Tag == "input" {
				out = append(out, s.ID)
			}
		}
		return out
	}
	plain := ids(`<math><mi>x</mi></math>`)
	wrapped := ids(`<math><mrow><mrow><mi>x</mi></mrow></mrow></math>`)
	if len(plain) != 2 || len(wrapped) != 2 || plain[0] != wrapped[0] || plain[1] != wrapped[1] {
		t.Fatalf("control ids changed with the formula: %v then %v", plain, wrapped)
	}
	// Without fragments the numbering is the parsed element sequence, as before.
	d, err := Parse(context.Background(), strings.NewReader(`<p><b>x</b> <input value="A"></p>`), Limits{})
	if err != nil {
		t.Fatal(err)
	}
	src, _ := d.Sources(context.Background())
	if len(src) != 1 || src[0].ID != "nthtml-control-5" {
		t.Fatalf("fragment-free control id = %+v", src)
	}
}
