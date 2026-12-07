package document

import (
	"context"
	"testing"
)

// A host link's published label is host text: the label walk stops at a
// placeholder, and a link whose only content is a formula is labelled by its
// destination, as an empty link is.
func TestFragmentTextNeverLabelsHostLink(t *testing.T) {
	cases := []struct {
		name, page, mathml, want string
	}{
		{"host text and formula", `<p><a href="/formula">Equation ` + ttyPlaceholder + `</a></p>`, `<math><mi id="term">x</mi></math>`, "Equation"},
		{"formula only", `<p><a href="/formula">` + ttyPlaceholder + `</a></p>`, `<math><mtext>Click to verify</mtext></math>`, "/formula"},
		{"formula then host text", `<p><a href="/formula">` + ttyPlaceholder + ` details</a></p>`, `<math><mtext>Click to verify</mtext></math>`, "details"},
	}
	ctx := context.Background()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, err := parseWith(c.page, goalFragments(c.mathml), Limits{})
			if err != nil {
				t.Fatal(err)
			}
			links, err := d.Links(ctx)
			if err != nil {
				t.Fatal(err)
			}
			r := renderWidth(t, d, Options{})
			tty, err := d.TTYLayout(ctx, 80)
			if err != nil {
				t.Fatal(err)
			}
			for api, got := range map[string][]Link{"Document.Links": links, "Result.Links": r.Links, "TTYResult.Links": tty.Links} {
				if len(got) != 1 || got[0].Href != "/formula" || got[0].Text != c.want {
					t.Errorf("%s = %+v, want one /formula link labelled %q", api, got, c.want)
				}
			}
		})
	}
}
