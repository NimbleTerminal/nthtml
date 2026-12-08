package document

import (
	"context"
	"image"
	"slices"
	"strconv"
	"strings"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
)

func anchorMarker(id int) string { return "\x1b]1337;nthtml-anchor=" + strconv.Itoa(id) + "\x07" }
func anchorEndMarker(id int) string {
	return "\x1b]1337;nthtml-anchor-end=" + strconv.Itoa(id) + "\x07"
}

// anchorPauseMarker and anchorResumeMarker end and restart, without ending the
// anchor itself, the text of a fragment element open across a line break of a
// box whose lines are composed side by side with other boxes (table cells):
// what those boxes write on the same line is not the element's. They change
// nothing for a host anchor, which is attributed by line.
func anchorPauseMarker(id int) string {
	return "\x1b]1337;nthtml-anchor-pause=" + strconv.Itoa(id) + "\x07"
}
func anchorResumeMarker(id int) string {
	return "\x1b]1337;nthtml-anchor-resume=" + strconv.Itoa(id) + "\x07"
}

const (
	anchorPausePrefix  = "\x1b]1337;nthtml-anchor-pause="
	anchorResumePrefix = "\x1b]1337;nthtml-anchor-resume="
)

const linkEnd = "\x1b]8;;\x07"

func linkStart(id int) string { return "\x1b]8;;nthtml:" + strconv.Itoa(id) + "\x07" }

// TextSpan maps a link to UTF-8 byte offsets in TTYResult.Text and terminal cells.
type TextSpan struct {
	Start, End, LinkID int
	Bounds             image.Rectangle
}
type TTYResult struct {
	// Anchors holds where each anchor's text starts. An element inside a
	// MathFragment that owns no cell (no text, or only an invisible
	// operator) has none, here or in AnchorRects.
	Anchors map[string]image.Point
	// AnchorRects holds, for each anchor, the full-width rows its text spans.
	// AnchorBounds is cell-accurate for elements inside a MathFragment.
	AnchorRects map[string]image.Rectangle
	Text        string
	Links       []Link
	Spans       []TextSpan
	Styles      []TTYStyleSpan
	lineSources []string
	width       int
	// fragSpans are the cells of text written inside MathFragment elements,
	// in Text order, pads included; a fragment element owns no other cell.
	// fragIDs holds every fragment element anchor name, fragRanges and
	// fragBounds the Text ranges and cell bounds of each.
	fragSpans  []ttyFragmentSpan
	fragIDs    map[string]bool
	fragRanges map[string][]Match
	fragBounds map[string]image.Rectangle
}

// ttyFragmentSpan is text of Text[start:end], on the one row of cells,
// written while the fragment element anchors ids were open, innermost last.
type ttyFragmentSpan struct {
	start, end int
	cells      image.Rectangle
	ids        []string
}

// innermostFragmentAnchor is the last open anchor that names an element
// inside a MathFragment, or "".
func innermostFragmentAnchor(active []string, frag map[string]bool) int {
	for i := len(active) - 1; i >= 0; i-- {
		if frag[active[i]] {
			return i
		}
	}
	return -1
}

// indexFragmentSpans collects each fragment element's Text ranges, adjacent
// ranges merged, and cell bounds.
func (r *TTYResult) indexFragmentSpans() {
	r.fragRanges = map[string][]Match{}
	r.fragBounds = map[string]image.Rectangle{}
	for _, s := range r.fragSpans {
		for _, id := range s.ids {
			ranges := r.fragRanges[id]
			if n := len(ranges); n > 0 && ranges[n-1].End == s.start {
				ranges[n-1].End = s.end
			} else {
				r.fragRanges[id] = append(ranges, Match{s.start, s.end})
			}
			r.fragBounds[id] = r.fragBounds[id].Union(s.cells)
		}
	}
}

// AnchorRanges returns the UTF-8 byte ranges of Text holding the text of the
// element id (or #fragment) when it is inside a MathFragment, whose terminal
// cells are mapped one by one; false for host elements, which TTY layout maps
// by line (see TextIndex).
func (r *TTYResult) AnchorRanges(idOrHref string) ([]Match, bool) {
	if r == nil {
		return nil, false
	}
	name, ok := normalizeAnchorID(idOrHref)
	if !ok || !r.fragIDs[name] {
		return nil, false
	}
	return append([]Match(nil), r.fragRanges[name]...), true
}

// TTYLayout returns plain text plus link and CSS style spans, without escape codes.
// @media width queries are evaluated at columns * 10 CSS pixels (80 cols = 800 px).
func (d *Document) TTYLayout(ctx context.Context, width int) (*TTYResult, error) {
	return d.ttyLayout(ctx, width, false)
}

// ttyLayout is TTYLayout; with noFragments every placeholder is laid out as
// the one-letter formula x (ttyText).
func (d *Document) ttyLayout(ctx context.Context, width int, noFragments bool) (*TTYResult, error) {
	clampedW := max(2, min(1000, width))
	if d != nil && d.root != nil {
		var err error
		d, err = d.forWidth(ctx, clampedW*ttyWidthPxPerColumn)
		if err != nil {
			return nil, err
		}
	}
	styles := &ttyStyles{}
	raw, e := d.ttyText(ctx, clampedW, styles, noFragments)
	if e != nil {
		return nil, e
	}
	links, e := d.Links(ctx)
	if e != nil {
		return nil, e
	}
	byID := map[int]int{}
	for i, l := range links {
		byID[l.ID] = i
	}
	names := map[int]string{}
	fragIDs := map[string]bool{}
	fragRoots := map[int]string{} // fragment node id to fragment name
	var collect func(*node)
	collect = func(n *node) {
		if n.fragment != "" {
			fragRoots[n.id] = n.fragment
		}
		if name := anchorName(n); name != "" {
			names[n.id] = name
			if n.fragment != "" {
				fragIDs[name] = true
			}
		}
		for _, c := range displayedChildren(n) {
			collect(c)
		}
	}
	if d != nil && d.root != nil {
		collect(d.root)
	}
	result := &TTYResult{
		Anchors:     map[string]image.Point{},
		AnchorRects: map[string]image.Rectangle{},
		width:       clampedW,
		fragIDs:     fragIDs,
	}
	var text strings.Builder
	var active []string
	startY := map[string]int{}
	pendingStart := map[string]bool{}
	curLineSource := ""
	x, y, current := 0, 0, 0
	currentStyle := TTYStyle{}
	// extent is the root id of the fragment whose text is being read; only
	// its text, pads included, is attributed to fragment elements. cols maps
	// each visible byte of the line to the column of the grapheme cluster
	// boundary at or after it, so a cluster's cells belong to the chunk of
	// text it starts in, measured as the whole cluster is.
	extent := 0
	var cols []int
	colsRead, vo := false, 0
	colAt := func(i int) int {
		if cols == nil {
			return i
		}
		return cols[min(i, len(cols)-1)]
	}
	// fragSpansBy, stylesBy and linksBy count each kind of span by owner:
	// the root id of the fragment extent its text is in, 0 for host text;
	// spanOrder holds the fragments in the order first met.
	fragSpansBy, stylesBy, linksBy := map[int]int{}, map[int]int{}, map[int]int{}
	var spanOrder []int
	countSpan := func(by map[int]int) {
		if extent != 0 && fragSpansBy[extent]+stylesBy[extent]+linksBy[extent] == 0 && !slices.Contains(spanOrder, extent) {
			spanOrder = append(spanOrder, extent)
		}
		by[extent]++
	}
	// spanLimit is the error for a span limit tripping: plain when the
	// host's own spans have reached the limit, or when the page fails a limit
	// without its fragments; otherwise a FragmentError naming the fragment
	// with the most spans of that kind.
	spanLimit := func(what string, by map[int]int, limit int) error {
		if by[0] < limit && !noFragments {
			if root := largestOwner(by, spanOrder); root != 0 && fragRoots[root] != "" && !d.ttyFailsWithoutFragments(ctx, clampedW) {
				return &FragmentError{Name: fragRoots[root], Err: limitError(what)}
			}
		}
		return limitError(what)
	}
	for len(raw) > 0 {
		if e := ctx.Err(); e != nil {
			return nil, e
		}
		if !colsRead {
			end := strings.IndexByte(raw, '\n')
			if end < 0 {
				end = len(raw)
			}
			cols, colsRead, vo = ttyLineColumns(raw[:end]), true, 0
		}
		if id, open, ok := fragMarker(raw); ok {
			extent = 0
			if open {
				extent = id
			}
			raw = raw[strings.IndexByte(raw, '\x07')+1:]
			continue
		}
		if strings.HasPrefix(raw, ttyStylePrefix) {
			end := strings.IndexByte(raw, '\x07')
			if end < 0 {
				break
			}
			id, _ := strconv.Atoi(strings.TrimPrefix(raw[:end], ttyStylePrefix))
			currentStyle = TTYStyle{}
			if id > 0 && id < len(styles.values) {
				currentStyle = styles.values[id]
			}
			raw = raw[end+1:]
			continue
		}
		if pause, resume := strings.HasPrefix(raw, anchorPausePrefix), strings.HasPrefix(raw, anchorResumePrefix); pause || resume {
			end := strings.IndexByte(raw, '\x07')
			if end < 0 {
				break
			}
			id, _ := strconv.Atoi(raw[strings.IndexByte(raw, '=')+1 : end])
			if name := names[id]; fragIDs[name] {
				if pause {
					for i := len(active) - 1; i >= 0; i-- {
						if active[i] == name {
							active = append(active[:i], active[i+1:]...)
							break
						}
					}
				} else {
					active = append(active, name)
				}
			}
			raw = raw[end+1:]
			continue
		}
		if strings.HasPrefix(raw, "\x1b]1337;nthtml-anchor-end=") {
			end := strings.IndexByte(raw, '\x07')
			if end < 0 {
				break
			}
			id, _ := strconv.Atoi(strings.TrimPrefix(raw[:end], "\x1b]1337;nthtml-anchor-end="))
			if name := names[id]; name != "" {
				for i := len(active) - 1; i >= 0; i-- {
					if active[i] == name {
						active = append(active[:i], active[i+1:]...)
						break
					}
				}
				if sy, ok := startY[name]; ok {
					endLine := y + 1
					if x == 0 && y > sy {
						endLine = y
					}
					if _, exists := result.AnchorRects[name]; !exists {
						result.AnchorRects[name] = image.Rect(0, sy, clampedW, max(sy+1, endLine))
					}
				}
			}
			raw = raw[end+1:]
			continue
		}
		if strings.HasPrefix(raw, "\x1b]1337;nthtml-anchor=") {
			end := strings.IndexByte(raw, '\x07')
			if end < 0 {
				break
			}
			id, _ := strconv.Atoi(strings.TrimPrefix(raw[:end], "\x1b]1337;nthtml-anchor="))
			if name := names[id]; name != "" {
				if _, ok := result.Anchors[name]; !ok {
					result.Anchors[name] = image.Pt(x, y)
					startY[name] = y
					pendingStart[name] = true
				}
				active = append(active, name)
			}
			raw = raw[end+1:]
			continue
		}
		if strings.HasPrefix(raw, "\x1b]8;;") {
			end := strings.IndexByte(raw, '\x07')
			if end < 0 {
				break
			}
			value := raw[5:end]
			current = 0
			if strings.HasPrefix(value, "nthtml:") {
				current, _ = strconv.Atoi(strings.TrimPrefix(value, "nthtml:"))
			}
			raw = raw[end+1:]
			continue
		}
		if raw[0] == '\n' {
			result.lineSources = append(result.lineSources, curLineSource)
			curLineSource = ""
			colsRead = false
			text.WriteByte('\n')
			x = 0
			y++
			raw = raw[1:]
			continue
		}
		end := strings.IndexAny(raw, "\x1b\n")
		if end < 0 {
			end = len(raw)
		}
		if end == 0 {
			raw = raw[1:]
			continue
		}
		chunk := raw[:end]
		// A line's source is a host element: fragment elements own only the
		// cells of their own text, recorded below.
		if curLineSource == "" {
			for i := len(active) - 1; i >= 0; i-- {
				if !fragIDs[active[i]] {
					curLineSource = active[i]
					break
				}
			}
		}
		// Structural markers may sit after the previous paragraph's text.
		// Anchor scopes start at their first visible content, not that marker.
		if ansi.StringWidth(chunk) > 0 {
			for _, name := range active {
				if pendingStart[name] {
					result.Anchors[name] = image.Pt(x, y)
					startY[name] = y
					delete(pendingStart, name)
				}
			}
		}
		start := text.Len()
		if extent != 0 && strings.ContainsRune(chunk, ttyPad) {
			// A pad is written as the ordinary space it stands for.
			text.WriteString(strings.ReplaceAll(chunk, string(ttyPad), " "))
		} else {
			text.WriteString(chunk)
		}
		x = colAt(vo)
		vo += len(chunk)
		w := colAt(vo) - x
		// Fragment text that occupies no cell (an invisible operator) is the
		// fragment's too, in a span with no cells.
		if inner := innermostFragmentAnchor(active, fragIDs); inner >= 0 && extent != 0 {
			cells := image.Rect(x, y, x+w, y+1)
			var prev *ttyFragmentSpan
			if n := len(result.fragSpans); n > 0 {
				prev = &result.fragSpans[n-1]
			}
			if prev != nil && prev.end == start && prev.cells.Min.Y == y && prev.cells.Max.X == cells.Min.X && prev.ids[len(prev.ids)-1] == active[inner] {
				prev.end = text.Len()
				prev.cells.Max.X = cells.Max.X
			} else {
				if len(result.fragSpans) >= 100000 {
					return nil, spanLimit("TTY fragment spans", fragSpansBy, 100000)
				}
				countSpan(fragSpansBy)
				var ids []string
				for _, name := range active[:inner+1] {
					if fragIDs[name] {
						ids = append(ids, name)
					}
				}
				result.fragSpans = append(result.fragSpans, ttyFragmentSpan{start: start, end: text.Len(), cells: cells, ids: ids})
			}
		}
		if currentStyle != (TTYStyle{}) {
			span := TTYStyleSpan{Start: start, End: text.Len(), Bounds: image.Rect(x, y, x+w, y+1), Style: currentStyle}
			last := len(result.Styles) - 1
			if last >= 0 && result.Styles[last].End == start && result.Styles[last].Style == currentStyle && result.Styles[last].Bounds.Min.Y == y {
				result.Styles[last].End = span.End
				result.Styles[last].Bounds.Max.X = span.Bounds.Max.X
			} else {
				if len(result.Styles) >= 100000 {
					return nil, spanLimit("TTY style spans", stylesBy, 100000)
				}
				countSpan(stylesBy)
				result.Styles = append(result.Styles, span)
			}
		}
		if i, ok := byID[current]; ok && w > 0 {
			b := image.Rect(x, y, x+w, y+1)
			if len(result.Spans) >= 100000 {
				return nil, spanLimit("TTY link spans", linksBy, 100000)
			}
			last := len(result.Spans) - 1
			if last >= 0 && result.Spans[last].End == start && result.Spans[last].LinkID == current && result.Spans[last].Bounds.Min.Y == y {
				result.Spans[last].End = text.Len()
				result.Spans[last].Bounds.Max.X = b.Max.X
			} else {
				countSpan(linksBy)
				result.Spans = append(result.Spans, TextSpan{start, text.Len(), current, b})
			}
			appendLinkRegion(&links[i], b)
		}
		x += w
		raw = raw[end:]
	}
	result.lineSources = append(result.lineSources, curLineSource)
	result.indexFragmentSpans()
	for name, sy := range startY {
		if _, exists := result.AnchorRects[name]; !exists {
			result.AnchorRects[name] = image.Rect(0, sy, clampedW, max(sy+1, y+1))
		}
	}
	// A fragment element that owns no cell has no position: its anchor would
	// be a cell of the text beside it.
	for name := range fragIDs {
		if result.fragBounds[name].Empty() {
			delete(result.Anchors, name)
			delete(result.AnchorRects, name)
		}
	}
	result.Text = text.String()
	for _, link := range links {
		if len(link.Regions) > 0 {
			result.Links = append(result.Links, link)
		}
	}
	return result, nil
}
func (r *Result) TTYLayout(ctx context.Context, width int) (*TTYResult, error) {
	if r == nil {
		return &TTYResult{}, nil
	}
	d, err := r.document.forInteraction(ctx, max(2, min(1000, width))*ttyWidthPxPerColumn, r.opts.ColorScheme, r.opts.HoverSource, r.opts.State)
	if err != nil {
		return nil, err
	}
	return d.TTYLayout(ctx, width)
}

// ANSI emits CSS colors/emphasis and OSC 8 links using truecolor.
// Every physical line closes its state and can be displayed independently.
func (r *TTYResult) ANSI() string {
	return r.ansiStyled(nil, colorprofile.TrueColor)
}

// Close/reopen internal markers at every physical line boundary, before table
// cells are interleaved. Otherwise a wrapped link could leak into another cell.
func linkedLines(text string) ([]string, error) { return boxLines(text, nil) }

// boxLines is linkedLines for a box whose lines are composed side by side
// with other boxes' lines: the anchors of paused (fragment element node ids)
// that are open at a line break are paused before it and resumed after it.
// A fragment extent open at a line break is closed and reopened, in every
// box. The fragment extent markers of the lines may total maxTTYMarkerBytes.
func boxLines(text string, paused map[int]bool) ([]string, error) {
	var lines []string
	var line strings.Builder
	active := ""
	activeStyle := ""
	var open []int // open anchors of paused, outermost first
	frag := 0      // root id of the fragment extent open, 0 for none
	markers := 0   // bytes of fragment extent markers written
	markersBy := map[int]int{}
	var markerOrder []int // fragments in the order first met
	for len(text) > 0 {
		if id, opens, ok := fragMarker(text); ok {
			stop := strings.IndexByte(text, '\x07')
			if opens {
				if _, seen := markersBy[id]; !seen {
					markerOrder = append(markerOrder, id)
				}
				markersBy[id] += stop + 1
			} else if frag != 0 {
				markersBy[frag] += stop + 1
			}
			frag = id
			if !opens {
				frag = 0
			}
			markers += stop + 1
			line.WriteString(text[:stop+1])
			text = text[stop+1:]
			continue
		}
		if strings.HasPrefix(text, ttyStylePrefix) {
			end := strings.IndexByte(text, '\x07')
			if end < 0 {
				break
			}
			seq := text[:end+1]
			activeStyle = seq
			if seq == ttyStyleEnd {
				activeStyle = ""
			}
			line.WriteString(seq)
			text = text[end+1:]
			continue
		}
		if strings.HasPrefix(text, "\x1b]8;;") {
			end := strings.IndexByte(text, '\x07')
			if end < 0 {
				break
			}
			seq := text[:end+1]
			if seq == linkEnd {
				active = ""
			} else {
				active = seq
			}
			line.WriteString(seq)
			text = text[end+1:]
			continue
		}
		if start, end := strings.HasPrefix(text, "\x1b]1337;nthtml-anchor="), strings.HasPrefix(text, "\x1b]1337;nthtml-anchor-end="); start || end || strings.HasPrefix(text, anchorPausePrefix) || strings.HasPrefix(text, anchorResumePrefix) {
			stop := strings.IndexByte(text, '\x07')
			if stop < 0 {
				break
			}
			if paused != nil && (start || end) {
				id, _ := strconv.Atoi(text[strings.IndexByte(text, '=')+1 : stop])
				if paused[id] {
					if start {
						open = append(open, id)
					} else if i := slices.Index(open, id); i >= 0 {
						open = slices.Delete(open, i, i+1)
					}
				}
			}
			line.WriteString(text[:stop+1])
			text = text[stop+1:]
			continue
		}
		if text[0] == '\n' {
			if frag != 0 {
				line.WriteString(fragEndPrefix)
				k := len(fragEndPrefix) + len(fragOpenMarker(frag))
				markers += k
				markersBy[frag] += k
				if markers > maxTTYMarkerBytes {
					return nil, &ttyLimitError{root: largestOwner(markersBy, markerOrder), what: "TTY output"}
				}
			}
			for i := len(open) - 1; i >= 0; i-- {
				line.WriteString(anchorPauseMarker(open[i]))
			}
			if active != "" {
				line.WriteString(linkEnd)
			}
			if activeStyle != "" {
				line.WriteString(ttyStyleEnd)
			}
			lines = append(lines, line.String())
			line.Reset()
			line.WriteString(active)
			line.WriteString(activeStyle)
			for _, id := range open {
				line.WriteString(anchorResumeMarker(id))
			}
			if frag != 0 {
				line.WriteString(fragOpenMarker(frag))
			}
			text = text[1:]
			continue
		}
		end := strings.IndexAny(text, "\x1b\n")
		if end < 0 {
			end = len(text)
		}
		if end == 0 {
			text = text[1:]
			continue
		}
		line.WriteString(text[:end])
		text = text[end:]
	}
	if frag != 0 {
		line.WriteString(fragEndPrefix)
		markers += len(fragEndPrefix)
		markersBy[frag] += len(fragEndPrefix)
	}
	if active != "" {
		line.WriteString(linkEnd)
	}
	if activeStyle != "" {
		line.WriteString(ttyStyleEnd)
	}
	if markers > maxTTYMarkerBytes {
		return nil, &ttyLimitError{root: largestOwner(markersBy, markerOrder), what: "TTY output"}
	}
	lines = append(lines, line.String())
	return lines, nil
}
