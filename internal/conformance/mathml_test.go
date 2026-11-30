package conformance

import (
	"bytes"
	"context"
	"io/fs"
	"path"
	"runtime"
	"strings"
	"testing"

	"nimbleterminal.dev/nthtml/document"
)

func TestMathMLSuite(t *testing.T) {
	s, err := LoadMathML()
	if err != nil {
		t.Fatal(err)
	}
	opts := MathMLRunOptions{}
	if runtime.GOOS == "js" {
		// Under Node/WASM run a representative cross-directory slice within test timeout.
		opts.FilterDir = "presentation-markup/fractions"
	}
	report, err := s.Run(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range report.Results {
		if r.Unexpected {
			t.Errorf("unexpected %s (want %s) [%s] %s: %s",
				r.Status, r.Expected, r.Mode, r.Path, r.Reason)
		}
	}
	if opts.FilterDir == "" && len(report.Results) != len(s.Manifest.Cases) {
		t.Fatalf("got %d results, want %d", len(report.Results), len(s.Manifest.Cases))
	}
}

func TestMathMLWPTFontsLoad(t *testing.T) {
	s, err := LoadMathML()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ensureFonts(); err != nil {
		t.Fatal(err)
	}
	woffCount := 0
	for name := range s.Manifest.Files {
		if strings.HasPrefix(name, "fonts/math/") && path.Ext(name) == ".woff" {
			woffCount++
			if len(s.webFonts["/"+name]) == 0 {
				t.Fatalf("missing webfont %s", name)
			}
		}
	}
	if woffCount < 80 {
		t.Fatalf("expected >=80 vendored WPT math WOFF fonts, got %d", woffCount)
	}
	// Smoke test rendering a document referencing a WPT math WOFF font via @font-face.
	docHTML := `<!doctype html><style>@font-face { font-family: TestMath; src: url("/fonts/math/mathvariant-regular.woff"); } body { font-family: TestMath; font-size: 20px; }</style><p>A</p>`
	d, err := document.Parse(context.Background(), bytes.NewReader([]byte(docHTML)), document.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	res, err := d.Render(context.Background(), document.Options{
		Width:          200,
		ViewportHeight: 100,
		WebFonts:       s.webFonts,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Image.Bounds().Empty() {
		t.Fatal("empty rendered image")
	}
}

func TestMathMLManifestIntegrity(t *testing.T) {
	s, err := LoadMathML()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range s.Manifest.Cases {
		if _, err := fs.Stat(s.Files, c.Path); err != nil {
			t.Fatalf("missing test file %s: %v", c.Path, err)
		}
		for _, ref := range c.References {
			if ref.Path == "about:blank" {
				continue
			}
			if _, err := fs.Stat(s.Files, ref.Path); err != nil {
				t.Fatalf("missing reference %s for %s: %v", ref.Path, c.Path, err)
			}
		}
	}
}
