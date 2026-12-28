package typeset

import (
	"context"
	"image"
	"reflect"
	"strings"
	"testing"

	"nimbleterminal.dev/ntfonts"
	"nimbleterminal.dev/nthtml/document"
	"nimbleterminal.dev/nttypeset"
)

// The adapter has no box to put a host's content in: it leaves entries alone
// and reports none.
func TestReplacedIsLeftAlone(t *testing.T) {
	doc, err := document.Parse(context.Background(), strings.NewReader(`<p>before</p><video id=v width=80 height=60>fallback</video><canvas id=w>other</canvas><p>after`), document.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	eng, err := nttypeset.NewEngine(nttypeset.WithFonts(ntfonts.Embedded))
	if err != nil {
		t.Fatal(err)
	}
	plain, _, _, err := RenderResult(context.Background(), eng, doc, 400, Options{})
	if err != nil {
		t.Fatal(err)
	}
	with, _, _, err := RenderResult(context.Background(), eng, doc, 400, Options{Document: document.Options{Replaced: map[string]document.ReplacedContent{"v": {Size: image.Pt(40, 40)}, "w": {}}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(with.Replaced) != 0 || !reflect.DeepEqual(with.Boxes, plain.Boxes) || !reflect.DeepEqual(with.Image, plain.Image) {
		t.Errorf("%d boxes, %d without; replaced %+v", len(with.Boxes), len(plain.Boxes), with.Replaced)
	}
}
