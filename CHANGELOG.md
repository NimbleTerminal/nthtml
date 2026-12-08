# CHANGELOG

## Unreleased

- Add `Model.SetHTML` and `Model.SetHTMLKeepView`: parse and render in a
  background command with model-owned cancellation and stale-result dropping,
  `RenderedMsg{Owner, Err}` on completion, and background reflow of that content
  when the widget's pixel width changes. `SetResult` and the synchronous
  `ReflowTypeset` path are unchanged.
- Add `ModelOptions.DisableKeys` so hosts with their own key handling can turn
  off the viewer's key bindings while keeping mouse, wheel, and method control.
- Compact the browser demo chrome (`web/index.html`) into a single-row top bar
  with collapsible **Find** and **Tools** drawers, hide redundant single-pane
  headers and mobile resize gutters, and wrap paired equations in
  `examples/demo/documents/math.html` on narrow screens.
- Add untrusted MathML fragments. A host places `<nthtml-fragment name="NAME">`
  in its HTML and passes the MathML separately through `document.ParseWith`
  (`ParseOptions.Fragments`, `MathFragment{MathML, IDPrefix, Display}`) or
  `Model.SetHTMLSource(HTMLSource{HTML, Fragments, KeepView})`; `SetHTML` and
  `SetHTMLKeepView` become shorthands for it. A fragment is parsed on its own
  and accepts only allowlisted MathML presentation elements and layout
  attributes: a disallowed element, malformed structure, an invalid `id` or
  prefix, a forbidden code point (C0 and C1 controls, DEL, bidi embeddings,
  overrides and isolates) or invalid UTF-8 is a `*document.FragmentError`
  (`errors.Is(err, document.ErrFragment)`; limit failures also satisfy
  `document.ErrLimit`), and `class`, `style`, `mathcolor` and other
  non-layout attributes are dropped. Fragment IDs get the caller's prefix and
  appear namespaced in `Sources`, `SourceAt`, `AnchorBounds`, hover and focus,
  and `SourceScope.Fragment` names the fragment; host anchor names may not
  start with a fragment prefix. Everything a fragment paints or can be hit
  through is clipped to its placeholder's padding box, regardless of host
  `overflow`, and the placeholder takes `document.FragmentDefaultPadding`
  (`0.2em`), which does not cover accents over slanted letters. A host that
  hit-tests `Result.Boxes` itself must intersect `Bounds` with `Clip`. In TTY
  output the placeholder adds no cells, and hit testing and focus are by cell
  for fragment elements: `TTYResult.SourceAt`, `TTYResult.AnchorBounds`, the
  TTY `TextIndex` and `Model.SourceAtCell` and TTY focus resolve a fragment ID
  only on the cells of its own text, never on host text sharing its line, and
  the new `TTYResult.AnchorRanges` returns those text ranges (`AnchorRects`
  still holds full-width rows). Fragment text runs own only their own offsets,
  so `TextIndex.SourceAt`, `Model.SelectedSourceID` and
  `Model.ActiveSourceID` never report a fragment ID for neighbouring host text.
  A placeholder inside a Mermaid source (`pre.mermaid`, `div.mermaid`,
  `pre > code.language-mermaid`) or a `select`, `option` or `optgroup`, whose
  text nthtml would draw as a diagram or a control label, is refused with a
  `FragmentError`, and text extraction never reads into a placeholder. A
  fragment's `merror` gets none of its built-in border, background or terminal
  frame and renders as `mrow` unless host CSS styles it. Host `::before` and
  `::after` content on a placeholder no longer changes its display or sizing.
  Math layout of fragment content is bounded per render: past
  `max(500000, Limits.Nodes*50)` element stylings `Render` fails with a
  `FragmentError` wrapping `ErrLimit`. `ExtractTypeset` and `Blocks` carry no
  fragment protections; their `<pre>` code blocks leave fragment text out.
  `Parse` and callers that pass no fragments are unchanged. The element and
  attribute allowlists are listed in the README section "Untrusted MathML
  fragments".
- Speed up MathML layout of deep nesting and long rows: embellished-operator
  and space-like checks walk a subtree once instead of once per enclosing
  level, operator form reads only a row's ends, and math lengths no longer
  allocate a font scratch buffer each. 58 nested `mrow`, `mstyle`, `mpadded`
  or `merror` (1 KB) took up to 18 s and 5 GB of allocation and now take
  about 20 ms and 40 MB; 2,000 operators in one row took minutes and now take
  about 0.1 s. Output is unchanged.
- Fix a panic in TTY layout of a MathML table whose later row has a
  `columnspan` cell overlapping a cell carried down by `rowspan`. The TTY
  placer now checks the whole span before placing a cell, as pixel layout
  does, and the table renders.
- In TTY mode, a `SetHTML`/`SetHTMLSource` page whose TTY layout fails (a
  resource limit, for example) is no longer installed as an empty view with a
  successful `RenderedMsg`: the previous page stays and the error is in both
  `RenderedMsg.Err` and `Err()`. A resize whose TTY layout fails keeps the
  previous lines visible and sets `Err()`.
- TTY layout no longer drops part of a fragment's formula at its own limits
  (math nesting, 8,192 elements per formula, 64 rows and 32 columns of a
  display table): `TTYLayout` and `TTY` fail with a `FragmentError` naming the
  fragment and wrapping `ErrLimit`. Host MathML is unchanged.
- A fragment element that wraps inside a TTY table cell no longer owns the
  text of the other columns and the rules on its lines: `TTYResult.SourceAt`,
  the TTY `TextIndex`, `AnchorBounds`, `AnchorRanges` and TTY focus resolve it
  only on its own cells, with the fragment in any column and with fragments
  side by side.
- A narrow TTY table shown as stacked records no longer repeats a header's
  fragment in every record label: the labels carry the header's host text and
  the formula appears once, in the header. Host MathML headers keep their
  labels.
- In TTY output, a fragment cannot change how a host cell looks: a fragment
  starting with U+0338 does not strike through the host character before it.
  In the model TTY output is built on, grapheme clusters of UAX #29 for Unicode
  17 (`github.com/clipperhouse/uax29`, now a direct dependency) measured by
  `ansi.StringWidth`, a fragment's characters, or where a line breaks, never
  put fragment text in one cluster of a final line with text beside it (host
  text or another fragment's), and no fragment cluster begins with a
  character that joins the one before it. Joins are decided
  with that segmentation on the text as written, the start and end of a line
  counting as a space. Where fragment text would join its neighbour, where it
  starts with a character that occupies no cell, and before any cluster of
  fragment text that begins with a joining character, the fragment gets a
  separator, a space cell of its own that a mark after it is drawn on and that
  a wrap keeps with the cluster it guards; a last character that joins even a
  space (a prepended mark such as U+0D4E) is shown as U+FFFD; host text that
  would join any separator (a combining mark right after the placeholder) gets
  a space of its own. Fragment text drops every control, a character UAX #29
  puts in a cluster of its own whatever follows it, whatever its width
  (U+200E, U+200F, U+061C, U+00AD, unassigned default-ignorables such as
  U+2065), except the invisible operators U+2061-U+2064, which it keeps in
  `Text` and copied text, as the fragment's, in no cell and with no separator
  of their own, as host MathML keeps them; it shows U+2028 and U+2029 as a space and
  zero-width prepended marks (U+0600 and the like) as U+FFFD. A cluster of fragment text that begins
  with a Hangul vowel or final jamo also gets a separator, because terminals
  using the glibc, xterm or VTE wcwidth tables give those no cell. A display
  formula line that starts with a combining character takes its separator in
  the line's indent. Separators are ordinary spaces in `Text`, `TTY()` and
  `ANSI()`, are counted when lines are wrapped, never make a line wider than
  its width (one that cannot fit with its cluster is dropped where the line
  breaks between them), and resolve like the fragment text beside them; a fragment element's cells in `SourceAt`, `AnchorBounds`
  and `AnchorRanges` are those of the clusters starting in its text, the
  separators and spaces of its own text at the start or end of a line
  included. A fragment is never refused for how its text would join a
  neighbour. Formulas whose first and last characters join nothing get no
  separator. The markers TTY layout keeps around fragment text internally do
  not count against the 4 MiB output limit and are bounded on their own, at
  4 MiB of markers, past which TTY layout fails with `ErrLimit` (a
  `FragmentError` naming the fragment being laid out); a page without
  fragments carries none and is bounded by the output limit alone, as
  before. The README section "Grapheme clusters
  in the terminal" states the model and what other terminals can still show.
- TTY wrapping (paragraphs, `pre`, table cells, captions, stacked records)
  no longer breaks a line inside a grapheme cluster: an ASCII character and
  the marks after it, and a cluster split by a style or anchor change, wrap as
  one character. Host MathML such as `<mn>1111</mn><mi>&#x338;</mi>` in a list
  or table cell no longer leaves the mark at the start of the next line, and a
  two-cell cluster that starts with an ASCII character (a keycap) is wrapped
  as one character two cells wide. TTY
  layout also measures table cells and hit-test columns by whole clusters, so
  a spacing mark or the rest of an emoji ZWJ sequence written after a style
  change no longer counts as extra cells and misaligns the row.
- TTY wrapping no longer makes a line wider than its width or writes empty
  lines, for host and fragment text alike: a wrapped line is wider than its
  width only when it is one grapheme cluster wider than the width, or what
  CSS keeps whole (a word under `overflow-wrap: normal`, a line under
  `nowrap` or `pre`). The wrapping adapted from `charmbracelet/x/ansi` wrote a
  hyphen, or the space before one, past the end of a full line; let a hyphen
  carried to the next line make a word longer than the line, which it then
  never broke and preceded with an empty line per character
  (`<p>-aa-aaaaaaaaaaaaaaa</p>` at 3 columns gave 14 empty lines and an
  18-cell line); and wrote an empty line before a cluster wider than the line
  and before a run of spaces at the very start. A table cell holding `a-b-c`
  in a 3-cell column no longer pushes its divider and the next column two
  cells right: it wraps as `a-` / `b-c`. A word a held hyphen made longer than
  the line is now broken between its clusters (outside `overflow-wrap:
  normal`, which keeps words whole), and a fragment separator that a line
  break parts from its cluster is dropped together with the line it was alone
  on. Output that kept within the width and wrote no such empty line is
  unchanged.
- TTY selection, search highlights and copy map text to cells by whole
  grapheme cluster, as TTY layout does, for host and fragment text: they
  counted runes, so in `A🇨🇦xB` a click on the cell of `x` selected the
  flag's second regional indicator and a click on either flag cell selected
  only its first. `TextIndex.Hit` in TTY layout now returns the whole cluster
  on any of its cells, `Range` (and `Selected`) widens a range that ends
  inside a cluster to the cluster, and `Regions` gives a range's clusters'
  cells. A hit on a fragment's separator cell selects only that fragment's
  text. Typeset selection is unchanged.
- A fragment element that owns no TTY cell (an empty `mtext`, an `mspace`,
  only an invisible operator) no longer gets the cell of the host text after
  it as its position: `TTYResult.AnchorBounds` and `TTYResult.Fragment` no
  longer find it, `Anchors` and `AnchorRects` leave it out, and in TTY mode
  `NavigateSource`, `NavigateFragment`, `FocusSource` and `ShowFocusSource`
  return false and move nothing. Host elements keep their positions. In pixel
  layout such an element was already placed only inside its placeholder's
  clip.
- Viewer source focus (`FocusSource`, `ShowFocusSource`) in TTY mode is
  decided, highlighted and scrolled from the TTY layout alone, and in Typeset
  mode from the pixel layout alone. TTY mode consulted pixel bounds first, so
  a fragment whose placeholder host CSS sized to nothing
  (`nthtml-fragment{width:0;height:0;padding:0}`) could not take focus on the
  cells TTY layout showed and attributed to it, and a host element hidden
  only in pixels was refused in the terminal. Switching layout mode now keeps
  source focus only on an element the new mode can focus.
- `typeset.FromResult` and `typeset.FromBoxes` no longer name a host block
  after a fragment element: they took a block's `SourceID` from its first
  identified text box, so `<h2>Equation PH</h2>` with a fragment
  `<mtext id="t">字</mtext>` became a heading "Equation 字" with SourceID
  `f-t`. A box of fragment content now never supplies a fragment element's
  id as a block's `SourceID`; it offers the host id in scope at its
  placeholder, so `<p id="pp">PH</p>` stays a block named `pp`. The new
  `Box.Fragment` field names the fragment a box's content comes from, set
  from the node the box comes from under any host `display`, generated
  content and anonymous boxes on fragment elements and any box whose
  `SourceID` is a fragment element's id included (empty for host boxes, the
  placeholder's and its `::before`/`::after` content included).
  `Document.Blocks` already followed this rule; tests now hold both exports
  to it across the same host contexts.
- Typeset extraction (`ExtractTypeset`, `Blocks`) marks a fragment's text
  in a host block: the new `Span.Fragment` field names the fragment on every
  span of a formula's text, inline in headings, paragraphs, list items, table
  cells and links and in a display formula's text, and is empty on host
  spans; host and fragment text are no longer merged into one span (an
  upright `mtext` in a paragraph had become one span "plain WORD prose"). A
  heading `<h2 id="h">Equation PH</h2>` still shows "Equation x" under
  SourceID `h`, but its spans now tell the host's "Equation" from the
  fragment's "x". Host `::before`/`::after` content on an element inside a
  fragment joins that element's span and is marked as the fragment's. `nttypeset.Span` has no such field, so the `typeset`
  package's output keeps the spans apart without the mark.
- The viewer's focus ring on a fragment element no longer turns outward,
  painting a pixel outside the fragment's clip, when host CSS hides the
  element at the width the page was parsed at (800 pixels) but shows it at
  the render width (`@media (min-width: 500px) { #g1-s { display: none } }`
  rendered at 300 pixels changed 106 pixels outside the clip). Whether the
  focused element is a fragment's is now read from the rendered result's own
  boxes (`Box.Fragment`), not from the parsed document's cascade.
- A TTY limit now fails with a `FragmentError` wrapping `ErrLimit` when the
  page would not have failed without its fragments, naming the fragment that
  owns the most of what the limit counted (the first of equals), whichever
  limit it is: list output (a 300,000-word formula in a styled link in a
  4-column list item), table output, style, link and fragment spans, math
  output, the marker bound and the output limit itself. They had become, or
  had always been, a plain `ErrLimit`. When the host's own content has
  reached the limit, or the page laid out with every fragment replaced by a
  one-letter formula trips a limit too, the error stays plain.
- Source focus follows a resize or reflow: the ring or TTY highlight is taken
  from the new layout, and focus on an element the new layout no longer
  places is dropped. A Typeset reflow left the ring at the old bounds while a
  fragment moved (painting over host content), a TTY resize kept focus on an
  element that was no longer laid out, and a background reflow of
  `SetHTMLSource` content cleared source focus.
- Host text in a block, or a line of one, that has no cells at all (a
  paragraph holding only `&#x301;` or ` &#x600;`) is dropped from TTY output,
  as an empty block is, keeping its anchors; a fragment's cell-less text
  there keeps a line of its own (a mark with its separator, invisible
  operators with no cell). It was put at the end of the line
  before it or the start of the line after, so a host mark after a list item
  or display formula ending in fragment text joined the fragment's character
  (`• X́`). Pages without such blocks are unchanged.
- A host `:has()` no longer looks into a fragment: a placeholder is a leaf to
  relative selectors, so fragment content cannot make a host element (or the
  placeholder) match, nor use up the selector's 64-step allowance before later
  host content. Host selectors that style fragment elements are unchanged.
- A fragment can no longer switch off the host page's `Options.Colors` palette
  by containing or omitting an ID: colour declarations that match only
  fragment elements (or their generated content) still paint there but no
  longer count as the page having author colours.
- A host link's label (`Link.Text` in `Document.Links`, `Result.Links` and
  `TTYResult.Links`) no longer includes fragment text: the label walk stops at
  a placeholder, and a link holding only a formula is labelled with its
  `Href`.
- Typeset extraction (`ExtractTypeset`, `Blocks`) no longer names a host block
  or section after a fragment element: an inline formula's text still joins
  the host heading, paragraph, list item or cell, but its IDs never become
  that block's `SourceID` or a section on it, and an empty formula's ID no
  longer attaches to the next host block. A display formula's own block keeps
  the fragment's IDs.
- A kept-view `SetHTML`/`SetHTMLSource` replacement no longer moves link focus
  to another host link when only a fragment changed (link IDs come from a
  parse-wide counter that fragment nodes advance): focus stays on the link at
  the same position if its `Href` is unchanged, whatever its new ID, and is
  cleared otherwise. `SetResultKeepView` is unchanged.
- Speed up styling of MathML elements with many children whose UA style
  depends on their position (`mmultiscripts`, `msub`, `mfrac`, `semantics` and
  the like): each child's position and whether it follows `mprescripts` are
  recorded once when siblings are linked instead of counted per child. An
  `mmultiscripts` with 9,900 children took about 0.4 s in `TTYLayout` and
  0.6-0.8 s in `Render` and now takes about 0.1 s for both. Output is
  unchanged.
- The viewer's focus ring on an element inside a fragment no longer paints one
  pixel outside the placeholder's clip: it is drawn just inside the element's
  clipped bounds in the raster picture, the Kitty focus patch and the
  host-painted overlay. Rings on host elements and links are unchanged.

## v0.8.0 (2026-12-01)

This release adds native [W3C MathML Core](https://w3c.github.io/mathml-core/)
equation layout across every `nthtml` surface: pixel rasterization backed by
OpenType `MATH` metrics and embedded **STIX Two Math**, a standalone bounded TeX
and `amsmath` to MathML Core compiler (`nimbleterminal.dev/nthtml/latex`),
`nttypeset` block/span bridging, and 2D Unicode cell-grid `TTY` math rendering.

**Adoption:** No existing API was removed or changed incompatibly. MathML renders
out of the box in `document.Render`, `Document.TTY`, `Document.TTYLayout`, and
`typeset.Build`/`RenderResult` using embedded `document.DefaultMathFonts`
(SIL OFL-1.1 STIX Two Math; `+1.36 MB` in `web/app.wasm`). Callers with raw TeX
delimiters can preprocess documents via `latex.Convert` or `latex.ConvertHTML`
(or `-latex` in `cmd/nthtml`). Offline `@font-face` web fonts can be supplied
through `document.Options.WebFonts`.

**Limits:** `latex` compiles a bounded TeX + `amsmath` math subset (`latex.Limits`)
and intentionally omits Turing-complete user macro expansion (`\def`,
`\newcommand`, `\csname`). Non-Core MathML 3 elements (`<menclose>`, `<mfenced>`,
automatic equation line breaking, elementary math) and speech/`intent` evaluation
are outside scope (`intent` and unknown attributes are preserved in the DOM).

- Implement native [W3C MathML Core](https://w3c.github.io/mathml-core/) layout
  (`display: inline math` and `display: block math`) directly inside `document`:
  - HTML5 MathML foreign-content parsing (preserving `intent`, `arg`, and unknown
    attributes), Appendix A UA stylesheet rules, `math-style`, `math-shift`,
    `math-depth`, `font-size: math`, and `text-transform: math-auto`.
  - Pure-Go OpenType `MATH` table reader (`MathConstants`, `MathGlyphInfo`,
    `MathVariants`), bounded `zlib` WOFF 1.0 unpacker (`uint64`-hardened for
    32-bit `GOOS=js GOARCH=wasm`), `@font-face` web fonts via `Options.WebFonts`,
    and embedded SIL OFL-1.1 **STIX Two Math** (`document.DefaultMathFonts`) for
    `font-family: math`.
  - Layout for `<math>`, tokens (`<mi>`, `<mn>`, `<mo>`, `<mtext>`, `<mspace>`,
    `<ms>`), normative Appendix B Operator Dictionary, `<mrow>` operator spacing
    and two-pass vertical stretching, `<mfrac>`, `<msqrt>`/`<mroot>`, scripts and
    limits (`<msub>`, `<msup>`, `<msubsup>`, `<munder>`, `<mover>`,
    `<munderover>`, `<mmultiscripts>`/`<mprescripts>`), `<mpadded>`,
    `<mphantom>`, `<merror>`, and `<mtable>`/`<mtr>`/`<mtd>`.
  - Strip a leading UTF-8 BOM in `document.Parse` per HTML5 §13.2.3.5.
- Add `nimbleterminal.dev/nthtml/latex` to convert a bounded TeX and `amsmath`
  math dialect into canonical W3C MathML Core markup (`latex.Convert`,
  `latex.Write`, `latex.ConvertHTML`, `latex.Options`, `latex.HTMLOptions`) with
  strict input/output resource limits (`latex.Limits`) and optional
  `<semantics><annotation encoding="application/x-tex">` and `<merror>` output.
- Bridge `<math display="block">` and standalone `<math>` elements into
  rasterized `nttypeset.KindImage` blocks (and inline `<math>` into styled
  text spans) in `document.ExtractTypeset` and `nimbleterminal.dev/nthtml/typeset`.
- Add 2D Unicode cell-grid `<math display="block">` and single-line inline `<math>`
  rendering in `Document.TTY` and `Document.TTYLayout` (`document/tty_math.go`,
  `document/testdata/mathml-tty/`) with baseline-aligned fractions, radicals,
  stretchy Appendix B.4 delimiters/integrals, `<mtable>` matrices/`cases`, OSC 8
  links, `#id` anchors, terminal styles, and narrow-width wrap fallback.
- Add `cmd/nthtml -latex` and the `math` gallery demo
  (`examples/demo/documents/math.html`, `examples/demo/previews/math.png`) in
  the terminal viewer and WebAssembly browser gallery.
- Add fuzz targets `FuzzWOFFAndMathFont`, `FuzzConvert`, and `FuzzConvertHTML`
  plus MathML seeds in `FuzzRender`, `FuzzTTYNavigation`, and
  `FuzzBuildWithSources` (`scripts/fuzz.sh`).
- Vendor pinned WPT `mathml/` (618 tests) and `fonts/math/` (81 `.woff` test
  fonts) with `cmd/nthtml-mathml` (`task mathml`): **386 PASS · 56 FAIL · 176
  UNSUPPORTED** across reftests, extracted Chrome box geometry, and crashtests.

## v0.7.1 (2026-11-16)

- Fix malformed UTF-8 and Unicode byte-offset panics while recognizing `var()`
  in `@supports` and CSS variable substitution; use ASCII-insensitive matching
  over the original bytes and retain regression fuzz seeds.
- Run native and WASM CI checks with the published module graph (`GOWORK=off`).

## v0.7.0 (2026-11-13)

This release adds declarative platform rendering and bounded CSS capability
queries, with explicit host-owned presentation state.

- Evaluate bounded `@supports` conditions, including nested rules and fallback
  branches, using shared CSS value parsers and public `document.Supports`.
- Add `document.CSSRuleCount` so hosts can apply stylesheet budgets with the
  renderer's parser, including nesting, layers and supported conditions.
- Add media preferences and open-popover state through `Options.State` and
  immutable `Document.WithRenderState`, across CSS, TTY and typeset paths.
- Hide closed popovers, match `:popover-open` and `:open`, normalize named details
  groups, and render progress/meter bars in TTY output.
- Adopt oksvg v0.1.7 and the rasterx v0.1.1 fork for even-odd SVG holes. Update
  other Go dependencies and the minimum Go version to 1.26.11.
- Pin the WASM-capable Bubble Tea fork so native and browser checks both run
  with `GOWORK=off`.

**Adoption:** Hosts must supply shown popover IDs and their media preferences
through `Options.State`; standalone defaults are reduced motion, no hover and
no scripting. Popovers render in normal flow, without top-layer or modal
semantics. Consumers must retain their own rasterx replacement because Go does
not inherit dependency replacements.

## v0.6.0 (2026-11-10)

This release makes the CSS page renderer hold up on large real-world sites:
modern CSS syntax, grid and flex sizing, inline SVG icons, and budgets that
scale with the page instead of dropping its stylesheets.

**Adoption:** No API was removed. Hosts that paint through Kitty placeholders
should bound their width with `MaxKittyPlaceholderCells`; `document.MaxWidth`
is now 8192 CSS px (was 4096). CSS `:hover` needs the host to pass the pointed
element and enable all-motion mouse reporting.

**Limits:** This is still a subset, not CSS conformance. Transforms other than
an off-canvas translate are ignored, `mask-image` is not applied, line clamps
have no ellipsis, fixed-position boxes do not stay pinned while scrolling, and
logical properties assume horizontal left-to-right writing.

 * **Modern CSS syntax:** CSS Nesting, cascade layers (`@layer`), `light-dark()`,
   logical properties, width range media queries (`width >= 1012px`), `calc()`
   inside media features, and escaped class names such as Tailwind's
   arbitrary-value classes.
 * **Layout:** grid tracks are sized from their items (`auto`, `min-content`,
   `max-content`, `fit-content()`, `fr`), with `justify-self`/`justify-items`;
   nested flex and grid layouts survive blockification; fixed-width side panes
   stay beside flexible columns; `line-height: normal` follows the font size.
 * **Painting:** rounded backgrounds and borders (`border-radius`), hairline
   borders under one pixel, `-webkit-line-clamp` as a height limit, closed
   off-canvas drawers stay closed, and nothing is painted inside
   `visibility: hidden` subtrees.
 * **Inline SVG:** icon-sized SVGs flow in the line under their own budget, take
   CSS `fill`/`stroke` and `currentColor`, and SVG files with an XML declaration
   or plain DOCTYPE are accepted.
 * **Hover and links:** host-driven CSS `:hover`, viewer link hover and pressed
   outlines, and link hits that respect hidden and clipped regions.
 * **Large pages:** rule matching is indexed, and the matching, declaration,
   custom-property and table budgets scale with the page; hosts may request up
   to 32,768 rules. Pages such as github.com and yahoo.com keep their
   stylesheets.
 * **Scaled and wide output:** text painted at 2x and other scales uses the
   layout's glyph positions (no run-together words), the viewer stays within
   the Kitty placeholder grid on very wide terminals, and a host-painted band
   matches the raster size exactly so no kernel resampling is needed.

<details>
<summary>Full change notes</summary>

- Paint text at a scale other than 1 at the layout's glyph positions: each
  glyph is placed at the 1x face's hinted advance times the scale, instead of
  the scaled face's own hinted advances, which differ by up to a pixel per
  glyph and ran words together at 2x ("Humanswill") and drifted 20 px per
  word at 1.5x and 3x. `document.Options.Width` is bounded by the exported
  `MinWidth`/`MaxWidth`.

- Keep a host-painted presentation within the Kitty Unicode-placeholder grid:
  `MaxKittyPlaceholderCells` (297, from the protocol's diacritic table) is
  exported, the viewer presents at most that many columns (a wider band is
  cropped, not refused, so a 300-column terminal no longer shows a blank
  page), and `document.MinWidth`/`document.MaxWidth` (32 and 8192 CSS px,
  up from 4096) bound `Options.Width` so such a terminal at HiDPI cells is
  laid out at its real width. The typeset `View` pads a page shorter than
  the bounds with rows of the canvas colour, so a host's status line stays
  at the bottom of the terminal under a short page.

- Paint no background for an element with `mask-image` (or `-webkit-mask-image`,
  `mask`): the colour is the icon's fill and the mask is not applied, so
  Wikipedia's Codex icons rendered as solid squares.

- Approximate `-webkit-line-clamp: N` (with `display: -webkit-box`, now a
  block) as a maximum height of N lines with hidden overflow, without the
  ellipsis; news cards no longer spill their headlines over the next row.
  A `position: fixed` or `absolute` element whose `transform` translates it
  by at least 100% or 100vw/vh along an axis is treated as off-canvas and
  not painted, so a closed drawer (duckduckgo.com's side menu) no longer
  renders open; transforms are otherwise still ignored.

- Let `line-height: normal` follow a font size the cascade sets (the
  22px-at-16px document ratio) instead of keeping the inherited absolute line
  as a floor. Hacker News' 7pt subtext rows sat in the body's 22px lines, so
  every story took 40% more height than in a browser.

- Scale the selector-matching work cap with the rule budget (1,024 units per
  rule beside the 8 million floor and 800 per node) and the table
  measurement budget to 50 steps per node (was 20). github.com's 27,000
  rules need 22 million units and 200,000 table steps for its repository
  page and lost every stylesheet to "CSS matching work" and "table
  measurement".

- Allow math functions to nest 24 levels (was 8; a nested `calc()` costs
  two). Design-token scales such as `--s4: calc(var(--s3) * var(--ratio))`
  substitute to four or five nested `calc()` calls inside a `clamp()` and
  silently fell back to the default size: fallthrough.fm's heading and body
  type rendered at 32 px and 16 px instead of 49 px and 20 px.

- Accept the XML declaration and a plain DOCTYPE at the top of an SVG image
  (both dropped before rendering); a DOCTYPE with an internal subset and
  other processing instructions are still refused. delta.com's exported
  brand graphics were rejected as "SVG directives are unsupported".

- Apply CSS `fill` and `stroke` to an inline SVG's root before rendering, so
  a Tailwind `fill-white` icon declared with `fill="none"` paints, and
  `fill: currentColor` takes the element's colour; descendants with their
  own paint keep it. yahoo.com's search button showed no magnifier.

- Layer each element's custom properties over its ancestors' scope instead
  of copying the inherited set per element, and scale the
  computed-declaration budget with the node limit (128 per node, floor
  100,000, was 10 per node). Utility frameworks that reset dozens of custom
  properties on every element (yahoo.com's front page copied 1.25 million
  entries for 1,280 elements) previously exceeded the budget and lost all
  their stylesheets.

- Parse CSS Nesting: a style rule may contain nested rules (`& .x`, `> p`,
  bare `.x`, nested `@media`), expanded against each parent selector up to
  the media nesting depth and 64 selectors per level, and the declarations
  after a nested block still belong to the parent. Design tokens declared
  after a nested `.dark { color-scheme: dark }` block were previously lost,
  which left fallthrough.fm without its theme.

- Resolve `light-dark(a, b)` from the preferred scheme (`Options.ColorScheme`)
  or an ancestor's single-valued `color-scheme`, after `var()` substitution
  and before shorthand validation; such stylesheets re-cascade per scheme
  like media queries.

- Map logical properties to their physical sides for horizontal-tb,
  left-to-right writing: `inline-size`, `block-size` and their min/max
  forms, `border-block-*`, `border-inline-*` (with `-width`/`-style`/
  `-color`), `inset-block-*` and `inset-inline-*`.

- Paint a positive border width under one pixel as a hairline instead of
  nothing; honour `justify-self` and `justify-items` for grid items; size
  flexible grid tracks from the leftover space per CSS Grid §12.7.1 (a
  track with a definite minimum keeps it as its base size and `minmax(18rem,
  .82fr)` beside `minmax(0, 1fr)` splits 0.82:1); hide the disclosure
  triangle for `summary { list-style: none }`; close an open `<p>` when a
  block-level start tag follows it, as HTML parsing does.

- Hand the host-painted picture a band of exactly the Kitty raster's size:
  rounding excess (the band is painted at `ceil(Area.Size*Scale)`) is cropped
  as a sub-image and a last band short of the grid is stretched once with a
  bilinear filter. ntpicture passes an equal-sized opaque image through but
  resamples any other size with a kernel scaler whose scratch buffer is 32
  bytes per pixel, hundreds of MiB per frame on a HiDPI full screen.

- Size grid tracks from their items. `auto`, `min-content`, `max-content`,
  `fit-content()` and `minmax(…, auto)` tracks now start at their items'
  min-content width (max-content tracks at their maximum), grow toward their
  maximum when space allows, and only `auto` tracks stretch when no `fr`
  track is present; `fr` tracks keep an automatic minimum of their content.
  Intrinsic measurement of grid containers sums the columns the same way
  (definite minimums such as `minmax(0, auto)` may shrink to that minimum).
  Primer buttons, a three-column grid of icon, label and icon, previously
  measured as their widest child and clipped or overlapped their labels.

- Paint nothing for images and inline SVGs inside `visibility: hidden`
  subtrees (their boxes keep their space, as before); hidden diagrams are not
  rendered at all and spend no budget. GitHub's closed mega-menu panels used to
  leak their icons onto the page.

- Lay out icon-sized inline SVGs as inline replaced boxes and budget them
  separately. An SVG that declares a size of at most 48×48 px (GitHub pages
  carry well over a hundred 16 px octicons) flows with its text like an
  inline-block instead of breaking the line, counts against its own cap of
  1,024 per render plus the shared pixel budget, and degrades to a blank
  spacer of its own size past that cap. CSS `inline-block`/`inline-flex`/
  `inline-grid` SVGs of any size also stay in the line. Full-size diagrams keep
  the 32-per-render count, and an SVG with only a `viewBox` still counts as a
  diagram.

- Size non-replaced, non-table boxes with an absolute `width` at exactly that
  width when measuring intrinsic contributions, so a fixed-width side pane
  wrapping long text stays beside a `flex: 1 1 0` main column instead of
  wrapping below it (GitHub repository sidebar). Tables, cells and replaced
  elements keep their existing minimum-width semantics.

- Retain up to 4,096 custom properties per computed environment (was 2,048)
  so pages whose theme tokens exceed the old cap still resolve component
  variables declared further down the tree; the per-document computed-entry
  budget still applies.

- Accept `calc()`/`min()`/`max()` values inside width media features
  (`(width <= calc(48rem - .02px))`), nesting parentheses at most three deep;
  deeper or malformed expressions remain nonmatching.

- Keep `flex: 1 1 0` items in a column flex container at least as tall as
  their content (min-height: auto) unless they clip overflow, so narrow page
  layouts no longer draw later panes over the main column.

- Clip one line of alt text to a missing image's fixed box (flex item or
  block) when the text is wider than the box, instead of stacking characters
  and growing the line; inline and unsized images keep flowing their alt text.

- Support host-supplied CSS `:hover` state on the pointed element and ancestors,
  including compound, relational and pseudo-element selectors. Recompute on
  immutable clones so concurrent paints and other hover states remain isolated.

- Add viewer-owned link hover (cyan) and pressed (amber) outlines, preserving
  keyboard focus and drag selection. Kitty uses its bounded focus patch without
  repainting the base band; text mode uses reverse video. Hosts must enable
  all-motion mouse reporting for hover. This does not evaluate CSS hover/active
  selectors or dispatch DOM pointer events.

- Evaluate width media ranges (`width >= 1012px`, reversed comparisons and
  same-direction chained bounds) with fractional breakpoints. Restore desktop
  horizontal headers and closed mobile menus; malformed/unsupported ranges
  remain nonmatching, including under negation.

- Reuse intrinsic widths within each layout using a 2,048-entry cache keyed
  by node, basis and style; retain the existing measurement-work ceiling.

- Honor flex/grid display on list containers instead of forcing vertical list
  layout, restoring horizontal component navigation.

- Parse bounded CSS cascade layers with document-wide named/anonymous/nested
  ordering, conditional media ordering, reversed important precedence and
  inline-style priority. Preserve rule/work gates; cap layers at 256 and layer
  declarations at 4,096. Raise the opt-in maximum rule count to 32,768 to admit
  large component stylesheets whose layer blocks were previously skipped.

- Exclude CSS visibility-hidden boxes from link/source hits, keyboard link
  regions and text search; retain visible descendants and transparent links.
  Clip link hit and focus regions to overflow bounds.

- Retain up to 1,024 declarations per rule and 2,048 custom properties per
  computed environment so large theme blocks retain foreground colors
  (raised to 4,096 above).
- Preserve decorative aria-hidden SVG fallback height without emitting labels.
- Treat fixed-position boxes as root-positioned document snapshots outside
  normal flow; they do not remain pinned during viewport scrolling.

- Extend indexed CSS matching to root and positive functional selectors, and
  skip rules with required subject/ancestor keys absent throughout the document.
  Preserve full-scan cascade results and the matching-work ceiling.
- Permit hosts to request up to 16,384 CSS rules (default remains 256).
- Fix recursive intrinsic sizing of anonymous text children in nested flexboxes.

- Index CSS rules by necessary rightmost-subject ID/class/attribute/tag keys,
  preserving source order, specificity, pseudo-elements and media behavior.
  Charge matching work only for candidate rules without raising its ceiling.
- Charge inherited custom-property environments only when a local declaration
  allocates a copy. Shared inherited maps no longer exhaust the computed-entry
  budget on large styled pages; local copies remain bounded.

- Measure nested flex rows using their child widths and gaps, and use intrinsic
  SVG icon dimensions instead of a generic diagram width. Footer links and
  icon-bearing slogans no longer wrap despite sufficient available space.
- Resolve embedded SVG `currentColor` paint attributes and inline paint styles
  from the surrounding HTML color and local SVG color overrides, preserving
  identifiers/references and existing diagram resource gates.

- Match escaped CSS class/ID identifiers, including Tailwind arbitrary-value
  classes, with bounded Unicode escape decoding and escape-aware rule scanning.
- Preserve nested flex/grid layouts when blockifying flex and grid items, fixing
  rows whose labels and links should be separated by `justify-content`.
- Paint rounded block backgrounds and uniform solid borders with `border-radius`
  shorthand/longhands, elliptical/percentage radii, and viewport-local masks.
  Curved nonuniform/dashed borders and rounded descendant clipping remain outside
  the supported subset. Add a colored-row fixture and pixel/cascade/band tests.

</details>

## v0.5.0 (2026-11-06)

This release improves CSS style and content preservation in the shared
HTML-to-nttypeset reading path, with independent Chromium probes and a documented
subset roadmap.

**Adoption:** Upgrade to this version to receive the fixes through `typeset.Build`,
`BuildWithSources` and `BuildChunked`. The bridge now uses published nttypeset
v0.3.0. Eligible tables automatically carry per-cell styles; existing CSS page
rendering and host-painted viewport APIs remain available. This release does not
switch any host's renderer.

**Limits:** This is not full HTML/CSS conformance. Styled tables must be rectangular,
without spans or nested block structure, top-aligned, with uniform cell font
size, separate borders, zero border spacing and transparent/opaque cell
backgrounds. Only solid cell borders are supported. Other tables retain the existing permissive reading fallback.
Column sizing, margin collapsing, percentage image caps and very tight line
heights remain gaps. See [the supported scope and migration gate](docs/typeset-subset.md).

 * Preserve cell padding, backgrounds, per-side solid borders and horizontal
   alignment on supported tables, including empty cells and single-row grids,
   in complete and chunked typesetting.
 * Honor CSS font weight in headings and table cells, including inline overrides;
   ordinary cells in header groups are no longer forced bold. Uncolored headings
   use the document text color instead of an automatic accent.
 * Preserve inherited heading line heights and explicit/inherited preformatted
   line spacing. Retain explicit vertical margins on preformatted blocks, list
   containers and simple list items, including zero and small item margins.
 * Remove extra reading-mode spacing inside bordered headings and paragraphs;
   explicitly declaring zero padding no longer changes their layout.
 * Apply positive absolute image `max-width` and `max-height` caps while retaining
   aspect ratio. Preserve standalone image-only runs between blocks and respect
   `display:none` on images and enclosing links.
 * Keep paragraph, link and image fragment IDs together on image-only blocks,
   including chunked navigation and alt-text fallback.
 * Add a separate typeset-vs-Chromium differential report and reviewed status
   baseline, plus focused CSS paint/style probes. Unsupported prerequisites and
   incomplete measurements remain explicit; native-renderer results are separate.

## v0.4.0 (2026-11-05)

This release adds opt-in CSS-preserving viewport painting without a resident whole-page raster.

**Adoption:** Existing viewers retain their behavior. Hosts opt in with `ModelOptions.HostPainted`, render with `NoImage`, and install the layout plus its first painted band atomically with `SetPaintedResult`. Use automatic paint scale (`Scale: 0`). Route subsequent `PaintRequest` messages through a serial worker with one reusable `document.Painter` per layout revision, deadlines, and cancellation. See the [integration contract](docs/host-painted.md).

**Limits:** DOM and CSS layout remain eager and bounded. Host-painted mode supports width fit, retains the existing zoom range, and requires immutable results/assets. Production CJK font throughput still needs host benchmarking before ntbrowser rollout. This release does not itself enable the new path in ntbrowser.

 * Fix host-painted TTY frame replacement, reconcile stale install geometry, retain sub-row pan input, and resize retained bands while new column geometry is painting. Initial plans now use automatic paint scale in the integration guide and example.

 * Add opt-in host-painted CSS viewports: atomic layout/first-band installation, cancellable revisioned paint requests, bounded band overlays, global hit-testing, and stable Kitty transport. Existing viewer APIs keep their behavior.
 * Add reusable `document.Painter` with bounded font caches and a y-bucketed display-operation index. See [the host integration contract](docs/host-painted.md) for ownership, worker scheduling, limits, and ntbrowser adoption.

## v0.3.0 (2026-11-05)

This release adds bounded, lazy HTML-to-nttypeset chunks for long documents and conversation histories.

**Adoption:** Existing `Build` and `BuildWithSources` callers need no changes. To opt in, use `typeset.BuildChunked` with `Engine.NewChunked` / `At`, resolve fragments with `ChunkRange`, and retain the chunk index alongside selections and anchors. `ChunkWithSources` returns a chunk-local source map.

**Limits:** Parsing remains whole-document. Oversized indivisible units return errors without truncation; ancestor section decoration repeats across chunks, and hosts manage cross-chunk selection. This does not change ntbrowser's separate CSS renderer or its long-page limits.

 * Upgrade `nttypeset` to `v0.2.0` and add opt-in `typeset.BuildChunked`, implementing its `ChunkSource` contract with lazy semantic subtree extraction/highlighting, bounded assets and source indexes, and chunk-local source maps. Existing complete-document adapters remain unchanged.

 * Preserve fragment navigation, inherited styles, sections, links, images, and stable source IDs across chunks. Add coverage for 33,000-message histories, distant access, cache eviction, cancellation, oversized units, asset bounds, and compatibility with the complete-document adapter.

## v0.2.3 (2026-11-05)

 * Upgrade `nttypeset` to `v0.1.9`, `ntfonts` to `v0.3.1`, `ntpicture` to `v0.1.5`, `ntsvg` to `v0.6.0`, and indirect dependency `terminfo` to `v1.3.1`.

 * Use upstream Bubble Tea for native builds and isolate the WASM-capable fork in `wasm.work`. Browser build scripts, tasks, and CI select this workspace automatically. Manual browser builds must set `GOWORK="$PWD/wasm.work"`; downstream WASM applications still need their own fork replacement.

 * Expand fuzz coverage for TTY search and selection, SVG sanitization, and HTML-to-nttypeset source mapping alongside HTML rendering. Add configurable `task fuzz` campaigns and run each target for 10 seconds with two workers in CI. Include the `typeset` package in WASM tests.

## v0.2.2 (2026-10-31)

 * Upgrade `nttypeset` to `v0.1.8` and `ntfonts` to `v0.2.1` for source fallback family support.

 * Preserve page scale and letterbox background pixels in Kitty focus overlays at the top, bottom, left, and right edges. Focus patches now render complete destination cells instead of stretching a clipped source region, for both link and source focus.

## v0.2.1 (2026-10-31)

 * Add `Model.ShowFocusSource(id)` to reapply source focus without changing scroll, selection, or search after a frame replacement. `FocusSource` now scrolls only when the element is not fully visible, in both Typeset and TTY modes.

 * Add `Model.FocusSource(id)` to highlight and scroll to any element using its source boxes and text runs. Source and link focus share the existing raster ring and are mutually exclusive. TTY source text runs use reverse video; elements without mapped TTY text have no visible highlight. An empty ID clears focus, unknown IDs leave the view unchanged, and both result setters clear source focus for hosts to reapply.

## v0.2.0 (2026-10-31)

This minor release expands HTML element rendering, adds styled TTY output and coverage-aware font fallback, and improves SVG rendering and viewer navigation.

**Migration:** `task build` now produces the terminal demo at `bin/nthtml-demo`; update scripts that invoke `bin/demo`. The HTML-to-PNG CLI remains `bin/nthtml`.

 * Default nested unordered-list markers to circle at the second level and square at deeper levels, counting enclosing lists through intervening elements. Preserve author styles, inherited author values, and HTML `type` overrides consistently in raster, TTY, Blocks, and ExtractTypeset output.

 * Default buttons, selects, and button-like inputs to `box-sizing: border-box`, while preserving author overrides and content-box text inputs. Explicit control heights now include padding and borders, preventing sprite backgrounds from exposing adjacent rows.

 * Use finer viewer zoom steps: each step increases magnification by about 19%, and four steps double it. Rename the terminal demo binary produced by `task build` to `bin/nthtml-demo`.

 * Skip and cache oversized fallback faces (over 4 MiB) without stopping later candidates. The shared 16 MiB total, lookup, and face-count budgets still stop further loads; primary face limits still return ErrLimit.

 * Add Model.SetTypesetFit with width/scroll and whole-page contain modes, preserving text-index navigation, search, and selection. The TTY comparison demo toggles the Typeset fit with f and shows the active mode in its header.

 * Add CSS foreground/background colors and bold/italic/underline/strikethrough to TTY ANSI output, with plain-text style spans, inherited backgrounds, safe OSC 8/highlight composition, explicit color profiles, and a side-by-side Typeset/TTY demo. Plain text, source mappings, and search/selection coordinates remain escape-free. See docs/tty-styling.md.

 * Use one cached, source-aware fallback path without redundant bundled lookups. Try configured bundled text families after symbol fallback and before Go/Go Mono, preserving primary faces and run variants. Serif/sans order follows the primary face; monospace runs try the configured monospace face then Iosevka. Default Vietnamese, currency, and monospace box drawing now use the widened ntfonts coverage within existing font budgets.

 * Upgrade `ntfonts` to `v0.2.0` for expanded text coverage and bundled Noto symbol fallback. Hosts can continue to opt into the separate CJK module through Options.FallbackFaces.

 * Add coverage-aware raster font fallback: remaining CSS families, host-supplied Options.FallbackFaces, ntfonts.Fallbacks(), then Go/Go Mono. Missing variants try Regular; combining marks stay with their base. Layout, ink bounds, and repaint share the selected face runs and the primary baseline.
 * Add Result.MissingGlyphs for characters lacking glyphs after fallback, without status-line warnings. Coverage and run-split caches are render-local and bounded; fallback font loads share the 128-face, 64-family, and font-byte budgets and degrade gracefully on exhaustion. TTY and text export retain their original text.

 * Preserve embedded-element geometry with bordered inline placeholders for sized iframe/video/canvas/object/embed elements and audio controls. Hide unsized audio without controls, suppress sized fallback content, and never load embedded resources.

 * Draw attribute-driven inputs, password masks, checkbox/radio states, buttons, selected options, clipped textareas, fieldset frames/legends, and progress/meter bars. Author CSS overrides the defaults. Controls expose whole-control bounds in existing Result.Boxes with Tag and SourceID (no dedicated Controls slice); Document.Sources includes generated nthtml-control-N IDs for controls without an HTML id. No editing state or resource fetching is added.

 * Render closed details with only the first summary, disclosure markers and a default summary; hide closed dialogs and give open dialogs a padded border.

 * Add phrasing font and decoration defaults, nested curly quotes through generated content, and inline parenthesized ruby annotations (with rp hidden). Abbreviations use a plain underline.

 * Honor the hidden attribute at UA priority, except hidden=until-found; author display overrides it.

 * Default unknown and phrasing elements to inline, with explicit HTML block and non-rendering defaults; author display declarations still win.

 * Upgrade `ntsvg` to `v0.5.5`, `ntpicture` to `v0.1.4`, `nttypeset` to `v0.1.7`, and `oksvg` to `v0.1.6` for SVG image support and rendering fixes, including rounded SVG rectangles with only `rx` or `ry` specified. Update indirect dependencies `regexp2/v2` to `v2.12.0` and `terminfo` to `v1.3.0`.

 * Fix Kitty band coordinates for `CellToDocument`, link hit-testing, source lookup, and mouse selection across band transitions, zoom, and letterboxing. Add `Model.DocumentViewport()` for the visible document-pixel bounds. Clarify that `SetResultKeepView` clears selection and active mouse drags while preserving scroll, zoom, search, and link focus.

 * Add opt-in SVG raster images through `Options.SVGImages` (or `DefaultDiagramRenderer.Images`), with explicit decoded-resource allowlists, bounded dimensions, transforms, opacity, aspect-ratio fitting/cropping, and `svg-image` source discovery. No implicit resource loading.

 * Render supported inline SVG content while skipping unsupported subtrees, with per-element warnings and unchanged safety limits.

## v0.1.2 (2026-10-28)

 * **Banded Kitty virtual-placement scrolling & focus-ring overlay (`Model`)**:
   * Size Kitty virtual placements to the typeset page height in cells (in bands of up to 283 rows with half-viewport hysteresis) and scroll within a band via `Picture.SetViewport` (`0` bytes of Kitty APC traffic per keypress).
   * Slice page bands via zero-copy `SubImage` views so `ntpicture` `v0.1.2` `FrameEdits` dirty-rectangle updates (`a=f,r=1,X=1`) apply to in-place band updates (`SetResultKeepView`, search highlights, and selection) and unchanged updates emit `0` bytes.
   * Render the active link focus ring in a separate transparent `1×2` cell `ntpicture.Picture` (`z=1`) spliced over `Picture.View()` so `Tab` / `Shift+Tab` link cycling updates without re-encoding or re-uploading the page band.
   * Add `Model.SetResultKeepView` (preserving scroll, pan, zoom, search state, and focused link across re-renders; selection is cleared) and `Model.CellToDocument` (viewport-aware terminal cell to document CSS pixel mapping).
 * **Dependency upgrades**:
   * Upgrade `nimbleterminal.dev/ntpicture` to `v0.1.2`, `nimbleterminal.dev/nttypeset` to `v0.1.6`, `nimbleterminal.dev/ntsvg` to `v0.5.3`, `charm.land/bubbletea/v2` to `v2.1.1` (and matching WASM Bubble Tea pin), `github.com/NimbleMarkets/oksvg` to `v0.1.3`, and pin `github.com/srwiley/rasterx` to `github.com/neomantra/rasterx v0.1.0`.
 * **Link anchor element tracking (`Link.Anchor`)**:
   * Expose `Link.Anchor *html.Node` on `document.Link` and `nthtml.Link` and preserve clickable link hit regions for `<a href>` elements wrapping empty-`alt` images with explicit dimensions.
 * **CSS custom properties & `prefers-color-scheme`**:
   * Support `--*` custom property declarations with cascade inheritance, `var(--name, fallback)` substitution (cycle-safe up to depth 16), and `@media (prefers-color-scheme: light | dark)` via `Options.ColorScheme` (`ColorSchemeLight`, `ColorSchemeDark`).
 * **Functional (`:is`, `:where`, `:has`, `:not`) & state pseudo-classes**:
   * Support forgiving `:is(...)` (taking maximum matched argument specificity) and `:where(...)` (zero specificity), selector-list `:not(s1, s2, ...)`, bounded `:has(...)` (including `>`, `+`, `~` relative selectors), and state pseudo-classes (`:checked`, `:disabled`, `:enabled`, `:required`, `:optional`, `:read-only`, `:read-write`).
 * **CSS math functions, viewport units, `opacity`, `aspect-ratio`, & `object-fit`**:
   * Support `calc(...)`, `min(...)`, `max(...)`, and `clamp(...)` over lengths and percentages; viewport units (`vw`, `vh`, `vmin`, `vmax`) against `Options.Width × Options.Height`; element/subtree `opacity` (`0..1`); `aspect-ratio: <w> / <h> | <n> | auto`; and `object-fit: fill | contain | cover | none | scale-down` on `<img>` and `<svg>`.
 * **CSS Grid layout (`display: grid | inline-grid`)**:
   * Support `display: grid` and `display: inline-grid` with `grid-template-columns` (`px`, `%`, `em`/`rem`, `fr`, `auto`, `minmax(min, max)`, `repeat(N, ...)`), `grid-column` / `grid-column-start` / `grid-column-end` (`span N`, `start / end`), and row/column `gap`.
 * **Background images, CSS gradients, & background sizing/positioning**:
   * Support `background-image` (`url(...)` via `Options.Images`, `linear-gradient(...)`, `radial-gradient(...)`) and `background` shorthand extraction along with `background-size` (`auto`, `cover`, `contain`, explicit lengths/percentages), `background-position`, and `background-repeat` (`repeat`, `repeat-x`, `repeat-y`, `no-repeat`).

## v0.1.1 (2026-10-26)

 * **CSS at-rules & `@media` queries**:
   * Skip statement at-rules (`@import`, `@charset`, `@namespace`) up to `;` and non-`@media` block at-rules (`@font-face`, `@keyframes`, `@supports`, `@layer`, `@page`) with brace matching (`@supports` bodies are skipped, not evaluated).
   * Parse nested `@media` blocks (up to depth 8, 1,024-byte prelude) and evaluate media query lists (`screen`, `all`, `not`, `only`, `and`, `,`, and `width`/`min-width`/`max-width` in supported CSS length units) at render and TTY layout time (`columns * 10` px in TTY mode) while counting all parsed rules against `Limits.Rules`.
 * **Dynamic pseudo-classes in selector lists**:
   * Accept `:visited`, `:hover`, `:active`, and `:focus` (without arguments) in selector parsing so they never match without dropping the rest of a comma-separated selector list.
 * **HTML presentational attributes**:
   * Map HTML Standard (§15.3) presentational hints below author CSS rules (including specificity `0,0,0`): `bgcolor` (including legacy hex without `#`), `align`, `valign`, `cellpadding`, `cellspacing`, `width`/`height` on `table`/`td`/`th`/`tr`, `border="N"` on `table`, `<center>`, `<font color/size/face>`, and `<body text/link>`.
 * **Images with empty or missing `alt`**:
   * Omit `[image: ]` fallback text across native, TTY, and `typeset` routes when `alt` is empty or absent; reserve an empty `width`×`height` box when both dimension attributes are present so spacer images work in layout.
 * **Inline whitespace, kerning, & link regions**:
   * Measure whole words with OpenType kerning, collapse whitespace across inline element boundaries without extending link/underline styles into trailing spaces, and merge contiguous link hit regions on a line.
 * **CSS layout expansion & WPT conformance (`187 PASS · 0 FAIL`)**:
   * Support `visibility: visible | hidden | collapse`, `border-style: hidden`, `line-height: normal` and `font` shorthand `/line-height`, CSS-wide keywords (`inherit`, `initial`, `unset`), and collapsed table border conflict resolution, advancing the pinned 200-test WPT baseline from 177 to **187 PASS · 0 FAIL**.
 * **Canvas background, section styling, source anchors, & `nttypeset` bridge**:
   * Propagate root/body backgrounds to the canvas (`Result.Background()`).
   * Preserve nested container section backgrounds, padding, borders, and source-element anchor mappings (`Document.Sources`, `Document.ParentID`, `Document.RootID`, `Result.SourceAt`, `TTYResult.SourceAt`, `Model.NavigateSource`, `Model.ActiveSourceID`, `Document.ExtractTypeset`, `typeset.BuildWithSources`, `typeset.RenderResult`, and `cmd/nthtml -mode typeset`), including layout-table container decomposition and presentational attributes.
 * **Chromium differential conformance harness (`task differential`)**:
   * Add an optional offline headless-Chromium differential harness (`internal/conformance`, `cmd/nthtml-differential`) comparing `nthtml` `Result.Boxes` geometry, document dimensions, and `800×600` screenshots against Chromium `getBoundingClientRect()` across 20 representative WPT fixtures (`artifacts/differential/index.html` and `report.json`).

## v0.1.0 (2026-10-25)

 * Initial release of `nimbleterminal.dev/nthtml`: a bounded, pure-Go (`CGO_ENABLED=0`) HTML + CSS document renderer and Bubble Tea v2 viewer for native terminals and WebAssembly (`js/wasm`).
 * **Dual rendering modes**:
   * **Typeset**: pixel layout and rasterization (`document.Render`, `Result.Image`, `Result.Paint`) presented in terminals via `ntpicture` (Kitty graphics with half-block glyph fallback) and in browsers on `<canvas>`.
   * **TTY**: terminal-cell document layout (`Document.TTYLayout`, `Document.TTY`) with wrapped Unicode tables, lists, headings, code blocks, and OSC 8 hyperlinks.
 * **Tiled & high-DPI rendering (`Options.NoImage`, `Result.Paint`, `Result.Bounds`, `Result.PageBreak`)**:
   * Lay out long documents without allocating a full-page image (`Limits.LayoutHeight` defaults to 262,144 CSS px and can be raised up to 1,048,576 px via `MaxLimits`), and paint arbitrary viewport bands at 1/16× to 16× device scale.
   * Configurable `Limits` (raisable up to `MaxLimits`: 16 MiB input, 200,000 nodes, 4,096 CSS rules), `Options.FontFamilies` (`Default`, `Serif`, `SansSerif`, `Monospace`), and `Options.Colors` (`Background`, `Text`, `Link` fallback for unstyled pages).
 * **HTML & CSS subset**:
   * Selectors: tag, `.class`, `#id`, `*`, `[attr]` (`=`, `~=`, `|=`, `^=`, `$=`, `*=`, `i`), compound, descendant, child (`>`), adjacent/general sibling (`+`, `~`), structural pseudo-classes (`:root`, `:first-child`, `:last-child`, `:only-child`, `:empty`, `:nth-child`, `:not`), and bounded `::before`, `::after`, and `::first-line` pseudo-elements.
   * Box model & layout: `margin` (including negative margins and vertical margin collapse), `padding`, per-side `border` (`solid`, `dashed`, `dotted`, `double`, `hidden`, `none`), `box-sizing`, `width`/`height` + `min-*`/`max-*`, `display: block | inline | inline-block | flex | table | none`, `overflow: hidden`, `text-overflow: ellipsis`, `position: relative | absolute` with integer `z-index`, and `float: left | right` + `clear`.
   * Typography, tables, & media: embedded `ntfonts` (`Options.Fonts`, `document.MinimalFonts`), `font` shorthand, `line-height`, `word-spacing`, `letter-spacing`, `text-indent`, `text-transform`, `font-variant: small-caps`, `text-align: left | right | center | justify`, `white-space`, `overflow-wrap`, content-sized tables (`colspan`, `rowspan`, `colgroup`/`col`, `border-collapse`, `border-spacing`, `caption-side`), allowlisted `Options.Images`, and pure-Go inline `<svg>` + Mermaid diagrams via `ntsvg`.
 * **Navigation, search, & per-character selection**:
   * Local `#fragment` anchors, case-insensitive whitespace-collapsing `TextIndex.Search`, per-character `TextIndex.Hit` and `TextIndex.Regions` (`TextRun.CharX`) in both Typeset and TTY modes, and OSC 52 / browser clipboard copy.
 * **Ecosystem & conformance**:
   * Optional `nimbleterminal.dev/nthtml/typeset` adapter (`typeset.Build`, `typeset.FromResult`, `typeset.Raster`) bridging into `nttypeset.Document`, plus `nthtml.NewWithOptions` (`ReflowTypeset`, multi-widget Kitty sessions/placements).
   * Pinned offline Web Platform Tests (WPT) conformance suite (`task conformance -- -strict`: **177 PASS · 0 FAIL** across all runnable visual reference tests) and 10 live WebAssembly demos hosted on GitHub Pages.
