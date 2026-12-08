package document

import (
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/clipperhouse/uax29/v2/graphemes"
)

// A MathFragment's TTY text is bracketed by extent markers carrying the node
// id of its root, so that TTY layout knows which cells are a fragment's
// whether or not its elements have ids. Composition closes the extent open at
// a line break and reopens it on the next line (boxLines), so every final line
// carries its own, and indents, list markers and table cells composed around a
// line stay outside it. Fragments do not nest, so at most one extent is open
// and its end needs no id. The markers are kept short, as a long wrapped
// fragment carries a pair on every line.
const (
	fragMarkerPrefix = "\x1b]F"
	fragOpenPrefix   = "\x1b]F="
	fragEndPrefix    = "\x1b]F\x07"
)

// ttyMarkerBytes returns the bytes of s taken by extent markers. They are
// internal, like nothing a page shows, so the TTY output limit does not count
// them; maxTTYMarkerBytes bounds them.
func ttyMarkerBytes(s string) int {
	n := 0
	for {
		i := strings.Index(s, fragMarkerPrefix)
		if i < 0 {
			return n
		}
		end := strings.IndexByte(s[i:], '\x07')
		if end < 0 {
			return n
		}
		n += end + 1
		s = s[i+end+1:]
	}
}

func fragOpenMarker(id int) string { return fragOpenPrefix + strconv.Itoa(id) + "\x07" }

// maxTTYMarkerBytes bounds the internal fragment extent markers TTY output
// carries, which maxTTYBytes leaves out: a fragment wrapped over many lines
// carries a marker pair on each. It counts those markers only, so output
// without fragments is bounded by maxTTYBytes alone.
const maxTTYMarkerBytes = maxTTYBytes

// ttyLimitError is a TTY limit, what, that tripped on the text of the
// fragment whose root has node id root (0 for host text). TTY layout turns it
// into a limit error, a FragmentError naming that fragment when there is one
// (fragLimit).
type ttyLimitError struct {
	root int
	what string
}

func (e *ttyLimitError) Error() string { return limitError(e.what).Error() }
func (e *ttyLimitError) Unwrap() error { return ErrLimit }

// ttyBudget counts what a TTY output budget has taken, by who wrote it, to
// decide whom a limit error blames. A fragment owns the text of its extents
// (pads included), any escape sequence inside them, and its extent markers.
// Composition on an output line outside extents (indentation, list markers,
// borders, padding, the line break, style and link markers reopened at a
// line start) is the host's when the line holds host text (anything but
// spaces and box-drawing rules), and otherwise the fragment's with the most
// text on that line, which caused the line.
type ttyBudget struct {
	host            int         // bytes the host owns
	own, ownMarkers map[int]int // bytes and extent marker bytes by fragment root id
	order           []int       // fragments in the order first met
	ext             int         // the extent open
	lineRest        int         // the current line's bytes outside extents
	lineHost        bool        // the current line holds host text
	lineOwn         map[int]int // the current line's text by fragment
}

func (b *ttyBudget) meet(id int) {
	if b.own == nil {
		b.own, b.ownMarkers, b.lineOwn = map[int]int{}, map[int]int{}, map[int]int{}
	}
	if _, ok := b.own[id]; !ok {
		b.own[id] = 0
		b.order = append(b.order, id)
	}
}

// addHost counts n bytes the host owns (separators between parts).
func (b *ttyBudget) addHost(n int) { b.host += n }

// add counts s, text written to the budget's output in order.
func (b *ttyBudget) add(s string) {
	for i := 0; i < len(s); {
		switch s[i] {
		case 0x1b:
			k := max(1, ttyEscapeLen(s[i:]))
			if id, open, ok := fragMarker(s[i : i+k]); ok {
				if open {
					b.meet(id)
					b.ownMarkers[id] += k
					b.ext = id
				} else {
					if b.ext != 0 {
						b.ownMarkers[b.ext] += k
					}
					b.ext = 0
				}
			} else if b.ext != 0 {
				b.own[b.ext] += k
				b.lineOwn[b.ext] += k
			} else {
				b.lineRest += k
			}
			i += k
		case '\n':
			b.lineRest++
			b.endLine()
			i++
		default:
			j := strings.IndexAny(s[i:], "\x1b\n")
			if j < 0 {
				j = len(s) - i
			}
			if b.ext != 0 {
				b.own[b.ext] += j
				b.lineOwn[b.ext] += j
			} else {
				b.lineRest += j
				if !b.lineHost {
					b.lineHost = ttyHostText(s[i : i+j])
				}
			}
			i += j
		}
	}
}

// ttyHostText reports whether s, text outside fragment extents, holds host
// text: anything but spaces and box-drawing rules.
func ttyHostText(s string) bool {
	for _, r := range s {
		if r != ' ' && r != ttyPad && !(r >= 0x2500 && r <= 0x257f) {
			return true
		}
	}
	return false
}

// lineOwner is the owner of the current line's composition: 0 for the host,
// else a fragment root id.
func (b *ttyBudget) lineOwner() int {
	if b.lineHost || len(b.lineOwn) == 0 {
		return 0
	}
	best := 0
	for _, id := range b.order {
		if n, ok := b.lineOwn[id]; ok && (best == 0 || n > b.lineOwn[best]) {
			best = id
		}
	}
	return best
}

func (b *ttyBudget) endLine() {
	if owner := b.lineOwner(); owner == 0 {
		b.host += b.lineRest
	} else {
		b.own[owner] += b.lineRest
	}
	b.lineRest, b.lineHost = 0, false
	for id := range b.lineOwn {
		delete(b.lineOwn, id)
	}
}

// blame returns whom a limit of limit bytes tripping blames, the current
// line counted as it stands and pending more bytes counted for owner (a
// fragment root id, 0 for the host): 0 when the host's own bytes have reached
// the limit, as they would without any fragment, else the fragment owning
// the most (the first met of equals).
func (b *ttyBudget) blame(limit, owner, pending int) int {
	host := b.host
	line := b.lineOwner()
	if line == 0 {
		host += b.lineRest
	}
	if owner == 0 {
		host += pending
	} else {
		b.meet(owner)
	}
	if host >= limit {
		return 0
	}
	best, bestN := 0, 0
	for _, id := range b.order {
		n := b.own[id]
		if id == line {
			n += b.lineRest
		}
		if id == owner {
			n += pending
		}
		if n > bestN {
			best, bestN = id, n
		}
	}
	return best
}

// limit is the error for limit what tripping at limit bytes: plain when the
// host's own bytes have reached the limit; otherwise a ttyLimitError naming
// the fragment owning the most (blame).
func (b *ttyBudget) limit(what string, limit int) error {
	if root := b.blame(limit, 0, 0); root != 0 {
		return &ttyLimitError{root: root, what: what}
	}
	return limitError(what)
}

// markerLimit is the error for the budget's extent markers passing
// maxTTYMarkerBytes. Markers are the fragments' alone: it names the fragment
// with the most.
func (b *ttyBudget) markerLimit() error {
	return &ttyLimitError{root: largestOwner(b.ownMarkers, b.order), what: "TTY output"}
}

// largestOwner returns the id in order with the largest positive count in
// by, the first of equals, or 0.
func largestOwner(by map[int]int, order []int) int {
	best, bestN := 0, 0
	for _, id := range order {
		if n := by[id]; n > bestN {
			best, bestN = id, n
		}
	}
	return best
}

// fragEndMarker ends the extent of root id, which the marker need not name.
func fragEndMarker(int) string { return fragEndPrefix }

// fragMarker returns the extent marker s starts with: for an opening one the
// fragment root id; ok is false when s starts with neither.
func fragMarker(s string) (id int, open, ok bool) {
	switch {
	case strings.HasPrefix(s, fragEndPrefix):
		return 0, false, true
	case strings.HasPrefix(s, fragOpenPrefix):
		rest := s[len(fragOpenPrefix):]
		end := strings.IndexByte(rest, '\x07')
		if end < 0 {
			return 0, false, false
		}
		id, _ = strconv.Atoi(rest[:end])
		return id, true, true
	}
	return 0, false, false
}

// ttyPad is the separator cell put between fragment text and text outside it
// where the two would otherwise share a grapheme cluster: a space the fragment
// owns. Until TTY layout writes it as an ordinary space it is a no-break
// space, which whitespace collapsing and wrapping keep, never break beside and
// measure as one cell, and which a mark after it combines with, as with a
// space. Fragment text has no no-break space of its own (ttyFragmentText makes
// it a space), so inside an extent one is always a pad.
const ttyPad = '\u00a0'

// ttyEdit changes the text a guard ran on: at byte pos, del bytes are
// replaced with ins. after says an insertion belongs with the byte before
// pos, not the one at it, when the text is split into runs.
type ttyEdit struct {
	pos, del int
	ins      string
	after    bool
}

// guardItem is a visible rune of a line being guarded.
type guardItem struct {
	r     rune
	orig  rune
	owner int  // fragment root node id, 0 for host text
	pos   int  // byte offset; for an inserted rune, where it goes
	size  int  // bytes in the guarded text, 0 for an inserted rune
	after bool // an inserted rune goes after the byte before pos
}

// guardFragmentEdges decides, for text holding fragment extents, the edits
// that keep every fragment's text out of the grapheme clusters of text beside
// it, host or another fragment's, wherever the line is later broken. Joins
// are decided with UAX #29 on the text as written (ttyJoins):
//
//   - The last character of a fragment that would absorb a space after it (a
//     prepended mark such as U+0D4E) becomes U+FFFD, as a space cannot
//     separate it.
//   - Where a fragment's text and its neighbour would join, or where a
//     fragment's first character (past any invisible operators, which join
//     nothing and are drawn nowhere) occupies no cell, the fragment gets a pad
//     (ttyPad): before its first character, which a mark there combines with,
//     or after its last. Inside fragment text, a cluster that would be drawn
//     on the cell before it gets one too (padClusters).
//   - Host text that would join a pad (a host mark right after a fragment, a
//     host prepended mark right before one) gets an ordinary space of its own
//     beside it instead, outside the fragment.
//
// The start and end of a line count as a space: composition puts indents,
// list markers and cell padding there. Pads already present are kept, so a
// guard can run again on text it has seen.
func guardFragmentEdges(s string) []ttyEdit {
	if !strings.Contains(s, fragOpenPrefix) {
		return nil
	}
	var edits []ttyEdit
	var line []guardItem
	owner, frag := 0, false
	flush := func() {
		if frag {
			edits = append(edits, guardLine(line)...)
		}
		line, frag = line[:0], false
	}
	for i := 0; i < len(s); {
		if s[i] == 0x1b {
			n := max(1, ttyEscapeLen(s[i:]))
			if id, open, ok := fragMarker(s[i : i+n]); ok {
				owner = 0
				if open {
					owner = id
				}
			}
			i += n
			continue
		}
		if s[i] == '\n' {
			flush()
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		it := guardItem{r: r, orig: r, owner: owner, pos: i, size: size}
		// Of a run of printable ASCII of one owner, only the first two and
		// last two characters are kept: UAX #29 breaks between any two of
		// them, so nothing decided here depends on the rest, and the guard
		// never edits it. A long line then costs little.
		if n := len(line); n >= 4 && ttyPlainASCII(r) && ttyPlainASCII(line[n-1].r) && ttyPlainASCII(line[n-2].r) && ttyPlainASCII(line[n-3].r) && ttyPlainASCII(line[n-4].r) && line[n-4].owner == owner && line[n-1].owner == owner {
			line[n-2], line[n-1] = line[n-1], it
		} else {
			line = append(line, it)
		}
		frag = frag || owner != 0
		i += size
	}
	flush()
	return edits
}

// ttyPlainASCII reports whether r is printable ASCII, space included.
func ttyPlainASCII(r rune) bool { return r >= ' ' && r < 0x7f }

// padClusters returns items with a pad before every grapheme cluster of
// fragment text that a terminal would draw on the cell before it: one that
// begins with a character joining a letter before it (a mark after a dropped
// control, or first in the fragment) or with a Hangul vowel or final jamo
// (ttyJamoWithoutCell). Each run of a fragment's text is segmented once.
func padClusters(items []guardItem) []guardItem {
	var out []guardItem
	copied := 0
	var text strings.Builder
	var offs []int
	for i := 0; i < len(items); {
		j := i
		for j < len(items) && items[j].owner == items[i].owner {
			j++
		}
		if items[i].owner == 0 {
			i = j
			continue
		}
		text.Reset()
		offs = offs[:0]
		for k := i; k < j; k++ {
			offs = append(offs, text.Len())
			text.WriteRune(items[k].r)
		}
		g := graphemes.FromString(text.String())
		k := i
		for g.Next() {
			for k < j && offs[k-i] < g.Start() {
				k++
			}
			first, _ := utf8.DecodeRuneInString(g.Value())
			if first < utf8.RuneSelf || first == ttyPad || k > i && items[k-1].r == ttyPad {
				continue
			}
			if ttyJamoWithoutCell(first) || ttyJoins("a", g.Value()) {
				out = append(out, items[copied:k]...)
				out = append(out, guardItem{r: ttyPad, orig: -1, owner: items[k].owner, pos: items[k].pos})
				copied = k
			}
		}
		i = j
	}
	if out == nil {
		return items
	}
	return append(out, items[copied:]...)
}

// guardLine returns the edits for one line of visible runes. The line is
// written out once, left to right, deciding each boundary between owners as
// it is reached.
func guardLine(in []guardItem) []ttyEdit {
	items := padClusters(in)
	out := make([]guardItem, 0, len(items)+8)
	text := func(runs ...[]guardItem) string {
		var b strings.Builder
		for _, run := range runs {
			for _, it := range run {
				b.WriteRune(it.r)
			}
		}
		return b.String()
	}
	// left is the line written so far, from a position where UAX #29 is
	// known to break: the boundary decided last, or one between two ASCII
	// characters after it. Segmenting from a boundary agrees with segmenting
	// the whole line, so each stretch of the line is read once. The start of
	// a line counts as a space.
	from := 0
	left := func() string {
		if len(out) == 0 {
			return " "
		}
		start := from
		for i := len(out) - 1; i > from; i-- {
			if out[i].r < utf8.RuneSelf && out[i-1].r < utf8.RuneSelf && out[i-1].r != '\r' {
				start = i
				break
			}
		}
		return text(out[start:])
	}
	for i := 0; i <= len(items); i++ {
		ox, oy := -1, -1
		if len(out) > 0 {
			ox = out[len(out)-1].owner
		}
		if i < len(items) {
			oy = items[i].owner
		}
		if ox != oy && (ox > 0 || oy > 0) {
			// before holds what goes between the line so far and items[i].
			var before []guardItem
			right := func() string {
				if i == len(items) {
					return " "
				}
				return text(before, items[i:min(len(items), i+8)])
			}
			last := func() *guardItem { return &out[len(out)-1] }
			if ox > 0 && ttyJoins(left(), " ") {
				// Nothing written after it can separate it.
				last().r = '\ufffd'
			}
			if ox == 0 && oy > 0 && ttyJoins(left(), " ") {
				out = append(out, guardItem{r: ' ', orig: -1, pos: last().pos + last().size, after: true})
			}
			if oy == 0 && ox > 0 && ttyJoins(" ", right()) {
				before = append(before, guardItem{r: ' ', orig: -1, pos: items[i].pos})
			}
			if ttyJoins(left(), right()) || oy > 0 && ttyClusterWidth(string(firstCelled(items, i))) == 0 {
				switch {
				case oy > 0 && items[i].r != ttyPad:
					before = append(before, guardItem{r: ttyPad, orig: -1, owner: oy, pos: items[i].pos})
				case ox > 0 && last().r != ttyPad:
					out = append(out, guardItem{r: ttyPad, orig: -1, owner: ox, pos: last().pos + last().size, after: true})
				}
			}
			if ttyJoins(left(), right()) {
				// Unreachable by the rules above; never leave a join.
				if oy > 0 {
					items[i].r = '\ufffd'
				} else if ox > 0 {
					last().r = '\ufffd'
				}
			}
			from = len(out)
			out = append(out, before...)
		}
		if i < len(items) {
			out = append(out, items[i])
		}
	}
	var edits []ttyEdit
	for _, it := range out {
		switch {
		case it.size == 0:
			edits = append(edits, ttyEdit{pos: it.pos, ins: string(it.r), after: it.after})
		case it.r != it.orig:
			edits = append(edits, ttyEdit{pos: it.pos, del: it.size, ins: string(it.r)})
		}
	}
	return edits
}

// firstCelled returns the first rune of the run of one owner's text that
// starts at items[i], past the invisible operators it starts with, which join
// nothing and are drawn nowhere; ' ' when the run is operators alone, so that
// they take no pad.
func firstCelled(items []guardItem, i int) rune {
	for j := i; j < len(items) && items[j].owner == items[i].owner; j++ {
		if !ttyInvisibleOperator(items[j].r) {
			return items[j].r
		}
	}
	return ' '
}

// ttyUnstrandPads removes, from wrapped text, a pad that the wrap left at the
// end of a line away from the cluster after it, or at the start of a line
// away from the cluster before it. ttySegments keeps a pad with its cluster
// whenever the two fit on a line together; when they do not (a pad beside a
// two-cell character in a two-cell column), the line break already separates
// the cluster from the text beside it, and a pad left alone would only be a
// cell of the fragment on a line where it has no text. A pad that was alone on
// its line takes the line break between it and its cluster with it, so no
// empty line is left: the guard never puts a line break of the input between
// a pad and its cluster.
func ttyUnstrandPads(s string) string {
	if !strings.Contains(s, fragOpenPrefix) || !strings.ContainsRune(s, ttyPad) {
		return s
	}
	type vr struct {
		pos, size, ext, line int
		pad                  bool
	}
	var runes []vr
	var breaks []int // byte offset of each line break
	perLine := []int{0}
	ext, line := 0, 0
	for i := 0; i < len(s); {
		if n := ttyEscapeLen(s[i:]); n > 0 {
			if id, open, ok := fragMarker(s[i : i+n]); ok {
				ext = 0
				if open {
					ext = id
				}
			}
			i += n
			continue
		}
		if s[i] == '\n' {
			breaks = append(breaks, i)
			perLine = append(perLine, 0)
			line++
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		runes = append(runes, vr{pos: i, size: size, ext: ext, line: line, pad: ext != 0 && r == ttyPad})
		perLine[line]++
		i += size
	}
	var drop []ttyEdit
	// toward is, for a line whose every rune is a dropped pad, the line
	// break between the first of them and its cluster.
	toward := map[int]int{}
	for k, v := range runes {
		if !v.pad {
			continue
		}
		stranded, after := false, false
		if k+1 < len(runes) && runes[k+1].ext == v.ext {
			// It guards the cluster after it.
			stranded, after = runes[k+1].line != v.line, true
		} else if k > 0 && runes[k-1].ext == v.ext {
			// It guards the cluster before it.
			stranded = runes[k-1].line != v.line
		}
		if !stranded {
			continue
		}
		drop = append(drop, ttyEdit{pos: v.pos, del: v.size})
		if _, seen := toward[v.line]; !seen {
			toward[v.line] = v.line - 1
			if after {
				toward[v.line] = v.line
			}
		}
		perLine[v.line]--
	}
	gone := map[int]bool{}
	for line, at := range toward {
		if perLine[line] == 0 && !gone[at] {
			gone[at] = true
			drop = append(drop, ttyEdit{pos: breaks[at], del: 1})
		}
	}
	return applyTTYEdits(s, drop)
}

// insertsPad reports whether edits put a pad in.
func insertsPad(edits []ttyEdit) bool {
	for _, e := range edits {
		if e.del == 0 && e.ins == string(ttyPad) {
			return true
		}
	}
	return false
}

// applyTTYEdits applies edits, in order of position, to s.
func applyTTYEdits(s string, edits []ttyEdit) string {
	if len(edits) == 0 {
		return s
	}
	sort.SliceStable(edits, func(i, j int) bool { return edits[i].pos < edits[j].pos })
	var b strings.Builder
	last := 0
	for _, e := range edits {
		b.WriteString(s[last:e.pos])
		b.WriteString(e.ins)
		last = e.pos + e.del
	}
	b.WriteString(s[last:])
	return b.String()
}

// applyTTYRunEdits applies edits, positioned in the concatenated text of runs,
// to the runs: each to the run holding the byte it belongs with.
func applyTTYRunEdits(runs []ttyRun, edits []ttyEdit) []ttyRun {
	if len(edits) == 0 {
		return runs
	}
	sort.SliceStable(edits, func(i, j int) bool { return edits[i].pos < edits[j].pos })
	out := append([]ttyRun(nil), runs...)
	start := 0
	k := 0
	for i := range out {
		end := start + len(runs[i].text)
		var local []ttyEdit
		for ; k < len(edits); k++ {
			e := edits[k]
			at := e.pos
			if e.after {
				at--
			}
			if at >= end && i < len(runs)-1 {
				break
			}
			e.pos -= start
			local = append(local, e)
		}
		if len(local) > 0 {
			out[i].text = applyTTYEdits(runs[i].text, local)
		}
		start = end
	}
	return out
}
