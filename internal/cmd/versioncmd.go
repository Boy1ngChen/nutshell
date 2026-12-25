package cmd

import (
	"runtime/debug"
	"slices"
)

const versionHelp = `Run nutshell version to print this build's version: the release tag, or dev for a build from a checkout.`

// version is the release tag, set by the release build with
// -ldflags "-X github.com/Boy1ngChen/nutshell/internal/cmd.version=<tag>".
var version string

// versionTool prints this build's version; version takes no other words.
func versionTool(args []string) response {
	if len(args) == 1 {
		info, ok := debug.ReadBuildInfo()
		return response{Version: buildVersion(version, info, ok)}
	}
	return noArguments()
}

// buildVersion is the tag a release build was given, else the tag go install
// module@tag built from the module cache, else dev. A build from a checkout
// is dev even on a tagged commit, where Go stamps the same tag as go install
// does; only a checkout build carries vcs.revision.
func buildVersion(set string, info *debug.BuildInfo, ok bool) string {
	if set != "" {
		return set
	}
	if !ok || slices.ContainsFunc(info.Settings, func(s debug.BuildSetting) bool { return s.Key == "vcs.revision" }) ||
		info.Main.Version == "" || info.Main.Version == "(devel)" {
		return "dev"
	}
	return info.Main.Version
}
