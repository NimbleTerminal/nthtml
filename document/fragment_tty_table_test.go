package document

import (
	"context"
	"image"
	"strings"
	"testing"
	"unicode/utf8"
)

// wrappingFragment is a fragment whose one identified element wraps over
// several lines of a narrow table cell.
func wrappingFragment(prefix, token, op, last string) MathFragment {
	return MathFragment{
		MathML:   `<math><mrow id="r">` + strings.Repeat(`<mi>`+token+`</mi><mo>`+op+`</mo>`, 6) + `<mn>` + last + `</mn></mrow></math>`,
		IDPrefix: prefix,
	}
}

// ttyTableColumns returns the x ranges of the cells of the first table row
// line of text, between its vertical rules.
func ttyTableColumns(t *testing.T, text string) []image.Rectangle {
	t.Helper()
	for _, line := range strings.Split(text, "\n") {
		if !strings.HasPrefix(line, "│") {
			continue
		}
		var cols []image.Rectangle
		x, start := 0, -1
		for _, r := range line {
			if r == '│' {
				if start >= 0 {
					cols = append(cols, image.Rect(start, 0, x, 1<<20))
				}
				start = x + 1
			}
			x++
		}
		return cols
	}
	t.Fatalf("no table row in %q", text)
	return nil
}

// A fragment in a table cell owns only the cells of its own text in that
// column, wherever its text wraps: host text, rules and the other column's
// fragment never resolve to it, through SourceAt, the TTY TextIndex,
// AnchorBounds or AnchorRanges.
func TestFragmentTTYTableColumnsOwnOnlyTheirCells(t *testing.T) {
	const host = `HOSTP HOSTQ HOSTR`
	a := `<nthtml-fragment name="a"></nthtml-fragment>`
	b := `<nthtml-fragment name="b"></nthtml-fragment>`
	fragA := wrappingFragment("a-", "word", "+", "1")
	fragB := wrappingFragment("b-", "term", "=", "2")
	cases := []struct {
		name  string
		page  string
		frags map[string]MathFragment
		// owner is the fragment id prefix each column may report, "" for a
		// host column.
		owner []string
	}{
		{"fragment first", `<table><tr><td>` + a + `</td><td>` + host + `</td></tr></table>`, map[string]MathFragment{"a": fragA}, []string{"a-", ""}},
		{"fragment second", `<table><tr><td>` + host + `</td><td>` + a + `</td></tr></table>`, map[string]MathFragment{"a": fragA}, []string{"", "a-"}},
		{"two fragments", `<table><tr><td>` + a + `</td><td>` + b + `</td></tr></table>`, map[string]MathFragment{"a": fragA, "b": fragB}, []string{"a-", "b-"}},
		{"two fragments and host", `<table><tr><td>` + a + `</td><td>` + host + `</td><td>` + b + `</td></tr></table>`, map[string]MathFragment{"a": fragA, "b": fragB}, []string{"a-", "", "b-"}},
	}
	fragmentPrefix := func(id string) string {
		for _, p := range []string{"a-", "b-"} {
			if strings.HasPrefix(id, p) {
				return p
			}
		}
		return ""
	}
	for _, c := range cases {
		for _, width := range []int{40, 60} {
			d, err := parseWith(c.page, c.frags, Limits{})
			if err != nil {
				t.Fatal(err)
			}
			res, err := d.TTYLayout(context.Background(), width)
			if err != nil {
				t.Fatal(err)
			}
			cols := ttyTableColumns(t, res.Text)
			if len(cols) != len(c.owner) {
				t.Fatalf("%s width %d: %d columns in %q", c.name, width, len(cols), res.Text)
			}
			// allowed is the fragment prefix that may own cell p.
			allowed := func(p image.Point) (string, bool) {
				for i, col := range cols {
					if p.X >= col.Min.X && p.X < col.Max.X {
						return c.owner[i], true
					}
				}
				return "", false // a rule or past the table
			}
			lines := strings.Split(res.Text, "\n")
			if strings.Count(res.Text, "\n") < 3 {
				t.Fatalf("%s width %d: the fragment did not wrap: %q", c.name, width, res.Text)
			}
			idx := res.TextIndex()
			offset := 0
			for y, line := range lines {
				x := 0
				for i, r := range line {
					p := image.Pt(x, y)
					want, inCol := allowed(p)
					if id, _ := res.SourceAt(p); fragmentPrefix(id) != "" && (!inCol || fragmentPrefix(id) != want) {
						t.Errorf("%s width %d: SourceAt(%v) on %q = %q", c.name, width, p, r, id)
					}
					if id, _ := idx.SourceAt(offset + i); fragmentPrefix(id) != "" && (!inCol || fragmentPrefix(id) != want) {
						t.Errorf("%s width %d: TextIndex.SourceAt(%d) on %q at %v = %q", c.name, width, offset+i, r, p, id)
					}
					x++
				}
				offset += len(line) + 1
			}
			for _, id := range []string{"a-r", "b-r"} {
				prefix := id[:2]
				if _, ok := c.frags[prefix[:1]]; !ok {
					continue
				}
				bounds, ok := res.AnchorBounds(id)
				if !ok {
					t.Fatalf("%s width %d: no bounds for %s", c.name, width, id)
				}
				for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
					for x := bounds.Min.X; x < bounds.Max.X; x++ {
						if want, inCol := allowed(image.Pt(x, y)); !inCol || want != prefix {
							t.Errorf("%s width %d: AnchorBounds(%s) = %v covers (%d,%d) outside its column", c.name, width, id, bounds, x, y)
						}
					}
				}
				ranges, _ := res.AnchorRanges(id)
				for _, m := range ranges {
					text := res.Text[m.Start:m.End]
					alphabet := map[string]string{"a-": "word+1 ", "b-": "term=2 "}[prefix]
					if strings.Trim(text, alphabet) != "" {
						t.Errorf("%s width %d: AnchorRanges(%s) holds %q", c.name, width, id, text)
					}
					if !utf8.ValidString(text) {
						t.Errorf("%s width %d: AnchorRanges(%s) splits a character: %q", c.name, width, id, text)
					}
				}
			}
		}
	}
}

// A narrow table stacks its records and repeats the first row's header text
// before each data cell. Fragment content of a header is shown once, in the
// header itself: the repeated labels are made of the header's host content.
func TestFragmentTTYStackedTableLabelsLeaveOutFragments(t *testing.T) {
	const table = `<table><tr><th>V %s</th><th>B</th><th>C</th></tr><tr><td>1</td><td>2</td><td>3</td></tr><tr><td>4</td><td>5</td><td>6</td></tr></table>`
	d, err := parseWith(strings.ReplaceAll(table, "%s", ttyPlaceholder), map[string]MathFragment{"goal": {MathML: `<math><mi id="s">SPOOF</mi></math>`, IDPrefix: "g1-"}}, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	res, err := d.TTYLayout(context.Background(), 12)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(res.Text, "SPOOF"); n != 1 {
		t.Fatalf("fragment text shown %d times, want once (in its header):\n%s", n, res.Text)
	}
	for _, want := range []string{"V: 1", "V: 4", "B: 2", "C: 6"} {
		if !strings.Contains(res.Text, want) {
			t.Errorf("record label %q missing:\n%s", want, res.Text)
		}
	}
	if ranges, _ := res.AnchorRanges("g1-s"); len(ranges) != 1 || res.Text[ranges[0].Start:ranges[0].End] != "SPOOF" {
		t.Errorf("AnchorRanges(g1-s) = %v, want the one header occurrence", ranges)
	}
	if b, ok := res.AnchorBounds("g1-s"); !ok || b.Dy() != 1 || b.Dx() != len("SPOOF") {
		t.Errorf("AnchorBounds(g1-s) = %v %v, want the five header cells", b, ok)
	}

	// Host MathML in a header keeps its repeated labels.
	host, err := Parse(context.Background(), strings.NewReader(strings.ReplaceAll(table, "%s", `<math><mi id="s">S</mi></math>`)), Limits{})
	if err != nil {
		t.Fatal(err)
	}
	hres, err := host.TTYLayout(context.Background(), 12)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"V S: 1", "V S: 4"} {
		if !strings.Contains(hres.Text, want) {
			t.Errorf("host MathML label %q missing:\n%s", want, hres.Text)
		}
	}
}
