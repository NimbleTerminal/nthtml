package latex_test

import (
	"strings"
	"testing"

	"nimbleterminal.dev/nthtml/latex"
)

func TestConvertHTML(t *testing.T) {
	src := `<article data-formula="$x^2$">
		<!-- $ignored_comment$ -->
		<p>Price ranges from $10 to $20 (or \$5 flat), while $a^2 + b^2 = c^2$ and \(e^{i\pi}+1=0\) convert.</p>
		<pre><code>const k = "$not_math$"; $$also_not_math$$</code></pre>
		$$ \int_0^1 x^2\,dx = \frac{1}{3} $$
		\[ \sum_{n=1}^\infty \frac{1}{n^2} = \frac{\pi^2}{6} \]
	</article>`

	got, err := latex.ConvertHTML(src, latex.HTMLOptions{
		Options: latex.Options{OmitNamespace: true},
	})
	if err != nil {
		t.Fatalf("ConvertHTML failed: %v", err)
	}

	if !strings.Contains(got, `data-formula="$x^2$"`) {
		t.Errorf("HTML attribute was modified: %s", got)
	}
	if !strings.Contains(got, `<!-- $ignored_comment$ -->`) {
		t.Errorf("HTML comment was modified: %s", got)
	}
	if !strings.Contains(got, "from $10 to $20 (or $5 flat)") {
		t.Errorf("currency amounts were misparsed: %s", got)
	}
	if !strings.Contains(got, `const k = "$not_math$"; $$also_not_math$$`) {
		t.Errorf("<pre><code> content was modified: %s", got)
	}
	if !strings.Contains(got, `<math><msup><mi>a</mi><mn>2</mn></msup>`) {
		t.Errorf("inline $...$ math missing: %s", got)
	}
	if !strings.Contains(got, `<math><msup><mi>e</mi><mrow><mi>i</mi><mi>π</mi></mrow></msup>`) {
		t.Errorf(`inline \(...\) math missing: %s`, got)
	}
	if strings.Count(got, `<math display="block">`) != 2 {
		t.Errorf("expected 2 display math blocks, got %d in:\n%s", strings.Count(got, `<math display="block">`), got)
	}
}
