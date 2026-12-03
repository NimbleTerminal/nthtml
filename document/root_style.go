package document

import "strconv"

type rootStyleSnapshot struct {
	display, direction string
	fontSize           int
	opacity            float64
}

func snapshotRootStyle(s style) rootStyleSnapshot {
	return rootStyleSnapshot{s.display, s.direction, s.size, s.ownOpacity}
}

// RootStyleProperty returns a rendered html or body element's resolved CSS
// property from this frame. An empty string denotes an unavailable value.
func (r *Result) RootStyleProperty(tag, property string) string {
	if r == nil {
		return ""
	}
	var s rootStyleSnapshot
	switch tag {
	case "html":
		s = r.rootStyles[0]
	case "body":
		s = r.rootStyles[1]
	default:
		return ""
	}
	if s.display == "" {
		return ""
	}
	switch property {
	case "display":
		return s.display
	case "direction":
		return s.direction
	case "font-size":
		return strconv.Itoa(s.fontSize) + "px"
	case "opacity":
		return strconv.FormatFloat(s.opacity, 'f', -1, 64)
	}
	return ""
}
