package document

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

func TestFontSourceListAndFontSources(t *testing.T) {
	const page = `<style>
		@font-face {
			font-family: "Brand Sans";
			font-style: normal;
			font-weight: 400;
			src: url("/fonts/brand-regular.woff2") format("woff2"),
			     url('/fonts/brand-regular.woff') format('woff');
		}
		@media screen and (min-width: 300px) {
			@font-face {
				font-family: 'Brand Sans';
				font-style: italic;
				font-weight: 700;
				src: local("Brand Sans Bold Italic"), url(/fonts/brand-bolditalic.ttf) format(truetype);
			}
		}
		@font-face {
			font-family: VariableMono;
			font-style: oblique 12deg;
			font-weight: 100 900;
			src: url("/fonts/var-mono.woff");
		}
	</style><p>Hello</p>`

	d, err := Parse(context.Background(), strings.NewReader(page), Limits{})
	if err != nil {
		t.Fatal(err)
	}

	gotList := d.FontSourceList()
	wantList := []FontFaceSource{
		{
			Family: "Brand Sans",
			Weight: "400",
			Style:  "normal",
			Sources: []FontURL{
				{URL: "/fonts/brand-regular.woff2", Format: "woff2"},
				{URL: "/fonts/brand-regular.woff", Format: "woff"},
			},
		},
		{
			Family: "Brand Sans",
			Weight: "700",
			Style:  "italic",
			Sources: []FontURL{
				{URL: "/fonts/brand-bolditalic.ttf", Format: "truetype"},
			},
		},
		{
			Family: "VariableMono",
			Weight: "100 900",
			Style:  "oblique",
			Sources: []FontURL{
				{URL: "/fonts/var-mono.woff", Format: ""},
			},
		},
	}
	if !reflect.DeepEqual(gotList, wantList) {
		t.Fatalf("FontSourceList() =\n%+v\nwant\n%+v", gotList, wantList)
	}

	wantURLs := []string{
		"/fonts/brand-regular.woff2",
		"/fonts/brand-regular.woff",
		"/fonts/brand-bolditalic.ttf",
		"/fonts/var-mono.woff",
	}
	if gotURLs := d.FontSources(); !reflect.DeepEqual(gotURLs, wantURLs) {
		t.Fatalf("FontSources() = %+v, want %+v", gotURLs, wantURLs)
	}

	// Defensive copy check: mutating returned slices must not mutate Document.
	gotList[0].Family = "Mutated"
	gotList[0].Sources[0].URL = "mutated"
	if again := d.FontSourceList(); again[0].Family != "Brand Sans" || again[0].Sources[0].URL != "/fonts/brand-regular.woff2" {
		t.Fatalf("FontSourceList exposed internal slice state: %+v", again[0])
	}

	// Long signed CDN font URLs between 513 and 2048 bytes are retained.
	longURL := "https://cdn.example.com/fonts/brand.woff?sig=" + strings.Repeat("a", 900)
	dLong, err := Parse(context.Background(), strings.NewReader(`<style>@font-face{font-family:LongCDN;src:url("`+longURL+`") format("woff")}</style><p>x</p>`), Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if srcs := dLong.FontSources(); len(srcs) != 1 || srcs[0] != longURL {
		t.Fatalf("FontSources() dropped >512-byte URL: got %v", srcs)
	}
}

func TestWebFontVariantSelectionMatchesWeightAndStyle(t *testing.T) {
	// Use two distinct embedded fonts (proportional Go Regular vs wide Go Mono Bold)
	// under one custom @font-face family so weight selection produces measurably
	// different run widths.
	regBytes, err := MinimalFonts.Face("Go", "Regular")
	if err != nil {
		t.Fatal(err)
	}
	boldMonoBytes, err := MinimalFonts.Face("Go Mono", "Bold")
	if err != nil {
		t.Fatal(err)
	}

	const page = `<style>
		@font-face {
			font-family: "DualFace";
			font-weight: 400;
			font-style: normal;
			src: url("/fonts/dual-regular.woff2") format("woff2"), url("/fonts/dual-regular.ttf") format("truetype");
		}
		@font-face {
			font-family: "DualFace";
			font-weight: 700;
			font-style: normal;
			src: url("/fonts/dual-bold.ttf") format("truetype");
		}
		p { font-family: "DualFace"; font-size: 24px; }
	</style>
	<p><span id="reg">iiiiiiiiii</span></p>
	<p><strong id="bld">iiiiiiiiii</strong></p>`

	d, err := Parse(context.Background(), strings.NewReader(page), Limits{})
	if err != nil {
		t.Fatal(err)
	}
	// Only the .ttf fallback is populated in WebFonts (simulating host skipping .woff2).
	r, err := d.Render(context.Background(), Options{
		Width:   400,
		NoImage: true,
		WebFonts: map[string][]byte{
			"/fonts/dual-regular.ttf": regBytes,
			"/fonts/dual-bold.ttf":    boldMonoBytes,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	regBox, ok1 := r.AnchorBounds("reg")
	bldBox, ok2 := r.AnchorBounds("bld")
	if !ok1 || !ok2 {
		t.Fatalf("missing anchor bounds: reg=%v bld=%v", ok1, ok2)
	}
	// 10 narrow 'i' glyphs in proportional Go Regular are much narrower than 10 monospace 'i' glyphs in Go Mono Bold.
	if bldBox.Dx() <= regBox.Dx()+20 {
		t.Fatalf("expected bold variant (Go Mono) wider than regular variant (Go), got reg=%dpx bld=%dpx", regBox.Dx(), bldBox.Dx())
	}
}
