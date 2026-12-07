package document

import (
	"context"
	"errors"
	"flag"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

var updateMathTTYGoldens = flag.Bool("update-math-tty", false, "update mathml-tty golden files")

func TestTTYMathGoldens(t *testing.T) {
	dir := filepath.Join("testdata", "mathml-tty")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var htmlFiles []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".html") {
			htmlFiles = append(htmlFiles, e.Name())
		}
	}
	if len(htmlFiles) == 0 {
		t.Fatal("no mathml-tty html fixtures found")
	}

	for _, name := range htmlFiles {
		base := strings.TrimSuffix(name, ".html")
		t.Run(base, func(t *testing.T) {
			rawHTML, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			doc, err := Parse(context.Background(), strings.NewReader(string(rawHTML)), Limits{})
			if err != nil {
				t.Fatal(err)
			}

			// Verify strict width, control-free plain text, and SGR reset invariants across widths.
			for _, w := range []int{2, 8, 12, 20, 40, 80} {
				res := styledTTY(t, string(rawHTML), w)
				decodeTTYANSI(t, res.ANSI())
				for lineNo, line := range strings.Split(res.Text, "\n") {
					if gotW := ansi.StringWidth(line); gotW > w {
						t.Fatalf("width %d line %d overflow (%d cols): %q", w, lineNo+1, gotW, line)
					}
					if strings.HasSuffix(line, " ") {
						t.Fatalf("width %d line %d has trailing spaces: %q", w, lineNo+1, line)
					}
				}
			}

			for _, cols := range []int{80, 40} {
				res, err := doc.TTYLayout(context.Background(), cols)
				if err != nil {
					t.Fatal(err)
				}
				goldenName := base + "." + itoaTest(cols) + ".tty.golden"
				goldenPath := filepath.Join(dir, goldenName)
				got := res.Text + "\n"
				if *updateMathTTYGoldens {
					if err := os.WriteFile(goldenPath, []byte(got), 0o644); err != nil {
						t.Fatal(err)
					}
				} else {
					wantBytes, err := os.ReadFile(goldenPath)
					if err != nil {
						t.Fatalf("read %s: %v", goldenPath, err)
					}
					if string(wantBytes) != got {
						t.Fatalf("%s mismatch:\ngot:\n%s\nwant:\n%s", goldenName, got, string(wantBytes))
					}
				}
			}

			if base == "styles-links" {
				res80, err := doc.TTYLayout(context.Background(), 80)
				if err != nil {
					t.Fatal(err)
				}
				ansiPath := filepath.Join(dir, base+".80.ansi.golden")
				gotANSI := res80.ANSI() + "\n"
				if *updateMathTTYGoldens {
					if err := os.WriteFile(ansiPath, []byte(gotANSI), 0o644); err != nil {
						t.Fatal(err)
					}
				} else {
					wantBytes, err := os.ReadFile(ansiPath)
					if err != nil {
						t.Fatalf("read %s: %v", ansiPath, err)
					}
					if string(wantBytes) != gotANSI {
						t.Fatalf("%s.80.ansi.golden mismatch:\ngot:\n%q\nwant:\n%q", base, gotANSI, string(wantBytes))
					}
				}
			}
		})
	}
}

func itoaTest(n int) string {
	if n == 80 {
		return "80"
	}
	return "40"
}

func TestTTYMathLinksAnchorsAndStyles(t *testing.T) {
	rawHTML, err := os.ReadFile(filepath.Join("testdata", "mathml-tty", "styles-links.html"))
	if err != nil {
		t.Fatal(err)
	}
	res := styledTTY(t, string(rawHTML), 80)

	// Verify both inline link (<a href="#eq-main">equation E₁</a>) and 2D numerator link (<a href="#top">α</a>).
	var foundEqMain, foundTop bool
	for _, sp := range res.Spans {
		sub := res.Text[sp.Start:sp.End]
		for _, l := range res.Links {
			if l.ID != sp.LinkID {
				continue
			}
			switch l.Href {
			case "#eq-main":
				if strings.Contains(sub, "E₁") {
					foundEqMain = true
				}
			case "#top":
				if sub == "α" {
					foundTop = true
					if sp.Bounds.Dx() != 1 || sp.Bounds.Dy() != 1 {
						t.Fatalf("expected 1x1 cell link bounds for numerator α, got %v", sp.Bounds)
					}
				}
			}
		}
	}
	if !foundEqMain || !foundTop {
		t.Fatalf("expected links in inline and 2D math (eq-main=%v, top=%v), spans=%+v, links=%+v", foundEqMain, foundTop, res.Spans, res.Links)
	}

	// Verify fragment anchors on <math id="eq-main"> and descendant <mi id="lhs-f">.
	eqPt, okEq := res.Anchors["eq-main"]
	fPt, okF := res.Anchors["lhs-f"]
	if !okEq || !okF {
		t.Fatalf("missing math anchors: %+v", res.Anchors)
	}
	eqRect := res.AnchorRects["eq-main"]
	if eqRect.Dy() < 3 {
		t.Fatalf("expected multi-row AnchorRect for 2D block math eq-main, got %v (pt=%v, lhs=%v)", eqRect, eqPt, fPt)
	}

	// Verify styles: bold Plane-1 '𝐮' -> 'u', colored italic 'α', and <merror> lightYellow background.
	if stU := ttyStyleAt(t, res, "u"); !stU.Bold {
		t.Fatalf("expected bold style on normalized 𝐮 -> u, got %+v", stU)
	}
	wantRed := color.RGBA{0xdc, 0x26, 0x26, 0xff}
	if stAlpha := ttyStyleAt(t, res, "α"); !stAlpha.Italic || stAlpha.Foreground != wantRed {
		t.Fatalf("expected red italic style on α, got %+v", stAlpha)
	}
	wantLightYellow := color.RGBA{255, 255, 224, 255}
	if stErr := ttyStyleAt(t, res, "div0"); stErr.Background != wantLightYellow {
		t.Fatalf("expected lightYellow background on <merror>, got %+v", stErr)
	}
}

func TestTTYMathPhantomsAlignmentAndBounds(t *testing.T) {
	// 1. \hphantom preserves horizontal width in 2D matrices while hiding text; \vphantom stretches fences with 0 width.
	markup := `<math display="block">
		<mrow>
			<mo stretchy="true">(</mo>
			<mpadded width="0px"><mphantom><mfrac><mi>a</mi><mi>b</mi></mfrac></mphantom></mpadded>
			<mi>x</mi>
			<mo>+</mo>
			<mphantom><mn>99</mn></mphantom>
			<mi>y</mi>
			<mo stretchy="true">)</mo>
		</mrow>
	</math>`
	res := styledTTY(t, markup, 80)
	if strings.Contains(res.Text, "99") || strings.Contains(res.Text, "a") || strings.Contains(res.Text, "b") {
		t.Fatalf("phantom text leaked into TTY: %q", res.Text)
	}
	if !strings.Contains(res.Text, "⎛") || !strings.Contains(res.Text, "⎜") || !strings.Contains(res.Text, "⎝") {
		t.Fatalf("expected vphantom to stretch parentheses to 3 rows, got:\n%s", res.Text)
	}
	if !strings.Contains(res.Text, "x +   y") {
		t.Fatalf("expected 2-cell phantom gap between '+ ' and 'y', got:\n%s", res.Text)
	}

	// 2. Explicit text-align: center and text-align: right on <math display="block">.
	centerRes := styledTTY(t, `<math display="block" style="text-align:center"><mi>x</mi><mo>=</mo><mn>1</mn></math>`, 21)
	if centerRes.Text != strings.Repeat(" ", 8)+"x = 1" {
		t.Fatalf("expected centered math %q, got %q", strings.Repeat(" ", 8)+"x = 1", centerRes.Text)
	}
	rightRes := styledTTY(t, `<math display="block" style="text-align:right"><mi>x</mi><mo>=</mo><mn>1</mn></math>`, 20)
	if rightRes.Text != strings.Repeat(" ", 15)+"x = 1" {
		t.Fatalf("expected right-aligned math, got %q", rightRes.Text)
	}

	// 3. Adversarial deep nesting and huge colspan fall back safely without panic or overflow.
	var deep strings.Builder
	deep.WriteString(`<math display="block">`)
	for i := 0; i < 80; i++ {
		deep.WriteString(`<mfrac><mn>1</mn><mrow><mn>1</mn><mo>+</mo>`)
	}
	deep.WriteString(`<mi>x</mi>`)
	for i := 0; i < 80; i++ {
		deep.WriteString(`</mrow></mfrac>`)
	}
	deep.WriteString(`</math><math display="block"><mtable><mtr><mtd columnspan="999999" rowspan="999999"><mi>z</mi></mtd></mtr></mtable></math>`)

	d, err := Parse(context.Background(), strings.NewReader(deep.String()), Limits{Depth: 256})
	if err != nil {
		t.Fatal(err)
	}
	out, err := d.TTY(context.Background(), 40)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(out, "\n") {
		if ansi.StringWidth(line) > 40 {
			t.Fatalf("adversarial math overflowed 40 cols: %q", line)
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := d.TTY(ctx, 40); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

// A later row's cell that would overlap a cell carried down by rowspan must be
// placed past it, as the pixel table placer does, not written over it: the
// overlap left a cell whose columnspan ran past the last column at render.
func TestTTYMathTableOverlappingSpans(t *testing.T) {
	table := `<math display="block"><mtable><mtr><mtd><mi>a</mi></mtd><mtd rowspan="2" columnspan="2"><mi>b</mi></mtd></mtr><mtr><mtd columnspan="2"><mi>c</mi></mtd></mtr></mtable></math>`
	check := func(t *testing.T, d *Document) {
		t.Helper()
		for _, w := range []int{80, 20} {
			plain, err := d.TTY(context.Background(), w)
			if err != nil {
				t.Fatalf("width %d: %v", w, err)
			}
			for _, s := range []string{"a", "b", "c"} {
				if !strings.Contains(plain, s) {
					t.Errorf("width %d: %q missing from %q", w, s, plain)
				}
			}
		}
	}
	t.Run("host", func(t *testing.T) {
		d, err := Parse(context.Background(), strings.NewReader(table), Limits{})
		if err != nil {
			t.Fatal(err)
		}
		check(t, d)
	})
	t.Run("fragment", func(t *testing.T) {
		d, err := parseWith(`<p>`+ttyPlaceholder+`</p>`, map[string]MathFragment{"goal": {MathML: table, IDPrefix: "g1-"}}, Limits{})
		if err != nil {
			t.Fatal(err)
		}
		check(t, d)
	})
}
