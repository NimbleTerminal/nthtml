package document

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"

	mermaid "github.com/zkrebbekx/go-mermaid"
	"nimbleterminal.dev/ntsvg"
)

const maxSVGBytes = 256 << 10

// WarningKind classifies a non-fatal rendering diagnostic recorded on Result.
type WarningKind string

const (
	// WarningSVGSkippedElement indicates an unsupported inline SVG element was
	// stripped while the remaining SVG rendered normally.
	WarningSVGSkippedElement WarningKind = "svg-skipped-element"
	// WarningDiagramFallback indicates an inline SVG or Mermaid diagram could
	// not be rasterized and fell back to its accessible label or source text.
	WarningDiagramFallback WarningKind = "diagram-fallback"
)

// Warning is a structured rendering diagnostic paired 1:1 with Result.Warnings.
// Target names the skipped SVG tag (for WarningSVGSkippedElement) or diagram
// kind ("svg" or "mermaid" for WarningDiagramFallback), and Message equals the
// corresponding entry in Result.Warnings.
type Warning struct {
	Kind    WarningKind
	Target  string
	Message string
}

// DiagramRenderer renders a bounded diagram into an aspect-preserving image.
// kind is "svg" or "mermaid". Implementations must respect context and bounds,
// perform no implicit network access, and be safe for concurrent Render calls.
type DiagramRenderer interface {
	RenderDiagram(ctx context.Context, kind, source string, maxWidth, maxHeight int) (image.Image, error)
}

// DefaultDiagramRenderer uses go-mermaid for source-to-SVG and ntsvg for pixels.
// It uses no browser, JavaScript runtime, filesystem, or network resources.
type DefaultDiagramRenderer struct {
	// Images optionally permits SVG image elements referencing these decoded images.
	// Keys match href (including xlink:href) or legacy src exactly. No I/O occurs.
	Images map[string]image.Image
}

func (r DefaultDiagramRenderer) RenderDiagram(ctx context.Context, kind, source string, w, h int) (image.Image, error) {
	return r.renderDiagram(ctx, kind, source, w, h, nil, nil)
}

func (r DefaultDiagramRenderer) renderDiagram(ctx context.Context, kind, source string, w, h int, warnings *[]string, items *[]Warning) (img image.Image, err error) {
	defer func() {
		if v := recover(); v != nil {
			img = nil
			err = fmt.Errorf("diagram renderer: %v", v)
		}
	}()
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if w < 1 || h < 1 || w > 4096 || h > 2048 || w > (1<<20)/h {
		return nil, limitError("diagram pixels")
	}
	if kind == "mermaid" {
		if len(source) > 4096 || strings.Count(source, "\n") > 64 || len(strings.Fields(source)) > 512 || len(mermaidWords.FindAllString(source, 257)) > 256 {
			return nil, limitError("Mermaid source")
		}
		trimmed := strings.TrimSpace(source)
		allowed := false
		for _, prefix := range []string{"flowchart ", "graph ", "sequenceDiagram", "stateDiagram-v2", "classDiagram", "pie"} {
			if strings.HasPrefix(trimmed, prefix) {
				allowed = true
			}
		}
		if !allowed || strings.Contains(source, "%%{") {
			return nil, fmt.Errorf("unsupported Mermaid diagram or directive")
		}
		data, e := mermaid.Render(source)
		if e != nil {
			return nil, e
		}
		source = string(data)
	} else if kind != "svg" {
		return nil, fmt.Errorf("unknown diagram kind")
	}
	var skipped []string
	if source, skipped, err = rewriteSVGWithImages(ctx, source, r.Images); err != nil {
		return nil, err
	}
	if warnings != nil {
		for _, name := range skipped {
			msg := "svg: skipped unsupported element " + name
			*warnings = append(*warnings, msg)
			if items != nil {
				*items = append(*items, Warning{Kind: WarningSVGSkippedElement, Target: name, Message: msg})
			}
		}
	}
	factory := ntsvg.DefaultRendererFactoryWithImages(ntsvg.Limits{MaxRenderPixels: 1 << 20, MaxRenderEdge: 4096}, r.Images)
	renderer, e := factory("embedded", []byte(source))
	if renderer != nil {
		defer renderer.Close()
	}
	if e != nil {
		return nil, e
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	img, err = renderer.Render(w, h)
	if err == nil {
		err = ctx.Err()
	}
	return
}

// maxDiagrams bounds full-size diagrams per render; maxIconSVGs bounds
// icon-sized inline SVGs, which cost at most iconSVGEdge² pixels each.
const (
	maxDiagrams = 32
	maxIconSVGs = 1024
	iconSVGEdge = 48
)

// isIconSVG reports an inline SVG that declares a size of at most iconSVGEdge
// pixels on both sides: a glyph-sized icon, not a diagram. A viewBox alone
// declares no size, so such an SVG stays a diagram however small its units.
func isIconSVG(kind, source string) bool {
	if kind != "svg" {
		return false
	}
	w, h := svgDeclaredSize(source)
	return w > 0 && h > 0 && w <= iconSVGEdge && h <= iconSVGEdge
}

// isMermaidSource reports an element whose descendant text diagramSource
// reads as Mermaid source: pre.mermaid, div.mermaid and pre holding
// code.language-mermaid. ParseWith refuses a MathFragment placeholder inside
// one, so the two cannot disagree on what counts.
func isMermaidSource(n *node) bool {
	if n.tag == "pre" || n.tag == "div" {
		for _, class := range strings.Fields(n.attrs["class"]) {
			if class == "mermaid" {
				return true
			}
		}
	}
	if n.tag == "pre" {
		for _, c := range n.children {
			if c.tag == "code" {
				for _, class := range strings.Fields(c.attrs["class"]) {
					if class == "language-mermaid" {
						return true
					}
				}
			}
		}
	}
	return false
}

func diagramSource(n *node) (kind, source string) {
	if n.svg != "" {
		return "svg", n.svg
	}
	if !isMermaidSource(n) {
		return "", ""
	}
	var b strings.Builder
	var visit func(*node)
	visit = func(n *node) {
		if n.fragmentHost {
			return // fragment text is never host text
		}
		b.WriteString(n.text)
		for _, c := range n.children {
			visit(c)
		}
	}
	visit(n)
	return "mermaid", b.String()
}
func diagramLabel(n *node) string {
	if label := n.attrs["aria-label"]; label != "" {
		return cleanText(label)
	}
	if n.svg != "" {
		dec := xml.NewDecoder(strings.NewReader(n.svg))
		for {
			tok, err := dec.Token()
			if err != nil {
				break
			}
			if start, ok := tok.(xml.StartElement); ok && (start.Name.Local == "title" || start.Name.Local == "desc") {
				var label string
				if dec.DecodeElement(&label, &start) == nil && strings.TrimSpace(label) != "" {
					return cleanText(label)
				}
			}
		}
	}
	return "diagram"
}
func (l *layout) diagram(n *node, kind, source string, x, y, w, height int, s style) int {
	// spacer keeps the SVG's own height without drawing: decorative icons and
	// icons past the icon cap, where a label could not fit the box anyway.
	spacer := func() int {
		_, h := svgIntrinsicDimensions(source)
		if height > 0 {
			h = height
		}
		return y + min(h, max(0, l.pageHeightLimit()-y))
	}
	fallback := func() int {
		if kind == "svg" && strings.EqualFold(strings.TrimSpace(n.attrs["aria-hidden"]), "true") {
			return spacer()
		}
		text := "[SVG: " + diagramLabel(n) + "]"
		if kind == "mermaid" {
			text = source
			s.pre = true
			s.mono = true
			s.family = "Go Mono"
		}
		return l.flow([]*node{{text: text}}, x, y, w, s, s)
	}
	if l.opts.DisableDiagrams {
		return fallback()
	}
	if s.hidden || l.activeHidden {
		// visibility:hidden (GitHub's closed mega-menu panels): keep the space,
		// skip the render and spend no budget on pixels nobody sees.
		return spacer()
	}
	if isIconSVG(kind, source) {
		// Icon-sized SVGs (GitHub pages carry well over a hundred 16 px
		// octicons) are cheap and bounded by their own count and the shared
		// pixel budget; past the cap they degrade to labels, never failing the
		// page. Only full-size diagrams spend the diagram count.
		l.iconCount++
		if l.iconCount > maxIconSVGs {
			return spacer()
		}
	} else {
		l.diagramCount++
		if l.diagramCount > maxDiagrams {
			l.err = limitError("diagram count")
			return y
		}
	}
	remaining := min(4<<20, l.d.limits.Pixels) - l.diagramPixels
	maxH := min(2048, l.pageHeightLimit()-y, (1<<20)/w, remaining/w)
	if height > 0 {
		maxH = min(maxH, height)
	}
	if maxH < 1 {
		l.err = limitError("diagram pixels")
		return y
	}
	if kind == "svg" {
		resolved, err := resolveSVGColors(l.ctx, source, s.fg, s.svgFill, s.svgStroke)
		if err != nil {
			if errors.Is(err, ErrLimit) || l.ctx.Err() != nil {
				l.err = err
				return y
			}
			l.addWarning(WarningDiagramFallback, "svg", "svg: invalid color source")
			return fallback()
		}
		source = resolved
	}
	renderer := l.opts.Diagrams
	var img image.Image
	var err error
	switch r := renderer.(type) {
	case nil:
		img, err = (DefaultDiagramRenderer{Images: l.opts.SVGImages}).renderDiagram(l.ctx, kind, source, w, maxH, &l.warnings, &l.warningItems)
	case DefaultDiagramRenderer:
		img, err = r.renderDiagram(l.ctx, kind, source, w, maxH, &l.warnings, &l.warningItems)
	case *DefaultDiagramRenderer:
		img, err = r.renderDiagram(l.ctx, kind, source, w, maxH, &l.warnings, &l.warningItems)
	default:
		img, err = renderer.RenderDiagram(l.ctx, kind, source, w, maxH)
	}
	if err != nil {
		if errors.Is(err, ErrLimit) || l.ctx.Err() != nil {
			l.err = err
			return y
		}
		message := cleanText(err.Error())
		if len(message) > 512 {
			message = message[:512]
		}
		l.addWarning(WarningDiagramFallback, kind, kind+": "+message)
		return fallback()
	}
	if img == nil || img.Bounds().Empty() {
		l.addWarning(WarningDiagramFallback, kind, kind+": empty image")
		return fallback()
	}
	b := img.Bounds()
	if b.Dx() > w || b.Dy() > maxH {
		l.err = limitError("diagram renderer dimensions")
		return y
	}
	l.diagramPixels += b.Dx() * b.Dy()
	l.add(Box{Tag: kind, Bounds: image.Rect(x, y, x+b.Dx(), y+b.Dy()), LinkID: s.linkID}, img)
	return y + b.Dy()
}

var mermaidWords = regexp.MustCompile(`[\p{L}\p{N}_]+`)
var svgLocalURL = regexp.MustCompile(`url\(#[a-zA-Z0-9_-]+\)`)
var svgNumber = regexp.MustCompile(`[-+]?(?:[0-9]*\.[0-9]+|[0-9]+\.?[0-9]*)(?:[eE][-+]?[0-9]+)?`)

// rewriteSVG checks the entire input before returning a source with unsupported
// subtrees removed. Copying original byte ranges preserves attributes verbatim.
func rewriteSVG(ctx context.Context, source string) (string, []string, error) {
	return rewriteSVGWithImages(ctx, source, nil)
}

func rewriteSVGWithImages(ctx context.Context, source string, images map[string]image.Image) (string, []string, error) {
	if len(source) > maxSVGBytes {
		return "", nil, limitError("SVG bytes")
	}
	dec := xml.NewDecoder(strings.NewReader(source))
	depth, elements, numbers := 0, 0, 0
	definitions := 0
	var out strings.Builder
	var skipped []string
	seen := make(map[string]bool)
	dropDepth, keepFrom := 0, 0
	for {
		if err := ctx.Err(); err != nil {
			return "", nil, err
		}
		start := int(dec.InputOffset())
		token, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", nil, err
		}
		switch t := token.(type) {
		case xml.ProcInst:
			// The XML declaration is dropped; any other processing
			// instruction (xml-stylesheet and the like) is refused.
			if t.Target != "xml" {
				return "", nil, fmt.Errorf("SVG directives are unsupported")
			}
			if dropDepth == 0 {
				out.WriteString(source[keepFrom:start])
				keepFrom = int(dec.InputOffset())
			}
		case xml.Directive:
			// A plain DOCTYPE is dropped; an internal subset could declare
			// entities, so it and every other directive are refused.
			d := strings.TrimSpace(string(t))
			if len(d) < 7 || !strings.EqualFold(d[:7], "DOCTYPE") || strings.Contains(d, "[") {
				return "", nil, fmt.Errorf("SVG directives are unsupported")
			}
			if dropDepth == 0 {
				out.WriteString(source[keepFrom:start])
				keepFrom = int(dec.InputOffset())
			}
		case xml.StartElement:
			depth++
			elements++
			if depth > 32 || elements > 2048 {
				return "", nil, limitError("SVG complexity")
			}
			if elements == 1 && t.Name.Local != "svg" {
				return "", nil, fmt.Errorf("SVG root required")
			}
			allowImage := t.Name.Local == "image" && images != nil && dropDepth == 0 && definitions == 0
			if allowImage {
				for _, a := range t.Attr {
					if strings.EqualFold(a.Name.Local, "href") || strings.EqualFold(a.Name.Local, "src") {
						img := images[a.Value]
						if img == nil {
							return "", nil, fmt.Errorf("SVG image reference is not allowlisted")
						}
						b := img.Bounds()
						if b.Dx() <= 0 || b.Dy() <= 0 || b.Dx() > 4096 || b.Dy() > 4096 || b.Dx() > (4<<20)/b.Dy() {
							return "", nil, limitError("SVG image dimensions")
						}
					}
				}
			}
			switch t.Name.Local {
			case "svg", "g", "path", "rect", "circle", "ellipse", "line", "polygon", "polyline", "text", "tspan", "defs", "marker", "linearGradient", "radialGradient", "stop", "title", "desc":
			default:
				if allowImage {
					break
				}
				if !seen[t.Name.Local] {
					seen[t.Name.Local] = true
					skipped = append(skipped, t.Name.Local)
				}
				if dropDepth == 0 {
					out.WriteString(source[keepFrom:start])
					dropDepth = depth
				}
			}
			if t.Name.Local == "defs" || t.Name.Local == "marker" {
				definitions++
			}
			for _, a := range t.Attr {
				key := strings.ToLower(a.Name.Local)
				v := strings.ToLower(a.Value)
				if strings.HasPrefix(key, "on") || (key == "href" && !allowImage) || strings.Contains(svgLocalURL.ReplaceAllString(v, ""), "url(") {
					return "", nil, fmt.Errorf("SVG external/active references are unsupported")
				}
				if definitions > 0 && (key == "marker" || key == "marker-start" || key == "marker-mid" || key == "marker-end" || strings.Contains(v, "url(")) {
					return "", nil, fmt.Errorf("SVG references inside definitions are unsupported")
				}
				properties := map[string]string{key: v}
				if key == "style" {
					properties = map[string]string{}
					parts := strings.Split(v, ";")
					if len(parts) > 128 {
						return "", nil, limitError("SVG style declarations")
					}
					for _, part := range parts {
						if k, value, ok := strings.Cut(part, ":"); ok {
							properties[strings.TrimSpace(k)] = strings.TrimSpace(value)
						}
					}
				}
				for property, value := range properties {
					switch property {
					case "d", "points", "viewbox", "x", "y", "x1", "y1", "x2", "y2", "cx", "cy", "r", "rx", "ry", "width", "height", "transform", "gradienttransform", "stroke-width", "stroke-dasharray", "stroke-dashoffset", "font-size", "dx", "dy", "markerwidth", "markerheight", "refx", "refy":
						if strings.Contains(value, "nan") || strings.Contains(value, "inf") {
							return "", nil, fmt.Errorf("non-finite SVG coordinate")
						}
						for _, number := range svgNumber.FindAllString(value, -1) {
							numbers++
							if numbers > 16384 {
								return "", nil, limitError("SVG coordinates")
							}
							f, e := strconv.ParseFloat(number, 64)
							if e != nil || math.IsNaN(f) || math.IsInf(f, 0) || math.Abs(f) > 32768 {
								return "", nil, limitError("SVG coordinate range")
							}
							if (property == "stroke-dasharray" || property == "stroke-width") && f != 0 && math.Abs(f) < 0.1 {
								return "", nil, fmt.Errorf("SVG stroke values below 0.1 are unsupported")
							}
						}
					}
				}
			}
		case xml.EndElement:
			if depth == dropDepth {
				keepFrom = int(dec.InputOffset())
				dropDepth = 0
			}
			depth--
			if t.Name.Local == "defs" || t.Name.Local == "marker" {
				definitions--
			}
		}
	}
	if depth != 0 || elements == 0 {
		return "", nil, fmt.Errorf("incomplete SVG")
	}
	out.WriteString(source[keepFrom:])
	return out.String(), skipped, nil
}
