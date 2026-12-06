package nthtml

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"nimbleterminal.dev/nthtml/document"
)

func htmlModel(t *testing.T, opts ModelOptions) *Model {
	t.Helper()
	m := NewWithOptions(nil, opts)
	t.Cleanup(func() { driveRaw(t, m, m.Close()) })
	driveRaw(t, m, m.Init(), m.Picture().SetTerminal(false, 10, 20), m.SetSize(30, 8))
	return m
}

// collect runs cmd (and nested batches) and returns its messages without
// feeding them to Update, so tests control delivery order.
func collect(t *testing.T, cmd tea.Cmd) []tea.Msg {
	t.Helper()
	var out []tea.Msg
	var run func(tea.Cmd)
	run = func(cmd tea.Cmd) {
		if cmd == nil {
			return
		}
		msg := cmd()
		if msg == nil {
			return
		}
		if v := reflect.ValueOf(msg); v.Kind() == reflect.Slice {
			for i := 0; i < v.Len(); i++ {
				run(v.Index(i).Interface().(tea.Cmd))
			}
			return
		}
		out = append(out, msg)
	}
	run(cmd)
	return out
}

// drive runs cmd to completion through Update and returns the RenderedMsgs seen.
func drive(t *testing.T, m *Model, cmd tea.Cmd) []RenderedMsg {
	t.Helper()
	var out []RenderedMsg
	queue := collect(t, cmd)
	for len(queue) > 0 {
		msg := queue[0]
		queue = queue[1:]
		if r, ok := msg.(RenderedMsg); ok {
			out = append(out, r)
		}
		queue = append(queue, collect(t, m.Update(msg))...)
	}
	return out
}

func htmlMsgs(msgs []tea.Msg) []htmlRenderedMsg {
	var out []htmlRenderedMsg
	for _, msg := range msgs {
		if h, ok := msg.(htmlRenderedMsg); ok {
			out = append(out, h)
		}
	}
	return out
}

func oneHTML(t *testing.T, cmd tea.Cmd) htmlRenderedMsg {
	t.Helper()
	h := htmlMsgs(collect(t, cmd))
	if len(h) != 1 {
		t.Fatalf("got %d html render messages, want 1", len(h))
	}
	return h[0]
}

func deliver(t *testing.T, m *Model, msg tea.Msg) []RenderedMsg {
	t.Helper()
	return drive(t, m, func() tea.Msg { return msg })
}

func mustRender(t *testing.T, html string) *document.Result {
	t.Helper()
	r, err := document.Render(context.Background(), strings.NewReader(html), document.Options{Width: 300})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func resultText(m *Model) string {
	if m.Result() == nil {
		return ""
	}
	return m.Result().TextIndex().Text
}

const tallHTML = `<p id=a>top</p>` + "<p>filler text</p><p>filler text</p><p>filler text</p><p>filler text</p><p>filler text</p><p>filler text</p><p>filler text</p><p>filler text</p><p>filler text</p><p>filler text</p><p>filler text</p><p>filler text</p><p>filler text</p><p>filler text</p><p>filler text</p><p>filler text</p><p>filler text</p><p>filler text</p><p>filler text</p><p>filler text</p><p>filler text</p><p>filler text</p><p>filler text</p><p>filler text</p><p>filler text</p><p>filler text</p><p>filler text</p><p>filler text</p><p>filler text</p><p>filler text</p>"

func TestSetHTMLInstallsAndReports(t *testing.T) {
	m := htmlModel(t, ModelOptions{})
	if m.Result() != nil {
		t.Fatal("precondition: result set")
	}
	msg := oneHTML(t, m.SetHTML(`<p id=a>hello</p>`))
	if m.Result() != nil {
		t.Fatal("installed before delivery")
	}
	rendered := deliver(t, m, msg)
	if !strings.Contains(resultText(m), "hello") {
		t.Fatalf("not installed: %q", resultText(m))
	}
	if len(rendered) != 1 || rendered[0].Owner != m || rendered[0].Err != nil {
		t.Fatalf("rendered = %+v", rendered)
	}
	if m.Err() != nil {
		t.Fatal(m.Err())
	}
}

func TestSetHTMLDropsStale(t *testing.T) {
	m := htmlModel(t, ModelOptions{})
	first := m.SetHTML(`<p>old</p>`)
	current := oneHTML(t, m.SetHTML(`<p>new</p>`))
	deliver(t, m, current)
	stale := current
	stale.seq--
	stale.result = mustRender(t, `<p>old</p>`)
	if out := deliver(t, m, stale); len(out) != 0 {
		t.Fatal("stale render reported")
	}
	if !strings.Contains(resultText(m), "new") {
		t.Fatal("stale render installed")
	}
	superseded := oneHTML(t, first)
	if superseded.err == nil {
		t.Fatal("superseded render not cancelled")
	}
	if out := deliver(t, m, superseded); len(out) != 0 || m.Err() != nil {
		t.Fatal("cancelled render reported")
	}
}

func TestSetHTMLErrorKeepsPrevious(t *testing.T) {
	m := htmlModel(t, ModelOptions{RenderOptions: document.Options{Limits: document.Limits{Bytes: 64}}})
	deliver(t, m, oneHTML(t, m.SetHTML(`<p>ok</p>`)))
	prev := m.Result()
	if prev == nil {
		t.Fatal("first render missing")
	}
	rendered := deliver(t, m, oneHTML(t, m.SetHTML(strings.Repeat("x", 200))))
	if m.Result() != prev {
		t.Fatal("failed render replaced result")
	}
	if len(rendered) != 1 || !errors.Is(rendered[0].Err, document.ErrLimit) || !errors.Is(m.Err(), document.ErrLimit) {
		t.Fatalf("rendered = %+v err = %v", rendered, m.Err())
	}
	deliver(t, m, oneHTML(t, m.SetHTML(`<p>ok again</p>`)))
	if m.Err() != nil {
		t.Fatal("successful render did not clear error")
	}
}

func TestSetHTMLEmptyDoesNotPanic(t *testing.T) {
	m := htmlModel(t, ModelOptions{})
	if rendered := deliver(t, m, oneHTML(t, m.SetHTML(""))); len(rendered) != 1 {
		t.Fatalf("rendered = %+v", rendered)
	}
	_ = m.View()
}

func TestSetResultCancelsHTML(t *testing.T) {
	m := htmlModel(t, ModelOptions{})
	pending := m.SetHTML(`<p>html</p>`)
	r := mustRender(t, `<p>host</p>`)
	driveRaw(t, m, m.SetResult(r))
	if m.html != nil {
		t.Fatal("SetResult kept HTML ownership")
	}
	if out := deliver(t, m, oneHTML(t, pending)); len(out) != 0 || m.Result() != r {
		t.Fatal("cancelled HTML render landed after SetResult")
	}
}

func TestCloseCancelsHTML(t *testing.T) {
	m := htmlModel(t, ModelOptions{})
	pending := m.SetHTML(`<p>html</p>`)
	driveRaw(t, m, m.Close())
	if out := deliver(t, m, oneHTML(t, pending)); len(out) != 0 || m.Result() != nil {
		t.Fatal("HTML render landed after Close")
	}
}

func TestSetHTMLKeepViewPreservesScroll(t *testing.T) {
	m := htmlModel(t, ModelOptions{})
	deliver(t, m, oneHTML(t, m.SetHTML(tallHTML)))
	driveRaw(t, m, m.Pan(0, 200))
	y := m.y
	if y == 0 {
		t.Fatal("precondition: did not scroll")
	}
	deliver(t, m, oneHTML(t, m.SetHTMLKeepView(tallHTML)))
	if m.y != y {
		t.Fatalf("keep view moved scroll %d -> %d", y, m.y)
	}
	deliver(t, m, oneHTML(t, m.SetHTML(tallHTML)))
	if m.y != 0 {
		t.Fatalf("SetHTML kept scroll %d", m.y)
	}
}

func TestSetHTMLInTTYMode(t *testing.T) {
	m := htmlModel(t, ModelOptions{})
	driveRaw(t, m, m.SetLayoutMode(LayoutTTY))
	deliver(t, m, oneHTML(t, m.SetHTML(`<p>ttytext</p>`)))
	if !strings.Contains(m.View(), "ttytext") {
		t.Fatalf("TTY view missing content: %q", m.View())
	}
}

func TestSetHTMLHostPaintedRejected(t *testing.T) {
	m := NewWithOptions(nil, ModelOptions{HostPainted: true})
	t.Cleanup(func() { driveRaw(t, m, m.Close()) })
	if cmd := m.SetHTML(`<p>x</p>`); cmd != nil || m.Err() == nil {
		t.Fatal("host-painted SetHTML not rejected")
	}
}
