package conformance

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"io/fs"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"
	"nimbleterminal.dev/nthtml/document"
)

//go:embed mathml-manifest.json mathml-expectations.json testdata/mathml-geometry.json
var mathmlMetaFS embed.FS

type MathMLCase struct {
	Path              string      `json:"path"`
	Directory         string      `json:"directory"`
	Kind              string      `json:"kind"` // reftest, testharness, crashtest
	Mode              string      `json:"mode"` // reftest, extracted-geometry, crashtest, unsupported
	References        []Reference `json:"references,omitempty"`
	UnsupportedReason string      `json:"unsupported_reason,omitempty"`
}

type MathMLManifest struct {
	Repository string            `json:"repository"`
	Revision   string            `json:"revision"`
	Viewport   Viewport          `json:"viewport"`
	Counts     map[string]int    `json:"counts"`
	Files      map[string]string `json:"files"`
	Cases      []MathMLCase      `json:"cases"`
}

type MathMLElementBox struct {
	Tag    string `json:"tag"`
	ID     string `json:"id,omitempty"`
	Depth  int    `json:"depth"`
	X      int    `json:"x"`
	Y      int    `json:"y"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

type MathMLSubtree struct {
	ID       string             `json:"id,omitempty"`
	Rect     Rect               `json:"rect"`
	Elements []MathMLElementBox `json:"elements,omitempty"`
}

type MathMLChromeRecord struct {
	Path           string          `json:"path"`
	Kind           string          `json:"kind"`
	ChromePass     bool            `json:"chrome_pass"`
	ChromeSubtests int             `json:"chrome_subtests,omitempty"`
	ChromeFailed   int             `json:"chrome_failed,omitempty"`
	ChromeDiffPx   int             `json:"chrome_diff_pixels,omitempty"`
	ChromeMessage  string          `json:"chrome_message,omitempty"`
	Trees          []MathMLSubtree `json:"trees,omitempty"`
}

type MathMLGeometrySet struct {
	Browser  string                        `json:"browser"`
	Revision string                        `json:"revision"`
	Cases    map[string]MathMLChromeRecord `json:"cases"`
}

type MathMLExpectation struct {
	Mode         string `json:"mode"`
	Expected     string `json:"expected"` // PASS, FAIL, UNSUPPORTED
	Reason       string `json:"reason"`
	ChromeStatus string `json:"chrome_status,omitempty"` // PASS, FAIL
	ChromeNote   string `json:"chrome_note,omitempty"`
}

type MathMLExpectations struct {
	Revision string                       `json:"revision"`
	Browser  string                       `json:"browser"`
	Summary  map[string]int               `json:"summary"`
	ByMode   map[string]map[string]int    `json:"by_mode"`
	Cases    map[string]MathMLExpectation `json:"cases"`
}

type MathMLCaseResult struct {
	Path         string `json:"path"`
	Directory    string `json:"directory"`
	Kind         string `json:"kind"`
	Mode         string `json:"mode"`
	Status       string `json:"status"`
	Expected     string `json:"expected"`
	Unexpected   bool   `json:"unexpected"`
	Reason       string `json:"reason"`
	ChromeStatus string `json:"chrome_status,omitempty"`
	ChromeNote   string `json:"chrome_note,omitempty"`
}

type MathMLReport struct {
	Repository  string                    `json:"repository"`
	Revision    string                    `json:"revision"`
	Browser     string                    `json:"browser"`
	Viewport    Viewport                  `json:"viewport"`
	Counts      map[string]int            `json:"counts"`
	ByKind      map[string]int            `json:"by_kind"`
	ByMode      map[string]map[string]int `json:"by_mode"`
	ByDirectory map[string]map[string]int `json:"by_directory"`
	Unexpected  int                       `json:"unexpected"`
	Results     []MathMLCaseResult        `json:"results"`
}

type MathMLSuite struct {
	Manifest     MathMLManifest
	Expectations MathMLExpectations
	Geometry     MathMLGeometrySet
	Files        fs.FS

	once     sync.Once
	webFonts map[string][]byte
	ahemFont fixtureFonts
	initErr  error

	probeOnce sync.Once
	probes    map[string]bool
}

func LoadMathML() (*MathMLSuite, error) {
	mBytes, err := mathmlMetaFS.ReadFile("mathml-manifest.json")
	if err != nil {
		return nil, err
	}
	var m MathMLManifest
	if err := json.Unmarshal(mBytes, &m); err != nil {
		return nil, err
	}
	eBytes, err := mathmlMetaFS.ReadFile("mathml-expectations.json")
	if err != nil {
		return nil, err
	}
	var exp MathMLExpectations
	if err := json.Unmarshal(eBytes, &exp); err != nil {
		return nil, err
	}
	gBytes, err := mathmlMetaFS.ReadFile("testdata/mathml-geometry.json")
	if err != nil {
		return nil, err
	}
	var geom MathMLGeometrySet
	if err := json.Unmarshal(gBytes, &geom); err != nil {
		return nil, err
	}
	files, err := fs.Sub(fixtures, "testdata/wpt")
	if err != nil {
		return nil, err
	}
	s := &MathMLSuite{
		Manifest:     m,
		Expectations: exp,
		Geometry:     geom,
		Files:        files,
	}
	if err := s.Verify(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *MathMLSuite) Verify() error {
	m := s.Manifest
	if m.Repository != "https://github.com/web-platform-tests/wpt" || !revisionPattern.MatchString(m.Revision) {
		return fmt.Errorf("mathml: invalid WPT repository/revision")
	}
	if m.Viewport != (Viewport{800, 600}) {
		return fmt.Errorf("mathml: invalid viewport %+v", m.Viewport)
	}
	if len(m.Cases) == 0 || len(m.Files) == 0 {
		return fmt.Errorf("mathml: empty manifest")
	}
	for name, want := range m.Files {
		if !fs.ValidPath(name) || strings.Contains(name, "\\") {
			return fmt.Errorf("mathml: unsafe fixture path %q", name)
		}
		data, err := fs.ReadFile(s.Files, name)
		if err != nil {
			return fmt.Errorf("mathml: read %s: %w", name, err)
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != want {
			return fmt.Errorf("mathml: SHA-256 mismatch for %s", name)
		}
	}
	seen := make(map[string]bool, len(m.Cases))
	for _, c := range m.Cases {
		if seen[c.Path] || m.Files[c.Path] == "" {
			return fmt.Errorf("mathml: invalid or duplicate case %q", c.Path)
		}
		seen[c.Path] = true
	}
	return nil
}

func (s *MathMLSuite) ensureFonts() error {
	s.once.Do(func() {
		ahemData, err := fs.ReadFile(s.Files, ahemTTF)
		if err != nil {
			s.initErr = err
			return
		}
		s.ahemFont = fixtureFonts{ahem: ahemData}
		wf := map[string][]byte{
			"/" + ahemTTF: ahemData,
			ahemTTF:       ahemData,
		}
		for name := range s.Manifest.Files {
			ext := strings.ToLower(path.Ext(name))
			if ext == ".woff" || ext == ".ttf" || ext == ".otf" {
				raw, err := fs.ReadFile(s.Files, name)
				if err != nil {
					s.initErr = err
					return
				}
				wf["/"+name] = raw
				wf[name] = raw
			}
		}
		s.webFonts = wf
	})
	return s.initErr
}

type MathMLRunOptions struct {
	FilterDir  string
	FilterPath string
	Artifacts  string
}

func (s *MathMLSuite) Run(ctx context.Context, opts MathMLRunOptions) (MathMLReport, error) {
	if err := s.ensureFonts(); err != nil {
		return MathMLReport{}, err
	}
	rep := MathMLReport{
		Repository:  s.Manifest.Repository,
		Revision:    s.Manifest.Revision,
		Browser:     s.Geometry.Browser,
		Viewport:    s.Manifest.Viewport,
		Counts:      map[string]int{"PASS": 0, "FAIL": 0, "UNSUPPORTED": 0, "ERROR": 0},
		ByKind:      map[string]int{},
		ByMode:      map[string]map[string]int{},
		ByDirectory: map[string]map[string]int{},
	}
	for _, c := range s.Manifest.Cases {
		if err := ctx.Err(); err != nil {
			return rep, err
		}
		if opts.FilterDir != "" && !strings.Contains(c.Directory, opts.FilterDir) {
			continue
		}
		if opts.FilterPath != "" && !strings.Contains(c.Path, opts.FilterPath) {
			continue
		}
		res := s.runCase(ctx, c, opts)
		exp, hasExp := s.Expectations.Cases[c.Path]
		if hasExp {
			res.Expected = exp.Expected
			if res.ChromeStatus == "" {
				res.ChromeStatus = exp.ChromeStatus
				res.ChromeNote = exp.ChromeNote
			}
		}
		res.Unexpected = !hasExp || res.Status != res.Expected || res.Status == "ERROR"
		if res.Unexpected {
			rep.Unexpected++
		}
		rep.Counts[res.Status]++
		rep.ByKind[c.Kind]++
		if rep.ByMode[c.Mode] == nil {
			rep.ByMode[c.Mode] = map[string]int{"PASS": 0, "FAIL": 0, "UNSUPPORTED": 0, "ERROR": 0}
		}
		rep.ByMode[c.Mode][res.Status]++
		if rep.ByDirectory[c.Directory] == nil {
			rep.ByDirectory[c.Directory] = map[string]int{"PASS": 0, "FAIL": 0, "UNSUPPORTED": 0, "ERROR": 0}
		}
		rep.ByDirectory[c.Directory][res.Status]++
		rep.Results = append(rep.Results, res)
	}
	return rep, nil
}

func (s *MathMLSuite) runCase(ctx context.Context, c MathMLCase, opts MathMLRunOptions) MathMLCaseResult {
	res := MathMLCaseResult{
		Path:      c.Path,
		Directory: c.Directory,
		Kind:      c.Kind,
		Mode:      c.Mode,
	}
	if chr, ok := s.Geometry.Cases[c.Path]; ok {
		if chr.ChromePass {
			res.ChromeStatus = "PASS"
		} else {
			res.ChromeStatus = "FAIL"
			res.ChromeNote = chr.ChromeMessage
		}
	}

	switch c.Mode {
	case "unsupported":
		res.Status = "UNSUPPORTED"
		res.Reason = c.UnsupportedReason
		return res
	case "crashtest":
		return s.runCrashtest(ctx, c, res)
	case "reftest":
		return s.runReftest(ctx, c, res, opts)
	case "extracted-geometry":
		return s.runExtractedGeometry(ctx, c, res)
	default:
		res.Status = "ERROR"
		res.Reason = fmt.Sprintf("unknown mode %q", c.Mode)
		return res
	}
}

func (s *MathMLSuite) prepareDocumentBytes(ctx context.Context, relPath string, raw []byte) ([]byte, []string, error) {
	adapted, err := fixtureInput(ctx, relPath, raw)
	if err != nil {
		return nil, nil, err
	}
	// Discover pinned stylesheet and image references without modifying the vendored file.
	z := html.NewTokenizer(bytes.NewReader(adapted))
	var extraCSS strings.Builder
	var imagePaths []string
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			if z.Err() != io.EOF {
				return nil, nil, z.Err()
			}
			break
		}
		if tt != html.StartTagToken && tt != html.SelfClosingTagToken {
			continue
		}
		tok := z.Token()
		attrs := map[string]string{}
		for _, a := range tok.Attr {
			attrs[strings.ToLower(a.Key)] = a.Val
		}
		switch tok.Data {
		case "link":
			for _, r := range strings.Fields(strings.ToLower(attrs["rel"])) {
				if r == "stylesheet" && attrs["href"] != "" {
					cssPath, err := resolveMathMLAssetPath(relPath, attrs["href"])
					if err == nil && s.Manifest.Files[cssPath] != "" {
						if cssBytes, err := fs.ReadFile(s.Files, cssPath); err == nil {
							extraCSS.Write(cssBytes)
							extraCSS.WriteByte('\n')
						}
					}
				}
			}
		case "img":
			if attrs["src"] != "" {
				if imgPath, err := resolveMathMLAssetPath(relPath, attrs["src"]); err == nil && s.Manifest.Files[imgPath] != "" {
					imagePaths = append(imagePaths, imgPath)
				}
			}
		}
	}
	if extraCSS.Len() > 0 {
		tag := []byte("<style>" + extraCSS.String() + "</style>")
		if idx := bytes.Index(bytes.ToLower(adapted), []byte("<head>")); idx >= 0 {
			pos := idx + len("<head>")
			merged := make([]byte, 0, len(adapted)+len(tag))
			merged = append(merged, adapted[:pos]...)
			merged = append(merged, tag...)
			merged = append(merged, adapted[pos:]...)
			adapted = merged
		} else {
			adapted = append(tag, adapted...)
		}
	}
	return adapted, imagePaths, nil
}

func resolveMathMLAssetPath(docPath, ref string) (string, error) {
	u := strings.Split(strings.Split(strings.TrimSpace(ref), "?")[0], "#")[0]
	if u == "" || strings.Contains(u, "://") {
		return "", fmt.Errorf("external url %q", ref)
	}
	var resolved string
	if strings.HasPrefix(u, "/") {
		resolved = path.Clean(strings.TrimPrefix(u, "/"))
	} else {
		resolved = path.Clean(path.Join(path.Dir(docPath), u))
	}
	if !fs.ValidPath(resolved) || strings.HasPrefix(resolved, "..") {
		return "", fmt.Errorf("invalid asset path %q", ref)
	}
	return resolved, nil
}

func (s *MathMLSuite) renderMathMLDoc(ctx context.Context, relPath string) (*image.RGBA, *document.Result, error) {
	v := s.Manifest.Viewport
	if relPath == "about:blank" {
		canvas := image.NewRGBA(image.Rect(0, 0, v.Width, v.Height))
		draw.Draw(canvas, canvas.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
		return canvas, &document.Result{Image: canvas}, nil
	}
	raw, err := fs.ReadFile(s.Files, relPath)
	if err != nil {
		return nil, nil, err
	}
	input, imgAssets, err := s.prepareDocumentBytes(ctx, relPath, raw)
	if err != nil {
		return nil, nil, err
	}
	d, err := document.Parse(ctx, bytes.NewReader(input), document.Limits{})
	if err != nil {
		return nil, nil, err
	}
	var imgs map[string]image.Image
	if len(imgAssets) > 0 {
		imgs, _ = s.loadPinnedImages(relPath, d, imgAssets)
	}
	res, err := d.Render(ctx, document.Options{
		Width:          v.Width,
		ViewportHeight: v.Height,
		Fonts:          s.ahemFont,
		WebFonts:       s.webFonts,
		Images:         imgs,
	})
	if err != nil {
		return nil, nil, err
	}
	canvas := image.NewRGBA(image.Rect(0, 0, v.Width, v.Height))
	draw.Draw(canvas, canvas.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	clip := res.Image.Bounds().Intersect(canvas.Bounds())
	if !clip.Empty() {
		draw.Draw(canvas, clip, res.Image, clip.Min, draw.Over)
	}
	return canvas, res, nil
}

func (s *MathMLSuite) loadPinnedImages(docPath string, d *document.Document, assets []string) (map[string]image.Image, error) {
	dummySuite := Suite{Manifest: Manifest{Files: s.Manifest.Files}, Files: s.Files}
	return dummySuite.images(context.Background(), docPath, d, assets)
}

func (s *MathMLSuite) runCrashtest(ctx context.Context, c MathMLCase, res MathMLCaseResult) MathMLCaseResult {
	raw, err := fs.ReadFile(s.Files, c.Path)
	if err != nil {
		res.Status = "ERROR"
		res.Reason = err.Error()
		return res
	}
	inputs := [][]byte{raw}
	if adapted, _, err := s.prepareDocumentBytes(ctx, c.Path, raw); err == nil && !bytes.Equal(adapted, raw) {
		inputs = append([][]byte{adapted}, inputs...)
	}
	v := s.Manifest.Viewport
	for _, inp := range inputs {
		d, err := document.Parse(ctx, bytes.NewReader(inp), document.Limits{})
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				res.Status = "ERROR"
				res.Reason = err.Error()
				return res
			}
			continue
		}
		_, err = d.Render(ctx, document.Options{
			Width:          v.Width,
			ViewportHeight: v.Height,
			Fonts:          s.ahemFont,
			WebFonts:       s.webFonts,
		})
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			res.Status = "ERROR"
			res.Reason = err.Error()
			return res
		}
		_, err = d.TTY(ctx, 80)
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			res.Status = "ERROR"
			res.Reason = err.Error()
			return res
		}
	}
	res.Status = "PASS"
	res.Reason = "Completed parse, pixel layout, and TTY extraction within bounds without panic"
	return res
}

func (s *MathMLSuite) evalFeatureProbes(ctx context.Context) map[string]bool {
	s.probeOnce.Do(func() {
		p := map[string]bool{}
		measure := func(markup string) []MathMLSubtree {
			d, err := document.Parse(ctx, strings.NewReader("<!doctype html><body>"+markup+"</body>"), document.Limits{})
			if err != nil {
				return nil
			}
			res, err := d.Render(ctx, document.Options{Width: 800, ViewportHeight: 600, Fonts: s.ahemFont, WebFonts: s.webFonts})
			if err != nil {
				return nil
			}
			return extractNTHTMLMathTrees(res.Boxes)
		}
		// 1. math root layout (MathDepth > 0)
		if t := measure(`<math><mtext>x</mtext></math>`); len(t) == 1 && len(t[0].Elements) == 1 {
			p["math"] = true
		}
		// 2. mspace (matches WPT MathMLFeatureDetection.has_mspace)
		if t := measure(`<math><mspace></mspace><mspace width="20px" height="10px"></mspace></math>`); len(t) == 1 && len(t[0].Elements) == 2 {
			p["mspace"] = t[0].Elements[1].Width-t[0].Elements[0].Width > 10
		}
		// 3. operator spacing (matches WPT MathMLFeatureDetection.has_operator_spacing)
		if t := measure(`<math><mrow><mn>1</mn><mo lspace="0px" rspace="0px">+</mo><mn>2</mn></mrow><mrow><mn>1</mn><mo lspace="20px" rspace="20px">+</mo><mn>2</mn></mrow></math>`); len(t) == 1 && len(t[0].Elements) >= 2 {
			// mrow[0] at Elements[0], mrow[1] at Elements[4]
			var mrows []MathMLElementBox
			for _, el := range t[0].Elements {
				if el.Tag == "mrow" {
					mrows = append(mrows, el)
				}
			}
			if len(mrows) == 2 {
				p["mrow"] = mrows[1].Width-mrows[0].Width > 30
			}
		}
		// 4. mfrac (matches WPT MathMLFeatureDetection.has_mfrac)
		if t := measure(`<math><mfrac><mspace height="50px" depth="50px"></mspace><mspace height="50px" depth="50px"></mspace></mfrac><mfrac><mspace height="60px" depth="60px"></mspace><mspace height="60px" depth="60px"></mspace></mfrac></math>`); len(t) == 1 {
			var mfracs []MathMLElementBox
			for _, el := range t[0].Elements {
				if el.Tag == "mfrac" {
					mfracs = append(mfracs, el)
				}
			}
			if len(mfracs) == 2 {
				p["mfrac"] = mfracs[1].Height-mfracs[0].Height > 30
			}
		}
		// 5. msqrt / mroot (matches WPT MathMLFeatureDetection.has_msqrt)
		if t := measure(`<math><mrow style="font-size:20px"><mtext>A</mtext></mrow><msqrt style="font-size:20px"><mtext>A</mtext></msqrt></math>`); len(t) == 1 {
			var wMrow, wSqrt int
			for _, el := range t[0].Elements {
				if el.Tag == "mrow" {
					wMrow = el.Width
				} else if el.Tag == "msqrt" {
					wSqrt = el.Width
				}
			}
			p["msqrt"] = wSqrt-wMrow > 4
		}
		// 6. scripts (msub/msup/msubsup/mmultiscripts)
		if t := measure(`<math><mrow><mspace width="20px" height="20px"/><mspace width="20px" height="20px"/></mrow><msubsup><mspace width="20px" height="20px"/><mspace width="20px" height="10px"/><mspace width="20px" height="10px"/></msubsup></math>`); len(t) == 1 {
			var wRow, wSubSup, hRow, hSubSup int
			for _, el := range t[0].Elements {
				if el.Tag == "mrow" {
					wRow, hRow = el.Width, el.Height
				} else if el.Tag == "msubsup" {
					wSubSup, hSubSup = el.Width, el.Height
				}
			}
			p["scripts"] = wSubSup > 0 && wSubSup < wRow+10 && hSubSup > hRow
		}
		// 7. underover (matches WPT MathMLFeatureDetection.has_munderover)
		if t := measure(`<math><munderover><mspace width="20px"/><mspace width="20px"/><mspace width="20px"/></munderover><munderover><mspace width="40px"/><mspace width="40px"/><mspace width="40px"/></munderover></math>`); len(t) == 1 {
			var uo []MathMLElementBox
			for _, el := range t[0].Elements {
				if el.Tag == "munderover" {
					uo = append(uo, el)
				}
			}
			if len(uo) == 2 {
				delta := uo[1].Width - uo[0].Width
				p["underover"] = delta > 10 && delta < 30
			}
		}
		// 8. mpadded
		if t := measure(`<math><mpadded width="45px" height="30px" depth="20px"><mspace width="10px" height="5px"/></mpadded></math>`); len(t) == 1 && len(t[0].Elements) >= 1 {
			p["mpadded"] = absInt(t[0].Elements[0].Width-45) <= 1 && absInt(t[0].Elements[0].Height-50) <= 1
		}
		// 9. stretchy operators
		if t := measure(`<style>@font-face{font-family:S;src:url("/fonts/math/stretchy.woff");}</style><math><mrow style="font-family:S;font-size:10px"><mo stretchy="true">&#x295C;</mo><mspace height="40px" depth="40px"/></mrow></math>`); len(t) == 1 {
			for _, el := range t[0].Elements {
				if el.Tag == "mo" && el.Height >= 70 {
					p["stretchy"] = true
				}
			}
		}
		s.probes = p
	})
	return s.probes
}

func requiredMathMLProbes(rawLower string) []string {
	var req []string
	if strings.Contains(rawLower, "<math") || strings.Contains(rawLower, ":math") {
		req = append(req, "math")
	}
	if strings.Contains(rawLower, "<mspace") || strings.Contains(rawLower, `ensure_for_match_reftest("has_mspace")`) {
		req = append(req, "mspace")
	}
	if strings.Contains(rawLower, `ensure_for_match_reftest("has_operator_spacing")`) {
		req = append(req, "mrow")
	}
	if strings.Contains(rawLower, "<mfrac") || strings.Contains(rawLower, `ensure_for_match_reftest("has_mfrac")`) {
		req = append(req, "mfrac")
	}
	if strings.Contains(rawLower, "<msqrt") || strings.Contains(rawLower, "<mroot") || strings.Contains(rawLower, `ensure_for_match_reftest("has_msqrt")`) {
		req = append(req, "msqrt")
	}
	if strings.Contains(rawLower, "<msub") || strings.Contains(rawLower, "<msup") || strings.Contains(rawLower, "<msubsup") || strings.Contains(rawLower, "<mmultiscripts") {
		req = append(req, "scripts")
	}
	if strings.Contains(rawLower, "<munder") || strings.Contains(rawLower, "<mover") || strings.Contains(rawLower, "<munderover") || strings.Contains(rawLower, `ensure_for_match_reftest("has_munderover")`) {
		req = append(req, "underover")
	}
	if strings.Contains(rawLower, "<mpadded") {
		req = append(req, "mpadded")
	}
	if strings.Contains(rawLower, "has_operator_stretchy") || strings.Contains(rawLower, `stretchy="true"`) {
		req = append(req, "stretchy")
	}
	return req
}

func (s *MathMLSuite) runReftest(ctx context.Context, c MathMLCase, res MathMLCaseResult, opts MathMLRunOptions) MathMLCaseResult {
	if raw, err := fs.ReadFile(s.Files, c.Path); err == nil {
		probes := s.evalFeatureProbes(ctx)
		for _, need := range requiredMathMLProbes(strings.ToLower(string(raw))) {
			if !probes[need] {
				res.Status = "FAIL"
				res.Reason = fmt.Sprintf("MathML %s layout probe not yet active (prevents vacuous match)", need)
				return res
			}
		}
	}
	testImg, _, err := s.renderMathMLDoc(ctx, c.Path)
	if err != nil {
		res.Status = "FAIL"
		res.Reason = "render test: " + err.Error()
		return res
	}
	var cmps []Comparison
	for i, ref := range c.References {
		refImg, _, err := s.renderMathMLDoc(ctx, ref.Path)
		if err != nil {
			res.Status = "FAIL"
			res.Reason = fmt.Sprintf("render ref %s: %v", ref.Path, err)
			return res
		}
		diffPx, maxDelta, diffImg := Compare(testImg, refImg)
		cmp := Comparison{
			Reference:            ref.Path,
			Relation:             ref.Relation,
			DifferentPixels:      diffPx,
			MaxChannelDifference: maxDelta,
			Equal:                diffPx == 0,
		}
		if opts.Artifacts != "" && ((ref.Relation == "match" && !cmp.Equal) || (ref.Relation == "mismatch" && cmp.Equal)) {
			sum := sha256.Sum256([]byte(c.Path))
			prefix := fmt.Sprintf("%x-%d", sum[:6], i)
			_ = writePNG(filepath.Join(opts.Artifacts, prefix+"-test.png"), testImg)
			_ = writePNG(filepath.Join(opts.Artifacts, prefix+"-ref.png"), refImg)
			_ = writePNG(filepath.Join(opts.Artifacts, prefix+"-diff.png"), diffImg)
		}
		cmps = append(cmps, cmp)
	}
	if Satisfies(cmps) {
		res.Status = "PASS"
		res.Reason = "Exact RGBA match against WPT reference"
	} else {
		res.Status = "FAIL"
		if len(cmps) > 0 {
			res.Reason = fmt.Sprintf("Reftest pixel mismatch (%s %s: %d differing pixels, max channel Δ=%d)",
				cmps[0].Relation, cmps[0].Reference, cmps[0].DifferentPixels, cmps[0].MaxChannelDifference)
		} else {
			res.Reason = "No references satisfied"
		}
	}
	return res
}

func extractNTHTMLMathTrees(boxes []document.Box) []MathMLSubtree {
	type indexedRoot struct {
		nodeID  int
		subtree MathMLSubtree
	}
	type indexedElem struct {
		nodeID int
		elem   MathMLElementBox
	}
	var roots []indexedRoot
	for _, b := range boxes {
		if b.MathDepth == 1 && b.Tag == "math" {
			roots = append(roots, indexedRoot{
				nodeID: b.MathNodeID,
				subtree: MathMLSubtree{
					ID:   b.Anchor,
					Rect: rectFromImage(b.Bounds),
				},
			})
		}
	}
	if len(roots) == 0 {
		return nil
	}
	sort.SliceStable(roots, func(i, j int) bool {
		return roots[i].nodeID < roots[j].nodeID
	})
	rootIdxByID := make(map[int]int, len(roots))
	for i, r := range roots {
		if r.nodeID > 0 {
			rootIdxByID[r.nodeID] = i
		}
	}
	elemLists := make([][]indexedElem, len(roots))
	lastTreeIdx := 0
	for _, b := range boxes {
		if b.MathDepth <= 0 {
			continue
		}
		if b.MathDepth == 1 && b.Tag == "math" {
			if idx, ok := rootIdxByID[b.MathNodeID]; ok {
				lastTreeIdx = idx
			}
			continue
		}
		tIdx := lastTreeIdx
		if b.MathRootID > 0 {
			if idx, ok := rootIdxByID[b.MathRootID]; ok {
				tIdx = idx
			}
		}
		rt := roots[tIdx].subtree.Rect
		elemLists[tIdx] = append(elemLists[tIdx], indexedElem{
			nodeID: b.MathNodeID,
			elem: MathMLElementBox{
				Tag:    b.Tag,
				ID:     b.Anchor,
				Depth:  b.MathDepth,
				X:      b.Bounds.Min.X - rt.X,
				Y:      b.Bounds.Min.Y - rt.Y,
				Width:  b.Bounds.Dx(),
				Height: b.Bounds.Dy(),
			},
		})
	}
	trees := make([]MathMLSubtree, len(roots))
	for i, r := range roots {
		list := elemLists[i]
		sort.SliceStable(list, func(a, b int) bool {
			return list[a].nodeID < list[b].nodeID
		})
		elems := make([]MathMLElementBox, len(list))
		for j, ie := range list {
			elems[j] = ie.elem
		}
		r.subtree.Elements = elems
		trees[i] = r.subtree
	}
	return trees
}

func (s *MathMLSuite) runExtractedGeometry(ctx context.Context, c MathMLCase, res MathMLCaseResult) MathMLCaseResult {
	chr, ok := s.Geometry.Cases[c.Path]
	if !ok {
		res.Status = "ERROR"
		res.Reason = "missing Chrome reference geometry in mathml-geometry.json"
		return res
	}
	_, ntRes, err := s.renderMathMLDoc(ctx, c.Path)
	if err != nil {
		res.Status = "FAIL"
		res.Reason = "render: " + err.Error()
		return res
	}
	ntTrees := extractNTHTMLMathTrees(ntRes.Boxes)
	if len(ntTrees) != len(chr.Trees) {
		res.Status = "FAIL"
		res.Reason = fmt.Sprintf("math root box count mismatch: nthtml=%d vs chrome=%d", len(ntTrees), len(chr.Trees))
		return res
	}
	for i := range chr.Trees {
		ct := chr.Trees[i]
		nt := ntTrees[i]
		if absInt(nt.Rect.Width-ct.Rect.Width) > 1 || absInt(nt.Rect.Height-ct.Rect.Height) > 1 {
			res.Status = "FAIL"
			res.Reason = fmt.Sprintf("math[%d] size mismatch: nthtml=%dx%d vs chrome=%dx%d",
				i, nt.Rect.Width, nt.Rect.Height, ct.Rect.Width, ct.Rect.Height)
			return res
		}
		if len(nt.Elements) != len(ct.Elements) {
			res.Status = "FAIL"
			res.Reason = fmt.Sprintf("math[%d] visible element count mismatch: nthtml=%d vs chrome=%d",
				i, len(nt.Elements), len(ct.Elements))
			return res
		}
		for j := range ct.Elements {
			ce := ct.Elements[j]
			ne := nt.Elements[j]
			if ne.Tag != ce.Tag {
				res.Status = "FAIL"
				res.Reason = fmt.Sprintf("math[%d] element[%d] tag mismatch: nthtml=<%s> vs chrome=<%s>",
					i, j, ne.Tag, ce.Tag)
				return res
			}
			dx := absInt(ne.X - ce.X)
			dy := absInt(ne.Y - ce.Y)
			dw := absInt(ne.Width - ce.Width)
			dh := absInt(ne.Height - ce.Height)
			if dx > 1 || dy > 1 || dw > 1 || dh > 1 {
				res.Status = "FAIL"
				res.Reason = fmt.Sprintf("math[%d] <%s>[%d] geometry mismatch: nthtml=(%d,%d %dx%d) vs chrome=(%d,%d %dx%d)",
					i, ce.Tag, j, ne.X, ne.Y, ne.Width, ne.Height, ce.X, ce.Y, ce.Width, ce.Height)
				return res
			}
		}
	}
	res.Status = "PASS"
	res.Reason = fmt.Sprintf("Extracted geometry matches Chrome across %d <math> subtree(s)", len(chr.Trees))
	return res
}

const mathmlTHInitScript = `(() => {
	const st = { ready: false, done: false, pass: true, total: 0, failed: 0, msg: "", resolvers: [] };
	window.__nthtmlTH = st;
	let _acc;
	Object.defineProperty(window, "add_completion_callback", {
		configurable: true,
		enumerable: true,
		get() { return _acc; },
		set(fn) {
			_acc = fn;
			if (typeof fn === "function") {
				queueMicrotask(() => {
					try {
						if (typeof window.setup === "function") {
							window.setup({ output: false });
						}
						st.ready = true;
						fn((tests, harnessStatus) => {
							st.total = tests.length;
							const fails = [];
							for (const t of tests) {
								if (t.status !== 0) {
									st.failed++;
									if (fails.length < 3) {
										fails.push((t.name || "subtest") + ": " + (t.message || "failed"));
									}
								}
							}
							if (harnessStatus && harnessStatus.status !== 0) {
								st.pass = false;
								fails.push("harness status " + harnessStatus.status);
							}
							st.pass = st.pass && st.failed === 0;
							st.msg = fails.join("; ");
							st.done = true;
							for (const r of st.resolvers) r();
						});
					} catch (e) {
						st.msg = String(e);
					}
				});
			}
		}
	});
})();`

// CaptureMathMLChrome launches headless Chrome over offline CDP to capture:
//  1. Extracted box geometry + testharness.js pass/fail status for all extracted-geometry cases.
//  2. Chrome's own reftest pass/fail status for all runnable reftests (unless geometryOnly is true).
func (s *MathMLSuite) CaptureMathMLChrome(ctx context.Context, chromiumPath string, geometryOnly ...bool) (MathMLGeometrySet, error) {
	onlyGeom := len(geometryOnly) > 0 && geometryOnly[0]
	baseSuite := Suite{
		Manifest: Manifest{
			Repository: s.Manifest.Repository,
			Revision:   s.Manifest.Revision,
			Viewport:   s.Manifest.Viewport,
			Files:      s.Manifest.Files,
		},
		Files: s.Files,
	}
	session, err := startCDPSession(ctx, baseSuite, chromiumPath)
	if err != nil {
		return MathMLGeometrySet{}, err
	}
	defer session.close()
	session.pinnedMap = s.Manifest.Files
	if rawMath, err := document.DefaultMathFonts.Face("STIX Two Math", "Regular"); err == nil {
		session.extraAssets = map[string][]byte{
			"__nthtml_stix_two_math.otf": rawMath,
		}
	}
	if _, err := session.call(ctx, "Page.addScriptToEvaluateOnNewDocument", map[string]any{
		"source": mathmlTHInitScript,
	}, session.sessionID); err != nil {
		return MathMLGeometrySet{}, err
	}

	out := MathMLGeometrySet{
		Browser:  session.browserVer,
		Revision: s.Manifest.Revision,
		Cases:    make(map[string]MathMLChromeRecord),
	}
	if onlyGeom {
		for k, v := range s.Geometry.Cases {
			out.Cases[k] = v
		}
	}

	shotCache := make(map[string]*image.RGBA)
	doneCount := 0
	for _, c := range s.Manifest.Cases {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		switch c.Mode {
		case "extracted-geometry":
			caseCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
			rec, err := captureChromeGeometryCase(caseCtx, session, c, s.Manifest.Viewport)
			cancel()
			if err != nil {
				return out, fmt.Errorf("chrome capture %s: %w", c.Path, err)
			}
			out.Cases[c.Path] = rec
			doneCount++
		case "reftest":
			if onlyGeom {
				continue
			}
			caseCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
			rec, err := captureChromeReftestCase(caseCtx, session, c, s.Manifest.Viewport, shotCache)
			cancel()
			if err != nil {
				return out, fmt.Errorf("chrome reftest %s: %w", c.Path, err)
			}
			out.Cases[c.Path] = rec
			doneCount++
		default:
			continue
		}
		if doneCount%25 == 0 {
			fmt.Printf("  captured %d/%d tests...\n", doneCount,
				s.Manifest.Counts["mode_extracted-geometry"]+s.Manifest.Counts["mode_reftest"])
		}
	}
	return out, nil
}

func navigateCDPPage(ctx context.Context, s *cdpSession, relPath string) error {
	s.nextID++
	targetURL := fmt.Sprintf("http://wpt.local/%s?_nt=%d", relPath, s.nextID)
	navID := s.send("Page.navigate", map[string]any{"url": targetURL}, s.sessionID)
	navDone, loadDone := false, false
	for !navDone || !loadDone {
		if err := ctx.Err(); err != nil {
			return err
		}
		raw, err := s.outR.ReadBytes(0)
		if err != nil {
			return fmt.Errorf("cdp navigate read: %w", err)
		}
		raw = bytes.TrimSuffix(raw, []byte{0})
		if len(raw) == 0 {
			continue
		}
		var msg cdpMessage
		if err := json.Unmarshal(raw, &msg); err != nil {
			return err
		}
		if msg.Method == "Fetch.requestPaused" {
			s.handleFetchPaused(msg)
			continue
		}
		if msg.Method == "Page.loadEventFired" {
			loadDone = true
		}
		if msg.ID == navID {
			if msg.Error != nil {
				return fmt.Errorf("cdp Page.navigate: %s", msg.Error.Message)
			}
			navDone = true
		}
	}
	return nil
}

func captureChromeGeometryCase(ctx context.Context, s *cdpSession, c MathMLCase, v Viewport) (MathMLChromeRecord, error) {
	if err := navigateCDPPage(ctx, s, c.Path); err != nil {
		return MathMLChromeRecord{}, err
	}
	expr := fmt.Sprintf(`(async () => {
		const mathNS = "http://www.w3.org/1998/Math/MathML";
		const ns = "http://www.w3.org/1999/xhtml";
		const style = document.createElementNS(ns, "style");
		style.textContent = "*, *::before, *::after { animation: none !important; transition: none !important; caret-color: transparent !important; }";
		(document.head || document.documentElement).appendChild(style);
		if (document.fonts && document.fonts.ready) {
			await document.fonts.ready;
		}
		let thPass = true;
		let thTotal = 0;
		let thFailed = 0;
		let thMsg = "";
		const st = window.__nthtmlTH;
		if (st && st.ready) {
			if (!st.done) {
				await new Promise(resolve => {
					st.resolvers.push(resolve);
					setTimeout(resolve, 3000);
				});
			}
			thPass = st.pass && st.done;
			thTotal = st.total;
			thFailed = st.failed;
			thMsg = st.done ? st.msg : "testharness timeout";
		} else {
			for (let i = 0; i < 30 && document.documentElement.classList.contains("reftest-wait"); i++) {
				await new Promise(r => setTimeout(r, 50));
			}
		}
		const mathFontStyle = document.createElementNS(ns, "style");
		mathFontStyle.textContent = '@font-face { font-family: "STIX Two Math"; src: url("/__nthtml_stix_two_math.otf"); } :where(math) { font-family: "STIX Two Math", math; }';
		const headEl = document.head || document.documentElement;
		headEl.insertBefore(mathFontStyle, headEl.firstChild);
		if (document.fonts && document.fonts.load) {
			try { await document.fonts.load('16px "STIX Two Math"'); } catch (_) {}
			await document.fonts.ready;
		}
		await new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)));

		const mathRoots = Array.from(document.querySelectorAll("math")).filter(el => {
			if (el.namespaceURI !== mathNS) return false;
			const cs = getComputedStyle(el);
			return cs.display !== "none" && cs.display !== "contents";
		});

		const trees = mathRoots.map(m => {
			const mr = m.getBoundingClientRect();
			const elements = [];
			function walk(parent, depth) {
				for (const ch of parent.children) {
					const tag = ch.tagName.toLowerCase();
					if (ch.namespaceURI !== mathNS) continue;
					if (tag === "math") continue;
					const cs = getComputedStyle(ch);
					if (cs.display === "none") continue;
					if (cs.display === "contents") {
						walk(ch, depth);
						continue;
					}
					const r = ch.getBoundingClientRect();
					elements.push({
						tag: tag,
						id: ch.id || "",
						depth: depth,
						x: Math.round(r.left - mr.left),
						y: Math.round(r.top - mr.top),
						width: Math.round(r.width),
						height: Math.round(r.height)
					});
					walk(ch, depth + 1);
				}
			}
			walk(m, 2);
			return {
				id: m.id || "",
				rect: {
					x: Math.round(mr.left),
					y: Math.round(mr.top),
					width: Math.round(mr.width),
					height: Math.round(mr.height)
				},
				elements: elements
			};
		});

		return {
			path: %q,
			kind: %q,
			chrome_pass: thPass,
			chrome_subtests: thTotal,
			chrome_failed: thFailed,
			chrome_message: thMsg,
			trees: trees
		};
	})()`, c.Path, c.Kind)

	evalRaw, err := s.call(ctx, "Runtime.evaluate", map[string]any{
		"expression":    expr,
		"awaitPromise":  true,
		"returnByValue": true,
	}, s.sessionID)
	if err != nil {
		return MathMLChromeRecord{}, err
	}
	var evalRes struct {
		Result struct {
			Value MathMLChromeRecord `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text string `json:"text"`
		} `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(evalRaw, &evalRes); err != nil {
		return MathMLChromeRecord{}, err
	}
	if evalRes.ExceptionDetails != nil {
		return MathMLChromeRecord{}, fmt.Errorf("js exception: %s", evalRes.ExceptionDetails.Text)
	}
	_ = v
	return evalRes.Result.Value, nil
}

func captureCDPScreenshot(ctx context.Context, s *cdpSession, relPath string, v Viewport, cache map[string]*image.RGBA) (*image.RGBA, error) {
	if relPath == "about:blank" {
		rgba := image.NewRGBA(image.Rect(0, 0, v.Width, v.Height))
		draw.Draw(rgba, rgba.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
		return rgba, nil
	}
	if cached, ok := cache[relPath]; ok {
		return cached, nil
	}
	if err := navigateCDPPage(ctx, s, relPath); err != nil {
		return nil, err
	}
	waitExpr := `(async () => {
		const ns = "http://www.w3.org/1999/xhtml";
		const style = document.createElementNS(ns, "style");
		style.textContent = "*, *::before, *::after { animation: none !important; transition: none !important; caret-color: transparent !important; }";
		(document.head || document.documentElement).appendChild(style);
		if (document.fonts && document.fonts.ready) {
			await document.fonts.ready;
		}
		for (let i = 0; i < 20 && document.documentElement.classList.contains("reftest-wait"); i++) {
			await new Promise(r => setTimeout(r, 50));
		}
		await new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)));
		return true;
	})()`
	if _, err := s.call(ctx, "Runtime.evaluate", map[string]any{
		"expression":    waitExpr,
		"awaitPromise":  true,
		"returnByValue": true,
	}, s.sessionID); err != nil {
		return nil, err
	}
	shotRaw, err := s.call(ctx, "Page.captureScreenshot", map[string]any{
		"format": "png",
		"clip": map[string]any{
			"x": 0, "y": 0, "width": v.Width, "height": v.Height, "scale": 1,
		},
	}, s.sessionID)
	if err != nil {
		return nil, err
	}
	var shotRes struct {
		Data string `json:"data"`
	}
	if err := json.Unmarshal(shotRaw, &shotRes); err != nil {
		return nil, err
	}
	pngBytes, err := base64.StdEncoding.DecodeString(shotRes.Data)
	if err != nil {
		return nil, err
	}
	decoded, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		return nil, err
	}
	rgba := image.NewRGBA(image.Rect(0, 0, v.Width, v.Height))
	draw.Draw(rgba, rgba.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(rgba, decoded.Bounds(), decoded, decoded.Bounds().Min, draw.Over)
	if cache != nil {
		cache[relPath] = rgba
	}
	return rgba, nil
}

func captureChromeReftestCase(ctx context.Context, s *cdpSession, c MathMLCase, v Viewport, cache map[string]*image.RGBA) (MathMLChromeRecord, error) {
	rec := MathMLChromeRecord{Path: c.Path, Kind: c.Kind}
	testImg, err := captureCDPScreenshot(ctx, s, c.Path, v, cache)
	if err != nil {
		rec.ChromePass = false
		rec.ChromeMessage = err.Error()
		return rec, nil
	}
	var cmps []Comparison
	for _, ref := range c.References {
		refImg, err := captureCDPScreenshot(ctx, s, ref.Path, v, cache)
		if err != nil {
			rec.ChromePass = false
			rec.ChromeMessage = err.Error()
			return rec, nil
		}
		diffPx, maxDelta, _ := Compare(testImg, refImg)
		cmps = append(cmps, Comparison{
			Reference:            ref.Path,
			Relation:             ref.Relation,
			DifferentPixels:      diffPx,
			MaxChannelDifference: maxDelta,
			Equal:                diffPx == 0,
		})
	}
	rec.ChromePass = Satisfies(cmps)
	if len(cmps) > 0 {
		rec.ChromeDiffPx = cmps[0].DifferentPixels
		if !rec.ChromePass {
			bad := cmps[0]
			for _, c := range cmps {
				if (c.Relation == "match" && !c.Equal) || (c.Relation == "mismatch" && c.Equal) {
					bad = c
					break
				}
			}
			rec.ChromeMessage = fmt.Sprintf("Chrome reftest %s failure vs %s (%d differing pixels, max Δ=%d)",
				bad.Relation, bad.Reference, bad.DifferentPixels, bad.MaxChannelDifference)
		}
	}
	return rec, nil
}

var mathmlFailureNotes = map[string]string{
	// Verified Blink/Chrome layout bugs where nthtml follows MathML Core:
	"mathml/presentation-markup/scripts/subsup-parameters-1.html":                                          "Chrome bug on math[9] (SubscriptTopMax): Blink omits sub.ascent - SubShift from <msub> ascent (80px, clipping sub at y=-20); nthtml follows MathML Core §3.4.1.2 (100px)",
	"mathml/presentation-markup/scripts/subsup-parameters-2.html":                                          "Chrome bug on math[4]/math[8] (LargeOpItalicCorrection): Blink shifts <msub> subscript left by ic but omits -ic from container inline size; nthtml follows MathML Core §3.4.1.2",
	"mathml/presentation-markup/scripts/scripts-rendering-from-in-flow.html":                               "Chrome bug on <mmultiscripts> width: Blink ComputeMinMaxSizes carries postscript pair max width into prescript pairs (+128px empty space); nthtml follows MathML Core §3.4.3.1",
	"mathml/presentation-markup/scripts/cramped-001.html":                                                  "Chrome bug on math[28] (#mmultiscripts-002): Blink ComputeMinMaxSizes inflates <mmultiscripts> width to 160px while rightmost child ends at x=70; nthtml matches 0..27 and sizes 28 to 70px",
	"mathml/presentation-markup/mrow/legacy-mstyle-attributes.html":                                        "Chrome bug on math[4] (crbug.com/6606): Blink fails to filter space-like <mspace> sibling when computing embellished operator form, treating infix <mo>|</mo> as prefix",
	"mathml/presentation-markup/mrow/spacing.html":                                                         "Chrome bug on math[1]: Blink ComputeMinMaxSizes sizes <msqrt> surd box to max glyph variant width across all size variants (+7px) instead of shaped glyph width",
	"mathml/presentation-markup/operators/size-and-position-of-stretchy-fences-with-default-font-001.html": "Chrome bug: Blink ComputeMinMaxSizes sizes block-stretchy '(' box to max STIX Two Math variant width (10.13px) instead of shaped variant width (6.10px)",
	"mathml/relations/css-styling/width-height-005.html":                                                   "Chrome bug on math[12]: Blink ComputeMinMaxSizes inflates <msqrt> surd box width by +2px (max variant width vs shaped glyph width)",
	"mathml/relations/css-styling/width-height-006.html":                                                   "Chrome bug on math[6]: Blink ComputeMinMaxSizes inflates <msqrt> surd box width by +2px (max variant width vs shaped glyph width)",

	// WPT synthetic test fonts with OS/2 sxHeight=0 and no 'x' glyph (CSS Values 4 0.5em vs macOS CoreText 0.66*ascent):
	"mathml/presentation-markup/tables/table-axis-height.html":     "WPT test font has OS/2 sxHeight=0 and no 'x' glyph; nthtml uses CSS Values 4 §6.1.1 0.5em fallback (6px) whereas macOS CoreText synthesizes 0.66*ascent (8px)",
	"mathml/presentation-markup/operators/mo-lspace-rspace-5.html": "WPT test font stretchy.woff has OS/2 sxHeight=0 and no 'x' glyph; <mtd> 0.5ex vertical padding uses CSS Values 4 0.5em (263px) vs macOS CoreText 0.66*ascent (267px); widths match 1670==1670",
	"mathml/relations/css-styling/displaystyle-1.html":             "WPT test font largeop.woff has OS/2 sxHeight=0 and no 'x' glyph; <mtd> 0.5ex vertical padding uses CSS Values 4 0.5em (15px) vs macOS CoreText 0.66*ascent (17px); widths match 18==18",
	"mathml/relations/css-styling/displaystyle-2.html":             "WPT test font largeop.woff has OS/2 sxHeight=0 and no 'x' glyph; <mtd> 0.5ex vertical padding uses CSS Values 4 0.5em (55px) vs macOS CoreText 0.66*ascent (57px); widths match 36==36",

	// Tests where Chrome 158 itself fails WPT:
	"mathml/presentation-markup/mrow/no-spacing.html":                                "Chrome fails WPT (<mfrac> inside <mtd>: got 47, expected >= 200); nthtml gets 247 matching WPT assertion",
	"mathml/presentation-markup/operators/stretchy-largeop-with-default-font-1.html": "Chrome fails WPT largeop fence stretching assertion on default font",
	"mathml/presentation-markup/operators/stretchy-largeop-with-default-font-2.html": "Chrome fails WPT display-mode largeop width assertion on U+2A00 ('⨀' width 13 vs >13); nthtml gets 16",
	"mathml/presentation-markup/scripts/subsup-2.html":                               "Chrome fails WPT empty <mmultiscripts> height assertion and uses Ahem OS/2 script metrics",
	"mathml/presentation-markup/scripts/subsup-3.html":                               "Chrome fails WPT empty <mmultiscripts> height assertion (45px vs expected 30px; nthtml gets 30px)",
	"mathml/presentation-markup/mrow/mrow-painting-order.html":                       "Chrome also fails reftest; z-order glyph ink overlap edge case",
	"mathml/presentation-markup/operators/mo-lspace-rspace.html":                     "Chrome also fails reftest; WPT ref uses <msqrt><mo>*</mo></msqrt> which suppresses mrow spacing",
	"mathml/presentation-markup/operators/mo-lspace-rspace-2.html":                   "Chrome also fails reftest; WPT ref uses <msqrt><mo>*</mo></msqrt> which suppresses mrow spacing",
	"mathml/presentation-markup/scripts/stretchy-mover-2a.html":                      "Chrome also fails reftest; horizontal stretchy glyph assembly connector antialiasing",
	"mathml/presentation-markup/scripts/stretchy-mover-3.html":                       "Chrome also fails reftest; horizontal stretchy glyph assembly connector antialiasing",
	"mathml/presentation-markup/scripts/stretchy-munderover-1e.html":                 "Chrome also fails reftest; horizontal stretchy glyph assembly connector antialiasing",
	"mathml/presentation-markup/scripts/stretchy-munderover-2g.html":                 "Chrome also fails reftest; horizontal stretchy glyph assembly connector antialiasing",
	"mathml/relations/css-styling/first-line-first-letter-pseudo-elements-002.html":  "Chrome also fails reftest; ::first-line/::first-letter pseudo-element on non-MathML display:math",
	"mathml/relations/css-styling/mozilla-393760-2.xml":                              "Chrome also fails reftest; legacy XHTML mtable percentage width",
	"mathml/relations/css-styling/table-width-3.html":                                "Chrome also fails reftest; mtable percentage width border alignment",
	"mathml/relations/text-and-math/use-typo-metrics-1.html":                         "Chrome on macOS also fails reftest; OS/2 USE_TYPO_METRICS inline line-box height",

	// SVG foreignObject / non-math HTML CSS / client-side JS / non-MATH Ahem heuristics:
	"mathml/relations/html5-tree/integration-point-1.html":                                 "MathML inside SVG <foreignObject> requires recursive HTML/MathML foreignObject callback in ntsvg",
	"mathml/relations/html5-tree/integration-point-4.html":                                 "MathML inside SVG <foreignObject> requires recursive HTML/MathML foreignObject callback in ntsvg",
	"mathml/relations/html5-tree/required-extensions-2.html":                               "SVG <switch requiredExtensions> with MathML <foreignObject> not supported by ntsvg",
	"mathml/relations/html5-tree/integration-point-2.html":                                 "Non-math HTML inline-block in reference layer lacks baseline alignment alongside <q> quotes",
	"mathml/relations/html5-tree/integration-point-3.html":                                 "Non-math HTML inline-block in reference layer lacks baseline alignment alongside <q> quotes",
	"mathml/relations/html5-tree/attribute-overflow.html":                                  "HTML table colspan=2147483648 clamp difference outside <math>",
	"mathml/relations/text-and-math/non-mathml-children-in-annotation.tentative.html":      "Tentative HTML parser proposal for non-MathML tags inside <annotation>",
	"mathml/presentation-markup/tokens/dynamic-mi-mozilla-409125.xhtml":                    "XHTML test mutates <mi> text content via onload JavaScript",
	"mathml/presentation-markup/tokens/tokens-rendering-from-in-flow.html":                 "Client-side JS onload DOM mutation inside token element",
	"mathml/relations/css-styling/first-line-first-letter-pseudo-elements-004.html":        "::first-line/::first-letter pseudo-elements inside HTML child of MathML",
	"mathml/relations/css-styling/floats/floating-inside-mathml-with-block-display.html":   "CSS float clearance inside display:block override on MathML element",
	"mathml/relations/css-styling/lengths-1.html":                                          "All 17 MathML length units match; reference HTML <span> uses non-math CSS ex/ch/cap units",
	"mathml/relations/css-styling/width-height-002.html":                                   "MathML LTR and RTL placement match; reference HTML <div dir=rtl> lacks non-math inline RTL alignment",
	"mathml/relations/css-styling/width-height-003.html":                                   "MathML LTR and RTL placement match; reference HTML <div dir=rtl> lacks non-math inline RTL alignment",
	"mathml/relations/css-styling/displaystyle-3.html":                                     "Non-MATH Ahem font OS/2 script shift heuristic on <msub> height (movablelimits matches)",
	"mathml/presentation-markup/operators/embellished-operator-002.html":                   "Non-MATH Ahem font OS/2 script shift heuristic on <msub> height (embellished spacing matches)",
	"mathml/presentation-markup/operators/embellished-operator-003.html":                   "Non-MATH Ahem font OS/2 script shift heuristic on <msub> height (embellished spacing matches)",
	"mathml/presentation-markup/operators/mo-lspace-rspace-with-positive-scriptlevel.html": "Markup omits <body> start tag so HTML body 8px margin is not inferred; inner MathML spacing matches",
	"mathml/presentation-markup/operators/operator-dictionary-combining-default.html":      "Multi-codepoint combining sequence glyph shaping without HarfBuzz ccmp/GPOS mark positioning",
	"mathml/presentation-markup/operators/operator-dictionary-combining.html":              "Combining character U+0338/U+20D2 overlay shaping without HarfBuzz ccmp/GPOS mark positioning",
	"mathml/presentation-markup/operators/stretchy-largeop-with-default-font-3.html":       "macOS CoreText resolves U+2AFC to system supplemental font (width 13px) vs embedded STIX Two Math (16px)",
	"mathml/presentation-markup/scripts/munderover-align-accent-false.html":                "MathML <munderover> alignment matches; WPT reference HTML <table> has <th colspan=6> in a 4-column table",
	"mathml/presentation-markup/scripts/munderover-align-accent-true.html":                 "MathML <munderover> alignment matches; WPT reference HTML <table> has <th colspan=6> in a 4-column table",
	"mathml/presentation-markup/scripts/subsup-1.html":                                     "Non-MATH Ahem font OS/2 ySubscriptYOffset/ySuperscriptYOffset heuristic vs §5.1 fallback",
	"mathml/presentation-markup/scripts/subsup-6-rtl.html":                                 "Non-MATH Ahem font OS/2 script shift heuristic in RTL vs §5.1 fallback",
	"mathml/presentation-markup/scripts/subsup-6.html":                                     "Non-MATH Ahem font OS/2 script shift heuristic vs §5.1 fallback",
	"mathml/presentation-markup/spaces/space-like-003.html":                                "Non-MATH Ahem font fallback radical height on <mroot> (widths/spaces match 168==168)",
}

func BuildMathMLExpectations(report MathMLReport) MathMLExpectations {
	exp := MathMLExpectations{
		Revision: report.Revision,
		Browser:  report.Browser,
		Summary:  report.Counts,
		ByMode:   report.ByMode,
		Cases:    make(map[string]MathMLExpectation, len(report.Results)),
	}
	keys := make([]MathMLCaseResult, len(report.Results))
	copy(keys, report.Results)
	sort.Slice(keys, func(i, j int) bool { return keys[i].Path < keys[j].Path })
	for _, r := range keys {
		reason := r.Reason
		if r.Status == "FAIL" {
			if note, ok := mathmlFailureNotes[r.Path]; ok {
				reason = note + " (" + r.Reason + ")"
			}
		}
		exp.Cases[r.Path] = MathMLExpectation{
			Mode:         r.Mode,
			Expected:     r.Status,
			Reason:       reason,
			ChromeStatus: r.ChromeStatus,
			ChromeNote:   r.ChromeNote,
		}
	}
	return exp
}
