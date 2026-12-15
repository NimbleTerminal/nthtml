package document

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestRootStyleProperty(t *testing.T) {
	r := renderCSS(t, `<html><head><style>html{font-size:20px}body{font-size:1.5rem;direction:rtl;opacity:.75}</style></head><body><p>hello</p></body></html>`)
	for _, tc := range [][3]string{
		{"html", "font-size", "20px"},
		{"body", "font-size", "30px"},
		{"body", "opacity", "0.75"},
		{"body", "direction", "rtl"},
		{"body", "visibility", "visible"},
		{"body", "position", "static"},
		{"p", "font-size", ""},
	} {
		if got := r.RootStyleProperty(tc[0], tc[1]); got != tc[2] {
			t.Fatalf("%s %s = %q, want %q", tc[0], tc[1], got, tc[2])
		}
	}
}

func TestInspectIDsStylePropertyAndFragmentNamespace(t *testing.T) {
	const host = `<html style="font-size:20px"><head><style>
		#menu { display: none; }
		#menu-item { font-size: 1.5rem; color: #ff0000; }
		#sticky-card { position: fixed; z-index: 7; overflow: hidden; opacity: 0.5; background: rgba(0, 128, 255, 1); }
		#badge { visibility: hidden; font-weight: bold; font-style: italic; direction: rtl; white-space: nowrap; }
	</style></head><body>
		<nav id="menu"><button id="menu-item">Item</button></nav>
		<div id="sticky-card"><span id="badge">New</span></div>
		<p><nthtml-fragment name="f1"></p>
	</body></html>`

	d, err := ParseWith(context.Background(), strings.NewReader(host), ParseOptions{
		Fragments: map[string]MathFragment{
			"f1": {MathML: `<math><mi id="tok">x</mi></math>`, IDPrefix: "f1-"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	r, err := d.Render(context.Background(), Options{
		Width:      400,
		NoImage:    true,
		InspectIDs: []string{"menu", "menu-item", "sticky-card", "badge", "tok", "f1-tok", "missing"},
	})
	if err != nil {
		t.Fatal(err)
	}

	checks := [][3]string{
		{"menu", "display", "none"},
		{"menu-item", "font-size", "30px"},
		{"menu-item", "color", "rgb(255, 0, 0)"},
		{"sticky-card", "position", "fixed"},
		{"sticky-card", "z-index", "7"},
		{"sticky-card", "overflow", "hidden"},
		{"sticky-card", "overflow-x", "hidden"},
		{"sticky-card", "opacity", "0.5"},
		{"sticky-card", "background-color", "rgb(0, 128, 255)"},
		{"badge", "display", "inline"},
		{"badge", "visibility", "hidden"},
		{"badge", "color", "rgb(0, 0, 0)"},
		{"badge", "font-weight", "700"},
		{"badge", "font-style", "italic"},
		{"badge", "direction", "rtl"},
		{"badge", "white-space", "nowrap"},
		// Unprefixed fragment ID must never resolve; prefixed ID resolves cleanly.
		{"tok", "display", ""},
		{"f1-tok", "font-size", "20px"},
		{"missing", "display", ""},
	}
	for _, tc := range checks {
		if got := r.StyleProperty(tc[0], tc[1]); got != tc[2] {
			t.Errorf("StyleProperty(%q, %q) = %q, want %q", tc[0], tc[1], got, tc[2])
		}
	}

	// Unrequested IDs are not snapshotted.
	rNone, err := d.Render(context.Background(), Options{Width: 400, NoImage: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := rNone.StyleProperty("sticky-card", "position"); got != "" {
		t.Fatalf("unexpected uninspected property %q", got)
	}
}

func TestInspectIDsEnforcesDocumentLimits(t *testing.T) {
	d, err := Parse(context.Background(), strings.NewReader(`<p id="a">hi</p>`), Limits{Nodes: 4, Bytes: 32})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Render(context.Background(), Options{Width: 400, NoImage: true, InspectIDs: []string{"1", "2", "3", "4", "5"}}); !errors.Is(err, ErrLimit) {
		t.Fatalf("expected ErrLimit on too many InspectIDs, got %v", err)
	}
	if _, err := d.Render(context.Background(), Options{Width: 400, NoImage: true, InspectIDs: []string{strings.Repeat("x", 40)}}); !errors.Is(err, ErrLimit) {
		t.Fatalf("expected ErrLimit on oversized InspectIDs bytes, got %v", err)
	}
}

func TestInspectIDsDeepChainLinearAndExplicitHalfAlphaColor(t *testing.T) {
	// Deep nested chain where every level is in InspectIDs, plus an explicit
	// translucent color whose RGBA matches an opacity-scaled parent color.
	var sb strings.Builder
	sb.WriteString(`<style>div:has(span){font-size:18px}#explicit-half{color:rgba(0,0,0,0.5)}</style>`)
	sb.WriteString(`<div id="fade" style="opacity:0.5;color:#000000"><span id="explicit-half">half</span>`)
	ids := []string{"fade", "explicit-half"}
	const depth = 200
	for i := range depth {
		id := "d" + strings.Repeat("0", 0) + string(rune('a'+i%26)) + strings.Repeat("x", i/26)
		ids = append(ids, id)
		sb.WriteString(`<div id="` + id + `">`)
	}
	sb.WriteString(`<span>leaf</span>`)
	for range depth {
		sb.WriteString(`</div>`)
	}
	sb.WriteString(`</div>`)

	d, err := Parse(context.Background(), strings.NewReader(sb.String()), Limits{Depth: 256})
	if err != nil {
		t.Fatal(err)
	}
	r, err := d.Render(context.Background(), Options{Width: 400, NoImage: true, InspectIDs: ids})
	if err != nil {
		t.Fatal(err)
	}
	// Explicit rgba(0,0,0,0.5) inside opacity:0.5 black parent must stay rgba(0,0,0,0.502),
	// not inherit opaque rgb(0, 0, 0).
	if got := r.StyleProperty("explicit-half", "color"); !strings.HasPrefix(got, "rgba(0, 0, 0, 0.5") {
		t.Fatalf("explicit-half color = %q, want rgba(0, 0, 0, ~0.5)", got)
	}
	lastID := ids[len(ids)-1]
	if got := r.StyleProperty(lastID, "font-size"); got != "18px" {
		t.Fatalf("deep leaf font-size = %q, want 18px", got)
	}
}
