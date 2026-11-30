package document

import (
	"bytes"
	"compress/zlib"
	_ "embed"
	"fmt"
	"io"
	"strings"
	"sync"

	"golang.org/x/image/font/opentype"
)

const (
	defaultMathFontFamily   = "STIX Two Math"
	defaultMathFontSourceID = -3
)

// stixTwoMathZlib embeds the unmodified upstream STIXTwoMath-Regular.otf
// (v2.13b171, SIL Open Font License 1.1; see licenses/fonts/stixtwomath.OFL.txt)
// compressed losslessly with zlib.
//
//go:embed stixtwomath_regular.otf.zlib
var stixTwoMathZlib []byte

var (
	defaultMathOnce   sync.Once
	defaultMathRaw    []byte
	defaultMathParsed *opentype.Font
	defaultMathTable  *mathFont
	defaultMathErr    error
)

func initEmbeddedMathFont() {
	defaultMathOnce.Do(func() {
		zr, err := zlib.NewReader(bytes.NewReader(stixTwoMathZlib))
		if err != nil {
			defaultMathErr = fmt.Errorf("nthtml: decompress default math font: %w", err)
			return
		}
		raw, err := io.ReadAll(zr)
		_ = zr.Close()
		if err != nil {
			defaultMathErr = fmt.Errorf("nthtml: read default math font: %w", err)
			return
		}
		parsed, err := opentype.Parse(raw)
		if err != nil {
			defaultMathErr = fmt.Errorf("nthtml: parse default math font: %w", err)
			return
		}
		mf, err := parseMathFont(raw)
		if err != nil {
			defaultMathErr = fmt.Errorf("nthtml: parse default MATH table: %w", err)
			return
		}
		defaultMathRaw = raw
		defaultMathParsed = parsed
		defaultMathTable = mf
	})
}

func loadEmbeddedMathFont() (*opentype.Font, *mathFont, error) {
	initEmbeddedMathFont()
	return defaultMathParsed, defaultMathTable, defaultMathErr
}

type embeddedMathFontSource struct{}

// DefaultMathFonts is a FaceSource backed by the embedded SIL OFL-1.1 STIX Two Math font.
var DefaultMathFonts FaceSource = embeddedMathFontSource{}

var defaultMathFonts FaceSource = DefaultMathFonts

func (embeddedMathFontSource) Face(family, variant string) ([]byte, error) {
	if !strings.EqualFold(family, defaultMathFontFamily) && !strings.EqualFold(family, "math") {
		return nil, fmt.Errorf("unknown math font family %q", family)
	}
	initEmbeddedMathFont()
	if defaultMathErr != nil {
		return nil, defaultMathErr
	}
	return defaultMathRaw, nil
}
