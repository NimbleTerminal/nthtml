package latex_test

import (
	"context"
	"strings"
	"testing"

	"nimbleterminal.dev/nthtml/document"
	"nimbleterminal.dev/nthtml/latex"
)

func FuzzConvert(f *testing.F) {
	seeds := []string{
		`x^2 + y^2 = z^2`,
		`\frac{-b \pm \sqrt{b^2 - 4ac}}{2a}`,
		`\left( \frac{df}{dx} \middle| x_0 \right)_{k=1}^n`,
		`\sum_{\substack{0 \le i \le m \\ 0 < j < n}} a_{i,j}`,
		`\begin{pmatrix} 1 & 2 \\ 3 & 4 \end{pmatrix}`,
		`\begin{array}{|l|cr|} \hline \multicolumn{2}{|c|}{A} & B \\ \hline 1 & 2 & 3 \\ \hline \end{array}`,
		`\begin{cases} x^2 & \text{if $x \ge 0$} \\ -x & \text{otherwise} \end{cases}`,
		`\begin{aligned} f(x) &= x + 1 \\ &= 2 \end{aligned}`,
		`\overbrace{a+b+c}^{n} + \underbrace{x+y}_{m}`,
		`\mathbb{R}^n \oplus \mathcal{H} \otimes \mathfrak{g} + \mathrm{Tr}(A)`,
		`\xrightarrow[\text{sub}]{\text{sup}} \not\equiv \pmod{p}`,
		`{n \choose k} + {a \over b} + \cfrac{1}{1+\cfrac{1}{x}}`,
		`\Biggl( \bigm| -x + f''_0 \Bigr)`,
	}
	for _, s := range seeds {
		f.Add(s, false)
		f.Add(s, true)
	}

	lim := latex.Limits{
		Bytes:  4096,
		Tokens: 1024,
		Nodes:  512,
		Depth:  24,
		Cells:  128,
	}
	docLim := document.Limits{
		Bytes:  64 << 10,
		Nodes:  2048,
		Depth:  48,
		Rules:  64,
		Pixels: 2 << 20,
		Height: 2048,
	}
	ctx := context.Background()

	f.Fuzz(func(t *testing.T, tex string, display bool) {
		mml, err := latex.Convert(tex, latex.Options{
			Display: display,
			Limits:  lim,
		})
		if err != nil {
			// Also exercise ErrorAsMathML path
			errMML, err2 := latex.Convert(tex, latex.Options{
				Display:       display,
				ErrorAsMathML: true,
				Limits:        lim,
			})
			if err2 == nil {
				d, parseErr := document.Parse(ctx, strings.NewReader(errMML), docLim)
				if parseErr != nil {
					t.Fatalf("ParseWithLimits failed on ErrorAsMathML output %q: %v", errMML, parseErr)
				}
				if _, rErr := d.Render(ctx, document.Options{Width: 320, Limits: docLim, NoImage: true}); rErr != nil {
					t.Fatalf("Render failed on ErrorAsMathML output %q: %v", errMML, rErr)
				}
			}
			return
		}

		d, parseErr := document.Parse(ctx, strings.NewReader(mml), docLim)
		if parseErr != nil {
			t.Fatalf("ParseWithLimits failed on Convert(%q) -> %q: %v", tex, mml, parseErr)
		}
		if _, rErr := d.Render(ctx, document.Options{Width: 320, Limits: docLim, NoImage: true}); rErr != nil {
			t.Fatalf("Render failed on Convert(%q) -> %q: %v", tex, mml, rErr)
		}
		if _, ttyErr := d.TTY(ctx, 60); ttyErr != nil {
			t.Fatalf("TTY failed on Convert(%q) -> %q: %v", tex, mml, ttyErr)
		}
	})
}
