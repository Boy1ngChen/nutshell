package review

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Boy1ngChen/nutshell/internal/register"
	"github.com/Boy1ngChen/nutshell/internal/setting"
)

// Prompts are the reviewer's instructions: one per mode, and claude.md, an
// addendum for a reviewer without a shell.
//
//go:embed prompts/*.md
var Prompts embed.FS

// Request is one review: Plan, Range and Notes for plan and diff, Round and
// Worktree for round.
type Request struct {
	Mode     string
	Plan     string
	Range    string
	Notes    string
	Round    string
	Worktree string
}

// Counts are the open findings by severity, from line 1 of the review.
type Counts struct {
	P0 int `json:"P0"`
	P1 int `json:"P1"`
	P2 int `json:"P2"`
	P3 int `json:"P3"`
}

// Result is what a review left: who reviewed, the counts (nil when line 1
// is not the counts line), the review text, in round mode the files it
// wrote or removed, and Note, the line saying review moved on to a later
// reviewer of the order.
type Result struct {
	Reviewer Reviewer
	Counts   *Counts
	Review   string
	Changes  []Change
	Note     string
}

// Notices gets the lines saying review retries a reviewer at capacity or
// moves on to a later one.
var Notices io.Writer = os.Stderr

// outOfCredits is a line codex prints when it is out of credits or at a
// usage, quota or spend limit, worded as codex 0.180.0 words it. codex
// echoes the prompt into its transcript, so only its ERROR lines count.
var outOfCredits = regexp.MustCompile(`(?im)^ERROR:.*(out of credits|usage limit|quota exceeded|spend cap)`)

// Reviewer names the CLI, model and effort of one review.
type Reviewer struct {
	CLI    string `json:"cli"`
	Model  string `json:"model"`
	Effort string `json:"effort"`
}

// cli is one known reviewer CLI's read-only way to run. A CLI without a
// shell gets the change as a patch file and the no-shell addendum to the
// prompt, and prints its review on stdout.
type cli struct {
	efforts []string // the efforts it accepts; nil takes any
	noShell bool
	args    func(model, effort, root, review string, dirs, flags []string) []string
}

// clis are the reviewers review.order can list. codex: its own
// configuration skipped (--ignore-user-config, so interactive Codex's
// plugins and hooks stay out; it also skips config.toml, so Run passes the
// AGENTS.md size limit the user set there), nothing kept, Codex's read-only
// sandbox.
// claude: --safe-mode turns off the user's CLAUDE.md, skills, plugins,
// hooks and MCP servers, and Read, Grep and Glob leave no tool that writes
// or runs a command.
var clis = map[string]cli{
	"codex": {args: func(model, effort, root, review string, _, flags []string) []string {
		args := append([]string{"exec", "--ignore-user-config", "--ephemeral", "--sandbox", "read-only"}, flags...)
		return append(args, "-m", model, "-c", `model_reasoning_effort="`+effort+`"`, "-C", root, "-o", review, "-")
	}},
	"claude": {efforts: []string{"low", "medium", "high", "xhigh", "max"}, noShell: true,
		args: func(model, effort, _, _ string, dirs, _ []string) []string {
			args := []string{"-p", "--model", model, "--effort", effort, "--safe-mode", "--tools", "Read,Grep,Glob",
				"--permission-mode", "plan", "--strict-mcp-config", "--no-session-persistence"}
			for _, d := range dirs {
				args = append(args, "--add-dir", d)
			}
			return args
		}},
}

type Change struct {
	Action string `json:"action"`
	Path   string `json:"path"`
}

var (
	ErrInvalid       = errors.New("invalid review arguments")
	ErrNotConfigured = errors.New("review settings missing")
	ErrNotSet        = errors.New("no reviewer set")
)

// RetryPause is the wait before trying a reviewer "at capacity" again.
var RetryPause = 60 * time.Second

var countsLine = regexp.MustCompile(`^P0=([0-9]+) P1=([0-9]+) P2=([0-9]+) P3=([0-9]+)$`)

// Run builds the prompt and runs the reviewer CLIs read-only on it: the CLIs
// of review.order in turn, each run starting with the first, the next one
// only when codex is out of credits; each CLI's model and effort from
// review.<cli>.*; "at capacity" retried up to three attempts; every attempt
// stopped after 45 minutes. round, once the settings are valid and before
// any reviewer runs, removes an earlier review.md, so a run that writes none
// cannot return the old one.
func Run(r Request) (Result, error) {
	var res Result
	var root, round string
	var flags []string
	if r.Mode == "round" {
		dir, err := filepath.Abs(r.Round)
		if err == nil {
			dir, err = filepath.EvalSymlinks(dir)
		}
		if info, statErr := os.Stat(dir); err != nil || statErr != nil || !info.IsDir() {
			return res, fmt.Errorf("%w: not a folder: %s", ErrInvalid, r.Round)
		}
		round = dir
		out, err := register.GitCommand("-C", r.Worktree, "rev-parse", "--show-toplevel").Output()
		if err != nil {
			return res, fmt.Errorf("%w: not a git worktree: %s", ErrInvalid, r.Worktree)
		}
		root = strings.TrimSuffix(string(out), "\n")
		for _, f := range []string{round + "/handoff.md", round + "/changes.patch"} {
			if info, err := os.Stat(f); err != nil || info.Size() == 0 {
				return res, fmt.Errorf("%w: missing or empty: %s", ErrInvalid, f)
			}
		}
	} else {
		if info, err := os.Stat(r.Plan); err != nil || !info.Mode().IsRegular() {
			return res, fmt.Errorf("%w: plan not found: %s", ErrInvalid, r.Plan)
		}
		out, err := register.GitCommand("rev-parse", "--show-toplevel").Output()
		if err == nil {
			root = strings.TrimSuffix(string(out), "\n")
		} else if r.Mode == "plan" {
			root, _ = os.Getwd()
			flags = []string{"--skip-git-repo-check"}
		} else {
			return res, fmt.Errorf("%w: diff mode needs a git repository", ErrInvalid)
		}
	}

	var order []string
	raw, found, err := setting.Get("review.order")
	if err != nil {
		return res, err
	}
	if found {
		json.Unmarshal(raw, &order)
	}
	if len(order) == 0 {
		return res, fmt.Errorf("%w: ask the user which reviewer CLIs (codex, claude) to try in turn and each one's models, then run "+
			"nutshell setting set review.order <cli>[,<cli>] and, for each CLI, nutshell setting set review.<cli>.model <model> and "+
			"review.<cli>.effort, review.<cli>.round_model and review.<cli>.round_effort the same way", ErrNotSet)
	}

	// The model and effort of every reviewer of the order, checked before
	// any runs.
	suffix := [2]string{"model", "effort"}
	if r.Mode == "round" {
		suffix = [2]string{"round_model", "round_effort"}
	}
	reviewers := []Reviewer{}
	for _, name := range order {
		reviewer, known := clis[name]
		if !known {
			return res, fmt.Errorf("%w: review.order names %s, which review cannot run: run nutshell setting set review.order <cli>[,<cli>]", ErrNotConfigured, name)
		}
		keys := [2]string{"review." + name + "." + suffix[0], "review." + name + "." + suffix[1]}
		var model, effort string
		for i, v := range []*string{&model, &effort} {
			raw, found, err := setting.Get(keys[i])
			if err != nil {
				return res, err
			}
			if found {
				json.Unmarshal(raw, v)
			}
		}
		if model == "" || effort == "" {
			return res, fmt.Errorf("%w: run nutshell setting set %s <model> and nutshell setting set %s <effort>", ErrNotConfigured, keys[0], keys[1])
		}
		if reviewer.efforts != nil && !slices.Contains(reviewer.efforts, effort) {
			return res, fmt.Errorf("%w: %s takes effort low, medium, high, xhigh or max, not %s: run nutshell setting set %s <effort>",
				ErrNotConfigured, name, effort, keys[1])
		}
		if name == "codex" {
			raw, found, err := setting.Get("codex.project_doc_max_bytes")
			if err != nil {
				return res, err
			}
			if found {
				flags = append(flags, "-c", "project_doc_max_bytes="+string(raw))
			}
		}
		reviewers = append(reviewers, Reviewer{name, model, effort})
	}

	var base, review string
	if r.Mode == "round" {
		base, review = round, round+"/review.md"
		if err := os.Remove(review); err == nil {
			res.Changes = append(res.Changes, Change{"delete", review})
		} else if !errors.Is(err, os.ErrNotExist) {
			return res, err
		}
	} else {
		dir, err := os.MkdirTemp("", "nutshell-review.")
		if err != nil {
			return res, err
		}
		base, review = dir, dir+"/review.md"
	}

	// Each reviewer in turn: codex out of credits moves on to the next one;
	// "at capacity" is retried, up to three attempts; any other failure, or
	// the last reviewer failing, is reported at once.
	for i, who := range reviewers {
		if i > 0 {
			res.Note = fmt.Sprintf("%s is out of credits; reviewing with %s %s, effort %s", reviewers[i-1].CLI, who.CLI, who.Model, who.Effort)
			fmt.Fprintln(Notices, res.Note)
		}
		res.Reviewer = who
		work := base + "/" + who.CLI
		if err := os.MkdirAll(work, 0755); err != nil {
			return res, err
		}
		promptFile, dirs, err := writePrompt(r, clis[who.CLI].noShell, root, round, work)
		if err != nil {
			return res, err
		}
		if r.Mode == "round" {
			res.Changes = append(res.Changes, Change{"write", promptFile})
		}
		args := clis[who.CLI].args(who.Model, who.Effort, root, review, dirs, flags)
		stdout := ""
		if clis[who.CLI].noShell {
			stdout = review
		}
		next := false
		for attempt := 1; ; attempt++ {
			log := fmt.Sprintf("%s/log-%d", work, attempt)
			err := run(who.CLI, args, root, promptFile, stdout, log)
			if r.Mode == "round" {
				res.Changes = append(res.Changes, Change{"write", log})
			}
			if err == nil {
				break
			}
			transcript, _ := os.ReadFile(log)
			if who.CLI == "codex" && i+1 < len(reviewers) && outOfCredits.Match(transcript) {
				next = true
				break
			}
			if attempt < 3 && bytes.Contains(bytes.ToLower(transcript), []byte("at capacity")) {
				fmt.Fprintf(Notices, "%s at capacity (attempt %d); retrying\n", who.CLI, attempt)
				time.Sleep(RetryPause)
				continue
			}
			lines := strings.Split(strings.TrimRight(string(transcript), "\n"), "\n")
			return res, fmt.Errorf("%s review failed (attempt %d): %v; transcript: %s\n%s", who.CLI, attempt, err, log,
				strings.Join(lines[max(0, len(lines)-20):], "\n"))
		}
		if !next {
			break
		}
	}

	out, _ := os.ReadFile(review)
	if len(out) == 0 {
		return res, errors.New(res.Reviewer.CLI + " returned no review; transcript: " + base + "/" + res.Reviewer.CLI)
	}
	// The line after the counts line names who reviewed, so every recorded
	// verdict carries its reviewer.
	first, rest, _ := strings.Cut(string(out), "\n")
	who := fmt.Sprintf("Reviewer: %s %s, effort %s", res.Reviewer.CLI, res.Reviewer.Model, res.Reviewer.Effort)
	if clis[res.Reviewer.CLI].noShell {
		who += ", no shell (Read, Grep and Glob only)"
	}
	res.Review = first + "\n" + who + "\n" + rest
	if err := os.WriteFile(review, []byte(res.Review), 0644); err != nil {
		return res, err
	}
	if r.Mode == "round" {
		res.Changes = append(res.Changes, Change{"write", review})
	}
	first = strings.TrimRight(strings.ReplaceAll(first, "`", ""), " \t\r\v\f")
	if m := countsLine.FindStringSubmatch(first); m != nil {
		var n [4]int
		for i := range n {
			var err error
			if n[i], err = strconv.Atoi(m[i+1]); err != nil {
				return res, nil
			}
		}
		res.Counts = &Counts{n[0], n[1], n[2], n[3]}
	}
	return res, nil
}

// writePrompt writes work/prompt.md: the mode's prompt, the no-shell
// addendum for a reviewer without a shell, and what this review is about,
// with, in diff mode for such a reviewer, a patch of the change in work. It
// returns the file and the folders the reviewer may read beyond root.
func writePrompt(r Request, noShell bool, root, round, work string) (string, []string, error) {
	text, _ := Prompts.ReadFile("prompts/" + r.Mode + ".md")
	prompt := bytes.NewBuffer(text)
	if noShell {
		addendum, _ := Prompts.ReadFile("prompts/claude.md")
		prompt.WriteString("\n")
		prompt.Write(addendum)
	}
	fmt.Fprintf(prompt, "\n## This review\n\nDirectory under review: %s\n", root)
	var dirs []string
	if r.Mode == "round" {
		fmt.Fprintf(prompt, "Round directory: %s\nHandoff: %s/handoff.md\nPatch: %s/changes.patch\n", round, round, round)
		dirs = []string{round}
	} else {
		dir, _ := filepath.Abs(filepath.Dir(r.Plan))
		if real, err := filepath.EvalSymlinks(dir); err == nil {
			dir = real
		}
		fmt.Fprintf(prompt, "Plan: %s/%s\n", dir, filepath.Base(r.Plan))
		dirs = []string{dir}
		if r.Range != "" {
			fmt.Fprintf(prompt, "Diff: %s\n", r.Range)
		}
		if r.Mode == "diff" && noShell {
			patch := work + "/changes.patch"
			if err := writePatch(root, r.Range, patch); err != nil {
				return "", nil, err
			}
			fmt.Fprintf(prompt, "Patch: %s; read it instead of running git\n", patch)
			dirs = append(dirs, work)
		}
	}
	if info, err := os.Stat(root + "/architecture.md"); err == nil && info.Mode().IsRegular() {
		fmt.Fprintf(prompt, "Project notes: read %s/architecture.md before anything else.\n", root)
	}
	if r.Notes != "" {
		fmt.Fprintf(prompt, "\nNotes from the author:\n%s\n", r.Notes)
	}
	if r.Mode == "round" {
		handoff, err := os.ReadFile(round + "/handoff.md")
		if err != nil {
			return "", nil, err
		}
		prompt.WriteString("\n## Handoff\n\n")
		prompt.Write(handoff)
	}
	promptFile := work + "/prompt.md"
	return promptFile, dirs, os.WriteFile(promptFile, prompt.Bytes(), 0644)
}

// writePatch writes the change a reviewer without a shell reads: for
// working-tree the diff against HEAD, each untracked file as a new file and
// the mode summary; for a range its one diff. --no-color, --no-ext-diff and
// --no-textconv keep the user's git config (color.ui, diff.external,
// textconv) out of it.
func writePatch(root, rng, patch string) error {
	// git runs in root and keeps git's own reason in the error; diff
	// --no-index exits 1 when the files differ, which a new file always
	// does, so for it exit 1 with a diff on stdout is success.
	git := func(args ...string) ([]byte, error) {
		if args[0] == "diff" {
			args = append([]string{"diff", "--no-color", "--no-ext-diff", "--no-textconv"}, args[1:]...)
		}
		out, err := register.GitCommand(append([]string{"-C", root}, args...)...).Output()
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			if slices.Contains(args, "--no-index") && exit.ExitCode() == 1 && len(out) > 0 {
				return out, nil
			}
			err = fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, bytes.TrimSpace(exit.Stderr))
		}
		return out, err
	}
	if rng != "working-tree" {
		out, err := git("diff", "--binary", "--summary", rng)
		if err != nil {
			return err
		}
		return os.WriteFile(patch, out, 0644)
	}
	var buf bytes.Buffer
	out, err := git("diff", "HEAD", "--binary")
	if err != nil {
		return err
	}
	buf.Write(out)
	list, err := git("ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return err
	}
	for _, f := range strings.Split(strings.TrimSuffix(string(list), "\x00"), "\x00") {
		if f == "" {
			continue
		}
		out, err := git("diff", "--no-index", "--binary", "--", "/dev/null", f)
		if err != nil {
			return err
		}
		buf.Write(out)
	}
	if out, err = git("diff", "HEAD", "--summary"); err != nil {
		return err
	}
	buf.Write(out)
	return os.WriteFile(patch, buf.Bytes(), 0644)
}

// run runs one attempt of the CLI from root with the prompt on stdin and
// everything it prints in the transcript log, or with stdout in the review
// file when stdout names one.
func run(name string, args []string, root, prompt, stdout, log string) error {
	in, err := os.Open(prompt)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(log)
	if err != nil {
		return err
	}
	defer out.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir, cmd.Stdin, cmd.Stdout, cmd.Stderr = root, in, out, out
	if stdout != "" {
		review, err := os.Create(stdout)
		if err != nil {
			return err
		}
		defer review.Close()
		cmd.Stdout = review
	}
	err = cmd.Run()
	if err != nil && stdout != "" {
		// What a failing CLI printed is transcript, not a review.
		printed, _ := os.ReadFile(stdout)
		out.Write(printed)
		os.Remove(stdout)
	}
	return err
}
