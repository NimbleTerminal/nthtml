package document

import (
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"golang.org/x/image/font/sfnt"
)

// Keep mutations small enough to explore structure rather than exhaust layout budgets.
func FuzzTTYNavigation(f *testing.F) {
	f.Add(`<p id="target">Hello <b>世界</b> é</p><a href="#target">jump</a>`, "世界", 20, -1, 100)
	f.Add("<pre>one\n\ttwo\x1b[31m</pre>", "two", 2, 0, 4)
	f.Add(`<table><tr><td rowspan="2">a</td><td>b</td></tr><tr><td>c</td></tr></table>`, "a", 80, 5, 0)
	f.Add(`<p>Inline <math><msup><mi>e</mi><mrow><mi>i</mi><mi>π</mi></mrow></msup><mo>+</mo><mn>1</mn><mo>=</mo><mn>0</mn></math></p>`, "π", 40, 0, 20)
	f.Add(`<math id="eq" display="block"><mfrac><mrow><a href="#eq"><mi>α</mi></a><mo>±</mo><msqrt><msup><mi>b</mi><mn>2</mn></msup><mo>−</mo><mn>4</mn><mi>a</mi><mi>c</mi></msqrt></mrow><mrow><mn>2</mn><mi>a</mi></mrow></mfrac></math>`, "α", 80, 2, 35)
	f.Add(`<math display="block"><mrow><mo>{</mo><mtable><mtr><mtd><mi>x</mi></mtd><mtd><mi>x</mi><mo>≥</mo><mn>0</mn></mtd></mtr><mtr><mtd><mo>−</mo><mi>x</mi></mtd><mtd><merror><mtext>neg</mtext></merror></mtd></mtr></mtable></mrow><mphantom><mn>99</mn></mphantom></math>`, "neg", 24, 0, 50)
	f.Fuzz(func(t *testing.T, source, query string, width, start, end int) {
		if len(source) > 4096 || len(query) > 1024 {
			t.Skip()
		}
		ctx := context.Background()
		d, err := Parse(ctx, strings.NewReader(source), Limits{Bytes: 4096, Nodes: 100, Depth: 16, Rules: 16})
		if err != nil {
			return
		}
		r, err := d.TTYLayout(ctx, width)
		if err != nil {
			return
		}
		index := r.TextIndex()
		a, b := index.Range(start, end)
		if a < 0 || a > b || b > len(index.Text) {
			t.Fatalf("invalid selection range %d:%d", a, b)
		}
		if selected := index.Selected(start, end); selected != index.Text[a:b] || !utf8.ValidString(selected) {
			t.Fatalf("invalid selected text %q", selected)
		}
		_ = index.Regions(start, end)
		_, _ = index.SourceAt(start)
		matches := index.Search(query)
		for _, m := range matches {
			if m.Start < 0 || m.End <= m.Start || m.End > len(index.Text) {
				t.Fatalf("invalid search match %+v in %q", m, index.Text)
			}
			_ = index.Regions(m.Start, m.End)
		}
		_ = r.ANSIHighlights(matches)
		_, _ = r.Fragment(query)
	})
}

func FuzzSVGRewrite(f *testing.F) {
	for _, s := range []string{
		`<svg viewBox="0 0 10 10"><path d="M0 0L10 10"/></svg>`,
		`<svg><script>bad</script><rect width="10" height="10"/></svg>`,
		`<svg><defs><linearGradient id="a"><stop offset="0"/></linearGradient></defs><rect fill="url(#a)"/></svg>`,
		`<svg><image href="https://example.com/a.png"/></svg>`,
		`<svg><g transform="translate(1e99,NaN)"><path d="M0"/></g></svg>`,
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, source string) {
		if len(source) > 8192 {
			t.Skip()
		}
		out, _, err := rewriteSVG(context.Background(), source)
		if err != nil {
			return
		}
		// Sanitization should be stable and must not expand attacker-controlled input.
		if len(out) > len(source) {
			t.Fatal("SVG rewrite expanded input")
		}
		again, skipped, err := rewriteSVG(context.Background(), out)
		if err != nil || again != out || len(skipped) != 0 {
			t.Fatalf("rewrite is not stable: %v, skipped %v", err, skipped)
		}
	})
}

func FuzzWOFFAndMathFont(f *testing.F) {
	for _, woffName := range []string{
		"stretchy.woff",
		"axisheight5000-verticalarrow14000.woff",
		"largeop-displayoperatorminheight2000-2AFF-italiccorrection3000.woff",
		"fraction-rulethickness10000.woff",
	} {
		if raw, err := os.ReadFile(filepath.Join("..", "internal", "conformance", "testdata", "wpt", "fonts", "math", woffName)); err == nil && len(raw) <= 16<<10 {
			f.Add(raw)
			if unpacked, err := unpackFontData(raw); err == nil {
				if mathTbl, ok := sfntTable(unpacked, "MATH"); ok {
					f.Add(mathTbl)
				}
			}
		}
	}
	initEmbeddedMathFont()
	if len(defaultMathRaw) > 0 {
		if gsubTbl, ok := sfntTable(defaultMathRaw, "GSUB"); ok && len(gsubTbl) <= 16<<10 {
			f.Add(gsubTbl)
		}
	}

	// Regression seed for 32-bit uint32 offset+length overflow in WOFF1 and SFNT table directories.
	var badWOFF [64]byte
	copy(badWOFF[0:4], "wOFF")
	copy(badWOFF[4:8], "OTTO")
	binary.BigEndian.PutUint32(badWOFF[8:12], 64)
	binary.BigEndian.PutUint16(badWOFF[12:14], 1)
	binary.BigEndian.PutUint32(badWOFF[16:20], 64)
	copy(badWOFF[44:48], "MATH")
	binary.BigEndian.PutUint32(badWOFF[48:52], 44)
	binary.BigEndian.PutUint32(badWOFF[52:56], 0x7fffffff)
	binary.BigEndian.PutUint32(badWOFF[56:60], 0x7fffffff)
	f.Add(badWOFF[:])

	var badSFNT [28]byte
	copy(badSFNT[0:4], "OTTO")
	binary.BigEndian.PutUint16(badSFNT[4:6], 1)
	copy(badSFNT[12:16], "MATH")
	binary.BigEndian.PutUint32(badSFNT[20:24], 16)
	binary.BigEndian.PutUint32(badSFNT[24:28], 0x7ffffff8)
	f.Add(badSFNT[:])

	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 256<<10 {
			t.Skip()
		}

		// 1. Direct table-parser reachability without needing a valid outer SFNT wrapper.
		mfDirect := &mathFont{upem: 1000}
		mfDirect.parseMATHTable(data)
		_ = mfDirect.constants(16)
		for gid := range mfDirect.kerns {
			_ = mfDirect.mathKern(gid, mathKernTopRight, 12, 16)
			break
		}
		_ = parseGSUBFeatureSingleSubst(data, "rtlm")
		_, _ = sfntTable(data, "MATH")

		// 2. WOFF 1.0 unpack + full SFNT/MATH font parsing and stretchy assembly solver.
		unpacked, err := unpackFontData(data)
		if err != nil {
			return
		}
		if len(unpacked) > maxUnpackedFontBytes {
			t.Fatalf("unpacked font size %d exceeds limit %d", len(unpacked), maxUnpackedFontBytes)
		}
		mf, err := parseMathFont(unpacked)
		if err != nil {
			return
		}
		_ = mf.constants(16)
		var buf sfnt.Buffer
		count := 0
		for gid := range mf.vertConstructions {
			_, _ = mf.shapeStretchyGlyph(&buf, gid, false, 64, 16)
			if count++; count >= 4 {
				break
			}
		}
		count = 0
		for gid := range mf.horizConstructions {
			_, _ = mf.shapeStretchyGlyph(&buf, gid, true, 64, 16)
			if count++; count >= 4 {
				break
			}
		}
	})
}
