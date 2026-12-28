package document

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"math"
	"os"
	"strconv"
	"strings"
	"testing"
)

// sizingTable is testdata/replaced/sizing.json: boxes that a browser gave
// elements with content of a known or an unknown size. The browser's own
// numbers are fractions.
type sizingTable struct {
	Browser       string
	Width, Height int
	Cases         []struct {
		Name, Kind, CSS, HTML string
		Boxes                 map[string][4]float64 // by natural size, or "unknown"
		// Limited are the boxes that differ under this rule of nthtml's own,
		// written as CSS for the browser: an element without a width of its own
		// is no wider than its container.
		Limited map[string][4]float64
	}
}

const replacedPage = `<style>body{margin:0;font:16px/22px sans-serif}`

func readJSON(t testing.TB, name string, into any) {
	t.Helper()
	data, err := os.ReadFile(name)
	if err == nil {
		err = json.Unmarshal(data, into)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func renderReplaced(t testing.TB, html string, o Options) *Result {
	t.Helper()
	d, err := Parse(context.Background(), strings.NewReader(html), Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if o.Width == 0 {
		o.Width = 400
	}
	r, err := d.Render(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func onlyReplaced(t testing.TB, r *Result) ReplacedBox {
	t.Helper()
	if len(r.Replaced) != 1 {
		t.Fatalf("%d boxes: %+v", len(r.Replaced), r.Replaced)
	}
	return r.Replaced[0]
}

func TestReplacedSizesAsInChromium(t *testing.T) {
	var table sizingTable
	readJSON(t, "testdata/replaced/sizing.json", &table)
	// nthtml has its own list indent, and puts an empty box at the top of its
	// line instead of on the baseline.
	elsewhere := map[string]bool{"list item": true, "zero width": true, "zero height": true}
	for _, c := range table.Cases {
		for natural, want := range c.Boxes {
			// The CSS would also shrink a column for what fits the page.
			if limited, ok := c.Limited[natural]; ok && (c.Name != "grid, two columns" || natural != "unknown") {
				want = limited
			}
			t.Run(c.Name+"/"+natural, func(t *testing.T) {
				var content ReplacedContent
				attrs := ""
				if w, h, ok := strings.Cut(natural, "x"); ok {
					if c.Kind == "canvas" {
						attrs = "width=" + w + " height=" + h // its attributes are its natural size
					} else {
						content.Size = image.Pt(pixelAttr(w), pixelAttr(h))
					}
				}
				r := renderReplaced(t, replacedPage+c.CSS+`</style>`+strings.Replace(c.HTML, "@@", attrs, 1), Options{
					Width: table.Width, ViewportHeight: table.Height, NoImage: true, Replaced: map[string]ReplacedContent{"v": content},
				})
				got := onlyReplaced(t, r).Bounds
				for i, v := range []int{got.Min.X, got.Min.Y, got.Dx(), got.Dy()} {
					if math.Abs(float64(v)-want[i]) > 1 && (i > 1 || !elsewhere[c.Name]) {
						t.Fatalf("%d×%d at %v, in %s %v", got.Dx(), got.Dy(), got.Min, table.Browser, want)
					}
				}
			})
		}
	}
}

func TestReplacedPictureAsInChromium(t *testing.T) {
	var cases []struct {
		Box, Natural [2]int
		Fit          string
		Seen, Middle [4]float64 // what shows of the picture, and its middle fifth
	}
	readJSON(t, "testdata/replaced/fit.json", &cases)
	for _, c := range cases {
		for _, tag := range []string{"video", "canvas", "object"} {
			r := renderReplaced(t, `<style>body{margin:0}</style><`+tag+` id=v style="display:block;width:`+strconv.Itoa(c.Box[0])+`px;height:`+strconv.Itoa(c.Box[1])+`px;object-fit:`+c.Fit+`"></`+tag+`>`,
				Options{NoImage: true, Replaced: map[string]ReplacedContent{"v": {Size: image.Pt(c.Natural[0], c.Natural[1])}}})
			b := onlyReplaced(t, r)
			near := func(what string, got image.Rectangle, want [4]float64) {
				for i, v := range []int{got.Min.X, got.Min.Y, got.Max.X, got.Max.Y} {
					if math.Abs(float64(v)-want[i]) > 1 {
						t.Errorf("%s %v in %v, %s: %s %v, want %v (picture %v)", tag, c.Natural, c.Box, c.Fit, what, got, want, b.Picture)
						return
					}
				}
			}
			near("seen", b.Picture.Intersect(b.Content), c.Seen)
			p := b.Picture
			middle := image.Rect(p.Min.X+p.Dx()*2/5, p.Min.Y+p.Dy()*2/5, p.Min.X+p.Dx()*3/5, p.Min.Y+p.Dy()*3/5)
			near("middle", middle.Intersect(b.Content), c.Middle)
		}
	}
}

// What the browser's own style sheet says: a video keeps its shape, the others
// fill their box.
func TestReplacedDefaultFit(t *testing.T) {
	for tag, want := range map[string]image.Rectangle{
		"video": image.Rect(50, 0, 150, 100), "canvas": image.Rect(0, 0, 200, 100), "object": image.Rect(0, 0, 200, 100), "embed": image.Rect(0, 0, 200, 100), "iframe": image.Rect(0, 0, 200, 100),
	} {
		html := `<style>body{margin:0}</style><` + tag + ` id=v style="border:0;width:200px;height:100px">`
		b := onlyReplaced(t, renderReplaced(t, html, Options{NoImage: true, Replaced: map[string]ReplacedContent{"v": {Size: image.Pt(40, 40)}}}))
		if b.Picture != want {
			t.Errorf("%s: %v, want %v", tag, b.Picture, want)
		}
		b = onlyReplaced(t, renderReplaced(t, html, Options{NoImage: true, Replaced: map[string]ReplacedContent{"v": {}}}))
		if b.Picture != b.Content || b.Content.Empty() {
			t.Errorf("%s of unknown size: picture %v, content %v", tag, b.Picture, b.Content)
		}
	}
}

// A width that the page itself gives is kept, also one that does not fit.
func TestReplacedKeepsItsOwnWidth(t *testing.T) {
	for _, c := range []struct {
		attrs string
		want  image.Point
	}{
		{`style="width:500px"`, image.Pt(500, 250)}, {`width=500`, image.Pt(500, 250)}, {`style="width:200%"`, image.Pt(800, 400)},
		{`style="min-width:500px"`, image.Pt(500, 250)}, {`style="max-width:900px"`, image.Pt(400, 200)}, {``, image.Pt(400, 200)},
	} {
		r := renderReplaced(t, `<style>body{margin:0}</style><video id=v `+c.attrs+`></video>`, Options{NoImage: true, Replaced: map[string]ReplacedContent{"v": {Size: image.Pt(1000, 500)}}})
		if got := onlyReplaced(t, r).Bounds.Size(); got != c.want {
			t.Errorf("%s: %v, want %v", c.attrs, got, c.want)
		}
	}
}

func TestReplacedRectangles(t *testing.T) {
	const v = `<video id=v style="display:block;border:5px solid #000;padding:10px 20px;width:100px;height:60px"></video>`
	at := image.Rect(0, 0, 150, 90)
	for _, c := range []struct {
		name, html string
		bounds     image.Rectangle
		clip       image.Rectangle // empty when nothing shows
	}{
		{"plain", v, at, at},
		{"moved", `<div style="height:30px"></div><div style="margin-left:40px">` + v, at.Add(image.Pt(40, 30)), at.Add(image.Pt(40, 30))},
		{"clipped", `<div style="overflow:hidden;width:200px;height:50px">` + v, at, image.Rect(0, 0, 150, 50)},
		{"clipped twice", `<div style="overflow:hidden;width:80px"><div style="overflow:hidden;width:200px;height:50px">` + v, at, image.Rect(0, 0, 80, 50)},
		{"cut away", `<div style="overflow:hidden;height:20px"><div style="height:40px"></div>` + v, at.Add(image.Pt(0, 40)), image.Rectangle{}},
		{"off the page", `<div style="position:absolute;left:-60px">` + v, at.Sub(image.Pt(60, 0)), image.Rect(0, 0, 90, 90)},
		{"visibility", `<div style="visibility:hidden">` + v, at, image.Rectangle{}},
		{"opacity", `<div style="opacity:0">` + v, at, image.Rectangle{}},
		{"relative", `<div style="position:relative;left:10px;top:4px">` + v, at.Add(image.Pt(10, 4)), at.Add(image.Pt(10, 4))},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := renderReplaced(t, `<style>body{margin:0}</style>`+c.html, Options{NoImage: true, Replaced: map[string]ReplacedContent{"v": {Size: image.Pt(40, 40)}}})
			b := onlyReplaced(t, r)
			content := image.Rect(25, 15, 125, 75).Add(c.bounds.Min)
			picture := image.Rect(45, 15, 105, 75).Add(c.bounds.Min)
			if b.ID != "v" || b.Bounds != c.bounds || b.Content != content || b.Picture != picture {
				t.Errorf("%+v, want bounds %v content %v picture %v", b, c.bounds, content, picture)
			}
			if b.Clip != c.clip && !(b.Clip.Empty() && c.clip.Empty()) {
				t.Errorf("clip %v, want %v", b.Clip, c.clip)
			}
			for _, box := range r.Boxes {
				if box.Anchor == "v" && box.Tag == "video" && box.Bounds != b.Bounds {
					t.Errorf("Boxes has it at %v", box.Bounds)
				}
			}
		})
	}
	for name, html := range map[string]string{
		"display none":        `<video id=v style="display:none"></video>`,
		"in a closed details": `<details><video id=v></video></details>`,
		"in another's place":  `<object id=o><video id=v></video></object>`,
		"not in the page":     `<p>x`,
		"not replaced":        `<div id=v>x</div>`,
		"an image":            `<img id=v width=10 height=10>`,
	} {
		r := renderReplaced(t, html, Options{NoImage: true, Replaced: map[string]ReplacedContent{"v": {}, "o": {}}})
		for _, b := range r.Replaced {
			if b.ID == "v" {
				t.Errorf("%s: %+v", name, b)
			}
		}
	}
}

// Without an entry nothing changes, whatever other elements have.
func TestReplacedWithoutAnEntry(t *testing.T) {
	const page = `<body>a<video width=60 height=40>no</video><video>fallback <b>text</b></video><canvas width=30 height=20></canvas><iframe></iframe><object>other</object><embed width=9 height=9><audio controls></audio><img alt="x">`
	plain := renderReplaced(t, page, Options{})
	other := renderReplaced(t, page+`<p style="height:0;margin:0;overflow:hidden"><video id=v>`, Options{Replaced: map[string]ReplacedContent{"v": {Size: image.Pt(8, 8)}, "": {}, "nobody": {}}})
	if len(plain.Replaced) != 0 || len(other.Boxes) <= len(plain.Boxes) {
		t.Fatalf("%d %d", len(plain.Replaced), len(other.Boxes))
	}
	for i, b := range plain.Boxes {
		if o := other.Boxes[i]; b.Tag != "document" && b.Tag != "body" && (o.Bounds != b.Bounds || o.Tag != b.Tag || o.Text != b.Text || o.Color != b.Color) {
			t.Fatalf("box %d: %+v, was %+v", i, o, b)
		}
	}
}

// An entry is for the first element with its ID, and never for a fragment's.
func TestReplacedIDs(t *testing.T) {
	entry := map[string]ReplacedContent{"v": {Size: image.Pt(40, 40)}}
	r := renderReplaced(t, `<style>body{margin:0}video{display:block}</style><video id=v></video><video id=v width=7 height=9></video>`, Options{NoImage: true, Replaced: entry})
	if b := onlyReplaced(t, r); b.Bounds != image.Rect(0, 0, 40, 40) {
		t.Errorf("%+v", b)
	}
	if r = renderReplaced(t, `<div id=v><video id=v width=7 height=9></video></div>`, Options{NoImage: true, Replaced: entry}); len(r.Replaced) != 0 {
		t.Errorf("the entry of a <div> went to %+v", r.Replaced)
	}
	d, err := ParseWith(context.Background(), strings.NewReader(`<nthtml-fragment name="f"></nthtml-fragment>`), ParseOptions{Fragments: map[string]MathFragment{"f": {IDPrefix: "f-", MathML: `<math id="v"><mi id="w">x</mi></math>`}}})
	if err != nil {
		t.Fatal(err)
	}
	entries := map[string]ReplacedContent{}
	plain, err := d.Render(context.Background(), Options{NoImage: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range plain.Boxes {
		entries[b.Anchor], entries[b.SourceID] = ReplacedContent{}, ReplacedContent{}
	}
	got, err := d.Render(context.Background(), Options{NoImage: true, Replaced: entries})
	if err != nil || len(got.Replaced) != 0 || len(got.Boxes) != len(plain.Boxes) {
		t.Errorf("%v %+v", err, got)
	}
}

func TestReplacedStill(t *testing.T) {
	red, blue, white := color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}, color.RGBA{255, 255, 255, 255}
	still := image.NewRGBA(image.Rect(10, 10, 50, 50)) // its origin need not be zero
	for i := range still.Pix {
		still.Pix[i] = []uint8{255, 0, 0, 255}[i%4]
	}
	for _, c := range []struct {
		name, style string
		content     ReplacedContent
		size        image.Point
		at          map[image.Point]color.RGBA
	}{
		{"its size counts", "", ReplacedContent{Still: still}, image.Pt(40, 40), map[image.Point]color.RGBA{{1, 1}: red, {39, 39}: red, {41, 5}: white}},
		{"shown whole", "width:200px;height:100px;background:#00f", ReplacedContent{Still: still}, image.Pt(200, 100), map[image.Point]color.RGBA{{5, 50}: blue, {100, 50}: red, {195, 50}: blue}},
		{"cover", "width:200px;height:100px;object-fit:cover", ReplacedContent{Still: still}, image.Pt(200, 100), map[image.Point]color.RGBA{{1, 1}: red, {199, 99}: red, {100, 101}: white}},
		{"another shape than the content", "", ReplacedContent{Size: image.Pt(200, 100), Still: still}, image.Pt(200, 100), map[image.Point]color.RGBA{{5, 50}: white, {100, 50}: red, {195, 50}: white}},
		{"padding stays free", "width:40px;height:40px;padding:10px;object-fit:cover", ReplacedContent{Still: still}, image.Pt(60, 60), map[image.Point]color.RGBA{{5, 30}: white, {30, 30}: red, {55, 30}: white}},
		{"round corners", "border-radius:20px", ReplacedContent{Still: still}, image.Pt(40, 40), map[image.Point]color.RGBA{{0, 0}: white, {20, 20}: red}},
		{"hidden", "visibility:hidden", ReplacedContent{Still: still}, image.Pt(40, 40), map[image.Point]color.RGBA{{20, 20}: white}},
		{"half seen", "opacity:.5", ReplacedContent{Still: still}, image.Pt(40, 40), map[image.Point]color.RGBA{{20, 20}: {255, 127, 127, 255}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := renderReplaced(t, `<style>body{margin:0;background:#fff}</style><video id=v style="display:block;`+c.style+`"></video><p>`, Options{Replaced: map[string]ReplacedContent{"v": c.content}})
			if got := onlyReplaced(t, r).Bounds.Size(); got != c.size {
				t.Errorf("%v, want %v", got, c.size)
			}
			for p, want := range c.at {
				if got := r.Image.RGBAAt(p.X, p.Y); absDiff(got.R, want.R) > 1 || absDiff(got.G, want.G) > 1 || absDiff(got.B, want.B) > 1 {
					t.Errorf("%v is %v, want %v", p, got, want)
				}
			}
			band, err := r.Paint(context.Background(), r.Bounds(), 1)
			if err != nil || string(band.Pix) != string(r.Image.Pix) {
				t.Errorf("Paint differs from Image (%v)", err)
			}
		})
	}
}

func absDiff(a, b uint8) int { return max(int(a)-int(b), int(b)-int(a)) }

func TestReplacedLimits(t *testing.T) {
	d, err := Parse(context.Background(), strings.NewReader(`<video id=v></video>`), Limits{})
	if err != nil {
		t.Fatal(err)
	}
	many := map[string]ReplacedContent{}
	for i := range DefaultLimits.Nodes + 1 {
		many[strconv.Itoa(i)] = ReplacedContent{}
	}
	for name, entries := range map[string]map[string]ReplacedContent{
		"negative": {"v": {Size: image.Pt(-1, 5)}}, "half known": {"v": {Size: image.Pt(5, 0)}},
		"wide": {"v": {Size: image.Pt(MaxReplacedSize+1, 5)}}, "high": {"v": {Size: image.Pt(5, math.MaxInt32)}},
		"of nobody": {"w": {Size: image.Pt(-1, -1)}}, "too many": many,
	} {
		if _, err := d.Render(context.Background(), Options{NoImage: true, Replaced: entries}); !errors.Is(err, ErrLimit) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// The largest shapes, in every fit, with a scale that a painter may use.
	thin := image.NewRGBA(image.Rect(0, 0, 1, 2))
	for _, size := range []image.Point{{MaxReplacedSize, 1}, {1, MaxReplacedSize}, {MaxReplacedSize, MaxReplacedSize}} {
		for _, fit := range []string{"fill", "contain", "cover", "none", "scale-down"} {
			for _, css := range []string{"", "width:16384px;height:1px", "width:1px;height:9000px", "width:100%", "width:0"} {
				r, err := d.Render(context.Background(), Options{NoImage: true, Width: 400, Replaced: map[string]ReplacedContent{"v": {Size: size, Still: thin}}})
				if err != nil {
					t.Fatal(err)
				}
				_ = r
				page, err := Parse(context.Background(), strings.NewReader(`<video id=v style="object-fit:`+fit+`;`+css+`"></video>`), Limits{})
				if err != nil {
					t.Fatal(err)
				}
				r, err = page.Render(context.Background(), Options{NoImage: true, Width: 400, Replaced: map[string]ReplacedContent{"v": {Size: size, Still: thin}}})
				if errors.Is(err, ErrLimit) {
					continue
				} else if err != nil {
					t.Fatal(err)
				}
				if b := onlyReplaced(t, r); b.Picture.Dx() < 0 || b.Picture.Dy() < 0 || b.Picture.Dx() > maxPicture || b.Picture.Dy() > maxPicture {
					t.Fatalf("%v %s %s: %v", size, fit, css, b.Picture)
				}
				if _, err := r.Paint(context.Background(), image.Rect(0, 0, 20, 20), 16); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

// Two renders of one document with different content do not disturb each other.
func TestReplacedIsPerRender(t *testing.T) {
	d, err := Parse(context.Background(), strings.NewReader(`<style>body{margin:0}</style><video id=v style="display:block"></video>`), Limits{})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error)
	for i := range 8 {
		go func() {
			var err error
			for range 20 {
				var r *Result
				if r, err = d.Render(context.Background(), Options{NoImage: true, Replaced: map[string]ReplacedContent{"v": {Size: image.Pt(10+i, 10)}}}); err != nil {
					break
				}
				if len(r.Replaced) != 1 || r.Replaced[0].Bounds.Dx() != 10+i {
					err = errors.New("another render's content")
					break
				}
			}
			done <- err
		}()
	}
	for range 8 {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	r, err := d.Render(context.Background(), Options{NoImage: true})
	if err != nil || len(r.Replaced) != 0 {
		t.Errorf("%v %v", err, r.Replaced)
	}
}

// Text output has no place for the host's content, so it stays as it is
// without: the element's own fallback.
func TestReplacedLeavesTextAlone(t *testing.T) {
	const page = `<p>before</p><video id=v>fallback <a href="#x">link</a></video><p id=x>after`
	entry := map[string]ReplacedContent{"v": {Size: image.Pt(40, 40)}}
	plain, with := renderReplaced(t, page, Options{}), renderReplaced(t, page, Options{Replaced: entry})
	a, err := plain.TTY(context.Background(), 40)
	if err != nil {
		t.Fatal(err)
	}
	b, err := with.TTY(context.Background(), 40)
	if err != nil || a != b || !strings.Contains(a, "fallback") {
		t.Errorf("%v %q, without an entry %q", err, b, a)
	}
	if len(with.Links) != 0 || len(plain.Links) != 1 {
		t.Errorf("%d links with an entry, %d without", len(with.Links), len(plain.Links))
	}
	o := with.Options()
	delete(o.Replaced, "v")
	if len(with.Options().Replaced) != 1 {
		t.Error("Options shares its map")
	}
}

// The element is still an element: a link around it, its anchor and what is
// painted over it are as for any box.
func TestReplacedInALink(t *testing.T) {
	r := renderReplaced(t, `<style>body{margin:0}</style><a href="https://example.com/"><video id=v style="display:block"></video></a>`, Options{NoImage: true, Replaced: map[string]ReplacedContent{"v": {Size: image.Pt(40, 40)}}})
	b := onlyReplaced(t, r)
	if len(r.Links) != 1 || len(r.Links[0].Regions) == 0 || !b.Bounds.In(r.Links[0].Regions[0]) {
		t.Errorf("%+v %+v", r.Links, b)
	}
	if _, ok := r.Anchors["v"]; !ok {
		t.Error("no anchor")
	}
}

func FuzzReplaced(f *testing.F) {
	for _, s := range []string{
		`<video id=v width=60 height=40 style="object-fit:cover">`,
		`<div style="display:flex;height:80px"><video id=v style="flex:1;min-width:0"></video><canvas id=w></canvas></div>`,
		`<div style="display:grid;grid-template-columns:1fr 1fr"><iframe id=v></iframe><object id=w style="max-width:100%"><b>x</b></object></div>`,
		`<div style="display:flex;flex-direction:column;height:50px"><embed id=v style="min-height:0"><video id=w style="flex:1 1 0"></video></div>`,
		`<div style="position:relative;overflow:hidden"><video id=v style="position:absolute;inset:0;width:100%;height:100%;border-radius:9px;opacity:.4"></video></div>`,
		`<table><tr><td><video id=v style="width:100%;aspect-ratio:auto 2/1;padding:3%"></video></td></tr></table><video id=w style="float:right;min-width:90%;max-height:20px">`,
	} {
		f.Add(s, 640, 360, 3, 5)
		f.Add(s, 0, 0, 0, 0)
		f.Add(s, 1, MaxReplacedSize, 1, 1)
	}
	f.Fuzz(func(t *testing.T, html string, w, h, stillW, stillH int) {
		if len(html) > 4096 {
			t.Skip()
		}
		d, err := Parse(context.Background(), strings.NewReader(html), Limits{Bytes: 4096, Nodes: 100, Depth: 16, Rules: 16, Height: 1000, Pixels: 200000})
		if err != nil {
			return
		}
		content := ReplacedContent{Size: image.Pt(w, h)}
		if stillW > 0 && stillH > 0 {
			content.Still = image.NewAlpha(image.Rect(-1, 0, stillW%64, stillH%64))
		}
		r, err := d.Render(context.Background(), Options{Width: 200, Replaced: map[string]ReplacedContent{"v": content, "w": {}}})
		if err != nil {
			return
		}
		seen := map[string]bool{}
		for _, b := range r.Replaced {
			if seen[b.ID] || b.ID != "v" && b.ID != "w" {
				t.Fatalf("%q twice, or unknown", b.ID)
			}
			seen[b.ID] = true
			if !b.Clip.In(b.Bounds) || !b.Clip.In(r.Bounds()) || b.Content.Dx() < 0 || b.Content.Dy() < 0 ||
				b.Picture.Dx() > maxPicture || b.Picture.Dy() > maxPicture || b.Picture.Empty() != b.Content.Empty() {
				t.Fatalf("%+v on %v", b, r.Bounds())
			}
		}
		if _, err := r.Paint(context.Background(), r.Bounds().Intersect(image.Rect(0, 0, 64, 64)), 2); err != nil {
			t.Fatal(err)
		}
	})
}
