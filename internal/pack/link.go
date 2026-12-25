package pack

import (
	"path"
	"strings"
)

// Inside reports whether the link at rel, with the links of its folder
// (path relative to the folder ──► target), stays inside that folder: its
// target is relative and, followed step by step through the folder's own
// links as the kernel follows them, never climbs above the folder. pack
// carries exactly the links unpack accepts.
func Inside(links map[string]string, rel string) bool {
	_, ok := resolve(links, path.Dir(rel), links[rel], 0)
	return ok
}

// resolve follows target from the folder at, both relative to the carried
// folder, and returns where it ends; ok is false when a step climbs above
// the folder, a target is absolute, or links chain more than 40 deep.
func resolve(links map[string]string, at, target string, depth int) (string, bool) {
	if depth > 40 || strings.HasPrefix(target, "/") {
		return "", false
	}
	var parts []string
	if at != "." {
		parts = strings.Split(at, "/")
	}
	for _, step := range strings.Split(target, "/") {
		switch step {
		case "", ".":
		case "..":
			if len(parts) == 0 {
				return "", false
			}
			parts = parts[:len(parts)-1]
		default:
			parts = append(parts, step)
			here := strings.Join(parts, "/")
			if next, isLink := links[here]; isLink {
				end, ok := resolve(links, path.Dir(here), next, depth+1)
				if !ok {
					return "", false
				}
				parts = nil
				if end != "" {
					parts = strings.Split(end, "/")
				}
			}
		}
	}
	return strings.Join(parts, "/"), true
}
