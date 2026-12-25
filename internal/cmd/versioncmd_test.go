// version tells the three ways nutshell is built apart: a release build
// prints the tag set with -ldflags -X, go install module@tag prints the tag
// from the build info, and a build from a checkout prints dev, even on a
// tagged commit, where Go stamps the same tag but adds vcs.revision. Run go
// test -run TestBuildVersion in this folder.
package cmd

import (
	"runtime/debug"
	"testing"
)

func TestBuildVersion(t *testing.T) {
	info := func(version string, settings ...debug.BuildSetting) *debug.BuildInfo {
		return &debug.BuildInfo{Main: debug.Module{Version: version}, Settings: settings}
	}
	checkout := debug.BuildSetting{Key: "vcs.revision", Value: "0123456789abcdef"}
	for _, c := range []struct {
		name string
		set  string
		info *debug.BuildInfo
		ok   bool
		want string
	}{
		{"release build", "v0.1.0", info("v0.1.0", checkout), true, "v0.1.0"},
		{"go install module@tag", "", info("v0.1.0"), true, "v0.1.0"},
		{"checkout on a tag", "", info("v0.1.0", checkout), true, "dev"},
		{"checkout after a tag", "", info("v0.1.1-0.20260101000000-abcdefabcdef+dirty", checkout), true, "dev"},
		{"-buildvcs=false or go run", "", info("(devel)"), true, "dev"},
		{"no build info", "", nil, false, "dev"},
	} {
		if got := buildVersion(c.set, c.info, c.ok); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
