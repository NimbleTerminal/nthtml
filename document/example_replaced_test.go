package document_test

import (
	"context"
	"fmt"
	"image"
	"strings"

	"nimbleterminal.dev/nthtml/document"
)

// A host lays out a page with a portrait video in a wide box, and asks where
// to draw the frames.
func ExampleOptions_replaced() {
	page := `<style>body{margin:0} video{width:320px;height:180px;border:4px solid}</style>
<div style="height:100px;overflow:hidden"><video id="clip"></video></div>`
	doc, err := document.Parse(context.Background(), strings.NewReader(page), document.Limits{})
	if err != nil {
		panic(err)
	}
	result, err := doc.Render(context.Background(), document.Options{
		Width: 400, NoImage: true,
		Replaced: map[string]document.ReplacedContent{"clip": {Size: image.Pt(1080, 1920)}},
	})
	if err != nil {
		panic(err)
	}
	for _, box := range result.Replaced {
		fmt.Println(box.ID, "bounds", box.Bounds, "content", box.Content)
		fmt.Println("frames go to", box.Picture)
		fmt.Println("and show in", box.Picture.Intersect(box.Content).Intersect(box.Clip))
	}
	// Output:
	// clip bounds (0,0)-(328,188) content (4,4)-(324,184)
	// frames go to (113,4)-(214,184)
	// and show in (113,4)-(214,100)
}
