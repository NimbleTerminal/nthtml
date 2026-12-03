package document

import "testing"

func TestRootStyleProperty(t *testing.T) {
	r := renderCSS(t, `<html><head><style>html{font-size:20px}body{font-size:1.5rem;direction:rtl;opacity:.75}</style></head><body><p>hello</p></body></html>`)
	for _, tc := range [][3]string{{"html", "font-size", "20px"}, {"body", "font-size", "30px"}, {"body", "opacity", "0.75"}, {"body", "direction", "rtl"}, {"p", "font-size", ""}} {
		if got := r.RootStyleProperty(tc[0], tc[1]); got != tc[2] {
			t.Fatalf("%s %s = %q, want %q", tc[0], tc[1], got, tc[2])
		}
	}
}
