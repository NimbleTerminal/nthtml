package document

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"strconv"
	"strings"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// ImageSource identifies an image URL referenced by a Document and whether it
// came from an <img src> attribute ("img") or a CSS background-image url(...)
// declaration ("background"), or SVG <image> ("svg-image").
type ImageSource struct {
	Src  string
	Kind string
}

// svgSizeAttrs reads the root element's absolute width/height attributes (0
// when absent or relative) and a positive viewBox size (0 when absent). ok is
// false when the source has no <svg> root.
func svgSizeAttrs(source string) (w, h int, vbW, vbH float64, ok bool) {
	dec := xml.NewDecoder(strings.NewReader(source))
	for {
		tok, err := dec.Token()
		if err != nil {
			return 0, 0, 0, 0, false
		}
		start, isStart := tok.(xml.StartElement)
		if !isStart {
			continue
		}
		if start.Name.Local != "svg" {
			return 0, 0, 0, 0, false
		}
		for _, a := range start.Attr {
			switch strings.ToLower(a.Name.Local) {
			case "width":
				if l, ok := parseLength(a.Value, false, false); ok && l.absolute() {
					w = l.computed(16, 16).resolve(0, 1024)
				}
			case "height":
				if l, ok := parseLength(a.Value, false, false); ok && l.absolute() {
					h = l.computed(16, 16).resolve(0, 1024)
				}
			case "viewbox":
				nums := svgNumber.FindAllString(a.Value, 5)
				if len(nums) == 4 {
					vw, err1 := strconv.ParseFloat(nums[2], 64)
					vh, err2 := strconv.ParseFloat(nums[3], 64)
					if err1 == nil && err2 == nil && vw > 0 && vh > 0 {
						vbW, vbH = vw, vh
					}
				}
			}
		}
		return w, h, vbW, vbH, true
	}
}

// svgDeclaredSize is the size an SVG declares for itself: both absolute
// dimensions, or one dimension with the other derived from the viewBox
// aspect. A viewBox alone declares no size (the box then fills its container)
// and yields 0, 0.
func svgDeclaredSize(source string) (int, int) {
	w, h, vbW, vbH, ok := svgSizeAttrs(source)
	switch {
	case !ok || (w <= 0 && h <= 0):
		return 0, 0
	case w > 0 && h <= 0 && vbW > 0:
		h = max(1, min(1024, int(math.Round(float64(w)*vbH/vbW))))
	case h > 0 && w <= 0 && vbW > 0:
		w = max(1, min(1024, int(math.Round(float64(h)*vbW/vbH))))
	}
	if w <= 0 || h <= 0 {
		return 0, 0
	}
	return w, h
}

func svgIntrinsicDimensions(source string) (int, int) {
	w, h, vbW, vbH, ok := svgSizeAttrs(source)
	if ok {
		if w <= 0 && h <= 0 {
			if vbW > 0 && vbH > 0 {
				w = max(1, min(1024, int(math.Round(vbW))))
				h = max(1, min(1024, int(math.Round(vbH))))
			}
		} else if w > 0 && h <= 0 && vbW > 0 && vbH > 0 {
			h = max(1, min(1024, int(math.Round(float64(w)*vbH/vbW))))
		} else if h > 0 && w <= 0 && vbW > 0 && vbH > 0 {
			w = max(1, min(1024, int(math.Round(float64(h)*vbW/vbH))))
		}
		if w <= 0 {
			w = 256
		}
		if h <= 0 {
			h = 256
		}
		if w*h > 1<<20 {
			scale := math.Sqrt(float64(1<<20) / float64(w*h))
			w = max(1, int(math.Floor(float64(w)*scale)))
			h = max(1, int(math.Floor(float64(h)*scale)))
		}
		return w, h
	}
	return 256, 256
}

func decodeSVGImage(ctx context.Context, data []byte) (image.Image, error) {
	if len(data) > maxSVGBytes {
		return nil, ErrLimit
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	source := strings.TrimSpace(string(data))
	if !strings.Contains(source, "<svg") {
		return nil, fmt.Errorf("not an SVG")
	}
	w, h := svgIntrinsicDimensions(source)
	return (DefaultDiagramRenderer{}).RenderDiagram(ctx, "svg", source, w, h)
}

func decodeRasterBytes(data []byte) (image.Image, error) {
	cfg, _, e := image.DecodeConfig(bytes.NewReader(data))
	if e != nil {
		return nil, e
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 4096 || cfg.Height > 4096 || cfg.Width > (4<<20)/cfg.Height {
		return nil, ErrLimit
	}
	img, _, e := image.Decode(bytes.NewReader(data))
	return img, e
}

func readBoundedImageBytes(r io.Reader, maxBytes int64) ([]byte, error) {
	if r == nil {
		return nil, fmt.Errorf("nthtml: nil image reader")
	}
	if maxBytes <= 0 || maxBytes > MaxEncodedImageBytes {
		return nil, ErrLimit
	}
	data, e := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if e != nil {
		return nil, e
	}
	if int64(len(data)) > maxBytes {
		return nil, ErrLimit
	}
	return data, nil
}

// MaxEncodedImageBytes is the hard ceiling accepted by DecodeImageWithLimit and
// DecodeRasterImageWithLimit (64 MiB), guarding 32-bit WASM allocations while
// allowing host-configured encoded image caps above DecodeImage's 1 MiB default.
const MaxEncodedImageBytes = 64 << 20

// DecodeImage bounds encoded bytes (1 MiB) and decoded dimensions before
// allocation. Use its result in Options.Images or Options.BackgroundImages to
// explicitly permit a local resource (PNG, JPEG, GIF, WebP, or bounded SVG).
func DecodeImage(r io.Reader) (image.Image, error) {
	return DecodeImageWithLimit(r, 1<<20)
}

// DecodeRasterImageWithLimit decodes a raster image (PNG, JPEG, GIF, or WebP)
// from r without falling back to SVG rasterization, enforcing maxBytes
// (1..MaxEncodedImageBytes) on the encoded stream and the standard 4096x4096 /
// 4-megapixel decoded dimension caps before allocation.
func DecodeRasterImageWithLimit(r io.Reader, maxBytes int64) (image.Image, error) {
	data, err := readBoundedImageBytes(r, maxBytes)
	if err != nil {
		return nil, err
	}
	return decodeRasterBytes(data)
}

// DecodeSVGImage decodes and rasterizes a bounded standalone SVG image (up to
// 256 KiB) under ctx, honouring ctx cancellation and deadlines without network
// or external resource access.
func DecodeSVGImage(ctx context.Context, r io.Reader) (image.Image, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	data, err := readBoundedImageBytes(r, maxSVGBytes)
	if err != nil {
		return nil, err
	}
	return decodeSVGImage(ctx, data)
}

// DecodeImageWithLimit decodes a PNG, JPEG, GIF, WebP, or bounded SVG image
// from r, enforcing maxBytes (1..MaxEncodedImageBytes) on the encoded stream
// and the standard 4096x4096 / 4-megapixel decoded dimension caps before
// allocation. Callers that distinguish raster Content-Types from image/svg+xml
// should prefer DecodeRasterImageWithLimit and DecodeSVGImage.
func DecodeImageWithLimit(r io.Reader, maxBytes int64) (image.Image, error) {
	data, err := readBoundedImageBytes(r, maxBytes)
	if err != nil {
		return nil, err
	}
	img, err := decodeRasterBytes(data)
	if err == nil {
		return img, nil
	}
	if svgImg, svgErr := decodeSVGImage(context.Background(), data); svgErr == nil {
		return svgImg, nil
	}
	return nil, err
}

// DecodeDataURL decodes base64 PNG/JPEG/GIF/SVG data URLs for an explicit Images entry.
func DecodeDataURL(src string) (image.Image, error) {
	if len(src) > 2<<20 {
		return nil, ErrLimit
	}
	header, payload, ok := strings.Cut(src, ",")
	if !ok || !strings.HasPrefix(header, "data:image/") || !strings.HasSuffix(header, ";base64") {
		return nil, fmt.Errorf("nthtml: expected base64 image data URL")
	}
	return DecodeImage(base64.NewDecoder(base64.StdEncoding, strings.NewReader(payload)))
}

// ImageSourceList lists distinct <img src> ("img") and CSS background-image
// url(...) ("background") and SVG image ("svg-image") sources in document order.
func (d *Document) ImageSourceList() []ImageSource {
	if d == nil || d.root == nil {
		return nil
	}
	var out []ImageSource
	seen := map[ImageSource]bool{}
	add := func(src, kind string) {
		if src == "" {
			return
		}
		item := ImageSource{Src: src, Kind: kind}
		if !seen[item] {
			seen[item] = true
			out = append(out, item)
		}
	}
	var visit func(*node)
	visit = func(n *node) {
		if n == nil {
			return
		}
		if n.tag == "img" {
			add(n.attrs["src"], "img")
		}
		if n.svg != "" {
			dec := xml.NewDecoder(strings.NewReader(n.svg))
			for {
				tok, err := dec.Token()
				if err != nil {
					break
				}
				if start, ok := tok.(xml.StartElement); ok && start.Name.Local == "image" {
					for _, a := range start.Attr {
						if a.Name.Local == "href" || a.Name.Local == "src" {
							add(a.Value, "svg-image")
						}
					}
				}
			}
		}
		if bg := n.decl["background-image"]; bg != "" {
			for _, u := range extractBackgroundURLs(bg) {
				add(u, "background")
			}
		}
		if rawStyle := n.attrs["style"]; rawStyle != "" {
			if bg := declarations(rawStyle)["background-image"]; bg != "" {
				for _, u := range extractBackgroundURLs(bg) {
					add(u, "background")
				}
			}
		}
		for _, c := range n.children {
			visit(c)
		}
	}
	visit(d.root)
	for _, r := range d.rules {
		if bg := r.decl["background-image"]; bg != "" {
			for _, u := range extractBackgroundURLs(bg) {
				add(u, "background")
			}
		}
	}
	return out
}

// BackgroundImageSources lists distinct CSS background-image url(...) values
// in document order.
func (d *Document) BackgroundImageSources() []string {
	var out []string
	seen := map[string]bool{}
	for _, item := range d.ImageSourceList() {
		if item.Kind == "background" && !seen[item.Src] {
			seen[item.Src] = true
			out = append(out, item.Src)
		}
	}
	return out
}

// ImageSources lists the distinct img src, SVG image, and CSS background-image url(...)
// values in document order, so a host can decode exactly the resources it
// chooses to allow before Render. Hidden images are included; the list never
// exceeds the parsed node and rule budgets.
func (d *Document) ImageSources() []string {
	var out []string
	seen := map[string]bool{}
	for _, item := range d.ImageSourceList() {
		if !seen[item.Src] {
			seen[item.Src] = true
			out = append(out, item.Src)
		}
	}
	return out
}

// imageSize places an image as a replaced element: a CSS width fills the
// box, else the width attribute, else the image's own size, never wider than
// the box. A CSS or attribute height is kept; a missing one follows the
// image's aspect ratio.
func imageSize(n *node, natural image.Point, cssWidth bool, box, cssHeight int) (int, int) {
	return imageSizeStyled(n, style{}, natural, cssWidth, box, cssHeight)
}

func imageSizeStyled(n *node, s style, natural image.Point, cssWidth bool, box, cssHeight int) (int, int) {
	attrW, attrH := pixelAttr(n.attrs["width"]), pixelAttr(n.attrs["height"])
	ratio := float64(natural.X) / float64(max(1, natural.Y))
	if s.aspectRatio > 0 {
		ratio = s.aspectRatio
	}
	w := box
	switch {
	case cssWidth:
	case attrW > 0:
		w = attrW
	case cssHeight > 0:
		w = int(math.Round(float64(cssHeight) * ratio))
	case attrH > 0:
		if s.aspectRatio > 0 {
			w = int(math.Round(float64(attrH) * ratio))
		} else {
			w = attrH * natural.X / natural.Y
		}
	default:
		w = natural.X
	}
	w = max(1, min(w, box))
	h := cssHeight
	if h <= 0 && s.aspectRatio > 0 && (cssWidth || attrH == 0) {
		h = int(math.Round(float64(w) / s.aspectRatio))
	}
	if h <= 0 {
		h = attrH
		if h > 0 && attrW > 0 && attrW != w {
			h = h * w / attrW // A capped width keeps the attributes' ratio.
		}
	}
	if h <= 0 {
		if s.aspectRatio > 0 {
			h = int(math.Round(float64(w) / s.aspectRatio))
		} else {
			h = w * natural.Y / natural.X
		}
	}
	return w, max(1, h)
}

func prepareImageSource(src image.Image, w, h int, s style) image.Image {
	if src == nil || s.hidden || w <= 0 || h <= 0 || w > 4096 || h > 4096 || w*h > 4<<20 {
		return nil
	}
	mode := s.objectFit
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 {
		return nil
	}
	out := src
	if mode == "scale-down" {
		if sw <= w && sh <= h {
			mode = "none"
		} else {
			mode = "contain"
		}
	}
	switch mode {
	case "contain":
		scale := min(float64(w)/float64(sw), float64(h)/float64(sh))
		dw := max(1, min(w, int(math.Round(float64(sw)*scale))))
		dh := max(1, min(h, int(math.Round(float64(sh)*scale))))
		if dw != w || dh != h {
			dst := image.NewRGBA(image.Rect(0, 0, w, h))
			ox, oy := (w-dw)/2, (h-dh)/2
			xdraw.ApproxBiLinear.Scale(dst, image.Rect(ox, oy, ox+dw, oy+dh), src, b, draw.Over, nil)
			out = dst
		}
	case "cover":
		scale := max(float64(w)/float64(sw), float64(h)/float64(sh))
		cw := max(1, min(sw, int(math.Round(float64(w)/scale))))
		ch := max(1, min(sh, int(math.Round(float64(h)/scale))))
		if cw != sw || ch != sh {
			dst := image.NewRGBA(image.Rect(0, 0, w, h))
			ox := b.Min.X + (sw-cw)/2
			oy := b.Min.Y + (sh-ch)/2
			xdraw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, image.Rect(ox, oy, ox+cw, oy+ch), draw.Over, nil)
			out = dst
		}
	case "none":
		if sw != w || sh != h {
			dst := image.NewRGBA(image.Rect(0, 0, w, h))
			ox, oy := (w-sw)/2, (h-sh)/2
			draw.Draw(dst, image.Rect(ox, oy, ox+sw, oy+sh), src, b.Min, draw.Over)
			out = dst
		}
	}
	eff := s.effectiveOpacity()
	if eff < 1 {
		ob := out.Bounds()
		if ob.Dx() > 0 && ob.Dy() > 0 && ob.Dx()*ob.Dy() <= 4<<20 {
			dst := image.NewRGBA(image.Rect(0, 0, ob.Dx(), ob.Dy()))
			for y := 0; y < ob.Dy(); y++ {
				for x := 0; x < ob.Dx(); x++ {
					r, g, bl, a := out.At(ob.Min.X+x, ob.Min.Y+y).RGBA()
					dst.SetRGBA(x, y, scaleColorAlpha(color.RGBA{uint8(r >> 8), uint8(g >> 8), uint8(bl >> 8), uint8(a >> 8)}, eff))
				}
			}
			out = dst
		}
	}
	return out
}

// pixelAttr reads a nonnegative integer width/height attribute, as in
// width="320" or width="320px"; anything else is absent.
func pixelAttr(v string) int {
	n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimSpace(v), "px"))
	if err != nil || n < 1 || n > 16384 {
		return 0
	}
	return n
}

func nonnegPixelAttr(v string) (int, bool) {
	v = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(v)), "px")
	if v == "" {
		return 0, false
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 || n > 16384 {
		return 0, false
	}
	return n, true
}

func missingImageSpacer(n *node, s style, availW, parentH, maxH int) (int, int, bool) {
	iw, okW := nonnegPixelAttr(n.attrs["width"])
	ih, okH := nonnegPixelAttr(n.attrs["height"])
	if s.width.definite(availW) {
		iw = s.width.resolve(availW, 16384)
		okW = true
	}
	if s.height.definite(parentH) {
		ih = s.height.resolve(parentH, maxH)
		okH = true
	}
	if s.aspectRatio > 0 {
		if okW && !okH {
			ih = int(math.Round(float64(iw) / s.aspectRatio))
			okH = true
		} else if okH && !okW {
			iw = int(math.Round(float64(ih) * s.aspectRatio))
			okW = true
		}
	}
	if !okW || !okH {
		return 0, 0, false
	}
	iw = min(iw, max(0, availW))
	ih = min(ih, max(0, maxH))
	return iw, ih, true
}

// altClipBox is the box a missing image's alt text is clipped to: the sized
// placeholder when both dimensions are known, otherwise a known width with
// one line of height. Unsized images keep the wrapping alt text flow.
func altClipBox(n *node, s style, availW, parentH, maxH int) (int, int, bool) {
	if iw, ih, ok := missingImageSpacer(n, s, availW, parentH, maxH); ok {
		return max(1, iw), max(1, ih), true
	}
	iw, ok := nonnegPixelAttr(n.attrs["width"])
	if s.width.definite(availW) {
		iw, ok = s.width.resolve(availW, 16384), true
	}
	if !ok {
		return 0, 0, false
	}
	return max(1, min(iw, max(0, availW))), max(1, s.line), true
}

func (l *layout) imgHasBox(n *node, s style) bool {
	if src := l.opts.Images[n.attrs["src"]]; src != nil && !src.Bounds().Empty() {
		return true
	}
	if cleanText(n.attrs["alt"]) != "" {
		return true
	}
	_, _, ok := missingImageSpacer(n, s, 4096, -1, l.d.limits.Height)
	return ok
}
