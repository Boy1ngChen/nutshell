package cmd

import (
	"encoding/json"
	"errors"
	"flag"
	"io"

	"github.com/Boy1ngChen/nutshell/internal/repo"
)

const repoHelp = `Run nutshell repo export --scan <dir> [--scan <dir>]... to print the repo section {"repos": [{"root", "path",
"origin", "branch" or "commit" and "tag", "unpushed"}], "skipped": [{"path", "reason", "unpushed"}],
"sources_unpushed": [{"name", "path", "unpushed"}]}: every git repository under the folders the user keeps them in
(ask the user which), listed with its scan folder (root, ~/... inside HOME), its place under it (path), its origin
as written in its config and its checkout. nutshell export --scan <dir>... carries the same section; without --scan
the section says not_scanned. A link, a repository with no origin, a local-path origin or credentials in the URL, a
linked worktree and a folder that cannot be read are skipped with the reason. Registered sources are left to
register; those with unpushed work are in sources_unpushed. unpushed lists what no record can recreate: uncommitted
changes, stashes, branches with no upstream, commits no current remote head reaches (asked with git ls-remote, never
from cached remote-tracking refs; when a remote cannot be asked, "remote state unknown" stands in their place),
linked worktrees with uncommitted changes or a commit of their own, wherever they are, and any git read that failed.
Settle each with the user before the move: push it, carry it yourself, or let it go. Export writes nothing; it asks
each remote for its heads. To place a repository elsewhere on the new machine, edit its root in the manifest. Run
nutshell repo apply [--dry-run] with the section on stdin: each repository missing at root/path is cloned from its
origin with its branch, or detached at its commit, into a hidden folder renamed into place only when all of it
worked. A repository already there with exactly the same origin is left as the user's; another repository or
anything else there is a conflict (exit 3) and stays. An unknown host key or a refused login is pending
("repo:host-key:<root>/<path>", "repo:login:<root>/<path>"), and so is a branch or commit the remote lacks
("repo:unresolved:<root>/<path>"; the dry run and plan see a missing commit only as a clone, so plan shows it as
to-do); apply checks these again itself. Settle an unresolved entry by pushing that branch or commit from the old
machine, or by editing the entry in the manifest (another branch or commit, or remove it). not_scanned is the manual
pending entry "repo:not-scanned": export again with --scan, or mark it with nutshell done when no repository should
move. A section that lists repositories waits for need to install git.`

// scanFlags reads the repeatable --scan <dir> of export and repo export.
func scanFlags(args []string) ([]string, bool) {
	flags := flag.NewFlagSet("scan", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var scans []string
	flags.Func("scan", "", func(dir string) error { scans = append(scans, dir); return nil })
	return scans, flags.Parse(args) == nil && flags.NArg() == 0
}

const repoUsage = "Usage: nutshell repo export [--scan <dir>]..., or nutshell repo apply [--dry-run] with the repo section as JSON on stdin"

func repoFlags() (flags *flag.FlagSet, dryRun *bool) {
	flags = flag.NewFlagSet("repo", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	return flags, flags.Bool("dry-run", false, "")
}

func repoDryRun(args []string) bool {
	flags, dryRun := repoFlags()
	return flags.Parse(args) == nil && *dryRun
}

func repoTool(args []string) response {
	if len(args) > 0 && args[0] == "apply" {
		flags, dryRun := repoFlags()
		var s repo.Section
		decoder := json.NewDecoder(stdin)
		decoder.DisallowUnknownFields()
		if flags.Parse(args[1:]) != nil || flags.NArg() != 0 || decoder.Decode(&s) != nil || s.Repos == nil ||
			decoder.Decode(&struct{}{}) != io.EOF {
			return response{Error: &cliError{"invalid_arguments", repoUsage}}
		}
		if err := s.Check(); err != nil {
			return response{Error: &cliError{"invalid_arguments", err.Error()}}
		}
		o, err := repo.Apply(s, *dryRun)
		if err != nil {
			return response{Error: &cliError{"state_error", err.Error()}}
		}
		return response{Status: o.Status, Changes: o.Changes, Pending: o.Pending, Conflicts: o.Conflicts, Failures: o.Failures,
			BlockedBy: o.BlockedBy}
	}
	if len(args) == 0 || args[0] != "export" {
		return response{Error: &cliError{"invalid_arguments", repoUsage}}
	}
	scans, ok := scanFlags(args[1:])
	if !ok {
		return response{Error: &cliError{"invalid_arguments", repoUsage}}
	}
	s, err := repo.Export(scans)
	if errors.Is(err, repo.ErrInvalid) {
		return response{Error: &cliError{"invalid_arguments", err.Error()}}
	} else if err != nil {
		return response{Error: &cliError{"state_error", err.Error()}}
	}
	r := response{Repos: s.Repos, SourcesUnpushed: s.SourcesUnpushed, NotScanned: s.NotScanned}
	if len(s.Skipped) > 0 {
		r.Skipped = s.Skipped
	}
	return r
}
