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

// fragmentOpenMarker and fragmentCloseMarker bracket the text a MathFragment
// writes, so TTY layout knows which bytes of Text are a fragment's whether or
// not its elements have ids. Composed lines close and reopen them at each line
// break.
const (
	fragmentOpenMarker  = "\x1b]1337;nthtml-frag\x07"
	fragmentCloseMarker = "\x1b]1337;nthtml-frag-end\x07"
)

// ttyPad is a space cell a fragment owns, put between its text and text
// outside it where they would otherwise form one grapheme cluster. Until TTY
// layout writes it as an ordinary space it is a no-break space, which
// whitespace collapsing and wrapping neither drop nor break beside and which
// forms one cluster with a mark after it; the marker before it tells it from a
// no-break space in content.
const (
	ttyPadMarker = "\x1b]1337;nthtml-pad\x07"
	ttyPad       = ttyPadMarker + "\u00a0"
)

const linkEnd = "\x1b]8;;\x07"

func linkStart(id int) string { return "\x1b]8;;nthtml:" + strconv.Itoa(id) + "\x07" }

// TextSpan maps a link to UTF-8 byte offsets in TTYResult.Text and terminal cells.
type TextSpan struct {
	Start, End, LinkID int
	Bounds             image.Rectangle
}
type TTYResult struct {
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
	// in Text order; a fragment element owns no other cell. fragIDs holds every
	// fragment element anchor name, fragRanges and fragBounds the Text ranges
	// and cell bounds of each.
	fragSpans  []ttyFragmentSpan
	fragIDs    map[string]bool
	fragRanges map[string][]Match
	fragBounds map[string]image.Rectangle
	// fragText holds the Text ranges written inside a MathFragment, pads
	// included, and pads the ranges of the pad spaces.
	fragText []Match
	pads     []Match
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

// trimTrailingSpaces drops the spaces that end the last fragment span when it
// ends at end, the end of a line: they pad the line, not the fragment.
func (r *TTYResult) trimTrailingSpaces(text string, end int) {
	last := len(r.fragSpans) - 1
	if last < 0 || r.fragSpans[last].end != end {
		return
	}
	s := &r.fragSpans[last]
	for s.end > s.start && text[s.end-1] == ' ' {
		s.end--
		s.cells.Max.X--
	}
	if s.end == s.start {
		r.fragSpans = r.fragSpans[:last]
	}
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
	clampedW := max(2, min(1000, width))
	if d != nil && d.root != nil {
		var err error
		d, err = d.forWidth(ctx, clampedW*ttyWidthPxPerColumn)
		if err != nil {
			return nil, err
		}
	}
	styles := &ttyStyles{}
	raw, e := d.tty(ctx, clampedW, styles)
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
	var collect func(*node)
	collect = func(n *node) {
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
	fragDepth, padNext := 0, false
	currentStyle := TTYStyle{}
	for len(raw) > 0 {
		if e := ctx.Err(); e != nil {
			return nil, e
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
		if seq, ok := ttyStateMarker(raw); ok {
			switch seq {
			case fragmentOpenMarker:
				fragDepth++
			case fragmentCloseMarker:
				fragDepth = max(0, fragDepth-1)
				padNext = false // a pad trimmed from the end of a flow
			case ttyPadMarker:
				padNext = true
			}
			raw = raw[len(seq):]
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
			padNext = false
			result.lineSources = append(result.lineSources, curLineSource)
			curLineSource = ""
			result.trimTrailingSpaces(text.String(), text.Len())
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
		// A pad is written as an ordinary space; whitespace handling may
		// already have made it one.
		pad := padNext && fragDepth > 0 && (strings.HasPrefix(chunk, "\u00a0") || strings.HasPrefix(chunk, " "))
		if pad && chunk[0] != ' ' {
			chunk = " " + chunk[len("\u00a0"):]
		}
		padNext = false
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
		text.WriteString(chunk)
		if fragDepth > 0 {
			result.fragText = appendRange(result.fragText, Match{start, text.Len()})
			if pad {
				result.pads = appendRange(result.pads, Match{start, start + 1})
			}
		}
		w := ansi.StringWidth(chunk)
		if inner := innermostFragmentAnchor(active, fragIDs); inner >= 0 && w > 0 {
			// Spaces that start a line indent it; they are not the fragment's,
			// unless they are its pad.
			lead := 0
			if x == 0 && !pad {
				for lead < len(chunk) && chunk[lead] == ' ' {
					lead++
				}
			}
			if lead < len(chunk) {
				cells := image.Rect(x+lead, y, x+w, y+1)
				var prev *ttyFragmentSpan
				if n := len(result.fragSpans); n > 0 {
					prev = &result.fragSpans[n-1]
				}
				if prev != nil && prev.end == start+lead && prev.cells.Min.Y == y && prev.cells.Max.X == cells.Min.X && prev.ids[len(prev.ids)-1] == active[inner] {
					prev.end = text.Len()
					prev.cells.Max.X = cells.Max.X
				} else {
					if len(result.fragSpans) >= 100000 {
						return nil, limitError("TTY fragment spans")
					}
					var ids []string
					for _, name := range active[:inner+1] {
						if fragIDs[name] {
							ids = append(ids, name)
						}
					}
					result.fragSpans = append(result.fragSpans, ttyFragmentSpan{start: start + lead, end: text.Len(), cells: cells, ids: ids})
				}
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
					return nil, limitError("TTY style spans")
				}
				result.Styles = append(result.Styles, span)
			}
		}
		if i, ok := byID[current]; ok && w > 0 {
			b := image.Rect(x, y, x+w, y+1)
			if len(result.Spans) >= 100000 {
				return nil, limitError("TTY link spans")
			}
			last := len(result.Spans) - 1
			if last >= 0 && result.Spans[last].End == start && result.Spans[last].LinkID == current && result.Spans[last].Bounds.Min.Y == y {
				result.Spans[last].End = text.Len()
				result.Spans[last].Bounds.Max.X = b.Max.X
			} else {
				result.Spans = append(result.Spans, TextSpan{start, text.Len(), current, b})
			}
			appendLinkRegion(&links[i], b)
		}
		x += w
		raw = raw[end:]
	}
	result.lineSources = append(result.lineSources, curLineSource)
	result.trimTrailingSpaces(text.String(), text.Len())
	result.indexFragmentSpans()
	for name, sy := range startY {
		if _, exists := result.AnchorRects[name]; !exists {
			result.AnchorRects[name] = image.Rect(0, sy, clampedW, max(sy+1, y+1))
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

// ttyStateMarker returns the fragment extent or pad marker raw starts with.
func ttyStateMarker(raw string) (string, bool) {
	for _, m := range [...]string{fragmentOpenMarker, fragmentCloseMarker, ttyPadMarker} {
		if strings.HasPrefix(raw, m) {
			return m, true
		}
	}
	return "", false
}

// appendRange appends m to ranges, merging it into the last range it adjoins.
func appendRange(ranges []Match, m Match) []Match {
	if n := len(ranges); n > 0 && ranges[n-1].End == m.Start {
		ranges[n-1].End = m.End
		return ranges
	}
	return append(ranges, m)
}

// Close/reopen internal markers at every physical line boundary, before table
// cells are interleaved. Otherwise a wrapped link could leak into another cell.
func linkedLines(text string) []string { return boxLines(text, nil) }

// boxLines is linkedLines for a box whose lines are composed side by side
// with other boxes' lines: the anchors of paused (fragment element node ids)
// that are open at a line break are paused before it and resumed after it.
func boxLines(text string, paused map[int]bool) []string {
	var lines []string
	var line strings.Builder
	active := ""
	activeStyle := ""
	var open []int // open anchors of paused, outermost first
	frags := 0     // open fragment extents
	for len(text) > 0 {
		if seq, ok := ttyStateMarker(text); ok {
			switch seq {
			case fragmentOpenMarker:
				frags++
			case fragmentCloseMarker:
				frags = max(0, frags-1)
			}
			line.WriteString(seq)
			text = text[len(seq):]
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
			for i := len(open) - 1; i >= 0; i-- {
				line.WriteString(anchorPauseMarker(open[i]))
			}
			line.WriteString(strings.Repeat(fragmentCloseMarker, frags))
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
			line.WriteString(strings.Repeat(fragmentOpenMarker, frags))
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
	if active != "" {
		line.WriteString(linkEnd)
	}
	if activeStyle != "" {
		line.WriteString(ttyStyleEnd)
	}
	lines = append(lines, line.String())
	return lines
}
