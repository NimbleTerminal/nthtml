# Async SetHTML and DisableKeys Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Let `nthtml.Model` render HTML in the background with its own cancellation, stale-result dropping and pixel-width reflow, and let hosts turn off its key bindings.

**Architecture:** A new `model_html.go` holds an `htmlState` on the Model (kept `*document.Document`, sequence number, cancel func, in-flight width). `SetHTML` returns a `tea.Cmd` that parses and renders under a cancellable context and delivers an unexported `htmlRenderedMsg`; `Update` installs it through the existing `setResult` only if the sequence is current, then emits `RenderedMsg`. Width changes re-render the kept Document through the same path. `DisableKeys` is a guard at the top of the key handling in `Update`.

**Tech Stack:** Go 1.26, `charm.land/bubbletea/v2`, `nimbleterminal.dev/ntpicture`, package `nimbleterminal.dev/nthtml/document`.

**Spec:** `docs/superpowers/specs/2026-12-06-async-set-html-design.md`

## Global Constraints

- No behaviour change for callers that never call `SetHTML` or set `DisableKeys`; every existing test passes unmodified.
- `SetResult`, `SetResultKeepView` and the synchronous `ReflowTypeset` path keep their current semantics for host-supplied results.
- A stale or cancelled render never replaces a newer result and never emits `RenderedMsg`.
- A failed current render sets `Err()`, leaves the displayed result alone, and emits `RenderedMsg` with `Err`.
- Target pixel width is clamped to 32..4096 with fallback `cols*10` (the values now inline in `SetSize`).
- Work on a branch, not `main`. Verify with `task test` and `task vet`; format with `task fmt`.
- Tests live in package `nthtml` beside the code and use the existing `driveRaw` helper (`model_test.go:238`).

## Review Focus

- `SetHTML` called before `Init`/`SetSize` and before terminal geometry is known: renders at the 80-column fallback width, then corrects itself once cell size arrives (test in Task 3).
- HTML larger than `RenderOptions.Limits.Bytes`: no panic, previous result stays, `RenderedMsg.Err` wraps `document.ErrLimit` (test in Task 2).
- Empty string passed to `SetHTML`: installs an empty result or reports an error through `RenderedMsg`, never panics (test in Task 2).
- A burst of resizes while a render is in flight: only the last width's result is installed, earlier ones are dropped (test in Task 3).
- HTML landing while the model is in `LayoutTTY`: TTY lines reflect the new content (test in Task 2).

---

### Task 1: `DisableKeys`

**Files:**
- Modify: `model.go` (`ModelOptions`, `Model`, `NewWithOptions`, `Update`)
- Modify: `README.md` (widget key section near line 170), `CHANGELOG.md` (Unreleased)
- Test: `model_keys_test.go` (create)

**Interfaces:**
- Produces: `ModelOptions.DisableKeys bool`; unexported `Model.disableKeys bool`.

- [ ] **Step 1: Write the failing tests**

```go
func keysModel(t *testing.T, disable bool) *Model {
	t.Helper()
	r := tallFocusResult(t)
	m := NewWithOptions(r, ModelOptions{DisableKeys: disable})
	t.Cleanup(func() { driveRaw(t, m, m.Close()) })
	driveRaw(t, m, m.initial, m.Picture().SetTerminal(false, 10, 20), m.SetSize(30, 8))
	return m
}

func TestDisableKeysIgnoresBindings(t *testing.T) {
	m := keysModel(t, true)
	for _, k := range []rune{'j', 't', '/', '+'} {
		driveRaw(t, m, m.Update(tea.KeyPressMsg{Code: k, Text: string(k)}))
	}
	if m.y != 0 || m.zoom != 0 || m.LayoutMode() != LayoutTypeset || m.SearchInputActive() {
		t.Fatalf("keys acted: y=%d zoom=%d mode=%v searching=%v", m.y, m.zoom, m.LayoutMode(), m.SearchInputActive())
	}
	driveRaw(t, m, m.Update(tea.PasteMsg{Content: "x"}))
	if m.SearchInput() != "" {
		t.Fatal("paste reached search input")
	}
}

func TestDisableKeysKeepsWheelAndMethods(t *testing.T) {
	m := keysModel(t, true)
	driveRaw(t, m, m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown}))
	if m.y == 0 {
		t.Fatal("wheel ignored")
	}
	y := m.y
	driveRaw(t, m, m.Pan(0, 40))
	if m.y == y {
		t.Fatal("Pan ignored")
	}
}

func TestKeysEnabledByDefault(t *testing.T) {
	m := keysModel(t, false)
	driveRaw(t, m, m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"}))
	if m.y == 0 {
		t.Fatal("j did not pan")
	}
}
```

- [ ] **Step 2: Run to verify failure**

Run: `go test -run 'DisableKeys|KeysEnabled' .`
Expected: FAIL, `unknown field DisableKeys`.

- [ ] **Step 3: Implement**

Add `DisableKeys bool` to `ModelOptions` with this doc comment: "DisableKeys makes Update ignore key presses and pastes for the model's own bindings. Mouse, wheel and exported methods are unaffected; hosts drive search through Search and NextMatch." Copy it to `m.disableKeys` in `NewWithOptions` (both the host-painted and normal branches). In `Update`, the `tea.PasteMsg` and `tea.KeyPressMsg` cases do nothing when `m.disableKeys` is set, and the trailing `previousHover` refresh for key presses is skipped too; the messages are still forwarded to `m.pic`/`m.focusPic` as today.

- [ ] **Step 4: Run to verify pass**

Run: `go test .`
Expected: PASS, including all existing tests.

- [ ] **Step 5: Document and commit**

README: one sentence in the widget keys section naming `ModelOptions.DisableKeys`. CHANGELOG Unreleased: one bullet.

```bash
git add model.go model_keys_test.go README.md CHANGELOG.md
git commit -m "feat: add ModelOptions.DisableKeys"
```

---

### Task 2: `SetHTML`, cancellation and stale dropping

**Files:**
- Create: `model_html.go`
- Modify: `model.go` (`Model` field, `SetResult`, `SetResultKeepView`, `SetSize`, `Close`, `Update`)
- Test: `model_html_test.go` (create)

**Interfaces:**
- Produces (exported):
  - `func (m *Model) SetHTML(html string) tea.Cmd`
  - `func (m *Model) SetHTMLKeepView(html string) tea.Cmd`
  - `type RenderedMsg struct { Owner *Model; Err error }`
- Produces (unexported, used by Task 3):
  - `func (m *Model) targetPixelWidth() int`
  - `type htmlState struct { doc *document.Document; seq uint64; cancel context.CancelFunc; width int; pending bool }` stored as `Model.html *htmlState` (nil means the model does not own an HTML source)
  - `type htmlRenderedMsg struct { owner *Model; seq uint64; doc *document.Document; result *document.Result; keepView bool; err error }`
  - `func (m *Model) startHTMLRender(html string, doc *document.Document, width int, keepView bool) tea.Cmd` — exactly one of `html`/`doc` is used: `doc == nil` means parse `html` first
  - `func (m *Model) applyHTML(msg htmlRenderedMsg) tea.Cmd`
  - `func (m *Model) cancelHTML(drop bool)` — cancels in-flight work and bumps `seq`; `drop` also sets `m.html = nil`

- [ ] **Step 1: Write the failing tests**

```go
func htmlModel(t *testing.T, opts ModelOptions) *Model {
	t.Helper()
	m := NewWithOptions(nil, opts)
	t.Cleanup(func() { driveRaw(t, m, m.Close()) })
	driveRaw(t, m, m.Init(), m.Picture().SetTerminal(false, 10, 20), m.SetSize(30, 8))
	return m
}

// run executes cmd (and nested batches) and returns the non-raw messages
// without feeding them to Update, so tests control delivery order.
func collect(t *testing.T, cmd tea.Cmd) []tea.Msg

func TestSetHTMLInstallsAndReports(t *testing.T) {
	m := htmlModel(t, ModelOptions{})
	if m.Result() != nil { t.Fatal("precondition") }
	msgs := collect(t, m.SetHTML(`<p id=a>hello</p>`))
	// exactly one htmlRenderedMsg; Result still nil until delivered
	if m.Result() != nil { t.Fatal("installed before delivery") }
	out := collect(t, m.Update(msgs[0]))
	if m.Result() == nil || !strings.Contains(m.Result().TextIndex().Text, "hello") { t.Fatal("not installed") }
	// out contains RenderedMsg{Owner: m, Err: nil}
}

func TestSetHTMLDropsStale(t *testing.T) {
	m := htmlModel(t, ModelOptions{})
	first := m.SetHTML(`<p>old</p>`)
	second := m.SetHTML(`<p>new</p>`)
	newMsgs := collect(t, second)
	collect(t, m.Update(newMsgs[0]))
	// hand-build a successful stale message so the test does not depend on cancellation timing
	stale := newMsgs[0].(htmlRenderedMsg)
	stale.seq--
	stale.result = mustRender(t, `<p>old</p>`)
	if out := collect(t, m.Update(stale)); len(out) != 0 { t.Fatal("stale render reported") }
	if !strings.Contains(m.Result().TextIndex().Text, "new") { t.Fatal("stale render installed") }
	// the superseded command observes cancellation
	if msg := first().(htmlRenderedMsg); msg.err == nil { t.Fatal("superseded render not cancelled") }
}

func TestSetHTMLErrorKeepsPrevious(t *testing.T) {
	m := htmlModel(t, ModelOptions{RenderOptions: document.Options{Limits: document.Limits{Bytes: 64}}})
	driveRaw(t, m, m.SetHTML(`<p>ok</p>`))
	prev := m.Result()
	msgs := collect(t, m.SetHTML(strings.Repeat("x", 200)))
	out := collect(t, m.Update(msgs[0]))
	// m.Result() == prev; m.Err() and the RenderedMsg.Err both satisfy errors.Is(err, document.ErrLimit)
}

func TestSetHTMLEmptyDoesNotPanic(t *testing.T) // SetHTML("") then deliver: no panic, one RenderedMsg

func TestSetResultAndCloseCancelHTML(t *testing.T) {
	// SetHTML, then SetResult(r) before delivery; delivering the HTML message leaves Result()==r,
	// emits nothing, and m.html == nil. Same with Close: delivery emits nothing.
}

func TestSetHTMLKeepViewPreservesScroll(t *testing.T) {
	// install tall HTML, Pan(0, 200), SetHTMLKeepView(same tall HTML), deliver: m.y unchanged.
	// Repeat with SetHTML: m.y == 0.
}

func TestSetHTMLInTTYMode(t *testing.T) {
	// SetLayoutMode(LayoutTTY), SetHTML(`<p>ttytext</p>`), deliver: m.View() contains "ttytext".
}

func TestSetHTMLHostPaintedRejected(t *testing.T) {
	// NewWithOptions(nil, ModelOptions{HostPainted: true}); SetHTML returns nil and m.Err() != nil.
}
```

`collect` and `mustRender` are small helpers in the test file; `collect` mirrors `driveRaw`'s batch unwrapping.

- [ ] **Step 2: Run to verify failure**

Run: `go test -run SetHTML .`
Expected: FAIL, `m.SetHTML undefined`.

- [ ] **Step 3: Extract `targetPixelWidth`**

Move the width computation from `SetSize` (`model.go`, the block from `targetW := m.pic.RasterGeometry().Pixels.X` through the `max(32, min(4096, targetW))` clamp) into `func (m *Model) targetPixelWidth() int` in `model_html.go`, and call it from `SetSize`. No behaviour change.

- [ ] **Step 4: Implement the render path in `model_html.go`**

- `SetHTML`/`SetHTMLKeepView`: in host-painted mode set `m.err = fmt.Errorf("nthtml: use SetPaintedResult in host-painted mode")` and return nil. Otherwise ensure `m.html` exists, clear `m.html.doc`, and return `m.startHTMLRender(html, nil, m.targetPixelWidth(), keepView)`.
- `startHTMLRender`: cancel any in-flight context, increment `seq`, record `width` and `pending = true`, snapshot `opts := m.renderOpts` with `Width = width` and `NoImage = false`, and return a command that runs `document.Parse(ctx, strings.NewReader(html), opts.Limits)` when `doc == nil`, then `doc.Render(ctx, opts)`, and returns `htmlRenderedMsg`. The command must not touch the Model.
- `applyHTML`: return nil unless `msg.owner == m`, `m.html != nil` and `msg.seq == m.html.seq`. Clear `pending` and release the cancel func. On error: set `m.err`, emit `RenderedMsg{m, err}`. On success: clear `m.err`, store `msg.doc` in `m.html.doc`, call `m.setResult(msg.result, msg.keepView)`, and batch its command with one that returns `RenderedMsg{Owner: m}`.
- `cancelHTML(drop)`: as in Interfaces.

Note: `setResult` overwrites `m.renderOpts` from `result.Options()`; snapshot the host's options once into `htmlState` on first `SetHTML` if that loses any field (check `Result.Options()` in `document/typeset.go:36`).

- [ ] **Step 5: Wire into `model.go`**

- Add `html *htmlState` to `Model`.
- `Update`: handle `htmlRenderedMsg` first, beside the `PaintReady` check, returning `m.applyHTML(v)`.
- `SetResult` and `SetResultKeepView` call `m.cancelHTML(true)` before `m.setResult` (the public wrappers only; `applyHTML` uses `setResult` directly).
- `Close` calls `m.cancelHTML(true)`.
- `SetSize`: skip the synchronous `ReflowTypeset` block when `m.html != nil` (Task 3 adds the async replacement).

- [ ] **Step 6: Run to verify pass**

Run: `go test . && task vet`
Expected: PASS.

- [ ] **Step 7: Commit**

```bash
git add model.go model_html.go model_html_test.go
git commit -m "feat: add async Model.SetHTML with cancellation and stale-result dropping"
```

---

### Task 3: Background reflow for `SetHTML` content, docs

**Files:**
- Modify: `model_html.go`, `model.go` (`SetSize`, `Update`)
- Modify: `README.md`, `CHANGELOG.md`
- Test: `model_html_test.go`

**Interfaces:**
- Consumes: `targetPixelWidth`, `htmlState`, `startHTMLRender`, `applyHTML` from Task 2.
- Produces: `func (m *Model) reflowHTML() tea.Cmd` — nil unless the model owns an HTML source and a re-render is needed.

- [ ] **Step 1: Write the failing tests**

```go
func TestHTMLReflowsOnResize(t *testing.T) {
	m := htmlModel(t, ModelOptions{}) // ReflowTypeset deliberately off
	driveRaw(t, m, m.SetHTML(strings.Repeat(`<p>some wrapping text here</p>`, 20)))
	w, doc := m.Result().Bounds().Dx(), m.html.doc
	msgs := collect(t, m.SetSize(60, 8))
	// Result width still w (old picture stays up); msgs holds one htmlRenderedMsg
	collect(t, m.Update(first htmlRenderedMsg in msgs))
	// m.Result().Bounds().Dx() == m.targetPixelWidth() != w; m.html.doc == doc (no re-parse)
}

func TestHTMLReflowKeepsView(t *testing.T) // Pan(0,200), resize, deliver: m.y stays > 0

func TestHTMLReflowBurstInstallsLast(t *testing.T) {
	// SetSize(40,8), SetSize(50,8), SetSize(60,8) collected without delivery; deliver all three
	// in order: exactly one RenderedMsg, final width == targetPixelWidth() for 60 columns.
}

func TestHTMLReflowNoRestartSameWidth(t *testing.T) {
	// SetSize(60,8) then SetSize(60,9): second returns no htmlRenderedMsg and m.html.seq unchanged.
}

func TestHTMLReflowOnCellSizeDiscovery(t *testing.T) {
	// Model created, SetHTML delivered before SetTerminal; then driveRaw SetTerminal(true, 12, 24)
	// through Update: Result width becomes m.targetPixelWidth().
}

func TestHTMLResizeDuringInitialRender(t *testing.T) {
	// SetHTML not yet delivered, SetSize to a new width, deliver the first message:
	// it installs (or is superseded) and the final Result width == targetPixelWidth().
}

func TestSetResultContentStillReflowsSynchronously(t *testing.T) {
	// ReflowTypeset: true with SetResult content: Result width changes before SetSize returns (existing behaviour).
}
```

- [ ] **Step 2: Run to verify failure**

Run: `go test -run HTMLReflow .`
Expected: FAIL, widths unchanged after resize.

- [ ] **Step 3: Implement `reflowHTML`**

Return nil when `m.html == nil` or in host-painted mode. Let `w := m.targetPixelWidth()`.
- If a render is pending: return nil when `m.html.width == w`. Otherwise, if `m.html.doc != nil` restart from the kept Document with `startHTMLRender("", doc, w, true)`; if the initial parse is still in flight (no doc yet) return nil and let `applyHTML` catch the mismatch.
- If nothing is pending: return nil when `m.result` is nil, `m.html.doc` is nil, or the installed result's width equals `w`; else `startHTMLRender("", doc, w, true)`.

`applyHTML` (success path) additionally batches `m.reflowHTML()` so a result that landed at an outdated width is corrected.

- [ ] **Step 4: Call sites**

- `SetSize`: batch `m.reflowHTML()` into every return on the non-host-painted path.
- `Update`: on the non-host-painted path, batch `m.reflowHTML()` into the final return so a change in picture mode or cell pixel size triggers it.

- [ ] **Step 5: Run to verify pass**

Run: `task test && task vet`
Expected: PASS.

- [ ] **Step 6: Document**

README: a short "Background rendering" subsection in the widget docs covering `SetHTML`, `SetHTMLKeepView`, `RenderedMsg` (emitted for landed or failed renders only; reapply `ShowFocusSource` on it), reflow on width change independent of `ReflowTypeset`, and that `SetResult`/`Close` cancel and release the HTML source. CHANGELOG Unreleased: one bullet for the feature.

- [ ] **Step 7: Commit**

```bash
git add model.go model_html.go model_html_test.go README.md CHANGELOG.md
git commit -m "feat: reflow SetHTML content in the background on width change"
```
