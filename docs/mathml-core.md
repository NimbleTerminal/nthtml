# MathML Core Layout Plan & Architecture

Status: implemented on `main` (`386 PASS · 56 FAIL · 176 UNSUPPORTED · 0 ERROR` against WPT `mathml/` at `ffe56d4420d2`, up from baseline `128 PASS · 314 FAIL · 176 UNSUPPORTED`).

## 1. Architecture Overview

MathML Core is implemented directly inside `document` as native CSS display modes (`display: inline math` and `display: block math`, plus `mtable`/`mtr`/`mtd` integration), using normatively specified layout algorithms from [W3C MathML Core](https://w3c.github.io/mathml-core/). No third-party math layout library is added, and non-math block/inline layout paths remain untouched.

- **Plan path**: `docs/mathml-core.md`
- **Vendored WPT suite**: `internal/conformance/testdata/wpt/mathml/` and `internal/conformance/testdata/wpt/fonts/math/` (pinned to WPT commit `ffe56d4420d270941329689aff42d925f615d0b4`, matching `internal/conformance/manifest.json`)
- **Manifest & expectations**: `internal/conformance/mathml-manifest.json` (SHA-256 hashes and mode classification) and `internal/conformance/mathml-expectations.json` (baseline pass/fail/unsupported expectations, reasons, and Chrome oracle outcomes)

## 2. Scope and Implementation Order

### Step 1: OpenType `MATH` Table Reader & Web Fonts (`document/math_font.go`, `document/woff.go`)
- Audit result: `golang.org/x/image/font/opentype` and `sfnt` parse TrueType and CFF (`OTTO`) outlines and metrics, and `golang.org/x/image/vector` rasterizes `sfnt.Segments` by glyph index, but neither parses the OpenType `MATH` table or WOFF 1.0 containers. Neither library needs to be replaced or forked.
- Add a pure-Go binary reader over the SFNT byte slice for:
  - `MATH` header (`MathConstants`, `MathGlyphInfo`, `MathVariants`)
  - All `MathConstants` design-unit values and scale percentages, with spec Section 5.1 fallbacks to `post.underlineThickness` (`Default rule thickness`) and `OS/2` (`sxHeight`, `ySubscriptYOffset`, `ySuperscriptYOffset`, `USE_TYPO_METRICS`)
  - `MathGlyphInfo`: `MathItalicsCorrectionInfo`, `MathTopAccentAttachment`, `ExtendedShapeCoverage`, and `MathKernInfo` (all four corners and height-indexed kern tables)
  - `MathVariants`: `minConnectorOverlap`, vertical/horizontal `MathGlyphConstruction` size variants, and `GlyphAssembly` part records + extender repetition/overlap solver (MathML Core §5.3.1–5.3.2)
- Add a bounded stdlib (`compress/zlib`) WOFF 1.0 unpacker and `@font-face` (`font-family` + `src: url(...)`) support backed by allowlisted `Options.WebFonts` / `FaceSource`, enabling WPT `fonts/math/*.woff` web fonts offline in native Go and WASM.
- Add direct `sfnt.GlyphIndex` measurement (exact ink bounding boxes) and `vector.Rasterizer` glyph-ID painting so unmapped variant/assembly glyphs render at exact coordinates and scales.

### Step 2: Vendor WPT `mathml/` and `fonts/math/`
- Vendor unmodified files from WPT `ffe56d4420d270941329689aff42d925f615d0b4`:
  - `mathml/` (all presentation-markup, relations, crashtests, support files)
  - `fonts/math/` (all 81 `.woff` test fonts)
  - Minimal WPT harness support files (`/common/blank.html`, `/common/reftest-wait.js`, `/common/subset-tests.js`, `/resources/testharness.js`, `/resources/testharnessreport.js`, `/resources/testdriver.js`, `/resources/testdriver-vendor.js`, `/css/support/*.js`) for offline CDP execution.
- Record SHA-256 checksums for every vendored file in `internal/conformance/mathml-manifest.json`.

### Step 3: Harness Support & Baseline (`internal/conformance/mathml.go`, `cmd/nthtml-mathml`)
- Classify all 618 WPT `mathml/` tests:
  - **Reftests** (282 total: static reftests run offline comparing `nthtml` test vs reference exact RGBA pixels; dynamic-DOM/event reftests recorded as `UNSUPPORTED` with reason).
  - **Testharness tests** (209 total: static-`<math>` geometry tests run in **extracted geometry** mode comparing `nthtml` layout boxes against headless Chromium `getBoundingClientRect()` measurements captured via offline CDP, alongside Chromium's own `testharness.js` pass/fail status; pure WebIDL/script-mutating tests recorded as `UNSUPPORTED`).
  - **Crashtests** (127 total: verify `Parse`, `Render`, and `TTY` complete without panic or unexpected error within resource limits).
- 71.5% (`442 / 618`: `214` reftests, `101` extracted-geometry, `127` crashtests) of the full suite runs under the three modes without modifying any fixture (`176` dynamic JS DOM / WebIDL / live selection tests are recorded as `UNSUPPORTED`).
- Capture initial baseline into `internal/conformance/mathml-expectations.json` and commit before implementing MathML layout.

### Step 4: MathML Core Layout (Element Family by Family)
Each stage is tested against its WPT family, the MathML baseline, and all existing `nthtml` suites, then committed with pass counts:
1. **DOM & Parsing**: HTML foreign-content handling inside `<math>` (void/self-closing tags, text/HTML integration points, breakout tags, preserving `intent`, `arg`, and unknown attributes on `node.attrs`), XHTML `http://www.w3.org/1998/Math/MathML` namespace acceptance in `internal/conformance/xhtml.go`.
2. **`<math>` Root**: `display="block"` vs `display="inline"`, `display: block math` (block-level, horizontally centered math content box) and `display: inline math` (inline-level, alphabetic baseline aligned with surrounding line box), margin/padding/border box wrapping without margin collapsing.
3. **Tokens & Operator Dictionary**: `<mtext>`, `<mi>` (`mathvariant="normal"` and `text-transform: math-auto` Unicode Mathematical Alphanumeric italic mapping per Appendix C.1), `<mn>`, `<ms>`, `<mspace>` (`width`, `height`, `depth`), `<mo>` and the normative Appendix B.1 Operator Dictionary + B.2 inline stretch axis table + §3.2.4.1–3.2.4.2 embellished operator & space-like element resolution.
4. **`<mrow>` & Grouping**: `<mrow>`, `<mstyle>`, `<semantics>` (`annotation`/`annotation-xml` hidden after first child), `<maction>`, `<a>` (preserving links/hit regions), unknown MathML elements as `<mrow>`, operator `lspace`/`rspace` and slanted italic correction spacing.
5. **Fractions (`<mfrac>`)**: Nonzero `linethickness` (axis-aligned vinculum bar, `NumeratorShift`, `DenominatorShift`, gaps, 1px inline padding) and zero `linethickness` stack layout (`StackTop*`, `StackBottom*`, `StackGapMin`).
6. **Radicals (`<msqrt>`, `<mroot>`)**: Anonymous `<mrow>` base for `<msqrt>`, U+221A surd stretching + overbar rule + `RadicalExtraAscender`, and `<mroot>` degree index kerning (`RadicalKernBeforeDegree`, `RadicalKernAfterDegree`, `RadicalDegreeBottomRaisePercent`).
7. **Scripts & Limits (`<msub>`, `<msup>`, `<msubsup>`, `<munder>`, `<mover>`, `<munderover>`, `<mmultiscripts>`)**: Sub/superscript shifts, `SubSuperscriptGapMin`, italic correction handling (`LargeOpItalicCorrection` vs `ItalicCorrection`), `movablelimits` delegation when `math-style: compact`, inline operator stretching in under/over scripts, `accent`/`accentunder` rules, `TopAccentAttachment`, and `<mmultiscripts>`/`<mprescripts>` prescript/postscript pairs.
8. **Stretchy & Large Operators**: Block-axis stretching in `<mrow>`/anonymous `<mrow>` (`symmetric`, `minsize`, `maxsize`, axis centering `Δ`), inline-axis stretching in `<munder>`/`<mover>`/`<munderover>`, `largeop` (`DisplayOperatorMinHeight`), OpenType `MathVariants` size variants & glyph assemblies, plus Appendix B.4 Unicode assembly fallback when a font lacks `MathVariants`.
9. **`<mpadded>`, `<mphantom>`, `<merror>`**: `<mpadded>` (`width`, `height`, `depth`, `lspace`, `voffset`), `<mphantom>` (`visibility: hidden` while preserving non-space-like operator spacing), `<merror>` (`1px solid red` border, `lightYellow` background).
10. **Tables (`<mtable>`, `<mtr>`, `<mtd>`)**: `inline-table` centered on the math axis (`AxisHeight`), `columnspan`/`rowspan` mapping, anonymous `<mrow>` per `<mtd>` (enabling vertical operator stretching inside cells), default `0.5ex 0.4em` padding and centered alignment.
11. **Math CSS Extensions & UA Stylesheet**: Full cascade/computed-value support (`@supports` included) for `math-style` (`normal` | `compact`), `math-shift` (`normal` | `compact`), `math-depth` (`0`, `<integer>`, `add(<integer>)`, `auto-add`), `font-size: math` (`scriptPercentScaleDown` / `scriptScriptPercentScaleDown` / `0.71^E` with `float64` precision), `text-transform: math-auto`, legacy attributes (`mathcolor`, `mathbackground`, `mathsize`, `displaystyle`, `scriptlevel`, `dir`), and complete Appendix A UA stylesheet rules.

### Step 5: Embedded Default Math Font (`document/math_default_font.go`, `document/stixtwomath_regular.otf.zlib`)
- Selected **STIX Two Math** (`STIXTwoMath-Regular.otf`, v2.13b171, SIL Open Font License 1.1 — matching all other embedded `OFL-1.1` font families in `licenses/fonts/`, whereas Latin Modern Math uses the GUST/LPPL license).
- The unmodified upstream CFF OpenType font (`838,508` bytes, SHA-256 `95bc2729e41faf93b0bcae9e96c4dc4da45855067fd0581e621e30734fe8d90b`) is compressed losslessly with `zlib` to `643,816` bytes, embedded in `document/stixtwomath_regular.otf.zlib`, and parsed once via `sync.Once` for `font-family: math` and math-context (`s.inMath`) symbol fallback without altering non-math HTML font fallback.
- License added to `licenses/fonts/stixtwomath.OFL.txt` and `licenses/fonts/THIRD_PARTY_NOTICES.md` (bundled automatically into `web/licenses/` by `scripts/build-web.sh`).
- **WASM bundle delta (`web/app.wasm`)**: `19,037,928` bytes (baseline) → `20,396,411` bytes (`+1,358,483` bytes / `+7.14%` total: `643,816` bytes compressed font data + `714,667` bytes compiled MathML layout, OpenType `MATH`, WOFF, and Operator Dictionary code).

### Step 6: Terminal & Bridged Surfaces (`document/tty_math.go`, `document/typeset_math.go`)
- Rasterized rendering via `document.Render` / `Result.Paint` (Kitty graphics / Sixel / iTerm2 inline images in `Model` and `gloss`) works automatically as the primary surface.
- `document.ExtractTypeset` and `nimbleterminal.dev/nthtml/typeset` rasterize `<math display="block">` and standalone `<math>` elements into transparent `nttypeset.KindImage` blocks while converting mixed inline `<math>` into styled `Span`s.
- Pure character-cell `TTY` / `TTYLayout` renders inline `<math>` as compact single-line Unicode math inside flowing paragraphs and `<math display="block">` on a bounded 2D Unicode cell-grid canvas (Section 3), falling back to wrapped single-line Unicode math when an equation exceeds the terminal column width.

## 3. Terminal Cell-Grid `TTY` Math Layout (`document/tty_math.go`)

When rendering to pure character cells (`Document.TTY`, `Document.TTYLayout`, and `TTYResult.ANSI`), math formulas degrade from rasterized images to a bounded 2D Unicode box-drawing canvas (`mathCellBox{lines []string; width, baseline int}`):

1. **Box Model in Character Cells**:
   - Tokens (`mi`, `mn`, `mo`, `mtext`, `ms`) normalize Plane-1 Mathematical Alphanumerics (`U+1D400..U+1D7FF`) to ASCII or BMP Greek with terminal bold/italic/monospace `TTYStyle` attributes, measure display widths via `ansi.StringWidth`, and apply normative Appendix B.1 operator dictionary spacing and unary prefix detection.
   - Simple scripts (`x²`, `aᵢ`, `2ⁿ`, `f″₀`) emit Unicode superscript/subscript runes when mappable; multi-token display scripts place sub/superscripts on `baseline+1` / `baseline-1` rows (including `<mmultiscripts>` tensor prescripts and postscripts).
   - `<mfrac>` stacks centered numerator and denominator separated by a horizontal `─` (`U+2500`) vinculum aligned to `baseline` (extending compound bars by 2 cells and omitting the bar when `linethickness="0"`), or renders inline `num/den` when `display="inline"`.
   - `<msqrt>`/`<mroot>` draws `┌───` + `│` + `√` around the radicand with optional degree index placed above the surd hook.
   - Stretchy fences, integrals, horizontal braces/arrows, `<merror>`/`\boxed` frames, and `<mtable>`/`<mtr>`/`<mtd>` (including `aligned` pairs, `cases`, and bordered `array` rules) use MathML Core Appendix B.4 Unicode pieces (`⎡⎢⎣`, `⎤⎥⎦`, `⎛⎜⎝`, `⎞⎟⎠`, `⎧⎨⎩`, `⎫⎬⎭`, `⌠⎮⌡`, `┌─┴─┐`, `└─┬─┘`), while preserving OSC 8 `<a href>` link spans, `#id` fragment anchors, and `<mphantom>` geometry.
   - Inline `<math>` splices directly into `ttyFlow`; `<math display="block">` flushes the current paragraph and emits an indented (or CSS `text-align` centered/right-aligned) 2D block, wrapping as single-line Unicode math whenever `box.width > width`.
2. **Golden & Unit Tests**:
   - Golden `.html` inputs paired with `.80.tty.golden`, `.40.tty.golden`, and `.80.ansi.golden` outputs live under `document/testdata/mathml-tty/` alongside `document/tty_math_test.go` (`-update-math-tty`).

## 4. Non-Core MathML & `w3c/mathml-polyfills` Mapping

The following legacy MathML 3 features are intentionally out of scope for MathML Core and covered by [w3c/mathml-polyfills](https://github.com/w3c/mathml-polyfills):

| Non-Core Feature | `w3c/mathml-polyfills` Transform | Mechanism |
| :--- | :--- | :--- |
| `<menclose>` (`longdiv`, `actuarial`, `box`, `roundedbox`, `circle`, `updiagonalstrike`, `phasorangle`, `madruwb`, etc.) | `menclose.js` | Rewrites `<menclose notation="...">` into `<mpadded>` / `<mrow>` / `<msqrt>` overlaid with inline `<svg>` lines/ellipses or CSS borders. |
| `<mfenced>` (`open`, `close`, `separators`) | `mfenced.js` | Rewrites `<mfenced open="(" close=")" separators=",">` into an explicit `<mrow><mo>(</mo>...<mo>,</mo>...<mo>)</mo></mrow>`. |
| Automatic line breaking (`linebreak="newline"`, `goodbreak`, `badbreak`, `indentalign`, `indentshift`) | `linebreaking` / CSS inline fallback polyfill | Splits top-level `<mrow>` terms into inline `<math>` fragments wrapped in standard CSS inline formatting so browser line breaking wraps between operators. |
| Elementary math (`<mstack>`, `<mlongdiv>`, `<msgroup>`, `<msrow>`, `<mscarries>`, `<mscarry>`, `<msline>`) | `elementary-math.js` | Transforms digit stacks, carries, and division bars into standard `<mtable>` / `<mtr>` / `<mtd>` grids with CSS borders. |

## 5. LaTeX Input (`nimbleterminal.dev/nthtml/latex`)

`nimbleterminal.dev/nthtml/latex` provides a standalone, pure-Go TeX and `amsmath` to MathML Core compiler (`latex.Convert`, `latex.Write`) without user macro expansion (`\def` / `\newcommand`) and with explicit `latex.Limits` (`Bytes`, `Tokens`, `Nodes`, `Depth`, `Cells`):

- **Fractions, Binomials, & Radicals**: `\frac`, `\dfrac`, `\tfrac`, `\cfrac`, `\binom`, `\dbinom`, `\tbinom`, `\genfrac`, `{a \over b}`, `{a \atop b}`, `{n \choose k}`, `{a \brace b}`, `{a \brack b}`, `\sqrt`, `\sqrt[n]`.
- **Scripts, Primes, & Operators**: `_`, `^`, coalesced primes `f''_0`, `\limits` / `\nolimits`, `\overset`, `\underset`, `\stackrel`, `\substack`, TeX Appendix G unary operator reclassification, `thinmuskip` around word operators (`\sin`, `\lim`, `\max`, `\det`, `\operatorname`, `\operatorname*`), and precomposed `\not` negations.
- **Delimiters, Accents, & Extensible Arrows**: `\left`...`\middle`...`\right` (including null `.`), `\big`–`\Bigg` (`*l`/`*r`/`*m`), accents (`\hat`, `\widehat`, `\tilde`, `\widetilde`, `\bar`, `\overline`, `\underline`, `\vec`, `\overrightarrow`, `\dot`, `\ddot`, `\dddot`, `\check`, `\widecheck`, `\breve`, `\acute`, `\grave`, `\mathring`, `\overbrace`, `\underbrace`), and `\xrightarrow` / `\xRightarrow` / `\xleftarrow` / `\xleftrightarrow` / `\xhookrightarrow` / `\xmapsto`.
- **Math Alphabets & Text Mode**: Unicode Mathematical Alphanumeric mapping per MathML Core Appendix C (`\mathbb`, `\mathbf`, `\boldsymbol`/`\bm`, `\mathcal`/`\mathscr`, `\mathfrak`, `\mathrm`, `\mathit`, `\mathsf`, `\mathtt`, group declarations `\rm`/`\bf`/`\it`/`\cal`/`\Bbb`/`\frak`, `\displaystyle`/`\textstyle`/`\scriptstyle`/`\scriptscriptstyle`), plus `\text`/`\textbf`/`\textit`/`\textsf`/`\texttt`/`\mbox` with nested `$...$` inline math.
- **Environments & Styling**: `matrix`, `pmatrix`, `bmatrix`, `Bmatrix`, `vmatrix`, `Vmatrix` (plus `*` aligned variants), `smallmatrix`, `cases`, `dcases`, `rcases`, `aligned`, `align`/`align*`, `split`, `gathered`, `gather`/`gather*`, `array` (`{l|cr}`, `\hline`, `\multicolumn`), `\phantom`/`\hphantom`/`\vphantom`/`\smash`/`\mathstrut`, `\boxed`, `\textcolor`, `\colorbox`, `\pmod`/`\bmod`/`\pod`/`\mod`, and explicit spacing (`\,`, `\:`, `\;`, `\!`, `\quad`, `\qquad`, `\hspace`, `\kern`, `\mkern`).

## 6. Untrusted MathML Fragments

A host can embed MathML it did not write at an `<nthtml-fragment name="...">` placeholder through `document.ParseWith` or `Model.SetHTMLSource`. Fragments are parsed separately from the host HTML and accept only a presentation-element and layout-attribute subset of the MathML Core elements described above (no `annotation`, `annotation-xml`, `maction`, `a`, `mglyph`, or HTML/SVG), with namespaced IDs and a strict clip to the placeholder's padding box. See the README section "Untrusted MathML fragments".
