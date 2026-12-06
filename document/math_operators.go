package document

import (
	"math"
	"sort"
	"unicode/utf8"

	"golang.org/x/image/font/sfnt"
)

type sfntBufferAlias = sfnt.Buffer

type mathOpCategory uint8

const (
	opCatDefault mathOpCategory = iota
	opCatForceDefault
	opCatA
	opCatB
	opCatC
	opCatD
	opCatE
	opCatF
	opCatG
	opCatH
	opCatI
	opCatJ
	opCatK
	opCatL
	opCatM
)

type mathOpCategorySpec struct {
	lspaceEM      float64
	rspaceEM      float64
	stretchy      bool
	symmetric     bool
	largeop       bool
	movablelimits bool
}

var mathOpCategorySpecs = [...]mathOpCategorySpec{
	opCatDefault:      {lspaceEM: 5.0 / 18.0, rspaceEM: 5.0 / 18.0},
	opCatForceDefault: {lspaceEM: 5.0 / 18.0, rspaceEM: 5.0 / 18.0},
	opCatA:            {lspaceEM: 5.0 / 18.0, rspaceEM: 5.0 / 18.0, stretchy: true},
	opCatB:            {lspaceEM: 4.0 / 18.0, rspaceEM: 4.0 / 18.0},
	opCatC:            {lspaceEM: 3.0 / 18.0, rspaceEM: 3.0 / 18.0},
	opCatD:            {lspaceEM: 0, rspaceEM: 0},
	opCatE:            {lspaceEM: 0, rspaceEM: 0},
	opCatF:            {lspaceEM: 0, rspaceEM: 0, stretchy: true, symmetric: true},
	opCatG:            {lspaceEM: 0, rspaceEM: 0, stretchy: true, symmetric: true},
	opCatH:            {lspaceEM: 3.0 / 18.0, rspaceEM: 3.0 / 18.0, symmetric: true, largeop: true},
	opCatI:            {lspaceEM: 0, rspaceEM: 0, stretchy: true},
	opCatJ:            {lspaceEM: 3.0 / 18.0, rspaceEM: 3.0 / 18.0, symmetric: true, largeop: true, movablelimits: true},
	opCatK:            {lspaceEM: 0, rspaceEM: 0},
	opCatL:            {lspaceEM: 3.0 / 18.0, rspaceEM: 0},
	opCatM:            {lspaceEM: 0, rspaceEM: 3.0 / 18.0},
}

// operators2ASCIIChars corresponds to Figure 24 Operators_2_ascii_chars (18 entries).
var operators2ASCIIChars = [18]string{
	"!!", "!=", "&&", "**", "*=", "++", "+=", "--", "-=",
	"->", "//", "/=", ":=", "<=", "<>", "==", ">=", "||",
}

// mathOpDictRange encodes a contiguous [lo..hi] range from Figure 27 of MathML Core Appendix B.1.
type mathOpDictRange struct {
	lo, hi uint16
}

// mathOpDictRanges contains all 236 sorted ranges (716 entries) from Figure 27.
var mathOpDictRanges = [...]mathOpDictRange{
	{0x8025, 0x8025}, {0x802A, 0x802A}, {0x402B, 0x402B}, {0x402D, 0x402D},
	{0x802E, 0x802E}, {0xC02F, 0xC02F}, {0x803F, 0x8040}, {0xC05C, 0xC05C},
	{0x805E, 0x805E}, {0xC05F, 0xC05F}, {0x40B1, 0x40B1}, {0x80B7, 0x80B7},
	{0x80D7, 0x80D7}, {0x40F7, 0x40F7}, {0x4322, 0x4322}, {0x8323, 0x8323},
	{0x832E, 0x832E}, {0x8422, 0x8422}, {0x8443, 0x8443}, {0x4444, 0x4444},
	{0xC461, 0xC464}, {0x0590, 0x0595}, {0x059A, 0x05A9}, {0x05AA, 0x05AE},
	{0x05B0, 0x05B5}, {0x05B9, 0x05B9}, {0x05BC, 0x05CB}, {0x05CC, 0x05D5},
	{0x05DA, 0x05E9}, {0x05EA, 0x05F0}, {0x05F3, 0x05FF}, {0xC606, 0xC606},
	{0x4612, 0x4616}, {0x8617, 0x8619}, {0x4627, 0x462A}, {0x4636, 0x4636},
	{0x4638, 0x4638}, {0x8640, 0x8640}, {0x468C, 0x468E}, {0x4693, 0x4696},
	{0x8697, 0x8697}, {0x4698, 0x4698}, {0x8699, 0x869B}, {0x469D, 0x469F},
	{0x86A0, 0x86A1}, {0x86BA, 0x86BA}, {0x46BB, 0x46BD}, {0x86C4, 0x86C7},
	{0x86C9, 0x86CC}, {0x46CE, 0x46CF}, {0x46D2, 0x46D3}, {0x8705, 0x8706},
	{0x0B94, 0x0B94}, {0x4B95, 0x4B97}, {0x0B99, 0x0B99}, {0x0B9B, 0x0BA1},
	{0x0BA5, 0x0BA6}, {0x0BA8, 0x0BAF}, {0x0BB1, 0x0BB1}, {0x0BB3, 0x0BB3},
	{0x0BB5, 0x0BB5}, {0x0BB8, 0x0BB8}, {0x0BBA, 0x0BBE}, {0x8BCB, 0x8BCB},
	{0x8BCD, 0x8BCD}, {0x0BF0, 0x0BF1}, {0x0BF4, 0x0BFF}, {0x0D00, 0x0D0F},
	{0x0D10, 0x0D1F}, {0x0D20, 0x0D20}, {0x0D34, 0x0D37}, {0x0D42, 0x0D51},
	{0x0D52, 0x0D61}, {0x0D62, 0x0D71}, {0x0D72, 0x0D75}, {0x0D7C, 0x0D7F},
	{0x4DB8, 0x4DB8}, {0x4DBC, 0x4DBC}, {0x4DC4, 0x4DC5}, {0x8DC6, 0x8DC8},
	{0x8DD4, 0x8DD7}, {0x8DE2, 0x8DE2}, {0x4DF5, 0x4DFB}, {0x8E1D, 0x8E1E},
	{0x4E1F, 0x4E2E}, {0x8E2F, 0x8E37}, {0x4E38, 0x4E3A}, {0x8E3B, 0x8E3D},
	{0x4E3E, 0x4E3E}, {0x8E3F, 0x8E3F}, {0x4E40, 0x4E4F}, {0x8E50, 0x8E50},
	{0x4E51, 0x4E60}, {0x4E61, 0x4E63}, {0x8E64, 0x8E65}, {0x4EDB, 0x4EDB},
	{0x8EDC, 0x8EDD}, {0x4EF6, 0x4EF6}, {0x4EFB, 0x4EFB}, {0x4EFD, 0x4EFD},
	{0x8EFE, 0x8EFE}, {0x0F04, 0x0F07}, {0x0F0C, 0x0F11}, {0x0F30, 0x0F3E},
	{0x0F40, 0x0F4C}, {0x0F60, 0x0F65}, {0x0F6A, 0x0F6D}, {0x0F70, 0x0F73},
	{0x0F7A, 0x0F7D}, {0x0F80, 0x0F87}, {0x0F95, 0x0F95}, {0x0FA0, 0x0FAF},
	{0x0FB8, 0x0FB8}, {0x1021, 0x1021}, {0x5028, 0x5028}, {0x102B, 0x102B},
	{0x102D, 0x102D}, {0x505B, 0x505B}, {0x507B, 0x507C}, {0x10AC, 0x10AC},
	{0x10B1, 0x10B1}, {0x1331, 0x1331}, {0x5416, 0x5416}, {0x1418, 0x1418},
	{0x141C, 0x141C}, {0x1600, 0x1601}, {0x1603, 0x1604}, {0x1607, 0x1607},
	{0xD60F, 0xD611}, {0x1612, 0x1613}, {0x161F, 0x1622}, {0x962B, 0x9633},
	{0x1634, 0x1635}, {0x163C, 0x163C}, {0x16BE, 0x16BF}, {0xD6C0, 0xD6C3},
	{0x5708, 0x5708}, {0x570A, 0x570A}, {0x1710, 0x1710}, {0x1719, 0x1719},
	{0x5729, 0x5729}, {0x5B72, 0x5B72}, {0x1B95, 0x1B96}, {0x1BC0, 0x1BC0},
	{0x5BE6, 0x5BE6}, {0x5BE8, 0x5BE8}, {0x5BEA, 0x5BEA}, {0x5BEC, 0x5BEC},
	{0x5BEE, 0x5BEE}, {0x5D80, 0x5D80}, {0x5D83, 0x5D83}, {0x5D85, 0x5D85},
	{0x5D87, 0x5D87}, {0x5D89, 0x5D89}, {0x5D8B, 0x5D8B}, {0x5D8D, 0x5D8D},
	{0x5D8F, 0x5D8F}, {0x5D91, 0x5D91}, {0x5D93, 0x5D93}, {0x5D95, 0x5D95},
	{0x5D97, 0x5D97}, {0x5D99, 0x5D99}, {0x1D9B, 0x1DAA}, {0x1DAB, 0x1DAF},
	{0x5DD8, 0x5DD8}, {0x5DDA, 0x5DDA}, {0x5DFC, 0x5DFC}, {0xDE00, 0xDE0A},
	{0x9E0B, 0x9E1A}, {0x9E1B, 0x9E1C}, {0xDE1D, 0xDE1E}, {0x1EEC, 0x1EED},
	{0xDEFC, 0xDEFC}, {0xDEFF, 0xDEFF}, {0x2021, 0x2022}, {0x2025, 0x2027},
	{0x6029, 0x6029}, {0x605D, 0x605D}, {0xA05E, 0xA05F}, {0x2060, 0x2060},
	{0x607C, 0x607D}, {0xA07E, 0xA07E}, {0x20A8, 0x20A8}, {0xA0AF, 0xA0AF},
	{0x20B0, 0x20B0}, {0x20B2, 0x20B4}, {0x20B8, 0x20B9}, {0xA2C6, 0xA2C7},
	{0xA2C9, 0xA2C9}, {0x22CA, 0x22CB}, {0xA2CD, 0xA2CD}, {0x22D8, 0x22DA},
	{0xA2DC, 0xA2DC}, {0x22DD, 0x22DD}, {0xA2F7, 0xA2F7}, {0xA302, 0xA302},
	{0x2311, 0x2311}, {0x2320, 0x2320}, {0x2325, 0x2325}, {0x2327, 0x2327},
	{0x2331, 0x2331}, {0x6416, 0x6416}, {0x2419, 0x241B}, {0x241D, 0x241F},
	{0x2432, 0x2437}, {0xA43E, 0xA43E}, {0x2457, 0x2457}, {0x24DB, 0x24DC},
	{0x6709, 0x6709}, {0x670B, 0x670B}, {0xA722, 0xA723}, {0x672A, 0x672A},
	{0xA7B4, 0xA7B5}, {0x27CD, 0x27CD}, {0xA7DC, 0xA7E1}, {0x6B73, 0x6B73},
	{0x6BE7, 0x6BE7}, {0x6BE9, 0x6BE9}, {0x6BEB, 0x6BEB}, {0x6BED, 0x6BED},
	{0x6BEF, 0x6BEF}, {0x6D80, 0x6D80}, {0x6D84, 0x6D84}, {0x6D86, 0x6D86},
	{0x6D88, 0x6D88}, {0x6D8A, 0x6D8A}, {0x6D8C, 0x6D8C}, {0x6D8E, 0x6D8E},
	{0x6D90, 0x6D90}, {0x6D92, 0x6D92}, {0x6D94, 0x6D94}, {0x6D96, 0x6D96},
	{0x6D98, 0x6D99}, {0x6DD9, 0x6DD9}, {0x6DDB, 0x6DDB}, {0x6DFD, 0x6DFD},
}

// inlineStretchCodepoints contains the 246 sorted code points from Figure 28 (Appendix B.1).
var inlineStretchCodepoints = [...]rune{
	0x003D, 0x005E, 0x005F, 0x007E, 0x00AF, 0x02C6, 0x02C7, 0x02C9,
	0x02CD, 0x02DC, 0x02F7, 0x0302, 0x0332, 0x203E, 0x20D0, 0x20D1,
	0x20D6, 0x20D7, 0x20E1, 0x2190, 0x2192, 0x2194, 0x2198, 0x2199,
	0x219A, 0x219B, 0x219C, 0x219D, 0x219E, 0x21A0, 0x21A2, 0x21A3,
	0x21A4, 0x21A6, 0x21A9, 0x21AA, 0x21AB, 0x21AC, 0x21AD, 0x21AE,
	0x21B4, 0x21B9, 0x21BC, 0x21BD, 0x21C0, 0x21C1, 0x21C4, 0x21C6,
	0x21C7, 0x21C9, 0x21CB, 0x21CC, 0x21CD, 0x21CE, 0x21CF, 0x21D0,
	0x21D2, 0x21D4, 0x21DA, 0x21DB, 0x21DC, 0x21DD, 0x21E0, 0x21E2,
	0x21E4, 0x21E5, 0x21E6, 0x21E8, 0x21F0, 0x21F4, 0x21F6, 0x21F7,
	0x21F8, 0x21F9, 0x21FA, 0x21FB, 0x21FC, 0x21FD, 0x21FE, 0x21FF,
	0x2322, 0x2323, 0x23B4, 0x23B5, 0x23DC, 0x23DD, 0x23DE, 0x23DF,
	0x23E0, 0x23E1, 0x2500, 0x2794, 0x2799, 0x279B, 0x279C, 0x279D,
	0x279E, 0x279F, 0x27A0, 0x27A1, 0x27A5, 0x27A6, 0x27A8, 0x27A9,
	0x27AA, 0x27AB, 0x27AC, 0x27AD, 0x27AE, 0x27AF, 0x27B1, 0x27B3,
	0x27B5, 0x27B8, 0x27BA, 0x27BB, 0x27BC, 0x27BD, 0x27BE, 0x27F4,
	0x27F5, 0x27F6, 0x27F7, 0x27F8, 0x27F9, 0x27FA, 0x27FB, 0x27FC,
	0x27FD, 0x27FE, 0x27FF, 0x2900, 0x2901, 0x2902, 0x2903, 0x2904,
	0x2905, 0x2906, 0x2907, 0x290C, 0x290D, 0x290E, 0x290F, 0x2910,
	0x2911, 0x2914, 0x2915, 0x2916, 0x2917, 0x2918, 0x2919, 0x291A,
	0x291B, 0x291C, 0x291D, 0x291E, 0x291F, 0x2920, 0x2942, 0x2943,
	0x2944, 0x2945, 0x2946, 0x2947, 0x2948, 0x294A, 0x294B, 0x294E,
	0x2950, 0x2952, 0x2953, 0x2956, 0x2957, 0x295A, 0x295B, 0x295E,
	0x295F, 0x2962, 0x2964, 0x2966, 0x2967, 0x2968, 0x2969, 0x296A,
	0x296B, 0x296C, 0x296D, 0x2970, 0x2971, 0x2972, 0x2973, 0x2974,
	0x2975, 0x297C, 0x297D, 0x2B04, 0x2B05, 0x2B0C, 0x2B30, 0x2B31,
	0x2B32, 0x2B33, 0x2B34, 0x2B35, 0x2B36, 0x2B37, 0x2B38, 0x2B39,
	0x2B3A, 0x2B3B, 0x2B3C, 0x2B3D, 0x2B3E, 0x2B40, 0x2B41, 0x2B42,
	0x2B43, 0x2B44, 0x2B45, 0x2B46, 0x2B47, 0x2B48, 0x2B49, 0x2B4A,
	0x2B4B, 0x2B4C, 0x2B60, 0x2B62, 0x2B64, 0x2B6A, 0x2B6C, 0x2B70,
	0x2B72, 0x2B7A, 0x2B7C, 0x2B80, 0x2B82, 0x2B84, 0x2B86, 0x2B95,
	0xFE35, 0xFE36, 0xFE37, 0xFE38, 0x1EEF0, 0x1EEF1,
}

func horizAccentAliasRune(r rune) rune {
	switch r {
	case 0x005E, 0x02C6: // ^ , ˆ -> U+0302 combining circumflex
		return 0x0302
	case 0x007E, 0x02DC: // ~ , ˜ -> U+0303 combining tilde
		return 0x0303
	case 0x02C7: // ˇ -> U+030C combining caron
		return 0x030C
	case 0x00AF: // ¯ -> U+203E overline
		return 0x203E
	}
	return 0
}

func hasInlineStretchAxis(r rune) bool {
	i := sort.Search(len(inlineStretchCodepoints), func(idx int) bool {
		return inlineStretchCodepoints[idx] >= r
	})
	return i < len(inlineStretchCodepoints) && inlineStretchCodepoints[i] == r
}

func categoryFromEncoding(enc uint16) mathOpCategory {
	switch enc {
	case 0x0:
		return opCatA
	case 0x1:
		return opCatD
	case 0x2:
		return opCatE
	case 0x4:
		return opCatB
	case 0x5:
		return opCatF
	case 0x6:
		return opCatG
	case 0x8:
		return opCatC
	case 0x9:
		return opCatH
	case 0xA:
		return opCatI
	case 0xC:
		return opCatK
	case 0xD:
		return opCatJ
	}
	return opCatDefault
}

// lookupOperatorCategory implements the normative algorithm of MathML Core Appendix B.1.
func lookupOperatorCategory(content, form string) mathOpCategory {
	if content == "" {
		return opCatDefault
	}
	r1, w1 := utf8.DecodeRuneInString(content)
	if r1 == utf8.RuneError && w1 <= 1 {
		return opCatDefault
	}
	var cp rune
	if w1 == len(content) {
		// Single Unicode scalar value: UTF-16 length is 1 if BMP, 2 if supplementary.
		if r1 >= 0x10000 {
			if (r1 == 0x1EEF0 || r1 == 0x1EEF1) && form == "postfix" {
				return opCatI
			}
			return opCatDefault
		}
		if r1 >= 0x0320 && r1 <= 0x03FF {
			return opCatDefault
		}
		cp = r1
	} else {
		r2, w2 := utf8.DecodeRuneInString(content[w1:])
		if w1+w2 != len(content) || r1 >= 0x10000 || r2 >= 0x10000 {
			// UTF-16 length > 2
			return opCatDefault
		}
		if r2 == 0x0338 || r2 == 0x20D2 {
			if r1 >= 0x0320 && r1 <= 0x03FF {
				return opCatDefault
			}
			cp = r1
		} else {
			idx := sort.SearchStrings(operators2ASCIIChars[:], content)
			if idx < len(operators2ASCIIChars) && operators2ASCIIChars[idx] == content {
				cp = rune(0x0320 + idx)
			} else {
				return opCatDefault
			}
		}
	}

	// Step 3
	if form == "infix" && (cp == 0x007C || cp == 0x223C) {
		return opCatForceDefault
	}
	if form == "prefix" && (cp == 0x2145 || cp == 0x2146 || cp == 0x2202 || (cp >= 0x221A && cp <= 0x221C)) {
		return opCatL
	}
	if form == "infix" && (cp == 0x002C || cp == 0x003A || cp == 0x003B) {
		return opCatM
	}

	var key uint16
	if cp >= 0x0000 && cp <= 0x03FF {
		key = uint16(cp)
	} else if cp >= 0x2000 && cp <= 0x2BFF {
		key = uint16(cp - 0x1C00)
	} else {
		return opCatDefault
	}

	switch form {
	case "infix":
		// + 0x0000
	case "prefix":
		key += 0x1000
	case "postfix":
		key += 0x2000
	default:
		return opCatDefault
	}

	// Binary search mathOpDictRanges sorted by Entry % 0x4000.
	idx := sort.Search(len(mathOpDictRanges), func(i int) bool {
		return (mathOpDictRanges[i].hi & 0x3FFF) >= key
	})
	if idx < len(mathOpDictRanges) {
		rg := mathOpDictRanges[idx]
		loKey := rg.lo & 0x3FFF
		hiKey := rg.hi & 0x3FFF
		if key >= loKey && key <= hiKey {
			return categoryFromEncoding(rg.lo >> 12)
		}
	}
	return opCatDefault
}

type unicodeAssemblySpec struct {
	horizontal bool
	extender   rune
	bottomLeft rune
	middle     rune
	topRight   rune
}

// unicodeGlyphAssemblies encodes Appendix B.4 fallback assemblies for fonts without MATH.MathVariants.
var unicodeGlyphAssemblies = map[rune]unicodeAssemblySpec{
	0x0028: {false, 0x239C, 0x239D, 0, 0x239B},
	0x0029: {false, 0x239F, 0x23A0, 0, 0x239E},
	0x003D: {true, 0x003D, 0x003D, 0, 0},
	0x005B: {false, 0x23A2, 0x23A3, 0, 0x23A1},
	0x005D: {false, 0x23A5, 0x23A6, 0, 0x23A4},
	0x005F: {true, 0x005F, 0x005F, 0, 0},
	0x007B: {false, 0x23AA, 0x23A9, 0x23A8, 0x23A7},
	0x007C: {false, 0x007C, 0x007C, 0, 0},
	0x007D: {false, 0x23AA, 0x23AD, 0x23AC, 0x23AB},
	0x00AF: {true, 0x00AF, 0x00AF, 0, 0},
	0x2016: {false, 0x2016, 0x2016, 0, 0},
	0x203E: {true, 0x203E, 0x203E, 0, 0},
	0x2190: {true, 0x23AF, 0x2190, 0, 0x23AF},
	0x2191: {false, 0x23D0, 0x23D0, 0, 0x2191},
	0x2192: {true, 0x23AF, 0x23AF, 0, 0x2192},
	0x2193: {false, 0x23D0, 0x2193, 0, 0x23D0},
	0x2194: {true, 0x23AF, 0x2190, 0, 0x2192},
	0x2195: {false, 0x23D0, 0x2193, 0, 0x2191},
	0x21A4: {true, 0x23AF, 0x2190, 0, 0x22A3},
	0x21A6: {true, 0x23AF, 0x22A2, 0, 0x2192},
	0x21BC: {true, 0x23AF, 0x21BC, 0, 0x23AF},
	0x21BD: {true, 0x23AF, 0x21BD, 0, 0x23AF},
	0x21C0: {true, 0x23AF, 0x23AF, 0, 0x21C0},
	0x21C1: {true, 0x23AF, 0x23AF, 0, 0x21C1},
	0x2223: {false, 0x2223, 0x2223, 0, 0},
	0x2225: {false, 0x2225, 0x2225, 0, 0},
	0x2308: {false, 0x23A2, 0x23A2, 0, 0x23A1},
	0x2309: {false, 0x23A5, 0x23A5, 0, 0x23A4},
	0x230A: {false, 0x23A2, 0x23A3, 0, 0},
	0x230B: {false, 0x23A5, 0x23A6, 0, 0},
	0x23B0: {false, 0x23AA, 0x23AD, 0, 0x23A7},
	0x23B1: {false, 0x23AA, 0x23A9, 0, 0x23AB},
	0x27F5: {true, 0x23AF, 0x2190, 0, 0x23AF},
	0x27F6: {true, 0x23AF, 0x23AF, 0, 0x2192},
	0x27F7: {true, 0x23AF, 0x2190, 0, 0x2192},
	0x294E: {true, 0x23AF, 0x21BC, 0, 0x21C0},
	0x2950: {true, 0x23AF, 0x21BD, 0, 0x21C1},
	0x295A: {true, 0x23AF, 0x21BC, 0, 0x22A3},
	0x295B: {true, 0x23AF, 0x22A2, 0, 0x21C0},
	0x295E: {true, 0x23AF, 0x21BD, 0, 0x22A3},
	0x295F: {true, 0x23AF, 0x22A2, 0, 0x21C1},
}

func isMathCoreTag(tag string) bool {
	switch tag {
	case "a", "annotation", "annotation-xml", "maction", "math", "merror",
		"mfrac", "mi", "mmultiscripts", "mn", "mo", "mover", "mpadded",
		"mphantom", "mprescripts", "mroot", "mrow", "ms", "mspace", "msqrt",
		"mstyle", "msub", "msubsup", "msup", "mtable", "mtd", "mtext",
		"mtr", "munder", "munderover", "semantics":
		return true
	}
	return false
}

// isMathGroupingNode implements MathML Core §2.1: a, maction, math, merror,
// mphantom, mprescripts, mrow, mstyle, semantics, and unknown MathML elements.
func isMathGroupingNode(n *node) bool {
	if n == nil || !n.mathNS {
		return false
	}
	switch n.tag {
	case "a", "maction", "math", "merror", "mphantom", "mprescripts", "mrow", "mstyle", "semantics":
		return true
	}
	return !isMathCoreTag(n.tag)
}

func isMathScriptedNode(n *node) bool {
	if n == nil || !n.mathNS {
		return false
	}
	switch n.tag {
	case "mmultiscripts", "mover", "msub", "msubsup", "msup", "munder", "munderover":
		return true
	}
	return false
}

type mathStyledChild struct {
	node  *node
	style style
}

func (l *layout) mathInFlowChildren(n *node, s style) []mathStyledChild {
	var out []mathStyledChild
	l.eachMathInFlowChild(n, s, false, func(ch mathStyledChild) bool {
		out = append(out, ch)
		return true
	})
	return out
}

// eachMathInFlowChild calls fn with the in-flow children of n, styled, first
// to last (last to first when reverse), until fn returns false. Each child is
// styled only when reached, so a caller that stops early does not pay for a
// long row.
func (l *layout) eachMathInFlowChild(n *node, s style, reverse bool, fn func(mathStyledChild) bool) {
	if n == nil {
		return
	}
	for i := range n.children {
		if l.err != nil {
			return // a failed render needs no more math
		}
		c := n.children[i]
		if reverse {
			c = n.children[len(n.children)-1-i]
		}
		if c.tag == "" || c.pseudo != "" {
			continue
		}
		cs := l.mathStyled(c, s)
		if cs.display == "none" || cs.position == "absolute" || cs.fixed {
			continue
		}
		if !fn(mathStyledChild{node: c, style: cs}) {
			return
		}
	}
}

// isMathSpaceLike implements MathML Core §3.2.5.1.
func (l *layout) isMathSpaceLike(n *node, s style) bool {
	if n == nil || !n.mathNS {
		return false
	}
	if n.tag == "mtext" || n.tag == "mspace" {
		return true
	}
	if isMathGroupingNode(n) || n.tag == "mpadded" {
		spaceLike := true
		l.eachMathInFlowChild(n, s, false, func(ch mathStyledChild) bool {
			spaceLike = l.isMathSpaceLike(ch.node, ch.style)
			return spaceLike
		})
		return spaceLike
	}
	return false
}

// coreEmbellishedOperator implements MathML Core §3.2.4.1, returning the core <mo>
// node and its computed style if n is an embellished operator.
func (l *layout) coreEmbellishedOperator(n *node, s style) (*node, style, bool) {
	e := l.mathEmbellishment(n, s)
	if !e.embellished {
		return nil, style{}, false
	}
	return e.core, e.coreStyle, true
}

// mathEmbellishment is what coreEmbellishedOperator (§3.2.4.1) and
// isMathSpaceLike (§3.2.5.1) report for one node.
type mathEmbellishment struct {
	core        *node
	coreStyle   style
	embellished bool
	spaceLike   bool
}

// mathEmbellishment computes both properties of n in one walk of its subtree.
// A grouping element needs both of each child, and asking for them separately
// walked every descendant again at each level, so deep nesting cost the square
// of its depth per element and its cube per formula.
func (l *layout) mathEmbellishment(n *node, s style) mathEmbellishment {
	if n == nil || !n.mathNS {
		return mathEmbellishment{}
	}
	switch {
	case n.tag == "mo":
		return mathEmbellishment{core: n, coreStyle: s, embellished: true}
	case n.tag == "mtext" || n.tag == "mspace":
		return mathEmbellishment{spaceLike: true}
	case isMathScriptedNode(n) || n.tag == "mfrac":
		var first mathEmbellishment
		l.eachMathInFlowChild(n, s, false, func(ch mathStyledChild) bool {
			first = l.mathEmbellishment(ch.node, ch.style)
			return false
		})
		if !first.embellished {
			return mathEmbellishment{}
		}
		return mathEmbellishment{core: first.core, coreStyle: first.coreStyle, embellished: true}
	case isMathGroupingNode(n) || n.tag == "mpadded":
		// Embellished: exactly one embellished child, every other space-like.
		// Space-like: every child space-like.
		var e mathEmbellishment
		found, embellished, spaceLike := false, true, true
		l.eachMathInFlowChild(n, s, false, func(ch mathStyledChild) bool {
			c := l.mathEmbellishment(ch.node, ch.style)
			spaceLike = spaceLike && c.spaceLike
			switch {
			case c.embellished && found:
				embellished = false
			case c.embellished:
				found = true
				e.core, e.coreStyle = c.core, c.coreStyle
			case !c.spaceLike:
				embellished = false
			}
			return embellished || spaceLike
		})
		if !embellished && !spaceLike {
			return mathEmbellishment{}
		}
		if !embellished || !found {
			e = mathEmbellishment{}
		}
		e.embellished = embellished && found
		e.spaceLike = spaceLike
		return e
	}
	return mathEmbellishment{}
}

type mathOpProps struct {
	core          *node
	coreStyle     style
	form          string
	stretchy      bool
	symmetric     bool
	largeop       bool
	movablelimits bool
	lspacePx      float64
	rspacePx      float64
	minSize       cssLength
	hasMinSize    bool
	maxSize       cssLength
	hasMaxSize    bool
	stretchAxis   mathStretchAxis
	singleChar    rune
	isSingleChar  bool
}

func parseMathBoolAttr(raw string) (bool, bool) {
	if asciiEqualFold(raw, "true") {
		return true, true
	}
	if asciiEqualFold(raw, "false") {
		return false, true
	}
	return false, false
}

// ancestorMathStyleChain computes styles down from the enclosing <math> root to target
// so an <mo> can inspect its outermost embellished-operator container when laid out.
func (l *layout) ancestorMathChain(target *node, targetStyle style) ([]mathStyledChild, bool) {
	var rev []*node
	for p := target; p != nil && p.mathNS; p = p.parent {
		rev = append(rev, p)
		if p.tag == "math" {
			break
		}
	}
	if len(rev) == 0 {
		return nil, false
	}
	// Reverse so rev[0] is the highest MathML ancestor (usually <math>).
	for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
		rev[i], rev[j] = rev[j], rev[i]
	}
	chain := make([]mathStyledChild, len(rev))
	baseRoot := style{
		rootSize: 16,
		size:     16,
		line:     22,
		spacing:  [2]int{2, 2},
		vw:       l.opts.Width,
		vh:       viewportHeight(l.opts),
	}
	rootParentSt := baseRoot
	if rev[0].parent != nil {
		var htmlChain []*node
		for hp := rev[0].parent; hp != nil && hp.tag != "document"; hp = hp.parent {
			htmlChain = append(htmlChain, hp)
		}
		st := baseRoot
		for i := len(htmlChain) - 1; i >= 0; i-- {
			st = l.d.styled(htmlChain[i], st)
		}
		rootParentSt = st
	}
	cur := l.mathStyled(rev[0], rootParentSt)
	chain[0] = mathStyledChild{node: rev[0], style: cur}
	for i := 1; i < len(rev); i++ {
		if i == len(rev)-1 {
			cur = targetStyle
		} else {
			cur = l.mathStyled(rev[i], cur)
		}
		chain[i] = mathStyledChild{node: rev[i], style: cur}
	}
	return chain, true
}

// outermostEmbellishedContext climbs from target up to its highest embellished-operator
// ancestor (stopping below <math> or <mtd> anonymous <mrow> boundaries as appropriate).
func (l *layout) outermostEmbellishedContext(target *node, targetStyle style) (embNode *node, embStyle style, parentNode *node, parentStyle style) {
	embNode, embStyle = target, targetStyle
	chain, ok := l.ancestorMathChain(target, targetStyle)
	if !ok || len(chain) < 2 {
		return embNode, embStyle, nil, style{}
	}
	outerIdx := len(chain) - 1
	for idx := len(chain) - 2; idx >= 0; idx-- {
		cand := chain[idx]
		// Note: <math> itself can technically have 1 embellished child, but operator form/spacing
		// inside <math> is determined with <math> as the grouping parent!
		if cand.node.tag == "math" || cand.node.tag == "mtd" {
			break
		}
		if cMo, _, isEmb := l.coreEmbellishedOperator(cand.node, cand.style); isEmb && cMo == target {
			outerIdx = idx
		} else {
			break
		}
	}
	embNode, embStyle = chain[outerIdx].node, chain[outerIdx].style
	if outerIdx > 0 {
		parentNode, parentStyle = chain[outerIdx-1].node, chain[outerIdx-1].style
	}
	return embNode, embStyle, parentNode, parentStyle
}

// determineEmbellishedForm implements MathML Core §3.2.4.2 form determination.
func (l *layout) determineEmbellishedForm(core *node, embNode *node, parentNode *node, parentStyle style) (form string, explicit bool) {
	if rawForm, ok := core.attrs["form"]; ok {
		lf := asciiLower(trimASCIIWhitespace(rawForm))
		if lf == "infix" || lf == "prefix" || lf == "postfix" {
			return lf, true
		}
	}
	if parentNode == nil || !parentNode.mathNS {
		return "infix", false
	}
	// Note: <mtd> wraps its children in an anonymous <mrow> (§3.1.3 & §3.5.3), which is a grouping box!
	if isMathGroupingNode(parentNode) || parentNode.tag == "mpadded" || parentNode.tag == "msqrt" || parentNode.tag == "mtd" {
		// Prefix when embNode is the first of two or more in-flow children
		// that are not space-like, postfix when the last. Only the ends are
		// read: styling the whole row for each operator in it cost the square
		// of the row's length.
		nonSpaceEnd := func(reverse bool) *node {
			var end *node
			l.eachMathInFlowChild(parentNode, parentStyle, reverse, func(ch mathStyledChild) bool {
				if !l.isMathSpaceLike(ch.node, ch.style) {
					end = ch.node
				}
				return end == nil
			})
			return end
		}
		first := nonSpaceEnd(false)
		if first == nil {
			return "infix", false
		}
		if last := nonSpaceEnd(true); last != first {
			if first == embNode {
				return "prefix", false
			}
			if last == embNode {
				return "postfix", false
			}
		}
		return "infix", false
	}
	if isMathScriptedNode(parentNode) {
		// Postfix when embNode is an in-flow child other than the first.
		var first *node
		l.eachMathInFlowChild(parentNode, parentStyle, false, func(ch mathStyledChild) bool {
			first = ch.node
			return false
		})
		if first != nil && first != embNode && embNode.parent == parentNode && embNode.tag != "" && embNode.pseudo == "" {
			if es := l.mathStyled(embNode, parentStyle); es.display != "none" && es.position != "absolute" && !es.fixed {
				return "postfix", false
			}
		}
	}
	return "infix", false
}

// resolveCoreOperatorProps resolves all dictionary and attribute properties for a core <mo>
// within its outermost embellished context per MathML Core §3.2.4.2 & Appendix B.1.
func (l *layout) resolveCoreOperatorProps(core *node, coreStyle style, embNode *node, parentNode *node, parentStyle style) mathOpProps {
	form, explicitForm := l.determineEmbellishedForm(core, embNode, parentNode, parentStyle)
	rawText, simpleText := tokenSimpleTextOnly(core)
	content := applyTextTransform(rawText, coreStyle.textTransform)

	cat := opCatDefault
	if simpleText {
		cat = lookupOperatorCategory(content, form)
		if cat == opCatDefault && !explicitForm {
			cat = lookupOperatorCategory(content, "infix")
			if cat == opCatDefault {
				cat = lookupOperatorCategory(content, "postfix")
			}
			if cat == opCatDefault {
				cat = lookupOperatorCategory(content, "prefix")
			}
		}
	}
	spec := mathOpCategorySpecs[cat]

	props := mathOpProps{
		core:          core,
		coreStyle:     coreStyle,
		form:          form,
		stretchy:      spec.stretchy,
		symmetric:     spec.symmetric,
		largeop:       spec.largeop,
		movablelimits: spec.movablelimits,
		stretchAxis:   mathStretchBlock,
	}

	if simpleText {
		r, rw := utf8.DecodeRuneInString(content)
		if rw == len(content) && r != utf8.RuneError {
			props.singleChar = r
			props.isSingleChar = true
			if hasInlineStretchAxis(r) {
				props.stretchAxis = mathStretchInline
			}
		}
	}

	if v, ok := parseMathBoolAttr(core.attrs["stretchy"]); ok {
		props.stretchy = v
	}
	if v, ok := parseMathBoolAttr(core.attrs["symmetric"]); ok {
		props.symmetric = v
	}
	if v, ok := parseMathBoolAttr(core.attrs["largeop"]); ok {
		props.largeop = v
	}
	if v, ok := parseMathBoolAttr(core.attrs["movablelimits"]); ok {
		props.movablelimits = v
	}

	coreMF := l.firstMathFont(coreStyle)
	coreFS := coreStyle.mathFontSize
	if coreFS <= 0 {
		coreFS = float64(coreStyle.size)
	}
	defLSpacePx := spec.lspaceEM * coreFS
	defRSpacePx := spec.rspaceEM * coreFS
	props.lspacePx = defLSpacePx
	props.rspacePx = defRSpacePx

	if lsAttr, ok := core.attrs["lspace"]; ok {
		if ll, valid := parseStrictLength(lsAttr, true, false); valid {
			cl := coreStyle.computeMathLen(ll, coreMF)
			if v, ok := resolveFloatLength(cl, defLSpacePx); ok {
				props.lspacePx = v
			}
		}
	}
	if rsAttr, ok := core.attrs["rspace"]; ok {
		if rl, valid := parseStrictLength(rsAttr, true, false); valid {
			cl := coreStyle.computeMathLen(rl, coreMF)
			if v, ok := resolveFloatLength(cl, defRSpacePx); ok {
				props.rspacePx = v
			}
		}
	}
	if minAttr, ok := core.attrs["minsize"]; ok {
		if ml, valid := parseStrictLength(minAttr, true, true); valid {
			props.minSize = coreStyle.computeMathLen(ml, coreMF)
			props.hasMinSize = true
		}
	}
	if maxAttr, ok := core.attrs["maxsize"]; ok {
		if ml, valid := parseStrictLength(maxAttr, true, true); valid {
			props.maxSize = coreStyle.computeMathLen(ml, coreMF)
			props.hasMaxSize = true
		}
	}
	_ = math.Round
	return props
}

func (mf *mathFont) buildUnicodeFallbackAssembly(buf *sfntBufferAlias, baseRune rune, horizontal bool) (mathGlyphAssembly, bool) {
	if mf == nil || mf.sfnt == nil || mf.hasMathVariants {
		return mathGlyphAssembly{}, false
	}
	spec, ok := unicodeGlyphAssemblies[baseRune]
	if !ok || spec.horizontal != horizontal {
		return mathGlyphAssembly{}, false
	}
	makePart := func(r rune, ext bool) (mathGlyphPart, bool) {
		gid, err := mf.sfnt.GlyphIndex(buf, r)
		if err != nil || gid == 0 {
			return mathGlyphPart{}, false
		}
		adv, asc, desc := mf.glyphMetricsDesign(buf, gid)
		fullAdv := asc + desc
		if horizontal {
			fullAdv = adv
		}
		if fullAdv <= 0 {
			return mathGlyphPart{}, false
		}
		return mathGlyphPart{
			glyph:       gid,
			fullAdvance: uint16(math.Round(fullAdv)),
			extender:    ext,
		}, true
	}
	var parts []mathGlyphPart
	p0, ok := makePart(spec.bottomLeft, false)
	if !ok {
		return mathGlyphAssembly{}, false
	}
	pExt, ok := makePart(spec.extender, true)
	if !ok {
		return mathGlyphAssembly{}, false
	}
	parts = append(parts, p0, pExt)
	if spec.topRight != 0 {
		if spec.middle != 0 {
			pMid, ok := makePart(spec.middle, false)
			if !ok {
				return mathGlyphAssembly{}, false
			}
			parts = append(parts, pMid, pExt)
		}
		pTop, ok := makePart(spec.topRight, false)
		if !ok {
			return mathGlyphAssembly{}, false
		}
		parts = append(parts, pTop)
	}
	return mathGlyphAssembly{parts: parts}, true
}
