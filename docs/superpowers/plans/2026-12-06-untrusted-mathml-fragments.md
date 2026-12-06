# Untrusted MathML Fragments Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Let a host embed untrusted MathML at a named placeholder so that it brings no styling, cannot escape its box in paint or hit-testing, and has per-fragment namespaced IDs that host CSS and the viewer use directly.

**Architecture:** A dedicated fragment tokenizer in `document/fragment.go` turns each `MathFragment` into a subtree of allowlisted MathML nodes with prefixed IDs, or a `*FragmentError`. `ParseWith` attaches each subtree under a void `<nthtml-fragment name>` placeholder node in the host tree before the cascade, so every existing consumer sees ordinary nodes. The placeholder node is flagged; style computation gives it default display and padding and forces a clip to its padding box, reusing the per-op `Box.Clip` that `overflow: hidden` uses. The viewer gains `SetHTMLSource`.

**Tech Stack:** Go 1.26, `golang.org/x/net/html` tokenizer (already used by `Parse`), package `nimbleterminal.dev/nthtml/document`, `charm.land/bubbletea/v2`.

**Spec:** `docs/superpowers/specs/2026-12-06-untrusted-mathml-fragments-design.md`

## Global Constraints

- `Parse(ctx, r, limits)` keeps its signature and behaviour; with no fragments supplied nothing changes and every existing test passes unmodified.
- Fragment bytes never pass through the host document's tokenizer.
- No fragment node carries `class` or `style`; no element outside the allowlist reaches the tree; a disallowed element is an error, never dropped.
- Allowed elements, exactly: `math mrow mi mn mo mtext ms mspace mfrac msqrt mroot msub msup msubsup munder mover munderover mmultiscripts mprescripts mtable mtr mtd mstyle merror mpadded mphantom semantics`.
- Allowed attributes, exactly: `id display displaystyle scriptlevel mathvariant dir form fence separator stretchy symmetric largeop movablelimits lspace rspace minsize maxsize accent accentunder linethickness columnspan rowspan columnalign width height depth voffset lquote rquote`. Reconcile against what the renderer reads under the spec's rule (layout only; never colour, size, link, class or style) and record any change in the CHANGELOG.
- Local `id` must match `[A-Za-z0-9_.:-]{1,128}`; `IDPrefix` must match `[A-Za-z][A-Za-z0-9_-]{0,63}`; namespaced ID is `IDPrefix + id`.
- Rejected text code points: C0 controls except U+0009, U+000A, U+000C, U+000D; U+007F; U+0080–U+009F; U+202A–U+202E; U+2066–U+2069. Checked after entity decoding.
- Every fragment failure is a `*FragmentError`; `errors.Is(err, ErrFragment)` holds for all of them.
- The clip is strict and unconditional: placeholder padding box, for paint and for every hit path.
- `Document` stays immutable and safe for concurrent `Render`.
- Run Go with `GOWORK=off` (as the Taskfile does). Verify with `GOWORK=off go test -mod=readonly ./...` and `GOWORK=off go vet ./...`; format with `gofmt`.

## Review Focus

- Malformed fragment structure — unclosed element at end of input, or an end tag that does not match the open element: a `FragmentError`, not silent repair (test in Task 1).
- Entity-encoded forbidden characters (`&#27;`, `&#x202E;`) and mixed-case markup (`<MATH CLASS=x>`, `<mi ID=a>`): rules apply after decoding and case folding (test in Task 1).
- Placeholder with a missing or empty `name` under `ParseWith`: `FragmentError` with `Name == ""`, no panic (test in Task 2).
- Placeholder inside a table cell, a flex item, a list item, and a `<p>` holding block-display math: lays out and clips without breaking the surrounding structure (test in Task 3).
- One `Document` with fragments rendered at two widths and from two goroutines, and reflowed by the viewer: same fragment content each time, no re-parse, race-clean (tests in Tasks 3 and 5).

---

### Task 1: Fragment tokenizer and allowlist

**Files:**
- Create: `document/fragment.go`, `document/fragment_test.go`

**Interfaces:**
- Produces (exported):
  - `type MathFragment struct { MathML, IDPrefix, Display string }`
  - `var ErrFragment = errors.New("nthtml: invalid fragment")`
  - `type FragmentError struct { Name string; Err error }` with `Error() string`, `Unwrap() error`, and `Is(target error) bool` returning true for `ErrFragment`
- Produces (unexported, for Task 2):
  - `type parseBudget struct { bytes, nodes int; limits Limits }` — running totals shared with the host parse
  - `func parseMathFragment(ctx context.Context, name string, f MathFragment, b *parseBudget, depth int) (*node, error)` — returns the `<math>` node (`mathNS` true on every element, `fragment` field set to `name` on every node, text nodes included); `depth` is the placeholder's nesting depth; node IDs (`node.id`) are assigned by the caller's counter via `b.nodes`
  - new `node` field `fragment string`

- [ ] **Step 1: Write the failing tests** in `document/fragment_test.go`

Helper: `frag(t, src) (*node, error)` calling `parseMathFragment` with name `"f"`, prefix `"p-"`, default limits. Helper `walk(n, fn)`.

```go
func TestFragmentAllowlistedTree(t *testing.T)
// `<math display="block"><mrow id="a"><mi>x</mi><mo>+</mo><mn>1</mn></mrow></math>`
// → root tag "math", mathNS on all elements, every node.fragment == "f",
//   mrow attrs == {"id": "p-a"}, text nodes "x", "+", "1".

func TestFragmentDropsStylingAttributes(t *testing.T)
// attributes class, style, mathcolor, mathbackground, mathsize, href, name, hidden,
// popover, intent, onclick, data-pos on <math> and on <mi>: parse succeeds; resulting
// attrs contain none of them; an allowed attribute alongside (mathvariant="bold") survives.

func TestFragmentRejectsDisallowedElements(t *testing.T)
// table-driven, each is a *FragmentError with Name "f" whose message contains the tag:
// <annotation>, <annotation-xml encoding="text/html"><span>, <maction>, <a href>,
// <mglyph>, <malignmark>, <svg>, <style>, <script>, <span> inside <mtext>,
// <div> at depth 3, <menclose>.

func TestFragmentRootRules(t *testing.T)
// errors: "", "   ", "text<math></math>", "<mrow></mrow>", "<math></math><math></math>",
// "<math></math>trailing", "<math><mi>x</mi>" (unclosed), "<math><mi>x</mn></math>" (mismatch),
// "</math>". ok: "<!-- c --> <math></math>\n", "<!doctype html><math></math>".

func TestFragmentIDRules(t *testing.T)
// id="a b", id="", id="é", 129-char id → FragmentError; id="a.b:c_d-1" → "p-a.b:c_d-1".
// prefix "", "1x", "a b", 65 chars → FragmentError; prefix "g1--" ok.

func TestFragmentTextRules(t *testing.T)
// rejected in <mtext>/<mi> text, literal and as entities: "\x1b]8;;x\x07", "\x1b[31m",
// "\x00", "\x07", "\x7f", "\u0085", "‮", "⁦", "&#27;", "&#x202E;".
// accepted: "⁡", "⁢", "‏", "؜", "a\tb\nc", "&lt;".

func TestFragmentDisplayOverride(t *testing.T)
// Display "inline" on display="block" source → root attrs["display"] == "inline";
// "block" on a source without the attribute → "block"; "" keeps the source value;
// "flex" → FragmentError.

func TestFragmentCaseFolding(t *testing.T)
// `<MATH CLASS=x><MI ID=a>x</MI></MATH>` → tags lower-case, no class, id "p-a".

func TestFragmentLimits(t *testing.T)
// limits {Nodes: 5}: a 10-element fragment → FragmentError that also satisfies
// errors.Is(err, ErrLimit); likewise Depth and Bytes. errors.As yields Name "f".
```

- [ ] **Step 2: Run to verify failure**

Run: `GOWORK=off go test -mod=readonly -run Fragment ./document`
Expected: build failure, `undefined: parseMathFragment`.

- [ ] **Step 3: Implement `document/fragment.go`**

A standalone loop over `html.NewTokenizer` on `f.MathML`. It keeps its own element stack and never consults the host parser's namespace or integration-point logic. Start tags: allowlisted → node; anything else → error naming the tag. End tags must match the top of the stack. Self-closing allowed. Comments and doctypes are skipped. Text outside the root must be whitespace. Text inside is checked against the rejected code points, then stored. Attributes are filtered through the allowlist; `id` is validated and prefixed. `Display` is applied to the root last. Every error is wrapped as `&FragmentError{Name: name, Err: ...}`; limit errors wrap the existing `limitError`.

Note: the tokenizer treats `<style>`, `<script>`, `<textarea>`, `<title>` and similar as raw text; they are rejected at their start tag before any raw text is read.

- [ ] **Step 4: Run to verify pass**

Run: `GOWORK=off go test -mod=readonly -run Fragment ./document`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add document/fragment.go document/fragment_test.go
git commit -m "feat: add MathML fragment tokenizer with element, attribute, id and text allowlists"
```

---

### Task 2: `ParseWith`, placeholder splice, prefix rules, `SourceScope.Fragment`

**Files:**
- Modify: `document/document.go` (`Parse`, node clone at the `forInteraction` copy near line 662), `document/navigation.go` (`SourceScope`, `Sources`)
- Modify: `document/fragment.go`
- Test: `document/fragment_parse_test.go` (create)

**Interfaces:**
- Consumes: `parseMathFragment`, `parseBudget`, `MathFragment`, `FragmentError`, `node.fragment` from Task 1.
- Produces:
  - `type ParseOptions struct { Limits Limits; Fragments map[string]MathFragment }`
  - `func ParseWith(ctx context.Context, r io.Reader, o ParseOptions) (*Document, error)`
  - `SourceScope.Fragment string`
  - new `node` field `fragmentHost bool` (true on the placeholder node), used by Tasks 3 and 4
  - `const fragmentTag = "nthtml-fragment"`

- [ ] **Step 1: Write the failing tests**

```go
const badgePage = `<style>.badge{background:#0a0;color:#fff} #g1-e{background:#ff0}</style>
<div class="pane"><span class="badge" id="ok">verified</span>
<nthtml-fragment name="goal"><p id="after">after</p></div>`

func TestParseWithSplicesFragment(t *testing.T)
// goal = {MathML: `<math><mi id="e">x</mi></math>`, IDPrefix: "g1-"}:
// placeholder node tag "nthtml-fragment", fragmentHost true, exactly one child (the math root);
// <p id=after> is a sibling of the placeholder, not a child (void).

func TestParseWithHostTreeUnaffectedByFragmentContent(t *testing.T)
// dump the host tree (tags, attrs, text; skipping the placeholder's subtree) for a benign
// fragment and for each attribute-attempt fragment (class="badge", style="...",
// mathcolor="#0a0", `<mtext>&lt;/nthtml-fragment&gt;&lt;/div&gt;</mtext>`): dumps are equal,
// and the rule count of the Document is equal.
// each element-attempt fragment (`</nthtml-fragment></div><span class=badge>x</span>` appended,
// <style>, <svg>, HTML in mtext, annotation-xml, <a href>, mglyph) → FragmentError Name "goal".

func TestParseWithPlaceholderRules(t *testing.T)
// missing map entry → FragmentError{Name: "goal"}; two placeholders name="goal" → FragmentError;
// placeholder without name / name="" → FragmentError{Name: ""}; unused map entry → ok;
// placeholder inside <math> or inside <svg> is not recognised (ok, no splice, entry unused);
// stray </nthtml-fragment> ignored.

func TestParseWithoutFragmentsLeavesPlaceholderInert(t *testing.T)
// Parse(...) and ParseWith(nil map) on badgePage: no error; "nthtml-fragment" is an ordinary
// unknown element (non-void: <p id=after> is its child, as today).

func TestParseWithPrefixRules(t *testing.T)
// prefixes "g1" and "g10" on two fragments → FragmentError naming the later name in sorted
// order; "g1-" and "g10-" ok; host element id="g1-x" with a fragment prefix "g1-" →
// FragmentError naming that fragment; host id="g1" with prefix "g1-" ok.

func TestParseWithSharedLimits(t *testing.T)
// host 4 nodes + fragment 4 nodes with Limits{Nodes: 6} → FragmentError that Is ErrLimit;
// host alone over Nodes → plain ErrLimit, not a FragmentError; Bytes counts host+fragment.

func TestFragmentSourcesAndCollision(t *testing.T)
// two placeholders a, b whose fragments both contain id="e" and id="f", prefixes "a-", "b-":
// Sources() lists a-e, a-f, b-e, b-f with Fragment "a"/"b" and host sources with Fragment "";
// Render at width 400: AnchorBounds("a-e") and AnchorBounds("b-e") are both found and differ;
// SourceAt(center of each) returns its own ID.

func TestHostRuleStylesInsideFragment(t *testing.T)
// badgePage rendered with goal fragment vs the same page without the `#g1-e` rule: pixels
// inside AnchorBounds("g1-e") differ. A host `.badge` rule cannot match: a fragment written
// with class="badge" renders pixel-identical to one without.

func TestHoverSourceInsideFragment(t *testing.T)
// host rule `#g1-e:hover{background:#f00}` with Options.HoverSource "g1-e" changes pixels.
```

- [ ] **Step 2: Run to verify failure**

Run: `GOWORK=off go test -mod=readonly -run 'ParseWith|FragmentSources|HostRule|HoverSourceInside' ./document`
Expected: build failure, `undefined: ParseWith`.

- [ ] **Step 3: Implement**

- Move the body of `Parse` into `ParseWith`; `Parse` calls it with `ParseOptions{Limits: budget}`. The host loop's byte and node counters become a `parseBudget` so fragments draw on the same totals.
- In the start-tag case, when `o.Fragments != nil`, the tag is `fragmentTag`, and the current parent is HTML content (not `mathNS`; SVG and raw text never reach this case): create the placeholder node (`fragmentHost: true`), look up `name`, call `parseMathFragment`, attach the result as its only child, and do not push it on the stack. In the end-tag case ignore `fragmentTag` when fragments are enabled.
- Before the main loop: validate every `IDPrefix` (pattern, and no prefix is a prefix of another; report the later name in sorted order). After the loop: walk host nodes (those with `fragment == ""`) and fail if any `id` starts with a fragment prefix.
- Copy `fragment` and `fragmentHost` wherever nodes are cloned (the interaction copy near `document.go:662`; search for other `&node{` literals that copy an existing node).
- `Sources`: set `SourceScope.Fragment` from `n.fragment`.

- [ ] **Step 4: Run to verify pass**

Run: `GOWORK=off go test -mod=readonly ./document`
Expected: PASS, existing tests included.

- [ ] **Step 5: Commit**

```bash
git add document/document.go document/navigation.go document/fragment.go document/fragment_parse_test.go
git commit -m "feat: add ParseWith and nthtml-fragment placeholders with namespaced IDs"
```

---

### Task 3: Placeholder box — defaults, sizing, strict clip for paint and hits

**Files:**
- Modify: the style-computation path for element defaults (`document/css.go` near the `display` defaults around line 3527, `document/element_defaults.go`), `document/layout.go` (clip application near line 722, inline-block sizing near line 840), `document/navigation.go` (`AnchorBounds`, `TextIndex` construction), `document/math.go` if math boxes bypass the block clip path
- Test: `document/fragment_layout_test.go` (create)

**Interfaces:**
- Consumes: `node.fragmentHost`, `ParseWith`.
- Produces: `const FragmentDefaultPadding = "<measured value>"` exported string documenting the built-in padding (for README and hosts).

- [ ] **Step 1: Write the failing tests**

Helpers: `renderFrag(t, hostHTML, fragments, width) *Result`; `inkOutside(img, rect) int` counting non-background pixels outside `rect`; `box(r, id) image.Rectangle` via `AnchorBounds`. Give placeholders an `id` in host markup (`<nthtml-fragment id="ph" name="goal">`) to find their box.

```go
func TestFragmentClipPaint(t *testing.T)
// fragment `<math><mpadded lspace="-80px" voffset="60px"><mi>SPOOF</mi></mpadded></math>` and
// one using `<mspace width="-80px"/>`, each between two host badges: every changed pixel
// versus the page with an empty `<math></math>` fragment lies inside the placeholder's
// padding box. Same with host CSS `nthtml-fragment{overflow:visible}` (clip is unconditional).

func TestFragmentClipHits(t *testing.T)
// same fragments with ids: for every point on a 2px grid outside the placeholder padding box,
// SourceAt does not return an ID with the fragment prefix; AnchorBounds of fragment IDs lie
// within the padding box (or are reported not found when fully clipped); TextIndex regions
// for the text "SPOOF" lie within it and TextIndex.HitSource outside it never returns a
// fragment ID.

func TestFragmentDefaultPaddingKeepsOrdinaryInk(t *testing.T)
// with no host CSS: `<math><mi>f</mi><mo>+</mo><mi>j</mi></math>`, a single `<mo>∑</mo>` in
// block display, and `<msqrt><mi>x</mi></msqrt>`, as fragments: the fragment's painted ink
// (pixels differing from an empty fragment, translated to the math root's origin) equals the
// ink of the same MathML written directly in the host document.

func TestFragmentHostDecorationWithPadding(t *testing.T)
// host rules `#g-e{padding:1px 4px;border:1px solid #f00}` on the first sub-expression and
// `nthtml-fragment{padding:2px 5px}`: the full border rectangle is painted (all four edges).

func TestFragmentDisplayDefaults(t *testing.T)
// inline fragment inside a sentence stays on the text line (placeholder box top/bottom within
// the line); a display="block" fragment gets a full-width block box; host
// `nthtml-fragment{display:block}` on an inline fragment is honoured.

func TestFragmentWidthNotCutAtPaneEdge(t *testing.T)
// an inline fragment of 40 `<mi>x</mi><mo>+</mo>` terms at Width 200: placeholder box width
// >= the math root's width and the last term's ink is painted (Result bounds/overflow as for
// the same math written directly). With host `nthtml-fragment{max-width:100px}`: nothing of
// the fragment is painted or hit beyond x = box.Min.X+100.

func TestFragmentMaxHeightKeepsHostContentInPlace(t *testing.T)
// fragment with `<mpadded height="2000px">` and host `nthtml-fragment{display:block;
// max-height:40px}`: the following host paragraph's AnchorBounds().Min.Y equals its position
// with a small fragment plus at most 40px; nothing of the fragment paints below the box.

func TestFragmentInStructuralContexts(t *testing.T)
// placeholder inside <td>, a flex item, an <li>, and a <p> with a display="block" fragment:
// renders without error; sibling cells/items/paragraph text keep the bounds they have with an
// empty fragment of the same size; clip assertions from TestFragmentClipPaint hold in each.

func TestFragmentDocumentConcurrentRender(t *testing.T)
// one ParseWith Document rendered at widths 300 and 500 from two goroutines, twice: results
// per width are pixel-identical across runs (run under -race).
```

- [ ] **Step 2: Run to verify failure**

Run: `GOWORK=off go test -mod=readonly -run 'FragmentClip|FragmentDefault|FragmentHostDecoration|FragmentDisplay|FragmentWidth|FragmentMaxHeight|FragmentInStructural|FragmentDocumentConcurrent' ./document`
Expected: FAIL — spoof ink and hits outside the box; ordinary ink assertions may already pass (note which in the ledger).

- [ ] **Step 3: Measure overhang and set the default padding**

Write a throwaway test that renders italic letters, large operators and radicals from the embedded math font at 16px and reports the largest distance by which `Box.InkBounds` exceeds `Box.Bounds` on each side. Choose the smallest `em` padding covering it (round up to 0.05em), set `FragmentDefaultPadding`, and delete the throwaway test.

- [ ] **Step 4: Implement defaults and sizing**

For a node with `fragmentHost`: UA-level defaults (overridable by host CSS) `display: inline-block` when the child math root is inline and `display: block` when its `display` attribute is `block`; `padding: FragmentDefaultPadding`. Its used width, absent host `width`/`max-width`, is the math root's full layout width plus padding, not the available line width.

- [ ] **Step 5: Implement the clip**

For a node with `fragmentHost`, after the cascade and regardless of the computed `overflow`, apply the existing padding-box clip to every op it produced (the loop at `layout.go:722`). Confirm inline-block boxes and math boxes take that path; if math ops are emitted elsewhere, apply the same intersection there. Then make every hit path honour `Box.Clip`: `SourceAt` already does; add it to `AnchorBounds` (intersect, not-found when empty), to text-run/region construction in `TextIndex`, and to focus-region computation if it reads raw bounds.

- [ ] **Step 6: Run to verify pass**

Run: `GOWORK=off go test -mod=readonly -race ./document`
Expected: PASS.

- [ ] **Step 7: Commit**

```bash
git add document/
git commit -m "feat: clip MathML fragments to their placeholder box for paint and hit-testing"
```

---

### Task 4: TTY layout

**Files:**
- Modify: `document/tty.go`, `document/tty_math.go`, `document/tty_links.go` as needed
- Test: `document/fragment_tty_test.go` (create)

**Interfaces:**
- Consumes: `node.fragmentHost`, `ParseWith`.

- [ ] **Step 1: Write the failing tests**

```go
func TestFragmentTTYMatchesDirectMathML(t *testing.T)
// for inline and block fragments, at widths 20 and 80: Document.TTY output with the fragment
// equals the output of the same page with the MathML written directly at the placeholder's
// position (with ids already prefixed), byte for byte. Holds with host CSS
// `nthtml-fragment{padding:8px 16px;border:2px solid;margin:10px}` (no blank cells added).

func TestFragmentTTYSourcesRoundTrip(t *testing.T)
// TTYLayout: AnchorBounds("a-e") and ("b-e") differ; SourceAt on a cell of each returns its own ID.

func TestFragmentTTYNoForgedEscapes(t *testing.T)
// accepted fragment text (plain, with U+2061 and RLM) through TTY at width 40: stripping the
// escape sequences nthtml itself emits for the equivalent host-written page leaves no ESC or
// BEL byte. (Rejected text is covered in Task 1.)

func TestFragmentTTYInlineWraps(t *testing.T)
// a long inline fragment at width 20 produces more lines than at width 80.
```

- [ ] **Step 2: Run to verify failure or pass**

Run: `GOWORK=off go test -mod=readonly -run FragmentTTY ./document`
Expected: the padding/border case fails if TTY honours box spacing on the placeholder; record in the ledger which tests already pass and why (a test that passes before any change must be shown to fail against a deliberately broken placeholder, e.g. by temporarily making it emit a space).

- [ ] **Step 3: Implement**

In TTY layout a `fragmentHost` node is transparent: it contributes no cells, and its padding, border, margin and display are ignored; its child math is laid out exactly as host-written math at that position.

- [ ] **Step 4: Run to verify pass**

Run: `GOWORK=off go test -mod=readonly ./document`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add document/
git commit -m "feat: make fragment placeholders transparent in TTY layout"
```

---

### Task 5: Viewer `SetHTMLSource`

**Files:**
- Modify: `model_html.go`
- Test: `model_html_test.go`

**Interfaces:**
- Consumes: `document.ParseWith`, `document.ParseOptions`, `document.MathFragment`, `document.FragmentError`.
- Produces:
  - `type HTMLSource struct { HTML string; Fragments map[string]document.MathFragment; KeepView bool }`
  - `func (m *Model) SetHTMLSource(src HTMLSource) tea.Cmd`
  - `SetHTML(html)` ≡ `SetHTMLSource(HTMLSource{HTML: html})`; `SetHTMLKeepView(html)` ≡ `SetHTMLSource(HTMLSource{HTML: html, KeepView: true})`

- [ ] **Step 1: Write the failing tests**

```go
func TestSetHTMLSourceRendersFragments(t *testing.T)
// two placeholders with colliding local ids: after delivery, m.Result().Document().Sources
// lists both namespaced ids; ShowFocusSource("a-e") and ("b-e") both return ok and
// m.sourceFocusBounds differ; SourceAtCell at a cell inside each returns its own id.

func TestSetHTMLSourceCopiesFragmentMap(t *testing.T)
// mutate and delete map entries after the call and before running the command: the render
// uses the original contents.

func TestSetHTMLSourceFragmentError(t *testing.T)
// install good content, then a source whose fragment contains <span>: previous Result kept,
// RenderedMsg.Err and m.Err() yield a *document.FragmentError via errors.As with the name.

func TestSetHTMLSourceReflowKeepsFragments(t *testing.T)
// after install, SetSize to a new width: html.doc pointer unchanged, namespaced ids still
// resolve in the reflowed Result.

func TestSetHTMLSourceKeepView(t *testing.T)
// KeepView true preserves scroll as SetHTMLKeepView does.

func TestSetHTMLShorthandsUnchanged(t *testing.T)
// SetHTML and SetHTMLKeepView with a page containing <nthtml-fragment> and no fragments:
// no error, placeholder inert (existing behaviour).
```

- [ ] **Step 2: Run to verify failure**

Run: `GOWORK=off go test -mod=readonly -run SetHTMLSource .`
Expected: build failure, `undefined: HTMLSource`.

- [ ] **Step 3: Implement**

`SetHTMLSource` copies the map (`maps.Clone`), and the background command calls `document.ParseWith(ctx, reader, document.ParseOptions{Limits: opts.Limits, Fragments: copied})`. A nil or empty map is passed as nil so placeholders stay inert. Everything else (sequence, cancellation, reflow from the kept `Document`) is unchanged.

- [ ] **Step 4: Run to verify pass**

Run: `GOWORK=off go test -mod=readonly -race .`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add model_html.go model_html_test.go
git commit -m "feat: add Model.SetHTMLSource for HTML with untrusted MathML fragments"
```

---

### Task 6: Fuzz target and documentation

**Files:**
- Create: `document/fragment_fuzz_test.go`
- Modify: `README.md`, `CHANGELOG.md`, `Taskfile.yml` (fuzz target list, if targets are enumerated there), `docs/mathml-core.md` (one cross-reference)

**Interfaces:**
- Consumes: everything above.

- [ ] **Step 1: Write the fuzz target**

```go
func FuzzFragment(f *testing.F)
// seeds: the spoof-corpus strings from Tasks 1–2 plus a benign formula.
// For input bytes b: ParseWith(badgePage, {"goal": {MathML: string(b), IDPrefix: "g1-"}}).
// Either err is a *FragmentError, or:
//   - the host-tree dump equals the baseline dump (benign fragment);
//   - every node under the placeholder is an allowlisted element or a text node;
//   - no node there has class or style; every id starts with "g1-";
//   - no text contains a rejected code point;
//   - Render at Width 300 and TTY at width 40 do not panic (errors allowed), and the TTY
//     output contains no ESC/BEL beyond those in the baseline page's own output.
```

- [ ] **Step 2: Run it**

Run: `GOWORK=off go test -mod=readonly -run FuzzFragment ./document && GOWORK=off go test -mod=readonly -fuzz FuzzFragment -fuzztime 60s ./document`
Expected: PASS, no crashers. Any crasher is a finding: fix the code under TDD with the crasher as the failing test.

- [ ] **Step 3: Document**

- README: a section "Untrusted MathML fragments" covering the placeholder, `ParseWith`/`MathFragment`/`FragmentError`, what a fragment can and cannot do (the Goals, in plain words), the element/attribute/text/id rules, the strict clip and `FragmentDefaultPadding`, sizing with `max-width`/`max-height`, TTY behaviour, and `Model.SetHTMLSource`. Add the limits honestly: text can still say anything; a fragment can exhaust `Limits`.
- A short "For hosts" note: delete your own ID prefixing and display rewriting; your bundle validator should accept a subset of nthtml's allowlist including the text and `id` rules; pad the placeholder to match decoration you draw inside a fragment; compare the fragment map as well as the HTML when skipping unchanged content.
- CHANGELOG Unreleased entry, including any allowlist reconciliation from Global Constraints.

- [ ] **Step 4: Full verification**

Run: `GOWORK=off go test -mod=readonly ./... && GOWORK=off go vet ./... && gofmt -l .`
Expected: all PASS, no vet findings, no unformatted files.

- [ ] **Step 5: Commit**

```bash
git add document/fragment_fuzz_test.go README.md CHANGELOG.md Taskfile.yml docs/mathml-core.md
git commit -m "test: fuzz MathML fragments; docs: document untrusted fragments"
```
