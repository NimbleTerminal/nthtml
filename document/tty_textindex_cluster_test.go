package document

import (
	"context"
	"fmt"
	"image"
	"strings"
	"sync"
	"testing"
	"time"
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

// A TTY TextIndex is not changed by reading it: a copy can be used beside the
// original, and readers can share one index.
func TestTTYTextIndexIsSafeToCopyAndShare(t *testing.T) {
	d, err := parseWith(`<p>🇨🇦🇨🇦🇨🇦 abc</p><p>xyz 中中中 word</p>`, nil, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	res, err := d.TTYLayout(context.Background(), 40)
	if err != nil {
		t.Fatal(err)
	}
	idx := res.TextIndex()
	first, _ := idx.Hit(image.Rect(2, 0, 3, 1))
	rs, re := idx.Range(9, 10)
	c := *idx
	c.Hit(image.Rect(2, 2, 3, 3))
	if got, _ := idx.Hit(image.Rect(2, 0, 3, 1)); got != first {
		t.Errorf("after using a copy, Hit(2,0) = %v %q, was %v", got, idx.Text[got.Start:got.End], first)
	}
	if s, e := idx.Range(9, 10); s != rs || e != re || s > e {
		t.Errorf("after using a copy, Range(9,10) = %d, %d, was %d, %d", s, e, rs, re)
	}
	_ = idx.Selected(9, 10)

	want := map[image.Point]Match{}
	for y := 0; y < 3; y++ {
		for x := 0; x < 20; x++ {
			want[image.Pt(x, y)], _ = idx.Hit(image.Rect(x, y, x+1, y+1))
		}
	}
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for n := 0; n < 200; n++ {
				p := image.Pt((g+n)%20, (g*7+n)%3)
				if got, _ := idx.Hit(image.Rect(p.X, p.Y, p.X+1, p.Y+1)); got != want[p] {
					t.Errorf("concurrent Hit(%v) = %v, want %v", p, got, want[p])
					return
				}
				s, e := idx.Range(n%len(idx.Text), (n*3)%len(idx.Text))
				if s > e {
					t.Errorf("concurrent Range = %d, %d", s, e)
					return
				}
				idx.Regions(s, e)
			}
		}(g)
	}
	wg.Wait()
}

// Regions gives each cell once: a cluster whose bytes span a cell-less run
// of fragment text and the run of its pad is one rectangle, not two.
func TestTTYRegionsHaveNoDuplicates(t *testing.T) {
	p := ttyGraphemePage{body: `<p>x&#x1F1F8;e&#x301;{f0}*&#xFE0F;&#x20E3;1&#xFE0F;&#x20E3;</p>`, frags: frag0(`<math id="m"><mi id="i">g&#x308;x</mi><mtext id="t">&#x338;&#x1161;🇨🇦</mtext></math>`)}
	for _, w := range []int{7, 12, 40} {
		_, res := ttyGraphemeLayout(t, p, w)
		idx := res.TextIndex()
		for y, row := range ttyLineClusters(res, func(int, rune) string { return "" }) {
			for _, c := range row {
				regions := idx.Regions(c.start, c.end)
				seen := map[image.Rectangle]bool{}
				for _, r := range regions {
					if seen[r] {
						t.Errorf("width %d: Regions of %+q on line %d = %v repeats %v", w, c.text, y, regions, r)
					}
					seen[r] = true
				}
			}
			all := idx.Regions(0, len(idx.Text))
			seen := map[image.Rectangle]bool{}
			for _, r := range all {
				if seen[r] {
					t.Errorf("width %d: Regions of all text repeats %v", w, r)
				}
				seen[r] = true
			}
		}
	}
}

// longLineIndex is the TTY TextIndex of a nowrap line of about 750 KB holding
// "zz" 50 times, and the 50 matches of a search for it.
func longLineIndex(t testing.TB) (*TextIndex, []Match) {
	var b strings.Builder
	b.WriteString(`<p style="white-space:nowrap">`)
	for i := 0; i < 50; i++ {
		b.WriteString(strings.Repeat("word ", 3000))
		b.WriteString("zz ")
	}
	b.WriteString(`</p>`)
	d, err := parseWith(b.String(), nil, Limits{Bytes: 4 << 20})
	if err != nil {
		t.Fatal(err)
	}
	res, err := d.TTYLayout(context.Background(), 80)
	if err != nil {
		t.Fatal(err)
	}
	idx := res.TextIndex()
	matches := idx.Search("zz")
	if len(matches) != 50 {
		t.Fatalf("%d matches", len(matches))
	}
	return idx, matches
}

// Reading a TTY TextIndex segments each line once, not once per call: on a
// 750 KB line, the regions of 49 more search matches, and 49 more hits and
// ranges, cost far less than the first one, which segments the line.
func TestTTYTextIndexSegmentsALineOnce(t *testing.T) {
	idx, matches := longLineIndex(t)
	start := time.Now()
	idx.Regions(matches[0].Start, matches[0].End)
	first := time.Since(start)
	start = time.Now()
	for _, m := range matches[1:] {
		idx.Regions(m.Start, m.End)
		idx.Hit(image.Rect(10, 0, 11, 1))
		idx.Range(m.Start+1, m.End)
	}
	rest := time.Since(start)
	t.Logf("first Regions %v, then 49 Regions, Hits and Ranges %v", first, rest)
	if rest > 5*first+5*time.Millisecond {
		t.Errorf("49 more reads took %v, the first %v", rest, first)
	}
	c := *idx
	if got := c.Regions(matches[3].Start, matches[3].End); len(got) != 1 {
		t.Errorf("a copy's Regions = %v", got)
	}
}

func BenchmarkTTYTextIndexRegionsLongLine(b *testing.B) {
	idx, matches := longLineIndex(b)
	b.ResetTimer()
	for n := 0; n < b.N; n++ {
		for _, m := range matches {
			idx.Regions(m.Start, m.End)
		}
	}
}

// A TTY TextIndex's line map keeps at most maxCachedClusters clusters, except
// a single line longer than that, which it holds whole and alone.
func TestTTYTextIndexLineMapBound(t *testing.T) {
	long := strings.Repeat("a", maxCachedClusters+1000)
	half := strings.Repeat("b", maxCachedClusters/2+10)
	idx := &TextIndex{Text: half + "\n" + half + "\n" + long + "\n" + half, Cells: true, cells: &cellMap{}}
	starts := []int{0, len(half) + 1, 2*len(half) + 2, 2*len(half) + len(long) + 3}
	for i, at := range []int{0, 1, 2, 3, 0} {
		idx.Range(starts[at], starts[at]+1)
		c := idx.cells
		if c.clusters > maxCachedClusters && len(c.lines) != 1 {
			t.Fatalf("read %d: %d clusters in %d lines", i, c.clusters, len(c.lines))
		}
		if at == 2 && (len(c.lines) != 1 || c.clusters != len(long)) {
			t.Errorf("the long line is not held whole and alone: %d clusters in %d lines", c.clusters, len(c.lines))
		}
	}
}
