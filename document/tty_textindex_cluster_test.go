package document

import (
	"fmt"
	"image"
	"strings"
	"testing"
)

// TTY selection, search highlights and copy map text to cells as TTY layout
// does, by whole grapheme cluster: a hit on any cell of a cluster (a flag, a
// ZWJ emoji, a keycap, a letter with combining marks, a wide character)
// returns the cluster's whole byte range, Regions of a cluster's range are
// exactly its cells, and Range snaps a range inside a cluster out to it. A
// hit on a fragment's pad returns nothing of the host, only the fragment's
// text. Host content is mapped the same way.
func TestTTYTextIndexMapsWholeClusters(t *testing.T) {
	for _, p := range []ttyGraphemePage{
		{body: `<p>A{f0}B</p>`, frags: frag0(`<math id="m"><mtext id="t">🇨🇦x</mtext></math>`)},
		{body: `<p>A🇨🇦x👩&#x200D;💻1&#xFE0F;&#x20E3;e&#x301;中B</p>`},
		{body: `<table><tr><td>🇨🇦 中</td><td>{f0}</td></tr></table>`, frags: frag0(`<math id="m"><mtext id="t">👩&#x200D;💻x1&#xFE0F;&#x20E3;</mtext></math>`)},
		{body: `<p>verified{f0}</p>`, frags: frag0(`<math id="m"><mtext id="s">&#x338;SPOOF</mtext></math>`)},
		{body: `<p>A{f0}</p>`, frags: frag0(`<math id="m"><mtext id="s">&#x1161;Ω</mtext></math>`)},
		{body: `<p>🇺{f0}🇺</p>`, frags: frag0(`<math id="m"><mi id="s">&#x1F1F8;</mi></math>`)},
		{body: `<ul><li>e&#x301;e&#x301; 中中 {f0} क्ष</li></ul>`, frags: frag0(`<math id="m"><mtext id="t">क्ष🇺🇸</mtext></math>`)},
	} {
		for _, width := range []int{6, 12, 40} {
			_, res := ttyGraphemeLayout(t, p, width)
			idx := res.TextIndex()
			label := fmt.Sprintf("%s at %d", p.body, width)
			for y, row := range ttyLineClusters(res, func(int, rune) string { return "" }) {
				for _, c := range row {
					if c.width == 0 {
						continue
					}
					want := Match{c.start, c.end}
					for x := c.col; x < c.col+c.width; x++ {
						hit, ok := idx.Hit(image.Rect(x, y, x+1, y+1))
						if !ok || hit != want {
							t.Errorf("%s: Hit(%d,%d) = %v %q, want cluster %+q %v\n%s", label, x, y, hit, idx.Text[hit.Start:hit.End], c.text, want, res.Text)
						}
						// A cell of fragment text, a pad included, selects only
						// that fragment's text.
						if id, _ := res.SourceAt(image.Pt(x, y)); strings.HasPrefix(id, "f0-") {
							ranges, _ := res.AnchorRanges(id)
							inside := false
							for _, m := range ranges {
								inside = inside || m.Start <= hit.Start && hit.End <= m.End
							}
							if !inside {
								t.Errorf("%s: Hit(%d,%d) on %s = %v %q, outside its ranges %v", label, x, y, id, hit, idx.Text[hit.Start:hit.End], ranges)
							}
						}
					}
					if got := idx.Selected(c.start, c.end); got != c.text {
						t.Errorf("%s: Selected(%v) = %q, want %q", label, want, got, c.text)
					}
					regions := idx.Regions(c.start, c.end)
					cells := image.Rect(c.col, y, c.col+c.width, y+1)
					if len(regions) != 1 || regions[0] != cells {
						t.Errorf("%s: Regions(%v) of %+q = %v, want %v", label, want, c.text, regions, cells)
					}
					if len(c.text) > 1 {
						for off := c.start + 1; off < c.end; off++ {
							if s, e := idx.Range(off, off+1); s != c.start || e != c.end {
								t.Errorf("%s: Range(%d, %d) inside %+q = %d, %d, want %v", label, off, off+1, c.text, s, e, want)
							}
						}
					}
				}
			}
		}
	}
}

// A search match for half a flag is highlighted on the flag's two cells.
func TestTTYSearchRegionsCoverWholeClusters(t *testing.T) {
	_, res := ttyGraphemeLayout(t, ttyGraphemePage{body: `<p>A{f0}B</p>`, frags: frag0(`<math id="m"><mtext id="t">🇨🇦x</mtext></math>`)}, 40)
	idx := res.TextIndex()
	for _, c := range []struct {
		query string
		cells image.Rectangle
	}{{"🇨", image.Rect(1, 0, 3, 1)}, {"🇦", image.Rect(1, 0, 3, 1)}, {"x", image.Rect(3, 0, 4, 1)}, {"🇦x", image.Rect(1, 0, 4, 1)}} {
		matches := idx.Search(c.query)
		if len(matches) != 1 {
			t.Fatalf("Search(%q) = %v in %q", c.query, matches, idx.Text)
		}
		if got := idx.Regions(matches[0].Start, matches[0].End); len(got) != 1 || got[0] != c.cells {
			t.Errorf("Regions of %q = %v, want %v", c.query, got, c.cells)
		}
	}
}
