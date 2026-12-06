package nthtml

import (
	"context"
	"errors"
	"image"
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

const wrapHTML = `<p>some wrapping text here that is long enough to wrap across lines</p><p>some wrapping text here that is long enough to wrap across lines</p><p>some wrapping text here that is long enough to wrap across lines</p><p>some wrapping text here that is long enough to wrap across lines</p><p>some wrapping text here that is long enough to wrap across lines</p><p>some wrapping text here that is long enough to wrap across lines</p><p>some wrapping text here that is long enough to wrap across lines</p><p>some wrapping text here that is long enough to wrap across lines</p><p>some wrapping text here that is long enough to wrap across lines</p><p>some wrapping text here that is long enough to wrap across lines</p><p>some wrapping text here that is long enough to wrap across lines</p><p>some wrapping text here that is long enough to wrap across lines</p>`

func TestHTMLReflowsOnResize(t *testing.T) {
	m := htmlModel(t, ModelOptions{}) // ReflowTypeset deliberately off
	deliver(t, m, oneHTML(t, m.SetHTML(wrapHTML)))
	w, doc, prev := m.Result().Bounds().Dx(), m.html.doc, m.Result()
	msgs := collect(t, m.SetSize(60, 8))
	if m.Result() != prev {
		t.Fatal("resize replaced the result synchronously")
	}
	h := htmlMsgs(msgs)
	if len(h) != 1 {
		t.Fatalf("got %d reflow renders, want 1", len(h))
	}
	for _, msg := range msgs {
		if _, ok := msg.(htmlRenderedMsg); !ok {
			deliver(t, m, msg)
		}
	}
	rendered := deliver(t, m, h[0])
	got := m.Result().Bounds().Dx()
	if got == w || got != m.targetPixelWidth() {
		t.Fatalf("width %d -> %d, target %d", w, got, m.targetPixelWidth())
	}
	if m.html.doc != doc {
		t.Fatal("reflow re-parsed the document")
	}
	if len(rendered) != 1 || rendered[0].Err != nil {
		t.Fatalf("rendered = %+v", rendered)
	}
}

func TestHTMLReflowKeepsView(t *testing.T) {
	m := htmlModel(t, ModelOptions{})
	deliver(t, m, oneHTML(t, m.SetHTML(tallHTML)))
	driveRaw(t, m, m.Pan(0, 200))
	if m.y == 0 {
		t.Fatal("precondition: did not scroll")
	}
	drive(t, m, m.SetSize(60, 8))
	if m.Result().Bounds().Dx() != m.targetPixelWidth() {
		t.Fatal("did not reflow")
	}
	if m.y == 0 {
		t.Fatal("reflow reset scroll")
	}
}

func TestHTMLReflowBurstInstallsLast(t *testing.T) {
	m := htmlModel(t, ModelOptions{})
	deliver(t, m, oneHTML(t, m.SetHTML(wrapHTML)))
	var pending []htmlRenderedMsg
	for _, cols := range []int{40, 50, 60} {
		pending = append(pending, htmlMsgs(collect(t, m.SetSize(cols, 8)))...)
	}
	if len(pending) != 3 {
		t.Fatalf("got %d renders, want 3", len(pending))
	}
	var rendered []RenderedMsg
	for _, msg := range pending {
		rendered = append(rendered, deliver(t, m, msg)...)
	}
	if len(rendered) != 1 || rendered[0].Err != nil {
		t.Fatalf("rendered = %+v", rendered)
	}
	if got := m.Result().Bounds().Dx(); got != m.targetPixelWidth() {
		t.Fatalf("width %d, target %d", got, m.targetPixelWidth())
	}
}

func TestHTMLReflowNoRestartSameWidth(t *testing.T) {
	m := htmlModel(t, ModelOptions{})
	deliver(t, m, oneHTML(t, m.SetHTML(wrapHTML)))
	first := htmlMsgs(collect(t, m.SetSize(60, 8)))
	seq := m.html.seq
	if again := htmlMsgs(collect(t, m.SetSize(60, 9))); len(first) != 1 || len(again) != 0 || m.html.seq != seq {
		t.Fatalf("first=%d again=%d seq %d -> %d", len(first), len(again), seq, m.html.seq)
	}
}

func TestHTMLReflowOnCellSizeDiscovery(t *testing.T) {
	m := NewWithOptions(nil, ModelOptions{})
	t.Cleanup(func() { driveRaw(t, m, m.Close()) })
	drive(t, m, m.Init())
	drive(t, m, m.SetHTML(wrapHTML))
	w := m.Result().Bounds().Dx()
	drive(t, m, m.Picture().SetTerminal(true, 12, 24))
	got := m.Result().Bounds().Dx()
	if got == w || got != m.targetPixelWidth() {
		t.Fatalf("width %d -> %d, target %d", w, got, m.targetPixelWidth())
	}
}

func TestHTMLResizeDuringInitialRender(t *testing.T) {
	m := htmlModel(t, ModelOptions{})
	initial := oneHTML(t, m.SetHTML(wrapHTML))
	if extra := htmlMsgs(collect(t, m.SetSize(60, 8))); len(extra) != 0 {
		t.Fatal("resize started a render before the document was parsed")
	}
	rendered := deliver(t, m, initial)
	if got := m.Result().Bounds().Dx(); got != m.targetPixelWidth() {
		t.Fatalf("width %d, target %d", got, m.targetPixelWidth())
	}
	if len(rendered) != 2 {
		t.Fatalf("rendered = %+v", rendered)
	}
}

func TestSetResultContentStillReflowsSynchronously(t *testing.T) {
	r := mustRender(t, wrapHTML)
	m := NewWithOptions(r, ModelOptions{ReflowTypeset: true})
	t.Cleanup(func() { driveRaw(t, m, m.Close()) })
	driveRaw(t, m, m.initial, m.Picture().SetTerminal(false, 10, 20))
	cmd := m.SetSize(60, 8)
	if m.Result() == r || m.Result().Bounds().Dx() != m.targetPixelWidth() {
		t.Fatal("SetResult content did not reflow before SetSize returned")
	}
	if len(htmlMsgs(collect(t, cmd))) != 0 {
		t.Fatal("SetResult content used the background path")
	}
}

func TestSetHTMLAfterDropIgnoresEarlierRender(t *testing.T) {
	for _, name := range []string{"SetResult", "Close"} {
		m := htmlModel(t, ModelOptions{})
		early := oneHTML(t, m.SetHTML(`<p>early</p>`)) // rendered, not yet delivered
		if early.err != nil {
			t.Fatal(early.err)
		}
		if name == "SetResult" {
			driveRaw(t, m, m.SetResult(mustRender(t, `<p>placeholder</p>`)))
		} else {
			driveRaw(t, m, m.Close())
		}
		later := m.SetHTML(`<p>later</p>`)
		if out := deliver(t, m, early); len(out) != 0 || strings.Contains(resultText(m), "early") {
			t.Fatalf("%s: earlier render landed after a newer SetHTML: %+v", name, out)
		}
		rendered := deliver(t, m, oneHTML(t, later))
		if len(rendered) != 1 || rendered[0].Err != nil || m.Err() != nil || !strings.Contains(resultText(m), "later") {
			t.Fatalf("%s: rendered = %+v err = %v text = %q", name, rendered, m.Err(), resultText(m))
		}
	}
}

func TestFailedSetHTMLKeepsDisplayedContentReflowing(t *testing.T) {
	m := htmlModel(t, ModelOptions{RenderOptions: document.Options{Limits: document.Limits{Bytes: 2048}}})
	deliver(t, m, oneHTML(t, m.SetHTML(wrapHTML)))
	prev := m.Result()
	if prev == nil {
		t.Fatal(m.Err())
	}
	deliver(t, m, oneHTML(t, m.SetHTML(strings.Repeat("x", 4096))))
	if m.Result() != prev || m.Err() == nil {
		t.Fatal("precondition: failed render should keep the previous result")
	}
	drive(t, m, m.SetSize(60, 8))
	if got := m.Result().Bounds().Dx(); got != m.targetPixelWidth() {
		t.Fatalf("width %d, target %d", got, m.targetPixelWidth())
	}
}

func TestResizeDuringFailedSetHTMLStillReflows(t *testing.T) {
	m := htmlModel(t, ModelOptions{RenderOptions: document.Options{Limits: document.Limits{Bytes: 2048}}})
	deliver(t, m, oneHTML(t, m.SetHTML(wrapHTML)))
	failing := oneHTML(t, m.SetHTML(strings.Repeat("x", 4096)))
	if extra := htmlMsgs(collect(t, m.SetSize(60, 8))); len(extra) != 0 {
		t.Fatal("resize started a reflow while a replacement was in flight")
	}
	deliver(t, m, failing)
	if got := m.Result().Bounds().Dx(); got != m.targetPixelWidth() {
		t.Fatalf("width %d, target %d", got, m.targetPixelWidth())
	}
}

func TestFailedReflowIsNotRetriedUntilWidthChanges(t *testing.T) {
	m := htmlModel(t, ModelOptions{})
	deliver(t, m, oneHTML(t, m.SetHTML(wrapHTML)))
	prev := m.Result()
	reflow := oneHTML(t, m.SetSize(60, 8))
	reflow.result, reflow.err = nil, errors.New("boom")
	rendered := deliver(t, m, reflow)
	if len(rendered) != 1 || rendered[0].Err == nil || m.Result() != prev {
		t.Fatalf("rendered = %+v", rendered)
	}
	if again := htmlMsgs(collect(t, m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown}))); len(again) != 0 {
		t.Fatal("failed reflow retried without a width change")
	}
	drive(t, m, m.SetSize(50, 8))
	if got := m.Result().Bounds().Dx(); got != m.targetPixelWidth() || m.Err() != nil {
		t.Fatalf("width %d, target %d, err %v", got, m.targetPixelWidth(), m.Err())
	}
}

func TestSetHTMLOnRealGoroutines(t *testing.T) {
	m := htmlModel(t, ModelOptions{})
	msgs := make(chan tea.Msg, 16)
	cmds := []tea.Cmd{m.SetHTML(`<p>one</p>`), m.SetHTML(wrapHTML), m.SetHTML(`<p>final</p>`)}
	for _, cmd := range cmds {
		go func() { msgs <- cmd() }()
	}
	var rendered []RenderedMsg
	for range cmds {
		rendered = append(rendered, deliver(t, m, <-msgs)...)
	}
	if len(rendered) != 1 || rendered[0].Err != nil || !strings.Contains(resultText(m), "final") {
		t.Fatalf("rendered = %+v text = %q", rendered, resultText(m))
	}
}

func TestFailedSetHTMLAfterSupersededReflowStillReflows(t *testing.T) {
	m := htmlModel(t, ModelOptions{RenderOptions: document.Options{Limits: document.Limits{Bytes: 2048}}})
	deliver(t, m, oneHTML(t, m.SetHTML(wrapHTML)))
	_ = oneHTML(t, m.SetSize(60, 8)) // reflow in flight, superseded below
	deliver(t, m, oneHTML(t, m.SetHTML(strings.Repeat("x", 4096))))
	if got := m.Result().Bounds().Dx(); got != m.targetPixelWidth() {
		t.Fatalf("width %d, target %d", got, m.targetPixelWidth())
	}
}

const fragmentPage = `<p>before</p><nthtml-fragment name="A"><p>between</p><nthtml-fragment name="B"><p>after</p>`

func fragmentSource() HTMLSource {
	return HTMLSource{HTML: fragmentPage, Fragments: map[string]document.MathFragment{
		"A": {MathML: `<math><mi id="e">alpha</mi></math>`, IDPrefix: "a-"},
		"B": {MathML: `<math><mi id="e">beta</mi></math>`, IDPrefix: "b-"},
	}}
}

// cellOfSource finds a terminal cell whose innermost source element is id.
func cellOfSource(m *Model, id string) (image.Point, bool) {
	for y := 0; y < m.rows; y++ {
		for x := 0; x < m.cols; x++ {
			if got, ok := m.SourceAtCell(image.Pt(x, y).Add(m.origin)); ok && got == id {
				return image.Pt(x, y).Add(m.origin), true
			}
		}
	}
	return image.Point{}, false
}

func sourceIDs(t *testing.T, m *Model) map[string]string {
	t.Helper()
	scopes, err := m.Result().Document().Sources(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, s := range scopes {
		out[s.ID] = s.Fragment
	}
	return out
}

func TestSetHTMLSourceRendersFragments(t *testing.T) {
	m := htmlModel(t, ModelOptions{})
	driveRaw(t, m, m.SetSize(60, 20))
	rendered := deliver(t, m, oneHTML(t, m.SetHTMLSource(fragmentSource())))
	if len(rendered) != 1 || rendered[0].Err != nil || m.Err() != nil {
		t.Fatalf("rendered = %+v err = %v", rendered, m.Err())
	}
	ids := sourceIDs(t, m)
	if ids["a-e"] != "A" || ids["b-e"] != "B" {
		t.Fatalf("sources = %v", ids)
	}
	var bounds []image.Rectangle
	for _, id := range []string{"a-e", "b-e"} {
		if _, ok := m.ShowFocusSource(id); !ok {
			t.Fatalf("ShowFocusSource(%q) failed", id)
		}
		bounds = append(bounds, m.sourceFocusBounds)
	}
	if bounds[0] == bounds[1] {
		t.Fatalf("both ids focus %v", bounds[0])
	}
	for _, id := range []string{"a-e", "b-e"} {
		cell, ok := cellOfSource(m, id)
		if !ok {
			t.Fatalf("no cell resolves to %q", id)
		}
		if got, _ := m.SourceAtCell(cell); got != id {
			t.Fatalf("SourceAtCell(%v) = %q, want %q", cell, got, id)
		}
	}
}

func TestSetHTMLSourceCopiesFragmentMap(t *testing.T) {
	m := htmlModel(t, ModelOptions{})
	src := fragmentSource()
	cmd := m.SetHTMLSource(src)
	src.Fragments["A"] = document.MathFragment{MathML: `<math><mi id="e">mutated</mi></math>`, IDPrefix: "z-"}
	delete(src.Fragments, "B")
	deliver(t, m, oneHTML(t, cmd))
	if m.Err() != nil {
		t.Fatal(m.Err())
	}
	ids := sourceIDs(t, m)
	if ids["a-e"] != "A" || ids["b-e"] != "B" || len(ids) < 2 {
		t.Fatalf("render used the mutated map: %v", ids)
	}
	if _, ok := ids["z-e"]; ok || strings.Contains(resultText(m), "mutated") {
		t.Fatal("mutation leaked into the render")
	}
}

func TestSetHTMLSourceFragmentError(t *testing.T) {
	m := htmlModel(t, ModelOptions{})
	deliver(t, m, oneHTML(t, m.SetHTMLSource(fragmentSource())))
	prev := m.Result()
	if prev == nil {
		t.Fatal(m.Err())
	}
	bad := HTMLSource{HTML: fragmentPage, Fragments: map[string]document.MathFragment{
		"A": {MathML: `<math><span>x</span></math>`, IDPrefix: "a-"},
		"B": {MathML: `<math><mi>b</mi></math>`, IDPrefix: "b-"},
	}}
	rendered := deliver(t, m, oneHTML(t, m.SetHTMLSource(bad)))
	if m.Result() != prev {
		t.Fatal("failed render replaced result")
	}
	if len(rendered) != 1 {
		t.Fatalf("rendered = %+v", rendered)
	}
	for name, err := range map[string]error{"RenderedMsg": rendered[0].Err, "Err": m.Err()} {
		var fe *document.FragmentError
		if !errors.As(err, &fe) || fe.Name != "A" || !errors.Is(err, document.ErrFragment) {
			t.Fatalf("%s = %v, want *FragmentError for A", name, err)
		}
	}
}

func TestSetHTMLSourceReflowKeepsFragments(t *testing.T) {
	m := htmlModel(t, ModelOptions{})
	deliver(t, m, oneHTML(t, m.SetHTMLSource(fragmentSource())))
	doc, w := m.html.doc, m.Result().Bounds().Dx()
	drive(t, m, m.SetSize(60, 8))
	if m.html.doc != doc {
		t.Fatal("reflow re-parsed the document")
	}
	if got := m.Result().Bounds().Dx(); got == w || got != m.targetPixelWidth() {
		t.Fatalf("width %d -> %d, target %d", w, got, m.targetPixelWidth())
	}
	ids := sourceIDs(t, m)
	if ids["a-e"] != "A" || ids["b-e"] != "B" {
		t.Fatalf("sources after reflow = %v", ids)
	}
	for _, id := range []string{"a-e", "b-e"} {
		if _, ok := m.ShowFocusSource(id); !ok {
			t.Fatalf("ShowFocusSource(%q) failed after reflow", id)
		}
	}
}

func TestSetHTMLSourceKeepView(t *testing.T) {
	m := htmlModel(t, ModelOptions{})
	deliver(t, m, oneHTML(t, m.SetHTMLSource(HTMLSource{HTML: tallHTML})))
	driveRaw(t, m, m.Pan(0, 200))
	y := m.y
	if y == 0 {
		t.Fatal("precondition: did not scroll")
	}
	deliver(t, m, oneHTML(t, m.SetHTMLSource(HTMLSource{HTML: tallHTML, KeepView: true})))
	if m.y != y {
		t.Fatalf("keep view moved scroll %d -> %d", y, m.y)
	}
	deliver(t, m, oneHTML(t, m.SetHTMLSource(HTMLSource{HTML: tallHTML})))
	if m.y != 0 {
		t.Fatalf("scroll kept without KeepView: %d", m.y)
	}
}

func TestSetHTMLShorthandsUnchanged(t *testing.T) {
	for name, set := range map[string]func(*Model) tea.Cmd{
		"SetHTML":         func(m *Model) tea.Cmd { return m.SetHTML(fragmentPage) },
		"SetHTMLKeepView": func(m *Model) tea.Cmd { return m.SetHTMLKeepView(fragmentPage) },
		"nil map":         func(m *Model) tea.Cmd { return m.SetHTMLSource(HTMLSource{HTML: fragmentPage}) },
		"empty map": func(m *Model) tea.Cmd {
			return m.SetHTMLSource(HTMLSource{HTML: fragmentPage, Fragments: map[string]document.MathFragment{}})
		},
	} {
		m := htmlModel(t, ModelOptions{})
		rendered := deliver(t, m, oneHTML(t, set(m)))
		if len(rendered) != 1 || rendered[0].Err != nil || m.Err() != nil {
			t.Fatalf("%s: rendered = %+v err = %v", name, rendered, m.Err())
		}
		if !strings.Contains(resultText(m), "between") {
			t.Fatalf("%s: text = %q", name, resultText(m))
		}
	}
}

func TestSetHTMLSourceHostPaintedRejected(t *testing.T) {
	m := NewWithOptions(nil, ModelOptions{HostPainted: true})
	t.Cleanup(func() { driveRaw(t, m, m.Close()) })
	if cmd := m.SetHTMLSource(fragmentSource()); cmd != nil || m.Err() == nil {
		t.Fatal("host-painted SetHTMLSource not rejected")
	}
}
