package document

import (
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	"math"

	"golang.org/x/image/font"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

// mathConstantsRaw stores raw OpenType MATH.MathConstants fields in font design
// units (or integer percentages for percent fields).
type mathConstantsRaw struct {
	scriptPercentScaleDown                   int16
	scriptScriptPercentScaleDown             int16
	delimitedSubFormulaMinHeight             uint16
	displayOperatorMinHeight                 uint16
	mathLeading                              int16
	axisHeight                               int16
	accentBaseHeight                         int16
	flattenedAccentBaseHeight                int16
	subscriptShiftDown                       int16
	subscriptTopMax                          int16
	subscriptBaselineDropMin                 int16
	superscriptShiftUp                       int16
	superscriptShiftUpCramped                int16
	superscriptBottomMin                     int16
	superscriptBaselineDropMax               int16
	subSuperscriptGapMin                     int16
	superscriptBottomMaxWithSubscript        int16
	spaceAfterScript                         int16
	upperLimitGapMin                         int16
	upperLimitBaselineRiseMin                int16
	lowerLimitGapMin                         int16
	lowerLimitBaselineDropMin                int16
	stackTopShiftUp                          int16
	stackTopDisplayStyleShiftUp              int16
	stackBottomShiftDown                     int16
	stackBottomDisplayStyleShiftDown         int16
	stackGapMin                              int16
	stackDisplayStyleGapMin                  int16
	stretchStackTopShiftUp                   int16
	stretchStackBottomShiftDown              int16
	stretchStackGapAboveMin                  int16
	stretchStackGapBelowMin                  int16
	fractionNumeratorShiftUp                 int16
	fractionNumeratorDisplayStyleShiftUp     int16
	fractionDenominatorShiftDown             int16
	fractionDenominatorDisplayStyleShiftDown int16
	fractionNumeratorGapMin                  int16
	fractionNumDisplayStyleGapMin            int16
	fractionRuleThickness                    int16
	fractionDenominatorGapMin                int16
	fractionDenomDisplayStyleGapMin          int16
	skewedFractionHorizontalGap              int16
	skewedFractionVerticalGap                int16
	overbarVerticalGap                       int16
	overbarRuleThickness                     int16
	overbarExtraAscender                     int16
	underbarVerticalGap                      int16
	underbarRuleThickness                    int16
	underbarExtraDescender                   int16
	radicalVerticalGap                       int16
	radicalDisplayStyleVerticalGap           int16
	radicalRuleThickness                     int16
	radicalExtraAscender                     int16
	radicalKernBeforeDegree                  int16
	radicalKernAfterDegree                   int16
	radicalDegreeBottomRaisePercent          int16
}

// mathConstants holds MathML Core §5.1 constants scaled to CSS pixels for a
// specific font-size, with all spec fallbacks resolved.
type mathConstants struct {
	defaultRuleThickness                     float64
	scriptPercentScaleDown                   float64
	scriptScriptPercentScaleDown             float64
	displayOperatorMinHeight                 float64
	axisHeight                               float64
	accentBaseHeight                         float64
	subscriptShiftDown                       float64
	subscriptTopMax                          float64
	subscriptBaselineDropMin                 float64
	superscriptShiftUp                       float64
	superscriptShiftUpCramped                float64
	superscriptBottomMin                     float64
	superscriptBaselineDropMax               float64
	subSuperscriptGapMin                     float64
	superscriptBottomMaxWithSubscript        float64
	spaceAfterScript                         float64
	upperLimitGapMin                         float64
	upperLimitBaselineRiseMin                float64
	lowerLimitGapMin                         float64
	lowerLimitBaselineDropMin                float64
	stackTopShiftUp                          float64
	stackTopDisplayStyleShiftUp              float64
	stackBottomShiftDown                     float64
	stackBottomDisplayStyleShiftDown         float64
	stackGapMin                              float64
	stackDisplayStyleGapMin                  float64
	stretchStackTopShiftUp                   float64
	stretchStackBottomShiftDown              float64
	stretchStackGapAboveMin                  float64
	stretchStackGapBelowMin                  float64
	fractionNumeratorShiftUp                 float64
	fractionNumeratorDisplayStyleShiftUp     float64
	fractionDenominatorShiftDown             float64
	fractionDenominatorDisplayStyleShiftDown float64
	fractionNumeratorGapMin                  float64
	fractionNumDisplayStyleGapMin            float64
	fractionRuleThickness                    float64
	fractionDenominatorGapMin                float64
	fractionDenomDisplayStyleGapMin          float64
	overbarVerticalGap                       float64
	overbarExtraAscender                     float64
	underbarVerticalGap                      float64
	underbarExtraDescender                   float64
	radicalVerticalGap                       float64
	radicalDisplayStyleVerticalGap           float64
	radicalRuleThickness                     float64
	radicalExtraAscender                     float64
	radicalKernBeforeDegree                  float64
	radicalKernAfterDegree                   float64
	radicalDegreeBottomRaisePercent          float64
}

type mathKernCorner int

const (
	mathKernTopRight mathKernCorner = iota
	mathKernTopLeft
	mathKernBottomRight
	mathKernBottomLeft
)

type mathKernTable struct {
	heights []int16
	kerns   []int16
}

func (kt *mathKernTable) valueAt(heightDesignUnits float64) int16 {
	if kt == nil || len(kt.kerns) == 0 {
		return 0
	}
	for i, h := range kt.heights {
		if heightDesignUnits < float64(h) {
			return kt.kerns[i]
		}
	}
	return kt.kerns[len(kt.kerns)-1]
}

type mathGlyphVariant struct {
	glyph   sfnt.GlyphIndex
	advance uint16
}

type mathGlyphPart struct {
	glyph          sfnt.GlyphIndex
	startConnector uint16
	endConnector   uint16
	fullAdvance    uint16
	extender       bool
}

type mathGlyphAssembly struct {
	italicsCorrection int16
	parts             []mathGlyphPart
}

type mathGlyphConstruction struct {
	hasAssembly bool
	assembly    mathGlyphAssembly
	variants    []mathGlyphVariant
}

type mathFont struct {
	sfnt                  *sfnt.Font
	upem                  float64
	hasMath               bool
	hasMathConstants      bool
	hasMathVariants       bool
	raw                   mathConstantsRaw
	hasUnderlineThickness bool
	underlineThickness    int16
	hasXHeight            bool
	xHeight               int16
	hasCapHeight          bool
	capHeight             int16
	hasSubscriptYOffset   bool
	subscriptYOffset      int16
	hasSuperscriptYOffset bool
	superscriptYOffset    int16
	useTypoMetrics        bool
	typoAscender          int16
	typoDescender         int16
	typoLineGap           int16

	italicsCorrection   map[sfnt.GlyphIndex]int16
	topAccentAttachment map[sfnt.GlyphIndex]int16
	extendedShapes      map[sfnt.GlyphIndex]bool
	kerns               map[sfnt.GlyphIndex][4]*mathKernTable

	minConnectorOverlap uint16
	vertConstructions   map[sfnt.GlyphIndex]mathGlyphConstruction
	horizConstructions  map[sfnt.GlyphIndex]mathGlyphConstruction
	rtlm                map[sfnt.GlyphIndex]sfnt.GlyphIndex
}

type mathGlyphPlacement struct {
	glyph sfnt.GlyphIndex
	// dx and dy are CSS pixel offsets of the glyph's origin (left, alphabetic
	// baseline) relative to the shaped operator's (left, alphabetic baseline).
	dx, dy float64
}

type shapedMathGlyph struct {
	width            float64
	ascent           float64
	descent          float64
	inkAscent        float64
	inkDescent       float64
	italicCorrection float64
	topAccent        float64
	hasTopAccent     bool
	placements       []mathGlyphPlacement
}

func u16(b []byte, off int) uint16 {
	return binary.BigEndian.Uint16(b[off : off+2])
}

func i16(b []byte, off int) int16 {
	return int16(binary.BigEndian.Uint16(b[off : off+2]))
}

func parseMathFont(sfntData []byte) (*mathFont, error) {
	sf, err := sfnt.Parse(sfntData)
	if err != nil {
		return nil, err
	}
	upem := float64(sf.UnitsPerEm())
	if upem <= 0 {
		upem = 1000
	}
	mf := &mathFont{
		sfnt: sf,
		upem: upem,
	}
	if head, ok := sfntTable(sfntData, "head"); ok && len(head) >= 20 {
		if u := u16(head, 18); u > 0 {
			mf.upem = float64(u)
		}
	}
	if post, ok := sfntTable(sfntData, "post"); ok && len(post) >= 12 {
		mf.underlineThickness = i16(post, 10)
		mf.hasUnderlineThickness = true
	}
	if os2, ok := sfntTable(sfntData, "OS/2"); ok && len(os2) >= 74 {
		ver := u16(os2, 0)
		mf.subscriptYOffset = i16(os2, 16)
		mf.hasSubscriptYOffset = true
		mf.superscriptYOffset = i16(os2, 24)
		mf.hasSuperscriptYOffset = true
		fsSel := u16(os2, 62)
		mf.useTypoMetrics = fsSel&0x0080 != 0
		mf.typoAscender = i16(os2, 68)
		mf.typoDescender = i16(os2, 70)
		mf.typoLineGap = i16(os2, 72)
		if ver >= 2 && len(os2) >= 88 {
			mf.xHeight = i16(os2, 86)
			mf.hasXHeight = true
		}
		if ver >= 2 && len(os2) >= 90 {
			mf.capHeight = i16(os2, 88)
			mf.hasCapHeight = true
		}
	}
	if gsub, ok := sfntTable(sfntData, "GSUB"); ok {
		mf.rtlm = parseGSUBFeatureSingleSubst(gsub, "rtlm")
	}
	if mathTbl, ok := sfntTable(sfntData, "MATH"); ok {
		mf.parseMATHTable(mathTbl)
	}
	return mf, nil
}

func (mf *mathFont) parseMATHTable(m []byte) {
	if len(m) < 10 {
		return
	}
	major := u16(m, 0)
	if major != 1 {
		return
	}
	mf.hasMath = true
	mcOff := int(u16(m, 4))
	mgiOff := int(u16(m, 6))
	mvOff := int(u16(m, 8))

	if mcOff > 0 && mcOff+214 <= len(m) {
		mc := m[mcOff:]
		val := func(idx int) int16 { return i16(mc, 8+4*idx) }
		mf.raw = mathConstantsRaw{
			scriptPercentScaleDown:                   i16(mc, 0),
			scriptScriptPercentScaleDown:             i16(mc, 2),
			delimitedSubFormulaMinHeight:             u16(mc, 4),
			displayOperatorMinHeight:                 u16(mc, 6),
			mathLeading:                              val(0),
			axisHeight:                               val(1),
			accentBaseHeight:                         val(2),
			flattenedAccentBaseHeight:                val(3),
			subscriptShiftDown:                       val(4),
			subscriptTopMax:                          val(5),
			subscriptBaselineDropMin:                 val(6),
			superscriptShiftUp:                       val(7),
			superscriptShiftUpCramped:                val(8),
			superscriptBottomMin:                     val(9),
			superscriptBaselineDropMax:               val(10),
			subSuperscriptGapMin:                     val(11),
			superscriptBottomMaxWithSubscript:        val(12),
			spaceAfterScript:                         val(13),
			upperLimitGapMin:                         val(14),
			upperLimitBaselineRiseMin:                val(15),
			lowerLimitGapMin:                         val(16),
			lowerLimitBaselineDropMin:                val(17),
			stackTopShiftUp:                          val(18),
			stackTopDisplayStyleShiftUp:              val(19),
			stackBottomShiftDown:                     val(20),
			stackBottomDisplayStyleShiftDown:         val(21),
			stackGapMin:                              val(22),
			stackDisplayStyleGapMin:                  val(23),
			stretchStackTopShiftUp:                   val(24),
			stretchStackBottomShiftDown:              val(25),
			stretchStackGapAboveMin:                  val(26),
			stretchStackGapBelowMin:                  val(27),
			fractionNumeratorShiftUp:                 val(28),
			fractionNumeratorDisplayStyleShiftUp:     val(29),
			fractionDenominatorShiftDown:             val(30),
			fractionDenominatorDisplayStyleShiftDown: val(31),
			fractionNumeratorGapMin:                  val(32),
			fractionNumDisplayStyleGapMin:            val(33),
			fractionRuleThickness:                    val(34),
			fractionDenominatorGapMin:                val(35),
			fractionDenomDisplayStyleGapMin:          val(36),
			skewedFractionHorizontalGap:              val(37),
			skewedFractionVerticalGap:                val(38),
			overbarVerticalGap:                       val(39),
			overbarRuleThickness:                     val(40),
			overbarExtraAscender:                     val(41),
			underbarVerticalGap:                      val(42),
			underbarRuleThickness:                    val(43),
			underbarExtraDescender:                   val(44),
			radicalVerticalGap:                       val(45),
			radicalDisplayStyleVerticalGap:           val(46),
			radicalRuleThickness:                     val(47),
			radicalExtraAscender:                     val(48),
			radicalKernBeforeDegree:                  val(49),
			radicalKernAfterDegree:                   val(50),
			radicalDegreeBottomRaisePercent:          i16(mc, 212),
		}
		mf.hasMathConstants = true
	}

	if mgiOff > 0 && mgiOff+8 <= len(m) {
		mf.parseMathGlyphInfo(m[mgiOff:])
	}
	if mvOff > 0 && mvOff+10 <= len(m) {
		mf.parseMathVariants(m[mvOff:])
	}
}

func parseCoverageGlyphs(table []byte, covOff int) []sfnt.GlyphIndex {
	if covOff <= 0 || covOff+4 > len(table) {
		return nil
	}
	s := table[covOff:]
	format := u16(s, 0)
	count := int(u16(s, 2))
	if count <= 0 || count > 65536 {
		return nil
	}
	switch format {
	case 1:
		if 4+2*count > len(s) {
			return nil
		}
		out := make([]sfnt.GlyphIndex, count)
		for i := range count {
			out[i] = sfnt.GlyphIndex(u16(s, 4+2*i))
		}
		return out
	case 2:
		if 4+6*count > len(s) {
			return nil
		}
		var out []sfnt.GlyphIndex
		for i := range count {
			start := u16(s, 4+6*i)
			end := u16(s, 4+6*i+2)
			startIdx := int(u16(s, 4+6*i+4))
			if end < start {
				return nil
			}
			span := int(end-start) + 1
			if startIdx+span > 65536 {
				return nil
			}
			for len(out) < startIdx+span {
				out = append(out, 0)
			}
			for g := start; ; g++ {
				out[startIdx+int(g-start)] = sfnt.GlyphIndex(g)
				if g == end {
					break
				}
			}
		}
		return out
	}
	return nil
}

func parseMathValueCoverageMap(sub []byte) map[sfnt.GlyphIndex]int16 {
	if len(sub) < 4 {
		return nil
	}
	covOff := int(u16(sub, 0))
	count := int(u16(sub, 2))
	if count <= 0 || 4+4*count > len(sub) {
		return nil
	}
	glyphs := parseCoverageGlyphs(sub, covOff)
	if len(glyphs) == 0 {
		return nil
	}
	n := min(count, len(glyphs))
	out := make(map[sfnt.GlyphIndex]int16, n)
	for i := range n {
		out[glyphs[i]] = i16(sub, 4+4*i)
	}
	return out
}

func (mf *mathFont) parseMathGlyphInfo(mgi []byte) {
	icOff := int(u16(mgi, 0))
	taOff := int(u16(mgi, 2))
	extOff := int(u16(mgi, 4))
	mkOff := int(u16(mgi, 6))

	if icOff > 0 && icOff < len(mgi) {
		mf.italicsCorrection = parseMathValueCoverageMap(mgi[icOff:])
	}
	if taOff > 0 && taOff < len(mgi) {
		mf.topAccentAttachment = parseMathValueCoverageMap(mgi[taOff:])
	}
	if extOff > 0 && extOff < len(mgi) {
		glyphs := parseCoverageGlyphs(mgi, extOff)
		if len(glyphs) > 0 {
			mf.extendedShapes = make(map[sfnt.GlyphIndex]bool, len(glyphs))
			for _, g := range glyphs {
				mf.extendedShapes[g] = true
			}
		}
	}
	if mkOff > 0 && mkOff+4 <= len(mgi) {
		mki := mgi[mkOff:]
		covOff := int(u16(mki, 0))
		count := int(u16(mki, 2))
		if count > 0 && 4+8*count <= len(mki) {
			glyphs := parseCoverageGlyphs(mki, covOff)
			n := min(count, len(glyphs))
			if n > 0 {
				mf.kerns = make(map[sfnt.GlyphIndex][4]*mathKernTable, n)
				for i := range n {
					var rec [4]*mathKernTable
					hasAny := false
					for c := range 4 {
						kOff := int(u16(mki, 4+8*i+2*c))
						if kOff > 0 && kOff+2 <= len(mki) {
							if kt := parseMathKernSubtable(mki[kOff:]); kt != nil {
								rec[c] = kt
								hasAny = true
							}
						}
					}
					if hasAny {
						mf.kerns[glyphs[i]] = rec
					}
				}
			}
		}
	}
}

func parseMathKernSubtable(b []byte) *mathKernTable {
	if len(b) < 6 {
		return nil
	}
	hCount := int(u16(b, 0))
	if hCount > 256 || 2+4*hCount+4*(hCount+1) > len(b) {
		return nil
	}
	heights := make([]int16, hCount)
	for i := range hCount {
		heights[i] = i16(b, 2+4*i)
	}
	kerns := make([]int16, hCount+1)
	kBase := 2 + 4*hCount
	for i := range hCount + 1 {
		kerns[i] = i16(b, kBase+4*i)
	}
	return &mathKernTable{heights: heights, kerns: kerns}
}

func (mf *mathFont) parseMathVariants(mv []byte) {
	mf.minConnectorOverlap = u16(mv, 0)
	vCovOff := int(u16(mv, 2))
	hCovOff := int(u16(mv, 4))
	vCount := int(u16(mv, 6))
	hCount := int(u16(mv, 8))
	if 10+2*(vCount+hCount) > len(mv) {
		return
	}
	mf.hasMathVariants = true
	if vCount > 0 && vCovOff > 0 {
		vGlyphs := parseCoverageGlyphs(mv, vCovOff)
		n := min(vCount, len(vGlyphs))
		if n > 0 {
			mf.vertConstructions = make(map[sfnt.GlyphIndex]mathGlyphConstruction, n)
			for i := range n {
				cOff := int(u16(mv, 10+2*i))
				if cOff > 0 && cOff < len(mv) {
					if c, ok := parseGlyphConstruction(mv[cOff:]); ok {
						mf.vertConstructions[vGlyphs[i]] = c
					}
				}
			}
		}
	}
	if hCount > 0 && hCovOff > 0 {
		hGlyphs := parseCoverageGlyphs(mv, hCovOff)
		n := min(hCount, len(hGlyphs))
		if n > 0 {
			mf.horizConstructions = make(map[sfnt.GlyphIndex]mathGlyphConstruction, n)
			base := 10 + 2*vCount
			for i := range n {
				cOff := int(u16(mv, base+2*i))
				if cOff > 0 && cOff < len(mv) {
					if c, ok := parseGlyphConstruction(mv[cOff:]); ok {
						mf.horizConstructions[hGlyphs[i]] = c
					}
				}
			}
		}
	}
}

func parseGlyphConstruction(b []byte) (mathGlyphConstruction, bool) {
	if len(b) < 4 {
		return mathGlyphConstruction{}, false
	}
	asmOff := int(u16(b, 0))
	vCount := int(u16(b, 2))
	if vCount > 4096 || 4+4*vCount > len(b) {
		return mathGlyphConstruction{}, false
	}
	var out mathGlyphConstruction
	if vCount > 0 {
		out.variants = make([]mathGlyphVariant, vCount)
		for i := range vCount {
			out.variants[i] = mathGlyphVariant{
				glyph:   sfnt.GlyphIndex(u16(b, 4+4*i)),
				advance: u16(b, 4+4*i+2),
			}
		}
	}
	if asmOff > 0 && asmOff+6 <= len(b) {
		ga := b[asmOff:]
		ic := i16(ga, 0)
		pCount := int(u16(ga, 4))
		if pCount > 0 && pCount <= 256 && 6+10*pCount <= len(ga) {
			parts := make([]mathGlyphPart, pCount)
			for i := range pCount {
				off := 6 + 10*i
				parts[i] = mathGlyphPart{
					glyph:          sfnt.GlyphIndex(u16(ga, off)),
					startConnector: u16(ga, off+2),
					endConnector:   u16(ga, off+4),
					fullAdvance:    u16(ga, off+6),
					extender:       u16(ga, off+8)&0x0001 != 0,
				}
			}
			out.hasAssembly = true
			out.assembly = mathGlyphAssembly{
				italicsCorrection: ic,
				parts:             parts,
			}
		}
	}
	return out, true
}

func parseGSUBFeatureSingleSubst(gsub []byte, wantFeature string) map[sfnt.GlyphIndex]sfnt.GlyphIndex {
	if len(gsub) < 10 {
		return nil
	}
	featListOff := int(u16(gsub, 6))
	lookupListOff := int(u16(gsub, 8))
	if featListOff <= 0 || lookupListOff <= 0 || featListOff+2 > len(gsub) || lookupListOff+2 > len(gsub) {
		return nil
	}
	fl := gsub[featListOff:]
	ll := gsub[lookupListOff:]
	fCount := int(u16(fl, 0))
	lCount := int(u16(ll, 0))
	if 2+6*fCount > len(fl) || 2+2*lCount > len(ll) {
		return nil
	}
	var out map[sfnt.GlyphIndex]sfnt.GlyphIndex
	for i := range fCount {
		tag := string(fl[2+6*i : 2+6*i+4])
		if tag != wantFeature {
			continue
		}
		fOff := int(u16(fl, 2+6*i+4))
		if fOff <= 0 || fOff+4 > len(fl) {
			continue
		}
		feat := fl[fOff:]
		idxCount := int(u16(feat, 2))
		if 4+2*idxCount > len(feat) {
			continue
		}
		for j := range idxCount {
			lIdx := int(u16(feat, 4+2*j))
			if lIdx >= lCount {
				continue
			}
			lOff := int(u16(ll, 2+2*lIdx))
			if lOff <= 0 || lOff+6 > len(ll) {
				continue
			}
			lookup := ll[lOff:]
			lType := u16(lookup, 0)
			subCount := int(u16(lookup, 4))
			if lType != 1 || 6+2*subCount > len(lookup) {
				continue
			}
			for k := range subCount {
				sOff := int(u16(lookup, 6+2*k))
				if sOff <= 0 || sOff+6 > len(lookup) {
					continue
				}
				sub := lookup[sOff:]
				substFmt := u16(sub, 0)
				covOff := int(u16(sub, 2))
				glyphs := parseCoverageGlyphs(sub, covOff)
				switch substFmt {
				case 1:
					delta := i16(sub, 4)
					for _, g := range glyphs {
						if out == nil {
							out = map[sfnt.GlyphIndex]sfnt.GlyphIndex{}
						}
						out[g] = sfnt.GlyphIndex(uint16(int(g) + int(delta)))
					}
				case 2:
					gCount := int(u16(sub, 4))
					if 6+2*gCount <= len(sub) {
						for m := range min(gCount, len(glyphs)) {
							if out == nil {
								out = map[sfnt.GlyphIndex]sfnt.GlyphIndex{}
							}
							out[glyphs[m]] = sfnt.GlyphIndex(u16(sub, 6+2*m))
						}
					}
				}
			}
		}
	}
	return out
}

// constants resolves MathML Core §5.1 layout constants in CSS pixels for fontSize.
func (mf *mathFont) constants(fontSize float64) mathConstants {
	if mf == nil || fontSize <= 0 {
		return mathConstants{
			scriptPercentScaleDown:          0.71,
			scriptScriptPercentScaleDown:    0.5041,
			spaceAfterScript:                fontSize / 24.0,
			radicalKernBeforeDegree:         (5.0 / 18.0) * fontSize,
			radicalKernAfterDegree:          (-10.0 / 18.0) * fontSize,
			radicalDegreeBottomRaisePercent: 0.6,
		}
	}
	du := func(v float64) float64 {
		return v * fontSize / mf.upem
	}
	defRule := 0.0
	if mf.hasUnderlineThickness {
		defRule = du(float64(mf.underlineThickness))
	}
	xH := 0.0
	if mf.hasXHeight {
		xH = du(float64(mf.xHeight))
	}

	c := mathConstants{
		defaultRuleThickness:              defRule,
		scriptPercentScaleDown:            0.71,
		scriptScriptPercentScaleDown:      0.5041,
		axisHeight:                        0.5 * xH,
		accentBaseHeight:                  xH,
		subscriptTopMax:                   0.8 * xH,
		superscriptBottomMin:              0.25 * xH,
		subSuperscriptGapMin:              4 * defRule,
		superscriptBottomMaxWithSubscript: 0.8 * xH,
		spaceAfterScript:                  fontSize / 24.0,
		stackGapMin:                       3 * defRule,
		stackDisplayStyleGapMin:           7 * defRule,
		fractionNumeratorGapMin:           defRule,
		fractionNumDisplayStyleGapMin:     3 * defRule,
		fractionRuleThickness:             defRule,
		fractionDenominatorGapMin:         defRule,
		fractionDenomDisplayStyleGapMin:   3 * defRule,
		overbarVerticalGap:                3 * defRule,
		overbarExtraAscender:              defRule,
		underbarVerticalGap:               3 * defRule,
		underbarExtraDescender:            defRule,
		radicalVerticalGap:                1.25 * defRule,
		radicalDisplayStyleVerticalGap:    defRule + 0.25*xH,
		radicalRuleThickness:              defRule,
		radicalExtraAscender:              defRule,
		radicalKernBeforeDegree:           (5.0 / 18.0) * fontSize,
		radicalKernAfterDegree:            (-10.0 / 18.0) * fontSize,
		radicalDegreeBottomRaisePercent:   0.6,
	}
	if mf.hasSubscriptYOffset {
		c.subscriptShiftDown = du(float64(mf.subscriptYOffset))
	}
	if mf.hasSuperscriptYOffset {
		c.superscriptShiftUp = du(float64(mf.superscriptYOffset))
	}
	if !mf.hasMathConstants {
		return c
	}

	r := mf.raw
	if r.scriptPercentScaleDown > 0 {
		c.scriptPercentScaleDown = float64(r.scriptPercentScaleDown) / 100.0
	}
	if r.scriptScriptPercentScaleDown > 0 {
		c.scriptScriptPercentScaleDown = float64(r.scriptScriptPercentScaleDown) / 100.0
	}
	c.displayOperatorMinHeight = du(float64(r.displayOperatorMinHeight))
	c.axisHeight = du(float64(r.axisHeight))
	c.accentBaseHeight = du(float64(r.accentBaseHeight))
	c.subscriptShiftDown = du(float64(r.subscriptShiftDown))
	c.subscriptTopMax = du(float64(r.subscriptTopMax))
	c.subscriptBaselineDropMin = du(float64(r.subscriptBaselineDropMin))
	c.superscriptShiftUp = du(float64(r.superscriptShiftUp))
	c.superscriptShiftUpCramped = du(float64(r.superscriptShiftUpCramped))
	c.superscriptBottomMin = du(float64(r.superscriptBottomMin))
	c.superscriptBaselineDropMax = du(float64(r.superscriptBaselineDropMax))
	c.subSuperscriptGapMin = du(float64(r.subSuperscriptGapMin))
	c.superscriptBottomMaxWithSubscript = du(float64(r.superscriptBottomMaxWithSubscript))
	c.spaceAfterScript = du(float64(r.spaceAfterScript))
	c.upperLimitGapMin = du(float64(r.upperLimitGapMin))
	c.upperLimitBaselineRiseMin = du(float64(r.upperLimitBaselineRiseMin))
	c.lowerLimitGapMin = du(float64(r.lowerLimitGapMin))
	c.lowerLimitBaselineDropMin = du(float64(r.lowerLimitBaselineDropMin))
	c.stackTopShiftUp = du(float64(r.stackTopShiftUp))
	c.stackTopDisplayStyleShiftUp = du(float64(r.stackTopDisplayStyleShiftUp))
	c.stackBottomShiftDown = du(float64(r.stackBottomShiftDown))
	c.stackBottomDisplayStyleShiftDown = du(float64(r.stackBottomDisplayStyleShiftDown))
	c.stackGapMin = du(float64(r.stackGapMin))
	c.stackDisplayStyleGapMin = du(float64(r.stackDisplayStyleGapMin))
	c.stretchStackTopShiftUp = du(float64(r.stretchStackTopShiftUp))
	c.stretchStackBottomShiftDown = du(float64(r.stretchStackBottomShiftDown))
	c.stretchStackGapAboveMin = du(float64(r.stretchStackGapAboveMin))
	c.stretchStackGapBelowMin = du(float64(r.stretchStackGapBelowMin))
	c.fractionNumeratorShiftUp = du(float64(r.fractionNumeratorShiftUp))
	c.fractionNumeratorDisplayStyleShiftUp = du(float64(r.fractionNumeratorDisplayStyleShiftUp))
	c.fractionDenominatorShiftDown = du(float64(r.fractionDenominatorShiftDown))
	c.fractionDenominatorDisplayStyleShiftDown = du(float64(r.fractionDenominatorDisplayStyleShiftDown))
	c.fractionNumeratorGapMin = du(float64(r.fractionNumeratorGapMin))
	c.fractionNumDisplayStyleGapMin = du(float64(r.fractionNumDisplayStyleGapMin))
	c.fractionRuleThickness = du(float64(r.fractionRuleThickness))
	c.fractionDenominatorGapMin = du(float64(r.fractionDenominatorGapMin))
	c.fractionDenomDisplayStyleGapMin = du(float64(r.fractionDenomDisplayStyleGapMin))
	c.overbarVerticalGap = du(float64(r.overbarVerticalGap))
	c.overbarExtraAscender = du(float64(r.overbarExtraAscender))
	c.underbarVerticalGap = du(float64(r.underbarVerticalGap))
	c.underbarExtraDescender = du(float64(r.underbarExtraDescender))
	c.radicalVerticalGap = du(float64(r.radicalVerticalGap))
	c.radicalDisplayStyleVerticalGap = du(float64(r.radicalDisplayStyleVerticalGap))
	c.radicalRuleThickness = du(float64(r.radicalRuleThickness))
	c.radicalExtraAscender = du(float64(r.radicalExtraAscender))
	c.radicalKernBeforeDegree = du(float64(r.radicalKernBeforeDegree))
	c.radicalKernAfterDegree = du(float64(r.radicalKernAfterDegree))
	c.radicalDegreeBottomRaisePercent = float64(r.radicalDegreeBottomRaisePercent) / 100.0
	return c
}

func (mf *mathFont) italicCorrection(gid sfnt.GlyphIndex, fontSize float64) float64 {
	if mf == nil {
		return 0
	}
	v, ok := mf.italicsCorrection[gid]
	if !ok {
		return 0
	}
	return float64(v) * fontSize / mf.upem
}

func (mf *mathFont) topAccent(gid sfnt.GlyphIndex, fontSize float64) (float64, bool) {
	if mf == nil {
		return 0, false
	}
	v, ok := mf.topAccentAttachment[gid]
	if !ok {
		return 0, false
	}
	return float64(v) * fontSize / mf.upem, true
}

func (mf *mathFont) isExtendedShape(gid sfnt.GlyphIndex) bool {
	return mf != nil && mf.extendedShapes[gid]
}

func (mf *mathFont) mathKern(gid sfnt.GlyphIndex, corner mathKernCorner, heightPx, fontSize float64) float64 {
	if mf == nil || fontSize <= 0 || mf.kerns == nil {
		return 0
	}
	rec, ok := mf.kerns[gid]
	if !ok || corner < 0 || int(corner) >= len(rec) || rec[corner] == nil {
		return 0
	}
	hDU := heightPx * mf.upem / fontSize
	return float64(rec[corner].valueAt(hDU)) * fontSize / mf.upem
}

// glyphMetricsDesign returns (advance, inkAscent, inkDescent) in design units.
func (mf *mathFont) glyphMetricsDesign(buf *sfnt.Buffer, gid sfnt.GlyphIndex) (advance, ascent, descent float64) {
	if mf == nil || mf.sfnt == nil {
		return 0, 0, 0
	}
	ppem := fixed.Int26_6(math.Round(mf.upem * 64))
	if ppem <= 0 {
		ppem = fixed.I(1000)
	}
	scale := mf.upem / float64(ppem)
	if adv, err := mf.sfnt.GlyphAdvance(buf, gid, ppem, font.HintingNone); err == nil {
		advance = float64(adv) * scale
	}
	if segs, err := mf.sfnt.LoadGlyph(buf, gid, ppem, nil); err == nil && len(segs) > 0 {
		b := segs.Bounds()
		if b.Min.X < b.Max.X || b.Min.Y < b.Max.Y {
			ascent = -float64(b.Min.Y) * scale
			descent = float64(b.Max.Y) * scale
		}
	}
	return advance, ascent, descent
}

func (mf *mathFont) measureGlyph(buf *sfnt.Buffer, gid sfnt.GlyphIndex, fontSize float64) shapedMathGlyph {
	advDU, ascDU, descDU := mf.glyphMetricsDesign(buf, gid)
	s := fontSize / mf.upem
	ta, hasTA := mf.topAccent(gid, fontSize)
	return shapedMathGlyph{
		width:            advDU * s,
		ascent:           ascDU * s,
		descent:          descDU * s,
		inkAscent:        ascDU * s,
		inkDescent:       descDU * s,
		italicCorrection: mf.italicCorrection(gid, fontSize),
		topAccent:        ta,
		hasTopAccent:     hasTA,
		placements:       []mathGlyphPlacement{{glyph: gid}},
	}
}

// validGlyphAssembly implements MathML Core §5.3.1 validation rules.
func (mf *mathFont) validGlyphAssembly(asm mathGlyphAssembly) (nExt, nNonExt int, sExt, sNonExt, sExtNonOverlapping float64, ok bool) {
	if len(asm.parts) == 0 {
		return 0, 0, 0, 0, 0, false
	}
	omin := float64(mf.minConnectorOverlap)
	for i, p := range asm.parts {
		if p.extender {
			nExt++
			sExt += float64(p.fullAdvance)
		} else {
			nNonExt++
			sNonExt += float64(p.fullAdvance)
		}
		if (i > 0 || p.extender) && float64(p.startConnector) < omin {
			return 0, 0, 0, 0, 0, false
		}
		if (i+1 < len(asm.parts) || p.extender) && float64(p.endConnector) < omin {
			return 0, 0, 0, 0, 0, false
		}
	}
	if nExt <= 0 {
		return 0, 0, 0, 0, 0, false
	}
	sExtNonOverlapping = sExt - omin*float64(nExt)
	if sExtNonOverlapping <= 0 {
		return 0, 0, 0, 0, 0, false
	}
	return nExt, nNonExt, sExt, sNonExt, sExtNonOverlapping, true
}

// preferredBlockStretchWidth implements MathML Core §5.3.2 preferred inline size
// of a glyph stretched along the block axis.
func (mf *mathFont) preferredBlockStretchWidth(buf *sfnt.Buffer, gid sfnt.GlyphIndex, fontSize float64) float64 {
	adv, _, _ := mf.glyphMetricsDesign(buf, gid)
	maxW := adv
	if c, ok := mf.vertConstructions[gid]; ok {
		for _, v := range c.variants {
			w, _, _ := mf.glyphMetricsDesign(buf, v.glyph)
			maxW = max(maxW, w)
		}
		if c.hasAssembly {
			if _, _, _, _, _, valid := mf.validGlyphAssembly(c.assembly); valid {
				for _, p := range c.assembly.parts {
					w, _, _ := mf.glyphMetricsDesign(buf, p.glyph)
					maxW = max(maxW, w)
				}
			}
		}
	}
	return maxW * fontSize / mf.upem
}

func (mf *mathFont) canStretchGlyph(gid sfnt.GlyphIndex, horizontal bool) bool {
	if mf == nil {
		return false
	}
	if horizontal {
		_, ok := mf.horizConstructions[gid]
		return ok
	}
	_, ok := mf.vertConstructions[gid]
	return ok
}

// shapeStretchyGlyph implements MathML Core §5.3.1 and §5.3.2 to stretch gid to
// targetPx along the horizontal (inline) or vertical (block) axis.
func (mf *mathFont) shapeStretchyGlyph(buf *sfnt.Buffer, gid sfnt.GlyphIndex, horizontal bool, targetPx, fontSize float64) (shapedMathGlyph, bool) {
	if mf == nil || fontSize <= 0 {
		return shapedMathGlyph{}, false
	}
	var c mathGlyphConstruction
	var ok bool
	if horizontal {
		c, ok = mf.horizConstructions[gid]
	} else {
		c, ok = mf.vertConstructions[gid]
	}
	if !ok {
		return shapedMathGlyph{}, false
	}

	base := mf.measureGlyph(buf, gid, fontSize)
	baseSize := base.ascent + base.descent
	if horizontal {
		baseSize = base.width
	}
	if baseSize >= targetPx-1e-6 {
		return base, true
	}

	targetDU := targetPx * mf.upem / fontSize
	lastTried := base
	for _, v := range c.variants {
		cand := mf.measureGlyph(buf, v.glyph, fontSize)
		if horizontal && cand.width <= 0 {
			continue
		}
		lastTried = cand
		if float64(v.advance) >= targetDU-1e-6 {
			return cand, true
		}
	}

	if c.hasAssembly {
		if assembled, valid := mf.shapeAssembly(buf, c.assembly, horizontal, targetDU, fontSize); valid {
			return assembled, true
		}
	}
	return lastTried, true
}

func (mf *mathFont) shapeAssembly(buf *sfnt.Buffer, asm mathGlyphAssembly, horizontal bool, targetDU, fontSize float64) (shapedMathGlyph, bool) {
	nExt, nNonExt, sExt, sNonExt, sExtNonOverlapping, valid := mf.validGlyphAssembly(asm)
	if !valid {
		return shapedMathGlyph{}, false
	}
	omin := float64(mf.minConnectorOverlap)
	rMin := max(0, int(math.Ceil((targetDU-sNonExt+omin*float64(nNonExt-1))/sExtNonOverlapping)))
	// Cap total assembled glyph instances so malicious target sizes stay bounded.
	if nNonExt+rMin*nExt > 2048 {
		rMin = max(1, (2048-nNonExt)/nExt)
	}
	glyphCount := nNonExt + rMin*nExt
	sizeZeroOverlap := sNonExt + float64(rMin)*sExt
	oMax := 0.0
	if glyphCount > 1 {
		oMax = (sizeZeroOverlap - targetDU) / float64(glyphCount-1)
		for i, p := range asm.parts {
			if i+1 < len(asm.parts) || p.extender {
				oMax = min(oMax, float64(p.endConnector))
			}
			if i > 0 || p.extender {
				oMax = min(oMax, float64(p.startConnector))
			}
		}
		oMax = max(omin, oMax)
	}
	stretchDU := sizeZeroOverlap - oMax*float64(max(0, glyphCount-1))
	s := fontSize / mf.upem

	var placements []mathGlyphPlacement
	if horizontal {
		maxAscDU, maxDescDU := 0.0, 0.0
		for i, p := range asm.parts {
			_, asc, desc := mf.glyphMetricsDesign(buf, p.glyph)
			if i == 0 {
				maxAscDU, maxDescDU = asc, desc
			} else {
				maxAscDU = max(maxAscDU, asc)
				maxDescDU = max(maxDescDU, desc)
			}
		}
		xDU := 0.0
		for _, p := range asm.parts {
			reps := 1
			if p.extender {
				reps = rMin
			}
			for range reps {
				placements = append(placements, mathGlyphPlacement{
					glyph: p.glyph,
					dx:    xDU * s,
					dy:    0,
				})
				xDU += float64(p.fullAdvance) - oMax
			}
		}
		return shapedMathGlyph{
			width:            stretchDU * s,
			ascent:           maxAscDU * s,
			descent:          maxDescDU * s,
			inkAscent:        maxAscDU * s,
			inkDescent:       maxDescDU * s,
			italicCorrection: float64(asm.italicsCorrection) * s,
			placements:       placements,
		}, true
	}

	maxWDU := 0.0
	partDesc := make([]float64, len(asm.parts))
	for i, p := range asm.parts {
		w, _, desc := mf.glyphMetricsDesign(buf, p.glyph)
		maxWDU = max(maxWDU, w)
		partDesc[i] = desc
	}
	yDU := 0.0
	for i, p := range asm.parts {
		reps := 1
		if p.extender {
			reps = rMin
		}
		for range reps {
			// MathML Core §5.3.1: draw Part.glyphID so its (left, bottom)
			// is at (0, y), then advance y upwards by fullAdvance - omax.
			placements = append(placements, mathGlyphPlacement{
				glyph: p.glyph,
				dx:    0,
				dy:    (yDU - partDesc[i]) * s,
			})
			yDU -= float64(p.fullAdvance) - oMax
		}
	}
	return shapedMathGlyph{
		width:            maxWDU * s,
		ascent:           stretchDU * s,
		descent:          0,
		inkAscent:        stretchDU * s,
		inkDescent:       0,
		italicCorrection: float64(asm.italicsCorrection) * s,
		placements:       placements,
	}, true
}

// glyphForDirection implements MathML Core §5.3.2 character-to-glyph lookup with
// RTL GSUB 'rtlm' and Unicode Bidi_Mirrored support.
func (mf *mathFont) glyphForDirection(buf *sfnt.Buffer, r rune, rtl bool) (sfnt.GlyphIndex, bool) {
	if mf == nil || mf.sfnt == nil {
		return 0, false
	}
	gid, err := mf.sfnt.GlyphIndex(buf, r)
	if err != nil || gid == 0 {
		return 0, false
	}
	if !rtl {
		return gid, true
	}
	if mf.rtlm != nil {
		if mirroredGID, ok := mf.rtlm[gid]; ok && mirroredGID != 0 {
			return mirroredGID, true
		}
	}
	if mirroredRune, isMirrored, hasCodepoint := bidiMirroredRune(r); isMirrored {
		if !hasCodepoint {
			return 0, false
		}
		mgid, err := mf.sfnt.GlyphIndex(buf, mirroredRune)
		if err != nil || mgid == 0 {
			return 0, false
		}
		return mgid, true
	}
	return gid, true
}

// drawGlyphID rasterizes a single sfnt.GlyphIndex onto dst with its origin
// (left, alphabetic baseline) at (originX, originY) in device pixels, at ppemPx.
func (mf *mathFont) drawGlyphID(buf *sfnt.Buffer, dst draw.Image, col color.RGBA, gid sfnt.GlyphIndex, originX, originY, ppemPx float64) {
	if mf == nil || mf.sfnt == nil || col.A == 0 || ppemPx <= 0 {
		return
	}
	ppem := fixed.Int26_6(math.Round(ppemPx * 64))
	if ppem <= 0 {
		return
	}
	originX = math.Round(originX*64.0) / 64.0
	originY = math.Round(originY*64.0) / 64.0
	segs, err := mf.sfnt.LoadGlyph(buf, gid, ppem, nil)
	if err != nil || len(segs) == 0 {
		return
	}
	b := segs.Bounds()
	minX := int(math.Floor(originX + float64(b.Min.X)/64.0))
	minY := int(math.Floor(originY + float64(b.Min.Y)/64.0))
	maxX := int(math.Ceil(originX + float64(b.Max.X)/64.0))
	maxY := int(math.Ceil(originY + float64(b.Max.Y)/64.0))
	glyphRect := image.Rect(minX, minY, maxX, maxY).Intersect(dst.Bounds())
	if glyphRect.Empty() {
		return
	}
	w, h := maxX-minX, maxY-minY
	if w <= 0 || h <= 0 || w > 8192 || h > 8192 {
		return
	}
	z := vector.NewRasterizer(w, h)
	shiftX := float32(originX - float64(minX))
	shiftY := float32(originY - float64(minY))
	pt := func(p fixed.Point26_6) (float32, float32) {
		return shiftX + float32(p.X)/64.0, shiftY + float32(p.Y)/64.0
	}
	for _, seg := range segs {
		switch seg.Op {
		case sfnt.SegmentOpMoveTo:
			x0, y0 := pt(seg.Args[0])
			z.MoveTo(x0, y0)
		case sfnt.SegmentOpLineTo:
			x0, y0 := pt(seg.Args[0])
			z.LineTo(x0, y0)
		case sfnt.SegmentOpQuadTo:
			x0, y0 := pt(seg.Args[0])
			x1, y1 := pt(seg.Args[1])
			z.QuadTo(x0, y0, x1, y1)
		case sfnt.SegmentOpCubeTo:
			x0, y0 := pt(seg.Args[0])
			x1, y1 := pt(seg.Args[1])
			x2, y2 := pt(seg.Args[2])
			z.CubeTo(x0, y0, x1, y1, x2, y2)
		}
	}
	mask := image.NewAlpha(image.Rect(0, 0, w, h))
	z.Draw(mask, mask.Bounds(), image.Opaque, image.Point{})
	draw.DrawMask(dst, glyphRect, image.NewUniform(col), image.Point{}, mask, image.Pt(glyphRect.Min.X-minX, glyphRect.Min.Y-minY), draw.Over)
}

func (mf *mathFont) exUnit(buf *sfnt.Buffer, fontSize float64) float64 {
	if mf != nil && mf.upem > 0 {
		if mf.hasXHeight && mf.xHeight > 0 {
			return float64(mf.xHeight) * fontSize / mf.upem
		}
		if mf.sfnt != nil {
			if gid, err := mf.sfnt.GlyphIndex(buf, 'x'); err == nil && gid != 0 {
				_, asc, _ := mf.glyphMetricsDesign(buf, gid)
				if asc > 0 {
					return asc * fontSize / mf.upem
				}
			}
		}
	}
	return 0.5 * fontSize
}

func (mf *mathFont) capUnit(buf *sfnt.Buffer, fontSize float64) float64 {
	if mf != nil && mf.upem > 0 {
		if mf.hasCapHeight && mf.capHeight > 0 {
			return float64(mf.capHeight) * fontSize / mf.upem
		}
		if mf.sfnt != nil {
			if gid, err := mf.sfnt.GlyphIndex(buf, 'O'); err == nil && gid != 0 {
				_, asc, _ := mf.glyphMetricsDesign(buf, gid)
				if asc > 0 {
					return asc * fontSize / mf.upem
				}
			}
		}
	}
	return 0.7 * fontSize
}

func (mf *mathFont) chUnit(buf *sfnt.Buffer, fontSize float64) float64 {
	if mf != nil && mf.upem > 0 && mf.sfnt != nil {
		if gid, err := mf.sfnt.GlyphIndex(buf, '0'); err == nil && gid != 0 {
			adv, _, _ := mf.glyphMetricsDesign(buf, gid)
			return adv * fontSize / mf.upem
		}
	}
	return 0.5 * fontSize
}

func (mf *mathFont) icUnit(buf *sfnt.Buffer, fontSize float64) float64 {
	if mf != nil && mf.upem > 0 && mf.sfnt != nil {
		if gid, err := mf.sfnt.GlyphIndex(buf, '水'); err == nil && gid != 0 {
			adv, _, _ := mf.glyphMetricsDesign(buf, gid)
			return adv * fontSize / mf.upem
		}
	}
	return fontSize
}

// scaleMathFontSize implements MathML Core §4.5 font-size: math scaling from
// inherited math-depth A to computed math-depth B using the inherited font's
// OpenType MATH table if available.
func scaleMathFontSize(inheritedPx float64, a, b int, inheritedMathFont *mathFont) float64 {
	if a == b || inheritedPx <= 0 {
		return inheritedPx
	}
	invert := false
	if b < a {
		a, b = b, a
		invert = true
	}
	e := b - a
	s := 1.0
	if inheritedMathFont != nil && inheritedMathFont.hasMath {
		c := inheritedMathFont.constants(inheritedPx)
		s1 := c.scriptPercentScaleDown
		s2 := c.scriptScriptPercentScaleDown
		if s1 <= 0 {
			s1 = 0.71
		}
		if s2 <= 0 {
			s2 = 0.5041
		}
		if a <= 0 && b >= 2 {
			s *= s2
			e -= 2
		} else if a == 1 {
			s *= s2 / s1
			e -= 1
		} else if b == 1 {
			s *= s1
			e -= 1
		}
	}
	if e > 0 {
		s *= math.Pow(0.71, float64(e))
	}
	if invert {
		if s > 0 {
			return inheritedPx / s
		}
		return inheritedPx
	}
	return inheritedPx * s
}
