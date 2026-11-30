package document

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"math"
	"slices"
	"strings"
	"testing"

	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/sfnt"
)

// buildSFNTWithMATH appends a synthetic 'MATH' table to an existing SFNT font
// so tests can exercise every MATH subtable against real glyph outlines.
func buildSFNTWithMATH(baseSFNT, mathTable []byte) []byte {
	numTables := int(binary.BigEndian.Uint16(baseSFNT[4:6]))
	type rec struct {
		tag      string
		checksum uint32
		data     []byte
	}
	var tables []rec
	for i := range numTables {
		off := 12 + i*16
		tag := string(baseSFNT[off : off+4])
		if tag == "MATH" {
			continue
		}
		cs := binary.BigEndian.Uint32(baseSFNT[off+4 : off+8])
		tOff := int(binary.BigEndian.Uint32(baseSFNT[off+8 : off+12]))
		tLen := int(binary.BigEndian.Uint32(baseSFNT[off+12 : off+16]))
		tables = append(tables, rec{tag: tag, checksum: cs, data: baseSFNT[tOff : tOff+tLen]})
	}
	tables = append(tables, rec{tag: "MATH", checksum: 0x12345678, data: mathTable})
	slices.SortFunc(tables, func(a, b rec) int {
		return strings.Compare(a.tag, b.tag)
	})

	newCount := len(tables)
	entrySelector := 0
	searchRange := 16
	for searchRange*2 <= newCount*16 {
		searchRange *= 2
		entrySelector++
	}
	rangeShift := newCount*16 - searchRange

	var out bytes.Buffer
	out.Write(baseSFNT[:4])
	_ = binary.Write(&out, binary.BigEndian, uint16(newCount))
	_ = binary.Write(&out, binary.BigEndian, uint16(searchRange))
	_ = binary.Write(&out, binary.BigEndian, uint16(entrySelector))
	_ = binary.Write(&out, binary.BigEndian, uint16(rangeShift))

	dataOff := uint32(12 + newCount*16)
	for _, t := range tables {
		out.WriteString(t.tag)
		_ = binary.Write(&out, binary.BigEndian, t.checksum)
		_ = binary.Write(&out, binary.BigEndian, dataOff)
		_ = binary.Write(&out, binary.BigEndian, uint32(len(t.data)))
		dataOff += uint32((len(t.data) + 3) &^ 3)
	}
	for _, t := range tables {
		out.Write(t.data)
		for rem := (4 - len(t.data)%4) % 4; rem > 0; rem-- {
			out.WriteByte(0)
		}
	}
	return out.Bytes()
}

func packWOFF(sfntBytes []byte) []byte {
	numTables := int(binary.BigEndian.Uint16(sfntBytes[4:6]))
	type entry struct {
		tag      [4]byte
		checksum uint32
		orig     []byte
		comp     []byte
	}
	entries := make([]entry, numTables)
	for i := range numTables {
		rec := 12 + i*16
		var e entry
		copy(e.tag[:], sfntBytes[rec:rec+4])
		e.checksum = binary.BigEndian.Uint32(sfntBytes[rec+4 : rec+8])
		off := int(binary.BigEndian.Uint32(sfntBytes[rec+8 : rec+12]))
		length := int(binary.BigEndian.Uint32(sfntBytes[rec+12 : rec+16]))
		e.orig = sfntBytes[off : off+length]
		var zbuf bytes.Buffer
		zw := zlib.NewWriter(&zbuf)
		_, _ = zw.Write(e.orig)
		_ = zw.Close()
		if zbuf.Len() < len(e.orig) {
			e.comp = zbuf.Bytes()
		} else {
			e.comp = e.orig
		}
		entries[i] = e
	}

	var dataBuf bytes.Buffer
	dataStart := uint32(44 + numTables*20)
	var dirBuf bytes.Buffer
	for _, e := range entries {
		off := dataStart + uint32(dataBuf.Len())
		dirBuf.Write(e.tag[:])
		_ = binary.Write(&dirBuf, binary.BigEndian, off)
		_ = binary.Write(&dirBuf, binary.BigEndian, uint32(len(e.comp)))
		_ = binary.Write(&dirBuf, binary.BigEndian, uint32(len(e.orig)))
		_ = binary.Write(&dirBuf, binary.BigEndian, e.checksum)
		dataBuf.Write(e.comp)
		for rem := (4 - len(e.comp)%4) % 4; rem > 0; rem-- {
			dataBuf.WriteByte(0)
		}
	}

	totalLen := dataStart + uint32(dataBuf.Len())
	var hdr bytes.Buffer
	hdr.WriteString("wOFF")
	hdr.Write(sfntBytes[:4])
	_ = binary.Write(&hdr, binary.BigEndian, totalLen)
	_ = binary.Write(&hdr, binary.BigEndian, uint16(numTables))
	_ = binary.Write(&hdr, binary.BigEndian, uint16(0))
	_ = binary.Write(&hdr, binary.BigEndian, uint32(len(sfntBytes)))
	_ = binary.Write(&hdr, binary.BigEndian, uint16(1))
	_ = binary.Write(&hdr, binary.BigEndian, uint16(0))
	_ = binary.Write(&hdr, binary.BigEndian, uint32(0))
	_ = binary.Write(&hdr, binary.BigEndian, uint32(0))
	_ = binary.Write(&hdr, binary.BigEndian, uint32(0))
	_ = binary.Write(&hdr, binary.BigEndian, uint32(0))
	_ = binary.Write(&hdr, binary.BigEndian, uint32(0))
	hdr.Write(dirBuf.Bytes())
	hdr.Write(dataBuf.Bytes())
	return hdr.Bytes()
}

func TestMATHTableReaderAndWOFF(t *testing.T) {
	baseFont, err := sfnt.Parse(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	var buf sfnt.Buffer
	gidX, err := baseFont.GlyphIndex(&buf, 'x')
	if err != nil || gidX == 0 {
		t.Fatalf("GlyphIndex('x') = %d, %v", gidX, err)
	}
	gidParen, err := baseFont.GlyphIndex(&buf, '(')
	if err != nil || gidParen == 0 {
		t.Fatalf("GlyphIndex('(') = %d, %v", gidParen, err)
	}
	gidBar, err := baseFont.GlyphIndex(&buf, '|')
	if err != nil || gidBar == 0 {
		t.Fatalf("GlyphIndex('|') = %d, %v", gidBar, err)
	}
	upem := float64(baseFont.UnitsPerEm())

	// Build a complete binary MATH table containing MathConstants, MathGlyphInfo
	// (italic correction, top accent, extended shape, 4-corner MathKern), and
	// MathVariants (vertical size variants + GlyphAssembly).
	var mathBuf bytes.Buffer
	putU16 := func(v uint16) { _ = binary.Write(&mathBuf, binary.BigEndian, v) }
	putI16 := func(v int16) { _ = binary.Write(&mathBuf, binary.BigEndian, v) }
	putValRec := func(v int16) { putI16(v); putU16(0) }

	// Header (10 bytes): constants at 10, glyphInfo at 224, variants filled below.
	mcOffset := uint16(10)
	mgiOffset := uint16(10 + 214)

	// Build MathGlyphInfo subtable separately to know exact offsets.
	var mgi bytes.Buffer
	w16 := func(b *bytes.Buffer, v uint16) { _ = binary.Write(b, binary.BigEndian, v) }
	wi16 := func(b *bytes.Buffer, v int16) { _ = binary.Write(b, binary.BigEndian, v) }

	// ItalicsCorrection subtable for gidX = 240 DU
	var icSub bytes.Buffer
	w16(&icSub, 8) // coverage at offset 8
	w16(&icSub, 1) // count = 1
	wi16(&icSub, 240)
	w16(&icSub, 0)
	w16(&icSub, 1) // coverage format 1
	w16(&icSub, 1)
	w16(&icSub, uint16(gidX))

	// TopAccent subtable for gidX = 520 DU
	var taSub bytes.Buffer
	w16(&taSub, 8)
	w16(&taSub, 1)
	wi16(&taSub, 520)
	w16(&taSub, 0)
	w16(&taSub, 1)
	w16(&taSub, 1)
	w16(&taSub, uint16(gidX))

	// ExtendedShape coverage (format 2 range containing gidParen..gidParen)
	var extSub bytes.Buffer
	w16(&extSub, 2) // format 2
	w16(&extSub, 1) // rangeCount 1
	w16(&extSub, uint16(gidParen))
	w16(&extSub, uint16(gidParen))
	w16(&extSub, 0)

	// MathKernInfo for gidX: topRight has 1 height threshold (500 DU): <500 -> -80, >=500 -> +120
	var mkSub bytes.Buffer
	// header: covOff=12, count=1, record=(topRight=18, 0, 0, 0) -> 12 bytes
	w16(&mkSub, 12)
	w16(&mkSub, 1)
	w16(&mkSub, 18)
	w16(&mkSub, 0)
	w16(&mkSub, 0)
	w16(&mkSub, 0)
	// coverage at 12 (6 bytes)
	w16(&mkSub, 1)
	w16(&mkSub, 1)
	w16(&mkSub, uint16(gidX))
	// MathKern at 18: heightCount=1, height=[500], kerns=[-80, 120]
	w16(&mkSub, 1)
	wi16(&mkSub, 500)
	w16(&mkSub, 0)
	wi16(&mkSub, -80)
	w16(&mkSub, 0)
	wi16(&mkSub, 120)
	w16(&mkSub, 0)

	icRel := uint16(8)
	taRel := icRel + uint16(icSub.Len())
	extRel := taRel + uint16(taSub.Len())
	mkRel := extRel + uint16(extSub.Len())
	w16(&mgi, icRel)
	w16(&mgi, taRel)
	w16(&mgi, extRel)
	w16(&mgi, mkRel)
	mgi.Write(icSub.Bytes())
	mgi.Write(taSub.Bytes())
	mgi.Write(extSub.Bytes())
	mgi.Write(mkSub.Bytes())

	// Build MathVariants subtable: minConnectorOverlap=200, 1 vertical construction on gidParen
	var mv bytes.Buffer
	// MathVariants header (10 bytes + 1 vert offset = 12 bytes):
	// vCov at 12 (6 bytes -> 18), construction at 18
	w16(&mv, 200) // minConnectorOverlap
	w16(&mv, 12)  // vertGlyphCoverageOffset
	w16(&mv, 0)   // horizGlyphCoverageOffset
	w16(&mv, 1)   // vertGlyphCount
	w16(&mv, 0)   // horizGlyphCount
	w16(&mv, 18)  // vertGlyphConstructionOffsets[0]
	// vert coverage at 12:
	w16(&mv, 1)
	w16(&mv, 1)
	w16(&mv, uint16(gidParen))
	// MathGlyphConstruction at 18:
	// assemblyOffset = 4 + 2*4 = 12, variantCount = 2
	w16(&mv, 12)
	w16(&mv, 2)
	w16(&mv, uint16(gidParen))
	w16(&mv, 1500)
	w16(&mv, uint16(gidBar))
	w16(&mv, 3000)
	// GlyphAssembly at 18+12: italicsCorrection=90, partCount=2:
	// part 0: non-extender (start=0, end=400, full=2000)
	// part 1: extender (start=400, end=400, full=1500, flags=1)
	wi16(&mv, 90)
	w16(&mv, 0)
	w16(&mv, 2)
	w16(&mv, uint16(gidParen))
	w16(&mv, 0)
	w16(&mv, 400)
	w16(&mv, 2000)
	w16(&mv, 0)
	w16(&mv, uint16(gidBar))
	w16(&mv, 400)
	w16(&mv, 400)
	w16(&mv, 1500)
	w16(&mv, 1)

	mvOffset := mgiOffset + uint16(mgi.Len())
	putU16(1) // majorVersion
	putU16(0) // minorVersion
	putU16(mcOffset)
	putU16(mgiOffset)
	putU16(mvOffset)

	// MathConstants (214 bytes)
	putI16(75)   // scriptPercentScaleDown = 75%
	putI16(55)   // scriptScriptPercentScaleDown = 55%
	putU16(1200) // delimitedSubFormulaMinHeight
	putU16(2800) // displayOperatorMinHeight
	vals := make([]int16, 51)
	vals[1] = 512   // axisHeight
	vals[34] = 128  // fractionRuleThickness
	vals[36] = 640  // fractionDenomDisplayStyleGapMin
	vals[47] = 100  // radicalRuleThickness
	vals[49] = 300  // radicalKernBeforeDegree
	vals[50] = -600 // radicalKernAfterDegree
	for _, v := range vals {
		putValRec(v)
	}
	putI16(65) // radicalDegreeBottomRaisePercent = 65%

	mathBuf.Write(mgi.Bytes())
	mathBuf.Write(mv.Bytes())

	sfntWithMath := buildSFNTWithMATH(goregular.TTF, mathBuf.Bytes())
	woffBytes := packWOFF(sfntWithMath)

	unpacked, err := unpackFontData(woffBytes)
	if err != nil {
		t.Fatalf("unpackFontData: %v", err)
	}
	mf, err := parseMathFont(unpacked)
	if err != nil {
		t.Fatalf("parseMathFont: %v", err)
	}
	if !mf.hasMath || !mf.hasMathConstants {
		t.Fatalf("expected hasMath and hasMathConstants")
	}

	// Verify MathConstants at fontSize == upem (1 px per design unit!)
	mc := mf.constants(upem)
	if math.Abs(mc.scriptPercentScaleDown-0.75) > 1e-6 || math.Abs(mc.scriptScriptPercentScaleDown-0.55) > 1e-6 {
		t.Fatalf("scale downs = (%v, %v), want (0.75, 0.55)", mc.scriptPercentScaleDown, mc.scriptScriptPercentScaleDown)
	}
	if math.Abs(mc.axisHeight-512) > 1e-6 || math.Abs(mc.fractionRuleThickness-128) > 1e-6 || math.Abs(mc.fractionDenomDisplayStyleGapMin-640) > 1e-6 {
		t.Fatalf("constants mismatch: axis=%v rule=%v denomGap=%v", mc.axisHeight, mc.fractionRuleThickness, mc.fractionDenomDisplayStyleGapMin)
	}
	if math.Abs(mc.displayOperatorMinHeight-2800) > 1e-6 || math.Abs(mc.radicalKernAfterDegree-(-600)) > 1e-6 || math.Abs(mc.radicalDegreeBottomRaisePercent-0.65) > 1e-6 {
		t.Fatalf("radical/largeop constants mismatch: %+v", mc)
	}

	// Verify MathGlyphInfo
	if ic := mf.italicCorrection(gidX, upem); math.Abs(ic-240) > 1e-6 {
		t.Fatalf("italicCorrection = %v, want 240", ic)
	}
	if ta, ok := mf.topAccent(gidX, upem); !ok || math.Abs(ta-520) > 1e-6 {
		t.Fatalf("topAccent = %v (%v), want 520 (true)", ta, ok)
	}
	if !mf.isExtendedShape(gidParen) || mf.isExtendedShape(gidX) {
		t.Fatalf("extendedShape mismatch")
	}
	if kLow := mf.mathKern(gidX, mathKernTopRight, 400, upem); math.Abs(kLow-(-80)) > 1e-6 {
		t.Fatalf("mathKern low = %v, want -80", kLow)
	}
	if kHigh := mf.mathKern(gidX, mathKernTopRight, 600, upem); math.Abs(kHigh-120) > 1e-6 {
		t.Fatalf("mathKern high = %v, want 120", kHigh)
	}

	// Verify MathVariants: size variant selection and GlyphAssembly
	vSmall, ok := mf.shapeStretchyGlyph(&buf, gidParen, false, 2500, upem)
	if !ok || len(vSmall.placements) != 1 || vSmall.placements[0].glyph != gidBar {
		t.Fatalf("expected size variant gidBar for target 2500, got %+v (ok=%v)", vSmall, ok)
	}
	vTall, ok := mf.shapeStretchyGlyph(&buf, gidParen, false, 5000, upem)
	if !ok || len(vTall.placements) < 3 || vTall.ascent < 5000-1e-6 || math.Abs(vTall.italicCorrection-90) > 1e-6 {
		t.Fatalf("expected assembled glyph >= 5000 with ic=90, got %+v (ok=%v)", vTall, ok)
	}

	// Verify direct GlyphID rasterization produces visible ink
	canvas := image.NewRGBA(image.Rect(0, 0, 64, 64))
	mf.drawGlyphID(&buf, canvas, color.RGBA{R: 200, A: 255}, gidX, 8, 48, 32)
	inkPixels := 0
	for y := range 64 {
		for x := range 64 {
			if canvas.RGBAAt(x, y).A > 0 {
				inkPixels++
			}
		}
	}
	if inkPixels == 0 {
		t.Fatal("expected drawGlyphID to rasterize nonzero ink pixels")
	}

	// Verify @font-face + Options.WebFonts loads WOFF font cleanly in Render
	htmlSrc := `<style>@font-face { font-family: "TestMathWOFF"; src: url("/fonts/math/test.woff"); } p { font-family: "TestMathWOFF"; font-size: 20px; }</style><p>x</p>`
	res, err := Render(context.Background(), strings.NewReader(htmlSrc), Options{
		Width:    200,
		WebFonts: map[string][]byte{"/fonts/math/test.woff": woffBytes},
	})
	if err != nil || res.MissingGlyphs != 0 {
		t.Fatalf("Render with WOFF WebFont: err=%v missing=%d", err, res.MissingGlyphs)
	}

	// Verify fallback constants when font lacks a MATH table (Go Regular)
	mfFallback, err := parseMathFont(goregular.TTF)
	if err != nil {
		t.Fatal(err)
	}
	if mfFallback.hasMath {
		t.Fatal("Go Regular should not report hasMath")
	}
	fb := mfFallback.constants(24)
	if math.Abs(fb.scriptPercentScaleDown-0.71) > 1e-6 || math.Abs(fb.spaceAfterScript-1.0) > 1e-6 || fb.axisHeight <= 0 {
		t.Fatalf("unexpected non-MATH fallback constants: %+v", fb)
	}

	// Verify malformed WOFF / MATH slices never panic
	for _, bad := range [][]byte{
		[]byte("wOFFshort"),
		append([]byte("wOFFOTTO"), make([]byte, 60)...),
		buildSFNTWithMATH(goregular.TTF, []byte{0, 1, 0, 0, 0, 50, 0, 90, 0, 120}),
	} {
		if raw, err := unpackFontData(bad); err == nil {
			_, _ = parseMathFont(raw)
		}
	}
}
