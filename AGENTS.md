# AGENTS.md

Guidance for coding agents working in this repository.

## What this is

`nimbleterminal.dev/nthtml` is a pure-Go constrained HTML, CSS, and W3C MathML
Core document renderer and Bubble Tea v2 viewer widget. From one parsed
`*document.Document`, it produces:

- **Typeset pixel rasters** (`*image.RGBA` or band-painted `Painter` viewports,
  structured `Box` metadata, link hit regions, and `TextIndex` rune geometry),
  displayed in terminals through `nimbleterminal.dev/ntpicture` (Kitty graphics
  or half-block glyphs) or on an HTML canvas under `GOOS=js GOARCH=wasm`.
- **TTY terminal-cell layouts** (`Document.TTY`, `Document.TTYLayout`):
  CSS-colored and emphasized text wrapped by UAX #29 grapheme clusters, Unicode
  tables (with narrow-terminal stacked-record fallback), 2D Unicode cell-grid
  block equations, and OSC 8 hyperlinks.
- **`nttypeset` reading documents** (`nimbleterminal.dev/nthtml/typeset`):
  styled blocks, nested `Section` decorations, table cell styles, source-anchor
  maps, and bounded lazy `ChunkSource` slices for long conversation histories.

`nimbleterminal.dev/nthtml/latex` compiles a bounded TeX and `amsmath` math
dialect into canonical W3C MathML Core markup. Develop with Go 1.27.5; the
module minimum is Go 1.26.12 (`CGO_ENABLED=0` across all build and CI paths).

What it is not:

- Not a general web browser: no JavaScript execution, no live DOM/event loop,
  no animations or arbitrary transforms, and no editable form controls.
- No implicit network or filesystem access: external URLs, stylesheets, images,
  and fonts are never fetched automatically.
- `latex` intentionally omits Turing-complete user macro expansion (`\def`,
  `\newcommand`, `\csname`).

Longer-form docs: `README.md` (API overview, untrusted MathML fragment contract,
and HTML/CSS support matrix), `CHANGELOG.md`, `docs/host-painted.md`
(host-worker viewport band painting), `docs/mathml-core.md` (MathML Core layout
and WPT suite), `docs/tty-styling.md`, `docs/typeset-subset.md` (shared
typesetting migration scope), and `internal/conformance/README.md` (offline WPT
and Chromium differential harnesses).

## Commands

All tasks run through [Go Task](https://taskfile.dev) (`Taskfile.yml`) with
`GOWORK=off` and `CGO_ENABLED=0` for both native and browser WebAssembly builds
(upstream `charm.land/bubbletea/v2` `v2.3.0+` supports `js/wasm` directly). Do
not run bare `go` commands if a local gitignored `go.work` exists; always set
`GOWORK=off`. WASM tests and browser smoke checks require Node (CI uses Node
26); `task serve` requires Python 3.

```sh
task ci                     # full gate: check, fuzz, build, test-wasm, test-web, conformance, mathml
task check                  # native tests, go vet, gofmt check, go mod tidy -diff, git diff --check
task test                   # native tests (-mod=readonly ./...)
task vet                    # go vet -mod=readonly ./...
task fmt                    # go fmt ./...
task go-tidy                # go mod tidy
task build                  # bin/nthtml and bin/nthtml-demo
task fuzz                   # 10 fuzz targets across document, latex, typeset (DURATION=10s WORKERS=2)
task test-wasm              # GOOS=js GOARCH=wasm build + Node go_js_wasm_exec tests across ./...
task build-wasm-site        # build web/app.wasm, web/wasm_exec.js, and web/licenses/
task test-web               # build-wasm-site + Node scripts/wasm-smoke.cjs across all 12 demos
task serve-wasm-site        # serve web/ at http://127.0.0.1:8080 (alias: task serve PORT=8080)
task demo                   # interactive terminal viewer (DEMO=overview|invoice|math|guide|...)
task render                 # render HTML to PNG (INPUT=... OUTPUT=document.png WIDTH=800)
task previews               # regenerate checked-in examples/demo/previews/*.png
task conformance            # pinned offline WPT HTML/CSS visual suite -> artifacts/conformance/
task mathml                 # pinned offline WPT MathML Core suite -> artifacts/mathml/
task differential           # optional headless Chromium differential report
task differential:typeset   # compare typeset adapter against Chromium
```

Single tests and targeted runs:

```sh
GOWORK=off go test -mod=readonly -run 'TestName' ./document
GOWORK=off CGO_ENABLED=1 go test -mod=readonly -race . ./document ./latex ./typeset
GOWORK=off GOOS=js GOARCH=wasm \
  go test -mod=readonly -exec "$(go env GOROOT)/lib/wasm/go_js_wasm_exec" \
  -run 'TestName' ./document
GOWORK=off go test ./document -run '^$' -fuzz '^FuzzFragment$' -fuzztime 30s -parallel 2
```

In `internal/conformance`, `TestDifferentialSuite`, `TestReplacedSizingChromium`,
and `TestTypeset*Chromium` launch local headless Chromium over CDP when `FindChromium()` locates a binary
(and skip automatically when absent). In sandboxes that forbid browser child
processes or CDP sockets, set `NTHTML_CHROMIUM=/nonexistent` to skip the live
Chromium tests cleanly, and state that Chromium differential tests were skipped
when reporting results.

## Module and package layout

Single Go module: `nimbleterminal.dev/nthtml`.

- **Root package `nthtml`** (`.`): Bubble Tea v2 viewer widget (`Model`, `New`,
  `NewWithOptions`, `SetResult*`, `SetHTML`, `SetHTMLKeepView`,
  `SetHTMLSource`, `PlanPaint`, `SetPaintedResult`) backed by `ntpicture`.
- **`document`** (`nimbleterminal.dev/nthtml/document`): HTML/CSS/MathML
  parser, selector cascade, pixel layout and band `Painter`, TTY cell layout,
  grapheme-aware `TextIndex`, and isolated `MathFragment` slots. **Never
  imports Bubble Tea, `ntpicture`, or `nttypeset`** (only stdlib,
  `golang.org/x/{image,net,text}`, `ntfonts`, `ntsvg`, `go-mermaid`, and
  `clipperhouse/uax29/v2`).
- **`latex`** (`nimbleterminal.dev/nthtml/latex`): bounded TeX / `amsmath` to
  W3C MathML Core compiler (`Convert`, `Write`, `ConvertHTML`, `Limits`).
  **Stdlib-only**; never imports `document`, Bubble Tea, or third-party
  modules.
- **`typeset`** (`nimbleterminal.dev/nthtml/typeset`): bridges parsed
  `*document.Document` trees and rendered boxes into `nimbleterminal.dev/nttypeset`
  (`Build`, `BuildWithSources`, `BuildChunked`, `Raster`, `RenderResult`,
  `FromResult`, `FromBoxes`), with optional Chroma syntax highlighting.

Never add sibling-directory `replace` directives to `go.mod`. The only `replace`
in `go.mod` pins the vector rasterizer fork shared with `nttypeset` and `ntsvg`
for even-odd SVG holes and glyph outlines:

```go
replace github.com/srwiley/rasterx => github.com/neomantra/rasterx v0.1.1
```

Go does not inherit dependency replacements; keep the `README.md` instructions
and `licenses/diagrams/README.md` versions synchronized whenever updating module
pins.

## File map

| Path | Role |
| --- | --- |
| `model.go`, `kitty_cells.go` | `Model`, `ModelOptions`, `LayoutMode`, `TypesetFit`, viewport cropping, zoom/pan/`ScrollTo`, and `ntpicture` integration. |
| `model_html.go` | Async `SetHTML`, `SetHTMLKeepView`, `SetHTMLSource`, `RenderedMsg`, monotonic cancellation, and background width reflow. |
| `model_paint.go` | Host-painted viewport planning (`PlanPaint`, `PaintRequest`, `PaintedResult`, `SetPaintedResult` with `keepView` origin/zoom retention). |
| `model_focus.go`, `model_links.go`, `model_mouse.go`, `model_navigation.go` | Link and source focus rings (clipped inside fragments), `HostLinkActivation`, pointer hover/press/`CancelPress`, drag selection, `/` search, and copy. |
| `document/document.go`, `fragment.go`, `fragment_layout.go` | `Parse`, `ParseWith`, `Document`, `Result`, `Limits`, `ErrLimit`, and untrusted `<nthtml-fragment>` tokenization, ID prefixing, and clip/isolation rules. |
| `document/css.go`, `css_subres.go`, `selectors.go`, `rule_index.go`, `layers.go`, `supports.go`, `media_range.go`, `platform_state.go`, `root_style.go`, `css_rule_count.go` | Bounded CSS parser, `ScanCSSImports`/`RewriteCSSURLs`, selector matching and `:has()`, `@layer`, `@media`, `@supports`, `CSSRuleCount`, `RenderState` (`:active`, popovers), and `RootStyleProperty`/`StyleProperty`. |
| `document/layout.go`, `blocks.go`, `flex.go`, `grid.go`, `table*.go`, `position.go`, `floats.go`, `margins.go`, `pages.go` | Block/inline formatting, flex, grid, tables (`colspan`/`rowspan`, collapsed/separate borders), constrained positioning, floats, margin collapse, and `PageBreak`. |
| `document/paint.go`, `painter.go`, `background.go`, `rounded.go`, `image.go`, `diagram.go`, `svg_color.go`, `controls.go` | Display-list recording, viewport band `Painter`, backgrounds/gradients, allowlisted images (`DecodeImageWithLimit`), `ntsvg`/Mermaid diagrams (`WarningItems`), and static form-control rendering. |
| `document/replaced.go` | Outlined boxes of sized media elements, and host content for `<video>`, `<canvas>`, `<iframe>`, `<object>`, `<embed>` (`Options.Replaced`, `Result.Replaced`): CSS replaced-element sizing in every layout mode, `object-fit` placement shared with `image.go`, stills. Expected sizes in `document/testdata/replaced/` are a browser's; never edit them to fit the code. |
| `document/fonts.go`, `font_values.go`, `glyph_fallback.go`, `text_metrics.go`, `woff.go` | `ntfonts` faces, `@font-face` (`FontSourceList`, `FontSources`) / `Options.WebFonts` variant selection, bounded WOFF 1.0 unpacking, and per-run glyph fallback. |
| `document/math*.go`, `stixtwomath_regular.otf.zlib` | W3C MathML Core layout, OpenType `MATH` table reader, Operator Dictionary, stretchy/scripted/table math, and embedded STIX Two Math. |
| `document/tty*.go`, `navigation.go`, `links.go` | Terminal-cell `TTYLayout`, 2D TTY math, Unicode/stacked tables, UAX #29 grapheme wrapping and fragment separators, OSC 8 links, and cluster-aware `TextIndex`. |
| `latex/` | Lexer, bounded parser, symbol tables, MathML Core emitter, and HTML delimiter scanner (`$...$`, `$$...$$`, `\(...\)`, `\[...\]`). |
| `typeset/` | `Document.ExtractTypeset` → `nttypeset.Document` and `ChunkSource` adapters, section decoration mapping, and `SourceMap`. |
| `cmd/nthtml` | CLI exporter and interactive viewer (`-mode png\|typeset\|tty\|view`, `-bridge`, `-latex`). |
| `cmd/nthtml-conformance`, `cmd/nthtml-mathml`, `cmd/nthtml-differential`, `internal/conformance/` | Pinned WPT HTML/CSS (200 cases), WPT MathML Core (618 cases + 81 `.woff` fonts), and Chromium differential harnesses. |
| `examples/demo`, `examples/tty-styles`, `internal/demos` | Shared 12-document gallery (native Bubble Tea on `!js`, canvas + `<pre>` WebAssembly API on `js && wasm`) and side-by-side Typeset/TTY comparison app. |
| `web/index.html`, `scripts/` | Static browser gallery shell, `build-web.sh` WASM staging script, `wasm-smoke.cjs` Node smoke runner, and `fuzz.sh`. |

## Invariants

Breaking these breaks callers or security boundaries, even if unit tests pass:

- **No panic crosses a public boundary, including on 32-bit `wasm`.** Parsers,
  cascade, layout, font/WOFF readers, SVG sanitization, `latex`, `typeset`, and
  `TTY` enforce `Limits` (`ErrLimit`) and honour `context.Context`
  cancellation. Guard integer arithmetic against 32-bit `int` overflow on
  `GOOS=js GOARCH=wasm`.
- **Zero implicit external I/O.** Images (`Options.Images`,
  `Options.BackgroundImages`, `Options.SVGImages`) and web fonts
  (`Options.WebFonts`) resolve strictly through caller-provided maps or bounded
  inline `data:` URLs where documented. Never add `net/http` or `os.Open`
  fallbacks inside `document`, `latex`, or `typeset`.
- **Untrusted `MathFragment` isolation is fail-closed.**
  - Fragment bytes never pass through the host HTML tokenizer; disallowed
    elements, malformed tags, non-ASCII/oversized IDs (`> 256` bytes), C0/C1
    controls, bidi embeddings/overrides/isolates, or invalid UTF-8 return
    `*document.FragmentError` (`errors.Is(err, document.ErrFragment)`), never a
    partial or silently stripped formula.
  - All fragment ink, hit-testing, and viewer focus rings are clipped to the
    placeholder's padding box (`Box.Clip`), regardless of host `overflow` or
    responsive `@media` visibility.
  - Fragment content cannot influence host `:has()` matching or step budgets,
    `Options.Colors` palette detection, host link `Link.Text` labels, synthetic
    `nthtml-control-N` numbering, or host `typeset` block/section `SourceID`s
    (`Box.Fragment` and `Span.Fragment` track provenance without merging host
    and fragment text).
  - In TTY output, fragment text never joins a neighbouring host or sibling
    fragment UAX #29 grapheme cluster across characters or line wraps, resolves
    only on its own cells (`TTYResult.AnchorRanges`, `SourceAt`, `TextIndex`),
    and blames `FragmentError` wrapping `ErrLimit` on fragment-induced limit
    failures.
- **Safe sharing of parsed and rendered values.** `*document.Document`,
  `*document.Result`, `*document.TTYResult`, and `*document.TextIndex` (including
  value copies of `TextIndex`) must remain safe for concurrent readers; never
  mutate shared slices or lazy caches without synchronization. `*nthtml.Model`
  belongs to the Bubble Tea `Update` goroutine.
- **Generated artifacts stay untracked.** Never commit `bin/`, `artifacts/`,
  `.task/`, `document.png`, `go.work`, or staged `web/` build outputs
  (`web/app.wasm`, `web/wasm_exec.js`, `web/licenses/`).

## Tests, conformance, and reporting

- Never weaken or overwrite `internal/conformance/expectations.json`,
  `mathml-expectations.json`, `typeset-baseline.json`, or vendored WPT SHA-256
  manifests to paper over a regression, and never count an unsupported
  prerequisite as `PASS`.
- Keep any crash or limit-regression inputs Go writes under `testdata/fuzz/` as
  permanent regression seeds; ordinary native and WASM `go test` runs replay
  them.
- When editing demo HTML under `examples/demo/` or `internal/demos/`, keep
  `scripts/wasm-smoke.cjs` assertions aligned, regenerate checked-in PNGs with
  `task previews`, and verify `./scripts/build-web.sh` + `wasm-smoke.cjs`.
- Automated tests do not establish visual quality. Distinguish unit/conformance
  passes from actual visual inspection when reporting results, and never claim
  a visual check that did not happen.
- Run `task ci` (or its equivalent `GOWORK=off` checks) before finishing a
  change.

## Documentation

- Record user-visible changes under `## Unreleased` in `CHANGELOG.md` in direct,
  exact prose naming affected APIs, bounds, and edge cases.
- Keep `README.md`, `AGENTS.md`, `docs/*.md`, and `licenses/diagrams/README.md`
  consistent with the code and `go.mod`.
