package document

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"math/rand/v2"
	"strings"
	"testing"
)

func TestScanCSSImportsExtractsPrologueAndStripsStatements(t *testing.T) {
	const src = "\uFEFF" + `
		/* leading comment with fake @import "ignored.css"; */
		@charset "utf-8";
		@layer reset, theme;
		@import "reset.css" layer(reset);
		@layer utilities;
		@import url('grid.css') layer supports(display: grid) screen and (min-width: 600px);
		@import "bad1.css" supports(display: grid) layer(reset);
		@import "bad2.css" screen layer;
		@import "bad3.css" layer(reset) layer(theme);
		@import "bad4.css" supports(display: grid) supports(display: flex);
		@import URL(tokens.css?v=1);
		body { color: #123456; }
		@import "too-late.css";
	`
	imports, rest, err := ScanCSSImports(src)
	if err != nil {
		t.Fatal(err)
	}
	if len(imports) != 3 {
		t.Fatalf("len(imports) = %d, want 3: %+v", len(imports), imports)
	}
	for idx, imp := range imports {
		if imp.Start < 0 || imp.End > len(src) || imp.Start >= imp.End {
			t.Fatalf("imports[%d] invalid span [%d:%d]", idx, imp.Start, imp.End)
		}
		stmt := src[imp.Start:imp.End]
		if !strings.HasPrefix(stmt, "@import") || !strings.HasSuffix(stmt, ";") || !strings.Contains(stmt, imp.URL) {
			t.Fatalf("imports[%d] span %q does not wrap @import for %q", idx, stmt, imp.URL)
		}
	}
	if imports[0].URL != "reset.css" || imports[0].Layer != "reset" || imports[0].AnonymousLayer {
		t.Fatalf("imports[0] = %+v", imports[0])
	}
	if imports[1].URL != "grid.css" || !imports[1].AnonymousLayer || imports[1].Supports != "display: grid" || imports[1].Media != "screen and (min-width: 600px)" {
		t.Fatalf("imports[1] = %+v", imports[1])
	}
	if imports[2].URL != "tokens.css?v=1" || imports[2].Media != "" {
		t.Fatalf("imports[2] = %+v", imports[2])
	}
	if strings.Contains(rest, "reset.css") || strings.Contains(rest, "grid.css") || strings.Contains(rest, "tokens.css") || strings.Contains(rest, "bad1.css") {
		t.Fatalf("rest still contains leading @import: %q", rest)
	}
	if !strings.Contains(rest, "@layer reset, theme;") || !strings.Contains(rest, "@layer utilities;") || !strings.Contains(rest, "body { color: #123456; }") {
		t.Fatalf("rest lost @layer statements or body rule: %q", rest)
	}

	// Verify in-place splicing using Start/End preserves interleaved @layer order.
	var spliced strings.Builder
	cursor := 0
	for _, imp := range imports {
		spliced.WriteString(src[cursor:imp.Start])
		spliced.WriteString("/* inlined:" + imp.URL + " */")
		cursor = imp.End
	}
	spliced.WriteString(src[cursor:])
	splicedCSS := spliced.String()
	iReset := strings.Index(splicedCSS, "@layer reset, theme;")
	iA := strings.Index(splicedCSS, "/* inlined:reset.css */")
	iUtil := strings.Index(splicedCSS, "@layer utilities;")
	iB := strings.Index(splicedCSS, "/* inlined:grid.css */")
	if !(iReset >= 0 && iReset < iA && iA < iUtil && iUtil < iB) {
		t.Fatalf("interleaved @layer order lost in spliced output:\n%s", splicedCSS)
	}
}

func TestScanCSSImportsRejectsLoosePreludes(t *testing.T) {
	// An at-keyword is '@' immediately followed by an ident. A ';' inside
	// [] is not the end of the at-rule. Neither form is an import to fetch.
	for _, css := range []string{
		`@ import url(0);`,
		`@ import"0";`,
		`@import"0"[;`,
		`@ChArset[;@import url(0);`,
		`@import[;@import"0";`,
	} {
		imports, _, err := ScanCSSImports(css)
		if err != nil {
			t.Fatalf("ScanCSSImports(%q): %v", css, err)
		}
		if len(imports) != 0 {
			t.Fatalf("ScanCSSImports(%q) = %+v, want no imports", css, imports)
		}
	}
	imports, _, err := ScanCSSImports(`@import url(")");`)
	if err != nil {
		t.Fatal(err)
	}
	if len(imports) != 1 || imports[0].URL != ")" {
		t.Fatalf("quoted paren url = %+v", imports)
	}
}

func TestRewriteCSSURLsRespectsCommentsStringsAndIdentBoundaries(t *testing.T) {
	const src = `
		/* url(in-comment.png) */
		@import "sub/base.css" screen;
		@font-face { font-family: Demo; src: URL('../fonts/demo.woff'); }
		.hero {
			background: url(img/hero.png) no-repeat;
			--fn: custom-url(untouched.png);
		}
		.quote::before {
			content: "url(not-a-url.png)";
		}
		.inline {
			background-image: url("data:image/png;base64,AAAA");
		}
	`
	rewritten, err := RewriteCSSURLs(src, func(u string) string {
		if strings.HasPrefix(u, "data:") || strings.HasPrefix(u, "https://") {
			return u
		}
		return "https://cdn.example.com/" + strings.TrimPrefix(u, "../")
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, mustHave := range []string{
		`/* url(in-comment.png) */`,
		`@import "https://cdn.example.com/sub/base.css" screen;`,
		`src: url("https://cdn.example.com/fonts/demo.woff");`,
		`background: url("https://cdn.example.com/img/hero.png") no-repeat;`,
		`--fn: custom-url(untouched.png);`,
		`content: "url(not-a-url.png)";`,
		`url("data:image/png;base64,AAAA")`,
	} {
		if !strings.Contains(rewritten, mustHave) {
			t.Errorf("rewritten CSS missing %q:\n%s", mustHave, rewritten)
		}
	}

	// Verify rewritten background URL surfaces cleanly in Document.ImageSourceList.
	d, err := Parse(context.Background(), strings.NewReader("<style>"+rewritten+"</style><div class='hero'></div>"), Limits{})
	if err != nil {
		t.Fatal(err)
	}
	foundHero := false
	for _, item := range d.ImageSourceList() {
		if item.Kind == "background" && item.Src == "https://cdn.example.com/img/hero.png" {
			foundHero = true
		}
	}
	if !foundHero {
		t.Fatalf("ImageSourceList() = %+v, missing rewritten hero URL", d.ImageSourceList())
	}
}

func TestDecodeImageWithLimitAllowsHigherByteCap(t *testing.T) {
	// Generate an incompressible noisy 800x600 RGBA PNG whose encoded bytes exceed 1 MiB.
	img := image.NewRGBA(image.Rect(0, 0, 800, 600))
	rng := rand.New(rand.NewPCG(1, 2))
	for i := 0; i < len(img.Pix); i += 4 {
		v := rng.Uint32()
		img.Pix[i] = byte(v)
		img.Pix[i+1] = byte(v >> 8)
		img.Pix[i+2] = byte(v >> 16)
		img.Pix[i+3] = 255
	}
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.NoCompression}
	if err := enc.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if buf.Len() <= 1<<20 {
		t.Fatalf("expected >1 MiB PNG fixture, got %d bytes", buf.Len())
	}

	// Default 1 MiB DecodeImage rejects it with ErrLimit.
	if _, err := DecodeImage(bytes.NewReader(buf.Bytes())); !errors.Is(err, ErrLimit) {
		t.Fatalf("DecodeImage error = %v, want ErrLimit", err)
	}
	// DecodeImageWithLimit at 4 MiB accepts it.
	decoded, err := DecodeImageWithLimit(bytes.NewReader(buf.Bytes()), 4<<20)
	if err != nil {
		t.Fatalf("DecodeImageWithLimit(4 MiB) failed: %v", err)
	}
	if decoded.Bounds().Dx() != 800 || decoded.Bounds().Dy() != 600 {
		t.Fatalf("decoded bounds = %v", decoded.Bounds())
	}
	if c := color.RGBAModel.Convert(decoded.At(0, 0)).(color.RGBA); c != img.RGBAAt(0, 0) {
		t.Fatalf("decoded pixel = %v, want %v", c, img.RGBAAt(0, 0))
	}
	// Invalid caps fail with ErrLimit.
	if _, err := DecodeImageWithLimit(bytes.NewReader(buf.Bytes()), 0); !errors.Is(err, ErrLimit) {
		t.Fatalf("expected ErrLimit for 0 limit, got %v", err)
	}
	if _, err := DecodeImageWithLimit(bytes.NewReader(buf.Bytes()), MaxEncodedImageBytes+1); !errors.Is(err, ErrLimit) {
		t.Fatalf("expected ErrLimit above MaxEncodedImageBytes, got %v", err)
	}
}

func TestWebPAndRasterVsSVGDecodeSeparation(t *testing.T) {
	// Minimal valid 1x1 VP8L lossless WebP data URL.
	const webpDataURL = "data:image/webp;base64,UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA=="
	img, err := DecodeDataURL(webpDataURL)
	if err != nil {
		t.Fatalf("DecodeDataURL(webp) failed: %v", err)
	}
	if img.Bounds().Dx() != 1 || img.Bounds().Dy() != 1 {
		t.Fatalf("webp bounds = %v, want 1x1", img.Bounds())
	}

	// DecodeRasterImageWithLimit must NOT fall back to SVG on <svg> bytes.
	const svgBytes = `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16"><rect width="16" height="16" fill="red"/></svg>`
	if _, err := DecodeRasterImageWithLimit(strings.NewReader(svgBytes), 1<<20); err == nil {
		t.Fatal("DecodeRasterImageWithLimit unexpectedly decoded <svg> payload")
	}

	// DecodeSVGImage decodes <svg> under an active ctx and honours cancelled ctx.
	svgImg, err := DecodeSVGImage(context.Background(), strings.NewReader(svgBytes))
	if err != nil || svgImg.Bounds().Dx() != 16 || svgImg.Bounds().Dy() != 16 {
		t.Fatalf("DecodeSVGImage = %v, %v", svgImg, err)
	}
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := DecodeSVGImage(canceledCtx, strings.NewReader(svgBytes)); !errors.Is(err, context.Canceled) {
		t.Fatalf("DecodeSVGImage(canceledCtx) = %v, want context.Canceled", err)
	}
}
