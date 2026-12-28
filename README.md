# nthtml — Constrained HTML/CSS document renderer & viewer for Bubble Tea

<p>
    <a href="https://github.com/NimbleTerminal/nthtml/tags"><img src="https://img.shields.io/github/tag/NimbleTerminal/nthtml.svg" alt="Latest Release"></a>
    <a href="https://pkg.go.dev/nimbleterminal.dev/nthtml?tab=doc"><img src="https://godoc.org/github.com/golang/gddo?status.svg" alt="GoDoc"></a>
    <a href="https://github.com/NimbleTerminal/nthtml/actions/workflows/check.yml"><img src="https://github.com/NimbleTerminal/nthtml/actions/workflows/check.yml/badge.svg" alt="CI"></a>
    <a href="https://github.com/NimbleTerminal/nthtml/blob/main/CODE_OF_CONDUCT.md"><img src="https://img.shields.io/badge/Contributor%20Covenant-2.1-4baaaa.svg" alt="Code Of Conduct"></a>
</p>

**[Try the live browser demo](https://nimbleterminal.github.io/nthtml/)**

**Constrained HTML/CSS documents, not a browser.**

A pure-Go document renderer and [Bubble Tea v2](https://github.com/charmbracelet/bubbletea) viewer widget (`nimbleterminal.dev/nthtml`) for [Nimble Terminal](https://nimbleterminal.dev).
Render HTML into pixels and structured boxes, display it in the terminal through
[`ntpicture`](https://github.com/NimbleTerminal/ntpicture) (Kitty graphics or half-block glyphs) or reflowed plain-text TTY cells, or compile the
same renderer to WebAssembly. No CGO, browser engine, JavaScript execution, or
implicit network/file access.

![Rendered demonstration](document/testdata/demo.png)

## Quickstart

```sh
go get nimbleterminal.dev/nthtml
go run ./examples/demo
go run ./cmd/nthtml -width 800 -o document.png examples/demo/sample.html
go run ./cmd/nthtml -mode typeset -width 800 -o bridged.png typeset/testdata/structured_sections.html
go run ./cmd/nthtml -mode view typeset/testdata/structured_sections.html
```

```go
result, err := document.Render(ctx, strings.NewReader(`
  <style>h1 { color: #2948a0; }</style>
  <h1>Hello, Nimble Terminal</h1><p>A portable document.</p>
`), document.Options{Width: 800})
if err != nil {
    return err
}
// result.Image is an *image.RGBA; result.Boxes contains text and pixel bounds.
viewer := nthtml.New(result)
_ = viewer
```

Import `nimbleterminal.dev/nthtml`, `nimbleterminal.dev/nthtml/document`,
`nimbleterminal.dev/nthtml/latex`, and optionally `nimbleterminal.dev/nthtml/typeset`. Use `latex.Convert` to turn TeX / `amsmath` expressions into canonical `<math>` markup, and `document.Parse` followed by
`Document.Render`, `Document.TTYLayout`, or `typeset.BuildWithSources` to reuse a
parsed document across native raster, terminal-cell TTY, and `nttypeset`-backed
rendering. The `document` package has no Bubble Tea dependency. Its image can be
sent directly to `ntpicture.Picture.SetImage`, encoded as PNG, or composed with
other images, and `nimbleterminal.dev/nthtml/typeset` bridges parsed documents
(or rendered boxes) directly into `nttypeset.Document` with nested section
decorations and source anchor mappings.

The parsed-document bridge preserves per-cell padding, opaque backgrounds, solid
borders and left/center/right alignment on rectangular, top-aligned tables with
separate borders and zero border spacing, using nttypeset v0.3.0+ (`v0.4.0`
pinned). Other table forms retain the reading fallback. This is a bounded styling
subset, not browser table sizing; see [the conformance scope](docs/typeset-subset.md).

## Task runner

A `Taskfile.yml` follows the neighboring Nimble Terminal projects. With Go Task
installed, `task --list` shows the available commands. Tasks disable CGO and
parent Go workspaces by default.

```sh
task                         # build CLI and terminal demo into bin/
task demo                    # platform overview; press t for TTY layout
task invoice                 # also: field-notes, status-report
task demo DEMO=field-notes
task serve                   # build and serve the browser gallery on localhost:8080
task serve PORT=8090
task render INPUT=examples/demo/documents/invoice.html OUTPUT=invoice.png
task previews                # regenerate the checked-in demo PNGs
task check                   # native tests, vet, formatting, module checks
task test -- -count=1
task conformance             # pinned offline WPT reference subset
task mathml                  # pinned offline WPT MathML Core conformance suite
task differential            # optional Chromium differential geometry/screenshot report
task ci                      # native + WASM builds/tests and browser smoke checks
```

Browser smoke tests and WASM tests require Node; `task serve` requires Python 3.
Use `task fmt` and `task go-tidy` to update formatting and module files.

## Demo gallery

Twelve embedded documents run through the same renderer on native Go and in the [live WebAssembly browser gallery](https://nimbleterminal.github.io/nthtml/):

| Demo | What it shows | Live web demo | Side-by-side compare | Terminal command |
| --- | --- | --- | --- | --- |
| Platform overview | Cards, inline emphasis, feature table | [overview](https://nimbleterminal.github.io/nthtml/?demo=overview) | [compare](https://nimbleterminal.github.io/nthtml/?demo=overview&compare=1) | `task demo` (`go run ./examples/demo`) |
| Studio invoice | Nested blocks, itemized table, right-aligned totals | [invoice](https://nimbleterminal.github.io/nthtml/?demo=invoice) | [compare](https://nimbleterminal.github.io/nthtml/?demo=invoice&compare=1) | `task invoice` (`go run ./examples/demo -demo invoice`) |
| Field notes | Editorial typography, pull quote, long-page scrolling | [field-notes](https://nimbleterminal.github.io/nthtml/?demo=field-notes) | [compare](https://nimbleterminal.github.io/nthtml/?demo=field-notes&compare=1) | `task field-notes` (`go run ./examples/demo -demo field-notes`) |
| Delivery status | Dark palette, metric cards, service report | [status-report](https://nimbleterminal.github.io/nthtml/?demo=status-report) | [compare](https://nimbleterminal.github.io/nthtml/?demo=status-report&compare=1) | `task status-report` (`go run ./examples/demo -demo status-report`) |
| Documentation guide | Interactive links, nested lists, inline code and preformatted blocks | [guide](https://nimbleterminal.github.io/nthtml/?demo=guide) | [compare](https://nimbleterminal.github.io/nthtml/?demo=guide&compare=1) | `task demo DEMO=guide` |
| Typography & spacing | Embedded `ntfonts` families, relative/physical length rulers, responsive padding | [typography](https://nimbleterminal.github.io/nthtml/?demo=typography) | [compare](https://nimbleterminal.github.io/nthtml/?demo=typography&compare=1) | `task demo DEMO=typography` |
| SVG & Mermaid | Embedded `<svg>` and `<pre class="mermaid">` diagrams via `ntsvg` | [diagrams](https://nimbleterminal.github.io/nthtml/?demo=diagrams) | [compare](https://nimbleterminal.github.io/nthtml/?demo=diagrams&compare=1) | `task demo DEMO=diagrams` |
| Math & equations | Inline and display W3C MathML Core equations, stretchy fences, matrices, and `cases` | [math](https://nimbleterminal.github.io/nthtml/?demo=math) | [compare](https://nimbleterminal.github.io/nthtml/?demo=math&compare=1) | `task demo DEMO=math` |
| Document navigation | Fragment `#id` links, text search (`/`), selection, and copy (`y`) | [navigation](https://nimbleterminal.github.io/nthtml/?demo=navigation) | [compare](https://nimbleterminal.github.io/nthtml/?demo=navigation&compare=1) | `task demo DEMO=navigation` |
| Reports & merged tables | Compound selectors, `!important`, `colspan`/`rowspan`, `border-collapse` | [reports](https://nimbleterminal.github.io/nthtml/?demo=reports) | [compare](https://nimbleterminal.github.io/nthtml/?demo=reports&compare=1) | `task demo DEMO=reports` |
| Positioned blocks | Relative/absolute positioning, `float` + `clear`, `box-sizing: border-box` | [positioning](https://nimbleterminal.github.io/nthtml/?demo=positioning) | [compare](https://nimbleterminal.github.io/nthtml/?demo=positioning&compare=1) | `task demo DEMO=positioning` |
| Styled conversation | CSS colors and emphasis in Typeset and TTY, search, width/contain fit | [tty-styles](https://nimbleterminal.github.io/nthtml/?demo=tty-styles) | [compare](https://nimbleterminal.github.io/nthtml/?demo=tty-styles&compare=1) | `go run ./examples/tty-styles` |

The browser gallery has a document picker and shareable URLs such as
`https://nimbleterminal.github.io/nthtml/?demo=invoice` (or `http://localhost:8080/?demo=invoice` locally). **Show browser reference** opens a
side-by-side iframe containing the exact embedded HTML sent to the Go renderer.
With the reference closed, the Go view lives in a resizable container on desktop: drag its
lower-right corner, or open **Tools** to set **Container width** or **Fit pane** (and **Find** / `/` to search). Resize events
rerun Go layout at the available pixel width and rewrap TTY tables/text using the
measured monospace cell width. The toolbar shows the current pixels or columns;
zoom still magnifies the resulting layout. Resize updates are debounced.

With the reference open, both views use a fixed 800-pixel document width; the
browser uses its native fonts, styles, and layout rules. The panes scroll independently, and the comparison
stacks vertically on small screens. Close it with the same button or **Close**.
`?demo=invoice&compare=1` opens the reference immediately and keeps it open when
switching demos. The iframe is sandboxed without script or same-origin privileges.
All business names and operational data are fictional. HTML sources live in [examples/demo/documents](examples/demo/documents).

Render a standalone preview without starting a terminal UI:

```sh
go run ./cmd/nthtml -o invoice.png examples/demo/documents/invoice.html
```

Checked-in preview images: [overview](document/testdata/demo.png),
[invoice](examples/demo/previews/invoice.png),
[field notes](examples/demo/previews/field-notes.png),
[status report](examples/demo/previews/status-report.png),
[documentation guide](examples/demo/previews/guide.png),
[typography](examples/demo/previews/typography.png),
[diagrams](examples/demo/previews/diagrams.png),
[math](examples/demo/previews/math.png),
[navigation](examples/demo/previews/navigation.png),
[reports](examples/demo/previews/reports.png),
[positioning](examples/demo/previews/positioning.png).

## Terminal component

The component follows ntpicture's pointer-mutating convention:

- Return `viewer.Init()` from the parent's `Init`.
- Forward all messages through `viewer.Update(msg)` and run returned commands.
- Call `SetSize(columns, rows)` on resize and compose `viewer.View()` into the parent's view. For a nonzero origin, use `SetBounds(x, y, columns, rows)` so mouse coordinates match the composed widget.
- Forward input only while focused; the parent owns focus and quit handling.
- Enable `tea.MouseModeCellMotion` for mouse-wheel scrolling.
- On exit run `tea.Sequence(viewer.Close(), tea.Quit)`; also defer `viewer.Close()` for resource cleanup.

Press **t** to toggle **Typeset** (the styled raster page) and **TTY** (readable
styled text reflowed to terminal cells). The browser gallery has the same toggle
as a button and keyboard shortcut. Its selectable TTY text reflows with the
resizable container; comparison mode uses 80 columns with horizontal scrolling
on narrower screens to preserve table alignment. Each mode retains its own scroll position. Switching back
to Typeset restores the raster zoom and pan. TTY carries CSS colors and emphasis, respects
hidden content, represents images by alt text, formats inline `<math>` as Unicode math and `<math display="block">` on a 2D Unicode box-drawing cell grid (wrapping to single-line math on narrow terminals), and draws Unicode-bordered tables with header
separators, wrapped cells, and left/center/right alignment from CSS. Columns fit
the available terminal width; very narrow layouts switch to stacked records.
Nested tables flatten inside their parent cell; colspan/rowspan remain unsupported.
TTY output is capped at 4 MiB. It strips terminal control characters from document text.

Hosts can call `viewer.SetLayoutMode(nthtml.LayoutTTY)`,
`viewer.ToggleLayout()`, or inspect `viewer.LayoutMode()`. Run returned commands
so Kitty placements are hidden/restored correctly. `viewer.Err()` reports TTY
conversion errors. Lower-level consumers can call `doc.TTY(ctx, columns)` or
`result.TTY(ctx, columns)` without using the widget. Rendered results retain their
immutable parsed document for reflow; manually constructed results have no TTY
content. “Typeset” names the existing nthtml raster layout, not integration with
the separate nttypeset engine.

Arrows / hjkl pan, Page Up / Down scroll, + / − zoom the Typeset view, and
0 / Home reset the active view. Each zoom step increases magnification by about
19%; four steps double it. `task build` produces `bin/nthtml-demo` (run, for
example, `bin/nthtml-demo -demo tty-styles`).
Hosts with their own key handling can set `ModelOptions.DisableKeys`: the component
then ignores key presses and pastes, while mouse, wheel, and exported methods such
as `Pan`, `Zoom`, `NextLink`, `Search`, and `NextMatch` keep working.

### Background rendering

`cmd := model.SetHTML(html)` parses and renders in the returned command, off the
Update goroutine, at the widget's current pixel width, using
`ModelOptions.RenderOptions`. The previous Result stays displayed until the new
one lands. A later `SetHTML`, `SetResult`, or `Close` cancels the render, and a
superseded completion is dropped, so hosts need no context or sequence counter
of their own. `SetHTMLKeepView` preserves the view as `SetResultKeepView` does.
`SetHTMLSource` is the general form and also takes untrusted MathML fragments;
see [Untrusted MathML fragments](#untrusted-mathml-fragments). Because link IDs
number a parse, a kept-view replacement through `SetHTML*` keeps the focused
link only if the link at the same position in the new page has the same
`Href` (it is then focused, whatever its ID), and clears it otherwise.

When a render is installed or fails, the model emits
`nthtml.RenderedMsg{Owner, Err}`; on failure `Err()` is set and the previous
Result stays displayed. In TTY mode the replacement's TTY layout is part of the
render: a page whose TTY layout fails (a resource limit, say) is not installed
and fails the same way. A resize whose TTY layout fails keeps the previous
lines on screen and sets `Err()`. Cancelled and superseded renders emit
nothing. Source focus is cleared when a new page is installed (reapply
`ShowFocusSource` on `RenderedMsg`), while background width reflow re-applies
source focus from the new layout.

While the model holds `SetHTML` content, a change in pixel width (resize, or
the terminal's cell size becoming known) re-renders the parsed document in the
background, independent of `ReflowTypeset`, keeping the view. `SetResult` and
`Close` release the HTML source. Host-painted models reject `SetHTML`.
Kitty support is detected by ntpicture, with half-block glyph fallback.
Zoom crops the raster; it does not reflow or regenerate higher-resolution text.
The example uses a full-screen component; multiple positioned Kitty widgets are
not exposed by this first wrapper.

## Untrusted MathML fragments

A host that shows MathML written by someone else (a proof bundle, a pasted
answer) should not splice it into its own HTML string. A stray `class`, a
`<style>`, or an unclosed tag can then look like host chrome or change the
host's markup, and duplicate element IDs from two bundles collide in `Sources`,
focus and hover. Fragments move that boundary into nthtml: the host passes the
MathML separately, and nthtml checks it, namespaces its IDs and confines it to a
box.

The host writes a placeholder where the formula goes and supplies the MathML in
`document.ParseOptions.Fragments`, keyed by the placeholder's `name`:

```go
page := `<style>.badge { background: #0a0; color: #fff }
  #g1-step2 { background: #ff0 }</style>
<p><span class="badge">verified</span> Goal:
<nthtml-fragment name="goal"></nthtml-fragment></p>`

doc, err := document.ParseWith(ctx, strings.NewReader(page), document.ParseOptions{
    Fragments: map[string]document.MathFragment{
        "goal": {
            MathML:   bundle.Goal, // untrusted: one <math> element
            IDPrefix: "g1-",       // every id in the fragment becomes g1-<id>
            Display:  "",          // "inline" or "block" overrides the source's display
        },
    },
})
var fe *document.FragmentError
if errors.As(err, &fe) {
    // fe.Name is the placeholder; replace that fragment and parse again.
}
result, err := doc.Render(ctx, document.Options{Width: 800})
```

`ParseWith` returns an ordinary `*Document`, so `Render`, `TTYLayout`, `TTY`,
`Sources`, links, search and selection need no other change. `Parse` is
`ParseWith` with no fragments.

### What a fragment can and cannot do

- It cannot bring styling. `class`, `style`, `<style>`, `mathcolor`,
  `mathbackground`, `mathsize`, `href`, `name`, event handlers, `data-*` and
  every other attribute outside the list below are dropped silently, and none of
  them changes which formula is shown. Links (`<a>`), `annotation`,
  `annotation-xml`, `maction`, `mglyph`, `malignmark` and every HTML or SVG
  element are not in the element allowlist. `merror` is allowed but has none of
  its built-in style inside a fragment (no red border, background or terminal
  frame): it renders as a plain `mrow` unless host CSS styles it, by tag or by
  namespaced ID. No other allowed element or attribute brings colour, a border,
  a background or decoration of its own.
- It cannot change how the host document is parsed or styled. Fragment bytes
  never pass through the host tokenizer, so a fragment cannot close a wrapper or
  open a `<style>`.
- Host CSS still applies inside it. Tag, attribute, ID and descendant selectors
  match fragment elements, and inherited properties flow in.
  `Options.HoverSource` with a namespaced ID drives `:hover` inside a fragment.
  The reverse does not hold: a host `:has()` treats a placeholder as a leaf, so
  fragment content never decides whether it matches a host element (the
  placeholder included) and costs it none of its 64 steps. A host colour rule
  that matches only fragment elements paints them but does not count as the
  page having colours of its own, so `Options.Colors` still applies to the page.
- Its IDs are namespaced, and the namespaced ID is the one used everywhere: host
  CSS, `Sources`, `SourceAt`, `AnchorBounds`, `Model.SourceAtCell`,
  `Model.ShowFocusSource`, `Model.NavigateSource` and `Options.HoverSource`.
  `SourceScope.Fragment` names the fragment an element came from (empty for host
  elements).
- It is shown exactly as supplied or not at all. A disallowed element is an
  error, never dropped, because dropping a child of `msub` or `mfrac` would
  change the mathematics.
- It cannot paint, or be hit, outside its placeholder (see Clipping below).
- It cannot put terminal control sequences or text-reordering controls into
  output. In TTY output its text is kept out of the grapheme clusters of host
  text beside it (see Grapheme clusters in the terminal below).

The rules, all enforced by `ParseWith`:

- **Structure.** Optional whitespace and comments, exactly one `<math>` element,
  optional whitespace and comments. Comments, doctypes and processing
  instructions are dropped. Text is entity-decoded and kept only inside the
  allowed elements. Unclosed, mismatched and stray tags are errors.
- **Elements.** `math`, `mrow`, `mi`, `mn`, `mo`, `mtext`, `ms`, `mspace`,
  `mfrac`, `msqrt`, `mroot`, `msub`, `msup`, `msubsup`, `munder`, `mover`,
  `munderover`, `mmultiscripts`, `mprescripts`, `mtable`, `mtr`, `mtd`,
  `mstyle`, `merror`, `mpadded`, `mphantom` and `semantics`. Any other element
  is an error.
- **Attributes.** `id`, `display`, `displaystyle`, `scriptlevel`,
  `mathvariant`, `dir`, `form`, `fence`, `separator`, `stretchy`, `symmetric`,
  `largeop`, `movablelimits`, `lspace`, `rspace`, `minsize`, `maxsize`,
  `accent`, `accentunder`, `linethickness`, `columnspan`, `rowspan`,
  `columnalign`, `width`, `height`, `depth`, `voffset`, `lquote` and `rquote`.
  The allowlist holds layout attributes only: no colour, font size, link, class
  or style.
- **Text and attribute values.** C0 controls other than tab, LF, FF and CR (so
  ESC and BEL), DEL, C1 controls, the bidi embeddings and overrides
  U+202A-U+202E, the bidi isolates U+2066-U+2069, and invalid UTF-8 are errors.
  The invisible operators U+2061-U+2064 and the directional marks U+200E, U+200F
  and U+061C are ordinary content, and `dir` is allowed, so a fragment can order
  its own text but not text outside itself. No text is refused for how it would
  combine with text beside it: a combining mark first in a token, as in
  `<mo>&#x302;</mo>` or LaTeX converters' accents, is valid.
- **IDs.** A local `id` must match `[A-Za-z0-9_.:-]{1,256}` and becomes
  `IDPrefix + id`; any other value is an error, because dropping it would make
  the host's highlight and hover on that sub-expression fail with no signal.
- **Prefixes.** `IDPrefix` matches `[A-Za-z][A-Za-z0-9_-]{0,63}`. No prefix may
  be a prefix of another fragment's prefix (`g1` and `g10` conflict; `g1-` and
  `g10-` do not), and no host anchor name may start with any fragment prefix.
  Host anchor names are element `id`s, `<a name>`, and the `nthtml-control-N`
  names that built-in form controls get, so avoid a prefix that is a prefix of
  `nthtml-control-`. Prefixes are checked for every map entry, used or not.
  The `N` counts host nodes only, so changing a formula never renumbers a
  host control.
- **Display.** `MathFragment.Display` is `""`, `"inline"` or `"block"`; any
  other value is an error.
- **Limits.** Fragment bytes, nodes and depth count against the same `Limits` as
  the host document.

Every failure above, plus a placeholder with no `name`, with no map entry, used
by a second placeholder, or inside a text-flattening container (see The
placeholder below), is a `*document.FragmentError`.
`errors.Is(err, document.ErrFragment)` is true, and `Name` is the placeholder
(empty when the placeholder has no name). A limit exceeded inside a fragment
also satisfies `errors.Is(err, document.ErrLimit)`; a limit exceeded in the host
part stays a plain `ErrLimit`. Messages quote untrusted bytes, so they are safe
to print. A map entry with no placeholder is ignored, so a host can keep one map
and show panes conditionally.

### The placeholder

`<nthtml-fragment name="NAME">` is a void element: it takes no children from the
host document, and a stray `</nthtml-fragment>` is ignored. It is recognised
only when `ParseOptions.Fragments` is non-nil, and only in HTML content: not
under any MathML ancestor and not inside SVG. With plain `Parse`, or a nil map,
it is an ordinary unknown element. Its own attributes (`id`, `class`, `style`)
come from the host document, and the host can style it by tag, `[name]`, `id` or
class.

The placeholder always generates a box. It defaults to `display: inline-block`
for inline math and `block` for `display="block"` math. A host `display` that
would not generate a box (`inline`, `contents`, and similar) is treated as
`inline-block`; `display: none` hides it. Host `::before` and `::after` content
on the placeholder is host content inside its box and does not change these
defaults or its sizing.

A placeholder is refused, with a `FragmentError` naming its fragment, when an
ancestor flattens its descendants' text into text nthtml draws itself: a Mermaid
source (`pre.mermaid`, `div.mermaid`, or a `pre` holding
`code.language-mermaid`), whose text becomes the diagram, or a `select`,
`option` or `optgroup`, whose text becomes the control's label. That text would
be drawn as host chrome, outside any placeholder box. nthtml's own text
extraction also never reads into a placeholder, so no consumer can carry a
fragment's text into host-drawn text. That includes link labels: `Link.Text`
in `Document.Links`, `Result.Links` and `TTYResult.Links` leaves placeholder
content out, and a host link whose only content is a formula is labelled with
its `Href`, as an empty link is.

### Clipping, padding and sizing

Everything a fragment paints, and everything in it that can be hit, is clipped
to the padding box of its placeholder. The clip is unconditional: a host
`overflow: visible` does not disable it. It applies to painting and to hit
testing through the document and viewer APIs (`SourceAt`, `AnchorBounds`,
`Fragment`, text-index hits, search and selection regions, `Model.SourceAtCell`
and focus), so `mpadded` or `mspace` with negative sizes cannot slide ink or hit
regions over host chrome. The viewer's focus ring on a fragment element
(`Model.FocusSource`, `ShowFocusSource`) is drawn just inside the element's
clipped bounds, not a pixel outside them as for host elements, so it paints
nothing outside the placeholder either, in raster, Kitty and host-painted
output. Whether an element is a fragment's is read from the rendered result
the bounds come from (`Box.Fragment`), so host CSS that hides the element at
the width the page was parsed at but shows it at the render width does not
turn its ring outward. Fragment text owns only its own offsets in a
`TextIndex`: `TextIndex.SourceAt`, and so `Model.SelectedSourceID` and
`Model.ActiveSourceID`, never report a fragment ID for host text beside it,
even host text with no ID of its own.

`Result.Boxes` still reports each box's raw `Bounds` together with the `Clip` it
is confined to. A host that hit-tests `Result.Boxes` itself must intersect
`Bounds` with `Clip`. `Box.Fragment` names the fragment whose content a box
shows, taken from the node the box comes from whatever host CSS makes of the
formula's layout (math, or inline, block, flex, grid or table boxes); it is
empty for host boxes, the placeholder's own box and host `::before` and
`::after` content on it included. What host CSS generates for an element
inside a fragment (`::before` and `::after` content, anonymous flex and
grid boxes) counts as the fragment's, and so does any box whose
`SourceID` is a fragment element's id: the mark errs toward the fragment,
never the reverse.

The clip box is the placeholder's, not the formula's, so its padding is the room
for glyph overhang. `document.FragmentDefaultPadding` is `"0.2em"`, applied by
nthtml's built-in stylesheet. It is the smallest multiple of 0.05em that, after
em lengths are truncated to whole pixels, covers the ink overhang of the
embedded math font at every font size measured (6px to 24px, then 28, 32, 40,
48, 56, 64, 72 and 96px): a formula of italic, bold-italic, script, bold-script
or fraktur letters, Greek letters, large operators with limits and scripts, or
radicals paints the same pixels as the same MathML written directly in the host
document, when the host sets no CSS on the placeholder. It does not cover
accents or over-scripts above slanted letters (a tilde over an italic *f*, for
example); those need more, about `0.5em`. Host CSS overrides the padding, to
zero included. A host that draws decoration inside a fragment (a highlight with
padding and a border on an edge sub-expression) must add matching padding on the
placeholder, or the decoration is clipped.

By default the placeholder sizes to the formula, not to the line, so a formula
wider than the pane overflows and can be panned to, as inline math does. A
fragment controls the size of its own content, though (a huge `mpadded` height).
To bound it, set `max-width` and `max-height` (or `width` and `height`) on the
placeholder. Content beyond them is clipped, and host content after it keeps its
place:

```css
nthtml-fragment { max-width: 100%; max-height: 6em }
```

### TTY

In TTY output the placeholder adds no cells: its padding, border, margin,
`display`, `width` and `height` are ignored and never become blank columns or
rows. The formula is laid out as if written at that position, and inline
fragment text wraps with the surrounding line as TTY math does. Inherited host
CSS set on the placeholder (colour, font weight) still reaches the formula.
Fragment text cannot forge the in-band link and anchor sequences that TTY output
carries, because control characters are rejected when the fragment is parsed.

Hit testing and focus in the terminal are by cell for fragment elements, not by
line as for host elements. `TTYResult.SourceAt` and `Model.SourceAtCell` return
a fragment ID only on the cells of that element's own text, wherever it sits on
the line, and host text on the same line resolves to host elements.
`TTYResult.AnchorBounds` of a fragment ID bounds those cells,
`TTYResult.AnchorRanges` returns their byte ranges in `Text`, and TTY focus
(`Model.FocusSource`, `ShowFocusSource`) highlights only them. A fragment
element that owns no cell (no text, an `mspace`, or only an invisible
operator) has no position in the terminal: `AnchorBounds` and `Fragment` do
not find it, `Anchors` and `AnchorRects` leave it out, and in TTY mode
`NavigateSource`, `NavigateFragment`, `FocusSource` and `ShowFocusSource`
return false and move nothing. (In pixel layout such an element is placed
only inside its placeholder's clip, so its one-pixel `AnchorBounds` never
reaches a host pixel.) In TTY mode, whether an element can take source focus,
what is highlighted and where the view scrolls come from the TTY layout
alone, and in Typeset mode from the pixel layout alone: a formula whose
placeholder host CSS shrinks to nothing in pixels still takes focus on its
own cells in the terminal. Switching layout mode, a resize and a reflow
(Typeset reflow, the TTY layout, a background reflow of `SetHTMLSource`
content) apply source focus again from the new layout, so the ring or
highlight moves with the element, and drop it when the new layout no longer
places the element. That holds in a
table too, where a line is made of every cell's line side by side: a fragment
element that wraps inside its cell owns no cell of another column and none of
the rules between them. `TTYResult.AnchorRects` keeps its meaning, the
full-width rows an anchor's text spans, for every anchor. In a multi-row
display formula (a fraction, say) the cells between a multi-row element's first
and last row are attributed by the order TTY math writes them, so a
neighbouring operator on a middle row can resolve to that element: always an ID
of the same fragment, never a host cell.

A table too narrow for its columns is shown as stacked records, each data cell
labelled with its column's header. A fragment in a header is shown once, in
the header, and the labels carry only the header's host text.

#### Grapheme clusters in the terminal

A terminal draws a grapheme cluster (a letter and its combining marks, an
emoji sequence, a flag) in one cell or pair of cells, and a character with no
cell on the cell before it. TTY output is built on a model of that: grapheme
clusters are those of UAX #29 segmentation for Unicode 17
([`github.com/clipperhouse/uax29`](https://github.com/clipperhouse/uax29)),
and a cluster's cells are its width by `ansi.StringWidth` (displaywidth,
which takes a cluster's width from its first character). In that model, a
fragment's text never forms one grapheme cluster with text outside the
fragment (host text or another fragment's) on a final TTY line, whether the
join would come from the fragment's characters or from where a line breaks;
no fragment cluster begins with a character that joins the one before it; and
the cells hit testing gives a fragment element are those of its own clusters
and the separators beside them (below). So `verified` followed by a fragment
starting with U+0338 COMBINING LONG SOLIDUS OVERLAY does not strike through
the host's `d`.

Joins are decided with that segmentation on the text as written, at every
place fragment text meets other text, the start and end of a line counting as
a space (an indent, a list marker or cell padding can be put there), and on
every cluster of fragment text:

- Where fragment text and its neighbour would join, where the fragment's
  first character (past any invisible operators, below) occupies no cell, and
  before any cluster of fragment text
  that begins with a character that joins the one before it, the fragment
  gets a separator: a space cell of its own, which a mark after it is drawn
  on. It is an ordinary space in `Text`, `TTY()` and `ANSI()` and resolves
  like the fragment text beside it (to that text's element when it has an
  `id`). It is counted when the line is wrapped, and a wrap keeps it with the
  cluster it guards only where the two fit on the line together: where they
  do not (a separator beside a two-cell character in a two-cell column) the
  line break itself separates the cluster from its neighbour and the
  separator is dropped. So a separator never makes a line wider than its
  width.
- A fragment's last character that joins whatever follows it, a space
  included (a prepended mark such as U+0D4E or U+113D1), is shown as U+FFFD.
- Fragment text drops every control, a character UAX #29 puts in a cluster of
  its own whatever follows it, whatever its width: format characters such as
  U+200E, U+200F, U+061C and U+00AD, and unassigned default-ignorables such as
  U+2065, U+FFF0-U+FFF8 and U+E0000-U+E0FFF. The exception is the invisible
  operators U+2061-U+2064, ordinary content as in host MathML: fragment text
  keeps them in `Text` and in copied and searched text, as the fragment's (in
  its `AnchorRanges` and for `TextIndex.SourceAt`), in no cell, and they
  take no separator of their own: `Host ` and a fragment `&#x2062;b` show as
  host MathML does. A line starts with one only where it is the first
  character of the fragment, never with one directly before a mark: a
  cluster after one that would join the character before it gets a
  separator, as above, so `&#x2062;&#x338;` cannot put its mark on a host
  cell. The line and paragraph separators U+2028 and U+2029
  become a space, so the words on either side stay apart. Zero-width
  characters that join the character after them (prepended concatenation marks
  such as U+0600) are shown as U+FFFD. Combining marks, joiners, variation
  selectors and tag characters are kept.
- Host text that would join a separator gets a space of its own instead,
  outside the fragment: a combining mark right after the placeholder, or a
  prepended mark right before it.
- A display formula whose line starts with a combining character takes the
  separator in that line's indent; with no indent the formula is indented one
  column, and it is laid out linearly when it fills the line or a line would
  need a separator inside it.

A formula whose first and last characters join nothing beside them, and whose
text has none of the characters above, gets no separator. Wrapping never
breaks a line inside a grapheme cluster, for host and fragment text alike,
even where a style change sits between a character and the mark after it, and
TTY layout measures each line, for wrapping, table cells and hit testing, by
whole clusters. A wrapped line is never wider than its width (a paragraph's, a
list item's or a table cell's) unless it is one cluster wider than that width,
or what CSS keeps whole: a word under `overflow-wrap: normal`, a line under
`white-space: nowrap` or `pre` (a 20-cell word stays one line at 12 columns,
for fragment and host text alike; under `overflow-wrap: normal` a word ends
only at a space, so `aaaa-bbbb-cccc` stays one 14-cell line at 5 columns).
Wrapping writes no empty line, and otherwise breaks a word longer than the
line, hyphens included, between its clusters. So
fragment text such as `a-b-c` in a narrow table cell stays inside its column
and never moves the divider or the next column. The markers TTY layout uses
internally to track fragment text do not count against the 4 MiB output limit;
they have a bound of their own, 4 MiB of markers, which a very long fragment
in a very narrow column can reach (it carries a pair of markers, about 10
bytes, on each of its lines). Past that bound TTY layout fails with a limit
error, a `FragmentError` naming the fragment when one is being laid out. A
page without fragments carries no such markers and is bounded by the output
limit alone, as before.

Other terminals measure differently, and one accommodation is made for that:
a cluster of fragment text that begins with a Hangul vowel or final jamo
(U+1160-U+11FF, U+D7B0-U+D7FF), which the model gives a cell but the wcwidth
tables of glibc, xterm and VTE give none, also gets a separator, so such
terminals draw it on a cell of the fragment. Beyond that, a terminal that
measures characters one at a time (wcwidth) rather than by cluster can draw
some clusters at another width than the model, such as a letter with a
spacing mark (U+0903), an emoji ZWJ sequence, a lone regional indicator, an
emoji modifier on a separator, or host text that starts with a prepended
mark (which the model measures as no cells), and then shows the rest of that
line shifted from the cells hit testing uses. A terminal whose Unicode tables
are older than Unicode 17 can join or split characters differently.

Host text in a block, or a line of one, that has no cells at all (a
paragraph holding only a combining or prepended mark, say) is dropped from
TTY output, as an empty block is; its anchors keep their place. (TTY layout
used to put it at the end of the line before it, or the start of the line
after it, where a host mark could join a fragment's last or first
character.) A fragment's text there is kept on a line of its own: a mark
gets its separator, and invisible operators stay in `Text`, owned by the
fragment, with no cell, never on a neighbouring block's line.

### Viewer

```go
cmd := model.SetHTMLSource(nthtml.HTMLSource{
    HTML:      page,
    Fragments: map[string]document.MathFragment{"goal": {MathML: goal, IDPrefix: "g1-"}},
    KeepView:  true,
})
```

`SetHTML(html)` and `SetHTMLKeepView(html)` are shorthands for `SetHTMLSource`.
The map is copied at the call, so the host may change it afterwards; a nil or
empty map leaves placeholders inert, as `SetHTML` does. Background reflow on a
width change reuses the parsed document, so fragments are not parsed again. A
rejected fragment arrives like any render failure: `RenderedMsg.Err` and
`Err()` hold a `*document.FragmentError`, and the previous result stays
displayed. The same holds in TTY mode for a fragment whose TTY layout fails.

### For hosts

- Delete your own ID prefixing and `display` rewriting; `IDPrefix` and
  `MathFragment.Display` replace them.
- nthtml's allowlist is the outer bound. Have your own bundle validator accept a
  subset of it, including the text and `id` rules, so a bad bundle is rejected
  when it is opened and not when it renders.
- Pad the placeholder to match decoration you draw inside a fragment, and bound
  it with `max-width` and `max-height`.
- When you skip re-rendering unchanged content, compare the fragment map as
  well as the HTML.

### Limits of this feature

- A fragment can still say anything in text: it can contain the characters
  "verified". It just cannot look like host chrome.
- A hostile fragment can make a render fail on `Limits`; handle that error as
  you handle any other. Math layout of fragment content has its own budget per
  render: past `max(500000, Limits.Nodes*50)` element stylings (realistic
  formulas take about 8 per element) `Render` fails with a `FragmentError`
  naming the fragment and wrapping `ErrLimit`. Nesting no longer costs time
  cubic in its depth, nor a long row of operators, or a script, fraction or
  `semantics` element with thousands of children, time quadratic in its length
  (for host MathML too): a 1 KB fragment nested 58 deep lays out in about
  20 ms. The budget bounds what remains, pathological input such as thousands
  of elements in chains nested 60 deep.
- TTY math layout has fixed limits of its own: nesting about 30 levels of
  `mrow` deep (a level costs more than one step of its depth limit of 64),
  8,192 elements per formula, and tables of 64 rows and 32 columns in a display
  formula. Host MathML past them loses the excess silently, as before; a
  fragment is never shown in part. `TTYLayout` and `TTY` fail with a
  `FragmentError` naming it and wrapping `ErrLimit`, and in TTY mode the viewer
  keeps the previous page and reports the error.
- TTY layout's other limits (the 4 MiB output limit and its list, table and
  math counterparts, the 4 MiB bound on internal markers, and the 100,000
  style, link and fragment spans of `TTYLayout`) are blamed by what the page
  does without its fragments: when a document with fragments trips one, TTY
  layout lays the page out once more with every placeholder as the
  one-letter formula `x`, and if that trips a limit too the error is a plain
  `ErrLimit`; otherwise it is a `FragmentError` wrapping `ErrLimit` that
  names the fragment with the most text of its own in what the limit counted
  (its escape sequences, markers and separators left out; the first in
  document order of equals), or the fragment with the most text in the
  document when that limit counted none of a fragment's text. So a page with
  fragments that fails a TTY limit costs one extra layout, on the error path
  only; a page without fragments is never laid out again.
- Fragments are not wrapped in pixel layout (inline math is one unbreakable
  box), so bound wide ones with `max-width`.
- Only MathML is accepted: no general HTML or SVG fragments, no per-fragment
  styles, and no lenient mode that drops disallowed elements.
- Fragments are available through `document.ParseWith` and
  `Model.SetHTMLSource` only, not through `document.Render`, the `typeset`
  builders, `latex.ConvertHTML`, `cmd/nthtml` or the browser demo.
- Typeset extraction carries none of the clipping, hit-testing or focus
  protections. `Document.ExtractTypeset` and `Document.Blocks` on a `ParseWith`
  document treat fragment math like host-written MathML, already sanitized and
  with namespaced IDs: a display formula becomes its own block, which may carry
  the fragment's IDs, and inline fragment text joins the text of the
  surrounding host block. Every span of a formula's text says so:
  `Span.Fragment` names the fragment (empty for host text), and host and
  fragment text are never merged into one span, so a host block's
  `SourceID` (a heading's `id`, say) never vouches for text that is not the
  host's. The one exception errs the other way: host `::before` and `::after`
  content on an element inside a fragment joins that element's span and is
  marked as the fragment's. A consumer that builds a label from a host block (an outline or
  table of contents entry, say) should use the spans whose `Fragment` is
  empty. The `typeset` package's `nttypeset` output cannot carry the mark:
  `nttypeset.Span` (an external module) has no such field, so `Build` and
  `BuildWithSources` keep the spans apart but not their provenance.
  `typeset.RenderResult` does keep it in the `document.Result` it returns:
  a block with formula text yields one text box per owner, the fragment's
  marked with `Box.Fragment` and without a `SourceID`, all on the block's
  rectangle because the bridge does not know where in the block each run was
  drawn. A
  fragment ID never becomes the `SourceID` of a host block (a heading,
  paragraph, list item or table cell) or of a section on one,
  nor attaches to the next host block when a formula is empty.
  `typeset.FromResult` and `typeset.FromBoxes`, which group painted text boxes
  into blocks, never take a block's `SourceID` from a fragment element: a box
  of fragment content (`Box.Fragment`) offers the host id in scope at its
  placeholder instead, as host text there would, so `<p id="pp">PH</p>` is
  still a block named `pp`. `<pre>` code blocks leave fragment text and IDs
  out.
- The result does not report that a host `max-width` or `max-height` cut a
  formula.

## Links, lists, and code

Use `<a href="https://example.com">label</a>` for hyperlinks. Typeset links are
colored and underlined. `Result.Links` exposes safe destinations, stable IDs,
element anchor names (`Link.Anchor`, from `id` or `name`), and
pixel rectangles; `Result.LinkAt(image.Point)` performs hit testing. Wrapped links
can have several rectangles. `Document.Links(ctx)` returns visible link metadata
without rasterizing.

In the component, **Tab / Shift-Tab** select the next/previous link and scroll it
into view. **Left-click** activates links in Typeset and TTY modes; **Enter**
activates the keyboard selection. External/relative destinations emit `nthtml.LinkMsg{Owner, Link}`; local `#fragment` links scroll inside the widget. The component never opens
URLs itself. Handle that message in the parent to choose an opener or custom
navigation. The terminal demo opens absolute HTTP(S)/mailto destinations using
`open` on macOS or `xdg-open` on Linux; other targets report the URL. Mouse hit testing accounts for the widget origin, TTY scroll offset, raster
zoom/pan, and Kitty/glyph letterboxing. Use `Model.LinkAtCell(image.Point)` for
screen-cell link hit testing and `Model.CellToDocument(image.Point)` for mapping
a screen cell to its document-pixel rectangle in Typeset mode.
`Model.DocumentViewport()` returns `(image.Rectangle, bool)` for the visible
Typeset document-pixel bounds, excluding letterboxing. Its `Min` is the actual
displayed scroll origin (including Kitty's cell-row snapping), and its `Size()`
is the visible extent. It accounts for band offsets, zoom, and raster scaling,
rounding fractional pixel edges outward once for the whole viewport. It returns
false in TTY mode or when no document pixels are visible. Both accessors report
current target geometry, which may still be pending presentation; querying them
does not change scroll or selection. Use this accessor rather than
`Picture.Crop()`, which describes the uploaded picture's transport geometry.
A press/release must stay on the same link and cell;
dragging cancels activation. Clicks are ignored while a replacement raster is
pending so they cannot activate a target from an undisplayed layout.

Hosts that manage focus across links and form controls can call
`cmd, ok := model.FocusSource(id)` and run the returned command. It scrolls to
the element only when it is not fully visible and draws the same ring as link focus, including the full text
extent of inline elements. TTY mode uses reverse video on mapped source text;
elements without TTY text have no visible highlight. `FocusSource("")` clears
focus, and unknown IDs return false without changing the view. Source focus
and link focus replace each other; source focus does not enable `ActivateLink`.
After either `SetResult` or `SetResultKeepView`, use `ShowFocusSource(id)` to
reapply the highlight without changing scroll, selection, or search. It has
the same return values and clearing behavior as `FocusSource`.

`Document.TTYLayout(ctx, columns)` (also available on `Result`) returns plain
`Text`, cell-based `Links`, UTF-8 byte-offset `Spans`, and CSS `Styles`. Use `.ANSI()`
to emit truecolor SGR and OSC 8 hyperlinks; the widget does this automatically.
Every line closes styling and links, so scrolling cannot leak terminal state. Unsupported
terminals still show readable text. `TTY()` remains escape-free. ANSI generation
falls back to plain text if escape expansion would exceed its 4 MiB budget.

See [TTY styling](docs/tty-styling.md) for supported CSS, color profiles, and
highlight composition. Run `go run ./examples/tty-styles` to compare styled TTY
and Typeset side by side using the same HTML/CSS.

The browser demo uses real, keyboard-focusable anchors over the canvas hit
regions and around TTY spans. External links open a new tab; local fragment links
scroll within the document. The
links are rebuilt when the document reflows; source HTML is never inserted into
the main page.

Only HTTP(S), mailto, and relative references are exposed as links. Controls,
backslashes, embedded whitespace, URLs longer than 2,048 bytes, and schemes such
as `javascript:`, `data:`, and `file:` are rejected; their visible text still
renders. Relative references are retained for the host: use
`document.ResolveURL(base, href)` before external activation. The browser demo
resolves them against its own page URL. Local fragments target visible IDs and named anchors; no resources are fetched
while laying out links.

`ul` / `ol` / `li` produce bullets or decimal numbering with hanging indentation,
including nested lists. Ordered lists honor `start` and item `value`. Reversed
lists, alternate numbering styles, and CSS list markers remain unsupported.

`code` selects bundled Go monospace regular/bold faces. `pre` preserves spaces,
indentation and blank lines, expands tabs to four-column stops, and soft-wraps
long lines to fit the document. Typeset code blocks have a shaded background;
TTY is already monospace and retains the whitespace without decoration. A single
initial newline in `pre` is stripped. There is no syntax highlighting or
full CSS line-breaking implementation. Supported whitespace modes are listed below.

## Support matrix

This describes the current implementation, not a roadmap. **Partial** means the
specific subset below works; it does not imply browser-compatible behavior.
**Not supported** means callers should not depend on that feature.

### HTML and CSS

| Feature | Status | What works / current boundary |
| --- | --- | --- |
| HTML parsing | Partial | Documents and fragments, entities, explicit start/end tags, and tolerant handling of unmatched tags. Bounded token-stack parser; no browser tree repair or implied paragraph/table closures. |
| Block and inline flow | Partial | Blocks, paragraphs, `blockquote`, `hr`, `dl`/`dt`/`dd`, inline text spans, inline images (with `vertical-align: baseline \| bottom \| middle`), `display: inline-block` (with shrink-to-fit auto width and baseline alignment), constrained 1D flexbox (`display: flex` / `inline-flex`, `flex-direction`, `flex-wrap`, `gap` / `row-gap` / `column-gap`, `justify-content`, `align-items`, `flex-grow` / `flex-shrink` / `flex-basis`), constrained 2D grid (`display: grid` / `inline-grid`, `grid-template-columns` with fixed/percentage/`calc()` tracks, `fr`, `minmax()`, `repeat()`, content-sized `auto` / `min-content` / `max-content` / `fit-content()` tracks measured from their items, `grid-column` / `grid-column-start` / `grid-column-end`, `gap` / `grid-gap`), `overflow: hidden` / `clip`, `text-overflow: ellipsis`, `visibility: visible \| hidden \| collapse`, `opacity`, and `br`. `display: block`, `inline`, `inline-block`, `flex`, `inline-flex`, `grid`, `inline-grid`, and `none`. Constrained relative/absolute positioning with signed `top` / `right` / `bottom` / `left` (and `inset` shorthand) offsets and integer `z-index` stacking. Left/right block floats with percentage or shrink-to-fit width, basic inline text exclusions, and `clear: left/right/both`. Fixed boxes use root-positioned document snapshots; they do not remain pinned during scrolling. No sticky positioning. |
| Headings and emphasis | Partial | Built-in styles for `h1`–`h6`, bold `b` / `strong` / `th` / `dt`, `small` (~85% font size), `sub` / `sup` (~80% font size with baseline offset), `mark` (highlight background), `u` (underline), `s` / `del` (strikethrough), `em` / `i` (italic), and `code` (monospace). |
| Whitespace and line breaks | Partial | `white-space: normal`, `nowrap`, `pre`, `pre-wrap`, `pre-line`, and constrained `break-spaces`; `overflow-wrap: normal`, `break-word`, `anywhere` (`word-wrap` alias); `text-overflow: ellipsis` on nowrap clipped lines. Zero-width spaces (`U+200B`) provide break opportunities without rendering `.notdef` glyphs. Tabs expand to four cells. Defaults retain emergency long-word wrapping and soft-wrapped `pre` for documents; explicit `nowrap` / `pre` disable wrapping. No full Unicode line-breaking or hyphenation. |
| Lists | Partial | Bullets (`disc`, `circle`, `square`), decimal/leading-zero, alphabetic (`lower-alpha`, `upper-alpha`), and Roman (`lower-roman`, `upper-roman`) numbering, `list-style-type` / `list-style` (`none` supported), nested/hanging indentation, `ol start`, `ol reversed`, `type="1\|a\|A\|i\|I"`, and `li value`. No `list-style-image` or CSS counters. |
| Stylesheet sources | Partial | Embedded `<style>` and inline `style` attributes. CSS custom properties (`--name: value`, inherited down the DOM tree) and `var(--name[, fallback])` substitution across properties. CSS Nesting (`&`, relative and bare nested selectors, nested `@media`/`@supports`; expanded per parent selector within the media depth bound). `light-dark(a, b)` resolved from `Options.ColorScheme` or an ancestor's single-valued `color-scheme`. CSS `fill` and `stroke` (colours, `none`, `currentColor`; inherited) are applied to an inline SVG's root ahead of its presentation attributes. SVG images may start with the XML declaration and a plain DOCTYPE (both dropped); an internal DTD subset or any other processing instruction is refused. `-webkit-line-clamp: N` on a `-webkit-box` block is approximated as N lines of maximum height with hidden overflow (no ellipsis). A positioned element translated by 100% or more along an axis (`transform: translate(100%)`, an off-canvas drawer) is not painted; other transforms are ignored. `@media` blocks (nested up to depth 8, prelude up to 1,024 bytes) are evaluated against the render width in CSS px (`columns * 10` px in TTY mode) and `Options.ColorScheme` (`"light"` or `"dark"`, default `"light"`) for `screen`/`all`, `not`, `only`, `and`, comma-separated OR lists, `width`/`min-width`/`max-width`, width range comparisons (`<`, `<=`, `=`, `>=`, `>` with `width` on either side, or same-direction chained bounds, with `calc()`/`min()`/`max()` values nested at most three parentheses deep), and `prefers-color-scheme: light \| dark`; all rules inside `@media` count toward `Limits.Rules` at parse time. Statement at-rules (`@import`, `@charset`, `@namespace`) are skipped up to `;`; `@supports` evaluates bounded declaration, selector, and boolean conditions against renderer capabilities, including nested style rules. Other block at-rules (`@font-face`, `@keyframes`, `@page`, and unknown block at-rules) are skipped with brace matching. No external stylesheet fetching. |
| Selectors and cascade | Partial | Tag, `.class`, `#id`, `*`, attribute selectors (`[attr]`, `=`, `~=`, `\|=`, `^=`, `$=`, `*=` with `i`/`s` flags), structural pseudo-classes (`:root`, `:host`, `:scope`, `:first-child`, `:last-child`, `:only-child`, `:empty`, `:first-of-type`, `:last-of-type`, `:only-of-type`, `:nth-child`, `:nth-last-child`, `:nth-of-type`, `:nth-last-of-type`, `:link`, `:any-link`, `:lang(...)`), functional selector-list pseudo-classes (`:is(...)`, `:where(...)` with zero specificity, `:not(...)` with selector lists, `:has(...)` with relative child/descendant/sibling selectors), static form-state pseudo-classes (`:checked`, `:disabled`, `:enabled`, `:required`, `:optional`, `:read-only`, `:read-write`, `:indeterminate`, `:placeholder-shown`), dynamic/interactive pseudo-classes (`:visited`, `:active`, `:focus`, `:focus-visible`, `:focus-within`, `:target`, which parse in selector lists and never match), pseudo-elements (`::before`, `::after` with bounded `content` strings, `:first-line` scoped to the first formatted line; `::placeholder`, `::marker`, `::selection`, `::backdrop`, and `::-webkit-*`/`::-moz-*` parse without error and are ignored), compounds such as `table.invoice.active`, descendant, child (`>`), adjacent sibling (`+`), and general sibling (`~`) combinators, and comma-separated lists. Specificity, source order, inline styles, author `!important` precedence, HTML presentational hints below author rules, and CSS-wide keywords (`inherit`, `initial`, `unset`), including supported shorthand expansion. ASCII identifiers; selectors capped at 1,024 bytes / 64 terms. Escaped selector identifiers and bounded cascade layers are supported; no full shorthand grammar. |
| HTML presentational attributes | Partial | Mapped as author-level presentational hints (§15.3) with lower precedence than any author CSS rule (including specificity `0,0,0`): `bgcolor` on `body`, `table`, `thead`, `tbody`, `tfoot`, `tr`, `td`, `th` (including legacy 3/6-hex without `#`); `align` on `div`, `p`, `h1`–`h6`, `td`, `th`, `tr`, `thead`, `tbody`, `tfoot`, `caption` (`text-align`) and `table` (horizontal auto margins); `valign` on `td`, `th`, `tr`, `thead`, `tbody`, `tfoot` (`vertical-align`); `cellpadding` and `cellspacing` on `table`; `width`/`height` on `table`, `td`, `th`, `tr` (`px` or `%`); `border="N"` (`N > 0`) on `table` (1px solid border on table and cells); `<center>` (centers inline text and block/table children via auto margins); `<font color/size/face>`; and `<body text/link>`. |
| Box spacing and sizing | Partial | One-to-four-value `margin` / `padding`, per-side and logical (`margin-block`, `margin-inline`, `padding-block`, `padding-inline`, and `-start`/`-end`) overrides, `width`, `min-width`, `max-width` (and the logical `inline-size`, `block-size`, `min-/max-inline-size`, `min-/max-block-size`, `border-block-*`, `border-inline-*`, `inset-block-*`, `inset-inline-*` mapped for horizontal-tb left-to-right writing), ordinary-block `height` / `min-height` / `max-height`, and `aspect-ratio` (`<number>` or `<w> / <h>`), with visible or `hidden`/`clip` overflow; table heights remain minimums. Inline elements support horizontal `margin` / `padding` / `border`, full four-side inline borders across line wraps, and `background-color`. `box-sizing` applies to these constraints. Nonnegative `px`, `%`, `em`, `rem`, `vw`, `vh`, `vmin`, `vmax` (against `Options.Width` and `Options.ViewportHeight`), `in`, `cm`, `mm`, `q`, `pt`, and `pc` (signed up to ±256px for `margin`), plus `calc()`, `clamp()`, `min()`, and `max()` math functions combining lengths and percentages; unitless lengths still mean pixels. Horizontal auto margins center or align constrained boxes. Percentage heights require a definite parent height. Available width constrains boxes; spacing is capped at 256px per side. Min wins over max, subject to the containing-width/resource caps. Adjoining vertical margins (positive and negative) collapse between block siblings, through empty blocks, and across eligible parent/child edges (`maxPositive + minNegative`). Borders, padding, inline lines, height constraints, root boxes, flex/grid containers, and table cells keep their layout boundaries. List interiors retain marker-specific spacing. Clearance and floats bound parent/child margin collapse. No `ex` / `ch`. |
| Borders and backgrounds | Partial | Uniform or per-side (`border-top`, `border-right`, `border-bottom`, `border-left`) borders with `solid`, `dashed`, `dotted`, `hidden`, and `none` styles; 1–4 value `border-width`, `border-style`, and `border-color` shorthands and per-side longhands; `thin` / `medium` / `thick` widths, capped at 256px per side. Solid `background` / `background-color` (including alpha) on blocks and inline spans; `background-image` (`url(...)` via `Options.BackgroundImages` / `Options.Images` allowlists or `data:image/` URLs, `linear-gradient(...)`, `repeating-linear-gradient(...)`, `radial-gradient(...)`, `repeating-radial-gradient(...)`), `background-size` (`auto`, `cover`, `contain`, or explicit `<length-percentage>{1,2}`), `background-position` (keywords, lengths, percentages), and `background-repeat` (`repeat`, `repeat-x`, `repeat-y`, `no-repeat`) on blocks and table cells/rows. No border radius or shadows. |
| Typography | Partial | Go defaults plus seven embedded ntfonts families; `font-family` fallback lists and generic serif/sans-serif/monospace; regular, bold, italic, and bold italic faces. `font-size` in supported length units, percent, or CSS size keywords (`xx-small`–`xxx-large`, `smaller`, `larger`); numeric or relative (`bolder`, `lighter`) `font-weight` maps to regular/bold; `font-style`; `font-variant: normal \| small-caps`; supported length units, percentages, or unitless-multiplier `line-height`; underline/line-through via `text-decoration` or `text-decoration-line`; left/center/right/justify/start/end `text-align`; `text-indent`; `text-transform: none \| uppercase \| lowercase \| capitalize`. `font` shorthand supports optional style/variant/weight, required size/family, and optional `/line-height`; explicit line heights may be shorter than the font or zero, with visible glyph overflow. Signed `word-spacing` and `letter-spacing` support the documented length units (no percentages) and inherit computed spacing. No system-font shorthand or external font downloads. |
| Unicode text | Partial | Text is drawn from the bundled fonts; TTY wrapping measures terminal cells. No full complex-script shaping, bidi layout, font fallback, or guaranteed emoji coverage. |
| Colors | Partial | CSS named colors (including `rebeccapurple`), `transparent`, `currentColor`, 3/4/6/8-digit hex, `rgb()` / `rgba()` and `hsl()` / `hsla()` with legacy comma or modern space/slash syntax. Alpha compositing and channel clamping. No system colors, relative colors, `color()`, `color-mix()`, Lab/OKLab, or wide-gamut color spaces. |
| Tables | Partial | Shared content-aware Typeset column widths across explicit rows, row groups (`thead`, `tbody`, `tfoot`), and `<colgroup>`/`<col>` width/background specs with shrink-to-fit auto table width; `caption-side: top \| bottom` captions, nested tables, bold headers, row/group/column backgrounds, uniform row heights, and cell `text-align` / `vertical-align: top\|middle\|bottom`. TTY uses content-based column widths and wrapping. Solid `border-collapse: collapse` / `separate`, with shared-edge conflict resolution. `colspan` / `rowspan` share a bounded grid in both layouts; `rowspan="0"` reaches the end of its row group. Typeset supports one/two supported non-percentage lengths for `border-spacing` (2px by default, HTML `cellspacing` attribute supported, capped at 256px; ignored when collapsed). TTY keeps compact Unicode borders without pixel gutters. |
| Images | Partial | Explicit `Options.Images[src]` and `Options.BackgroundImages[url]` allowlists; `Document.ImageSources`, `Document.BackgroundImageSources`, and `Document.ImageSourceList` list referenced URLs; `DecodeImage`, `DecodeImageWithLimit`, `DecodeRasterImageWithLimit`, `DecodeSVGImage`, and `DecodeDataURL` decode bounded PNG/JPEG/GIF/WebP and SVG images. Images flow inline by default (or as blocks with `display: block`), take their own pixel size, the `width`/`height` attributes, or a CSS width/height, keep their aspect ratio when one side is given (or follow CSS `aspect-ratio`), apply `object-fit` (`fill`, `contain`, `cover`, `none`, `scale-down`), and never exceed the containing box. Missing images with non-empty `alt` show `[image: alt]` (a block or flex-item image whose fixed box is narrower than that text clips one line of it to the box); empty or absent `alt` renders no text and reserves an empty `width`×`height` box when both dimensions are known (so spacer images work in layout), or takes no space otherwise. No automatic file/URL loading or animated playback. |
| Embedded SVG | Partial | Inline `<svg>` fragments rasterize through ntsvg; shapes, paths, text, basic gradients, and markers in a bounded SVG subset. Aspect ratio is preserved; width/height attributes and CSS sizing are supported. Flex intrinsic sizing accounts for icon dimensions. Embedded SVG `currentColor` paint values use the surrounding HTML color; local SVG `color` attributes/inline declarations override it on descendants. This is not a full SVG CSS cascade. TTY uses aria-label/title/desc. Optional host-supplied raster images via `Options.SVGImages`; no automatic resource loading, use/references inside definitions, SVG stylesheets, scripts, foreignObject, or SVG-internal link navigation. |
| Mermaid | Partial | `pre.mermaid`, `div.mermaid`, or `pre > code.language-mermaid`; flowchart/graph, sequenceDiagram, stateDiagram-v2, classDiagram, and pie via pure-Go go-mermaid → ntsvg. TTY retains source. Not full Mermaid compatibility; directives and other diagram families are unsupported. |
| MathML Core | Partial | Native W3C MathML Core layout (`display: inline math` / `block math`) with embedded SIL OFL-1.1 STIX Two Math (`document.DefaultMathFonts`), pure-Go OpenType `MATH` table reader, bounded WOFF 1.0 + `@font-face` (`Options.WebFonts`), Operator Dictionary, `<mrow>`, `<mfrac>`, `<msqrt>`/`<mroot>`, `<msub>`/`<msup>`/`<msubsup>`, `<munder>`/`<mover>`/`<munderover>`, `<mmultiscripts>`, stretchy/large operators, `<mpadded>`, `<mphantom>`, `<merror>`, `<mtable>`/`<mtr>`/`<mtd>`, `math-style`, `math-shift`, `math-depth`, `font-size: math`, and `text-transform: math-auto`. Preserves `intent` and unknown attributes in the DOM; TTY formats inline `<math>` as Unicode math and `<math display="block">` on a 2D Unicode box-drawing cell grid (with narrow-width wrap fallback), and `nimbleterminal.dev/nthtml/latex` compiles bounded TeX/`amsmath` math into canonical MathML Core. Legacy non-Core MathML (`menclose`, `mfenced`, line breaking, elementary math) is out of scope; see [docs/mathml-core.md](docs/mathml-core.md). |
| Other embedded media | Host content only | `<video>`, `<canvas>`, `<iframe>`, `<object>`, and `<embed>` are laid out as replaced elements, with `object-fit`, when the host supplies their content (see [Content supplied by the host](#content-supplied-by-the-host)). Without it, one with a known size is an empty outlined box and another shows its fallback content. No video/audio playback, embedded browser frames, or canvas execution in the document engine. |
| Hyperlinks | Partial | Safe destinations, raster hit regions, TTY spans/OSC 8, Tab/Enter widget navigation, and browser anchors. Hosts own external activation; local fragments navigate within the document. Terminal mouse clicks account for crop, zoom, and cell geometry. |
| Forms | Not supported | No editable controls, form state, or submission. |
| JavaScript and dynamic CSS | Not supported | No script execution, DOM/event system, animations, transitions, transforms, or filters. |

Unknown elements generally flow as blocks. Unsupported properties and selectors
have no supported effect; invalid values are not guaranteed to fall back as they
would in a browser. Inline spans carry text styles, not independent painted boxes.
The supported CSS properties include those named in the table above, plus
`color`. This is an experimental document renderer, not a standards-conformant
HTML engine.

### Output modes and integrations

| Capability | Typeset | TTY |
| --- | --- | --- |
| Output | RGBA image, structured paint boxes, and link hit regions | Styled/plain text, terminal-cell link/style spans, and optional OSC 8 hyperlinks |
| Visual styling | Supported font sizes, weight, colors, backgrounds, borders, and spacing | CSS foreground/background colors and bold/italic/underline/strikethrough emphasis; respects `display: none` and table-cell alignment |
| Tables | Shared content-aware columns, merged cells, border spacing, full-height backgrounds/borders, horizontal and vertical cell alignment | Merged cells, Unicode borders, header separators, wrapped/aligned cells; stacked records when too narrow; nested tables flatten inside cells |
| Images | Rasterizes allowlisted images | Alt-text placeholder |
| Resize / reflow | Call `Document.Render` at a new pixel width; browser demo does this on container resize | Call `Document.TTY` / `Result.TTY` with new columns; widget and browser demo reflow on resize |
| Zoom / scroll | Widget zooms/crops the existing raster; browser zoom scales it; both scroll | Scrolls wrapped lines; no image zoom |
| Native terminal | `ntpicture` Kitty graphics with half-block fallback | Ordinary terminal text; no graphics protocol required |
| Browser demo | Go WASM raster displayed on canvas | Go-generated text in a selectable `<pre>` |

The native widget crops its supplied image by default when resized; pass
`nthtml.ModelOptions{ReflowTypeset: true}` to `nthtml.NewWithOptions` (or call
`viewer.SetReflowTypeset(true)`) to automatically re-render the underlying
`Document` when terminal width changes. “Typeset” is the name of nthtml's
built-in raster view; the optional `nimbleterminal.dev/nthtml/typeset` package
bridges parsed documents and rendered boxes directly into `nttypeset.Document`.

| Integration / target | Status |
| --- | --- |
| Pure-Go / no CGO common path | Supported |
| Native Go and `js/wasm` document API | Supported and tested; small font antialiasing differences are covered by the golden tolerance |
| Bubble Tea v2 component | Supported: mode toggle, zoom, pan, keyboard/mouse-wheel scrolling, responsive Typeset reflow (`ModelOptions.ReflowTypeset`), and cleanup. Parent owns focus and quitting. |
| Multiple positioned Kitty widgets | Supported via `nthtml.NewWithOptions` (`Session`, `NextID`, `SetBounds`, `Bounds`, `SetVisible`, `Picture`) |
| PNG export | Supported by `cmd/nthtml`; other image consumers can use `Result.Image` or `Result.Paint` |
| ntfonts integration | Embedded fonts by default; `document.MinimalFonts` or custom `document.Options.Fonts` sources supported |
| ntsvg integration | Embedded SVG and Mermaid rasterization on native and WASM |
| Direct nttypeset integration | Supported via `nimbleterminal.dev/nthtml/typeset` (`typeset.Build`, `typeset.BuildWithSources`, `typeset.RenderResult`, `typeset.FromResult`, `typeset.Raster`, `typeset.PaletteFor`) and `Document.ExtractTypeset` / `Document.Blocks` |
| Constrained / embedded budgets | `document.MinimalFonts`, `Options.NoImage` + `Result.Paint`, and configurable `document.Limits` |
| Full browser rendering | Only the demo's optional reference iframe, rendered by the host browser; not an nthtml capability |

### nttypeset bridge (`nimbleterminal.dev/nthtml/typeset`)

`nimbleterminal.dev/nthtml/typeset` bridges a parsed `*document.Document` (via `Document.ExtractTypeset` -> `typeset.Build` / `typeset.BuildWithSources` / `typeset.Raster` / `typeset.RenderResult`) or rendered boxes (`typeset.FromResult`) into `nimbleterminal.dev/nttypeset` for UAX #14 line breaking, HarfBuzz shaping, per-glyph font fallback, incremental layout, and viewport-clipped rasterization.

Use `cmd/nthtml` to inspect or compare any HTML file across native raster, bridged `nttypeset`, and TTY modes:

```sh
# Interactive Bubble Tea viewer (press t for TTY/styled, b for Native/nttypeset bridge)
go run ./cmd/nthtml -mode view typeset/testdata/structured_sections.html
go run ./cmd/nthtml -mode view -bridge typeset/testdata/structured_sections.html

# Batch export via native raster, bridged nttypeset raster, or TTY text
go run ./cmd/nthtml -mode png -width 800 -o native.png typeset/testdata/structured_sections.html
go run ./cmd/nthtml -mode typeset -width 800 -o bridged.png typeset/testdata/structured_sections.html
go run ./cmd/nthtml -mode tty -columns 80 typeset/testdata/structured_sections.html
```

`task differential:typeset` measures the adapter against Chromium using the
pinned WPT differential fixtures. It writes a separate report under
`artifacts/differential-typeset`; geometry gaps, exact pixel differences and
unsupported font prerequisites stay visible. `-- -strict` fails on incomplete
or differing results. These are diagnostic measurements, not a claim of
conformance; see the [backend contract](internal/conformance/README.md#typeset-adapter-backend).

The [shared HTML/CSS subset roadmap](docs/typeset-subset.md) distinguishes
current content/style preservation from the proposed rendering-conformance
contract and the gate for consolidating host renderers. Native WPT results do
not establish conformance of this adapter.

**What the `typeset` bridge preserves:**
- **Reading-order blocks & inline typography**: Headings (`h1`–`h6`), paragraphs, blockquotes, lists (`ul`/`ol` with `start`, `reversed`, and `list-style-type`), tables, horizontal rules (`hr`), `<pre><code>` blocks (with optional Chroma syntax highlighting via `typeset.Options.Syntax`), inline `bold`, `italic`, `monospace`, `strikethrough`, `small-caps`, `::before`/`::after` pseudo-elements, and `<br>` line breaks.
- **Resolved CSS sizing & colors**: Explicit CSS `font-size` (`Block.Size`), `line-height` (`BlockFormat.LineHeight`), canvas/body colors (`typeset.PaletteFor` / `SourceMap.Palette`), and explicit author text and hyperlink colors (`Span.Ink` with `RoleText`, without replacing explicit CSS sizes with hardcoded heading sizes or overriding explicit CSS colors with `RoleAccent`). Unstyled documents continue to use `nttypeset` palette roles.
- **Nested section hierarchy & box decoration**: Nested block containers (`section`, `article`, `div`, `blockquote`, list wrappers, outer layout `table`s wrapping nested structural blocks, and bordered leaf blocks) convert into outer-first `nttypeset.Section` ranges with resolved `Padding` (`Insets`), solid `Background`, per-side solid borders (`Top`, `Right`, `Bottom`, `Left` `Border{Width, Color}`), and vertical margins (`SpaceBefore`, `SpaceAfter`). Leaf blocks also carry `Block.Format` (`Padding`, `Background`, `LineHeight`, `SpaceBefore`, `SpaceAfter`).
- **`display: none` & collapsed-section anchors**: Hidden subtrees are excluded from blocks, sections, links, and source maps in every route. If a visible container with an `id` has all of its inner children hidden by `display: none` (for example, a collapsed section), a minimal anchor placeholder is retained so hosts can rebuild collapsed documents without losing the section's anchor.
- **Source identity & anchor mapping**: `typeset.BuildWithSources` returns a `*typeset.SourceMap` exposing `IDs()`, `ParentID(id)`, `RootID(id)`, `BlockRange(id)`, `AnchorBounds(ctx, layout, idOrHref, ensure)`, and `SourceAt(ctx, layout, place)`. These mirror `Document.Sources(ctx)`, `Document.ParentID(id)`, `Document.RootID(id)`, `Result.AnchorBounds(idOrHref)`, `Result.SourceAt(point)`, `TTYResult.AnchorBounds(idOrHref)`, and `TTYResult.SourceAt(cell)`.
- **Explicit asset allowlists**: Images (`Options.Document.Images`) and diagrams (`Options.Document.Diagrams`) obey the same explicit allowlists and resource budgets as `Document.Render`, with no implicit filesystem or network I/O.

**What remains native-only (`Document.Render`) and is not preserved by `nttypeset`:**
- **2D and out-of-flow positioning**: `position: relative | absolute`, `top`/`right`/`bottom`/`left`/`inset`, `z-index`, `float: left | right`, `clear`, `display: flex | inline-flex`, and multi-column `display: inline-block` packing are flattened into vertical reading-order blocks in `nttypeset`.
- **Advanced table styling & spans**: `nttypeset` tables render content-weighted columns with a header fill and horizontal row rules; `colspan`/`rowspan`, per-cell custom backgrounds/borders, `border-collapse` conflict resolution, and vertical cell alignment remain native-only.
- **Margin collapsing & overflow clipping**: `nttypeset` `SpaceBefore` and `SpaceAfter` are nonnegative and additive (no CSS vertical margin collapsing or negative margins). CSS `overflow: hidden | clip` and `text-overflow: ellipsis` on arbitrary blocks, dashed/dotted border patterns (drawn as solid borders in `nttypeset.Section`), and mixed font sizes or inline background boxes within a single paragraph are rendered only by the native rasterizer.

#### Lazy chunks for long histories

`typeset.BuildChunked` is an opt-in adapter for `nttypeset` v0.2.0. `Build`,
`BuildWithSources`, `Raster`, and `RenderResult` still build one complete AST.
The chunked adapter is suitable for long conversation-style HTML, including
Thinkt histories, when messages use block containers such as `article` or
`section`. It does not change nthtml's separate CSS renderer or ntbrowser's
long-page limits. Existing viewers do not automatically adopt it.

```go
source, err := typeset.BuildChunked(ctx, doc, typeset.ChunkOptions{
    Options: typeset.Options{Document: document.Options{Width: 800}},
})
if err != nil { return err }
chunks, err := engine.NewChunked(source)
if err != nil { return err }
index := 0
if first, _, ok := source.ChunkRange("#message-1000"); ok {
    index = first
}
chunk, err := chunks.At(ctx, index, 800, nttypeset.LayoutOptions{})
if err != nil { return err }
anchor, found, err := chunk.Layout.AnchorBounds(ctx, "message-1000", true)
// Raster only the current viewport with chunk.Layout.Raster.
// Keep index alongside anchor, selections, Places, and scroll state.
_, _, _ = anchor, found, err
```

`ChunkRange(idOrHref)` returns a half-open range of **chunk indexes**. IDs keep
their document-wide meaning; duplicate IDs route to their first visible HTML
occurrence. `#` routes to the first chunk; percent-encoded fragments are decoded.
A container ID can cover several chunks. `ChunkWithSources(ctx, index)` returns
an AST and the usual `SourceMap`: its `BlockRange` values are **local to that
chunk**, and `IDs` lists only that chunk's mapped IDs. Empty HTML anchors may
have no local geometry; check `AnchorBounds`'s boolean result. Use a local map's
`Palette()` rather than `PaletteFor`, which invokes the complete adapter.

Construction walks the parsed tree to index source nodes, visibility, costs,
and IDs, but builds no styled blocks, highlights no code, and renders no diagrams.
Opening a distant chunk extracts only its subtree and ancestor chain. Generic
containers split at block-child boundaries only when they exceed the chunk
budget. Each resulting subtree is one chunk, so small messages can produce
small chunks. Mixed inline content, paragraphs, code blocks, lists, blockquotes,
and tables (including layout tables) remain atomic. Source order and inherited
CSS are preserved. Ancestor sections reopen with their IDs, padding, margins,
backgrounds, and borders in every chunk; their decoration is repeated, not a
continuous box across chunks. The bridge's existing CSS limitations still apply.

The default per-chunk ceiling is 2,048 HTML nodes and 65,536 source text/attribute
bytes (including ancestors and serialized SVG), with depth capped at 64 to keep
section extraction lossless. `ChunkOptions.Limits` can lower node and byte
ceilings, never raise them. An indivisible oversized unit remains indexed;
loading it returns `document.ErrLimit`, without partial output or truncation.
Other chunks remain accessible. Hosts should show the error and offer an
alternate view/export or regenerate smaller semantic units. Layout may separately
return `nttypeset.ErrLimit`, even for an adapter-sized chunk (for example a
paragraph over its rune limit).

Resource and lifetime boundaries:

- Parsing, CSS cascade/media resolution, and HTML bytes/nodes/depth/rules limits
  remain **whole-document**. Parsing is not streaming. The parsed tree remains
  resident; indexing retains at most one unit and ID entry per parsed node.
  Existing parser defaults and maximums are unchanged. CSS reference width and
  color scheme are fixed at construction; rebuild the source when they change.
- Styled-block/section and diagram budgets apply **per chunk** (existing 32,768
  styled-block ceiling, 32 diagrams plus 1,024 icon-sized SVGs, and aggregate
  diagram pixel budget).
  All nttypeset block/run/rune/glyph/operation/height/deadline limits still apply
  per layout, raster pixels per raster, and engine caches remain bounded.
  Native renderer height/pixel limits are unchanged; chunking does not call it.
- The source caches no output AST, source map, or generated image. `NewChunked`
  retains at most two layouts. Release old chunks, maps, rasters and selections
  to preserve bounded residency; calls to `ChunkWithSources` rebuild on demand.
- Supplied `Images` and `SVGImages` allowlists are snapshotted and together capped
  at 256 entries, 1 MiB of keys, and 16 Mi decoded pixels; output image references
  also have a 16 Mi pixel ceiling per chunk. Background-image maps are unused.
  Hosts own image decoding, backing storage, and custom renderer allocations;
  bounds cannot account for oversized backing buffers behind small image views.
  Keep image data and custom renderers immutable/deterministic. No assets are fetched.
- Cancellation is checked during indexing, extraction and conversion, and passed
  to highlighting and diagram renderers. Custom renderers must honor the context.

Downstream hosts must adopt `BuildChunked` and `Engine.NewChunked`, navigate with
`At`, and retain the chunk index with every position or anchor. There is no
single global block index, Y coordinate, total laid-out height, or cross-chunk
selection API. A host that needs selection/export across chunks must explicitly
visit them in order, combine text under its own budget, and release each result.
Do not pass a position from one chunk to another layout.

To allow an image, decode it with `document.DecodeImage(reader)` or
`document.DecodeDataURL(src)` and insert it into `Options.Images[src]`. HTML never
opens a path or fetches a URL. `Document.ImageSources()` lists the distinct `src`
values in document order, so a host can resolve and decode exactly those under
its own policy and budget before `Render`. The caller owns the lifetime and
total memory of its image map and must keep images immutable during rendering,
and for as long as it paints the result.

To show a long result as pages (exports, printing), cut it with
`Result.PageBreak(top, limit)`: the lowest y up to `limit` that cuts no line of
text, list marker or image, or `limit` itself when keeping them whole would
leave the page less than half full.

To show part of a page, as a viewer scrolling a long one does, render with
`Options.NoImage` and draw the part wanted with `Result.Paint(ctx, area,
scale)`: `area` is a rectangle of the page in CSS pixels (`Result.Bounds()` is
the whole page) and `scale` the device pixels to a CSS pixel, 1/16 to 16, for
high-density screens. Paint at scale 1 draws exactly what `Render` puts in
`Result.Image`. Each call is bounded by the pixel limit, and is safe to make
concurrently. `Options.FontFamilies` (`Default`, `Serif`, `SansSerif`,
`Monospace`) lets a reader map generic or unspecified font families, and
`Options.Colors` (`Background`, `Text`, `Link`) supplies fallback theme colors
when a page sets neither text nor background colors of its own. Colors that
host CSS gives only to elements inside an untrusted MathML fragment (and their
`::before` and `::after`) still paint there but do not count, so a fragment
cannot switch the theme off by containing or omitting an ID.


CSS rule lookup indexes necessary subject IDs/classes/attributes/tags while
preserving cascade order. Root rules, positive selector unions, and absent
required ancestor keys are also prefiltered. Hosts can request up to 32,768
rules; the default remains 256. Matching-work limits charge the candidate rules;
inherited custom-property maps are charged when copied, not on every read.
The limits remain in place for expensive selectors and locally copied maps.

CSS selector identifiers accept escaped punctuation and hexadecimal Unicode escapes,
including Tailwind classes such as `bg-[var(--key)]`. Nested flex/grid items retain
their inner layout mode.

The CSS painter supports `border-radius` and its four corner longhands on block
background colors/images and uniform solid borders: lengths, percentages,
elliptical radii, custom properties, and proportional reduction of overlapping
corners. Painting remains viewport-local. Rounded clipping of descendants and
replaced content, ordinary inline fragments, table-specific corner rules, and
curved dashed/dotted or nonuniform borders are not implemented; those paths keep
the existing rectangular behavior. TTY and the nttypeset reading adapter do not
paint rounded boxes.

## Resource limits

Defaults (`DefaultLimits`): 1 MiB input, 10,000 nodes, depth 64, 256 CSS rules,
16 million output pixels per painted image, whole-page image height 16,384,
`NoImage` layout height 262,144 (`Limits.LayoutHeight`), width 32–4,096, and
250,000+ paint operations. `Limits` may lower these ceilings or raise them up
to `MaxLimits` (16 MiB input, 200,000 nodes, depth 256, 32,768 CSS rules,
64 million pixels, 262,144 whole-page height, and 1,048,576 `LayoutHeight`).
Exceeding a budget returns `document.ErrLimit`. Font size, spacing and borders
are also capped; each declaration list uses its first 128 entries. TTY output is
capped at 4 MiB and widths at 2–1,000 terminal cells.
Rendering checks context cancellation;
caller-provided readers and image implementations must themselves return promptly.
Decoded image helpers cap encoded input at 1 MiB and decoded output at 4 million
pixels. `Options.Replaced` takes at most `Limits.Nodes` entries, with natural
sizes up to 16,384 pixels a side. No goroutines, network fetches or unbounded browser tree repair are used
by the document engine.

## Browser demo

Try the [hosted browser demo](https://nimbleterminal.github.io/nthtml/), or build and serve it locally:

```sh
task serve-wasm-site   # or: ./scripts/build-web.sh && python3 -m http.server 8080 --directory web
# Open http://localhost:8080
```

`task build-wasm-site` produces the deployable `web/` directory; `.github/workflows/pages.yml` publishes it to GitHub Pages on every push to `main`.

The native and browser builds use the same `examples/demo/main.go`, embedded HTML,
public document API, layout and raster code. Only presentation differs: Bubble Tea
on native, canvas with scroll/zoom controls in the browser. `web/` is a static site;
the build copies the matching Go WASM runtime. Generated binaries are not committed.

```sh
CGO_ENABLED=0 go test ./...
go vet ./...
GOOS=js GOARCH=wasm go build ./...
task fuzz DURATION=10s WORKERS=2
```

`task fuzz` runs separate mutation campaigns for HTML rendering, TTY search and
selection, SVG sanitization, and HTML-to-nttypeset source mapping. Each target
gets `DURATION` (10 seconds by default), using two workers by default. Both
`task ci` and GitHub CI run these bounded campaigns. Ordinary native and WASM
tests also replay their seed corpora. To investigate one target, run for example
`GOWORK=off go test ./document -run '^$' -fuzz '^FuzzSVGRewrite$' -fuzztime 1m -parallel 2`.
Keep any failing inputs Go writes under `testdata/fuzz/` as regression cases.

A checked-in PNG golden verifies the shared renderer. Font antialiasing can differ
by one channel level across architectures; the golden allows a two-level
tolerance on at most 1% of pixels, while layout uses the same pixel coordinates.
TinyGo/embedded targets are an architectural goal, not verified support: font rasterization and the standard
HTML tokenizer may be too large for small devices. Use the isolated `document`
package and smaller budgets when evaluating such targets.

### SVG rendering fork

Native and WebAssembly builds both use upstream Bubble Tea v2 directly. For SVG
and glyph outline rasterization (including even-odd holes), `go.mod` pins the
`rasterx` fork:

```go
replace github.com/srwiley/rasterx => github.com/neomantra/rasterx v0.1.1
```

Go does not inherit dependency replacements; add this directive to your
application's `go.mod` to use the same fork instead of upstream `rasterx`.

### Typography and responsive spacing demo

Run `task demo DEMO=typography`, or select **Typography & spacing** in the
browser gallery. Close the reference pane and resize the container to exercise
percentage widths, centered max-width boxes, and asymmetric padding.

Explicit font families come from ntfonts: Literata, Newsreader, IBM Plex Sans,
Source Serif 4, Iosevka, IBM Plex Mono, and JetBrains Mono. Generic `serif`,
`sans-serif`, and `monospace` select Literata, IBM Plex Sans, and IBM Plex Mono.
Unknown families fall through the comma-separated list and finally to Go.
Missing glyphs then try the remaining CSS families, host `Options.FallbackFaces`,
`ntfonts.Fallbacks()`, bundled text families, and finally Go/Go Mono. Monospace
runs try the configured monospace family (default IBM Plex Mono), then Iosevka.
Other runs try the configured serif and sans-serif families (default Literata
and IBM Plex Sans), serif first for a serif primary and sans first otherwise.
Fallback retains the run's weight and slant, and does not replace a primary
face that already covers the character. TTY mode uses the terminal's font and
emits supported CSS colors/emphasis as ANSI styling.

Hosts can supply `document.Options{Fonts: source}`, where source implements
`Face(family, variant string) ([]byte, error)`. Variants are Regular, Bold,
Italic, and BoldItalic. Sources must bound their own work. Each render allows
64 family/variant lookups, 128 sized faces, 4 MiB per font, and 16 MiB total font
bytes. Primary font loads exceeding these ceilings return `document.ErrLimit`;
fallback faces larger than 4 MiB are skipped and cached as misses. Fallback
loads share the remaining budgets and degrade to missing glyphs on exhaustion.

The embedded ntfonts faces use the SIL Open Font License; see
[font notices](licenses/fonts/THIRD_PARTY_NOTICES.md) and the accompanying license
texts. The library itself remains MIT licensed.

### Typeset tables

Columns share boundaries across header, body, and footer rows. A bounded text
measurement tracks unbroken words and longest explicit lines across inline markup,
paragraphs, and line breaks. Nested tables and supplied image dimensions contribute
their intrinsic widths. Space first grows columns toward their preferred widths,
then distributes surplus in proportion to those widths; longer content receives more space,
and narrow tables wrap at word or rune boundaries. Cell widths in pixels or
percentages are sizing hints, not guaranteed widths. Empty/missing cells do
not shift the remaining column boundaries; hidden cells are omitted.

Cells default to top alignment. Use `vertical-align: middle` or `bottom`
alongside `text-align: right` for numeric columns. Header cells are bold;
normal color, background, padding, and border declarations style them.
Backgrounds and borders stretch to the tallest cell in each row.

Try `task demo DEMO=invoice` for wrapped descriptions beside vertically
centered amounts. Table layout ignores cell margins and row/group box spacing,
places captions above rows, and preserves row-group source order. It does not
implement merged cells or browser table layout. Measurement is capped at
100,000 node/character/edge visits per render; tables allow at most 256 columns and
require at least one available pixel per column. Violations return
`document.ErrLimit`. Excessive horizontal cell padding shrinks at narrow widths.


Use `table { border-collapse: collapse; }` for single shared grid lines.
The default `separate` mode retains each cell's individual border. In collapse
mode, adjacent solid borders resolve to the wider border; equal widths prefer
cells over rows over the table, then the earlier top/left cell. Cell padding
reserves space for the winning shared edge, and outer edges stay inside the
table's content bounds. Captions sit above that grid. Nested tables inherit the
mode and can override it with `border-collapse: separate`.

This is constrained solid-border collapse: row-group/column borders, per-side
borders, hidden/dashed border styles, merged cells, and browser-exact intrinsic
sizing are not implemented. The grid is capped at 100,000 edge segments;
oversized grids return `document.ErrLimit`. TTY mode keeps its Unicode grid.

### Embedded SVG and Mermaid

Run `task demo DEMO=diagrams` or select **SVG & Mermaid** in the browser gallery.
The same Go code generates diagram pixels on native and WASM builds.

```html
<svg viewBox="0 0 200 80" aria-label="Blue status panel">
  <title>Status panel</title>
  <rect width="200" height="80" rx="8" fill="#2247a0"/>
  <text x="20" y="48" fill="white" font-size="20">Ready</text>
</svg>

<pre class="mermaid">
flowchart LR
    A[Document] --> B[SVG]
    B --> C[Terminal]
</pre>
```

Markdown adapters can emit `<pre><code class="language-mermaid">…</code></pre>`.
As with other HTML code blocks, escape literal `<` and `&` in diagram source.
SVG is kept separate from the HTML tree: its internal CSS cannot affect the
surrounding document. Diagrams occupy blocks even inside inline content.
An HTML anchor wrapping an SVG remains clickable; SVG-internal anchors are
unsupported. The browser reference uses its native SVG renderer and displays
Mermaid source without JavaScript.

The default adapter is `document.DefaultDiagramRenderer`. Hosts can replace
it through `Options.Diagrams` (the `DiagramRenderer` interface), or set
`Options.DisableDiagrams` to retain labels/source without rasterization.
Custom adapters must enforce their own work limits and obey the supplied
context and image bounds.

SVG `<image>` support is opt-in through a separate allowlist of decoded images:

```go
opts := document.Options{
    Width: 800,
    SVGImages: map[string]image.Image{
        "logo.png": decodedLogo,
    },
}
```

Keys match `href`, `xlink:href`, or legacy `src` exactly. Use
`Document.ImageSourceList()` entries with `Kind == "svg-image"` to discover
references, then load only resources your host permits. nthtml never fetches a
URL, reads a file, or decodes a data URL implicitly. `nil` preserves the default
policy; an enabled allowlist rejects image references absent from the map.
Images may be at most 4096×4096 and 4 Mi pixels. Position, size, group transforms,
opacity, visibility, and `preserveAspectRatio` (`none`, `meet`, `slice`) are
supported. Supplying `Options.Images` alone does not enable SVG images. Hosts
using `DefaultDiagramRenderer` directly can set its `Images` field; custom
`Options.Diagrams` implementations continue to own their resource policy.

Unsupported SVG elements and their subtrees are skipped, with one warning per
element name in `Result.Warnings`. Malformed or unsafe diagram content falls back
to a label/source; the CLI and demos surface those warnings.
Unclosed SVG markup is a parse error. Resource-budget violations return
`document.ErrLimit` instead of silently dropping content.

Limits per render: 32 diagrams, up to 1 Mi pixels each and 4 Mi pixels in total
(or the smaller document pixel budget), maximum raster edge 4096 wide / 2048
high. Icon-sized inline SVGs (declared width and height both at most 48 px)
are budgeted separately: up to 1,024 per render within the same pixel total,
flowing inline with their text; past that cap they become blank spacers of
their declared size. SVGs with `display: inline-block` (or inline-flex/grid)
also stay in the line at any size. Each SVG is limited to 256 KiB, 2,048 elements, depth 32, 16,384 numeric
coordinates, and coordinate magnitudes of 32,768. Nonzero stroke widths and dash lengths
below 0.1 are unsupported; inline SVG styles allow up to 128 declarations. Mermaid source is limited
to 4 KiB, 65 lines, 512 whitespace-separated tokens, and 256 lexical words/identifiers. Generated SVG passes
the same checks. Context cancellation is checked between stages; the upstream
Mermaid layout and SVG raster calls are synchronous and cannot be interrupted
mid-call. No subprocesses, browser runtime, CGO, font downloads, or external
resource fetching are used.

See [diagram dependency notices](licenses/diagrams/README.md).

### Document navigation, search, and copy

Try `task demo DEMO=navigation`, or select **Document navigation** in the browser
gallery. Fragment links such as `<a href="#section">Section</a>` scroll to visible
`id="section"` elements (or legacy `a name="section"` anchors). Percent-encoded
fragments are decoded; `#` goes to the top. The first visible duplicate target
wins. Missing targets do not open a browser.

| Action | Terminal viewer | Browser demo |
|---|---|---|
| Find | `/`, type query, Enter | Find field or `/` |
| Next / previous match | `n` / `N` | Next / Previous or `n` / `N` |
| Select text | Left-button drag | Drag over Typeset or TTY text |
| Select current match | `v` | TTY search selects the current match |
| Select all document text | Ctrl+A | Select all text button |
| Copy | `y` | Copy selection or browser Copy |
| Clear search / selection | Esc | Esc outside inputs |
| Follow local link | Click, or Tab then Enter | Click or keyboard activation |

Typeset selection snaps to individual UTF-8 runes (`TextRun.CharX`). TTY
selection snaps to whole grapheme clusters, mapped to cells as TTY layout
measures them, for host and fragment text alike: `TextIndex.Hit` on any cell
of a cluster (a flag, an emoji ZWJ sequence, a keycap, a letter with its
combining marks, a wide character) returns the whole cluster, `Range` and so
`Selected` widen a range that ends inside a cluster to the whole cluster, and
`Regions` of a range (a selection or a search match) are its clusters' cells.
A hit on a fragment's separator cell selects only that fragment's text.
Selection is limited to the visible viewport while dragging; there is no drag
autoscroll. Resizing or switching
layouts clears stale selections and recomputes search positions. Search is
literal, Unicode simple-case-insensitive, and treats repeated whitespace as a
single space. It supports phrases across normal word wraps, but does not provide
regex, Unicode normalization, or browser text-fragment directives. Queries are
limited to 256 runes and results to 1,000 matches.

Typeset text comes from painted text runs, with logical spaces retained across
soft wraps; table cells follow layout order and list markers are omitted.
It does not perform OCR on SVG, Mermaid, or images. TTY copies its visible
plain-text representation, including table borders, diagram labels/source,
and line wrapping.

The widget emits `CopyMsg{Owner, Text}`; the host owns clipboard policy. The
terminal demo uses Bubble Tea's OSC 52 clipboard command, which requires
terminal support and permission. A copy request is limited to 1 MiB. Browser
copy uses the Clipboard API when available, with the browser's Copy command
as fallback. No clipboard reads occur.

Lower-level consumers can use `Result.Anchors`, `Result.AnchorBounds`,
`Result.SourceAt`, `TTYResult.Anchors`, `TTYResult.AnchorRects`,
`TTYResult.AnchorBounds`, `TTYResult.SourceAt`, `Document.Sources`,
`Document.ParentID`, `Document.RootID`, and `Fragment(href)` for target
coordinates and source-element identity. `TextIndex()` exposes layout-specific
UTF-8 text offsets and rectangles, with `Search`, `Regions`, `Hit`, `SourceAt`,
`HitSource`, and `Selected` helpers. Offsets must not be reused after reflow.
Widget hosts can call `SetResult` (resets scroll, zoom, search, and focus for a
new page), `SetResultKeepView` (replaces the `Result` while preserving scroll
offset, zoom, search state, and the focused link by `Link.ID`; selection and
in-progress mouse drags are cleared because text offsets may change),
`NavigateFragment`, `NavigateSource`, `ActiveSourceID`,
`SelectedSourceID`, `SourceAtCell`, `CellToDocument`, `DocumentViewport`, `Search`, `NextMatch`, `SearchStatus`,
`SelectRange`, `SelectedText`, and `CopySelection`. Hosts that reserve quit keys
must let the widget consume keys while `SearchInputActive()` is true.

### Conformance testing

`task conformance` runs a pinned, offline subset of upstream [Web Platform Tests](https://web-platform-tests.org/) and writes `artifacts/conformance/index.html` plus JSON and failure image comparisons. The audited baseline is **187 PASS, 0 FAIL, 13 UNSUPPORTED** across 200 selected HTML/CSS cases. Reports break results down by feature area. Unsupported prerequisites are explicitly recorded rather than counted as passes.

The harness uses a pinned regular Ahem font for deterministic typography references; it never downloads fonts while testing. All 187 runnable cases pass (**100%**); across all 200 selected cases, **93.5%** pass. These are selected-corpus percentages, not a percentage of the full HTML/CSS suite.

Native and WASM tests enforce the reviewed baseline. Use `task conformance -- -strict` to fail on any rendering failure. This is subset testing, not full browser conformance; see the [harness scope and contribution guide](internal/conformance/README.md).

`task mathml` runs the pinned WPT `mathml/` suite (618 tests + 81 `.woff` math fonts at `ffe56d4420d2`) across static reftests, extracted Chrome box geometry, and crashtests (**386 PASS, 56 FAIL, 176 UNSUPPORTED**); see [docs/mathml-core.md](docs/mathml-core.md) and `internal/conformance/mathml-expectations.json`.

### Reports and merged-table demo

Run `task demo DEMO=reports`, or select **Reports & merged tables** in the browser gallery (`task serve`). The same document demonstrates compound/descendant/child selectors, `!important`, whitespace modes, merged table headers and totals, row spans, and separated cell spacing. Resize it and toggle Typeset/TTY to compare the layouts.

![Report with merged headers and row spans](examples/demo/previews/reports.png)

Selector matching is cached during parsing and capped at 8 million work units and max(100,000, 128 × `Limits.Nodes`) resolved declarations (children whose custom properties repeat the parent's values share its map). Tables are limited to 256 logical columns and 100,000 grid slots, in addition to the existing cumulative work and output budgets. Row spans stop at row-group boundaries; malformed overlaps shift a cell to the next free range. On narrow terminals, stacked records emit each source cell once. Cell content is wrapped to the allocated TTY cell width even if it requests nowrap; standalone nowrap text can exceed the terminal width.

### Length units and color values

`em` resolves against the element's computed font size (against the parent for `font-size`); `rem` uses the HTML root's computed font size. Root font sizing in `rem` uses the initial 16px size. Fragments without an `html` element use a 16px root basis. Physical units use CSS's fixed ratios: **1in = 96px = 72pt = 6pc = 2.54cm = 25.4mm = 101.6q**. They do not measure the terminal's physical display. Fractional values are retained until integer-pixel layout, with existing font, spacing, border, and output caps.

```html
<html style="font-size:16px">
  <article style="font-size:1.25rem; width:20em; min-height:4em;
                  padding:.75em; color:rebeccapurple;
                  border:currentColor solid thin;
                  background:rgb(102 51 153 / 8%)">
    Relative units, constrained sizing, and translucent color.
  </article>
</html>
```

Try `task demo DEMO=typography` (or **Typography & spacing** in the browser) for equivalent-unit rulers and a relative-size callout. TTY retains the content while omitting pixel dimensions and color decoration.

### Default spacing and collapsed margins

Typeset paragraphs default to `margin:1em 0`; a `body` element defaults to an 8px margin. Documents that need an edge-to-edge background should set `body { margin:0 }`, as the demos do. Fragments retain their existing containing canvas with no implicit body wrapper.

Within the supported block layout, adjoining nonnegative vertical margins use their largest value. For example, a 20px bottom margin followed by a 30px top margin creates a 30px gap. Eligible first/last child margins can sit outside the parent's painted background, and empty blocks can join a chain of margins. Padding, borders, inline lines, definite heights, positive minimum heights, root/table-cell boundaries, and specialized list/media layout constrain which edges can join. Negative margins remain unsupported; floated boxes form formatting-context boundaries and `clear` stops margin propagation across its edge. Absolute boxes form a margin-collapse boundary and take no normal-flow space. TTY keeps its text-based paragraph spacing.

The conformance runner XML-parses `.xht` / `.xhtml` fixtures before rendering, so CSS CDATA, XML character data, and self-closing elements have their intended semantics. Original vendored files and hashes remain unchanged. External DTDs are never fetched; custom entities and unreviewed namespaces are rejected. This adapter belongs to the conformance runner; `document.Parse` continues to accept HTML.

### Constrained positioning

Run `task demo DEMO=positioning`, or choose **Positioned blocks** in the browser gallery. Relative block offsets move the painted subtree while preserving its flow space. Absolute boxes use the nearest positioned block's padding box and contribute visible overflow to the exported image. They support explicit sizes, shrink-to-fit auto width, and stretching with both horizontal or both vertical offsets. Left/top take precedence when an explicit size overconstrains the box; right/bottom anchor its far edge. Supported length units, signed offsets, and percentages are accepted; individual offsets are capped at ±16,384px and the existing output/work limits still apply.

Absolute percentage sizing uses the containing padding box. Relative vertical percentages require a definite parent height. Without a positioned ancestor, the containing width is the requested document width and its height is the normal-flow document height measured before absolute content is placed. The renderer has no browser viewport-height input.

Positioned subtrees paint after their scope's normal content, in source order; nested positioned scopes are grouped. Link hit regions and fragment anchors follow their painted positions. TTY presents the content in source order without offsets or overlap. This subset excludes `z-index`, viewport-pinned fixed/sticky positioning, inline relative positioning, and positioning of list items, captions, table rows/cells/groups, or the HTML root. It does not implement the full browser stacking-context model.

![Positioned document blocks](examples/demo/previews/positioning.png)

### Floats and pinned image references

The positioning demo also shows two 50% border-box floats and a capped-height bar. Typeset floats pack left or right, move to another row when needed, and exclude basic inline text from their margin boxes. `clear: left`, `right`, or `both` moves following content below the corresponding floats. Absolute/floated containers, roots, and table cells enclose their internal floats; ordinary block heights still follow normal-flow content. Floats do not become absolute-position containing blocks unless they are also positioned. TTY keeps source order without floating.

This is a constrained float model: nested inline floats may start a new line, and advanced float interaction with table widths, mixed-height inline runs, list items, captions, and table internals is outside the supported scope. Float exclusion work is capped at 100,000 checks per render. `z-index` remains unsupported; it has no effect on the static floats used by the box-sizing WPT case.

The conformance harness can load images only when a case explicitly lists their vendored paths in `assets` and their hashes are present in the pinned manifest. It resolves local fixture paths, uses bounded image decoding, and caps each document at 16 images, 4MiB encoded data, and four million decoded pixels. Test runs never fetch image URLs. `max-height-025` now compares against its original pinned black PNG and passes.

### Content supplied by the host

`Options.Replaced` lets a host fill `<video>`, `<canvas>`, `<iframe>`,
`<object>`, and `<embed>` elements, keyed by element ID. nthtml decides where the
content goes; the host fetches, decodes, and draws it.

```go
result, err := doc.Render(ctx, document.Options{
	Width: 800, NoImage: true,
	Replaced: map[string]document.ReplacedContent{
		"clip":  {Size: image.Pt(1080, 1920)}, // drawn by the host, frame by frame
		"chart": {Still: chart},               // painted by nthtml
	},
})
for _, box := range result.Replaced {
	visible := box.Picture.Intersect(box.Content).Intersect(box.Clip)
	// draw the content scaled to box.Picture, but only inside visible
}
```

`Size` is the natural size in CSS pixels. While it is zero, the size of `Still`
counts, for a `<canvas>` its `width` and `height` attributes, and otherwise the
element is 300×150 where CSS leaves its size open. Sizing follows the CSS rules
for replaced elements in every layout mode, except that an element without a
width of its own is never wider than its container. `object-fit` places the
picture in the middle of the content box: `contain` by default for `<video>`,
`fill` for the others. `object-position` is not supported.

| `ReplacedBox` | |
| --- | --- |
| `Bounds` | border box, as in `Result.Boxes` |
| `Content` | what the border and padding leave free |
| `Picture` | the whole content after `object-fit`; larger than `Content` for `cover` |
| `Clip` | the part of `Bounds` that the page and every `overflow` let through; empty when nothing shows |

`Result.Replaced` is the same with and without `NoImage`. It includes elements
that are hidden or outside a scrolled view: the scroll position is the host's.
Elements with `display: none`, or inside another element's fallback content, are
left out. `Clip` is a rectangle, so rounded corners are not in it; a `Still` is
painted with them. TTY output and the `typeset` adapter ignore the entries and
report none.

An entry is for the first element in the page with its ID, whatever that is, and
does nothing if it is of another kind. It never reaches an element inside a
`MathFragment`. A host that shows untrusted pages should give its elements IDs
that the page cannot repeat earlier.

### Host-painted viewports, cascade layers, and hover

For CSS-preserving bounded raster residency, see the opt-in [host-painted viewport API](docs/host-painted.md). It keeps full CSS layout and paints requested bands on a host worker.

Large theme blocks retain at most 1,024 declarations per rule and 4,096 custom
properties per computed environment; the existing total computed-entry and
matching-work budgets still apply. When diagrams fall back, decorative
`aria-hidden="true"` SVGs reserve their icon height without a text label.
Fixed-position boxes leave normal flow and use the document root as their
containing block. This is a static document snapshot, not viewport pinning;
scrolling does not reposition them and transformed containing blocks are not
implemented.

Cascade layers support named, anonymous and nested `@layer` blocks and order
statements across stylesheets, including conditional ordering under supported
media queries. Layer order precedes specificity, reverses for `!important`, and
preserves inline-style precedence as defined by [CSS Cascade Level 5](https://www.w3.org/TR/css-cascade-5/#layer-order).
The parser permits at most 256 layers and 4,096 layer declarations; media/layer
nesting shares the depth-8 bound. Rules inside layers use the normal rule and
matching-work budgets. `revert-layer` and `@import layer()` remain unsupported.

The viewer highlights links under the pointer in cyan and uses amber while
pressed. Keyboard/source focus remains separate, and dragging selects text
without activating the link. TTY mode uses reverse-video link text. Hosts should
request Bubble Tea `MouseModeAllMotion` and forward mouse motion, press and
release messages; pointer motion alone never activates links. Kitty feedback
uses the bounded focus patch and leaves the base band ready for input. Hosts can also provide `document.Options.HoverSource` to evaluate CSS `:hover`
on the hit-tested element and its ancestors. This state is immutable per render;
`:active` and DOM pointer events remain separate.

CSS `:hover` matches the host-supplied target and its ancestors, including inside
`:is()`, `:not()` and `:has()`. The host supplies an element ID through
`Options.HoverSource`; an empty or absent ID clears hover. Setting
`ModelOptions.HostLinkActivation` (or `SetHostLinkActivation(true)`) makes
`ActivateLink`, `Enter`, and click-release emit `LinkMsg` for `#fragment` links
too so hosts can run click handlers before calling `NavigateFragment`;
`Model.CancelPress()` aborts an active pointer press or drag without activating
a link, and `Model.ScrollTo(origin)` scrolls directly to a document-pixel origin
in one step.

### Declarative platform state

`document.CSSRuleCount(css)` returns the renderer's rule count for host admission
budgets, including expanded nesting, layers and supported conditions. It applies
the renderer's byte/rule ceilings and parser bounds; reject a sheet on error.
`document.ScanCSSImports(css)` extracts leading `@import` descriptors
(`CSSImport{URL, Layer, AnonymousLayer, Supports, Media, Start, End}`) and
returns the remaining stylesheet with leading `@import` statements stripped, and
`document.RewriteCSSURLs(css, resolve)` rewrites `url(...)` and `@import "..."`
targets outside comments and unrelated string literals.
`document.DecodeImageWithLimit(r, maxBytes)` and raster-only
`document.DecodeRasterImageWithLimit(r, maxBytes)` decode bounded
PNG/JPEG/GIF/WebP streams with a caller-chosen encoded byte cap up to
`MaxEncodedImageBytes` (64 MiB), `document.DecodeSVGImage(ctx, r)` decodes
standalone SVG images under a caller `context.Context`, and
`Document.FontSourceList()` / `Document.FontSources()` expose parsed
`@font-face` descriptors (`Family`, `Weight`, `Style`, `Sources`) for host
pre-fetching into `Options.WebFonts`. Non-fatal rendering notices on
`Result.WarningItems` pair 1:1 with `Result.Warnings` using typed `WarningKind`
values (`WarningSVGSkippedElement`, `WarningDiagramFallback`).

`@supports` and `document.Supports(condition)` use the renderer's bounded
capability evaluator: declaration values reuse layout parsers, selectors use
the CSS selector parser, and boolean conditions support `not`, `and`, and `or`
with parentheses. Invalid conditions are rejected, including under `not`.
Prelude, parentheses, nesting, and rule budgets remain enforced. Unsupported
anchor positioning, container queries, animation, transforms, and masks report
false so fallback branches can apply. This is renderer feature detection, not
a claim of full browser conformance; fixed positioning remains a static
snapshot, and font weights retain the renderer's normal/bold approximation.

`Options.State` supplies host-owned `document.RenderState`. Its `Media` fields
are `ReducedMotion` (`reduce` or `no-preference`), `Hover` (`none` or `hover`,
also used by `any-hover`), and `Scripting` (`none`, `initial-only`, or `enabled`).
Empty/unknown values choose standalone defaults: `reduce`, `none`, and `none`.
These inputs only select CSS branches; they enable no scripts or input devices.
Embedders must pass values consistent with their JavaScript `matchMedia` state.
Color scheme continues to use `Options.ColorScheme`. `RenderState.Active`
supplies an active/pressed element ID so it and its ancestors match `:active`
(synthetic `nthtml-control-N` controls included). Standalone TTY callers can
use `Document.WithRenderState(ctx, state)` before `TTY`/`TTYLayout`; result TTY
methods retain the render options. State changes create immutable snapshots.
`Result.RootStyleProperty(tag, property)` returns a rendered `html` or `body`
element's resolved CSS `display`, `visibility`, `position`, `overflow`
(`overflow-x`, `overflow-y`), `opacity`, `direction`, `font-size`,
`line-height`, `font-weight`, `font-style`, `color`, `background-color`,
`text-align`, `white-space`, or `z-index` value from that frame, and
`Options.InspectIDs` opts specific element IDs into the same per-frame snapshots
via `Result.StyleProperty(id, property)` (empty when unavailable).

`RenderState.OpenPopovers` lists the HTML ids of shown popovers, copied and
bounded by document node/byte limits. Hosts should supply unique serialized ids.
Author attributes cannot create this state. `[popover]` is hidden by default
unless shown or also an open dialog; normal author display rules still cascade.
`:popover-open` matches host-shown popovers; `:open` matches open details/dialogs,
not arbitrary popovers. Shown popovers have an in-flow bordered presentation.
There is no top layer, focus management, light dismissal, modal dialog behavior,
or button activation in the renderer; those belong to the embedding browser.

Non-empty `<details name>` groups initially keep only their first open member,
including non-siblings. Normalization precedes selectors and generated markers.
TTY progress/meter bars share raster value normalization and fit the available
width; missing progress values use a question-mark bar. Meter low/high/optimum
color semantics are not implemented. Live DOM group changes belong to the host.

## Open Collaboration

Run `task ci` before submitting changes. Contributions and feedback are welcome — please follow our [Code of Conduct](./CODE_OF_CONDUCT.md).

- [Report an issue](https://github.com/NimbleTerminal/nthtml/issues)
- [Submit a pull request](https://github.com/NimbleTerminal/nthtml/pulls)

## Acknowledgements

We are very thankful to the [`go-text`](https://github.com/go-text) authors for [`go-text/typesetting`](https://github.com/go-text/typesetting) and [`go-text/render`](https://github.com/go-text/render), to Steven R. Wiley for [`oksvg`](https://github.com/srwiley/oksvg) and [`rasterx`](https://github.com/srwiley/rasterx), and to [`go-mermaid`](https://github.com/zkrebbekx/go-mermaid), [Chroma](https://github.com/alecthomas/chroma), [Charm](https://charm.land), [Kitty](https://sw.kovidgoyal.net/kitty/), and [Ghostty](https://ghostty.org).

## License

Part of the [Nimble Terminal](https://nimbleterminal.dev) family alongside [`ntpicture`](https://github.com/NimbleTerminal/ntpicture), [`ntsvg`](https://github.com/NimbleTerminal/ntsvg), [`ntpdf`](https://github.com/NimbleTerminal/ntpdf), [`nttypeset`](https://github.com/NimbleTerminal/nttypeset), and [`ntvideo`](https://github.com/NimbleTerminal/ntvideo). See [font notices](licenses/fonts/THIRD_PARTY_NOTICES.md) and [diagram dependency notices](licenses/diagrams/README.md).

[MIT License](./LICENSE) — Copyright (c) 2024-2026 [Neomantra Corp](https://www.neomantra.com).

----
Made with :heart: and :fire: by the team behind [Nimble.Markets](https://nimble.markets).
