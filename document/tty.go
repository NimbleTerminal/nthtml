package document

import (
	"context"
	"errors"
	"sort"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"
)

const maxTTYBytes = 4 << 20

type ttyFlow struct {
	styles       *ttyStyles
	policy       style
	pending      ttyBuilder
	parts        []string
	anchorPrefix string
	bytes        int       // output, less fragment extent markers
	markers      int       // fragment extent markers in output
	budget       ttyBudget // the output by owner, to name a fragment in a limit error
	width        int
	preColumn    int
}

func (f *ttyFlow) append(s string) error {
	if s == "" {
		return nil
	}
	// Fragment extent markers are internal: maxTTYBytes leaves them out,
	// maxTTYMarkerBytes bounds them.
	m := ttyMarkerBytes(s)
	n := len(s) - m
	f.budget.add(s)
	if f.markers+m > maxTTYMarkerBytes {
		return f.budget.markerLimit()
	}
	f.markers += m
	frag := false
	if ansi.StringWidth(s) == 0 && !strings.Contains(s, "\n") {
		// A host block whose text occupies no cell (only marks) is dropped,
		// as an empty block is: put on the line before or after it, its marks
		// would join that line's text, a fragment's included. Its escape
		// sequences (anchors, styles) are kept, on that line as before. A
		// fragment's text with no cell (invisible operators) is kept, as a
		// part of its own.
		if s, frag, _ = ttyDropHostText(s, 0); s == "" {
			return nil
		}
		n = len(s) - m
	}
	if ansi.StringWidth(s) == 0 && !strings.Contains(s, "\n") && !frag {
		if f.bytes+n > maxTTYBytes {
			return f.budget.limit("TTY output")
		}
		if len(f.parts) > 0 && !strings.Contains(s, "nthtml-anchor=") {
			f.parts[len(f.parts)-1] += s
		} else {
			f.anchorPrefix += s
		}
		f.bytes += n
		return nil
	}
	if f.anchorPrefix != "" {
		s = f.anchorPrefix + s
		f.anchorPrefix = ""
	}
	overhead := 0
	if len(f.parts) > 0 {
		overhead = 2
	}
	f.budget.addHost(overhead)
	if f.bytes+n+overhead > maxTTYBytes {
		return f.budget.limit("TTY output")
	}
	f.parts = append(f.parts, s)
	f.bytes += n + overhead
	return nil
}

// ttyDropHostText returns s, a line of TTY text whose extent state at its
// start is ext (the root id of the fragment extent open, 0 for none), with
// the text outside fragment extents removed: its escape sequences and the
// text of fragments stay. frag reports whether any fragment text stayed, and
// end is the extent state after s.
func ttyDropHostText(s string, ext int) (out string, frag bool, end int) {
	if !strings.Contains(s, "\x1b") && ext == 0 {
		return "", false, 0
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		if k := ttyEscapeLen(s[i:]); k > 0 {
			if id, open, ok := fragMarker(s[i : i+k]); ok {
				ext = 0
				if open {
					ext = id
				}
			}
			b.WriteString(s[i : i+k])
			i += k
			continue
		}
		if ext != 0 {
			b.WriteByte(s[i])
			frag = true
		}
		i++
	}
	return b.String(), frag, ext
}

// ttyExtentAfter returns the extent state after s, a line of TTY text whose
// extent state at its start is ext.
func ttyExtentAfter(s string, ext int) int {
	for i := strings.Index(s, fragMarkerPrefix); i >= 0; {
		if id, open, ok := fragMarker(s[i:]); ok {
			ext = 0
			if open {
				ext = id
			}
		}
		next := strings.Index(s[i+1:], fragMarkerPrefix)
		if next < 0 {
			break
		}
		i += 1 + next
	}
	return ext
}

func (f *ttyFlow) joined() string {
	if len(f.parts) == 0 {
		return f.anchorPrefix
	}
	out := strings.Join(f.parts, "\n\n")
	if f.anchorPrefix != "" {
		out += f.anchorPrefix
	}
	return out
}
func (f *ttyFlow) flush() error {
	if f.pending.special {
		runs := f.pending.runs
		var all strings.Builder
		for _, run := range runs {
			all.WriteString(run.text)
		}
		runs = applyTTYRunEdits(runs, guardFragmentEdges(all.String()))
		text := wrapTTYRuns(runs, f.width, f.styles)
		f.pending.Reset()
		return f.append(text)
	}
	var styled strings.Builder
	for _, run := range f.styledRuns() {
		styled.WriteString(run.text)
	}
	text := styled.String()
	if !f.policy.pre {
		text = normalizeTTY(text)
	}
	// Fragment text is kept apart from its neighbours before the line is
	// wrapped, so the cells that takes are measured with the rest.
	text = applyTTYEdits(text, guardFragmentEdges(text))
	f.pending.Reset()
	if text == "" {
		return nil
	}
	var lines []string
	for _, line := range strings.Split(text, "\n") {
		lines = append(lines, wrapTTYLine(line, f.width, f.policy))
	}
	return f.append(strings.Join(lines, "\n"))
}

// TTY returns readable text reflowed to terminal cells. CSS visibility is
// respected. Tables have borders, wrapped cells and CSS text alignment; very
// narrow tables fall back to stacked records. Terminal controls are removed.
// Width is clamped to 2–1000 cells; generated output is capped at 4 MiB.
func (d *Document) TTY(ctx context.Context, width int) (string, error) {
	result, err := d.TTYLayout(ctx, width)
	if err != nil {
		return "", err
	}
	return result.Text, nil
}
func (d *Document) tty(ctx context.Context, width int, styles *ttyStyles) (string, error) {
	return d.ttyText(ctx, width, styles, false)
}

// ttyText is tty; with noFragments every placeholder is laid out as the
// one-letter formula x instead of its fragment, to tell whether the page
// fails a TTY limit without its fragments (blameLimit).
func (d *Document) ttyText(ctx context.Context, width int, styles *ttyStyles, noFragments bool) (string, error) {
	if d == nil || d.root == nil {
		return "", nil
	}
	f := &ttyFlow{width: max(2, min(1000, width)), styles: styles}
	// hostOnly leaves placeholder content out, for text that repeats a host
	// cell's content elsewhere (a stacked table's record labels).
	hostOnly := false
	// fragNames maps a fragment root's node id to its fragment, to name it
	// in a limit error.
	fragNames := map[int]string{}
	var walk func(*node, style, *ttyFlow, bool) error
	walk = func(n *node, parent style, f *ttyFlow, inCell bool) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		b := &f.pending
		b.policy = parent
		if n.tag == "" {
			raw := applyTextTransform(n.text, parent.textTransform)
			if parent.pre {
				text, col := preTextAt(raw, f.preColumn)
				f.preColumn = col
				b.WriteString(text)
			} else if parent.whiteSpace == "pre-line" {
				text := strings.ReplaceAll(strings.ReplaceAll(raw, "\r\n", "\n"), "\r", "\n")
				for i, line := range strings.Split(text, "\n") {
					if i > 0 {
						b.WriteString("\n")
					}
					b.WriteString(cleanText(line))
				}
			} else {
				b.WriteString(cleanText(raw))
			}
			return nil
		}
		s := d.ttyStyled(n, parent)
		b.policy = s
		if s.display == "none" {
			return nil
		}
		if n.tag == "progress" || n.tag == "meter" {
			if !s.hidden {
				b.WriteString(styles.mark(controlBar(n, f.width), s))
			}
			return nil
		}
		marker, endMarker := "", ""
		if anchorName(n) != "" {
			marker = anchorMarker(n.id)
			endMarker = anchorEndMarker(n.id)
		}
		if kind, source := diagramSource(n); kind != "" {
			if kind == "svg" {
				b.WriteString(marker + "[SVG: " + diagramLabel(n) + "]" + endMarker)
				return nil
			}
			if err := f.flush(); err != nil {
				return err
			}
			return f.append(marker + styles.mark(ttyHardwrap(cleanText(source), f.width, true), s) + endMarker)
		}
		if n.fragmentHost {
			if hostOnly {
				return nil
			}
			if noFragments {
				b.WriteString(marker + "x" + endMarker)
				return nil
			}
			// A placeholder is transparent in the terminal: no cells, lines or
			// spacing of its own, whatever host CSS gives it. Its formula is laid
			// out as if written at this position.
			b.WriteString(marker)
			for _, c := range displayedChildren(n) {
				if err := walk(c, s, f, inCell); err != nil {
					return err
				}
			}
			b.WriteString(endMarker)
			return nil
		}
		if (n.mathNS && n.tag == "math") || s.display == "block math" || s.display == "inline math" {
			if n.fragment != "" {
				fragNames[n.id] = n.fragment
			}
			if s.display == "block math" && !inCell {
				if err := f.flush(); err != nil {
					return err
				}
				text, err := d.ttyBlockMath(ctx, n, parent, s, f.width, styles)
				if err != nil {
					return err
				}
				return f.append(marker + text + endMarker)
			}
			b.policy = parent
			b.WriteString(marker)
			if n.fragment != "" {
				b.WriteString(fragOpenMarker(n.id))
			}
			if err := d.writeInlineMathTTY(ctx, n, s, parent.whiteSpace, b); err != nil {
				return err
			}
			b.policy = parent
			if n.fragment != "" {
				b.WriteString(fragEndMarker(n.id))
			}
			b.WriteString(endMarker)
			return nil
		}
		if n.tag == "a" && s.linkID != 0 {
			b.WriteString(marker)
			b.WriteString(linkStart(s.linkID))
			for _, child := range displayedChildren(n) {
				if err := walk(child, s, f, inCell); err != nil {
					return err
				}
			}
			b.WriteString(linkEnd)
			b.WriteString(endMarker)
			if parent.linkID != 0 {
				b.WriteString(linkStart(parent.linkID))
			}
			return nil
		}
		if n.tag == "pre" || s.display != "inline" && s.display != "inline-block" && s.display != "inline math" && s.display != "inline-table" && (s.whiteSpace != parent.whiteSpace || s.overflowWrap != parent.overflowWrap) && n.tag != "table" {
			if err := f.flush(); err != nil {
				return err
			}
			code := &ttyFlow{width: f.width, policy: s, styles: styles}
			code.pending.policy = s
			code.pending.WriteString(marker)
			for _, child := range displayedChildren(n) {
				if err := walk(child, s, code, inCell); err != nil {
					return err
				}
			}
			if n.tag == "pre" {
				for i := range code.pending.runs {
					if ansi.StringWidth(code.pending.runs[i].text) == 0 && !strings.Contains(code.pending.runs[i].text, "\n") {
						continue
					}
					if code.pending.runs[i].text != "" {
						code.pending.runs[i].text = strings.TrimPrefix(code.pending.runs[i].text, "\n")
						break
					}
				}
			}
			code.pending.WriteString(endMarker)
			if err := code.flush(); err != nil {
				return err
			}
			return f.append(code.joined())
		}
		if n.tag == "ul" || n.tag == "ol" {
			if err := f.flush(); err != nil {
				return err
			}
			index := listStart(n)
			step := listStep(n)
			var items []string
			listBytes, listMarkers := 0, 0
			var listBudget ttyBudget
			for _, child := range displayedChildren(n) {
				if child.tag != "li" {
					continue
				}
				cs := d.ttyStyled(child, s)
				if cs.display == "none" {
					continue
				}
				if n.tag == "ol" {
					index = listNumber(child.attrs["value"], index)
				}
				mStr := formatListMarker(resolveListStyleType(n, child, cs), index)
				liMarker := ""
				if mStr != "" {
					liMarker = mStr + " "
				}
				index += step
				indent := ansi.StringWidth(liMarker)
				innerWidth := max(2, f.width-indent)
				item := &ttyFlow{width: innerWidth, styles: styles}
				if err := walk(child, s, item, inCell); err != nil {
					return err
				}
				if err := item.flush(); err != nil {
					return err
				}
				lines, err := linkedLines(item.joined())
				if err != nil {
					return err
				}
				var formatted []string
				if f.width-indent < 2 {
					formatted = append(formatted, ansi.Hardwrap(strings.TrimSpace(liMarker), f.width, true))
					liMarker = ""
					indent = 0
				}
				for i, line := range lines {
					prefix := strings.Repeat(" ", indent)
					if i == 0 {
						prefix = liMarker
					}
					formatted = append(formatted, styles.mark(prefix, cs)+line)
				}
				itemText := strings.Join(formatted, "\n")
				m := ttyMarkerBytes(itemText)
				listBudget.add(itemText)
				listBudget.addHost(1)
				if listBytes+len(itemText)-m+1 > maxTTYBytes {
					return listBudget.limit("TTY list output")
				}
				listBytes += len(itemText) - m + 1
				if listMarkers += m; listMarkers > maxTTYMarkerBytes {
					return listBudget.markerLimit()
				}
				items = append(items, itemText)
			}
			return f.append(marker + strings.Join(items, "\n") + endMarker)
		}
		if n.tag == "hr" {
			if err := f.flush(); err != nil {
				return err
			}
			return f.append(marker + styles.mark(strings.Repeat("─", f.width), s) + endMarker)
		}
		if n.tag == "br" {
			b.WriteString(marker + endMarker)
			b.WriteByte('\n')
			return nil
		}
		if n.tag == "img" {
			if alt := cleanText(n.attrs["alt"]); alt != "" {
				b.WriteString(marker + "[image: " + alt + "]" + endMarker)
			} else if marker != "" {
				b.WriteString(marker + endMarker)
			}
			return nil
		}
		if n.tag == "table" && !inCell {
			if err := f.flush(); err != nil {
				return err
			}
			cellText := func(c *node, st style) (string, error) {
				cell := &ttyFlow{width: f.width, styles: styles}
				if err := walk(c, d.ttyParentStyle(c), cell, true); err != nil {
					return "", err
				}
				if err := cell.flush(); err != nil {
					return "", err
				}
				return cell.joined(), nil
			}
			hostText := func(c *node, st style) (string, error) {
				hostOnly = true
				defer func() { hostOnly = false }()
				return cellText(c, st)
			}
			text, err := d.ttyTable(ctx, n, s, f.width, cellText, hostText)
			if err != nil {
				return err
			}
			return f.append(marker + text + endMarker)
		}
		if n.tag == "tr" {
			b.WriteByte('\n')
			b.WriteString(marker)
			first := true
			for _, c := range displayedChildren(n) {
				if c.tag != "td" && c.tag != "th" {
					continue
				}
				if d.styled(c, s).display == "none" {
					continue
				}
				if !first {
					b.WriteString(" | ")
				}
				cell := &ttyFlow{width: f.width, styles: styles}
				if err := walk(c, s, cell, true); err != nil {
					return err
				}
				if err := cell.flush(); err != nil {
					return err
				}
				b.WriteString(strings.Join(strings.Fields(strings.Join(cell.parts, " ")), " "))
				first = false
			}
			b.WriteString(endMarker)
			b.WriteByte('\n')
			return nil
		}
		block := s.display != "inline" && s.display != "inline-block" && s.display != "inline-flex" && s.display != "inline-grid"
		if block {
			b.WriteByte('\n')
		}
		b.WriteString(marker)
		for _, c := range displayedChildren(n) {
			if err := walk(c, s, f, inCell); err != nil {
				return err
			}
		}
		b.WriteString(endMarker)
		if block {
			b.WriteByte('\n')
		}
		return nil
	}
	if err := walk(d.root, style{size: 16, line: 22}, f, false); err != nil {
		return "", d.blameLimit(ctx, width, err, fragNames, noFragments)
	}
	if err := f.flush(); err != nil {
		return "", d.blameLimit(ctx, width, err, fragNames, noFragments)
	}
	if styles.err != nil {
		return "", styles.err
	}
	lines, err := linkedLines(f.joined())
	if err != nil {
		return "", d.blameLimit(ctx, width, err, fragNames, noFragments)
	}
	return strings.Join(lines, "\n"), ctx.Err()
}

// blameLimit turns a TTY limit error into the one TTY layout returns. When
// the document has fragments, the page is laid out once more with every
// placeholder as the one-letter formula x: a limit tripped there too makes
// the error plain, as the page fails without its fragments; otherwise it is
// a FragmentError naming the fragment the tripped budget blamed (root node id
// to name in names), or, when that budget held no fragment's text, the
// fragment with the most text in the document. An error a formula's own TTY
// math limits made a FragmentError stays as it is.
func (d *Document) blameLimit(ctx context.Context, width int, err error, names map[int]string, noFragments bool) error {
	var fe *FragmentError
	if !errors.Is(err, ErrLimit) || errors.As(err, &fe) {
		return err
	}
	plain := err
	var le *ttyLimitError
	if errors.As(err, &le) {
		plain = limitError(le.what)
	}
	if noFragments {
		return plain
	}
	frags := d.fragmentsByText()
	if len(frags) == 0 {
		return plain
	}
	if fails, rerr := d.ttyFailsWithoutFragments(ctx, width); rerr != nil {
		return rerr
	} else if fails {
		return plain
	}
	name := ""
	if le != nil {
		name = names[le.root]
	}
	if name == "" {
		name = frags[0]
	}
	return &FragmentError{Name: name, Err: plain}
}

// fragmentsByText returns the names of d's fragments, those with the most
// text first, equals in document order.
func (d *Document) fragmentsByText() []string {
	text := map[string]int{}
	var names []string
	var visit func(*node)
	visit = func(n *node) {
		if n.fragment != "" {
			if _, seen := text[n.fragment]; !seen {
				text[n.fragment] = 0
				names = append(names, n.fragment)
			}
			if n.tag == "" {
				text[n.fragment] += len(n.text)
			}
		}
		for _, c := range n.children {
			visit(c)
		}
	}
	visit(d.root)
	sort.SliceStable(names, func(i, j int) bool { return text[names[i]] > text[names[j]] })
	return names
}

// ttyFailsWithoutFragments reports whether TTY layout of d at width fails a
// limit with every placeholder laid out as the one-letter formula x. Any
// other error that layout ends with is returned: the context's own error
// when it is done, so a deadline is never taken for "renders".
func (d *Document) ttyFailsWithoutFragments(ctx context.Context, width int) (bool, error) {
	_, err := d.ttyLayout(ctx, width, true)
	switch {
	case err == nil:
		return false, nil
	case errors.Is(err, ErrLimit):
		return true, nil
	case ctx.Err() != nil:
		return false, ctx.Err()
	}
	return false, err
}
func normalizeTTY(text string) string {
	var lines []string
	var prefix string
	lastVisible := -1
	ext := 0 // the fragment extent open at the start of the line
	for _, line := range strings.Split(text, "\n") {
		line = collapseTTYSpaces(line)
		start := ext
		ext = ttyExtentAfter(line, ext)
		if line == "" {
			if len(lines) > 0 && lines[len(lines)-1] != "" {
				lines = append(lines, "")
			}
			continue
		}
		if ansi.StringWidth(line) == 0 {
			// A host line whose text occupies no cell (a block of marks) is
			// dropped, as an empty block is; its escape sequences (anchors,
			// styles) go on the line beside it, as before. Fragment text with
			// no cell keeps a line of its own: the guard then gives a mark
			// its pad, and invisible operators may stay cell-less there.
			kept, frag, _ := ttyDropHostText(line, start)
			if frag {
				lastVisible = len(lines)
				lines = append(lines, prefix+kept)
				prefix = ""
				continue
			}
			line = kept
			if lastVisible >= 0 {
				lines[lastVisible] += line
			} else {
				prefix += line
			}
			continue
		}
		if prefix != "" {
			line = prefix + line
			prefix = ""
		}
		lastVisible = len(lines)
		lines = append(lines, line)
	}
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) == 0 {
		return prefix
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

func collapseTTYSpaces(line string) string {
	var out strings.Builder
	const (
		stateStart = iota
		stateWord
		statePendingSpace
		stateSpaceEmitted
	)
	state := stateStart
	deferredStyleEnd := ""
	for len(line) > 0 {
		if strings.HasPrefix(line, "\x1b]") {
			if end := strings.IndexByte(line, '\x07'); end >= 0 {
				seq := line[:end+1]
				if seq == ttyStyleEnd && state == statePendingSpace {
					deferredStyleEnd = seq
					line = line[end+1:]
					continue
				}
				// A fragment extent's end is not one: a space the fragment
				// wrote before it stays the fragment's, as wrapTTYRuns keeps
				// it.
				isEnd := seq == linkEnd || seq == ttyStyleEnd || strings.HasPrefix(seq, "\x1b]1337;nthtml-anchor-end=")
				if !isEnd && state == statePendingSpace {
					out.WriteByte(' ')
					out.WriteString(deferredStyleEnd)
					deferredStyleEnd = ""
					state = stateSpaceEmitted
				}
				out.WriteString(seq)
				line = line[end+1:]
				continue
			}
		}
		if cssSpace(rune(line[0])) {
			if state == stateWord {
				state = statePendingSpace
			}
			line = line[1:]
			continue
		}
		if state == statePendingSpace {
			out.WriteByte(' ')
			out.WriteString(deferredStyleEnd)
			deferredStyleEnd = ""
		}
		state = stateWord
		out.WriteByte(line[0])
		line = line[1:]
	}
	out.WriteString(deferredStyleEnd)
	return out.String()
}
func cleanText(s string) string {
	return strings.Map(func(r rune) rune {
		if zeroWidth(r) {
			return -1
		}
		if cssSpace(r) {
			return ' '
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

// TTY reflows the parsed document retained by Render. Manually constructed
// Results without a parsed document return an empty string.
func (r *Result) TTY(ctx context.Context, width int) (string, error) {
	if r == nil {
		return "", nil
	}
	d, err := r.document.forInteraction(ctx, max(2, min(1000, width))*ttyWidthPxPerColumn, r.opts.ColorScheme, r.opts.HoverSource, r.opts.State)
	if err != nil {
		return "", err
	}
	return d.TTY(ctx, width)
}

// TTY preserves explicit no-wrap modes; the widget can pan long lines.
func wrapTTYLine(text string, width int, s style) string {
	if s.whiteSpace == "nowrap" || s.whiteSpace == "pre" {
		return text
	}
	if s.pre {
		return ttyHardwrap(text, width, true)
	}
	if s.overflowWrap == "normal" {
		return ttyWordwrap(text, width, "")
	}
	return ttyWrap(text, width, "")
}
