package nthtml

import (
	"context"
	"fmt"
	"maps"
	"math"
	"strings"

	tea "charm.land/bubbletea/v2"
	"nimbleterminal.dev/ntpicture"

	"nimbleterminal.dev/nthtml/document"
)

// RenderedMsg reports that a background render started by SetHTML,
// SetHTMLKeepView, SetHTMLSource, or a width change of that content has been installed
// (Err nil) or has failed (the previous result stays displayed). In LayoutTTY
// a render whose TTY layout fails has failed. Superseded and cancelled renders
// emit nothing. Source focus is cleared on install; hosts reapply
// ShowFocusSource here.
type RenderedMsg struct {
	Owner *Model
	Err   error
}

// htmlState exists while the model owns an HTML source set through SetHTML or
// SetHTMLSource.
type htmlState struct {
	doc       *document.Document // parsed source of the installed result, kept for reflow
	seq       uint64             // current render; older completions are stale
	cancel    context.CancelFunc
	width     int  // pixel width last requested for doc, landed or not
	installed int  // pixel width the installed result was rendered at
	replacing bool // a SetHTML render is in flight; reflow waits for it
}

type htmlRenderedMsg struct {
	owner    *Model
	seq      uint64
	doc      *document.Document
	result   *document.Result
	width    int
	source   bool // from SetHTML rather than a reflow
	keepView bool
	err      error
}

// HTMLSource is the input to SetHTMLSource.
type HTMLSource struct {
	// HTML is the page source. A <nthtml-fragment name="NAME"> element in it
	// is replaced by Fragments["NAME"] when Fragments is non-empty.
	HTML string
	// Fragments holds untrusted MathML keyed by placeholder name. SetHTMLSource
	// copies the map, so the host may change it afterwards. A nil or empty map
	// leaves placeholders inert, exactly as SetHTML does. A rejected fragment
	// fails the render with a *document.FragmentError.
	Fragments map[string]document.MathFragment
	// KeepView preserves scroll and selection state as SetResultKeepView does,
	// except the focused link: link ids number a parse, so focus is kept only
	// on the link at the same position with the same Href, and cleared
	// otherwise.
	KeepView bool
}

// SetHTML parses and renders html in the returned command, off the Update
// goroutine, at the widget's current pixel width, then replaces the displayed
// Result and resets scroll/selection state. A later SetHTML, SetResult, or
// Close cancels it, and a superseded completion is dropped. The displayed
// Result is unchanged until the render lands; RenderedMsg follows. While the
// model holds this content, width changes re-render it in the background
// regardless of ReflowTypeset. Rendering uses ModelOptions.RenderOptions.
// It is SetHTMLSource(HTMLSource{HTML: html}).
func (m *Model) SetHTML(html string) tea.Cmd { return m.SetHTMLSource(HTMLSource{HTML: html}) }

// SetHTMLKeepView is SetHTML with SetResultKeepView's view preservation.
func (m *Model) SetHTMLKeepView(html string) tea.Cmd {
	return m.SetHTMLSource(HTMLSource{HTML: html, KeepView: true})
}

// SetHTMLSource is SetHTML for a page with untrusted MathML fragments. The
// fragments are parsed with document.ParseWith, so fragment element ids are
// IDPrefix-namespaced in Result and focus APIs, and width changes reflow from
// the kept parsed Document with the fragments intact. A fragment failure
// arrives as RenderedMsg.Err and Err holding a *document.FragmentError, and
// the previous result stays displayed. In host-painted mode it is rejected
// like SetHTML.
func (m *Model) SetHTMLSource(src HTMLSource) tea.Cmd {
	if m.hostPaint != nil {
		m.err = fmt.Errorf("nthtml: use SetPaintedResult in host-painted mode")
		return nil
	}
	if m.html == nil {
		m.html = &htmlState{}
	}
	m.html.replacing = true
	m.html.width = m.html.installed // any in-flight reflow is superseded
	var fragments map[string]document.MathFragment
	if len(src.Fragments) > 0 {
		fragments = maps.Clone(src.Fragments) // the host may mutate its map while the command runs
	}
	return m.startHTMLRender(src.HTML, fragments, nil, m.targetPixelWidth(), src.KeepView)
}

// startHTMLRender supersedes any in-flight render. A nil doc parses html first,
// with fragments (nil keeps fragment placeholders inert).
func (m *Model) startHTMLRender(html string, fragments map[string]document.MathFragment, doc *document.Document, width int, keepView bool) tea.Cmd {
	h := m.html
	if h.cancel != nil {
		h.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	h.cancel = cancel
	// The counter lives on the Model so it survives SetResult/Close dropping
	// the HTML state: an earlier render must never match a later one.
	m.htmlSeq++
	h.seq = m.htmlSeq
	if doc != nil {
		h.width = width
	}
	seq := h.seq
	opts := m.htmlOpts
	opts.Width = width
	opts.NoImage = false
	return func() tea.Msg {
		msg := htmlRenderedMsg{owner: m, seq: seq, doc: doc, width: width, source: doc == nil, keepView: keepView}
		if msg.doc == nil {
			msg.doc, msg.err = document.ParseWith(ctx, strings.NewReader(html), document.ParseOptions{Limits: opts.Limits, Fragments: fragments})
		}
		if msg.err == nil {
			msg.result, msg.err = msg.doc.Render(ctx, opts)
		}
		return msg
	}
}

func (m *Model) applyHTML(msg htmlRenderedMsg) tea.Cmd {
	h := m.html
	if msg.owner != m || h == nil || msg.seq != h.seq {
		return nil
	}
	if h.cancel != nil {
		h.cancel()
		h.cancel = nil
	}
	if msg.source {
		h.replacing = false
	}
	// In the terminal the TTY layout is what is shown: a replacement whose
	// layout fails is not installed, so the previous page stays and the
	// failure is reported like a failed render.
	var tty *document.TTYResult
	if msg.err == nil && m.mode == LayoutTTY {
		tty, msg.err = msg.result.TTYLayout(context.Background(), m.cols)
	}
	rendered := func() tea.Msg { return RenderedMsg{Owner: m, Err: msg.err} }
	if msg.err != nil {
		m.err = msg.err
		// A failed SetHTML leaves the installed content reflowable; a failed
		// reflow keeps h.width so it is not retried until the width changes.
		return tea.Batch(rendered, m.reflowHTML())
	}
	m.err = nil
	h.doc = msg.doc
	h.width, h.installed = msg.width, msg.width
	if msg.source && msg.keepView {
		m.focusID = m.carriedLinkFocus(msg.result, tty)
	}
	// A reflow of the same content keeps source focus where the new layout
	// places the element; a new page clears it.
	focused := ""
	if !msg.source {
		focused = m.focusSourceID
	}
	install := m.installResult(msg.result, msg.keepView, tty)
	if focused != "" {
		m.focusSourceID = focused
		install = tea.Batch(install, m.refocusSource())
	}
	return tea.Batch(install, rendered, m.reflowHTML())
}

// carriedLinkFocus is the id of the link to focus in result (laid out as tty
// in LayoutTTY) when it replaces the displayed page with its view kept, or 0.
// Link ids number a parse, so the same id in a new parse can be another link:
// focus stays only on the link at the same position with the same
// destination, whatever its id.
func (m *Model) carriedLinkFocus(result *document.Result, tty *document.TTYResult) int {
	pos, href := -1, ""
	for i, l := range m.links() {
		if l.ID == m.focusID {
			pos, href = i, l.Href
			break
		}
	}
	if pos < 0 {
		return 0
	}
	next := result.Links
	if m.mode == LayoutTTY && tty != nil {
		next = tty.Links
	}
	if pos < len(next) && next[pos].Href == href {
		return next[pos].ID
	}
	return 0
}

// cancelHTML stops in-flight work; drop also releases the HTML source.
func (m *Model) cancelHTML(drop bool) {
	h := m.html
	if h == nil {
		return
	}
	if h.cancel != nil {
		h.cancel()
		h.cancel = nil
	}
	m.htmlSeq++
	h.seq = m.htmlSeq
	h.replacing = false
	h.width = h.installed
	if drop {
		m.html = nil
	}
}

// targetPixelWidth is the document width matching the widget's columns.
func (m *Model) targetPixelWidth() int {
	targetW := m.pic.RasterGeometry().Pixels.X
	if m.pic.Mode() == ntpicture.PictureKitty {
		cw, _ := m.pic.CellPixelSize()
		if cw > 0 {
			targetW = max(1, int(math.Round(float64(m.cols)*float64(cw)*m.pic.Resolution())))
		}
	}
	if targetW <= 0 || targetW == m.cols {
		targetW = m.cols * 10
	}
	return max(32, min(4096, targetW))
}

// reflowHTML re-renders owned HTML content when the target pixel width no
// longer matches the installed (or in-flight) render.
func (m *Model) reflowHTML() tea.Cmd {
	h := m.html
	if h == nil || m.hostPaint != nil || h.doc == nil || h.replacing {
		// With a SetHTML render in flight (or nothing installed yet),
		// applyHTML rechecks the width when it lands or fails.
		return nil
	}
	w := m.targetPixelWidth()
	if h.width == w {
		// h.width is the requested width, not Result.Bounds: a layout wider
		// than requested, or a failed reflow, must not re-render forever.
		return nil
	}
	return m.startHTMLRender("", nil, h.doc, w, true)
}
