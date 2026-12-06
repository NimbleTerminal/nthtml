# Async `SetHTML` and `DisableKeys` on the viewer Model

Date: 2026-12-06. Size: small change.

## Intent

A host app wraps `nthtml.Model` in its own `mathSlot` to get three things the
model lacks: rendering off the UI goroutine, dropping superseded renders, and
reflowing at the terminal's pixel width. It also swallows every key press so
the model does not take `j/k/t/u`. The model should own all of that so the
wrapper can be deleted.

## Goals

- `SetHTML(html string) tea.Cmd` and `SetHTMLKeepView(html string) tea.Cmd`:
  parse and render in a background command; never block `Update`.
- The model owns cancellation and stale-result dropping.
- Width changes re-render `SetHTML` content in the background at the new
  pixel width.
- `ModelOptions.DisableKeys` turns off the model's key bindings.

## Non-goals

- Untrusted-fragment isolation (separate project, next).
- A rebindable key map.
- Changing `SetResult`, `SetResultKeepView`, or the existing synchronous
  `ReflowTypeset` path for results supplied by the host.

## Anti-goals

- Any behaviour change for current callers that never call `SetHTML` or set
  `DisableKeys`.
- A stale or cancelled render ever replacing a newer one, or reporting an
  error to the host.

## Approaches

- **A. `SetHTML` only**, resize reflow stays synchronous. Smallest, but a
  resize on a large document still blocks the UI, so the host keeps part of
  its wrapper.
- **B. `SetHTML` plus background reflow for that content.** Picked by Evan:
  it removes the whole wrapper and leaves existing callers untouched.
- **C. All reflow asynchronous**, including `SetResult` content. One code
  path, but `Result()` would no longer be the new layout when `SetSize`
  returns, which changes behaviour for existing callers.

Host-painted mode was ruled out: it has cancellation and sequencing but makes
the host own layout, which is the wrapper being removed.

## Design

### SetHTML

- `SetHTML` records the HTML as the model's owned source, cancels any
  in-flight HTML render, increments a sequence number, and returns a command.
- The command runs `document.Parse` (limits from `ModelOptions.RenderOptions`)
  then `Document.Render` with `RenderOptions`, `Width` set to the target pixel
  width and `NoImage` false, under a cancellable context. It returns an
  unexported message carrying owner, sequence, result and error.
- `Update` handles that message: ignored unless owner is this model and the
  sequence is current. On success the result is installed through the existing
  `setResult` path (`keepView` as requested by the call). On error `Err()` is
  set and the displayed result is left alone.
- After a current render lands or fails, the model emits
  `RenderedMsg{Owner *Model, Err error}`. Cancelled and stale renders emit
  nothing.
- The parsed `Document` is kept so reflow skips re-parsing.
- The old result stays on screen until the new one is installed.
- `SetResult`, `SetResultKeepView` and `Close` cancel any in-flight HTML
  render and drop ownership of the HTML source.
- In host-painted mode `SetHTML` sets `Err()` to the same kind of error
  `SetResult` gives there and returns nil.

### Target pixel width

- Extract the width computation now inline in `SetSize` (Kitty cell width ×
  columns × resolution, else raster geometry, fallback `cols*10`, clamped to
  32..4096) into one helper used by both the existing synchronous reflow and
  the new path.

### Background reflow

- Applies only while the model owns a `SetHTML` source; independent of the
  `ReflowTypeset` option.
- When the target pixel width differs from the installed result's width
  (after `SetSize`/`SetBounds`, or when a forwarded message changes the
  picture's mode or cell pixel size), start a background render of the kept
  `Document` at the new width, with keep-view semantics, through the same
  cancel/sequence path. It also emits `RenderedMsg`.
- If a render for that same width is already in flight, do not restart it.

### DisableKeys

- `ModelOptions.DisableKeys bool`. When set, `Update` ignores
  `tea.KeyPressMsg` and `tea.PasteMsg` for its own bindings; they are still
  forwarded to the pictures as today. Mouse, wheel and all exported methods
  keep working.
- Interactive `/` search input is unreachable with keys disabled; hosts call
  `Search` and `NextMatch`.

### My calls (not discussed, correct if wrong)

- `RenderedMsg` name and shape.
- Reflow for `SetHTML` content is on regardless of `ReflowTypeset`.
- Reflow also triggers on cell-size discovery, not only `SetSize`, so the
  first render made before terminal geometry is known gets corrected.
- A failed render keeps the previous result displayed.

## Left to the builder

- Field names, the unexported message type, and file placement (a new
  `model_html.go` is suggested).
- Tests: stale result dropped; cancel on supersede, `SetResult` and `Close`;
  error path keeps the old result and emits `RenderedMsg` with `Err`; reflow
  on width change without re-parse; no restart for an in-flight same-width
  render; `DisableKeys` ignores keys but not mouse; existing tests unchanged.
- README section and CHANGELOG entry.
