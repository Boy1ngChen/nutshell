package cmd

import (
	"encoding/json"
	"errors"

	"github.com/Boy1ngChen/nutshell/internal/review"
)

const reviewHelp = `Run nutshell review plan <plan-file> [notes], nutshell review diff <plan-file> <git-range|working-tree> [notes]
or nutshell review round <round-dir> <worktree> for an independent review by a separate reviewer CLI that can read but
not change anything. The setting review.order lists the CLIs to try in turn (codex, claude; for example codex,claude):
each run starts with the first, and the next runs only when codex prints an ERROR line saying it is out of credits or
at a usage, quota or spend limit; review then prints one line on stderr and the same line as "note". codex runs as
codex exec --ignore-user-config --ephemeral --sandbox read-only, which skips ~/.codex/config.toml, so the setting
codex.project_doc_max_bytes, when set, is passed on with -c; claude runs as claude -p --safe-mode --tools
Read,Grep,Glob --permission-mode plan --strict-mcp-config --no-session-persistence, has no shell, and reads the
change from a patch nutshell writes to a fresh temporary folder (for diff; round has changes.patch). Without
review.order the error is reviewer_not_set (exit 4): ask your user which reviewer CLIs to try in turn and each one's
models, then set review.order and each CLI's settings.
plan and diff review from the git repository of the current folder (plan also outside one); round needs
<round-dir>/handoff.md and changes.patch, writes each CLI's prompt and transcripts to <round-dir>/<cli>/ and the
review to <round-dir>/review.md, after removing an earlier one.
It prints {"reviewer": {"cli", "model", "effort"}, "counts": {"P0", "P1", "P2", "P3"}, "review": "<text>", "blocking":
<P0 or P1 open>}, and for round "changes": the files it wrote or removed; reviewer and line 2 of the review name the
CLI that reviewed. When line 1 of the review is not "P0=<n> P1=<n> P2=<n> P3=<n>", counts is null, blocking is true
and the exit code is 3. Each CLI's model and effort come from the settings review.<cli>.model and review.<cli>.effort
(review.<cli>.round_model and review.<cli>.round_effort for round). When one is missing for any CLI of the order, or a
claude effort is other than low, medium, high, xhigh or max, the error is review_not_configured (exit 4) and no
reviewer runs. "at capacity" is retried, up to three attempts; any other reviewer failure, or the last CLI failing,
is review_failed, with what the reviewer printed in its transcript. Each review round is logged with the files it
wrote, never the review text.`

const reviewUsage = "Usage: nutshell review plan <plan-file> [notes], nutshell review diff <plan-file> <git-range|working-tree> [notes], " +
	"or nutshell review round <round-dir> <worktree>"

// reviewTool runs one independent review. A round names the files it wrote
// or removed as its changes, so its log line holds those paths and not the
// review.
func reviewTool(args []string) response {
	var r review.Request
	switch {
	case len(args) >= 2 && len(args) <= 3 && args[0] == "plan":
		r = review.Request{Mode: "plan", Plan: args[1]}
		if len(args) == 3 {
			r.Notes = args[2]
		}
	case len(args) >= 3 && len(args) <= 4 && args[0] == "diff":
		r = review.Request{Mode: "diff", Plan: args[1], Range: args[2]}
		if len(args) == 4 {
			r.Notes = args[3]
		}
	case len(args) == 3 && args[0] == "round":
		r = review.Request{Mode: "round", Round: args[1], Worktree: args[2]}
	default:
		return response{Error: &cliError{"invalid_arguments", reviewUsage}}
	}
	res, err := review.Run(r)
	var result response
	switch {
	case errors.Is(err, review.ErrInvalid):
		result = response{Error: &cliError{"invalid_arguments", err.Error()}}
	case errors.Is(err, review.ErrNotSet):
		result = response{Error: &cliError{"reviewer_not_set", err.Error()}, code: 4}
	case errors.Is(err, review.ErrNotConfigured):
		result = response{Error: &cliError{"review_not_configured", err.Error()}, code: 4}
	case err != nil:
		result = response{Error: &cliError{"review_failed", err.Error()}}
	default:
		blocking := true
		result = response{Reviewer: &res.Reviewer, Review: res.Review, Counts: json.RawMessage("null"), Blocking: &blocking, code: 3}
		if c := res.Counts; c != nil {
			blocking = c.P0+c.P1 > 0
			result.Counts, result.code = c, 0
		}
	}
	if r.Mode == "round" {
		result.Changes = append([]review.Change{}, res.Changes...)
	}
	result.Note = res.Note
	return result
}
