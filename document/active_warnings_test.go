package document

import (
	"context"
	"image/color"
	"strings"
	"testing"
)

func TestRenderStateActiveMatchesElementAncestorsControlsAndTTY(t *testing.T) {
	const host = `<style>
		#card { background: #ffffff; }
		#card:active { background: #ffeecc; }
		#btn { color: #112233; }
		#btn:active { color: #cc0000; }
		button:active { color: #00aa44; }
		#wrap:has(:active) #status { color: #0055ff; }
		#frag-wrap:has(mi:active), nthtml-fragment:has(:active) ~ #frag-status { color: #ff00ff; }
		#f1-x:active { color: #009900; }
	</style>
	<div id="wrap">
		<div id="card"><a id="btn" href="/go">Press</a></div>
		<p id="status">Idle</p>
		<button>Unidentified</button>
	</div>
	<div id="frag-wrap">
		<nthtml-fragment name="f1">
		<p id="frag-status">Safe</p>
	</div>`

	d, err := ParseWith(context.Background(), strings.NewReader(host), ParseOptions{
		Fragments: map[string]MathFragment{
			"f1": {MathML: `<math><mi id="x">x</mi></math>`, IDPrefix: "f1-"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Activate #btn: matches #btn:active, ancestor #card:active, and #wrap:has(:active) #status.
	r, err := d.Render(context.Background(), Options{
		Width:      400,
		NoImage:    true,
		InspectIDs: []string{"card", "btn", "status", "nthtml-control-1"},
		State:      RenderState{Active: "btn"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := r.StyleProperty("btn", "color"); got != "rgb(204, 0, 0)" {
		t.Fatalf("btn:active color = %q, want rgb(204, 0, 0)", got)
	}
	if got := r.StyleProperty("card", "background-color"); got != "rgb(255, 238, 204)" {
		t.Fatalf("ancestor card:active bg = %q, want rgb(255, 238, 204)", got)
	}
	if got := r.StyleProperty("status", "color"); got != "rgb(0, 85, 255)" {
		t.Fatalf(":has(:active) status color = %q, want rgb(0, 85, 255)", got)
	}

	// Activate synthetic control ID on un-ID'd <button> (discovered via d.Sources).
	sources, err := d.Sources(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var ctrlID string
	for _, sc := range sources {
		if strings.HasPrefix(sc.ID, "nthtml-control-") {
			ctrlID = sc.ID
		}
	}
	if ctrlID == "" {
		t.Fatal("missing synthetic nthtml-control-N source")
	}
	rCtrl, err := d.Render(context.Background(), Options{
		Width:      400,
		NoImage:    true,
		InspectIDs: []string{ctrlID},
		State:      RenderState{Active: ctrlID},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := rCtrl.StyleProperty(ctrlID, "color"); got != "rgb(0, 170, 68)" {
		t.Fatalf("synthetic control :active color = %q, want rgb(0, 170, 68)", got)
	}

	// Unprefixed Active:"x" never matches fragment element #f1-x; prefixed Active:"f1-x"
	// styles #f1-x:active without allowing :has(mi:active) / nthtml-fragment:has(:active) to see inside.
	rUnprefixed, err := d.Render(context.Background(), Options{
		Width:      400,
		NoImage:    true,
		InspectIDs: []string{"f1-x"},
		State:      RenderState{Active: "x"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := rUnprefixed.StyleProperty("f1-x", "color"); got == "rgb(0, 153, 0)" {
		t.Fatalf("unprefixed Active matched fragment element: %q", got)
	}
	rFrag, err := d.Render(context.Background(), Options{
		Width:      400,
		NoImage:    true,
		InspectIDs: []string{"frag-status", "f1-x"},
		State:      RenderState{Active: "f1-x"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := rFrag.StyleProperty("f1-x", "color"); got != "rgb(0, 153, 0)" {
		t.Fatalf("prefixed Active did not match #f1-x:active: %q", got)
	}
	if got := rFrag.StyleProperty("frag-status", "color"); got == "rgb(255, 0, 255)" {
		t.Fatalf("host :has(mi:active) leaked across fragment boundary: %q", got)
	}

	// WithRenderState also drives :active in standalone TTYLayout.
	dActive, err := d.WithRenderState(context.Background(), RenderState{Active: "btn"})
	if err != nil {
		t.Fatal(err)
	}
	ttyRes, err := dActive.TTYLayout(context.Background(), 60)
	if err != nil {
		t.Fatal(err)
	}
	foundRed := false
	for _, sp := range ttyRes.Styles {
		if sp.Style.Foreground == (color.RGBA{204, 0, 0, 255}) {
			foundRed = true
		}
	}
	if !foundRed {
		t.Fatalf("TTYLayout missing :active red foreground span: %+v", ttyRes.Styles)
	}
}

func TestStructuredWarningItemsClassifySkippedSVGAndFallbacks(t *testing.T) {
	const src = `
		<svg width="24" height="24" viewBox="0 0 24 24">
			<filter id="f"><feGaussianBlur stdDeviation="2"/></filter>
			<rect width="20" height="20" fill="green"/>
		</svg>
		<pre class="mermaid">%%{init: {}}%%
flowchart LR
  A --> B
</pre>`
	r := renderCSS(t, src)
	if len(r.WarningItems) != len(r.Warnings) || len(r.WarningItems) < 2 {
		t.Fatalf("WarningItems (%d) != Warnings (%d): %+v / %+v", len(r.WarningItems), len(r.Warnings), r.WarningItems, r.Warnings)
	}
	var sawSkip, sawFallback bool
	for i, item := range r.WarningItems {
		if item.Message != r.Warnings[i] {
			t.Fatalf("item[%d].Message = %q != Warnings[%d] = %q", i, item.Message, i, r.Warnings[i])
		}
		switch item.Kind {
		case WarningSVGSkippedElement:
			if item.Target == "filter" {
				sawSkip = true
			}
		case WarningDiagramFallback:
			if item.Target == "mermaid" {
				sawFallback = true
			}
		}
	}
	if !sawSkip || !sawFallback {
		t.Fatalf("expected skipped filter and mermaid fallback, got %+v", r.WarningItems)
	}
}
