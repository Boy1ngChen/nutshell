package cmd

import (
	"errors"
	"flag"
	"io"
	"slices"
	"strings"

	"github.com/Boy1ngChen/nutshell/internal/project"
)

const projectHelp = `Run nutshell project adopt <repo-path> [--dry-run] before working in a repository nutshell does not know yet. From
origin it reads owner and name and creates <agent-work>/projects/<owner>/notes.md and
projects/<owner>/<repo>/notes.md, each with one title line and only when absent (a folder whose name differs only in
case counts). When the setting project.keep_ai_files_out is true (off until you run nutshell setting set
project.keep_ai_files_out true), it also adds CLAUDE.md, AGENTS.override.md, GEMINI.md and .claude/ to the
repository's exclude file (git rev-parse --git-path info/exclude, shared by all its worktrees), each line only when
missing, and never touches .gitignore. It prints "project": {"owner", "repo", "architecture" (whether architecture.md
exists), "exclude", "notes": [{"path", "existed"}]}: read each note that existed, and architecture.md, before you
start. Without origin it is pending (owner and name are not guessed); an origin with credentials, a local path or no
owner/name is a failure; without a recorded agent-work (nutshell workdir init), or when that folder is gone, it is
blocked (exit 4, blocked_by ["workdir"]) and writes nothing.`

const projectUsage = "Usage: nutshell project adopt <repo-path> [--dry-run]"

// projectFlags declares the flags of project adopt, so the command and its
// log line read them the same way.
func projectFlags() (flags *flag.FlagSet, dryRun *bool) {
	flags = flag.NewFlagSet("project adopt", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	return flags, flags.Bool("dry-run", false, "")
}

func projectDryRun(args []string) bool {
	flags, dryRun := projectFlags()
	return flags.Parse(slices.DeleteFunc(slices.Clone(args), func(a string) bool { return !strings.HasPrefix(a, "-") })) == nil && *dryRun
}

func projectTool(args []string) response {
	flags, dryRun := projectFlags()
	if len(args) == 0 || args[0] != "adopt" {
		return response{Error: &cliError{"invalid_arguments", projectUsage}}
	}
	var paths []string
	for _, a := range args[1:] {
		if !strings.HasPrefix(a, "-") {
			paths = append(paths, a)
		}
	}
	if flags.Parse(slices.DeleteFunc(slices.Clone(args[1:]), func(a string) bool { return !strings.HasPrefix(a, "-") })) != nil || len(paths) != 1 {
		return response{Error: &cliError{"invalid_arguments", projectUsage}}
	}
	o, err := project.Adopt(paths[0], *dryRun)
	switch {
	case errors.Is(err, project.ErrInvalid):
		return response{Error: &cliError{"invalid_arguments", err.Error()}}
	case err != nil:
		return response{Error: &cliError{"state_error", err.Error()}}
	}
	return response{Status: o.Status, Changes: o.Changes, Pending: o.Pending, Failures: o.Failures, BlockedBy: o.BlockedBy, Project: o.Project}
}
