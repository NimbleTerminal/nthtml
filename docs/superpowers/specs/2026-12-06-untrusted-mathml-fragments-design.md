# Untrusted MathML fragments

Date: 2026-12-06. Size: project.

## Intent

A host app (JackSpratsLean) shows proof bundles that contain MathML it did
not write. Today it splices that MathML into the same HTML string as its own
viewer chrome. Two things went wrong:

- **Badge spoof.** Bundle content could use the viewer's CSS classes and so
  look like a host-drawn badge.
- **Highlight collision.** Two bundles using the same element ID collided:
  `Sources()` keeps only the first of a duplicate ID, so highlight and focus
  landed on the wrong sub-expression. The host works around this with its own
  `namespaceMathIDs` string rewriting.

Both come from the host having to get string splicing right. nthtml should
own the boundary: the host hands over untrusted MathML separately, and nthtml
guarantees what that content can and cannot do.

## Goals

- A host can embed untrusted MathML at a named placeholder without the
  fragment source ever passing through the host document's tokenizer.
- A fragment brings **no styling of its own**: no `class`, no `style`, no
  `<style>`, no `mathcolor`, `mathbackground` or `mathsize`, no links.
- A fragment contains **MathML only**, from an allowlist.
- **Host CSS still applies inside a fragment.** The host highlights changed
  sub-expressions with its own rules targeting element IDs inside the bundle
  MathML; tag, attribute and descendant selectors work too.
- **IDs are namespaced per fragment and round-trip.** The namespaced ID is
  the one string used everywhere: host CSS, `Sources()`, `SourceAt`,
  `Model.SourceAtCell`, `Model.ShowFocusSource`/`FocusSource`,
  `NavigateSource`, `AnchorBounds`, `Options.HoverSource`.
- A fragment is shown exactly as supplied or not at all: nthtml never
  silently changes the mathematics.
- A fragment cannot paint, or be hit-tested, outside its placeholder's box.
- Fragment text cannot inject terminal control sequences, and cannot reorder
  or restyle text outside itself. (A fragment may still order its own text:
  `dir` and the directional marks are legitimate in mathematics.)
- The host decides inline versus block display per fragment.
- The viewer `Model` accepts fragments.

## Non-goals

- Untrusted general HTML or SVG fragments.
- Fragment-scoped styles (a fragment carrying its own safe CSS).
- Fragments through entry points that parse HTML themselves and are not
  listed under Design (`document.Render`, the `typeset` package builders,
  `latex.ConvertHTML`, `cmd/nthtml`, the web demo).
- Stopping a fragment from *saying* something misleading in text. A fragment
  may contain the characters "✓ verified"; it just cannot look like host
  chrome.
- Clamping individual MathML length attributes. Existing `Limits` still bound
  the document; a hostile fragment can make a render fail on limits, and the
  host handles that error as it does today. A fragment still controls the
  size of its own content (a huge `mpadded` height); hosts bound that by
  sizing the placeholder with CSS, see Clipping.
- A lenient mode that drops disallowed elements and renders the rest.
- Wrapping a fragment's formula across lines in pixel layout. Inline math is
  one unbreakable box in nthtml today (checked: an 81-token inline formula
  has the same height at 800px and 200px), so fragments lose nothing.
- Telling the host that its own `max-width`/`max-height` cut a formula (a
  per-fragment "was clipped" flag on the result). Worth doing; follows later.

## Anti-goals

- Any path by which fragment bytes influence how the *host* part of the
  document is parsed or styled (closing a wrapper, opening a `<style>`,
  changing host node structure).
- A fragment node that carries `class` or `style`, or any element outside the
  allowlist, reaching the tree.
- A displayed formula that differs from the supplied one because nthtml
  removed an element (a dropped child changes `msub`/`mfrac` arity and so the
  meaning). In a proof viewer that is worse than a blank pane.
- Hover or click on host chrome resolving to a fragment ID.
- Two fragments, or a fragment and the host document, sharing an ID.
- Any behaviour change for callers that pass no fragments. `Parse` keeps its
  signature and semantics.

## Constraints

- Host rules can only match fragment nodes if the fragment is in the tree
  before the cascade. `Parse` runs before `Options` exist, so fragments are a
  parse-time input.
- IDs are read from `node.attrs["id"]` throughout (`anchorName`, selectors,
  rule index, hover, TTY math, typeset). Rewriting the attribute on the node
  at parse time makes every consumer see the namespaced ID with no further
  change.
- MathML has HTML integration points (`mtext`, `annotation-xml`) through
  which the normal parser admits HTML and SVG. The fragment path must not use
  that logic.
- `Document` stays immutable and safe for concurrent rendering.
- `SetHTML` is merged but unreleased, so its signature may change.

## Approaches

- **A. Placeholder filled by the parser.** Picked by Evan. The host writes a
  placeholder element and passes fragments separately; the parser sanitizes
  each fragment, prefixes its IDs and attaches the nodes at the placeholder,
  marked as fragment content. The boundary is structural: it does not depend
  on the host remembering a step, and the mark enables clipping.
- **B. Sanitizer function only** (`SanitizeMathML(src, prefix)` returning a
  string the host concatenates). Much smaller, but the boundary exists only if
  the host calls it every time, and the tree has no record of what was
  untrusted, so no clipping.
- **Dropped: render each fragment separately and composite as an image.**
  Complete isolation, but host CSS could not reach inside, which breaks
  changed-sub-expression highlighting.

Content scope, also Evan's pick: **MathML only**, over "any HTML minus
styling" (`<svg>`, `<button>`, `<mark>`, `<h1>`, `<table bgcolor>` and links
can each imitate chrome without a style attribute).

## Design

### API (package `document`)

```go
// MathFragment is untrusted MathML embedded at a placeholder.
// (Not "Fragment": document.Fragment is already the #anchor decoder.)
type MathFragment struct {
    MathML   string // source; must contain exactly one top-level <math> element
    IDPrefix string // prepended to every id inside the fragment
    Display  string // "" keeps the source's display attribute; "inline" or "block" overrides it
}

type ParseOptions struct {
    Limits    Limits
    Fragments map[string]MathFragment // keyed by placeholder name
}

func ParseWith(ctx context.Context, r io.Reader, o ParseOptions) (*Document, error)

var ErrFragment = errors.New("nthtml: invalid fragment")

// FragmentError reports which placeholder a failure belongs to.
// errors.Is(err, ErrFragment) is true for every FragmentError; Unwrap
// returns Err, so errors.Is(err, ErrLimit) also holds for limit failures.
type FragmentError struct {
    Name string // placeholder name
    Err  error
}
```

- `Parse(ctx, r, limits)` is unchanged and equals `ParseWith` with no
  fragments.
- `SourceScope` gains `Fragment string`: the placeholder name for sources
  inside a fragment, empty otherwise. This lets a host map a namespaced ID
  back to its fragment without parsing the prefix.

### Placeholder

- Host HTML contains `<nthtml-fragment name="NAME">`. It is recognised only
  in HTML content: not inside `<math>`, `<svg>`, or raw-text elements.
- It is treated as a void element: it takes no children from the host
  document, and a stray `</nthtml-fragment>` is ignored. (My call: avoids the
  `<x />` footgun where a non-void custom element swallows what follows.)
- The placeholder stays in the tree as a host-owned element whose only child
  is the fragment's `<math>`. The host may style it by tag, `[name]`, `id` or
  `class` (it is host markup; its own attributes come from the host document).
- Its default display is `inline-block` when the fragment's math is inline
  and `block` when it is block, so padding and sizing on it are well defined.
  Host CSS may override.
- By default the placeholder's box always encloses the math's whole layout
  box: it sizes to the formula, not to the available line width. A formula
  wider than the pane therefore overflows and stays reachable by panning, as
  inline math does today, instead of being cut at the pane edge. Only host
  CSS (`width`, `max-width`, `height`, `max-height`) makes it smaller.
- It has a small default padding in nthtml's built-in stylesheet, so the
  strict clip does not shave ordinary glyphs when a host adds no CSS. The
  builder measures the largest ink overhang of the embedded math font
  (italic letters, large operators, radicals) and picks the smallest `em`
  padding that covers it; the value goes in the README. Host CSS overrides
  it, including to zero.
- In TTY layout the placeholder adds no cells: its padding, border and
  margin are ignored and never become blank columns or rows. Containment
  there is by cell: fragment text occupies only its own cells, and inline
  fragment text wraps with the surrounding line as TTY math does today.
- With `ParseWith` and a non-nil `Fragments` map:
  - a placeholder whose name is not in the map is an error;
  - the same name used by two placeholders is an error (IDs would repeat);
  - a map entry with no placeholder is ignored (hosts show panes
    conditionally).
- With plain `Parse`, or `ParseWith` with a nil map, `<nthtml-fragment>` is
  an ordinary unknown element as today.

### Fragment parsing and the allowlist

- Each fragment is tokenized on its own, by a dedicated function that builds
  MathML nodes directly. It does not share the main loop's namespace or
  integration-point logic.
- Top level: optional whitespace and comments, then exactly one `<math>`
  element, then optional whitespace and comments. Anything else is
  `ErrFragment`.
- **Elements.** Allowed: the MathML Core presentation elements the renderer
  lays out: `math`, `mrow`, `mi`, `mn`, `mo`, `mtext`, `ms`, `mspace`,
  `mfrac`, `msqrt`, `mroot`, `msub`, `msup`, `msubsup`, `munder`, `mover`,
  `munderover`, `mmultiscripts`, `mprescripts`, `mtable`, `mtr`, `mtd`,
  `mstyle`, `merror`, `mpadded`, `mphantom`, `semantics`.
  Never allowed: `annotation`, `annotation-xml`, `maction`, `a`, `mglyph`,
  `malignmark`, and every HTML or SVG element.
- **A disallowed element is an error** (`FragmentError`), never dropped.
  There is no lenient mode. Comments, doctypes and processing instructions
  carry no mathematics and are dropped. Text inside allowed token elements is
  kept, entity-decoded.
- **Text.** Fragment text containing any of these is an error: C0 controls
  other than tab, LF, FF and CR (so ESC and BEL in particular), DEL, C1
  controls, the bidi embedding and override characters U+202A–U+202E, and the
  bidi isolates U+2066–U+2069. Invisible operators U+2061–U+2064 and the
  directional marks U+200E, U+200F and U+061C are ordinary content. This
  matters concretely in TTY layout, which carries anchors and links as
  in-band `ESC ]` sequences (`document/tty_links.go`): fragment text must not
  be able to forge them. Direction is set with the allowed `dir` attribute.
- **Attributes.** Allowed: `id` plus the MathML layout attributes the
  renderer reads (`display`, `displaystyle`, `scriptlevel`, `mathvariant`,
  `dir`, `form`, `fence`, `separator`, `stretchy`, `symmetric`, `largeop`,
  `movablelimits`, `lspace`, `rspace`, `minsize`, `maxsize`, `accent`,
  `accentunder`, `linethickness`, `columnspan`, `rowspan`, `columnalign`,
  `width`, `height`, `depth`, `voffset`, `lquote`, `rquote`). Everything else
  is dropped, in particular `class`, `style`, `mathcolor`, `mathbackground`,
  `mathsize`, `href`, `name`, `hidden`, `popover`, `intent`, event handlers
  and `data-*`. The rule for any attribute not named here: layout only,
  never colour, size, link, class or style. Dropping an attribute is silent:
  none of the dropped ones changes which formula is shown.
- **Display.** `MathFragment.Display` of `"inline"` or `"block"` replaces the
  root's `display` attribute; `""` keeps it. Any other value is an error.
- **IDs.** A local `id` matching `[A-Za-z0-9_.:-]{1,128}` becomes
  `IDPrefix + id` (plain concatenation; the host puts any separator in the
  prefix). Any other `id` value is an error: dropping it would make the
  host's highlight and hover on that sub-expression fail without a signal.
- **Limits.** Fragment bytes, nodes and depth count toward the same `Limits`
  as the host document.

### Prefix rules

- `IDPrefix` must match `[A-Za-z][A-Za-z0-9_-]{0,63}`, else `ErrFragment`.
- No prefix may be a prefix of another fragment's prefix in the same parse
  (so `g1` and `g10` cannot coexist unless written `g1-` and `g10-`), else
  `ErrFragment`.
- No host-document element ID may start with any fragment prefix, else
  `ErrFragment`. Together these make cross-fragment and fragment-to-host ID
  collisions impossible by construction.

### Errors

Every fragment failure is a `*FragmentError` carrying the placeholder name,
so a host can replace that one fragment and retry using `errors.As`, with no
message parsing. (My calls, from the builder check:)

- Disallowed element, text character or `id` value, invalid root, prefix or
  `Display`:
  `Name` is that fragment. The message names the offending element or code
  point.
- Placeholder with no map entry, or a duplicate placeholder name: `Name` is
  the placeholder's name.
- Overlapping prefixes: `Name` is the later of the two in sorted name order.
- Host ID starting with a fragment's prefix: `Name` is that fragment.
- A limit exceeded while reading a fragment: `Name` is that fragment and
  `Err` wraps `ErrLimit`. A limit exceeded in the host document stays a plain
  `ErrLimit` as today.

### Styling

- Fragment nodes carry no `class` or `style`, so host class selectors cannot
  be invoked by a fragment and there are no inline declarations.
- Host rules match fragment nodes by tag, namespaced ID, allowed attribute,
  and combinators, exactly as for host-written MathML. Inherited properties
  flow in as usual.
- `Options.HoverSource` with a namespaced ID drives `:hover` inside a
  fragment.

### Clipping

- Everything a fragment produces is clipped to the **padding box of its
  placeholder**, unconditionally and regardless of host `overflow` rules,
  using the existing per-op clip that `overflow: hidden` uses. The clip is
  strict: there is no allowance for glyph ink that overhangs layout boxes.
- The same clip applies to everything that can be hit: source boxes
  (`Sources`, `SourceAt`, `AnchorBounds`, `Model.SourceAtCell`), text-index
  regions used by search and selection, and focus rings. A point outside the
  placeholder's padding box never resolves to a fragment ID.
- The clip box is the placeholder's, not the `<math>` root's, so the host
  controls the margin: padding on `nthtml-fragment` makes room for glyph
  overhang and for host-authored decoration inside the fragment (the
  changed-sub-expression rule adds padding and a border, which at the edge of
  a formula would otherwise be cut). Host decoration that still falls outside
  the padding box is clipped; hosts pad.
- Host CSS `width`, `height`, `max-width` and `max-height` on the placeholder
  bound how much room a fragment can take; content beyond is clipped, not
  overflowed.
- Reason: with no styling, `mpadded` and `mspace` with negative dimensions
  can still slide ink, and hit regions, over neighbouring chrome.

### Model

```go
type HTMLSource struct {
    HTML      string
    Fragments map[string]document.MathFragment
    KeepView  bool
}

func (m *Model) SetHTMLSource(src HTMLSource) tea.Cmd
```

- `SetHTML(html)` and `SetHTMLKeepView(html)` keep their merged signatures
  and become shorthands for `SetHTMLSource`. No-fragment call sites do not
  change. The map is copied at the call.
- Background reflow reuses the kept `Document`, so fragments are not
  re-parsed.
- A fragment error arrives like any render error: `Err()` set, previous
  result kept, `RenderedMsg.Err` is a `*document.FragmentError`.

### Surfaces

Because the splice produces an ordinary `Document`, pixel rendering, TTY
layout, `Sources`, links, search, selection and focus all see fragment
content with namespaced IDs and need no API change.

## Testing

- **Spoof corpus.** One host page with a badge class and a fragment that
  attempts each escape: `class`, `style`, `<style>`, `mathcolor`,
  `</nthtml-fragment></div><span class=badge>`, HTML in `mtext`, HTML and SVG
  in `annotation-xml`, `<a href>`, `mglyph`. Attribute attempts render with
  the host part of the tree identical to the same page with a benign
  fragment and no `class`/`style` in the fragment subtree; element attempts
  fail with a `FragmentError` naming the fragment.
- **Text.** Fragment `mtext`/`mi` content with `ESC ]8;;…`, a forged
  `ESC ]1337;nthtml-anchor=…`, CSI sequences, BEL, NUL, C1 controls, U+202E
  and U+2066 is rejected; U+2061–U+2064 and RLM are accepted and TTY output
  contains no escape bytes that came from fragment text.
- **Display.** `Display: "inline"` on a `display="block"` source lays out
  inline, and the reverse.
- **Default padding.** With no host CSS, a fragment whose first and last
  glyphs are italic letters, and one that is a single large operator, paint
  the same ink as the same MathML written directly in the host document.
- **Width.** A fragment wider than the render width is not cut at the pane
  edge by default; with host `max-width` it is.
- **TTY.** Placeholder padding produces no blank cells; TTY output for a
  fragment equals that of the same MathML written directly in the host
  document, apart from IDs.
- **Host highlight.** A host rule on a namespaced ID changes the painted
  pixels of that sub-expression.
- **Collision.** Two fragments with the same local IDs: `Sources()` lists
  both, each with its `Fragment` name; `AnchorBounds`, `SourceAt`,
  `Model.SourceAtCell` and `Model.ShowFocusSource` resolve each to its own
  box.
- **Clip.** A fragment with negative `mpadded`/`mspace` paints nothing
  outside its placeholder's padding box, and no point outside that box
  resolves to a fragment ID through `SourceAt`, `AnchorBounds`,
  `Model.SourceAtCell` or search/selection regions. A host highlight with
  padding and border on an edge sub-expression is fully painted when the
  placeholder has matching padding. A placeholder with `max-height` clips an
  oversized fragment and following host content stays in place.
- **Errors.** Missing fragment, duplicate placeholder name, disallowed
  element at any depth, invalid `id` value, invalid `Display`, non-`<math>` root, two roots, bad prefix, overlapping prefixes, host ID starting with a
  prefix, limits exceeded.
- **Fuzz.** `FuzzFragment`: for arbitrary fragment bytes, parsing either
  fails with a `*FragmentError` or yields a tree where every node under
  the placeholder is an allowlisted MathML element, none has `class` or
  `style`, every `id` starts with the prefix, no text holds a rejected code
  point, and the host part of the tree equals the baseline.
- No-fragment callers: existing tests unchanged.

## Left to the builder

- File placement (a new `document/fragment.go` is suggested) and internal
  names, including how fragment nodes are marked.
- Reconciling the element and attribute allowlists with what the renderer
  actually reads, under the stated rule; record any addition or removal in
  the changelog.
- README section, CHANGELOG entry, and a note for hosts: delete your own ID
  prefixing and display rewriting; nthtml's allowlist is the outer bound, so
  a host's own bundle validator should accept a subset of it, including the
  text and `id` rules, so a bad bundle is rejected at open and not at render;
  add placeholder padding to match any decoration you draw inside a
  fragment.
