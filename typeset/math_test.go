package typeset

import (
	"context"
	"image/color"
	"strings"
	"testing"

	"nimbleterminal.dev/ntfonts"
	"nimbleterminal.dev/nthtml/document"
	"nimbleterminal.dev/nthtml/latex"
	"nimbleterminal.dev/nttypeset"
)

func TestMathMLBlockAndInlineBridging(t *testing.T) {
	ctx := context.Background()

	gaussMML, err := latex.Convert(`\int_{-\infty}^{\infty} e^{-x^2}\,dx = \sqrt{\pi}`, latex.Options{
		Display:  true,
		Annotate: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	gaussWithID := strings.Replace(gaussMML, "<math ", `<math id="gauss" `, 1)

	inlinePyth, err := latex.Convert(`a^2 + b^2 = c^2`, latex.Options{Annotate: true})
	if err != nil {
		t.Fatal(err)
	}

	src := `<!doctype html><html><body style="background:#172337;color:#e2e8f0">
		<h1>Gaussian &amp; Pythagorean</h1>
		<p>In prose, ` + inlinePyth + ` and <math><mphantom><mi>secret</mi></mphantom><msub><mi>x</mi><mi>i</mi></msub></math> stay inline without leaking TeX annotations.</p>
		` + gaussWithID + `
		<p><a href="#gauss"><math><mfrac><mrow><mi>d</mi><mi>f</mi></mrow><mrow><mi>d</mi><mi>x</mi></mrow></mfrac></math></a></p>
	</body></html>`

	doc, err := document.Parse(ctx, strings.NewReader(src), document.Limits{})
	if err != nil {
		t.Fatal(err)
	}

	tdoc, sm, err := BuildWithSources(ctx, doc, Options{
		Document: document.Options{Width: 800},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(tdoc.Blocks) != 4 {
		t.Fatalf("expected 4 blocks (h1, prose p, display math, standalone linked math), got %d", len(tdoc.Blocks))
	}

	// Prose paragraph inline math checks
	prose := tdoc.Blocks[1]
	if prose.Kind != nttypeset.KindParagraph {
		t.Fatalf("expected KindParagraph, got %v", prose.Kind)
	}
	var proseText strings.Builder
	hasItalicA := false
	for _, sp := range prose.Spans {
		proseText.WriteString(sp.Text)
		if strings.Contains(sp.Text, "a") && sp.Style&nttypeset.Italic != 0 {
			hasItalicA = true
		}
	}
	gotProse := proseText.String()
	if !strings.Contains(gotProse, "a² + b² = c²") {
		t.Errorf("expected Unicode superscript inline math in prose, got %q", gotProse)
	}
	if !strings.Contains(gotProse, "x_i") {
		t.Errorf("expected readable subscript x_i in prose, got %q", gotProse)
	}
	if strings.Contains(gotProse, "secret") {
		t.Errorf("<mphantom> content leaked into inline spans: %q", gotProse)
	}
	if strings.Contains(gotProse, "a^2") {
		t.Errorf("<annotation> TeX source leaked into inline spans: %q", gotProse)
	}
	if !hasItalicA {
		t.Errorf("expected single-character <mi>a</mi> to set Italic=true")
	}

	// Display <math display="block"> block image checks
	dispBlk := tdoc.Blocks[2]
	if dispBlk.Kind != nttypeset.KindImage || dispBlk.Image == nil || dispBlk.Image.Still == nil {
		t.Fatalf("expected KindImage with rasterized math Still, got %+v", dispBlk)
	}
	if dispBlk.Image.Bounds.Align != "center" {
		t.Errorf("expected display math Align=\"center\", got %q", dispBlk.Image.Bounds.Align)
	}
	if dispBlk.Image.Bounds.Width < 80 || dispBlk.Image.Bounds.Height < 24 {
		t.Errorf("unexpectedly small display math bounds: %+v", dispBlk.Image.Bounds)
	}
	// Verify transparent background with light (#e2e8f0) glyph ink
	hasTransparent := false
	hasInk := false
	b := dispBlk.Image.Still.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, a := dispBlk.Image.Still.At(x, y).RGBA()
			if a == 0 {
				hasTransparent = true
			} else if r > 0x8000 && g > 0x8000 && bl > 0x8000 {
				hasInk = true
			}
		}
	}
	if !hasTransparent || !hasInk {
		t.Errorf("expected transparent background (%v) and light glyph ink (%v)", hasTransparent, hasInk)
	}

	// Standalone linked <math> inside <p><a href="#gauss"><math>...</math></a></p>
	linkBlk := tdoc.Blocks[3]
	if linkBlk.Kind != nttypeset.KindImage || linkBlk.Href != "#gauss" {
		t.Fatalf("expected standalone linked math KindImage with Href=\"#gauss\", got %+v", linkBlk)
	}

	// Full nttypeset rasterization & SourceMap anchor resolution
	eng, err := nttypeset.NewEngine(nttypeset.WithFonts(ntfonts.Embedded))
	if err != nil {
		t.Fatal(err)
	}
	res, lay, sm2, err := RenderResult(ctx, eng, doc, 800, Options{
		Document: document.Options{Width: 800},
	})
	if err != nil {
		t.Fatal(err)
	}
	anchor, ok, err := sm.AnchorBounds(ctx, lay, "#gauss", true)
	if err != nil || !ok || anchor.Rect.Empty() {
		t.Fatalf("expected #gauss anchor bounds from SourceMap, got ok=%v rect=%v err=%v", ok, anchor.Rect, err)
	}
	_ = sm2
	// Verify dark background (#172337) is preserved around centered math block
	topLeft := res.Image.RGBAAt(4, 4)
	if topLeft != (color.RGBA{0x17, 0x23, 0x37, 0xff}) {
		t.Errorf("expected dark background #172337, got %v", topLeft)
	}

	// NoImage option falls back to spans without allocating Still images
	noImgDoc, err := Build(ctx, doc, Options{
		Document: document.Options{Width: 800, NoImage: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if noImgDoc.Blocks[2].Image != nil && noImgDoc.Blocks[2].Image.Still != nil {
		t.Errorf("expected nil Still image when Options.NoImage is true")
	}
	if len(noImgDoc.Blocks[2].Spans) == 0 {
		t.Errorf("expected readable fallback Spans when Options.NoImage is true")
	}
}
