package document

import (
	"context"
	"image"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"github.com/clipperhouse/uax29/v2/graphemes"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
)

// TextRun maps UTF-8 byte offsets to a visible text rectangle.
// For Typeset runs, CharX holds the right-edge X coordinate of each rune in
// Text[Start:End].
type TextRun struct {
	Start, End int
	Bounds     image.Rectangle
	CharX      []int
	SourceID   string
	// clip, when set, is the placeholder box a fragment run is confined to:
	// the run is hit only by an area that touches it.
	clip image.Rectangle
	// cellLess marks fragment text that occupies no cell (an invisible
	// operator in TTY layout): its offsets are its fragment's, but no area
	// hits it and it is never the run nearest an offset outside it.
	cellLess bool
}

// SourceScope describes a visible identified HTML element in document order,
// its nearest enclosing identified ancestor (ParentID), and its tag name.
type SourceScope struct {
	ID       string
	ParentID string
	Tag      string
	// Fragment names the MathFragment the element came from, or "" for host
	// elements.
	Fragment string
}

// TextIndex is a layout-specific text snapshot. Typeset runs are words or
// styled fragments; TTY runs are lines. Offsets must not cross layout snapshots.
// With Cells (TTY layout), text maps to cells by whole grapheme cluster, as
// TTY layout measures it: a hit returns a whole cluster, Range widens a range
// to whole clusters, and Regions covers whole clusters' cells. Reading an
// index never changes what it answers: a TextIndex may be copied, and shared
// by concurrent readers. Its fields must not be changed once it is built.
type TextIndex struct {
	Text  string
	Runs  []TextRun
	Cells bool
	// cells holds the cluster map of the lines of a TTY index read so far,
	// shared by copies; nil for an index built by hand, whose lines are
	// segmented on each read.
	cells *cellMap
}

// cellMap is the per-line cluster map of a TTY TextIndex, built as lines are
// read: line starts once, each line's clusters on first reading. It keeps at
// most maxCachedClusters clusters, except a single line longer than that,
// which it holds whole, alone.
type cellMap struct {
	once     sync.Once
	starts   []int // offset of each line in Text
	mu       sync.Mutex
	lines    map[int][]cellCluster // by line start
	clusters int                   // clusters held in lines
}

// maxCachedClusters bounds the clusters a cellMap keeps: a line that would
// take it past the bound makes the map start over with that line alone, so
// a single line longer than the bound is held whole.
const maxCachedClusters = 1 << 20

// cellCluster is a grapheme cluster of a line of a TTY TextIndex: its bytes
// in Text and its cells on the line.
type cellCluster struct{ start, end, col, width int }

// lineStart returns the offset in t.Text of the line holding byte off.
func (t *TextIndex) lineStart(off int) int {
	off = max(0, min(len(t.Text), off))
	if c := t.cells; c != nil {
		c.once.Do(func() {
			c.starts = append(c.starts, 0)
			for i := 0; i < len(t.Text); {
				j := strings.IndexByte(t.Text[i:], '\n')
				if j < 0 {
					break
				}
				i += j + 1
				c.starts = append(c.starts, i)
			}
		})
		return c.starts[sort.Search(len(c.starts), func(i int) bool { return c.starts[i] > off })-1]
	}
	return strings.LastIndexByte(t.Text[:off], '\n') + 1
}

// lineClusters returns the grapheme clusters of the line of t.Text holding
// byte off, with their columns, measured as TTY layout measures them. The
// returned slice is shared and must not be changed.
func (t *TextIndex) lineClusters(off int) []cellCluster {
	start := t.lineStart(off)
	c := t.cells
	if c != nil {
		c.mu.Lock()
		cs, ok := c.lines[start]
		c.mu.Unlock()
		if ok {
			return cs
		}
	}
	end := strings.IndexByte(t.Text[start:], '\n')
	if end < 0 {
		end = len(t.Text)
	} else {
		end += start
	}
	var out []cellCluster
	col := 0
	for g := graphemes.FromString(t.Text[start:end]); g.Next(); {
		w := ttyClusterWidth(g.Value())
		out = append(out, cellCluster{start + g.Start(), start + g.End(), col, w})
		col += w
	}
	if c != nil {
		c.mu.Lock()
		if c.lines == nil || c.clusters+len(out) > maxCachedClusters {
			c.lines, c.clusters = map[int][]cellCluster{}, 0
		}
		c.lines[start] = out
		c.clusters += len(out)
		c.mu.Unlock()
	}
	return out
}

// clusterAt returns the index in cs of the cluster holding byte off, or
// len(cs) when off is at or past the line's end.
func clusterAt(cs []cellCluster, off int) int {
	return sort.Search(len(cs), func(i int) bool { return cs[i].end > off })
}

// lineCols returns the columns of the cells of Text[a:b], a range on one
// line whose clusters are cs: from the first cell of the cluster holding a to
// the last cell of the cluster holding b-1.
func lineCols(cs []cellCluster, a, b int) (int, int) {
	end := 0
	if n := len(cs); n > 0 {
		end = cs[n-1].col + cs[n-1].width
	}
	x0, x1 := end, end
	if i := clusterAt(cs, a); i < len(cs) {
		x0 = cs[i].col
	}
	if b > a {
		if j := clusterAt(cs, b-1); j < len(cs) {
			x1 = cs[j].col + cs[j].width
		}
	} else {
		x1 = x0
	}
	return x0, x1
}

type Match struct{ Start, End int }

func anchorName(n *node) string {
	if id := n.attrs["id"]; id != "" {
		return id
	}
	if n.tag == "a" {
		return n.attrs["name"]
	}
	if isControl(n) {
		return "nthtml-control-" + strconv.Itoa(n.hostSeq)
	}
	return ""
}

// Fragment decodes local-only fragment destinations, including "#" for top.
func Fragment(href string) (string, bool) {
	if !strings.HasPrefix(href, "#") {
		return "", false
	}
	name, err := url.PathUnescape(href[1:])
	return name, err == nil
}
func normalizeAnchorID(idOrHref string) (string, bool) {
	if strings.HasPrefix(idOrHref, "#") {
		return Fragment(idOrHref)
	}
	return idOrHref, idOrHref != ""
}

// Sources returns visible identified HTML elements (id or <a name>) and form
// controls in document order. Controls without an id use nthtml-control-N, where
// N is the parsed element sequence number, counting host nodes only: the
// content of a MathFragment never changes a control's ID. These IDs also appear
// in Result.Boxes.
// Each entry includes its enclosing identified ParentID, honoring display:none.
func (d *Document) Sources(ctx context.Context) ([]SourceScope, error) {
	if d == nil || d.root == nil {
		return nil, nil
	}
	seen := map[string]bool{}
	var out []SourceScope
	var walk func(*node, style, string) error
	walk = func(n *node, parent style, parentID string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if n.tag == "" {
			return nil
		}
		s := d.styled(n, parent)
		if s.display == "none" {
			return nil
		}
		curParent := parentID
		if id := anchorName(n); id != "" && !seen[id] {
			seen[id] = true
			out = append(out, SourceScope{ID: id, ParentID: parentID, Tag: n.tag, Fragment: n.fragment})
			curParent = id
		}
		for _, c := range displayedChildren(n) {
			if err := walk(c, s, curParent); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(d.root, style{rootSize: 16, size: 16, line: 22}, ""); err != nil {
		return nil, err
	}
	return out, nil
}

// ParentID returns the nearest visible enclosing identified ancestor's ID for
// id (or #fragment), or "" if id is top-level, hidden, or absent.
func (d *Document) ParentID(id string) string {
	name, ok := normalizeAnchorID(id)
	if !ok || name == "" {
		return ""
	}
	scopes, err := d.Sources(context.Background())
	if err != nil {
		return ""
	}
	for _, sc := range scopes {
		if sc.ID == name {
			return sc.ParentID
		}
	}
	return ""
}

// RootID returns the outermost visible enclosing identified ancestor's ID for
// id (or id itself if top-level), or "" if id is hidden or absent.
func (d *Document) RootID(id string) string {
	name, ok := normalizeAnchorID(id)
	if !ok || name == "" {
		return ""
	}
	scopes, err := d.Sources(context.Background())
	if err != nil {
		return ""
	}
	parents := make(map[string]string, len(scopes))
	exists := false
	for _, sc := range scopes {
		parents[sc.ID] = sc.ParentID
		if sc.ID == name {
			exists = true
		}
	}
	if !exists {
		return ""
	}
	cur := name
	for range len(scopes) + 1 {
		p := parents[cur]
		if p == "" {
			return cur
		}
		cur = p
	}
	return cur
}

func (r *Result) Fragment(href string) (image.Point, bool) {
	if r == nil {
		return image.Point{}, false
	}
	name, ok := Fragment(href)
	if !ok {
		return image.Point{}, false
	}
	if name == "" {
		return image.Point{}, true
	}
	p, ok := r.Anchors[name]
	return p, ok
}

// AnchorBounds returns the laid-out pixel bounding box for id (or #fragment).
func (r *Result) AnchorBounds(idOrHref string) (image.Rectangle, bool) {
	if r == nil {
		return image.Rectangle{}, false
	}
	name, ok := normalizeAnchorID(idOrHref)
	if !ok {
		return image.Rectangle{}, false
	}
	if name == "" {
		return r.Bounds(), true
	}
	var out image.Rectangle
	for _, b := range r.Boxes {
		if b.Anchor == name || b.SourceID == name {
			if rect := visibleBounds(b); !rect.Empty() {
				out = out.Union(rect)
			}
		}
	}
	if !out.Empty() {
		return out, true
	}
	if p, exists := r.Anchors[name]; exists {
		return image.Rect(p.X, p.Y, p.X+1, p.Y+1), true
	}
	return image.Rectangle{}, false
}

// SourceAt returns the innermost HTML element ID at pixel point p.
func (r *Result) SourceAt(p image.Point) (string, bool) {
	if r == nil {
		return "", false
	}
	for i := len(r.Boxes) - 1; i >= 0; i-- {
		b := r.Boxes[i]
		if !b.hidden && b.SourceID != "" && p.In(b.Bounds) && (b.Clip.Empty() || p.In(b.Clip)) {
			return b.SourceID, true
		}
	}
	return r.TextIndex().HitSource(image.Rect(p.X, p.Y, p.X+1, p.Y+1))
}

func (r *TTYResult) Fragment(href string) (image.Point, bool) {
	if r == nil {
		return image.Point{}, false
	}
	name, ok := Fragment(href)
	if !ok {
		return image.Point{}, false
	}
	if name == "" {
		return image.Point{}, true
	}
	p, ok := r.Anchors[name]
	return p, ok
}

// AnchorBounds returns the terminal-cell bounding box for id (or #fragment).
// An element inside a MathFragment is bounded by the cells of its own text,
// and one that owns no cell is not found.
func (r *TTYResult) AnchorBounds(idOrHref string) (image.Rectangle, bool) {
	if r == nil {
		return image.Rectangle{}, false
	}
	name, ok := normalizeAnchorID(idOrHref)
	if !ok {
		return image.Rectangle{}, false
	}
	if name == "" {
		lines := strings.Count(r.Text, "\n") + 1
		w := max(1, r.width)
		return image.Rect(0, 0, w, lines), true
	}
	if r.fragIDs[name] {
		// An element inside a MathFragment is bounded by the cells of its own
		// text, never by the rows it shares with host text; one that owns no
		// cell has no bounds.
		if rect, exists := r.fragBounds[name]; exists && !rect.Empty() {
			return rect, true
		}
		return image.Rectangle{}, false
	}
	if rect, exists := r.AnchorRects[name]; exists && !rect.Empty() {
		return rect, true
	}
	if p, exists := r.Anchors[name]; exists {
		w := max(1, r.width)
		return image.Rect(p.X, p.Y, w, p.Y+1), true
	}
	return image.Rectangle{}, false
}

// SourceAt returns the innermost HTML element ID at terminal cell p (col, line).
// Elements inside a MathFragment answer only for the cells of their own text.
func (r *TTYResult) SourceAt(p image.Point) (string, bool) {
	if r == nil || p.Y < 0 {
		return "", false
	}
	for _, s := range r.fragSpans {
		if p.In(s.cells) {
			return s.ids[len(s.ids)-1], true
		}
	}
	if p.Y < len(r.lineSources) && r.lineSources[p.Y] != "" {
		return r.lineSources[p.Y], true
	}
	return r.TextIndex().HitSource(image.Rect(p.X, p.Y, p.X+1, p.Y+1))
}
func (r *Result) TextIndex() *TextIndex {
	out := &TextIndex{}
	if r == nil {
		return out
	}
	var l *layout
	if r.document != nil {
		l = &layout{
			ctx:   context.Background(),
			d:     r.document,
			opts:  r.opts,
			lim:   r.limits,
			faces: map[faceKey]font.Face{},
			fonts: map[string]*opentype.Font{},
		}
		defer func() {
			for _, f := range l.faces {
				f.Close()
			}
		}()
	}
	var text strings.Builder
	for _, b := range r.Boxes {
		if b.hidden || b.Tag != "text" || b.Text == "" {
			continue
		}
		clean := strings.Map(func(r rune) rune {
			if unicode.IsControl(r) && r != '\n' && r != '\t' {
				return -1
			}
			return r
		}, b.Text)
		bounds := b.Bounds
		if bounds.Empty() {
			bounds = b.InkBounds
		}
		charX := measureRunCharX(l, b, clean, bounds)
		var clip image.Rectangle
		if b.strictClip {
			// Fragment text keeps only what its placeholder shows, so
			// what is clipped away is neither searched nor hit.
			var ok bool
			if clean, charX, bounds, ok = visibleText(clean, charX, bounds, visibleBounds(b)); !ok {
				continue
			}
			clip = b.Clip
		}
		if text.Len() > 0 {
			text.WriteString(b.TextPrefix)
		}
		start := text.Len()
		text.WriteString(clean)
		out.Runs = append(out.Runs, TextRun{
			Start:    start,
			End:      text.Len(),
			Bounds:   bounds,
			CharX:    charX,
			SourceID: b.SourceID,
			clip:     clip,
		})
	}
	out.Text = text.String()
	return out
}

// visibleText trims the text of a run laid out in bounds, with character
// right edges charX, to the characters whose advance shows in vis, and
// returns them with their edges and vis as the run's bounds; false when no
// character shows.
func visibleText(clean string, charX []int, bounds, vis image.Rectangle) (string, []int, image.Rectangle, bool) {
	if vis.Empty() {
		return "", nil, vis, false
	}
	lo, hi, first, last := -1, -1, 0, 0
	prev, i := bounds.Min.X, 0
	for off, r := range clean {
		x := prev
		if i < len(charX) {
			x = charX[i]
		}
		if max(prev, x) > vis.Min.X && min(prev, x) < vis.Max.X {
			if lo < 0 {
				lo, first = off, i
			}
			hi, last = off+utf8.RuneLen(r), i
		}
		prev = x
		i++
	}
	if lo < 0 {
		return "", nil, vis, false
	}
	kept := make([]int, 0, last-first+1)
	for _, x := range charX[first:min(len(charX), last+1)] {
		kept = append(kept, min(vis.Max.X, max(vis.Min.X, x)))
	}
	return clean[lo:hi], kept, vis, true
}

func measureRunCharX(l *layout, b Box, clean string, bounds image.Rectangle) []int {
	n := utf8.RuneCountInString(clean)
	if n == 0 {
		return nil
	}
	charX := make([]int, 0, n)
	if l != nil && b.FontSize > 0 {
		st := style{
			size:          b.FontSize,
			bold:          b.Bold,
			mono:          b.Monospace,
			family:        b.FontFamily,
			italic:        b.Italic,
			smallCaps:     b.SmallCaps,
			wordSpacing:   b.WordSpacing,
			letterSpacing: b.LetterSpacing,
		}
		f := l.face(st)
		for idx, ch := range clean {
			end := idx + utf8.RuneLen(ch)
			x := bounds.Min.X + l.measureTextStyled(st, f, clean[:end])
			charX = append(charX, min(bounds.Max.X, max(bounds.Min.X, x)))
		}
		if len(charX) > 0 {
			charX[len(charX)-1] = bounds.Max.X
		}
		return charX
	}
	for i := 0; i < n; i++ {
		charX = append(charX, bounds.Min.X+(i+1)*bounds.Dx()/n)
	}
	return charX
}

func (r *TTYResult) TextIndex() *TextIndex {
	out := &TextIndex{Cells: true, cells: &cellMap{}}
	if r == nil {
		return out
	}
	out.Text = r.Text
	offset, span := 0, 0
	for y, line := range strings.Split(r.Text, "\n") {
		if line != "" {
			srcID := ""
			if y < len(r.lineSources) {
				srcID = r.lineSources[y]
			}
			// Fragment text is its own run, confined to its cells; the rest
			// of the line is the line's.
			at := offset
			host := func(end int) {
				if end > at {
					x0 := ansi.StringWidth(line[:at-offset])
					out.Runs = append(out.Runs, TextRun{
						Start:    at,
						End:      end,
						Bounds:   image.Rect(x0, y, x0+ansi.StringWidth(line[at-offset:end-offset]), y+1),
						SourceID: srcID,
					})
				}
			}
			for ; span < len(r.fragSpans) && r.fragSpans[span].end <= offset+len(line); span++ {
				s := r.fragSpans[span]
				host(s.start)
				out.Runs = append(out.Runs, TextRun{Start: s.start, End: s.end, Bounds: s.cells, SourceID: s.ids[len(s.ids)-1], clip: s.cells, cellLess: s.cells.Empty()})
				at = s.end
			}
			host(offset + len(line))
		}
		offset += len(line) + 1
	}
	return out
}

// Search is literal, Unicode simple-case-insensitive, and collapses whitespace.
// It scans in linear time, caps queries at 256 runes, and returns at most 1000 matches.
func (t *TextIndex) Search(query string) []Match {
	if t == nil || len(query) > 1024 || utf8.RuneCountInString(query) > 256 {
		return nil
	}
	q := []rune(strings.ToLower(strings.Join(strings.Fields(query), " ")))
	if len(q) == 0 || len(q) > 256 {
		return nil
	}
	failure := make([]int, len(q))
	for i, j := 1, 0; i < len(q); i++ {
		for j > 0 && q[i] != q[j] {
			j = failure[j-1]
		}
		if q[i] == q[j] {
			j++
		}
		failure[i] = j
	}
	starts := make([]int, len(q))
	matched, count := 0, 0
	space := false
	var out []Match
	for offset, r := range t.Text {
		end := offset + utf8.RuneLen(r)
		if unicode.IsSpace(r) {
			if space {
				continue
			}
			r = ' '
			space = true
		} else {
			space = false
			r = unicode.ToLower(r)
		}
		starts[count%len(q)] = offset
		count++
		for matched > 0 && r != q[matched] {
			matched = failure[matched-1]
		}
		if r == q[matched] {
			matched++
		}
		if matched == len(q) {
			out = append(out, Match{starts[(count-len(q))%len(q)], end})
			if len(out) == 1000 {
				return out
			}
			matched = failure[matched-1]
		}
	}
	return out
}
func (t *TextIndex) Range(start, end int) (int, int) {
	if start > end {
		start, end = end, start
	}
	start = max(0, min(len(t.Text), start))
	end = max(0, min(len(t.Text), end))
	for start > 0 && start < len(t.Text) && !utf8.RuneStart(t.Text[start]) {
		start--
	}
	for end < len(t.Text) && !utf8.RuneStart(t.Text[end]) {
		end++
	}
	if t.Cells {
		// Whole grapheme clusters, as TTY layout gives them cells.
		if cs := t.lineClusters(start); len(cs) > 0 {
			if i := clusterAt(cs, start); i < len(cs) {
				start = cs[i].start
			}
		}
		if end > start {
			if cs := t.lineClusters(end - 1); len(cs) > 0 {
				if j := clusterAt(cs, end-1); j < len(cs) {
					end = max(end, cs[j].end)
				}
			}
		}
	}
	return start, end
}
func (t *TextIndex) Selected(start, end int) string {
	if t == nil {
		return ""
	}
	start, end = t.Range(start, end)
	return t.Text[start:end]
}
func (t *TextIndex) Regions(start, end int) []image.Rectangle {
	if t == nil {
		return nil
	}
	start, end = t.Range(start, end)
	var regions []image.Rectangle
	// The clusters of the line last looked at, local to this call: runs come
	// line by line.
	var line []cellCluster
	lineAt, lineEnd := -1, -1
	for _, run := range t.Runs {
		if run.End <= start || run.Start >= end {
			continue
		}
		rect := run.Bounds
		a, b := max(start, run.Start), min(end, run.End)
		if t.Cells {
			if a < lineAt || a > lineEnd {
				lineAt = t.lineStart(a)
				if lineEnd = strings.IndexByte(t.Text[lineAt:], '\n'); lineEnd < 0 {
					lineEnd = len(t.Text)
				} else {
					lineEnd += lineAt
				}
				line = t.lineClusters(a)
			}
			rect.Min.X, rect.Max.X = lineCols(line, a, b)
		} else if a > run.Start || b < run.End {
			sub := t.Text[run.Start:run.End]
			nRunes := max(1, utf8.RuneCountInString(sub))
			x := run.Bounds.Min.X
			minX, maxX := run.Bounds.Min.X, run.Bounds.Max.X
			i := 0
			for offset, r := range sub {
				pos := run.Start + offset
				var nextX int
				if i < len(run.CharX) {
					nextX = run.CharX[i]
				} else {
					nextX = run.Bounds.Min.X + (i+1)*run.Bounds.Dx()/nRunes
				}
				if pos == a {
					minX = x
				}
				if pos+utf8.RuneLen(r) == b {
					maxX = nextX
				}
				x = nextX
				i++
			}
			rect.Min.X = minX
			rect.Max.X = max(minX+1, maxX)
		}
		if !run.clip.Empty() {
			rect = rect.Intersect(run.clip)
		}
		if rect.Empty() {
			continue
		}
		// Runs of one cluster (a cell-less run of fragment text and the
		// run of its pad, say) give the same cells: each cell is given once.
		if n := len(regions); n > 0 && rect.In(regions[n-1]) {
			continue
		} else if n > 0 && regions[n-1].In(rect) {
			regions[n-1] = rect
			continue
		}
		regions = append(regions, rect)
	}
	return regions
}

// Hit returns the visible character range nearest an area in both Typeset and
// TTY modes.
func (t *TextIndex) Hit(area image.Rectangle) (Match, bool) {
	if t == nil || area.Empty() {
		return Match{}, false
	}
	best := -1
	distance := int(^uint(0) >> 1)
	for i, run := range t.Runs {
		if run.cellLess || !run.clip.Empty() && !area.Overlaps(run.clip) {
			continue // fragment text is hit only inside its placeholder
		}
		dx := max(0, run.Bounds.Min.X-area.Max.X+1, area.Min.X-run.Bounds.Max.X+1)
		dy := max(0, run.Bounds.Min.Y-area.Max.Y+1, area.Min.Y-run.Bounds.Max.Y+1)
		d := dy*100000 + dx
		if d < distance {
			distance = d
			best = i
		}
	}
	if best < 0 {
		return Match{}, false
	}
	run := t.Runs[best]
	if t.Cells {
		// The first cluster of the run with a cell at or after the area,
		// whole.
		cs := t.lineClusters(run.Start)
		i := max(clusterAt(cs, run.Start), sort.Search(len(cs), func(i int) bool { return cs[i].col+cs[i].width > area.Min.X }))
		for ; i < len(cs) && cs[i].start < run.End; i++ {
			if c := cs[i]; c.width > 0 {
				return Match{c.start, c.end}, true
			}
		}
		return Match{run.End, run.End}, true
	}
	sub := t.Text[run.Start:run.End]
	nRunes := max(1, utf8.RuneCountInString(sub))
	x := run.Bounds.Min.X
	i := 0
	for offset, r := range sub {
		var nextX int
		if i < len(run.CharX) {
			nextX = run.CharX[i]
		} else {
			nextX = run.Bounds.Min.X + (i+1)*run.Bounds.Dx()/nRunes
		}
		if max(x+1, nextX) > area.Min.X {
			return Match{run.Start + offset, run.Start + offset + utf8.RuneLen(r)}, true
		}
		x = nextX
		i++
	}
	return Match{run.End, run.End}, true
}

// SourceAt returns the HTML element SourceID owning the text run at or nearest
// UTF-8 byte offset. Text of a MathFragment owns only the offsets inside it:
// host text with no id of its own beside it never resolves to a fragment id.
func (t *TextIndex) SourceAt(offset int) (string, bool) {
	return t.sourceAt(offset, image.Rectangle{})
}

// sourceAt is SourceAt for a hit on area: when area is set, a fragment run
// whose placeholder area does not touch owns no offset, so a hit beside a
// placeholder never resolves to the fragment text next to it in Text. A
// fragment run is never the nearest run for an offset outside it.
func (t *TextIndex) sourceAt(offset int, area image.Rectangle) (string, bool) {
	if t == nil || len(t.Runs) == 0 {
		return "", false
	}
	eligible := func(run TextRun) bool {
		return run.SourceID != "" && (area.Empty() || run.clip.Empty() || area.Overlaps(run.clip))
	}
	for _, run := range t.Runs {
		if offset >= run.Start && offset < run.End && eligible(run) {
			return run.SourceID, true
		}
	}
	best := ""
	bestDist := int(^uint(0) >> 1)
	for _, run := range t.Runs {
		if !eligible(run) || !run.clip.Empty() || run.cellLess {
			continue
		}
		d := 0
		if offset < run.Start {
			d = run.Start - offset
		} else if offset >= run.End {
			d = offset - run.End + 1
		}
		if d < bestDist {
			bestDist = d
			best = run.SourceID
		}
	}
	return best, best != ""
}

// HitSource returns the HTML element SourceID nearest area in either Typeset
// or TTY coordinates.
func (t *TextIndex) HitSource(area image.Rectangle) (string, bool) {
	hit, ok := t.Hit(area)
	if !ok {
		return "", false
	}
	return t.sourceAt(hit.Start, area)
}
