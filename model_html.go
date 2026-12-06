package nthtml

import (
	"context"
	"fmt"
	"math"
	"strings"

	tea "charm.land/bubbletea/v2"
	"nimbleterminal.dev/ntpicture"

	"nimbleterminal.dev/nthtml/document"
)

// RenderedMsg reports that a background render started by SetHTML,
// SetHTMLKeepView, or a width change of that content has been installed
// (Err nil) or has failed (the previous result stays displayed). Superseded and
// cancelled renders emit nothing. Source focus is cleared on install; hosts
// reapply ShowFocusSource here.
type RenderedMsg struct {
	Owner *Model
	Err   error
}

// htmlState exists while the model owns an HTML source set through SetHTML.
type htmlState struct {
	doc     *document.Document // parsed source, kept for reflow
	seq     uint64             // current render; older completions are stale
	cancel  context.CancelFunc
	width   int  // pixel width requested by the latest render
	pending bool // a render for seq is in flight
}

type htmlRenderedMsg struct {
	owner    *Model
	seq      uint64
	doc      *document.Document
	result   *document.Result
	keepView bool
	err      error
}

// SetHTML parses and renders html in the returned command, off the Update
// goroutine, at the widget's current pixel width, then replaces the displayed
// Result and resets scroll/selection state. A later SetHTML, SetResult, or
// Close cancels it, and a superseded completion is dropped. The displayed
// Result is unchanged until the render lands; RenderedMsg follows. While the
// model holds this content, width changes re-render it in the background
// regardless of ReflowTypeset. Rendering uses ModelOptions.RenderOptions.
func (m *Model) SetHTML(html string) tea.Cmd { return m.setHTML(html, false) }

// SetHTMLKeepView is SetHTML with SetResultKeepView's view preservation.
func (m *Model) SetHTMLKeepView(html string) tea.Cmd { return m.setHTML(html, true) }

func (m *Model) setHTML(html string, keepView bool) tea.Cmd {
	if m.hostPaint != nil {
		m.err = fmt.Errorf("nthtml: use SetPaintedResult in host-painted mode")
		return nil
	}
	if m.html == nil {
		m.html = &htmlState{}
	}
	m.html.doc = nil
	return m.startHTMLRender(html, nil, m.targetPixelWidth(), keepView)
}

// startHTMLRender supersedes any in-flight render. A nil doc parses html first.
func (m *Model) startHTMLRender(html string, doc *document.Document, width int, keepView bool) tea.Cmd {
	h := m.html
	if h.cancel != nil {
		h.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	h.cancel = cancel
	h.seq++
	h.width = width
	h.pending = true
	seq := h.seq
	opts := m.htmlOpts
	opts.Width = width
	opts.NoImage = false
	return func() tea.Msg {
		msg := htmlRenderedMsg{owner: m, seq: seq, doc: doc, keepView: keepView}
		if msg.doc == nil {
			msg.doc, msg.err = document.Parse(ctx, strings.NewReader(html), opts.Limits)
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
	h.pending = false
	if h.cancel != nil {
		h.cancel()
		h.cancel = nil
	}
	rendered := func() tea.Msg { return RenderedMsg{Owner: m, Err: msg.err} }
	if msg.err != nil {
		m.err = msg.err
		return rendered
	}
	m.err = nil
	h.doc = msg.doc
	install := m.setResult(msg.result, msg.keepView)
	return tea.Batch(install, rendered, m.reflowHTML())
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
	h.seq++
	h.pending = false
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
	if h == nil || m.hostPaint != nil || h.doc == nil {
		// Without a parsed document the initial render is still in flight;
		// applyHTML rechecks the width when it lands.
		return nil
	}
	w := m.targetPixelWidth()
	if h.width == w {
		// h.width is the requested width, not Result.Bounds: a layout wider
		// than requested, or a failed render, must not re-render forever.
		return nil
	}
	return m.startHTMLRender("", h.doc, w, true)
}
