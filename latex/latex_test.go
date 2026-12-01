package latex_test

import (
	"context"
	"errors"
	"image/color"
	"image/png"
	"os"
	"strings"
	"testing"

	"nimbleterminal.dev/nthtml/document"
	"nimbleterminal.dev/nthtml/latex"
)

func TestConvertCoreConstructs(t *testing.T) {
	cases := []struct {
		name string
		tex  string
		opts latex.Options
		want string
	}{
		{
			name: "pythagorean",
			tex:  `a^2 + b^2 = c^2`,
			opts: latex.Options{OmitNamespace: true},
			want: `<math><msup><mi>a</mi><mn>2</mn></msup><mo>+</mo><msup><mi>b</mi><mn>2</mn></msup><mo>=</mo><msup><mi>c</mi><mn>2</mn></msup></math>`,
		},
		{
			name: "decimal_and_unbraced_frac",
			tex:  `3.14 + \frac12`,
			opts: latex.Options{OmitNamespace: true},
			want: `<math><mn>3.14</mn><mo>+</mo><mfrac><mn>1</mn><mn>2</mn></mfrac></math>`,
		},
		{
			name: "unary_minus_reclassification",
			tex:  `-x + (-y) = -1`,
			opts: latex.Options{OmitNamespace: true},
			want: `<math><mo form="prefix" lspace="0em" rspace="0em">−</mo><mi>x</mi><mo>+</mo><mo stretchy="false">(</mo><mo form="prefix" lspace="0em" rspace="0em">−</mo><mi>y</mi><mo stretchy="false">)</mo><mo>=</mo><mo form="prefix" lspace="0em" rspace="0em">−</mo><mn>1</mn></math>`,
		},
		{
			name: "primes_and_subscript",
			tex:  `f''_0(x) + g_i'(x)`,
			opts: latex.Options{OmitNamespace: true},
			want: `<math><msubsup><mi>f</mi><mn>0</mn><mo>″</mo></msubsup><mo stretchy="false">(</mo><mi>x</mi><mo stretchy="false">)</mo><mo>+</mo><msubsup><mi>g</mi><mi>i</mi><mo>′</mo></msubsup><mo stretchy="false">(</mo><mi>x</mi><mo stretchy="false">)</mo></math>`,
		},
		{
			name: "greek_upright_and_italic",
			tex:  `\alpha + \Gamma + \varGamma`,
			opts: latex.Options{OmitNamespace: true},
			want: `<math><mi>α</mi><mo>+</mo><mi mathvariant="normal">Γ</mi><mo>+</mo><mi>Γ</mi></math>`,
		},
		{
			name: "auto_dots_context",
			tex:  `x_1, \dots, x_n = y_1 + \dots + y_n`,
			opts: latex.Options{OmitNamespace: true},
			want: `<math><msub><mi>x</mi><mn>1</mn></msub><mo>,</mo><mo>…</mo><mo>,</mo><msub><mi>x</mi><mi>n</mi></msub><mo>=</mo><msub><mi>y</mi><mn>1</mn></msub><mo>+</mo><mo>⋯</mo><mo>+</mo><msub><mi>y</mi><mi>n</mi></msub></math>`,
		},
		{
			name: "named_ops_thinmuskip",
			tex:  `2\sin\theta\cos(2\theta)`,
			opts: latex.Options{OmitNamespace: true},
			want: `<math><mn>2</mn><mspace width="0.1667em"/><mi>sin</mi><mspace width="0.1667em"/><mi>θ</mi><mspace width="0.1667em"/><mi>cos</mi><mo stretchy="false">(</mo><mn>2</mn><mi>θ</mi><mo stretchy="false">)</mo></math>`,
		},
		{
			name: "limits_and_nolimits",
			tex:  `\sum_{i=1}^n i + \sum\nolimits_{i=1}^n i + \int\limits_a^b f(x)\,dx`,
			opts: latex.Options{OmitNamespace: true},
			want: `<math><munderover><mo movablelimits="true">∑</mo><mrow><mi>i</mi><mo>=</mo><mn>1</mn></mrow><mi>n</mi></munderover><mi>i</mi><mo>+</mo><msubsup><mo movablelimits="true">∑</mo><mrow><mi>i</mi><mo>=</mo><mn>1</mn></mrow><mi>n</mi></msubsup><mi>i</mi><mo>+</mo><munderover><mo movablelimits="false" stretchy="false">∫</mo><mi>a</mi><mi>b</mi></munderover><mi>f</mi><mo stretchy="false">(</mo><mi>x</mi><mo stretchy="false">)</mo><mspace width="0.1667em"/><mi>d</mi><mi>x</mi></math>`,
		},
		{
			name: "explicit_sum_limits_forces_underover",
			tex:  `\sum\limits_{k=0}^\infty x^k`,
			opts: latex.Options{OmitNamespace: true},
			want: `<math><munderover><mo movablelimits="false">∑</mo><mrow><mi>k</mi><mo>=</mo><mn>0</mn></mrow><mi mathvariant="normal">∞</mi></munderover><msup><mi>x</mi><mi>k</mi></msup></math>`,
		},
		{
			name: "radicals",
			tex:  `\sqrt{x+1} + \sqrt[3]{y}`,
			opts: latex.Options{OmitNamespace: true},
			want: `<math><msqrt><mi>x</mi><mo>+</mo><mn>1</mn></msqrt><mo>+</mo><mroot><mi>y</mi><mn>3</mn></mroot></math>`,
		},
		{
			name: "left_middle_right_and_null_fence",
			tex:  `\left\{ x \in \mathbb{R} \middle| \left.\frac{df}{dx}\right|_{x=0} > 0 \right\}`,
			opts: latex.Options{OmitNamespace: true},
			want: `<math><mrow><mo stretchy="true" symmetric="true" form="prefix">{</mo><mi>x</mi><mo>∈</mo><mi>ℝ</mi><mo stretchy="true" symmetric="true" form="infix">|</mo><msub><mrow><mfrac><mrow><mi>d</mi><mi>f</mi></mrow><mrow><mi>d</mi><mi>x</mi></mrow></mfrac><mo stretchy="true" symmetric="true" form="postfix">|</mo></mrow><mrow><mi>x</mi><mo>=</mo><mn>0</mn></mrow></msub><mo>&gt;</mo><mn>0</mn><mo stretchy="true" symmetric="true" form="postfix">}</mo></mrow></math>`,
		},
		{
			name: "math_alphabets_unicode_core",
			tex:  `\mathbb{C}\mathbb{R}\mathbb{Z} + \mathcal{H}\mathcal{L} + \mathfrak{g} + \mathrm{diff} + \mathit{diff} + \mathbf{v}_1`,
			opts: latex.Options{OmitNamespace: true},
			want: `<math><mi>ℂ</mi><mi>ℝ</mi><mi>ℤ</mi><mo>+</mo><mi>ℋ</mi><mi>ℒ</mi><mo>+</mo><mi>𝔤</mi><mo>+</mo><mi>diff</mi><mo>+</mo><mi>𝑑𝑖𝑓𝑓</mi><mo>+</mo><msub><mi>𝐯</mi><mn>1</mn></msub></math>`,
		},
		{
			name: "negation_precomposed",
			tex:  `a \not= b \land x \not\in S \land A \not\subseteq B`,
			opts: latex.Options{OmitNamespace: true},
			want: `<math><mi>a</mi><mo>≠</mo><mi>b</mi><mo>∧</mo><mi>x</mi><mo>∉</mo><mi>S</mi><mo>∧</mo><mi>A</mi><mo>⊈</mo><mi>B</mi></math>`,
		},
		{
			name: "overbrace_and_underbrace_scripts",
			tex:  `\overbrace{a+b}^{2} + \underbrace{x+y+z}_{3}`,
			opts: latex.Options{OmitNamespace: true},
			want: `<math><mover><mover><mrow><mi>a</mi><mo>+</mo><mi>b</mi></mrow><mo stretchy="true">⏞</mo></mover><mn>2</mn></mover><mo>+</mo><munder><munder><mrow><mi>x</mi><mo>+</mo><mi>y</mi><mo>+</mo><mi>z</mi></mrow><mo stretchy="true">⏟</mo></munder><mn>3</mn></munder></math>`,
		},
		{
			name: "infix_choose_and_over",
			tex:  `{n \choose k} = {n! \over k!(n-k)!}`,
			opts: latex.Options{OmitNamespace: true},
			want: `<math><mrow><mo stretchy="true" symmetric="true" form="prefix">(</mo><mfrac linethickness="0px"><mi>n</mi><mi>k</mi></mfrac><mo stretchy="true" symmetric="true" form="postfix">)</mo></mrow><mo>=</mo><mfrac><mrow><mi>n</mi><mo>!</mo></mrow><mrow><mi>k</mi><mo>!</mo><mo stretchy="false">(</mo><mi>n</mi><mo>−</mo><mi>k</mi><mo stretchy="false">)</mo><mo>!</mo></mrow></mfrac></math>`,
		},
		{
			name: "annotate_and_display_options",
			tex:  `x < y & z`,
			opts: latex.Options{Display: true, Annotate: true, ErrorAsMathML: true},
			want: `<math xmlns="http://www.w3.org/1998/Math/MathML" display="block"><merror><mtext>misplaced alignment tab &#39;&amp;&#39;</mtext></merror></math>`,
		},
		{
			name: "semantics_annotation_valid",
			tex:  `E = mc^2`,
			opts: latex.Options{Display: true, Annotate: true},
			want: `<math xmlns="http://www.w3.org/1998/Math/MathML" display="block"><semantics><mrow><mi>E</mi><mo>=</mo><mi>m</mi><msup><mi>c</mi><mn>2</mn></msup></mrow><annotation encoding="application/x-tex">E = mc^2</annotation></semantics></math>`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := latex.Convert(tc.tex, tc.opts)
			if err != nil {
				t.Fatalf("Convert(%q) unexpected error: %v", tc.tex, err)
			}
			if got != tc.want {
				t.Errorf("Convert(%q):\ngot:  %s\nwant: %s", tc.tex, got, tc.want)
			}
		})
	}
}

func TestLeftRightScriptedFence(t *testing.T) {
	// Wait: check \left.\frac{df}{dx}\right|_{x=0} — in TeX, \left...\right is a single atom,
	// so _{x=0} attaches directly to the \left...\right <mrow>!
	got, err := latex.Convert(`\left.\frac{df}{dx}\right|_{x=0}`, latex.Options{OmitNamespace: true})
	if err != nil {
		t.Fatalf("Convert failed: %v", err)
	}
	want := `<math><msub><mrow><mfrac><mrow><mi>d</mi><mi>f</mi></mrow><mrow><mi>d</mi><mi>x</mi></mrow></mfrac><mo stretchy="true" symmetric="true" form="postfix">|</mo></mrow><mrow><mi>x</mi><mo>=</mo><mn>0</mn></mrow></msub></math>`
	if got != want {
		t.Fatalf("got:  %s\nwant: %s", got, want)
	}
}

func TestSyntaxErrorsAndLimits(t *testing.T) {
	badInputs := []string{
		`\unknownmacro{x}`,
		`{x + y`,
		`x + y}`,
		`\left( x + y`,
		`x + y \right)`,
		`x_1_2`,
		`x^2^3`,
		`f'^2`,
		`a \over b \over c`,
		`a & b`,
		`\begin{pmatrix} 1 & 2 \end{bmatrix}`,
		`\begin{unknown} 1 \end{unknown}`,
		`\textcolor{red;background:url(evil)}{x}`,
		`x \`,
	}
	for _, src := range badInputs {
		_, err := latex.Convert(src, latex.Options{})
		if err == nil {
			t.Errorf("expected SyntaxError for %q, got nil", src)
			continue
		}
		var synErr *latex.SyntaxError
		if !errors.As(err, &synErr) {
			t.Errorf("expected *SyntaxError for %q, got %T: %v", src, err, err)
		}

		// With ErrorAsMathML, syntax error turns into <merror> without returning an error.
		merrOut, err2 := latex.Convert(src, latex.Options{ErrorAsMathML: true})
		if err2 != nil {
			t.Errorf("ErrorAsMathML returned error for %q: %v", src, err2)
		}
		if !strings.Contains(merrOut, "<merror>") {
			t.Errorf("ErrorAsMathML missing <merror> for %q: %s", src, merrOut)
		}
	}

	// Resource limit checks must return ErrLimit even when ErrorAsMathML is true.
	if _, err := latex.Convert(strings.Repeat("x+", 200), latex.Options{
		ErrorAsMathML: true,
		Limits:        latex.Limits{Bytes: 64},
	}); !errors.Is(err, latex.ErrLimit) {
		t.Errorf("Bytes limit: got %v, want ErrLimit", err)
	}

	if _, err := latex.Convert(strings.Repeat("{", 20)+"x"+strings.Repeat("}", 20), latex.Options{
		ErrorAsMathML: true,
		Limits:        latex.Limits{Depth: 8},
	}); !errors.Is(err, latex.ErrLimit) {
		t.Errorf("Depth limit: got %v, want ErrLimit", err)
	}

	if _, err := latex.Convert(`\begin{matrix} 1 & 2 & 3 \\ 4 & 5 & 6 \end{matrix}`, latex.Options{
		ErrorAsMathML: true,
		Limits:        latex.Limits{Cells: 4},
	}); !errors.Is(err, latex.ErrLimit) {
		t.Errorf("Cells limit: got %v, want ErrLimit", err)
	}
}

func TestTextbookCorpusRendersThroughDocument(t *testing.T) {
	corpus := []struct {
		name    string
		display bool
		tex     string
	}{
		{"euler", false, `e^{i\pi} + 1 = 0`},
		{"quadratic", true, `x = \frac{-b \pm \sqrt{b^2 - 4ac}}{2a}`},
		{"gaussian_integral", true, `\int_{-\infty}^{\infty} e^{-x^2}\,dx = \sqrt{\pi}`},
		{"cauchy_schwarz", true, `\left| \langle \mathbf{u}, \mathbf{v} \rangle \right| \le \lVert \mathbf{u} \rVert \, \lVert \mathbf{v} \rVert`},
		{"stokes", true, `\oint_{\partial \Sigma} \mathbf{F} \cdot d\mathbf{r} = \iint_{\Sigma} (\nabla \times \mathbf{F}) \cdot d\mathbf{S}`},
		{"navier_stokes", true, `\rho \left( \frac{\partial \mathbf{u}}{\partial t} + (\mathbf{u} \cdot \nabla)\mathbf{u} \right) = -\nabla p + \mu \nabla^2 \mathbf{u} + \mathbf{f}`},
		{"schrodinger", true, `i\hbar \frac{\partial}{\partial t}\Psi(\mathbf{r}, t) = \left[ -\frac{\hbar^2}{2m}\nabla^2 + V(\mathbf{r}, t) \right] \Psi(\mathbf{r}, t)`},
		{"fourier", true, `\hat{f}(\xi) = \int_{-\infty}^{\infty} f(x)\, e^{-2\pi i x \xi}\,dx`},
		{"basel_series", true, `\sum_{n=1}^{\infty} \frac{1}{n^2} = \frac{\pi^2}{6}`},
		{"substack_sum", true, `\sum_{\substack{1 \le i \le n \\ \gcd(i, n) = 1}} i = \frac{n\,\varphi(n)}{2}`},
		{"continued_fraction", true, `\phi = 1 + \cfrac{1}{1 + \cfrac{1}{1 + \cfrac{1}{1 + \dots}}}`},
		{"binomial_theorem", true, `(x + y)^n = \sum_{k=0}^{n} \binom{n}{k} x^{n-k} y^k`},
		{"matrix_determinant", true, `\det \begin{pmatrix} a & b \\ c & d \end{pmatrix} = \begin{vmatrix} a & b \\ c & d \end{vmatrix} = ad - bc`},
		{"augmented_array", true, `\begin{array}{cc|r} \hline 1 & 2 & -3 \\ 0 & 4 & 8 \\ \hline \multicolumn{2}{c|}{x} & 5 \\ \hline \end{array}`},
		{"piecewise_cases", true, `|x| = \begin{cases} x & \text{if $x \ge 0$,} \\ -x & \text{if $x < 0$.} \end{cases}`},
		{"aligned_derivation", true, `\begin{aligned} (a+b)^2 &= (a+b)(a+b) \\ &= a^2 + 2ab + b^2 \end{aligned}`},
		{"extensible_arrows", true, `0 \xrightarrow{} A \xrightarrow[\cong]{f} B \xRightarrow{\text{iso}} C \xrightarrow{} 0`},
		{"big_delimiters", true, `\Biggl( \biggl[ \Bigl\{ \bigl( x + y \bigr) \Bigr\} \biggr] \Biggr)`},
		{"accents_showcase", false, `\hat{a} + \widehat{abc} + \tilde{x} + \widetilde{xyz} + \bar{z} + \overline{z+w} + \vec{v} + \dot{q} + \ddot{q}`},
		{"modular_arithmetic", false, `a^{p-1} \equiv 1 \pmod{p} \quad (p \bmod 4 = 1)`},
		{"math_fonts", false, `\mathbb{N} \subset \mathbb{Z} \subset \mathbb{Q} \subset \mathbb{R} \subset \mathbb{C}, \quad \mathcal{F}[\varphi] \in \mathfrak{S}_n`},
		{"boxed_and_colored", true, `\boxed{\textcolor{blue}{E} = \textcolor{red}{mc^2}}`},
		{"phantoms_and_smash", false, `\sqrt{\smash[b]{y}} + \sqrt{\vphantom{y}x} + \hphantom{abc}z`},
		{"genfrac_stirling", true, `\genfrac{[}{]}{0pt}{0}{n}{k} + \genfrac{\{}{\}}{2px}{1}{n}{k}`},
		{"all_matrix_fences", true, `\begin{bmatrix} 1 \\ 0 \end{bmatrix} \oplus \begin{Bmatrix} a & b \\ c & d \end{Bmatrix} \oplus \begin{Vmatrix} x \\ y \end{Vmatrix} \oplus \begin{pmatrix*}[r] -1 & 2 \\ 3 & -14 \end{pmatrix*} \oplus \bigl(\begin{smallmatrix} a & b \\ c & d \end{smallmatrix}\bigr)`},
		{"dcases_rcases_gathered", true, `\begin{dcases} \frac{1}{x} & x > 0 \\ 0 & x = 0 \end{dcases} \implies \begin{rcases} u = 1 \\ v = 2 \end{rcases} \quad \begin{gathered} a + b = c \\ d = e \end{gathered}`},
		{"operatorname_and_declarations", true, `\operatorname*{argmin}_{x \in \Omega} {\bf \|Ax - b\|}_2^2 + \operatorname{Tr}(\Sigma)`},
	}

	ctx := context.Background()
	var docBuilder strings.Builder
	docBuilder.WriteString(`<!doctype html><html><body style="margin:12px;background:#ffffff;color:#000000">`)
	for _, tc := range corpus {
		mml, err := latex.Convert(tc.tex, latex.Options{Display: tc.display, Annotate: true})
		if err != nil {
			t.Fatalf("%s: Convert failed: %v", tc.name, err)
		}

		// Render individual formula to verify non-empty ink and valid <math> root box
		singleHTML := `<body style="margin:8px;background:#fff;color:#000">` + mml + `</body>`
		doc, err := document.Parse(ctx, strings.NewReader(singleHTML), document.Limits{})
		if err != nil {
			t.Fatalf("%s: document.Parse failed: %v\nMathML: %s", tc.name, err, mml)
		}
		res, err := doc.Render(ctx, document.Options{Width: 800})
		if err != nil {
			t.Fatalf("%s: Document.Render failed: %v", tc.name, err)
		}
		hasMathBox := false
		for _, bx := range res.Boxes {
			if bx.MathDepth == 1 && bx.Bounds.Dx() > 0 && bx.Bounds.Dy() > 0 {
				hasMathBox = true
				break
			}
		}
		if !hasMathBox {
			t.Errorf("%s: rendered zero-size <math> root box for %s", tc.name, mml)
		}
		nonWhite := 0
		b := res.Image.Bounds()
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				if res.Image.RGBAAt(x, y) != (color.RGBA{255, 255, 255, 255}) {
					nonWhite++
				}
			}
		}
		if nonWhite == 0 {
			t.Errorf("%s: rendered 0 ink pixels", tc.name)
		}
		if _, err := doc.TTY(ctx, 80); err != nil {
			t.Fatalf("%s: Document.TTY failed: %v", tc.name, err)
		}

		docBuilder.WriteString(`<section style="margin:10px 0">`)
		docBuilder.WriteString(mml)
		docBuilder.WriteString("</section>")
	}
	docBuilder.WriteString("</body></html>")

	// Render the combined equation sheet as one document
	combinedDoc, err := document.Parse(ctx, strings.NewReader(docBuilder.String()), document.Limits{})
	if err != nil {
		t.Fatalf("combined Parse failed: %v", err)
	}
	sheetRes, err := combinedDoc.Render(ctx, document.Options{Width: 900})
	if err != nil {
		t.Fatalf("combined Render failed: %v", err)
	}
	if outPath := os.Getenv("NTHTML_LATEX_SHOWCASE_PNG"); outPath != "" {
		f, err := os.Create(outPath)
		if err != nil {
			t.Fatalf("create showcase PNG: %v", err)
		}
		defer f.Close()
		if err := png.Encode(f, sheetRes.Image); err != nil {
			t.Fatalf("encode showcase PNG: %v", err)
		}
	}
}

func TestGeometricInvariants(t *testing.T) {
	ctx := context.Background()
	measureMath := func(t *testing.T, tex string, display bool) (w, h int) {
		t.Helper()
		mml, err := latex.Convert(tex, latex.Options{Display: display})
		if err != nil {
			t.Fatalf("Convert(%q) failed: %v", tex, err)
		}
		d, err := document.Parse(ctx, strings.NewReader(`<body style="font-size:20px">`+mml+`</body>`), document.Limits{})
		if err != nil {
			t.Fatalf("Parse(%q) failed: %v", tex, err)
		}
		res, err := d.Render(ctx, document.Options{Width: 800})
		if err != nil {
			t.Fatalf("Render(%q) failed: %v", tex, err)
		}
		for _, bx := range res.Boxes {
			if bx.MathDepth == 1 {
				return bx.Bounds.Dx(), bx.Bounds.Dy()
			}
		}
		t.Fatalf("no math root box for %q", tex)
		return 0, 0
	}

	// 1. \dfrac is taller than \tfrac
	_, hDfrac := measureMath(t, `\dfrac{a+b}{c+d}`, false)
	_, hTfrac := measureMath(t, `\tfrac{a+b}{c+d}`, false)
	if hDfrac <= hTfrac {
		t.Errorf("expected \\dfrac height (%d) > \\tfrac height (%d)", hDfrac, hTfrac)
	}

	// 2. \left(\frac{a}{b}\right) stretches taller than bare (\frac{a}{b})? Wait: both contain \frac{a}{b},
	// so compare delimiter-only \Bigg( vs \big( !
	_, hBig := measureMath(t, `\big(`, false)
	_, hBigg := measureMath(t, `\Bigg(`, false)
	if hBigg <= hBig {
		t.Errorf("expected \\Bigg( height (%d) > \\big( height (%d)", hBigg, hBig)
	}

	// 3. Inline \sum\limits_{i=1}^n is taller than inline \sum_{i=1}^n (which uses movablelimits sub/sup)
	_, hInlineAuto := measureMath(t, `\sum_{i=1}^n x_i`, false)
	_, hInlineLimits := measureMath(t, `\sum\limits_{i=1}^n x_i`, false)
	if hInlineLimits <= hInlineAuto {
		t.Errorf("expected \\sum\\limits height (%d) > inline \\sum height (%d)", hInlineLimits, hInlineAuto)
	}

	// 4. Display \sum_{i=1}^n is taller than display \sum\nolimits_{i=1}^n
	_, hDispAuto := measureMath(t, `\sum_{i=1}^n x_i`, true)
	_, hDispNoLimits := measureMath(t, `\sum\nolimits_{i=1}^n x_i`, true)
	if hDispAuto <= hDispNoLimits {
		t.Errorf("expected display \\sum height (%d) > \\sum\\nolimits height (%d)", hDispAuto, hDispNoLimits)
	}

	// 5. \widehat{abcdef}'s <mo> stretches wider than \hat{abcdef}'s <mo>, and \xRightarrow stretches wider than \Rightarrow
	moWidth := func(tex string) int {
		mml, err := latex.Convert(tex, latex.Options{})
		if err != nil {
			t.Fatalf("Convert(%q) failed: %v", tex, err)
		}
		d, err := document.Parse(ctx, strings.NewReader(`<body style="font-size:20px">`+mml+`</body>`), document.Limits{})
		if err != nil {
			t.Fatalf("Parse(%q) failed: %v", tex, err)
		}
		res, err := d.Render(ctx, document.Options{Width: 800})
		if err != nil {
			t.Fatalf("Render(%q) failed: %v", tex, err)
		}
		for _, bx := range res.Boxes {
			if bx.Tag == "mo" {
				return bx.Bounds.Dx()
			}
		}
		t.Fatalf("no <mo> box for %q", tex)
		return 0
	}
	if wNarrow, wWide := moWidth(`\hat{abcdef}`), moWidth(`\widehat{abcdef}`); wWide <= wNarrow {
		t.Errorf("expected \\widehat <mo> width (%d) > \\hat <mo> width (%d)", wWide, wNarrow)
	}
	if wPlain, wExt := moWidth(`\Rightarrow`), moWidth(`\xRightarrow{\text{isomorphism}}`); wExt <= wPlain {
		t.Errorf("expected \\xRightarrow <mo> width (%d) > \\Rightarrow <mo> width (%d)", wExt, wPlain)
	}
}
