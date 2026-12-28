package conformance

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strings"
	"testing"
	"time"
)

// The recorded sizes that document.TestReplacedSizesAsInChromium compares with
// are a browser's own: the installed one still gives the same.
func TestReplacedSizingChromium(t *testing.T) {
	browser, err := FindChromium()
	if err != nil {
		t.Skipf("Chromium replaced sizing explicitly skipped: %v", err)
	}
	data, err := os.ReadFile("../../document/testdata/replaced/sizing.json")
	if err != nil {
		t.Fatal(err)
	}
	var table struct {
		Browser       string
		Width, Height int
		Cases         []struct {
			Name, Kind, CSS, HTML string
			Boxes, Limited        map[string][4]float64
		}
	}
	if err := json.Unmarshal(data, &table); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	session, err := startCDPSession(ctx, Suite{Manifest: Manifest{Viewport: Viewport{table.Width, table.Height}}}, browser)
	if err != nil {
		t.Fatal(err)
	}
	defer session.close()
	raw, err := session.call(ctx, "Page.getFrameTree", nil, session.sessionID)
	if err != nil {
		t.Fatal(err)
	}
	var tree struct {
		FrameTree struct{ Frame struct{ ID string } }
	}
	if err := json.Unmarshal(raw, &tree); err != nil {
		t.Fatal(err)
	}
	measure := func(name, kind, css, page string, boxes map[string][4]float64) {
		for natural, want := range boxes {
			attrs, video := "", "null"
			if w, h, ok := strings.Cut(natural, "x"); ok && kind == "canvas" {
				attrs = "width=" + w + " height=" + h
			} else if ok {
				video = "[" + w + "," + h + "]"
			}
			html := `<!DOCTYPE html><style>body{margin:0;font:16px/22px sans-serif}` + css + `</style>` + strings.Replace(page, "@@", attrs, 1)
			if _, err := session.call(ctx, "Page.setDocumentContent", map[string]any{"frameId": tree.FrameTree.Frame.ID, "html": html}, session.sessionID); err != nil {
				t.Fatal(err)
			}
			raw, err := session.call(ctx, "Runtime.evaluate", map[string]any{"awaitPromise": true, "returnByValue": true, "expression": fmt.Sprintf(measureReplaced, video)}, session.sessionID)
			if err != nil {
				t.Fatal(err)
			}
			var got struct {
				Result           struct{ Value []float64 }
				ExceptionDetails json.RawMessage
			}
			if err := json.Unmarshal(raw, &got); err != nil || len(got.Result.Value) != 4 {
				t.Fatalf("%s, %s: %v %s", name, natural, err, got.ExceptionDetails)
			}
			for i, v := range got.Result.Value {
				if math.Abs(v-want[i]) > 1 {
					t.Errorf("%s, %s: %v in %s, %v recorded from %s", name, natural, got.Result.Value, session.browserVer, want, table.Browser)
					break
				}
			}
		}
	}
	for _, c := range table.Cases {
		measure(c.Name, c.Kind, c.CSS, c.HTML, c.Boxes)
		margin := "0px"
		if _, after, ok := strings.Cut(c.CSS, "margin:10px"); ok {
			if margin = "20px"; strings.HasPrefix(after, " 20px") {
				margin = "40px"
			}
		}
		measure(c.Name+", limited", c.Kind, `:where(#v){max-width:calc(100% - `+margin+`);box-sizing:border-box}`+c.CSS, c.HTML, c.Limited)
	}
}

// measureReplaced gives #v a picture of the size given, or none, and returns
// its border box.
const measureReplaced = `(async size => {
	const v = document.getElementById('v');
	if (size) {
		const c = document.createElement('canvas'), g = c.getContext('2d');
		[c.width, c.height] = size;
		const paint = () => g.fillRect(0, 0, 1, 1), timer = setInterval(paint, 20);
		paint();
		v.muted = true;
		v.srcObject = c.captureStream(30);
		// videoWidth is there before the metadata, the size in the layout is not.
		const ready = () => v.readyState >= HTMLMediaElement.HAVE_METADATA && v.videoWidth === size[0] && v.videoHeight === size[1];
		for (let i = 0; i < 200 && !ready(); i++) await new Promise(done => setTimeout(done, 20));
		clearInterval(timer);
		if (!ready()) throw new Error('the picture is ' + v.videoWidth + '×' + v.videoHeight + ', readyState ' + v.readyState);
	}
	const b = v.getBoundingClientRect();
	return [b.x, b.y, b.width, b.height];
})(%s)`
