// Layer 2 (tools): Inside, the one judge of links for pack and unpack,
// keeps a link only when following it, through the folder's own links as
// the kernel would, never leaves the folder: an absolute target, a climb
// above the top, a chain of two links that together climb out, and a loop
// are refused; links that stay inside, also through another link, pass.
// Run go test ./internal/pack -run '^TestInside$'.
package pack

import "testing"

func TestInside(t *testing.T) {
	links := map[string]string{
		"top":          "notes.md",
		"sub/up":       "../notes.md",
		"sub/out":      "../../x",
		"abs":          "/etc/hostname",
		"here":         ".",
		"via":          "here/../x",
		"deep/d":       "../sub",
		"deep/through": "d/up",
		"loop/a":       "b",
		"loop/b":       "a",
		"dot":          "sub/../sub/up",
	}
	want := map[string]bool{"top": true, "sub/up": true, "sub/out": false, "abs": false, "here": true, "via": false,
		"deep/d": true, "deep/through": true, "loop/a": false, "loop/b": false, "dot": true}
	for rel, ok := range want {
		if Inside(links, rel) != ok {
			t.Errorf("Inside(%s ──► %s) = %v, want %v", rel, links[rel], !ok, ok)
		}
	}
}
