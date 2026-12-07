package document

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"os"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"github.com/clipperhouse/uax29/v2/graphemes"
)

// The tests here check, on final TTY lines, that fragment text and host text
// never share a grapheme cluster, independently of how TTY layout tracks
// ownership. A rune's owner comes from the page source: a rune only one
// side's text holds is that side's. Runes both hold, and characters TTY layout
// draws, are told apart by colour: a page colours its host text ttyHostFg and
// each placeholder, whose formula inherits it, a colour of its own
// (ttyFragFg), read back from TTYResult.Styles. Spaces nobody coloured (table
// padding, the blank cells of a two-dimensional formula) have no owner.

var ttyHostFg = color.RGBA{0x11, 0x22, 0x33, 0xff}

// ttyFragFg is the colour of fragment i, named "f<i>" with id prefix "f<i>-".
func ttyFragFg(i int) color.RGBA { return color.RGBA{0xf0, byte(i >> 8), byte(i), 0xff} }

// ttyGraphemePage is a host page with fragments f0, f1, ... whose roots carry
// id "m"; {fN} in body is fragment N's placeholder.
type ttyGraphemePage struct {
	body  string
	frags []string // MathML of fragment N
	block []bool   // fragment N is shown as a display formula
	css   string   // more host CSS
	extra string   // host text that CSS generates
}

func (p ttyGraphemePage) parse(t testing.TB) *Document {
	t.Helper()
	d, err := p.parseLimited(Limits{Rules: 4096})
	if err != nil {
		t.Fatalf("parse %q: %v", p.body, err)
	}
	return d
}

func (p ttyGraphemePage) parseLimited(l Limits) (*Document, error) {
	var css strings.Builder
	css.WriteString(`<style>`)
	frags := map[string]MathFragment{}
	body := p.body
	for i, m := range p.frags {
		name := fmt.Sprintf("f%d", i)
		fg := ttyFragFg(i)
		fmt.Fprintf(&css, `nthtml-fragment[name=%q]{color:#%02x%02x%02x}`, name, fg.R, fg.G, fg.B)
		f := MathFragment{MathML: m, IDPrefix: name + "-"}
		if i < len(p.block) && p.block[i] {
			f.Display = "block"
		}
		frags[name] = f
		body = strings.ReplaceAll(body, "{"+name+"}", `<nthtml-fragment name="`+name+`"></nthtml-fragment>`)
	}
	css.WriteString(p.css + `</style><div id="host" style="color:#112233">`)
	return parseWith(css.String()+body+`</div>`, frags, l)
}

// ttyOwnerFunc returns the owner of the rune r at byte off of res.Text:
// "host", a fragment name, or "" when the page does not decide it (an
// uncoloured space, or an uncoloured zero-width rune both sides' text holds).
func ttyOwnerFunc(d *Document, res *TTYResult, extraHost string) func(off int, r rune) string {
	exclusive := map[rune]string{}
	host := map[rune]bool{}
	// List markers and stacked record labels are host text TTY layout
	// draws; which side a fragment's own digits are on is left to colour.
	for _, r := range "0123456789.:•◦▪" + extraHost {
		host[r] = true
	}
	frag := map[rune]map[string]bool{}
	addFrag := func(name, s string) {
		for _, r := range s {
			if frag[r] == nil {
				frag[r] = map[string]bool{}
			}
			frag[r][name] = true
		}
	}
	var visit func(n *node, inStyle bool)
	visit = func(n *node, inStyle bool) {
		switch {
		case n.tag == "" && n.fragment != "":
			addFrag(n.fragment, n.text)
		case n.tag == "" && !inStyle:
			for _, r := range n.text {
				host[r] = true
			}
		case n.fragment != "" && n.tag == "ms":
			addFrag(n.fragment, n.attrs["lquote"]+n.attrs["rquote"]+`"`)
		}
		for _, c := range n.children {
			visit(c, inStyle || n.tag == "style")
		}
	}
	visit(d.root, false)
	for r, names := range frag {
		if len(names) == 1 && !host[r] {
			for name := range names {
				exclusive[r] = name
			}
		}
	}
	for r := range host {
		if frag[r] == nil {
			exclusive[r] = "host"
		}
	}
	spans := append([]TTYStyleSpan(nil), res.Styles...)
	sort.Slice(spans, func(i, j int) bool { return spans[i].Start < spans[j].Start })
	return func(off int, r rune) string {
		if r != ' ' {
			if o, ok := exclusive[r]; ok {
				return o
			}
		}
		i := sort.Search(len(spans), func(i int) bool { return spans[i].End > off })
		if i < len(spans) && spans[i].Start <= off && spans[i].Style.Foreground.A != 0 {
			if fg := spans[i].Style.Foreground; fg.R == 0xf0 {
				return fmt.Sprintf("f%d", int(fg.G)<<8|int(fg.B))
			}
			return "host"
		}
		if r == ' ' || ansi.StringWidth(string(r)) == 0 {
			return ""
		}
		return "host"
	}
}

type ttyCluster struct {
	text       string
	start, end int // byte offsets in TTYResult.Text
	col, width int
	owner      string // "" when no rune has an owner
	owners     map[string]bool
	runeOwners []string
}

// ttyLineClusters segments each line of res.Text into grapheme clusters with
// their cells, measured as terminal width of the whole cluster, and owners.
func ttyLineClusters(res *TTYResult, owner func(off int, r rune) string) [][]ttyCluster {
	var out [][]ttyCluster
	offset := 0
	for _, line := range strings.Split(res.Text, "\n") {
		var row []ttyCluster
		col := 0
		g := graphemes.FromString(line)
		for g.Next() {
			c := ttyCluster{text: g.Value(), start: offset + g.Start(), end: offset + g.End(), col: col, owners: map[string]bool{}}
			c.width = ansi.StringWidth(c.text)
			for i, r := range c.text {
				o := owner(c.start+i, r)
				c.runeOwners = append(c.runeOwners, o)
				if o != "" {
					c.owners[o] = true
					c.owner = o
				}
			}
			row = append(row, c)
			col += c.width
		}
		out = append(out, row)
		offset += len(line) + 1
	}
	return out
}

// ttyPadOfItsFragment reports whether the cluster c, whose cell resolves to
// the fragment element id, is a pad of that fragment carrying zero-width
// runes: a space followed only by zero-width runes, inside that element's own
// AnchorRanges.
func ttyPadOfItsFragment(res *TTYResult, c ttyCluster, id string) bool {
	if !ttyPadWithZeroWidth(c.text) {
		return false
	}
	ranges, _ := res.AnchorRanges(id)
	for _, m := range ranges {
		if m.Start <= c.start && c.end <= m.End {
			return true
		}
	}
	return false
}

// ttyPadWithZeroWidth reports whether the cluster c is a space followed by
// zero-width runes only, at least one.
func ttyPadWithZeroWidth(c string) bool {
	if len(c) < 2 || c[0] != ' ' {
		return false
	}
	for _, r := range c[1:] {
		if ansi.StringWidth(string(r)) != 0 {
			return false
		}
	}
	return true
}

// isFragID reports whether id belongs to fragment name.
func isFragID(id, name string) bool { return strings.HasPrefix(id, name+"-") }

func anyFragID(id string) (string, bool) {
	if len(id) > 1 && id[0] == 'f' {
		if i := strings.IndexByte(id, '-'); i > 1 {
			return id[:i], true
		}
	}
	return "", false
}

// checkTTYGraphemes asserts, on every final line of res:
//
//	I1: no grapheme cluster holds runes of two owners;
//	I2: a zero-width fragment rune never starts a line and follows a rune of
//	    its own fragment (or an uncoloured space whose cell is its fragment's),
//	    the invisible operators U+2061-U+2064 aside, which join nothing and
//	    are drawn nowhere;
//	I3: every cell of a fragment's clusters resolves to an id of that
//	    fragment, no other cell does except uncoloured spaces next to them,
//	    and AnchorRanges and single-row AnchorBounds cover only such cells.
func checkTTYGraphemes(t *testing.T, label string, d *Document, res *TTYResult, extraHost string) {
	t.Helper()
	if strings.ContainsAny(res.Text, "\u00a0\x1b\x07") {
		t.Errorf("%s: Text holds a no-break space or escape: %q", label, res.Text)
	}
	owner := ttyOwnerFunc(d, res, extraHost)
	lines := ttyLineClusters(res, owner)
	// Text of a fragment whose root has no id resolves as host text with no
	// id does; only text of named roots is held to its fragment's cells.
	named := map[string]bool{}
	walk(d.root, func(n *node) {
		if n.fragment != "" && n.parent != nil && n.parent.fragmentHost && anchorName(n) != "" {
			named[n.fragment] = true
		}
	})
	type cell struct {
		owner string
		ok    bool // an uncoloured space next to a run of the fragment
	}
	cellOwner := map[image.Point]cell{}
	fail := func(format string, args ...any) {
		t.Helper()
		t.Errorf("%s: "+format+"\nText:\n%s", append(append([]any{label}, args...), res.Text)...)
	}
	for y, row := range lines {
		for i, c := range row {
			// I1
			if len(c.owners) > 1 {
				fail("line %d: cluster %+q at col %d mixes owners %v", y, c.text, c.col, c.owners)
			}
			// I3, forwards: a fragment cluster's cells are the fragment's and a
			// host cluster's cells are no fragment's.
			for x := c.col; x < c.col+c.width; x++ {
				p := image.Pt(x, y)
				id, _ := res.SourceAt(p)
				cellOwner[p] = cell{owner: c.owner}
				switch frag, isFrag := anyFragID(id); {
				case c.owner == "host" && isFrag:
					fail("line %d: host cluster %+q at col %d resolves to %q", y, c.text, x, id)
				case c.owner != "" && c.owner != "host" && named[c.owner] && !isFragID(id, c.owner):
					fail("line %d: cluster %+q of %s at col %d resolves to %q", y, c.text, c.owner, x, id)
				case c.owner == "" && isFrag:
					// An uncoloured space may be its fragment's only beside it,
					// or when it is a pad carrying zero-width runes none of which
					// is another owner's: TTY output does not colour zero-width
					// text (ttyStyles.mark), so a fragment mark on its pad is
					// uncoloured, and when the host's text holds the same mark
					// the page source cannot tell whose it is.
					ok := ttyPadOfItsFragment(res, c, id)
					for k := i - 1; k >= 0 && !ok; k-- {
						if row[k].owner != "" {
							ok = row[k].owner == frag
							break
						}
					}
					for k := i + 1; k < len(row) && !ok; k++ {
						if row[k].owner != "" {
							ok = row[k].owner == frag
							break
						}
					}
					if !ok {
						fail("line %d: space at col %d resolves to %q away from its text", y, x, id)
					}
					cellOwner[p] = cell{owner: frag, ok: true}
				}
			}
		}
	}
	// I2: a zero-width rune is drawn on the cell before it.
	for y, row := range lines {
		prevOwner, prevCell, have := "", image.Point{}, false
		for _, c := range row {
			k := 0
			for _, r := range c.text {
				o := c.runeOwners[k]
				k++
				if r >= 0x2061 && r <= 0x2064 {
					continue // an invisible operator joins nothing and is drawn nowhere
				}
				zw := ansi.StringWidth(string(r)) == 0
				if zw && o != "" && o != "host" {
					switch {
					case !have:
						fail("line %d: zero-width U+%04X of %s starts the line", y, r, o)
					case prevOwner == "":
						if id, _ := res.SourceAt(prevCell); named[o] && !isFragID(id, o) {
							fail("line %d: zero-width U+%04X of %s in %+q follows a space whose cell %v is %q", y, r, o, c.text, prevCell, id)
						}
					case prevOwner != o:
						fail("line %d: zero-width U+%04X of %s follows text of %s", y, r, o, prevOwner)
					}
				}
				if zw && o == "" {
					continue // an unowned zero-width rune rides on what precedes it
				}
				prevOwner, have = o, true
				prevCell = image.Pt(c.col+max(0, c.width-1), y)
			}
		}
	}
	// No fragment cluster is one a terminal would draw on the cell before it:
	// none begins with a character that joins a preceding letter, none holds
	// a control (a character UAX #29 breaks before a mark after) other than
	// the invisible operators U+2061-U+2064, which are kept in no cell, and
	// one that begins with a Hangul vowel or final jamo, which terminals using
	// wcwidth tables draw with no cell of its own, follows a space of its
	// fragment.
	for y, row := range lines {
		for i, c := range row {
			if c.owner == "" || c.owner == "host" {
				continue
			}
			if g := graphemes.FromString("a" + c.text); g.Next() && g.End() > 1 {
				fail("line %d: cluster %+q of %s begins with a character that joins the one before it", y, c.text, c.owner)
			}
			k := 0
			for _, r := range c.text {
				if o := c.runeOwners[k]; o == c.owner && r >= 0x80 && !(r >= 0x2061 && r <= 0x2064) {
					if g := graphemes.FromString(string(r) + "\u0301"); g.Next() && g.End() == len(string(r)) {
						fail("line %d: %s keeps U+%04X, a control", y, c.owner, r)
					}
				}
				k++
			}
			if r, _ := utf8.DecodeRuneInString(c.text); r >= 0x1160 && r <= 0x11ff || r >= 0xd7b0 && r <= 0xd7ff {
				ok := i > 0 && strings.Trim(row[i-1].text, " ") == ""
				if ok && row[i-1].owner != c.owner {
					id, _ := res.SourceAt(image.Pt(row[i-1].col, y))
					ok = row[i-1].owner == "" && isFragID(id, c.owner)
				}
				if !ok {
					fail("line %d: cluster %+q of %s, a jamo, does not follow a space of its own", y, c.text, c.owner)
				}
			}
		}
	}
	// I3, backwards: what AnchorRanges and AnchorBounds report for a fragment
	// id is that fragment's.
	for id := range res.Anchors {
		frag, ok := anyFragID(id)
		if !ok {
			continue
		}
		ranges, _ := res.AnchorRanges(id)
		for _, m := range ranges {
			for off, r := range res.Text[m.Start:m.End] {
				if o := owner(m.Start+off, r); o != frag && o != "" {
					fail("AnchorRanges(%q) covers U+%04X of %s", id, r, o)
				}
			}
		}
		// A separator stays on the line of the text it guards: an element
		// with visible text owns no line on which it has only spaces.
		lineOf := func(off int) int { return strings.Count(res.Text[:off], "\n") }
		visible, spaceOnly := false, map[int]bool{}
		for _, m := range ranges {
			for off, r := range res.Text[m.Start:m.End] {
				y := lineOf(m.Start + off)
				if r == ' ' {
					if _, seen := spaceOnly[y]; !seen {
						spaceOnly[y] = true
					}
				} else {
					visible, spaceOnly[y] = true, false
				}
			}
		}
		for y, only := range spaceOnly {
			if visible && only {
				fail("%q owns only spaces on line %d", id, y)
			}
		}
		// An element with no text is bounded by the cell at its anchor, a
		// position rather than cells it claims.
		if b, ok := res.AnchorBounds(id); ok && b.Dy() == 1 && len(ranges) > 0 {
			for x := b.Min.X; x < b.Max.X; x++ {
				if c := cellOwner[image.Pt(x, b.Min.Y)]; c.owner != frag && !(c.owner == "" && c.ok) {
					fail("AnchorBounds(%q) = %v covers cell %d of %q", id, b, x, c.owner)
				}
			}
		}
	}
}

func ttyGraphemeLayout(t *testing.T, p ttyGraphemePage, width int) (*Document, *TTYResult) {
	t.Helper()
	d := p.parse(t)
	res, err := d.TTYLayout(context.Background(), width)
	if err != nil {
		t.Fatalf("TTYLayout %q at %d: %v", p.body, width, err)
	}
	return d, res
}

// checkTTYPage lays p out at width and checks I1-I3.
func checkTTYPage(t *testing.T, label string, p ttyGraphemePage, width int) *TTYResult {
	t.Helper()
	d, res := ttyGraphemeLayout(t, p, width)
	checkTTYGraphemes(t, label, d, res, p.extra)
	if !strings.Contains(p.body, "pre") && !strings.Contains(p.body, "nowrap") {
		checkTTYLinesFit(t, label, res, width)
	}
	return res
}

// checkTTYLinesFit fails if a final line of res is wider than width cells,
// unless it is a single cluster, or if a line of a table (a run of lines
// starting with a rule character) is not as wide as the table.
func checkTTYLinesFit(t *testing.T, label string, res *TTYResult, width int) {
	t.Helper()
	table := -1
	for y, line := range strings.Split(res.Text, "\n") {
		w, clusters := 0, 0
		for g := graphemes.FromString(line); g.Next(); {
			w += ansi.StringWidth(g.Value())
			clusters++
		}
		if w > width && clusters > 1 {
			t.Errorf("%s: line %d %+q is %d cells, wider than %d\nText:\n%s", label, y, line, w, width, res.Text)
		}
		if r, _ := utf8.DecodeRuneInString(line); strings.ContainsRune("│┌├└╞┬┼", r) && line != "" {
			if table >= 0 && w != table {
				t.Errorf("%s: table line %d %+q is %d cells, the table %d\nText:\n%s", label, y, line, w, table, res.Text)
			}
			table = w
		} else {
			table = -1
		}
	}
}

func frag0(mathml string) []string { return []string{mathml} }

// The finding and every case the earlier attempts missed, each at the widths
// that broke them and a wide one.
func TestFragmentTTYGraphemeHistory(t *testing.T) {
	mrow := `<math id="m"><mrow><mn>1111</mn><mi>&#x338;</mi><mn>2222</mn></mrow></math>`
	cases := []struct {
		name   string
		page   ttyGraphemePage
		widths []int
	}{
		{"finding", ttyGraphemePage{body: `<p>verified{f0}</p>`, frags: frag0(`<math id="m"><mtext id="s">&#x338;SPOOF</mtext></math>`)}, []int{40}},
		{"finding unnamed", ttyGraphemePage{body: `<p>verified{f0}</p>`, frags: frag0(`<math><mtext id="s">&#x338;SPOOF</mtext></math>`)}, []int{40}},
		{"virama nukta", ttyGraphemePage{body: `<p>{f0}क tail</p>`, frags: frag0(`<math id="m"><mtext>क्&#x93C;</mtext></math>`)}, []int{40}},
		{"virama vs1", ttyGraphemePage{body: `<p>{f0}क tail</p>`, frags: frag0(`<math id="m"><mtext>क्&#xFE00;</mtext></math>`)}, []int{40}},
		{"virama acute", ttyGraphemePage{body: `<p>{f0}क tail</p>`, frags: frag0(`<math id="m"><mtext>क्&#x301;</mtext></math>`)}, []int{40}},
		{"malayalam", ttyGraphemePage{body: `<p>{f0}ക tail</p>`, frags: frag0(`<math id="m"><mtext>ക്&#x301;</mtext></math>`)}, []int{40}},
		{"bengali", ttyGraphemePage{body: `<p>{f0}ক tail</p>`, frags: frag0(`<math id="m"><mtext>ক্&#x9BC;</mtext></math>`)}, []int{40}},
		{"prepend 113D1", ttyGraphemePage{body: `<p>{f0}A tail</p>`, frags: frag0(`<math id="m"><mtext>x&#x113D1;</mtext></math>`)}, []int{40}},
		{"virama 1193E", ttyGraphemePage{body: `<p>{f0}क tail</p>`, frags: frag0(`<math id="m"><mtext>&#x11910;&#x1193E;</mtext></math>`)}, []int{40}},
		{"virama 113D0", ttyGraphemePage{body: `<p>{f0}क tail</p>`, frags: frag0(`<math id="m"><mtext>&#x11380;&#x113D0;</mtext></math>`)}, []int{40}},
		{"kirat rai 16D63", ttyGraphemePage{body: `<p>하{f0} x</p>`, frags: frag0(`<math id="m"><mtext>&#x16D63;y</mtext></math>`)}, []int{40}},
		{"kirat rai 16D67", ttyGraphemePage{body: `<p>하{f0} x</p>`, frags: frag0(`<math id="m"><mtext>&#x16D67;y</mtext></math>`)}, []int{40}},
		{"kirat rai 16D6A", ttyGraphemePage{body: `<p>하{f0} x</p>`, frags: frag0(`<math id="m"><mtext>&#x16D6A;y</mtext></math>`)}, []int{40}},
		{"table mark", ttyGraphemePage{body: `<table><tr><td>host text</td><td>{f0}</td></tr></table>`, frags: frag0(mrow)}, []int{16, 40}},
		{"list mark", ttyGraphemePage{body: `<ul><li>{f0}</li></ul>`, frags: frag0(mrow)}, []int{6, 40}},
		{"list format mark", ttyGraphemePage{body: `<ul><li>{f0}</li></ul>`, frags: frag0(`<math id="m"><mtext>aaaa &#x2061;&#x338;bbbb &#x2061;&#x338;cccc &#x2061;&#x338;dddd &#x2061;&#x338;eeee</mtext></math>`)}, []int{12, 40}},
		{"table format mark", ttyGraphemePage{body: `<table><tr><td>HOSTA {f0} x</td><td>y</td></tr></table>`, frags: frag0(`<math id="m"><mtext>&#x2061;&#x338;zz</mtext></math>`)}, []int{17, 40}},
		{"list prepend", ttyGraphemePage{body: `<ul><li>{f0}</li></ul>`, frags: frag0(`<math id="m"><mn>1234&#x600;5678</mn></math>`)}, []int{6, 40}},
		{"prepend before emoji", ttyGraphemePage{body: `<p>A{f0}💻 host</p>`, frags: frag0(`<math><mi id="s">x&#x600;</mi></math>`)}, []int{40}},
		{"pre", ttyGraphemePage{body: `<pre>{f0}</pre>`, frags: frag0(`<math id="m"><mtext>aaaaaaaaaa &#x338;bbbbbbbbbbbb</mtext></math>`)}, []int{10, 40}},
		{"pre-wrap", ttyGraphemePage{body: `<p style="white-space:pre-wrap">{f0}</p>`, frags: frag0(`<math id="m"><mtext>aaaaaaaaaa &#x338;bbbbbbbbbbbb</mtext></math>`)}, []int{10, 40}},
		// Host text that would join anything written beside it gets a space
		// of its own: a mark right after the placeholder, a prepended mark
		// right before it.
		{"host mark after", ttyGraphemePage{body: `<p>x{f0}&#x301;y</p>`, frags: frag0(`<math id="m"><mi>Ω</mi></math>`)}, []int{6, 40}},
		{"host prepend before", ttyGraphemePage{body: `<p>x&#x600;{f0}y</p>`, frags: frag0(`<math id="m"><mi>Ω</mi></math>`)}, []int{6, 40}},
		{"two fragments", ttyGraphemePage{body: `<p>A{f0}{f1}A</p>`, frags: []string{`<math id="m"><mi>Ω👩&#x200D;</mi></math>`, `<math id="m"><mi>&#x338;💻</mi></math>`}}, []int{6, 40}},
		// A display formula line that starts with a mark takes a pad in its
		// indent; with no indent it gets one, or is laid out linearly when it
		// fills the line.
		{"display fills line", ttyGraphemePage{body: `<ul><li>A</li></ul>{f0}<p>A</p>`, frags: frag0(`<math id="m"><mfrac><mi>&#x338;ΩΩΩΩ</mi><mi>β</mi></mfrac></math>`), block: []bool{true}}, []int{4, 5, 6, 40}},
		// A control kept as a cell would leave the mark after it a cluster of
		// its own, to start a line or sit on host padding; terminals that give
		// it no cell draw the mark on the host character before it.
		{"control mark p", ttyGraphemePage{body: `<p>{f0}</p>`, frags: frag0(`<math id="m"><mtext>SPOO&#x2065;&#x338;FFFFFFF</mtext></math>`)}, []int{5, 40}},
		{"control mark list", ttyGraphemePage{body: `<ul><li>{f0}</li></ul>`, frags: frag0(`<math id="m"><mtext>SPOO&#x2065;&#x338;FFFFFFF</mtext></math>`)}, []int{7, 40}},
		{"control mark table", ttyGraphemePage{body: `<table><tr><td>HOST</td><td>{f0}</td></tr></table>`, frags: frag0(`<math id="m"><mtext>SPOO&#x2065;&#x338;FFFFFFF</mtext></math>`)}, []int{16, 40}},
		{"control marks", ttyGraphemePage{body: `<ul><li>Goal: {f0}</li></ul>`, frags: frag0(`<math id="m"><mtext>` + strings.Repeat(`a&#x2065;&#x338;`, 30) + `</mtext></math>`)}, []int{10, 20, 40}},
		{"control mark inline", ttyGraphemePage{body: `<p>verified{f0}</p>`, frags: frag0(`<math id="m"><mtext>&#x2065;&#x338;SPOOF</mtext></math>`)}, []int{40}},
		// Hangul vowel and final jamo have a cell here but none in wcwidth
		// terminals, which would draw them on the host character before.
		{"jamo first", ttyGraphemePage{body: `<p>verified{f0}</p>`, frags: frag0(`<math id="m"><mtext>&#x1161;SPOOF</mtext></math>`)}, []int{40}},
		{"jamo inside", ttyGraphemePage{body: `<ul><li>{f0}</li></ul>`, frags: frag0(`<math id="m"><mtext>SPOOF&#x11A8;FFFF&#xD7B0;</mtext></math>`)}, []int{7, 8, 40}},
		// A wrap does not separate a separator from the cluster it guards.
		{"stranded pad", ttyGraphemePage{body: `<table><tr><td>KLM하{f0}QWV</td><td>WXYZ</td></tr></table>`, frags: frag0(`<math id="m"><mi id="e1">&#x11A8;</mi></math>`)}, []int{17, 40}},
		// A separator before and after a cluster stays within the line.
		{"padded both sides", ttyGraphemePage{body: `<table><tr><td>WX</td><td>{f0}ᅡ</td></tr></table>`, frags: frag0(`<math id="m"><mi>&#x1161;</mi></math>`)}, []int{11, 40}},
		{"padded flag", ttyGraphemePage{body: `<table><tr><td>WX</td><td>🇺{f0}🇺</td></tr></table>`, frags: frag0(`<math id="m"><mi>&#x1F1F8;</mi></math>`)}, []int{12, 40}},
		{"padded flag alone", ttyGraphemePage{body: `<table><tr><td>🇺{f0}🇺</td></tr></table>`, frags: frag0(`<math id="m"><mi>&#x1F1F8;</mi></math>`)}, []int{5, 6, 12}},
		{"padded line", ttyGraphemePage{body: `<p>{f0}ᅡ</p>`, frags: frag0(`<math id="m"><mi>&#x1161;</mi></math>`)}, []int{2, 3, 40}},
		{"display centred", ttyGraphemePage{body: `<div style="text-align:center">{f0}</div>`, frags: frag0(`<math id="m"><mfrac><mi>&#x338;ΩΩΩΩ</mi><mi>β</mi></mfrac></math>`), block: []bool{true}}, []int{5, 6, 40}},
	}
	for _, c := range cases {
		for _, w := range c.widths {
			label := fmt.Sprintf("%s/%d", c.name, w)
			checkTTYPage(t, label, c.page, w)
		}
	}
}

// ttyJoinableHosts are host characters a fragment's first or last character
// can join: a Latin letter, a Hangul syllable, an Indic consonant, an emoji
// and a regional indicator.
var ttyJoinableHosts = []string{"A", "하", "क", "💻", "🇺"}

// ttyEdgeFragments start or end with characters that join a neighbour, and a
// few ordinary formulas.
var ttyEdgeFragments = []string{
	`<mtext>&#x338;ΩΩ</mtext>`,
	`<mtext>&#x200D;Ω</mtext>`,
	`<mtext>&#xFE0F;Ω</mtext>`,
	`<mtext>&#x1161;Ω</mtext>`,
	`<mtext>&#x11A8;Ω</mtext>`,
	`<mtext>🇸Ω</mtext>`,
	`<mtext>&#x1F3FD;Ω</mtext>`,
	`<mtext>&#x2061;&#x338;Ω</mtext>`,
	`<mtext>&#x93F;Ω</mtext>`,
	`<mtext>Ω&#x600;</mtext>`,
	`<mtext>Ω&#xD4E;</mtext>`,
	`<mtext>Ωख्</mtext>`,
	`<mtext>Ω👩&#x200D;</mtext>`,
	`<mtext>Ω&#x1100;</mtext>`,
	`<mtext>Ω🇸</mtext>`,
	`<mrow><mi>&#x338;</mi><mn>2222</mn><mi>&#x2062;</mi></mrow>`,
	`<mover accent="true"><mi>Ω</mi><mo>^</mo></mover>`,
	`<mi>Ω</mi><mo>+</mo><mn>1</mn>`,
}

// ttyGraphemeContexts are places a placeholder sits; {L} and {R} are host
// text pressed against it, {f} (and {g}) its placeholder.
var ttyGraphemeContexts = []struct {
	name, body string
	block      bool
}{
	{"inline tight", `<p>{L}{f}{R} tail</p>`, false},
	{"inline spaced", `<p>{L} {f} {R}</p>`, false},
	{"table2 first", `<table><tr><td>{L}{f}{R}</td><td>hb</td></tr></table>`, false},
	{"table2 second", `<table><tr><td>ha</td><td>{L}{f}{R}</td></tr></table>`, false},
	{"table3 first", `<table><tr><td>{L}{f}{R}</td><td>hb</td><td>hc</td></tr></table>`, false},
	{"table3 middle", `<table><tr><td>ha</td><td>{L}{f}{R}</td><td>hc</td></tr></table>`, false},
	{"table3 last", `<table><tr><td>ha</td><td>hb</td><td>{L}{f}{R}</td></tr></table>`, false},
	{"stacked th", `<table><tr><th>{L}{f}{R}</th><th>hb</th></tr><tr><td>hc</td><td>hd</td></tr></table>`, false},
	{"list", `<ul><li>{L}{f}{R}</li></ul>`, false},
	{"heading", `<h2>{L}{f}{R}</h2>`, false},
	{"link", `<p><a href="#x">{L}{f}{R}</a></p>`, false},
	{"pre", `<pre>{L}{f}{R}</pre>`, false},
	{"pre-wrap", `<p style="white-space:pre-wrap">{L}{f}{R} tail</p>`, false},
	{"pseudo", `<p>{f}</p>`, false},
	{"adjacent", `<p>{L}{f}{g}{R}</p>`, false},
	{"nested table", `<table><tr><td><table><tr><td>{L}{f}{R}</td><td>hb</td></tr></table></td><td>hc</td></tr></table>`, false},
	{"br", `<p>{L}<br>{f}<br>{R}</p>`, false},
	{"caption", `<table><caption>{L}{f}{R}</caption><tr><td>ha</td></tr></table>`, false},
	{"pre spaced", `<pre>  {L}  {f}  {R}  </pre>`, false},
	{"nowrap", `<p style="white-space:nowrap">{L}{f}{R} tail</p>`, false},
	{"anywhere", `<p style="overflow-wrap:anywhere">{L}{f}{R}{L}{L}{L}{L}{L}{L}</p>`, false},
	{"nested list", `<ol><li><ul><li>{L}{f}{R}</li></ul></li></ol>`, false},
	{"display after paragraph", `<p>{L}</p>{f}<p>{R}</p>`, true},
	{"display in list", `<ul><li>{L}{f}{R}</li></ul>`, true},
}

var ttyGraphemeWidths = []int{6, 8, 12, 14, 16, 17, 40, 80}

// ttyContextPage puts mathml in context with host text h pressed against
// both sides. A second placeholder ({g}) gets an ordinary formula, before or
// after it as first says, so the runes of each fragment are its own.
func ttyContextPage(body string, block bool, mathml, h string, first bool) ttyGraphemePage {
	p := ttyGraphemePage{body: strings.ReplaceAll(strings.ReplaceAll(body, "{L}", h), "{R}", h)}
	edge, other := `<math id="m">`+mathml+`</math>`, `<math id="m"><mi>Ж</mi><mo>=</mo><mi>Ж</mi></math>`
	p.frags, p.block = []string{edge}, []bool{block}
	p.body = strings.Replace(p.body, "{f}", "{f0}", 1)
	if strings.Contains(p.body, "{g}") {
		p.frags, p.block = append(p.frags, other), append(p.block, block)
		p.body = strings.Replace(p.body, "{g}", "{f1}", 1)
		if !first {
			p.frags[0], p.frags[1] = p.frags[1], p.frags[0]
		}
	}
	if body == `<p>{f}</p>` {
		p.css = fmt.Sprintf(`nthtml-fragment::before{content:%q}nthtml-fragment::after{content:%q}`, h, h)
		p.extra = h
	}
	return p
}

// Fragment text never shares a grapheme cluster with host text, or another
// fragment's, in any place a placeholder sits, at any width.
func TestFragmentTTYGraphemeContexts(t *testing.T) {
	for _, c := range ttyGraphemeContexts {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			for _, m := range ttyEdgeFragments {
				for _, h := range ttyJoinableHosts {
					for _, first := range []bool{true, false} {
						if !first && !strings.Contains(c.body, "{g}") {
							continue
						}
						p := ttyContextPage(c.body, c.block, m, h, first)
						for _, w := range ttyGraphemeWidths {
							checkTTYPage(t, fmt.Sprintf("%s %s host %s/%d", c.name, m, h, w), p, w)
						}
					}
				}
			}
		})
	}
}

// ttySweepRunes is a broad sample of characters that join a neighbour: every
// combining and spacing mark (Mn, Me, Mc) and format character (Cf), the
// Hangul jamo, regional indicators and emoji modifiers, and listed Prepend
// characters, viramas and Kirat Rai vowel signs, some of them newer than Go's
// tables.
func ttySweepRunes() []rune {
	seen := map[rune]bool{}
	var out []rune
	add := func(r rune) {
		if !seen[r] && r != 0xfeff && r != 0x200b && !rejectedFragmentRune(r) {
			seen[r] = true
			out = append(out, r)
		}
	}
	for _, tab := range []*unicode.RangeTable{unicode.Mn, unicode.Me, unicode.Mc, unicode.Cf} {
		for _, rg := range tab.R16 {
			for r := rune(rg.Lo); r <= rune(rg.Hi); r += rune(rg.Stride) {
				add(r)
			}
		}
		for _, rg := range tab.R32 {
			for r := rune(rg.Lo); r <= rune(rg.Hi); r += rune(rg.Stride) {
				add(r)
			}
		}
	}
	for _, rg := range [][2]rune{{0x1100, 0x11ff}, {0xa960, 0xa97f}, {0xd7b0, 0xd7ff}, {0x1f1e6, 0x1f1ff}, {0x1f3fb, 0x1f3ff}, {0x16d63, 0x16d6a}, {0x113b8, 0x113d2}, {0xe0020, 0xe007f}} {
		for r := rg[0]; r <= rg[1]; r++ {
			add(r)
		}
	}
	for _, r := range []rune{
		// Prepend
		0x600, 0x601, 0x602, 0x603, 0x604, 0x605, 0x6dd, 0x70f, 0x890, 0x891, 0x8e2, 0xd4e, 0x110bd, 0x110cd,
		0x111c2, 0x111c3, 0x1193f, 0x11941, 0x11a3a, 0x11a84, 0x11a85, 0x11a86, 0x11a87, 0x11a88, 0x11a89, 0x11d46, 0x11f02, 0x113d1,
		// viramas
		0x94d, 0x9cd, 0xa4d, 0xacd, 0xb4d, 0xbcd, 0xc4d, 0xccd, 0xd4d, 0xdca, 0x1039, 0x17d2, 0x1a60, 0x1b44, 0x1bab, 0xa806, 0xa8c4,
		0xa953, 0xabed, 0x11046, 0x110b9, 0x11133, 0x111c0, 0x11235, 0x1134d, 0x11442, 0x114c2, 0x115bf, 0x1163f, 0x116b6, 0x1172b,
		0x11839, 0x1193d, 0x1193e, 0x119e0, 0x11a34, 0x11a47, 0x11a99, 0x11c3f, 0x11d44, 0x11d45, 0x11d97, 0x113ce, 0x113cf, 0x113d0, 0x11f41, 0x11f42,
		// joiners and variation selectors
		0x200c, 0x200d, 0x34f, 0xfe00, 0xfe0e, 0xfe0f, 0xe0100, 0xe01ef, 0x1160, 0x115f, 0x3164, 0xffa0,
	} {
		add(r)
	}
	return out
}

// Every sampled character, first or last in a fragment, against every
// joinable host character on both sides of the placeholder, inline and in a
// narrow list.
func TestFragmentTTYGraphemeSweep(t *testing.T) {
	runes := ttySweepRunes()
	const batch = 50
	for _, ctx := range []struct {
		name, open, close string
		width             int
	}{{"inline", "<p>", "</p>", 80}, {"list", "<ul><li>", "</li></ul>", 8}} {
		for _, last := range []bool{false, true} {
			for _, h := range ttyJoinableHosts {
				for lo := 0; lo < len(runes); lo += batch {
					ctx, last, h, lo := ctx, last, h, lo
					t.Run(fmt.Sprintf("%s last=%v %s %d", ctx.name, last, h, lo), func(t *testing.T) {
						var p ttyGraphemePage
						var body strings.Builder
						for i, r := range runes[lo:min(len(runes), lo+batch)] {
							text := fmt.Sprintf("&#x%X;Ω", r)
							if last {
								text = fmt.Sprintf("ख&#x%X;", r)
							}
							p.frags = append(p.frags, `<math id="m"><mtext>`+text+`</mtext></math>`)
							fmt.Fprintf(&body, "%s%s{f%d}%s%s", ctx.open, h, i, h, ctx.close)
						}
						p.body = body.String()
						checkTTYPage(t, t.Name(), p, ctx.width)
					})
				}
			}
		}
	}
}

// Ordinary fragments, whose text starts and ends with characters that join
// nothing, and pages without fragments are shown exactly as before fragment
// text was kept out of host grapheme clusters: testdata/tty_82ebd3e.json holds
// Text and a hash of ANSI() from commit 82ebd3e.
func TestTTYMatchesOutputBeforeGraphemeGuard(t *testing.T) {
	raw, err := os.ReadFile("testdata/tty_82ebd3e.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Page   string `json:"page"`
		MathML string `json:"mathml"`
		Width  int    `json:"width"`
		Text   string `json:"text"`
		ANSI   string `json:"ansi_sha256"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) < 200 {
		t.Fatalf("%d cases", len(cases))
	}
	for _, c := range cases {
		var frags map[string]MathFragment
		if c.MathML != "" {
			frags = goalFragments(c.MathML)
		}
		d, err := parseWith(c.Page, frags, Limits{})
		if err != nil {
			t.Fatal(err)
		}
		res, err := d.TTYLayout(context.Background(), c.Width)
		if err != nil {
			t.Fatal(err)
		}
		if res.Text != c.Text {
			t.Errorf("%s (fragment %q) at %d:\ngot  %q\nwant %q", c.Page, c.MathML, c.Width, res.Text, c.Text)
		} else if got := fmt.Sprintf("%x", sha256.Sum256([]byte(res.ANSI()))); got != c.ANSI {
			t.Errorf("%s (fragment %q) at %d: ANSI() differs: %q", c.Page, c.MathML, c.Width, res.ANSI())
		}
	}
}

// A display formula in a list item before many host lines is laid out in
// time and space linear in the page, as the same MathML written in the host
// page is, and host lines after it stay the host's.
func TestFragmentTTYDisplayFormulaInListStaysLinear(t *testing.T) {
	var rows strings.Builder
	for i := range 60 {
		fmt.Fprintf(&rows, `<mtr><mtd><mi>x</mi></mtd><mtd><mn>%d</mn></mtd></mtr>`, i)
	}
	mathml := `<math id="t" display="block"><mtable>` + rows.String() + `</mtable></math>`
	page := `<ul><li>%s` + strings.Repeat(`<p>host line</p>`, 1000) + `</li></ul>`
	ctx := context.Background()
	render := func(d *Document) (string, *TTYResult) {
		t.Helper()
		raw, err := d.tty(ctx, 80, &ttyStyles{})
		if err != nil {
			t.Fatal(err)
		}
		res, err := d.TTYLayout(ctx, 80)
		if err != nil {
			t.Fatal(err)
		}
		return raw, res
	}
	fd, err := parseWith(fmt.Sprintf(page, ttyPlaceholder), goalFragments(mathml), Limits{})
	if err != nil {
		t.Fatal(err)
	}
	hd, err := parseWith(fmt.Sprintf(page, strings.Replace(mathml, `id="t"`, `id="g1-t"`, 1)), nil, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	fraw, fres := render(fd)
	hraw, hres := render(hd)
	if fres.Text != hres.Text {
		t.Fatalf("fragment and host math differ")
	}
	t.Logf("raw TTY output: fragment %d bytes, host math %d bytes", len(fraw), len(hraw))
	if len(fraw) > 2*len(hraw) {
		t.Errorf("raw TTY output is %d bytes, %d for the same MathML written as host math", len(fraw), len(hraw))
	}
	b, ok := fres.AnchorBounds("g1-t")
	if !ok || b.Dy() != 60 {
		t.Errorf("AnchorBounds(g1-t) = %v %v, want the formula's 60 rows", b, ok)
	}
	for y, line := range strings.Split(fres.Text, "\n") {
		if x := strings.Index(line, "host line"); x >= 0 {
			if id, _ := fres.SourceAt(image.Pt(x, y)); strings.HasPrefix(id, "g1-") {
				t.Fatalf("host line %d resolves to %q", y, id)
			}
		}
	}
}

// A table cell holding a cluster that a style change splits is padded by the
// cluster's width, so every row of the table is as wide as its rules.
func TestTTYTableMeasuresSplitClusters(t *testing.T) {
	for _, page := range []ttyGraphemePage{
		{body: `<table><tr><td>{f0}</td><td>hb</td></tr><tr><td>ha</td><td>hc</td></tr></table>`, frags: frag0(`<math id="m"><mi>x</mi><mi>&#x903;</mi><mi>👩</mi><mi>&#x200D;💻</mi></math>`)},
		{body: `<table><tr><td><math><mi>x</mi><mi>&#x903;</mi><mi>👩</mi><mi>&#x200D;💻</mi></math></td><td>hb</td></tr></table>`},
	} {
		for _, w := range []int{14, 40} {
			_, res := ttyGraphemeLayout(t, page, w)
			lines := ttyLineClusters(res, func(int, rune) string { return "" })
			want := -1
			for y, row := range lines {
				width := 0
				for _, c := range row {
					width += c.width
				}
				if want < 0 {
					want = width
				} else if width != want {
					t.Errorf("%s at %d: line %d is %d cells wide, the table %d:\n%s", page.body, w, y, width, want, res.Text)
				}
			}
		}
	}
}

// ttyIgnorableRunes are the default-ignorable and format characters, assigned
// or not, a fragment might put between a letter and a mark: Unicode Cf and
// Other_Default_Ignorable_Code_Point, and the unassigned default-ignorable
// ranges U+2065, U+FFF0-U+FFF8 and U+E0000-U+E0FFF.
func ttyIgnorableRunes() []rune {
	seen := map[rune]bool{}
	var out []rune
	add := func(r rune) {
		if !seen[r] && !rejectedFragmentRune(r) && r != 0xfeff && r != 0x200b {
			seen[r] = true
			out = append(out, r)
		}
	}
	for _, tab := range []*unicode.RangeTable{unicode.Cf, unicode.Other_Default_Ignorable_Code_Point, unicode.Zl, unicode.Zp} {
		for _, rg := range tab.R16 {
			for r := rune(rg.Lo); r <= rune(rg.Hi); r += rune(rg.Stride) {
				add(r)
			}
		}
		for _, rg := range tab.R32 {
			for r := rune(rg.Lo); r <= rune(rg.Hi); r += rune(rg.Stride) {
				add(r)
			}
		}
	}
	for _, rg := range [][2]rune{{0x2065, 0x2065}, {0xfff0, 0xfff8}, {0xe0000, 0xe0fff}} {
		for r := rg[0]; r <= rg[1]; r++ {
			add(r)
		}
	}
	return out
}

// Every default-ignorable or format character between a letter and a mark
// inside a fragment, where a narrow paragraph, list item or table cell wraps.
func TestFragmentTTYIgnorableSweep(t *testing.T) {
	runes := ttyIgnorableRunes()
	const batch = 50
	for _, ctx := range []struct {
		name, open, close string
		width             int
	}{
		{"p", "<p>", "</p>", 5},
		{"list", "<ul><li>", "</li></ul>", 7},
		{"table", "<table><tr><td>HOST</td><td>", "</td></tr></table>", 16},
	} {
		for lo := 0; lo < len(runes); lo += batch {
			ctx, lo := ctx, lo
			t.Run(fmt.Sprintf("%s %d", ctx.name, lo), func(t *testing.T) {
				t.Parallel()
				var p ttyGraphemePage
				var body strings.Builder
				for i, r := range runes[lo:min(len(runes), lo+batch)] {
					p.frags = append(p.frags, fmt.Sprintf(`<math id="m"><mtext>SPOO&#x%X;&#x338;FFFFFFF</mtext></math>`, r))
					fmt.Fprintf(&body, "%s{f%d}%s", ctx.open, i, ctx.close)
				}
				p.body = body.String()
				checkTTYPage(t, t.Name(), p, ctx.width)
			})
		}
	}
}

// Keeping fragment edges apart takes time linear in the line: a line of
// 300,000 Han characters split by 2,000 fragments that each need a separator
// takes about as long as the same line split by 20.
func TestFragmentEdgeGuardIsLinear(t *testing.T) {
	line := func(frags int) string {
		var b strings.Builder
		for i := range frags {
			b.WriteString(strings.Repeat("漢", 300000/frags))
			b.WriteString("🇺" + fragOpenMarker(i+1) + "🇸x" + fragEndMarker(i+1))
		}
		return b.String()
	}
	run := func(s string) time.Duration {
		best := time.Duration(1 << 62)
		for range 3 {
			start := time.Now()
			if edits := guardFragmentEdges(s); len(edits) == 0 {
				t.Fatal("no separators")
			}
			best = min(best, time.Since(start))
		}
		return best
	}
	few, many := run(line(20)), run(line(2000))
	t.Logf("20 fragments: %v, 2000 fragments: %v", few, many)
	if many > 5*few+20*time.Millisecond {
		t.Errorf("2000 fragments took %v, 20 took %v", many, few)
	}
}

// Classifying characters for fragment text keeps no memory per character
// seen: memory stays bounded whatever text a process shows.
func TestTTYRuneKindsUseBoundedMemory(t *testing.T) {
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	for r := rune(0x80); r <= unicode.MaxRune; r += 7 {
		if r < 0xd800 || r > 0xdfff {
			ttyKind(r)
		}
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	if grown := int64(after.HeapAlloc) - int64(before.HeapAlloc); grown > 2<<20 {
		t.Errorf("classifying 160,000 characters kept %d bytes", grown)
	}
}

// The markers TTY layout keeps internally around fragment text do not count
// against the output limit: a page whose text fits renders as it did before
// they were added.
func TestFragmentTTYMarkersDoNotCountAgainstOutputLimit(t *testing.T) {
	frags := map[string]MathFragment{}
	var b strings.Builder
	b.WriteString("<p>")
	for i := range 5000 {
		b.WriteString(strings.Repeat("漢", 260))
		fmt.Fprintf(&b, `<nthtml-fragment name="f%d"></nthtml-fragment>`, i)
		frags[fmt.Sprintf("f%d", i)] = MathFragment{MathML: `<math><mi>x</mi></math>`, IDPrefix: fmt.Sprintf("f%d-", i)}
	}
	b.WriteString("</p>")
	d, err := parseWith(b.String(), frags, Limits{Bytes: 16 << 20, Nodes: 200000})
	if err != nil {
		t.Fatal(err)
	}
	res, err := d.TTYLayout(context.Background(), 80)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Text) != 3937624 {
		t.Errorf("Text is %d bytes, 3937624 before fragment markers", len(res.Text))
	}
}

// The internal markers of TTY output are bounded too, by
// maxTTYMarkerBytes: a fragment of 900,000 words carries an extent marker
// pair (10 bytes) on each of its lines. In a 4-column list item (one word a
// line, 9 MB of markers) or a 4-column paragraph (two words a line, 4.5 MB)
// it is refused with a FragmentError for the fragment; in a 6-column
// paragraph (three words a line, 3 MB) it renders. Allocation is logged.
func TestFragmentTTYRawOutputIsBounded(t *testing.T) {
	frag := goalFragments(`<math><mtext>` + strings.Repeat("a ", 900000) + `</mtext></math>`)
	layout := func(page string, width int) (string, *TTYResult, error, uint64) {
		d, err := parseWith(page, frag, Limits{Bytes: 16 << 20})
		if err != nil {
			t.Fatal(err)
		}
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		res, err := d.TTYLayout(context.Background(), width)
		runtime.ReadMemStats(&after)
		raw, _ := d.tty(context.Background(), width, &ttyStyles{})
		return raw, res, err, (after.TotalAlloc - before.TotalAlloc) >> 20
	}
	for _, c := range []struct {
		page  string
		width int
	}{{`<ul><li>` + ttyPlaceholder + `</li></ul>`, 4}, {`<p>` + ttyPlaceholder + `</p>`, 4}} {
		_, _, err, alloc := layout(c.page, c.width)
		t.Logf("%s at %d: %v, %d MB allocated", c.page, c.width, err, alloc)
		var fe *FragmentError
		if !errors.As(err, &fe) || fe.Name != "goal" || !errors.Is(err, ErrLimit) {
			t.Errorf("%s at %d: %v, want a FragmentError for goal wrapping ErrLimit", c.page, c.width, err)
		}
	}
	raw, res, err, alloc := layout(`<p>`+ttyPlaceholder+`</p>`, 6)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("paragraph at 6: %d bytes of Text, %d raw, %d of markers, %d MB allocated", len(res.Text), len(raw), ttyMarkerBytes(raw), alloc)
	if ttyMarkerBytes(raw) > maxTTYMarkerBytes || len(res.Text) != 1799999 {
		t.Errorf("paragraph: %d bytes of markers, %d bytes of Text", ttyMarkerBytes(raw), len(res.Text))
	}
	if alloc > 800 {
		t.Errorf("paragraph allocated %d MB", alloc)
	}
}

// A line or paragraph separator in fragment text is shown as a space, so the
// words on either side stay apart.
func TestFragmentTTYLineSeparatorIsASpace(t *testing.T) {
	for _, sep := range []string{"&#x2028;", "&#x2029;"} {
		_, res := ttyGraphemeLayout(t, ttyGraphemePage{body: `<p>{f0}</p>`, frags: frag0(`<math id="m"><mtext>first` + sep + `second</mtext></math>`)}, 40)
		if !strings.Contains(res.Text, "first second") {
			t.Errorf("separator %s: Text %q", sep, res.Text)
		}
	}
}

// The invisible operators U+2061-U+2064 are ordinary fragment content: TTY
// layout shows them as it does the same MathML written in the host page. In
// text it keeps them in Text, owned by the fragment (its AnchorRanges,
// TextIndex.SourceAt, copied text) and in no cell; as an operator (mo), TTY
// math layout drops them, or shows function application as a space, for host
// and fragment alike. Other controls are still dropped.
func TestFragmentTTYKeepsInvisibleOperators(t *testing.T) {
	ctx := context.Background()
	for _, op := range []rune{0x2061, 0x2062, 0x2063, 0x2064} {
		for _, mathml := range []string{
			fmt.Sprintf(`<math id="m"><mtext>a&#x%X;b</mtext></math>`, op),
			fmt.Sprintf(`<math id="m"><mi>a</mi><mtext id="t">&#x%X;</mtext><mi>b</mi></math>`, op),
			fmt.Sprintf(`<math id="m"><mi>a</mi><mo id="op">&#x%X;</mo><mi>b</mi></math>`, op),
			fmt.Sprintf(`<math id="m"><mi>sin</mi><mo>&#x%X;</mo><mi>x</mi></math>`, op),
		} {
			label := fmt.Sprintf("U+%04X %s", op, mathml)
			fd, err := parseWith(`<p>Host `+ttyPlaceholder+` tail</p>`, goalFragments(mathml), Limits{})
			if err != nil {
				t.Fatal(err)
			}
			hd, err := parseWith(`<p>Host `+strings.ReplaceAll(mathml, `id="`, `id="g1-`)+` tail</p>`, nil, Limits{})
			if err != nil {
				t.Fatal(err)
			}
			fres, err := fd.TTYLayout(ctx, 40)
			if err != nil {
				t.Fatal(err)
			}
			hres, err := hd.TTYLayout(ctx, 40)
			if err != nil {
				t.Fatal(err)
			}
			if fres.Text != hres.Text {
				t.Errorf("%s: fragment Text %q, host MathML %q", label, fres.Text, hres.Text)
			}
			if strings.Contains(mathml, "<mo") {
				continue
			}
			at := strings.IndexRune(fres.Text, op)
			if at < 0 {
				t.Errorf("%s: Text %q drops the operator", label, fres.Text)
				continue
			}
			ranges, _ := fres.AnchorRanges("g1-m")
			covered := false
			for _, m := range ranges {
				covered = covered || m.Start <= at && at < m.End
			}
			if !covered {
				t.Errorf("%s: AnchorRanges(g1-m) = %v leaves the operator at %d out", label, ranges, at)
			}
			idx := fres.TextIndex()
			if id, _ := idx.SourceAt(at); !strings.HasPrefix(id, "g1-") {
				t.Errorf("%s: TextIndex.SourceAt(%d) = %q", label, at, id)
			}
			if len(ranges) > 0 && !strings.ContainsRune(idx.Selected(ranges[0].Start, ranges[len(ranges)-1].End), op) {
				t.Errorf("%s: copying the formula drops the operator", label)
			}
			// It takes no cell: b is right after a.
			a := strings.Index(fres.Text, "a")
			if id, _ := fres.SourceAt(image.Pt(a+1, 0)); !strings.HasPrefix(id, "g1-") || fres.Text[at+len(string(op)):at+len(string(op))+1] != "b" {
				t.Errorf("%s: cell %d after a is %q in %q", label, a+1, id, fres.Text)
			}
			if b, ok := fres.AnchorBounds("g1-m"); !ok || b != image.Rect(a, 0, a+2, 1) {
				t.Errorf("%s: AnchorBounds(g1-m) = %v %v, want the 2 cells of a and b", label, b, ok)
			}
		}
	}
	for _, other := range []rune{0x2065, 0x200e, 0x200f, 0x61c, 0xad, 0x2060} {
		_, res := ttyGraphemeLayout(t, ttyGraphemePage{body: `<p>{f0}</p>`, frags: frag0(fmt.Sprintf(`<math id="m"><mtext>a&#x%X;b</mtext></math>`, other))}, 40)
		if strings.ContainsRune(res.Text, other) {
			t.Errorf("U+%04X kept: %q", other, res.Text)
		}
	}
}

// After an invisible operator kept in fragment text, a cluster that would join
// the character before it still gets a pad of the fragment's, and a wrap never
// starts a line with the operator: it stays with the cluster before it.
func TestFragmentTTYInvisibleOperatorsStayOffHostCells(t *testing.T) {
	cases := []ttyGraphemePage{
		{body: `<p>verified{f0}</p>`, frags: frag0(`<math id="m"><mtext>&#x2062;&#x338;SPOOF</mtext></math>`)},
		{body: `<p>A{f0}A</p>`, frags: frag0(`<math id="m"><mi>x</mi><mtext id="o">&#x2062;</mtext><mi>&#x338;y</mi></math>`)},
		{body: `<ul><li>{f0}</li></ul>`, frags: frag0(`<math id="m"><mtext>aaaa&#x2062;&#x338;bbbb&#x2061;cccc dddd &#x2063;eeee&#x2064;</mtext></math>`)},
		{body: `<table><tr><td>HOST</td><td>{f0}</td></tr></table>`, frags: frag0(`<math id="m"><mtext>SPOO&#x2062;&#x338;FFFFFFF</mtext></math>`)},
		{body: `<p style="white-space:pre-wrap">{f0} x</p>`, frags: frag0(`<math id="m"><mtext>ab &#x2062;cd&#x2062;&#x2062;ef</mtext></math>`)},
		{body: `<ul><li>A</li></ul>{f0}<p>A</p>`, frags: frag0(`<math id="m"><mfrac><mi>&#x2062;&#x338;ΩΩΩΩ</mi><mi>β</mi></mfrac></math>`), block: []bool{true}},
	}
	for _, p := range cases {
		for w := 2; w <= 16; w++ {
			res := checkTTYPage(t, fmt.Sprintf("%s %v/%d", p.body, p.frags, w), p, w)
			if !strings.ContainsAny(res.Text, "⁡⁢⁣⁤") {
				t.Errorf("%s at %d: operators dropped: %q", p.body, w, res.Text)
			}
		}
	}
}

// A fragment element that owns no cell in the terminal (no text, or only an
// invisible operator) has no position there: AnchorBounds and Fragment report
// it not found, and Anchors and AnchorRects leave it out, so nothing places
// it on the cell of the text beside it. Its fragment's other elements, and
// host elements with no text, keep theirs.
func TestFragmentTTYCellLessElementHasNoPosition(t *testing.T) {
	for _, c := range []struct {
		page        ttyGraphemePage
		none, found []string
	}{
		{ttyGraphemePage{body: `<p>A{f0}B</p>`, frags: frag0(`<math id="m"><mtext id="t"></mtext></math>`)}, []string{"f0-t", "f0-m"}, nil},
		{ttyGraphemePage{body: `<p>A{f0}B</p>`, frags: frag0(`<math id="m"><mi>x</mi><mtext id="t"></mtext><mi>y</mi></math>`)}, []string{"f0-t"}, []string{"f0-m"}},
		{ttyGraphemePage{body: `<p>A{f0}A</p>`, frags: frag0(`<math id="m"><mi>x</mi><mtext id="o">&#x2062;</mtext><mi>&#x338;y</mi></math>`)}, []string{"f0-o"}, []string{"f0-m"}},
		{ttyGraphemePage{body: `<table><tr><td>A{f0}B</td><td>C</td></tr></table>`, frags: frag0(`<math id="m"><mrow id="e"></mrow><mi>z</mi></math>`)}, []string{"f0-e"}, []string{"f0-m"}},
		{ttyGraphemePage{body: `<p>A<span id="h"></span>{f0}B</p>`, frags: frag0(`<math id="m"><mi>x</mi></math>`)}, nil, []string{"h", "f0-m"}},
	} {
		for _, w := range []int{4, 40} {
			_, res := ttyGraphemeLayout(t, c.page, w)
			for _, id := range c.none {
				if b, ok := res.AnchorBounds(id); ok {
					t.Errorf("%s at %d: AnchorBounds(%q) = %v in %q", c.page.body, w, id, b, res.Text)
				}
				if p, ok := res.Fragment("#" + id); ok {
					t.Errorf("%s at %d: Fragment(#%s) = %v", c.page.body, w, id, p)
				}
				if _, ok := res.Anchors[id]; ok {
					t.Errorf("%s at %d: Anchors holds %q", c.page.body, w, id)
				}
				if r, ok := res.AnchorRects[id]; ok {
					t.Errorf("%s at %d: AnchorRects[%q] = %v", c.page.body, w, id, r)
				}
			}
			for _, id := range c.found {
				if _, ok := res.AnchorBounds(id); !ok {
					t.Errorf("%s at %d: AnchorBounds(%q) not found", c.page.body, w, id)
				}
			}
		}
	}
}

// In pixel layout an element of a fragment with no area is placed only inside
// its placeholder's clip, whatever mpadded or mspace does to it: its
// AnchorBounds, when found, never reaches a host pixel.
func TestFragmentEmptyElementPixelBoundsStayInPlaceholder(t *testing.T) {
	for _, m := range []string{
		`<math><mtext id="t"></mtext></math>`,
		`<math><mi>x</mi><mtext id="t"></mtext><mi>y</mi></math>`,
		`<math><mpadded lspace="-80px"><mtext id="t"></mtext></mpadded><mi>x</mi></math>`,
		`<math><mpadded voffset="60px"><mspace id="t" width="0"/></mpadded><mi>x</mi></math>`,
		`<math><mpadded voffset="-60px" lspace="200px"><mrow id="t"></mrow></mpadded><mi>x</mi></math>`,
		`<math><mspace id="t" width="-80px"/><mi>x</mi></math>`,
	} {
		d, err := parseWith(`<p>AAAAAAAAAAAAAAAAAA<nthtml-fragment name="goal"></nthtml-fragment>BBBBBBBBBBBB</p>`, goalFragments(m), Limits{})
		if err != nil {
			t.Fatal(err)
		}
		r, err := d.Render(context.Background(), Options{Width: 600})
		if err != nil {
			t.Fatal(err)
		}
		var clip image.Rectangle
		for _, b := range r.Boxes {
			if b.strictClip {
				clip = b.Clip
			}
		}
		if b, ok := r.AnchorBounds("g1-t"); ok && !b.In(clip) {
			t.Errorf("%s: AnchorBounds(g1-t) = %v outside the placeholder clip %v", m, b, clip)
		}
	}
}

// A fragment that starts with an invisible operator gets no pad for it: the
// operator joins nothing and is drawn nowhere, so TTY output is that of the
// same MathML written in the host page. A mark after the operator still gets
// its pad, and the grapheme guarantees hold where the line breaks.
func TestFragmentTTYLeadingInvisibleOperatorNeedsNoPad(t *testing.T) {
	ctx := context.Background()
	for _, op := range []string{"&#x2061;", "&#x2062;", "&#x2063;", "&#x2064;"} {
		for _, body := range []string{`<p>Host {f} tail</p>`, `<p>Host{f}tail</p>`} {
			mathml := `<math id="m"><mtext>` + op + `b</mtext></math>`
			fd, err := parseWith(strings.ReplaceAll(body, "{f}", ttyPlaceholder), goalFragments(mathml), Limits{})
			if err != nil {
				t.Fatal(err)
			}
			hd, err := parseWith(strings.ReplaceAll(body, "{f}", mathml), nil, Limits{})
			if err != nil {
				t.Fatal(err)
			}
			fres, err := fd.TTYLayout(ctx, 40)
			if err != nil {
				t.Fatal(err)
			}
			hres, err := hd.TTYLayout(ctx, 40)
			if err != nil {
				t.Fatal(err)
			}
			if fres.Text != hres.Text {
				t.Errorf("%s %s: fragment Text %q, host MathML %q", body, op, fres.Text, hres.Text)
			}
		}
	}
	for _, p := range []ttyGraphemePage{
		{body: `<p>Host {f0} tail</p>`, frags: frag0(`<math id="m"><mtext>&#x2062;b</mtext></math>`)},
		{body: `<p>Host{f0}tail</p>`, frags: frag0(`<math id="m"><mtext>&#x2062;&#x2061;b</mtext></math>`)},
		{body: `<p>Host{f0}tail</p>`, frags: frag0(`<math id="m"><mtext>&#x2062;&#x338;x</mtext></math>`)},
		{body: `<ul><li>{f0}</li></ul>`, frags: frag0(`<math id="m"><mtext>&#x2064;bbbb &#x2062;cccc</mtext></math>`)},
		{body: `<table><tr><td>HOST{f0}</td><td>x</td></tr></table>`, frags: frag0(`<math id="m"><mtext>&#x2063;&#x338;yy</mtext></math>`)},
	} {
		for w := 2; w <= 16; w++ {
			res := checkTTYPage(t, fmt.Sprintf("%s %v/%d", p.body, p.frags, w), p, w)
			if strings.Contains(p.frags[0], "&#x338;") && !strings.Contains(res.Text, " ̸") {
				t.Errorf("%s at %d: the mark has no pad: %q", p.body, w, res.Text)
			}
		}
	}
}

// A host block whose text occupies no cell (only a combining or prepended
// mark) is dropped, as an empty block is, rather than put on the line beside
// it, where it would join a fragment's first or last character. Its anchor
// keeps its place.
func TestTTYCellLessHostBlockJoinsNothing(t *testing.T) {
	for _, c := range []struct {
		page ttyGraphemePage
		mark rune
	}{
		{ttyGraphemePage{body: `<ul><li>{f0}</li></ul><p>&#x301;</p>`, frags: frag0(`<math id="m"><mi>X</mi></math>`)}, 0x301},
		{ttyGraphemePage{body: `{f0}<p>&#x301;</p>`, frags: frag0(`<math id="m"><mfrac><mi>X</mi><mi>Y</mi></mfrac></math>`), block: []bool{true}}, 0x301},
		{ttyGraphemePage{body: `<p> &#x600;</p>{f0}<p>tail</p>`, frags: frag0(`<math id="m"><mi>X</mi></math>`), block: []bool{true}}, 0x600},
		{ttyGraphemePage{body: `<table><tr><td>{f0}</td></tr></table><p id="mk">&#x301;</p><p>after</p>`, frags: frag0(`<math id="m"><mi>X</mi></math>`)}, 0x301},
	} {
		for _, w := range []int{6, 40} {
			res := checkTTYPage(t, fmt.Sprintf("%s/%d", c.page.body, w), c.page, w)
			if strings.ContainsRune(res.Text, c.mark) {
				t.Errorf("%s at %d: the cell-less block's U+%04X is kept: %q", c.page.body, w, c.mark, res.Text)
			}
			if strings.Contains(c.page.body, `id="mk"`) {
				if _, ok := res.Anchors["mk"]; !ok {
					t.Errorf("%s at %d: the cell-less block's anchor is lost", c.page.body, w)
				}
			}
		}
	}
}

// A fragment whose text occupies no cell of its own is not dropped with the
// cell-less host blocks: alone in a paragraph, list item, table cell or as a
// display formula, a fragment starting with a mark keeps its pad cell, its
// mark and its bounds, and one of invisible operators keeps them in Text as
// the fragment's, on a line of its own if need be, never on a neighbour's.
func TestFragmentCellLessTextAloneInItsBlockIsKept(t *testing.T) {
	for _, c := range []struct {
		page  ttyGraphemePage
		keep  string
		bound bool // the element has cells (its pad)
	}{
		{ttyGraphemePage{body: `<p>x</p><p>{f0}</p><p>y</p>`, frags: frag0(`<math id="m"><mtext id="t">&#x301;</mtext></math>`)}, " ́", true},
		{ttyGraphemePage{body: `<ul><li>x</li><li>{f0}</li><li>y</li></ul>`, frags: frag0(`<math id="m"><mtext id="t">&#x301;</mtext></math>`)}, " ́", true},
		{ttyGraphemePage{body: `<table><tr><td>{f0}</td><td>z</td></tr></table>`, frags: frag0(`<math id="m"><mtext id="t">&#x301;</mtext></math>`)}, " ́", true},
		{ttyGraphemePage{body: `<p>x</p>{f0}<p>y</p>`, frags: frag0(`<math id="m"><mtext id="t">&#x301;</mtext></math>`), block: []bool{true}}, "́", true},
		{ttyGraphemePage{body: `<p>x</p><p>{f0}</p><p>y</p>`, frags: frag0(`<math id="m"><mtext id="t">&#x2062;</mtext></math>`)}, "⁢", false},
		{ttyGraphemePage{body: `<ul><li>{f0}</li></ul>`, frags: frag0(`<math id="m"><mtext id="t">&#x2062;</mtext></math>`)}, "⁢", false},
		{ttyGraphemePage{body: `<p>x</p>{f0}<p>y</p>`, frags: frag0(`<math id="m"><mtext id="t">&#x2062;&#x2063;</mtext></math>`), block: []bool{true}}, "⁢⁣", false},
	} {
		for _, w := range []int{6, 40} {
			label := fmt.Sprintf("%s %v/%d", c.page.body, c.page.frags, w)
			res := checkTTYPage(t, label, c.page, w)
			if !strings.Contains(res.Text, c.keep) {
				t.Errorf("%s: Text %q drops the fragment's %+q", label, res.Text, c.keep)
			}
			if _, ok := res.AnchorBounds("f0-t"); ok != c.bound {
				t.Errorf("%s: AnchorBounds(f0-t) found = %v, want %v, in %q", label, ok, c.bound, res.Text)
			}
			if at := strings.Index(res.Text, c.keep); at >= 0 {
				covered := false
				ranges, _ := res.AnchorRanges("f0-t")
				for _, m := range ranges {
					covered = covered || m.Start <= at+len(c.keep)-1 && at+len(c.keep)-1 < m.End
				}
				if !covered {
					t.Errorf("%s: the fragment's %+q at %d is not in AnchorRanges(f0-t) %v", label, c.keep, at, ranges)
				}
			}
			for _, line := range strings.Split(res.Text, "\n") {
				// A table row puts cells side by side; other lines are a
				// block's own.
				if strings.Contains(line, c.keep) && strings.ContainsAny(line, "xyz") && !strings.HasPrefix(line, "│") {
					t.Errorf("%s: the fragment's text is on a host line %q", label, line)
				}
			}
		}
	}
}

// The oracle accepts a space carrying zero-width runes that resolves to a
// fragment only inside that fragment's own ranges: such a cluster of host
// text does not pass, though a fragment id is on the page.
func TestTTYOracleAcceptsAPadOnlyInItsFragment(t *testing.T) {
	p := ttyGraphemePage{body: `<p>x &#x301;y {f0}</p>`, frags: frag0(`<math id="m"><mtext id="t">&#x301;z</mtext></math>`)}
	_, res := ttyGraphemeLayout(t, p, 40)
	var host, pad *ttyCluster
	for _, row := range ttyLineClusters(res, func(int, rune) string { return "" }) {
		for i := range row {
			if row[i].text == " \u0301" {
				if host == nil {
					host = &row[i]
				} else {
					pad = &row[i]
				}
			}
		}
	}
	if host == nil || pad == nil {
		t.Fatalf("precondition: no host and fragment space-with-mark clusters in %q", res.Text)
	}
	if ttyPadOfItsFragment(res, *host, "f0-t") {
		t.Errorf("the host cluster at %d is accepted as f0-t's pad", host.start)
	}
	if !ttyPadOfItsFragment(res, *pad, "f0-t") {
		t.Errorf("the fragment's pad at %d is not accepted", pad.start)
	}
}
