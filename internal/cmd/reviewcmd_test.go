// Layer 2 (tools) runs independent reviews with review, against a fake codex
// on a temporary PATH, in a temporary HOME (codex exec never runs for real):
// every mode passes the read-only flags, the model and effort of its
// settings, and its embedded prompt followed by what this review is about; a
// diff against the working tree and against a range, the plan's path, the
// notes and architecture.md (also found from a subfolder) reach the prompt;
// the environment does not override a setting; missing settings are
// review_not_configured with exit 4 and codex never runs; "at capacity" is
// retried up to three attempts, any other failure is review_failed at once;
// the reviewers of review.order are tried in turn: a codex that reviews is
// never followed by claude, a codex out of credits (an ERROR line) is, with
// a line on stderr and a note naming claude, every run starting with codex
// again, while another codex failure, a claude out of credits, or codex
// alone out of credits fails;
// a malformed line 1 gives counts null and exit 3; round writes prompt,
// transcript and review.md into the round folder, is logged with those paths
// and never the review text, while plan and diff are not logged; a round run
// again removes the earlier review.md, names that, and never returns it;
// adopt sets no review setting, so review still asks for the user's choice
// after it; review.order requires each CLI it lists, and a review setting
// nutshell does not know is refused; a review setting's conflict promises
// no backup; the embedded prompts ask for the counts line, say read-only and
// hold no owner, machine or path text.
// Run go test -run '^TestReview$'.
package cmd

import (
	"bytes"
	"os"
	"os/exec"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Boy1ngChen/nutshell/internal/review"
)

// fakeCodex logs its arguments one per line, each call closed by "---",
// keeps its stdin, fails with "at capacity" once per fake/capacity line,
// out of credits while fake/credits exists and with another error while
// fake/broken exists (both after echoing the prompt, as codex does), writes an empty review while
// fake/silent exists and none while fake/quiet exists, and otherwise writes
// $FAKE_REVIEW (default a clean counts line) to the file after -o.
const fakeReviewCodex = `F=$HOME/fake out= prev=
for a in "$@"; do echo "$a" >> $F/codex.log; [ "$prev" = -o ] && out=$a; prev=$a; done
echo --- >> $F/codex.log
cat > $F/codex.stdin
if [ -s $F/capacity ]; then sed 1d $F/capacity > $F/t; mv $F/t $F/capacity; echo "Model is At Capacity"; exit 1; fi
if [ -e $F/credits ]; then cat $F/codex.stdin; echo "ERROR: Your workspace is out of credits. Ask your workspace owner to refill in order to continue."; exit 1; fi
if [ -e $F/broken ]; then cat $F/codex.stdin; echo "fake codex broke"; exit 1; fi
if [ -e $F/silent ]; then : > "$out"; exit 0; fi
if [ -e $F/quiet ]; then exit 0; fi
printf '%s\n' "${FAKE_REVIEW:-P0=0 P1=0 P2=0 P3=0}" > "$out"
`

// fakeReviewClaude logs its arguments like fakeReviewCodex, its working
// folder and its stdin, copies the changes.patch of each --add-dir folder,
// and prints $FAKE_REVIEW (default a clean counts line).
const fakeReviewClaude = `F=$HOME/fake prev=
: > $F/claude.patch
for a in "$@"; do echo "$a" >> $F/claude.log; [ "$prev" = --add-dir ] && [ -f "$a/changes.patch" ] && cat "$a/changes.patch" >> $F/claude.patch; prev=$a; done
echo --- >> $F/claude.log
pwd > $F/claude.pwd
cat > $F/claude.stdin
printf '%s\n' "${FAKE_REVIEW:-P0=0 P1=0 P2=0 P3=0}"
`

func TestReview(t *testing.T) {
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(path[:strings.LastIndex(path, "/")], 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	read := func(path string) string {
		data, _ := os.ReadFile(path)
		return string(data)
	}
	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	git := func(dir string, args ...string) {
		t.Helper()
		if out, err := exec.Command(gitPath, append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %q: %v: %s", args, err, out)
		}
	}
	var home string
	// fresh starts a HOME with the fake codex and git on PATH, and the
	// review settings set unless bare.
	fresh := func(bare bool) {
		useTempHome(t)
		home = os.Getenv("HOME")
		t.Setenv("TMPDIR", home+"/tmp")
		os.MkdirAll(home+"/tmp", 0755)
		bin := home + "/bin"
		write(bin+"/codex", "#!/bin/sh\n"+fakeReviewCodex)
		os.Chmod(bin+"/codex", 0755)
		write(bin+"/claude", "#!/bin/sh\n"+fakeReviewClaude)
		os.Chmod(bin+"/claude", 0755)
		for _, real := range []string{"sh", "cat", "sed", "mv", "pwd"} {
			found, err := lookReal(real)
			if err != nil {
				t.Fatal(err)
			}
			os.Symlink(found, bin+"/"+real)
		}
		os.Symlink(gitPath, bin+"/git")
		t.Setenv("PATH", bin)
		write(home+"/fake/codex.log", "")
		t.Setenv("FAKE_REVIEW", "")
		pause := review.RetryPause
		review.RetryPause = 0
		t.Cleanup(func() { review.RetryPause = pause })
		if !bare {
			for k, v := range map[string]string{"review.order": "codex", "review.codex.model": "m1", "review.codex.effort": "e1",
				"review.codex.round_model": "m2", "review.codex.round_effort": "e2"} {
				callJSON(t, 0, "setting", "set", k, v)
			}
		}
		t.Chdir(home)
	}
	// calls are the argument lists codex got since the last look.
	calls := func() [][]string {
		var list [][]string
		var one []string
		for _, line := range strings.Split(read(home+"/fake/codex.log"), "\n") {
			if line == "---" {
				list, one = append(list, one), nil
			} else if line != "" {
				one = append(one, line)
			}
		}
		write(home+"/fake/codex.log", "")
		return list
	}
	after := func(args []string, flag string) string {
		for i, a := range args {
			if a == flag && i+1 < len(args) {
				return args[i+1]
			}
		}
		return ""
	}
	prompt := func(mode string) string {
		data, err := review.Prompts.ReadFile("prompts/" + mode + ".md")
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	clean := map[string]any{"P0": 0.0, "P1": 0.0, "P2": 0.0, "P3": 0.0}

	// plan outside git: the read-only flags, --skip-git-repo-check, the
	// settings, the plan prompt and the plan's path; the review on stdout.
	fresh(false)
	write(home+"/work/p.md", "plan\n")
	t.Chdir(home + "/work")
	got := callJSON(t, 0, "review", "plan", "p.md", "round 2: R1-1 fixed")
	if !reflect.DeepEqual(got["counts"], clean) || got["review"] != "P0=0 P1=0 P2=0 P3=0\nReviewer: codex m1, effort e1\n" || got["blocking"] != false ||
		got["changes"] != nil || !reflect.DeepEqual(got["reviewer"], map[string]any{"cli": "codex", "model": "m1", "effort": "e1"}) {
		t.Errorf("plan: %v", got)
	}
	c := calls()
	want := []string{"exec", "--ignore-user-config", "--ephemeral", "--sandbox", "read-only", "--skip-git-repo-check",
		"-m", "m1", "-c", `model_reasoning_effort="e1"`, "-C", home + "/work", "-o"}
	if len(c) != 1 || !reflect.DeepEqual(c[0][:len(want)], want) || c[0][len(c[0])-1] != "-" ||
		!strings.HasPrefix(after(c[0], "-o"), home+"/tmp/nutshell-review.") {
		t.Errorf("plan arguments: %q", c)
	}
	sent := read(home + "/fake/codex.stdin")
	if want := prompt("plan") + "\n## This review\n\nDirectory under review: " + home + "/work\nPlan: " + home + "/work/p.md\n" +
		"\nNotes from the author:\nround 2: R1-1 fixed\n"; sent != want {
		t.Errorf("plan prompt:\n%s", sent)
	}

	// The model comes from the settings only, not from the environment.
	t.Setenv("CODEX_REVIEW_MODEL", "x")
	callJSON(t, 0, "review", "plan", "p.md")
	if c := calls(); len(c) != 1 || after(c[0], "-m") != "m1" {
		t.Errorf("model with CODEX_REVIEW_MODEL set: %q", c)
	}
	t.Setenv("CODEX_REVIEW_MODEL", "")

	// codex skips its config.toml, so the AGENTS.md size limit the user set
	// there is passed on; with none set, codex keeps its default.
	callJSON(t, 0, "setting", "set", "codex.project_doc_max_bytes", "100000")
	callJSON(t, 0, "review", "plan", "p.md")
	if c := calls(); len(c) != 1 || !strings.Contains(strings.Join(c[0], " "), "-c project_doc_max_bytes=100000 -m m1") {
		t.Errorf("plan with codex.project_doc_max_bytes set: %q", c)
	}
	os.Remove(home + "/.codex/config.toml")

	// diff needs a git repository.
	if got := callJSON(t, 1, "review", "diff", "p.md", "working-tree"); got["error"].(map[string]any)["code"] != "invalid_arguments" {
		t.Errorf("diff outside git: %v", got)
	}
	if c := calls(); len(c) != 0 {
		t.Errorf("diff outside git ran codex: %q", c)
	}

	// In a repository: diff against the working tree and against a range;
	// architecture.md at the root is named, also from a subfolder, and
	// without it there is no such line.
	git(home, "init", "-q", "proj")
	write(home+"/proj/sub/p.md", "plan\n")
	t.Chdir(home + "/proj/sub")
	callJSON(t, 0, "review", "diff", "p.md", "working-tree")
	c = calls()
	if len(c) != 1 || after(c[0], "-C") != home+"/proj" || strings.Contains(strings.Join(c[0], " "), "--skip-git-repo-check") ||
		read(home+"/fake/codex.stdin") != prompt("diff")+"\n## This review\n\nDirectory under review: "+home+"/proj\nPlan: "+home+"/proj/sub/p.md\nDiff: working-tree\n" {
		t.Errorf("diff working tree: %q\n%s", c, read(home+"/fake/codex.stdin"))
	}
	write(home+"/proj/architecture.md", "notes\n")
	callJSON(t, 0, "review", "diff", "p.md", "main..HEAD", "look at the retry")
	if stdin := read(home + "/fake/codex.stdin"); !strings.HasSuffix(stdin, "Diff: main..HEAD\nProject notes: read "+home+"/proj/architecture.md before anything else.\n"+
		"\nNotes from the author:\nlook at the retry\n") {
		t.Errorf("diff range with architecture.md:\n%s", stdin)
	}
	callJSON(t, 0, "review", "plan", "p.md")
	if stdin := read(home + "/fake/codex.stdin"); !strings.HasPrefix(stdin, prompt("plan")) || !strings.Contains(stdin, "Project notes: read "+home+"/proj/architecture.md") {
		t.Errorf("plan from a subfolder:\n%s", stdin)
	}
	calls()

	// Without a reviewer: reviewer_not_set, exit 4, telling the agent to ask
	// the user. Without models: review_not_configured, exit 4, naming the
	// settings, and codex does not run; round needs its own two.
	fresh(true)
	write(home+"/p.md", "plan\n")
	got = callJSON(t, 4, "review", "plan", "p.md")
	if e := got["error"].(map[string]any); e["code"] != "reviewer_not_set" || !strings.Contains(e["message"].(string), "ask the user") ||
		!strings.Contains(e["message"].(string), "nutshell setting set review.order") {
		t.Errorf("plan without a reviewer: %v", got)
	}
	callJSON(t, 0, "setting", "set", "review.order", "codex")
	got = callJSON(t, 4, "review", "plan", "p.md")
	if e := got["error"].(map[string]any); e["code"] != "review_not_configured" || !strings.Contains(e["message"].(string), "review.codex.model") {
		t.Errorf("plan without settings: %v", got)
	}
	git(home, "init", "-q", "wt")
	write(home+"/r1/handoff.md", "handoff text\n")
	write(home+"/r1/changes.patch", "patch\n")
	callJSON(t, 0, "setting", "set", "review.codex.model", "m1")
	callJSON(t, 0, "setting", "set", "review.codex.effort", "e1")
	got = callJSON(t, 4, "review", "round", "r1", "wt")
	if e := got["error"].(map[string]any); e["code"] != "review_not_configured" || !strings.Contains(e["message"].(string), "review.codex.round_model") {
		t.Errorf("round without round settings: %v", got)
	}
	if c := calls(); len(c) != 0 {
		t.Errorf("codex ran without settings: %q", c)
	}

	// round: prompt, transcript and review.md in the round folder; the
	// round prompt with its paths and the handoff at the end; the round
	// settings; logged with the paths and not the review.
	fresh(false)
	git(home, "init", "-q", "wt")
	write(home+"/wt/architecture.md", "notes\n")
	write(home+"/r1/handoff.md", "handoff text\n")
	write(home+"/r1/changes.patch", "patch\n")
	t.Setenv("FAKE_REVIEW", "P0=0 P1=1 P2=0 P3=2\nREVIEW-TEXT-MARKER")
	got = callJSON(t, 0, "review", "round", "r1", "wt")
	files := []any{
		map[string]any{"action": "write", "path": home + "/r1/codex/prompt.md"},
		map[string]any{"action": "write", "path": home + "/r1/codex/log-1"},
		map[string]any{"action": "write", "path": home + "/r1/review.md"}}
	if !reflect.DeepEqual(got["counts"], map[string]any{"P0": 0.0, "P1": 1.0, "P2": 0.0, "P3": 2.0}) || got["blocking"] != true ||
		!reflect.DeepEqual(got["changes"], files) || read(home+"/r1/review.md") != "P0=0 P1=1 P2=0 P3=2\nReviewer: codex m2, effort e2\nREVIEW-TEXT-MARKER\n" {
		t.Errorf("round: %v", got)
	}
	c = calls()
	if len(c) != 1 || after(c[0], "-m") != "m2" || !strings.Contains(strings.Join(c[0], " "), `model_reasoning_effort="e2"`) ||
		after(c[0], "-o") != home+"/r1/review.md" || after(c[0], "-C") != home+"/wt" || after(c[0], "--sandbox") != "read-only" {
		t.Errorf("round arguments: %q", c)
	}
	if want := prompt("round") + "\n## This review\n\nDirectory under review: " + home + "/wt\nRound directory: " + home + "/r1\n" +
		"Handoff: " + home + "/r1/handoff.md\nPatch: " + home + "/r1/changes.patch\n" +
		"Project notes: read " + home + "/wt/architecture.md before anything else.\n\n## Handoff\n\nhandoff text\n"; read(home+"/r1/codex/prompt.md") != want ||
		read(home+"/fake/codex.stdin") != want {
		t.Errorf("round prompt:\n%s", read(home+"/r1/codex/prompt.md"))
	}
	callJSON(t, 0, "review", "plan", home+"/r1/handoff.md")
	log := mustJSON(callJSON(t, 0, "log"))
	if strings.Count(log, `"review"`) != 1 || !strings.Contains(log, home+"/r1/review.md") || strings.Contains(log, "REVIEW-TEXT-MARKER") ||
		strings.Contains(log, home+"/r1\"") {
		t.Errorf("log: %s", log)
	}

	// A malformed line 1: counts null, blocking, exit 3, the text kept.
	t.Setenv("FAKE_REVIEW", "hello")
	got = callJSON(t, 3, "review", "round", "r1", "wt")
	if _, ok := got["counts"]; !ok || got["counts"] != nil || got["blocking"] != true || got["review"] != "hello\nReviewer: codex m2, effort e2\n" {
		t.Errorf("malformed line 1: %v", got)
	}
	// Backticks around the counts line and trailing spaces are accepted.
	t.Setenv("FAKE_REVIEW", "`P0=1 P1=0 P2=0 P3=0`  ")
	if got = callJSON(t, 0, "review", "plan", home+"/r1/handoff.md"); got["counts"].(map[string]any)["P0"] != 1.0 || got["blocking"] != true {
		t.Errorf("counts line in backticks: %v", got)
	}
	t.Setenv("FAKE_REVIEW", "")
	calls()

	// A round folder without its handoff, and a worktree that is not one.
	os.Remove(home + "/r1/handoff.md")
	if got = callJSON(t, 1, "review", "round", "r1", "wt"); !strings.Contains(mustJSON(got), "missing or empty: "+home+"/r1/handoff.md") {
		t.Errorf("round without handoff: %v", got)
	}
	write(home+"/r1/handoff.md", "handoff text\n")
	write(home+"/r1/changes.patch", "")
	if got = callJSON(t, 1, "review", "round", "r1", "wt"); !strings.Contains(mustJSON(got), "missing or empty: "+home+"/r1/changes.patch") {
		t.Errorf("round with an empty patch: %v", got)
	}
	write(home+"/r1/changes.patch", "patch\n")
	if got = callJSON(t, 1, "review", "round", "r1", home+"/tmp"); !strings.Contains(mustJSON(got), "not a git worktree") {
		t.Errorf("round outside a worktree: %v", got)
	}
	if c := calls(); len(c) != 0 {
		t.Errorf("codex ran for a bad round: %q", c)
	}

	// "at capacity" is retried, saying so on stderr: once, then success;
	// three times, then a failure. Another failure is not retried.
	var retries bytes.Buffer
	review.Notices = &retries
	write(home+"/fake/capacity", "1\n")
	callJSON(t, 0, "review", "plan", home+"/r1/handoff.md")
	if c := calls(); len(c) != 2 || retries.String() != "codex at capacity (attempt 1); retrying\n" {
		t.Errorf("capacity once: %d calls, %q", len(c), retries.String())
	}
	review.Notices = os.Stderr
	write(home+"/fake/capacity", "1\n2\n3\n")
	got = callJSON(t, 1, "review", "round", "r1", "wt")
	if c := calls(); len(c) != 3 || got["error"].(map[string]any)["code"] != "review_failed" ||
		!strings.Contains(mustJSON(got), "attempt 3") || !strings.Contains(mustJSON(got), "At Capacity") ||
		len(got["changes"].([]any)) != 5 || mustJSON(got["changes"].([]any)[0]) != `{"action":"delete","path":"`+home+`/r1/review.md"}` {
		t.Errorf("capacity three times: %d calls, %v", len(c), got)
	}
	write(home+"/fake/capacity", "")
	write(home+"/fake/broken", "")
	got = callJSON(t, 1, "review", "plan", home+"/r1/handoff.md")
	if c := calls(); len(c) != 1 || got["error"].(map[string]any)["code"] != "review_failed" || !strings.Contains(mustJSON(got), "fake codex broke") {
		t.Errorf("broken codex: %d calls, %v", len(c), got)
	}
	os.Remove(home + "/fake/broken")
	// codex that ends well without a review is a failure.
	write(home+"/fake/silent", "")
	got = callJSON(t, 1, "review", "plan", home+"/r1/handoff.md")
	if c := calls(); len(c) != 1 || !strings.Contains(mustJSON(got), "codex returned no review") {
		t.Errorf("silent codex: %d calls, %v", len(c), got)
	}
	os.Remove(home + "/fake/silent")
	// A round run again in the same folder never returns the earlier
	// review.md as its own, and names its removal.
	write(home+"/fake/quiet", "")
	write(home+"/r1/review.md", "P0=0 P1=0 P2=0 P3=0\nan earlier review\n")
	got = callJSON(t, 1, "review", "round", "r1", "wt")
	if _, err := os.Stat(home + "/r1/review.md"); err == nil || !strings.Contains(mustJSON(got), "codex returned no review") ||
		mustJSON(got["changes"].([]any)[0]) != `{"action":"delete","path":"`+home+`/r1/review.md"}` {
		t.Errorf("round with an earlier review.md: %v", got)
	}
	os.Remove(home + "/fake/quiet")
	// A round folder reached through a link is named by its real path.
	os.Symlink(home+"/r1", home+"/r1link")
	callJSON(t, 0, "review", "round", "r1link", "wt")
	if !strings.Contains(read(home+"/r1/codex/prompt.md"), "Round directory: "+home+"/r1\n") {
		t.Errorf("round through a link:\n%s", read(home+"/r1/codex/prompt.md"))
	}
	calls()

	// claude: the strict read-only flags, an effort outside claude's set
	// refused before the run, the repository root as working folder, the
	// no-shell addendum, and a patch of the working tree, untracked files
	// included, in a fresh folder outside the repository.
	fresh(false)
	for k, v := range map[string]string{"review.order": "claude", "review.claude.model": "m1", "review.claude.effort": "e1",
		"review.claude.round_model": "m2", "review.claude.round_effort": "e2"} {
		callJSON(t, 0, "setting", "set", k, v)
	}
	git(home, "init", "-q", "proj")
	write(home+"/proj/a.txt", "a\n")
	git(home+"/proj", "add", ".")
	git(home+"/proj", "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "c")
	write(home+"/proj/a.txt", "CHANGED-LINE\n")
	write(home+"/proj/p.md", "plan\n")
	write(home+"/proj/new.txt", "PLANTED-UNTRACKED\n")
	t.Chdir(home + "/proj")
	got = callJSON(t, 4, "review", "diff", "p.md", "working-tree")
	if e := got["error"].(map[string]any); e["code"] != "review_not_configured" || !strings.Contains(e["message"].(string), "low, medium, high, xhigh or max") {
		t.Errorf("claude with effort e1: %v", got)
	}
	callJSON(t, 0, "setting", "set", "review.claude.effort", "high")
	got = callJSON(t, 0, "review", "diff", "p.md", "working-tree")
	var claude []string
	for _, line := range strings.Split(read(home+"/fake/claude.log"), "\n") {
		if line != "---" && line != "" {
			claude = append(claude, line)
		}
	}
	strict := []string{"-p", "--model", "m1", "--effort", "high", "--safe-mode", "--tools", "Read,Grep,Glob", "--permission-mode", "plan",
		"--strict-mcp-config", "--no-session-persistence", "--add-dir", home + "/proj", "--add-dir"}
	work := ""
	if len(claude) == len(strict)+1 && reflect.DeepEqual(claude[:len(strict)], strict) {
		work = claude[len(strict)]
	}
	claudeIn := read(home + "/fake/claude.stdin")
	if !strings.HasPrefix(work, home+"/tmp/nutshell-review.") || read(home+"/fake/claude.pwd") != home+"/proj\n" ||
		!strings.HasPrefix(claudeIn, prompt("diff")+"\n"+prompt("claude")) || !strings.Contains(claudeIn, "Patch: "+work+"/changes.patch; read it instead of running git\n") {
		t.Errorf("claude arguments %q, folder %s, prompt:\n%s", claude, read(home+"/fake/claude.pwd"), claudeIn)
	}
	if patch := read(home + "/fake/claude.patch"); !strings.Contains(patch, "+CHANGED-LINE") || !strings.Contains(patch, "+PLANTED-UNTRACKED") ||
		!strings.Contains(patch, "new.txt") {
		t.Errorf("patch:\n%s", patch)
	}
	if _, err := os.Stat(home + "/proj/changes.patch"); err == nil || len(calls()) != 0 ||
		got["review"] != "P0=0 P1=0 P2=0 P3=0\nReviewer: claude m1, effort high, no shell (Read, Grep and Glob only)\n" ||
		!reflect.DeepEqual(got["reviewer"], map[string]any{"cli": "claude", "model": "m1", "effort": "high"}) {
		t.Errorf("claude review: %v", got)
	}
	// The user's color and external diff settings stay out of the patch,
	// for the working tree and for a range.
	write(home+"/bin/extdiff", "#!/bin/sh\necho EXTERNAL-DIFF\n")
	os.Chmod(home+"/bin/extdiff", 0755)
	write(os.Getenv("GIT_CONFIG_GLOBAL"), "[color]\n\tui = always\n[diff]\n\texternal = "+home+"/bin/extdiff\n")
	for _, rng := range []string{"working-tree", "HEAD"} {
		callJSON(t, 0, "review", "diff", "p.md", rng)
		if patch := read(home + "/fake/claude.patch"); !strings.Contains(patch, "+CHANGED-LINE") || strings.Contains(patch, "EXTERNAL-DIFF") ||
			strings.Contains(patch, "\x1b[") {
			t.Errorf("%s patch with the user's diff settings:\n%q", rng, patch)
		}
	}
	os.Remove(os.Getenv("GIT_CONFIG_GLOBAL"))
	// A range is one git diff; round hands claude its round folder.
	write(home+"/fake/claude.log", "")
	callJSON(t, 0, "review", "diff", "p.md", "HEAD")
	if patch := read(home + "/fake/claude.patch"); !strings.Contains(patch, "+CHANGED-LINE") || strings.Contains(patch, "PLANTED-UNTRACKED") {
		t.Errorf("range patch:\n%s", patch)
	}
	callJSON(t, 0, "setting", "set", "review.claude.round_effort", "max")
	write(home+"/r1/handoff.md", "handoff text\n")
	write(home+"/r1/changes.patch", "patch\n")
	write(home+"/fake/claude.log", "")
	got = callJSON(t, 0, "review", "round", home+"/r1", home+"/proj")
	if log := read(home + "/fake/claude.log"); !strings.Contains(log, "--add-dir\n"+home+"/r1\n") || !strings.Contains(log, "--model\nm2\n") ||
		read(home+"/r1/claude/prompt.md") != read(home+"/fake/claude.stdin") || !strings.Contains(read(home+"/r1/review.md"), "Reviewer: claude m2, effort max") {
		t.Errorf("claude round: %v\n%s", got, log)
	}
	// plan gives claude the plan's folder only, and no patch.
	write(home+"/fake/claude.log", "")
	callJSON(t, 0, "review", "plan", "p.md")
	if log := read(home + "/fake/claude.log"); strings.Count(log, "--add-dir\n") != 1 || !strings.Contains(log, "--add-dir\n"+home+"/proj\n") ||
		strings.Contains(read(home+"/fake/claude.stdin"), "Patch: /") {
		t.Errorf("claude plan:\n%s", log)
	}
	// A failing claude leaves what it printed in the transcript, not in
	// review.md.
	t.Setenv("FAKE_REVIEW", "CLAUDE-ERROR-TEXT")
	write(home+"/bin/claude", "#!/bin/sh\n"+fakeReviewClaude+"exit 2\n")
	got = callJSON(t, 1, "review", "round", home+"/r1", home+"/proj")
	if e, _ := got["error"].(map[string]any); e == nil || !strings.Contains(e["message"].(string), "CLAUDE-ERROR-TEXT") ||
		!strings.Contains(read(home+"/r1/claude/log-1"), "CLAUDE-ERROR-TEXT") {
		t.Errorf("failing claude: %v", got)
	}
	if _, err := os.Stat(home + "/r1/review.md"); err == nil {
		t.Errorf("a failing claude left review.md")
	}
	write(home+"/bin/claude", "#!/bin/sh\n"+fakeReviewClaude)
	t.Setenv("FAKE_REVIEW", "")
	// An untracked entry git cannot diff (a nested checkout) fails the
	// review instead of leaving the patch short; git's reason is shown.
	git(home+"/proj", "init", "-q", "sub")
	write(home+"/proj/sub/x.txt", "x\n")
	got = callJSON(t, 1, "review", "diff", "p.md", "working-tree")
	if e, _ := got["error"].(map[string]any); e == nil || !strings.Contains(e["message"].(string), "sub/") {
		t.Errorf("nested checkout: %v", got)
	}
	os.RemoveAll(home + "/proj/sub")
	git(home+"/proj", "init", "-q", "../empty")
	t.Chdir(home + "/empty")
	write(home+"/empty/p.md", "plan\n")
	got = callJSON(t, 1, "review", "diff", "p.md", "working-tree")
	if e, _ := got["error"].(map[string]any); e == nil || !strings.Contains(e["message"].(string), "HEAD") ||
		!strings.Contains(e["message"].(string), "bad revision") && !strings.Contains(e["message"].(string), "unknown revision") {
		t.Errorf("no commit yet: %v", got)
	}
	t.Chdir(home)

	// The order: a codex that reviews is never followed by claude; a codex
	// out of credits (an ERROR line, worded as codex 0.180.0 words it)
	// moves on to claude, says so on stderr and in the note, and names
	// claude as the reviewer, even with "at capacity" in the echoed prompt;
	// the next run starts with codex again.
	fresh(false)
	for k, v := range map[string]string{"review.order": "codex,claude", "review.claude.model": "c1", "review.claude.effort": "high",
		"review.claude.round_model": "c2", "review.claude.round_effort": "max"} {
		callJSON(t, 0, "setting", "set", k, v)
	}
	var notices bytes.Buffer
	review.Notices = &notices
	defer func() { review.Notices = os.Stderr }()
	write(home+"/p.md", "plan\n")
	codexOnly := func(what string, got map[string]any) {
		t.Helper()
		if len(calls()) != 1 || read(home+"/fake/claude.log") != "" || notices.Len() != 0 || got["note"] != nil {
			t.Errorf("%s: claude ran or a switch was noted: %v\n%s", what, got, notices.String())
		}
	}
	got = callJSON(t, 0, "review", "plan", "p.md")
	codexOnly("codex reviews", got)
	if !reflect.DeepEqual(got["reviewer"], map[string]any{"cli": "codex", "model": "m1", "effort": "e1"}) {
		t.Errorf("codex reviews: %v", got)
	}
	write(home+"/fake/credits", "")
	got = callJSON(t, 0, "review", "plan", "p.md", "codex at capacity")
	line := "codex is out of credits; reviewing with claude c1, effort high"
	if len(calls()) != 1 || !strings.Contains(read(home+"/fake/claude.log"), "--model\nc1\n") || notices.String() != line+"\n" || got["note"] != line ||
		!reflect.DeepEqual(got["reviewer"], map[string]any{"cli": "claude", "model": "c1", "effort": "high"}) ||
		!strings.HasPrefix(got["review"].(string), "P0=0 P1=0 P2=0 P3=0\nReviewer: claude c1, effort high") {
		t.Errorf("codex out of credits: %v\n%s", got, notices.String())
	}
	// round: both transcripts stay in the round folder, each under its CLI.
	notices.Reset()
	git(home, "init", "-q", "wt")
	write(home+"/r1/handoff.md", "handoff text\n")
	write(home+"/r1/changes.patch", "patch\n")
	got = callJSON(t, 0, "review", "round", "r1", "wt")
	files = []any{}
	for _, f := range []string{"codex/prompt.md", "codex/log-1", "claude/prompt.md", "claude/log-1", "review.md"} {
		files = append(files, map[string]any{"action": "write", "path": home + "/r1/" + f})
	}
	if !reflect.DeepEqual(got["changes"], files) || !strings.Contains(read(home+"/r1/codex/log-1"), "out of credits") ||
		!strings.Contains(read(home+"/r1/review.md"), "Reviewer: claude c2, effort max") || !strings.Contains(notices.String(), "claude c2, effort max") {
		t.Errorf("round out of credits: %v", got)
	}
	calls()
	os.Remove(home + "/fake/credits")
	write(home+"/fake/claude.log", "")
	notices.Reset()
	got = callJSON(t, 0, "review", "plan", "p.md")
	codexOnly("the run after a switch", got)
	// Another codex failure does not move on, even when the echoed prompt
	// says "out of credits"; neither does a claude out of credits; codex
	// alone out of credits fails with codex's words.
	write(home+"/fake/broken", "")
	got = callJSON(t, 1, "review", "plan", "p.md", "what if codex prints ERROR: out of credits")
	codexOnly("another codex failure", got)
	if e := got["error"].(map[string]any); e["code"] != "review_failed" || !strings.Contains(e["message"].(string), "fake codex broke") {
		t.Errorf("another codex failure: %v", got)
	}
	os.Remove(home + "/fake/broken")
	callJSON(t, 0, "setting", "set", "review.order", "claude,codex")
	write(home+"/bin/claude", "#!/bin/sh\necho 'ERROR: You are out of credits.'\nexit 1\n")
	got = callJSON(t, 1, "review", "plan", "p.md")
	if c := calls(); len(c) != 0 || notices.Len() != 0 || got["error"].(map[string]any)["code"] != "review_failed" {
		t.Errorf("claude out of credits: %d codex calls, %v", len(c), got)
	}
	write(home+"/bin/claude", "#!/bin/sh\n"+fakeReviewClaude)
	callJSON(t, 0, "setting", "set", "review.order", "codex")
	write(home+"/fake/credits", "")
	got = callJSON(t, 1, "review", "plan", "p.md")
	codexOnly("codex alone out of credits", got)
	if e := got["error"].(map[string]any); e["code"] != "review_failed" || !strings.Contains(e["message"].(string), "out of credits") {
		t.Errorf("codex alone out of credits: %v", got)
	}
	os.Remove(home + "/fake/credits")

	// adopt sets no review setting, so after it review still asks the
	// agent to have the user choose a reviewer.
	fresh(true)
	write(home+"/p.md", "plan\n")
	got = callJSON(t, 0, "adopt")
	if _, has := got["adopt"].(map[string]any)["settings"]; has || strings.Contains(mustJSON(got["changes"]), `"set"`) {
		t.Errorf("adopt reports review settings: %v", got)
	}
	if got = callJSON(t, 4, "review", "plan", "p.md"); got["error"].(map[string]any)["code"] != "reviewer_not_set" {
		t.Errorf("review after adopt: %v", got)
	}
	// A review setting set otherwise is a conflict whose reason promises
	// no backup, since nutshell's own settings file gets none.
	fresh(true)
	callJSON(t, 0, "setting", "set", "review.codex.model", "m1")
	stdin = strings.NewReader(`{"settings": {"review.codex.model": "other"}, "codex_rules": []}`)
	got = callJSON(t, 3, "setting", "apply")
	stdin = os.Stdin
	if c := got["conflicts"].([]any); len(c) != 1 || c[0].(map[string]any)["reason"] != "set to another value; use --replace to change it" {
		t.Errorf("review setting conflict: %v", got)
	}
	// The order holds codex and claude; setting it reminds the agent that
	// each CLI needs its own models, and every CLI it lists becomes a
	// program the setting section requires. A review setting nutshell does
	// not know is refused.
	os.Remove(os.Getenv("XDG_STATE_HOME") + "/nutshell/settings.json")
	if got := callJSON(t, 1, "setting", "set", "review.order", "gemini"); !strings.Contains(mustJSON(got), "review.order takes reviewers to try in turn") {
		t.Errorf("unknown reviewer: %v", got)
	}
	got = callJSON(t, 0, "setting", "set", "review.order", "codex,claude")
	if note, _ := got["note"].(string); got["status"] != "changed" || !strings.Contains(note, "each CLI of the order needs review.<cli>.model") {
		t.Errorf("set order: %v", got)
	}
	if got := callJSON(t, 1, "setting", "set", "review.colour", "codex"); !strings.Contains(mustJSON(got), "is not a setting nutshell manages") {
		t.Errorf("unknown review setting: %v", got)
	}
	manifest := home + "/nutshell.json"
	os.Remove(home + "/bin/claude")
	writeManifest(t, manifest, `{"tool":"setting","section":{"settings":{"review.order":["codex","claude"]},"codex_rules":[]}}`)
	if byTool, _ := plan(t, manifest); byTool["setting"].State != "blocked" || mustJSON(byTool["setting"].BlockedBy) != `["need"]` {
		t.Errorf("reviewer CLI missing: %+v", byTool["setting"])
	}
	writeManifest(t, manifest, `{"tool":"setting","section":{"settings":{"review.order":["codex"]},"codex_rules":[]}}`)
	if byTool, _ := plan(t, manifest); byTool["setting"].State == "blocked" {
		t.Errorf("reviewer CLI on PATH: %+v", byTool["setting"])
	}

	// Bad arguments.
	for _, args := range [][]string{{}, {"plan"}, {"plan", "a", "b", "c"}, {"diff", "p.md"}, {"diff", "a", "b", "c", "d"}, {"round", "r1"},
		{"round", "a", "b", "c"}, {"frob", "x"}} {
		if got := callJSON(t, 1, append([]string{"review"}, args...)...); got["error"].(map[string]any)["code"] != "invalid_arguments" {
			t.Errorf("%q: %v", args, got)
		}
	}
	if got := callJSON(t, 1, "review", "plan", home+"/absent.md"); !strings.Contains(mustJSON(got), "plan not found") {
		t.Errorf("absent plan: %v", got)
	}

	// The card.
	cards := callJSON(t, 0, "tools")["tools"].([]any)
	i := slices.IndexFunc(cards, func(c any) bool { return c.(map[string]any)["name"] == "review" })
	if c := mustJSON(cards[max(i, 0)]); i < 0 || c != `{"commands":[{"args":["plan"],"effect":"read","idempotent":true},{"args":["diff"],"effect":"read","idempotent":true},`+
		`{"args":["round"],"effect":"write","idempotent":true}],"kind":"tool","level":1,"name":"review","needs":[],"requires":[],`+
		`"summary":"Have a separate, read-only reviewer CLI (review.order: codex, claude, tried in turn) review a plan, a diff or one Orca round and report P0 to P3 counts"}` {
		t.Errorf("card: %s", c)
	}

	// The embedded prompts are the reviewer's contract and hold nothing of
	// one owner or machine.
	if text := prompt("claude"); !strings.Contains(text, "Unverified (no shell):") || !strings.Contains(text, "Read, Grep and Glob") {
		t.Errorf("the claude addendum lacks the Unverified list or the tools:\n%s", text)
	}
	for _, mode := range []string{"plan", "diff", "round", "claude"} {
		text := prompt(mode)
		if mode != "claude" && (!strings.Contains(text, "P0=<n> P1=<n> P2=<n> P3=<n>") || !strings.Contains(text, "read-only")) {
			t.Errorf("%s prompt lacks the counts line or read-only", mode)
		}
		// Home paths, addresses, e-mails and GitHub owners of any machine.
		if found := starterProblems(text); len(found) > 0 {
			t.Errorf("%s prompt holds %q", mode, found)
		}
	}
}
