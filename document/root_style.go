package document

import (
	"context"
	"fmt"
	"image/color"
	"strconv"
	"strings"
)

type rootStyleSnapshot struct {
	display, visibility, position string
	overflow, direction           string
	align, whiteSpace             string
	fontSize, lineHeight, zIndex  int
	hasZIndex, bold, italic       bool
	opacity                       float64
	fg, bg                        color.RGBA
}

func snapshotRootStyle(s style) rootStyleSnapshot {
	return snapshotNodeStyle(nil, s)
}

func snapshotNodeStyle(n *node, s style) rootStyleSnapshot {
	vis := "visible"
	if s.visibilityHidden {
		vis = "hidden"
		if n != nil && strings.EqualFold(strings.TrimSpace(n.decl["visibility"]), "collapse") {
			vis = "collapse"
		}
	}
	pos := s.position
	if s.fixed {
		pos = "fixed"
	} else if pos == "" {
		pos = "static"
	}
	ov := s.overflow
	if ov == "" {
		ov = "visible"
	}
	dir := s.direction
	if dir == "" {
		dir = "ltr"
	}
	ws := s.whiteSpace
	if ws == "" {
		ws = "normal"
	}
	al := s.align
	if al == "" {
		al = "start"
	}
	hasZ := false
	if pos != "static" && n != nil {
		if raw := strings.TrimSpace(n.decl["z-index"]); raw != "" && !strings.EqualFold(raw, "auto") && !strings.EqualFold(raw, "initial") {
			hasZ = true
		}
	}
	fg, bg := s.cssFg, s.cssBg
	if fg == (color.RGBA{}) && s.fg != (color.RGBA{}) {
		fg = s.fg
	}
	return rootStyleSnapshot{
		display:    s.display,
		visibility: vis,
		position:   pos,
		overflow:   ov,
		direction:  dir,
		align:      al,
		whiteSpace: ws,
		fontSize:   s.size,
		lineHeight: s.line,
		zIndex:     s.zIndex,
		hasZIndex:  hasZ,
		bold:       s.bold,
		italic:     s.italic,
		opacity:    s.ownOpacity,
		fg:         fg,
		bg:         bg,
	}
}

func formatCSSColor(c color.RGBA) string {
	if c.A == 255 {
		return fmt.Sprintf("rgb(%d, %d, %d)", c.R, c.G, c.B)
	}
	if c.A == 0 {
		return "rgba(0, 0, 0, 0)"
	}
	nc := color.NRGBAModel.Convert(c).(color.NRGBA)
	alpha := strconv.FormatFloat(float64(nc.A)/255, 'f', 3, 64)
	alpha = strings.TrimRight(strings.TrimRight(alpha, "0"), ".")
	return fmt.Sprintf("rgba(%d, %d, %d, %s)", nc.R, nc.G, nc.B, alpha)
}

func (s rootStyleSnapshot) property(property string) string {
	if s.display == "" {
		return ""
	}
	switch strings.ToLower(strings.TrimSpace(property)) {
	case "display":
		return s.display
	case "visibility":
		return s.visibility
	case "position":
		return s.position
	case "overflow", "overflow-x", "overflow-y":
		return s.overflow
	case "direction":
		return s.direction
	case "font-size":
		return strconv.Itoa(s.fontSize) + "px"
	case "line-height":
		return strconv.Itoa(s.lineHeight) + "px"
	case "font-weight":
		if s.bold {
			return "700"
		}
		return "400"
	case "font-style":
		if s.italic {
			return "italic"
		}
		return "normal"
	case "opacity":
		return strconv.FormatFloat(s.opacity, 'f', -1, 64)
	case "color":
		return formatCSSColor(s.fg)
	case "background-color":
		return formatCSSColor(s.bg)
	case "text-align":
		return s.align
	case "white-space":
		return s.whiteSpace
	case "z-index":
		if s.hasZIndex {
			return strconv.Itoa(s.zIndex)
		}
		return "auto"
	}
	return ""
}

// RootStyleProperty returns a rendered html or body element's resolved CSS
// property from this frame. An empty string denotes an unavailable value.
func (r *Result) RootStyleProperty(tag, property string) string {
	if r == nil {
		return ""
	}
	switch tag {
	case "html":
		return r.rootStyles[0].property(property)
	case "body":
		return r.rootStyles[1].property(property)
	default:
		return ""
	}
}

// StyleProperty returns a resolved CSS property for an element ID requested via
// Options.InspectIDs during Render. An empty string denotes an uninspected ID
// or unsupported property.
func (r *Result) StyleProperty(id, property string) string {
	if r == nil || id == "" || len(r.inspectedStyles) == 0 {
		return ""
	}
	snap, ok := r.inspectedStyles[id]
	if !ok {
		return ""
	}
	return snap.property(property)
}

func (d *Document) snapshotInspectedStyles(ctx context.Context, ids []string, lim Limits, rootStyle style) (map[string]rootStyleSnapshot, error) {
	if len(ids) == 0 || d == nil || d.root == nil {
		return nil, nil
	}
	if len(ids) > lim.Nodes {
		return nil, limitError("inspect ids")
	}
	want := make(map[string]struct{}, len(ids))
	total := 0
	for _, id := range ids {
		total += len(id)
		if total > lim.Bytes {
			return nil, limitError("inspect ids")
		}
		if id != "" {
			want[id] = struct{}{}
		}
	}
	if len(want) == 0 {
		return nil, nil
	}
	targets := make(map[string]*node, len(want))
	var walk func(*node) error
	walk = func(n *node) error {
		if n == nil || len(targets) == len(want) {
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if n.pseudo == "" && n.tag != "" {
			id := n.attrs["id"]
			if id == "" && isControl(n) {
				id = "nthtml-control-" + strconv.Itoa(n.hostSeq)
			}
			if id != "" {
				if _, needed := want[id]; needed {
					if _, exists := targets[id]; !exists {
						targets[id] = n
					}
				}
			}
		}
		for _, c := range n.children {
			if err := walk(c); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(d.root); err != nil {
		return nil, err
	}
	if len(targets) == 0 {
		return nil, nil
	}
	out := make(map[string]rootStyleSnapshot, len(targets))
	styledByNode := make(map[*node]style, len(targets)*2+1)
	styledByNode[d.root] = rootStyle
	var chain []*node
	for id, target := range targets {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		chain = chain[:0]
		cur := target
		for cur != nil {
			if _, ok := styledByNode[cur]; ok {
				break
			}
			chain = append(chain, cur)
			cur = cur.parent
		}
		s := rootStyle
		if cur != nil {
			s = styledByNode[cur]
		}
		for i := len(chain) - 1; i >= 0; i-- {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			s = d.styled(chain[i], s)
			styledByNode[chain[i]] = s
		}
		out[id] = snapshotNodeStyle(target, s)
	}
	return out, nil
}
