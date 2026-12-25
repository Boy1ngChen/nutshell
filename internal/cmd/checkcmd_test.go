// Layer 3 (the agent's view) runs check and exam the way an agent does, in a
// temporary HOME with temporary repositories and fake external checks.
// TestCheckBuiltins: rules-agree and no-ai-material pass on a good fixture
// and report a finding with a fix on a broken one, the fix of no-ai-material
// makes it pass, agents the rules section does not list are not looked at,
// a HOME nutshell cannot use is a finding, and run outside a repository or
// with no agents they do not apply. TestCheckInPlace: skills-in-place
// finds a bundled skill not linked into an agent's skill folder and a
// managed skill link that is missing, replaced or leads to no skill;
// agent-work-in-place finds no recorded work folder or a fixed folder gone;
// each passes once the tool that made the thing runs again, and check runs
// both. TestCheckExternal: registered checks that pass, fail, do not apply, print
// malformed output, exit non-zero, run too long, declare no command nutshell
// can call or cannot describe themselves show up the same way in check and in
// exam; each gets only the arguments its card declares; a tools source that
// cannot be read fails check. TestExam: exam lists a setting section's
// state (to-do, conflict) without failing on it, since settings are the
// user's choice; it fails on a pending manual entry and on a conflict the
// agent kept, and passes once the manifest or the machine is fixed.
// TestExamLogin: right after a login clears a pending register entry, exam
// still fails until the clone is applied. TestCheckKeepAIFilesOut: with
// project.keep_ai_files_out off, as it is until set, check, exam and project
// adopt leave committed AI material alone while no-ai-material on its own
// still finds it; carried on by a manifest's setting section, all three act
// on it.
// Run go test -run '^TestCheck|^TestExam'.
package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Boy1ngChen/nutshell/internal/check"
)

type checkRun struct {
	Check      string
	Args       []string
	OK         bool
	Applicable bool
	Findings   []check.Finding
}

type checked struct {
	OK       *bool
	Checks   []checkRun
	Sections []planned
	Skipped  []skippedSource
	Error    map[string]any
	exit     int
	raw      string
}

// checkCall runs nutshell with args (check or exam) and decodes what it
// printed.
func checkCall(t *testing.T, args ...string) checked {
	t.Helper()
	var out bytes.Buffer
	exit := run(args, &out)
	var c checked
	if err := json.Unmarshal(out.Bytes(), &c); err != nil {
		t.Fatalf("%q printed %s: %v", args, out.String(), err)
	}
	c.exit, c.raw = exit, out.String()
	return c
}

// passed is true when c printed ok: true and exited 0, false when it printed
// ok: false and exited 1 with no error object; anything else fails the test.
func passed(t *testing.T, c checked) bool {
	t.Helper()
	switch {
	case c.Error != nil || c.OK == nil:
		t.Fatalf("no verdict: %s", c.raw)
	case *c.OK && c.exit == 0:
		return true
	case !*c.OK && c.exit == 1:
		return false
	}
	t.Fatalf("ok and exit code disagree: exit %d %s", c.exit, c.raw)
	return false
}

// byCheck groups the runs of c by check name.
func byCheck(c checked) map[string][]checkRun {
	runs := map[string][]checkRun{}
	for _, r := range c.Checks {
		runs[r.Check] = append(runs[r.Check], r)
	}
	return runs
}

// standardFiles gives the current HOME the bundled skills and a work folder,
// which skills-in-place and agent-work-in-place look for.
func standardFiles(t *testing.T) {
	t.Helper()
	callJSON(t, 0, "skill", "bundled")
	callJSON(t, 0, "workdir", "init", "~/agent-work")
}

// writeCheck puts nutshell-<name>, a check whose card declares commands and
// which runs body, into dir; each call's arguments go to $HOME/<name>.calls.
func writeCheck(t *testing.T, dir, name, commands, body string) {
	t.Helper()
	card := `{"name":"` + name + `","level":1,"summary":"fake check","kind":"check","commands":` + commands + `,"needs":[],"requires":[]}`
	writeFile(t, dir+"/nutshell-"+name, "#!/bin/sh\n[ \"$1\" = describe ] && { echo '"+card+"'; exit 0; }\n"+
		"echo \"$*\" >> \"$HOME/"+name+".calls\"\n"+body+"\n")
	if err := os.Chmod(dir+"/nutshell-"+name, 0755); err != nil {
		t.Fatal(err)
	}
}

const (
	readNoWords  = `[{"args":[],"effect":"read","idempotent":true}]`
	readRepo     = `[{"args":["--repo"],"effect":"read","idempotent":true}]`
	readAgents   = `[{"args":["--agents"],"effect":"read","idempotent":true}]`
	passBody     = `echo '{"ok":true,"applicable":true,"findings":[]}'`
	notApplyBody = `echo '{"ok":true,"applicable":false,"findings":[]}'`
	failBody     = `echo '{"ok":false,"applicable":true,"findings":[{"what":"the bell is off","where":"~/bell","fix":"turn it on"}]}'`
)

func TestCheckBuiltins(t *testing.T) {
	useTempHome(t)
	home := os.Getenv("HOME")
	t.Chdir(t.TempDir())
	agree := func(agents string) map[string]any {
		t.Helper()
		return callJSON(t, 0, "rules-agree", "--agents", agents)
	}
	findings := func(got map[string]any) string {
		var parts []string
		for _, f := range got["findings"].([]any) {
			f := f.(map[string]any)
			parts = append(parts, fmt.Sprint(f["where"], ": ", f["what"], " -> ", f["fix"]))
		}
		return strings.Join(parts, "\n")
	}

	// rules-agree: claude and codex lead to the same file; agy, not listed,
	// is not looked at.
	writeFile(t, home+"/setup/rules/global.md", "# rules\n")
	writeFile(t, home+"/other.md", "# other\n")
	os.MkdirAll(home+"/.claude", 0755)
	os.MkdirAll(home+"/.codex", 0755)
	os.Symlink(home+"/setup/rules/global.md", home+"/.claude/CLAUDE.md")
	os.Symlink(home+"/setup/rules/global.md", home+"/.codex/AGENTS.md")
	if got := agree("claude,codex"); got["ok"] != true || got["applicable"] != true || len(got["findings"].([]any)) != 0 {
		t.Errorf("good rules: %v", got)
	}
	if got := agree(""); got["ok"] != true || got["applicable"] != false {
		t.Errorf("no agents: %v", got)
	}
	t.Setenv("HOME", "relative")
	if got := agree("claude"); got["ok"] != false || findings(got) != "HOME: HOME is not an absolute path to a folder -> set HOME to your home folder" {
		t.Errorf("no home: %v", got)
	}
	t.Setenv("HOME", home)
	os.Remove(home + "/.codex/AGENTS.md")
	os.Symlink(home+"/other.md", home+"/.codex/AGENTS.md")
	if got := agree("claude,codex"); got["ok"] != false || got["applicable"] != true ||
		findings(got) != "~/.codex/AGENTS.md: ~/.codex/AGENTS.md leads to "+home+"/other.md, while claude's leads to "+home+
			"/setup/rules/global.md -> run nutshell rules apply --manifest <file> (add --replace to move a file of your own to a backup)" {
		t.Errorf("rules that disagree: %v", got)
	}
	os.Remove(home + "/.codex/AGENTS.md")
	os.Symlink(home+"/gone.md", home+"/.codex/AGENTS.md")
	os.Remove(home + "/.claude/CLAUDE.md")
	writeFile(t, home+"/.claude/CLAUDE.md", "mine\n")
	if got := findings(agree("claude,codex,bob")); !strings.Contains(got, "~/.claude/CLAUDE.md: ~/.claude/CLAUDE.md is not a link -> run nutshell rules apply") ||
		!strings.Contains(got, "~/.codex/AGENTS.md: ~/.codex/AGENTS.md is a link to nothing -> run nutshell rules apply") ||
		!strings.Contains(got, "bob: bob is not an agent nutshell knows (claude, codex, agy) -> remove it from the rules section") {
		t.Errorf("broken rules: %s", got)
	}

	// no-ai-material: a clean repository passes, from its root or below;
	// one that tracks AI material gets one finding per file or folder, whose
	// fix turns on project.keep_ai_files_out, off here, before project adopt;
	// running each fix makes it pass. Untracked AI material is no finding.
	repo := t.TempDir()
	gitRun(t, "init", "-q", repo)
	writeFile(t, repo+"/README.md", "# r\n")
	writeFile(t, repo+"/sub/main.go", "package sub\n")
	commit := func() {
		gitRun(t, "-C", repo, "add", ".")
		gitRun(t, "-C", repo, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "c")
	}
	commit()
	writeFile(t, repo+"/AGENTS.override.md", "untracked\n")
	for _, at := range []string{repo, repo + "/sub"} {
		if got := callJSON(t, 0, "no-ai-material", "--repo", at); got["ok"] != true || got["applicable"] != true || len(got["findings"].([]any)) != 0 {
			t.Errorf("clean repository at %s: %v", at, got)
		}
	}
	os.Remove(repo + "/AGENTS.override.md")
	writeFile(t, repo+"/CLAUDE.md", "x\n")
	writeFile(t, repo+"/.claude/settings.json", "{}\n")
	writeFile(t, repo+"/.claude/agents/a.md", "a\n")
	writeFile(t, repo+"/sub/GEMINI.md", "g\n")
	commit()
	got := callJSON(t, 0, "no-ai-material", "--repo", repo+"/sub")
	top, _ := exec.Command("git", "-C", repo, "rev-parse", "--show-toplevel").Output()
	root := strings.TrimSpace(string(top))
	want := strings.Join([]string{
		root + "/.claude/: .claude/ is tracked by git -> run git -C " + root + " rm -r --cached -- .claude/, then nutshell setting set project.keep_ai_files_out true and nutshell project adopt " + root + " to keep it out",
		root + "/CLAUDE.md: CLAUDE.md is tracked by git -> run git -C " + root + " rm -r --cached -- CLAUDE.md, then nutshell setting set project.keep_ai_files_out true and nutshell project adopt " + root + " to keep it out",
		root + "/sub/GEMINI.md: sub/GEMINI.md is tracked by git -> run git -C " + root + " rm -r --cached -- sub/GEMINI.md, then nutshell setting set project.keep_ai_files_out true and nutshell project adopt " + root + " to keep it out",
	}, "\n")
	if got["ok"] != false || got["applicable"] != true || findings(got) != want {
		t.Errorf("repository with AI material:\n%s\nwant\n%s", findings(got), want)
	}
	for _, path := range []string{".claude/", "CLAUDE.md", "sub/GEMINI.md"} {
		gitRun(t, "-C", root, "rm", "-q", "-r", "--cached", "--", path)
	}
	gitRun(t, "-C", repo, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "out")
	if got := callJSON(t, 0, "no-ai-material", "--repo", repo); got["ok"] != true || len(got["findings"].([]any)) != 0 {
		t.Errorf("after the fixes: %v", got)
	}

	// Outside a repository, given or as the working folder, it does not
	// apply; check runs every built-in with what its card declares.
	outside := t.TempDir()
	if got := callJSON(t, 0, "no-ai-material", "--repo", outside); got["ok"] != true || got["applicable"] != false {
		t.Errorf("outside a repository: %v", got)
	}
	if got := callJSON(t, 0, "no-ai-material"); got["applicable"] != false {
		t.Errorf("working folder outside a repository: %v", got)
	}
	standardFiles(t)
	c := checkCall(t, "check")
	if !passed(t, c) || fmt.Sprint(c.Checks) != "[{rules-agree [--agents ] true false []} {no-ai-material [--repo .] true false []} "+
		"{skills-in-place [] true true []} {agent-work-in-place [] true true []}]" {
		t.Errorf("check outside a repository: %s", c.raw)
	}
	for _, args := range [][]string{{"rules-agree", "--repo", "x"}, {"no-ai-material", "--agents", "claude"}, {"no-ai-material", "x"},
		{"check", "x"}, {"check", "--agents", "claude"}, {"exam", "--manifest"}} {
		if got := callJSON(t, 1, args...); got["error"].(map[string]any)["code"] != "invalid_arguments" {
			t.Errorf("%q: %v", args, got)
		}
	}
	if got := callJSON(t, 1, "exam"); got["error"].(map[string]any)["code"] != "no_manifest" {
		t.Errorf("exam without a manifest: %v", got)
	}
}

func TestCheckInPlace(t *testing.T) {
	useTempHome(t)
	home := os.Getenv("HOME")
	t.Chdir(t.TempDir())
	findings := func(name string) string {
		t.Helper()
		got := callJSON(t, 0, name)
		if got["applicable"] != true || (got["ok"] == true) != (len(got["findings"].([]any)) == 0) {
			t.Errorf("%s: %v", name, got)
		}
		var parts []string
		for _, f := range got["findings"].([]any) {
			f := f.(map[string]any)
			parts = append(parts, fmt.Sprint(f["where"], ": ", f["what"], " -> ", f["fix"]))
		}
		return strings.Join(parts, "\n")
	}

	// A fresh home has neither the bundled skills nor a work folder.
	if got := findings("skills-in-place"); !strings.Contains(got, "~/.claude/skills/nutshell: ~/.claude/skills/nutshell is not linked to the bundled skill nutshell -> run nutshell skill bundled") {
		t.Errorf("fresh home, skills:\n%s", got)
	}
	if got := findings("agent-work-in-place"); got != "nutshell's state: no agent-work folder is recorded -> run nutshell workdir init <path>" {
		t.Errorf("fresh home, agent-work:\n%s", got)
	}
	callJSON(t, 0, "skill", "bundled")
	callJSON(t, 0, "workdir", "init", "~/agent-work")
	for _, name := range []string{"skills-in-place", "agent-work-in-place"} {
		if got := findings(name); got != "" {
			t.Errorf("%s after setup:\n%s", name, got)
		}
	}

	// A fixed folder gone, or a bundled skill's link gone, is a finding
	// until the tool that made it runs again.
	os.Remove(home + "/agent-work/plans")
	if got := findings("agent-work-in-place"); got != home+"/agent-work/plans: "+home+"/agent-work/plans is not a folder -> run nutshell workdir init "+home+"/agent-work" {
		t.Errorf("a fixed folder gone:\n%s", got)
	}
	callJSON(t, 0, "workdir", "init", "~/agent-work")
	os.Remove(home + "/.agents/skills/nutshell-make-tool")
	if got := findings("skills-in-place"); got != "~/.agents/skills/nutshell-make-tool: ~/.agents/skills/nutshell-make-tool is not linked to the bundled skill nutshell-make-tool -> run nutshell skill bundled" {
		t.Errorf("a bundled link gone:\n%s", got)
	}
	callJSON(t, 0, "skill", "bundled")

	// A managed skill link that is missing, replaced or leads to no skill
	// is a finding.
	setup := t.TempDir()
	writeFile(t, setup+"/skills/alpha/SKILL.md", "# alpha\n")
	callJSON(t, 0, "register", "setup", "--kind", "content", "--path", setup)
	callJSON(t, 0, "skill", "add", "--source", "setup", "--path", "skills/alpha")
	if got := findings("skills-in-place"); got != "" {
		t.Errorf("a managed skill:\n%s", got)
	}
	add := "nutshell skill add --source setup --path skills/alpha"
	os.Remove(home + "/.claude/skills/alpha")
	if got := findings("skills-in-place"); got != "~/.claude/skills/alpha: the link to the skill alpha from setup is missing -> run "+add+
		" to link it again, or nutshell skill remove alpha to take the skill away everywhere" {
		t.Errorf("a managed link gone:\n%s", got)
	}
	callJSON(t, 0, "skill", "add", "--source", "setup", "--path", "skills/alpha")
	os.Remove(home + "/.claude/skills/alpha")
	writeFile(t, home+"/.claude/skills/alpha/SKILL.md", "mine\n")
	if got := findings("skills-in-place"); got != "~/.claude/skills/alpha: something else is in place of the link to the skill alpha from setup -> run "+
		add+" --replace to link it again (what is there moves to a backup), or move what is there away and run "+add {
		t.Errorf("a managed link replaced:\n%s", got)
	}
	callJSON(t, 0, "skill", "add", "--source", "setup", "--path", "skills/alpha", "--replace")
	if got := findings("skills-in-place"); got != "" {
		t.Errorf("after --replace:\n%s", got)
	}
	os.RemoveAll(setup + "/skills/alpha")
	if got := findings("skills-in-place"); !strings.Contains(got, "~/.claude/skills/alpha: the link to the skill alpha from setup leads to no SKILL.md -> "+
		"delete ~/.claude/skills/alpha, then run nutshell skill remove alpha to forget it") {
		t.Errorf("a managed link to a folder that is gone:\n%s", got)
	}
	for _, f := range []string{".claude/skills", ".agents/skills", ".gemini/config/skills"} {
		os.Remove(home + "/" + f + "/alpha")
	}
	callJSON(t, 0, "skill", "remove", "alpha")
	if got := findings("skills-in-place"); got != "" {
		t.Errorf("after the links are deleted and forgotten:\n%s", got)
	}

	// A skill of the user's own under a bundled skill's name is left to the
	// user, as skill bundled leaves it.
	os.Remove(home + "/.gemini/config/skills/nutshell")
	writeFile(t, home+"/.gemini/config/skills/nutshell/SKILL.md", "my own\n")
	if got := findings("skills-in-place"); got != "" {
		t.Errorf("the user's own skill under a bundled name:\n%s", got)
	}
	os.Remove(home + "/agent-work/notes")

	// check runs both, once each.
	c := checkCall(t, "check")
	if runs := byCheck(c); passed(t, c) || len(runs["skills-in-place"]) != 1 || !runs["skills-in-place"][0].OK ||
		len(runs["agent-work-in-place"]) != 1 || runs["agent-work-in-place"][0].OK {
		t.Errorf("check: %s", c.raw)
	}
	for _, args := range [][]string{{"skills-in-place", "x"}, {"agent-work-in-place", "--repo", "x"}} {
		if got := callJSON(t, 1, args...); got["error"].(map[string]any)["code"] != "invalid_arguments" {
			t.Errorf("%q: %v", args, got)
		}
	}
}

func TestCheckExternal(t *testing.T) {
	useTempHome(t)
	walkPath(t, "curl")
	fakeHome(t)
	standardFiles(t)
	home := os.Getenv("HOME")
	t.Chdir(t.TempDir())
	saved := check.Timeout
	check.Timeout = 300 * time.Millisecond
	defer func() { check.Timeout = saved }()

	// The manifest's rules section lists claude and codex, already linked.
	setup := t.TempDir()
	writeFile(t, setup+"/rules/global.md", "# rules\n")
	callJSON(t, 0, "register", "setup", "--kind", "content", "--path", setup)
	manifest := t.TempDir() + "/nutshell.json"
	writeManifest(t, manifest, `{"tool":"rules","section":{"source":"setup","path":"rules/global.md","agents":["claude","codex"]}}`)
	agent(t, manifest)
	repoA, repoB := t.TempDir(), t.TempDir()

	// both runs check and exam with the same repositories and returns the
	// runs of the external checks, which must be the same in both, and the
	// verdict both agree on.
	both := func() (bool, map[string][]checkRun) {
		t.Helper()
		c := checkCall(t, "check", "--manifest", manifest, "--repo", repoA, "--repo", repoB)
		e := checkCall(t, "exam", "--manifest", manifest, "--repo", repoA, "--repo", repoB)
		if !reflect.DeepEqual(c.Checks, e.Checks) || len(e.Sections) != 1 || e.Sections[0].State != "done" {
			t.Fatalf("check and exam differ:\n%s\n%s", c.raw, e.raw)
		}
		ok := passed(t, c)
		if passed(t, e) != ok {
			t.Fatalf("check and exam disagree:\n%s\n%s", c.raw, e.raw)
		}
		runs := byCheck(c)
		if fmt.Sprint(runs["rules-agree"]) != "[{rules-agree [--agents claude,codex] true true []}]" {
			t.Errorf("rules-agree: %v", runs["rules-agree"])
		}
		return ok, runs
	}

	// Checks that pass or do not apply pass, also one that did not pass where
	// it does not apply, each called once per way its
	// card declares, with only those arguments.
	good := t.TempDir()
	writeCheck(t, good, "plain", readNoWords, passBody)
	writeCheck(t, good, "perrepo", readRepo, passBody)
	writeCheck(t, good, "agents", readAgents, notApplyBody)
	writeCheck(t, good, "elsewhere", readNoWords, `echo '{"ok":false,"applicable":false,"findings":[]}'`)
	writeCheck(t, good, "twoways", `[{"args":[],"effect":"read","idempotent":true},{"args":["--repo"],"effect":"read","idempotent":true}]`, passBody)
	writeCheck(t, good, "rules-agree", readNoWords, failBody)
	callJSON(t, 0, "register", "good", "--kind", "tools", "--path", good)
	ok, runs := both()
	if !ok || fmt.Sprint(runs["plain"]) != "[{plain [] true true []}]" ||
		fmt.Sprint(runs["perrepo"]) != fmt.Sprintf("[{perrepo [--repo %s] true true []} {perrepo [--repo %s] true true []}]", repoA, repoB) ||
		fmt.Sprint(runs["agents"]) != "[{agents [--agents claude,codex] true false []}]" || len(runs["twoways"]) != 3 ||
		fmt.Sprint(runs["elsewhere"]) != "[{elsewhere [] false false []}]" {
		t.Errorf("good checks: %v", runs)
	}
	for name, want := range map[string]string{
		"plain":   "\n\n",
		"perrepo": "--repo " + repoA + "\n--repo " + repoB + "\n--repo " + repoA + "\n--repo " + repoB + "\n",
		"agents":  "--agents claude,codex\n--agents claude,codex\n",
	} {
		if got := readFile(home + "/" + name + ".calls"); got != want {
			t.Errorf("%s was called with %q, want %q", name, got, want)
		}
	}
	if _, err := os.Stat(home + "/rules-agree.calls"); !os.IsNotExist(err) {
		t.Error("an external check named like a built-in ran")
	}

	// A failing check fails both, with its own finding.
	bad := t.TempDir()
	writeCheck(t, bad, "bell", readNoWords, failBody)
	callJSON(t, 0, "register", "bad", "--kind", "tools", "--path", bad)
	if ok, runs := both(); ok || fmt.Sprint(runs["bell"]) != "[{bell [] false true [{the bell is off ~/bell turn it on}]}]" {
		t.Errorf("failing check: %v", runs["bell"])
	}
	callJSON(t, 0, "unregister", "bad")

	// A check that is itself broken fails both with a finding against it.
	odd := t.TempDir()
	for name, spec := range map[string][2]string{
		"garbled": {readNoWords, `echo 'not json'`},
		"partial": {readNoWords, `echo '{"ok":true,"applicable":true}'`},
		"twice":   {readNoWords, passBody + "; " + passBody},
		"exits":   {readNoWords, passBody + "; exit 2"},
		"slow":    {readNoWords, "while :; do :; done"},
		"nocall":  {`[{"args":["show"],"effect":"read","idempotent":true}]`, passBody},
		"writes":  {`[{"args":[],"effect":"write","idempotent":true}]`, passBody},
	} {
		writeCheck(t, odd, name, spec[0], spec[1])
	}
	writeFile(t, odd+"/nutshell-mute", "#!/bin/sh\nexit 1\n")
	os.Chmod(odd+"/nutshell-mute", 0755)
	callJSON(t, 0, "register", "odd", "--kind", "tools", "--path", odd)
	ok, runs = both()
	for name, what := range map[string]string{
		"garbled": `printed no {"ok", "applicable", "findings"} object`,
		"partial": `printed no {"ok", "applicable", "findings"} object`,
		"twice":   `printed no {"ok", "applicable", "findings"} object`,
		"exits":   "exited 2",
		"slow":    "did not finish within 300ms",
		"nocall":  "declares no read command nutshell can call (no words, --repo or --agents)",
		"writes":  "declares no read command nutshell can call (no words, --repo or --agents)",
		"mute":    "could not describe itself (exit status 1), so nutshell cannot tell whether it is a check",
	} {
		path := odd + "/nutshell-" + name
		want := fmt.Sprint([]checkRun{{name, []string{}, false, true, []check.Finding{{What: "the check " + name + " " + what, Where: path, Fix: "fix or remove " + path}}}})
		if fmt.Sprint(runs[name]) != want {
			t.Errorf("%s: %v, want %v", name, runs[name], want)
		}
	}
	if ok {
		t.Error("broken checks passed")
	}
	for _, name := range []string{"nocall", "writes"} {
		if _, err := os.Stat(home + "/" + name + ".calls"); !os.IsNotExist(err) {
			t.Errorf("%s ran", name)
		}
	}
	callJSON(t, 0, "unregister", "odd")

	// A tools source that cannot be read fails check, listed under skipped.
	gone := t.TempDir() + "/gone"
	os.MkdirAll(gone, 0755)
	callJSON(t, 0, "register", "gone", "--kind", "tools", "--path", gone)
	os.Remove(gone)
	c := checkCall(t, "check", "--manifest", manifest)
	if passed(t, c) || len(c.Skipped) != 1 || c.Skipped[0].Name != "gone" {
		t.Errorf("unreadable source: %s", c.raw)
	}
	callJSON(t, 0, "unregister", "gone")
	if ok, _ := both(); !ok {
		t.Error("check fails after the broken sources are gone")
	}
	// check and exam are reads: no log line.
	if log := readFile(os.Getenv("XDG_STATE_HOME") + "/nutshell/log.jsonl"); strings.Contains(log, `"tool":"check"`) || strings.Contains(log, `"tool":"exam"`) {
		t.Errorf("log: %s", log)
	}
}

func TestExam(t *testing.T) {
	useTempHome(t)
	walkPath(t, "claude", "codex", "curl")
	fakeHome(t)
	standardFiles(t)
	home := os.Getenv("HOME")
	t.Chdir(t.TempDir())
	exam := func(manifest string) (bool, string) {
		t.Helper()
		e := checkCall(t, "exam", "--manifest", manifest)
		var parts []string
		for _, s := range e.Sections {
			parts = append(parts, s.Tool+":"+s.State)
		}
		return passed(t, e), strings.Join(parts, " ")
	}

	// Settings are the user's choice, set by preference: exam lists a
	// setting section's state but does not fail on it.
	manifest := t.TempDir() + "/nutshell.json"
	writeManifest(t, manifest, `{"tool":"setting","section":{"settings":{"codex.model":"gpt-a"},"codex_rules":[]}}`)
	if ok, got := exam(manifest); !ok || got != "setting:to-do" {
		t.Errorf("before apply: %v %s", ok, got)
	}
	agent(t, manifest)
	if ok, got := exam(manifest); !ok || got != "setting:done" {
		t.Errorf("after apply: %v %s", ok, got)
	}
	callJSON(t, 0, "setting", "set", "codex.model", "gpt-b")
	e := checkCall(t, "exam", "--manifest", manifest)
	if !passed(t, e) || !check.OK(toReports(e.Checks)) || e.Sections[0].State != "conflict" {
		t.Errorf("changed setting: %s", e.raw)
	}

	// Plugins and programs are the user's choice too: a plugin to do and
	// a missing program left to the user pass exam and are listed; a section of
	// another tool left to do in the same manifest still fails it.
	plugin := `{"tool":"plugin","section":{"plugins":[{"agent":"codex","marketplace":{"name":"m","source":"o/m"},"id":"p@m","enabled":true}]}}`
	writeManifest(t, manifest, `{"tool":"need","section":{"programs":["gemini"]}}`, plugin)
	if ok, got := exam(manifest); !ok || got != "need:pending plugin:to-do" {
		t.Errorf("plugin and need: %v %s", ok, got)
	}
	workdir := `{"tool":"workdir","section":{"path":"~/other-work"}}`
	writeManifest(t, manifest, `{"tool":"need","section":{"programs":["gemini"]}}`, plugin, workdir)
	if ok, got := exam(manifest); ok || got != "need:pending plugin:to-do workdir:to-do" {
		t.Errorf("with workdir: %v %s", ok, got)
	}

	// A pending manual entry fails exam until it is done.
	note := t.TempDir() + "/note.md"
	writeFile(t, note, goodNote)
	callJSON(t, 0, "rebuild", "note", "relay", "--file", note, "--covers", "local-bin:relay")
	_, section := botRun(t, 0, "", "rebuild", "export")
	writeManifest(t, manifest, `{"tool":"rebuild","section":`+strings.TrimSpace(section)+`}`)
	if ok, got := exam(manifest); ok || got != "rebuild:pending" {
		t.Errorf("pending: %v %s", ok, got)
	}
	callJSON(t, 0, "done", "rebuild:relay", "--manifest", manifest)
	if ok, got := exam(manifest); !ok || got != "rebuild:done" {
		t.Errorf("after done: %v %s", ok, got)
	}

	// A conflict the agent keeps fails exam until the manifest drops it.
	setup := t.TempDir()
	writeFile(t, setup+"/rules/global.md", "# rules\n")
	callJSON(t, 0, "register", "setup", "--kind", "content", "--path", setup)
	writeFile(t, home+"/.claude/CLAUDE.md", "mine\n")
	rules := func(agents string) string {
		return `{"tool":"rules","section":{"source":"setup","path":"rules/global.md","agents":` + agents + `}}`
	}
	writeManifest(t, manifest, rules(`["claude","codex"]`))
	if applied := agent(t, manifest); len(applied) != 0 {
		t.Errorf("applied %v", applied)
	}
	e = checkCall(t, "exam", "--manifest", manifest)
	if passed(t, e) || e.Sections[0].State != "conflict" || byCheck(e)["rules-agree"][0].OK {
		t.Errorf("kept conflict: %s", e.raw)
	}
	writeManifest(t, manifest, rules(`["codex"]`))
	agent(t, manifest)
	if ok, got := exam(manifest); !ok || got != "rules:done" || readFile(home+"/.claude/CLAUDE.md") != "mine\n" {
		t.Errorf("after the edit: %v %s", ok, got)
	}
}

// TestExamLogin: right after a login clears the pending register entry, the
// clone is still to do, so exam fails until register is applied.
func TestExamLogin(t *testing.T) {
	useTempHome(t)
	walkPath(t, "curl")
	fakeHome(t)
	standardFiles(t)
	t.Chdir(t.TempDir())
	fixtures := t.TempDir()
	bareRepo(t, fixtures, "private", map[string]string{"rules/global.md": "# rules\n"})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WWW-Authenticate", `Basic realm="git"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	insteadOf(t, server.URL)
	manifest := t.TempDir() + "/nutshell.json"
	writeManifest(t, manifest, `{"tool":"register","section":{"sources":[{"name":"private","kind":"content","git":"https://example.invalid/private.git"}]}}`,
		`{"tool":"rules","section":{"source":"private","path":"rules/global.md","agents":["claude"]}}`)
	states := func() (bool, string) {
		t.Helper()
		e := checkCall(t, "exam", "--manifest", manifest)
		var parts []string
		for _, s := range e.Sections {
			parts = append(parts, s.Tool+":"+s.State)
		}
		return passed(t, e), strings.Join(parts, " ")
	}
	if ok, got := states(); ok || got != "register:pending rules:blocked" {
		t.Errorf("before the login: %v %s", ok, got)
	}
	insteadOf(t, "file://"+fixtures)
	if ok, got := states(); ok || got != "register:to-do rules:blocked" {
		t.Errorf("right after the login: %v %s", ok, got)
	}
	callJSON(t, 0, "register", "apply", "--manifest", manifest)
	if ok, got := states(); ok || got != "register:done rules:to-do" {
		t.Errorf("after the clone: %v %s", ok, got)
	}
	callJSON(t, 0, "rules", "apply", "--manifest", manifest)
	if ok, got := states(); !ok || got != "register:done rules:done" {
		t.Errorf("after rules: %v %s", ok, got)
	}
}

// TestCheckKeepAIFilesOut: with project.keep_ai_files_out off, as it is
// until the user sets it, check and exam pass on a repository that commits
// CLAUDE.md, AGENTS.override.md, GEMINI.md and .claude/, no-ai-material does
// not apply there, and project adopt creates the notes but writes no exclude
// line; run on its own, no-ai-material still finds all four. A manifest's
// setting section carries the setting: once applied, check and exam fail on
// that repository and project adopt adds the four lines; set to false again,
// check passes.
func TestCheckKeepAIFilesOut(t *testing.T) {
	useTempHome(t)
	walkPath(t, "curl")
	fakeHome(t)
	standardFiles(t)
	home := os.Getenv("HOME")
	t.Chdir(t.TempDir())
	repo := home + "/src/tool"
	gitRun(t, "init", "-q", repo)
	gitRun(t, "-C", repo, "remote", "add", "origin", "https://github.com/Owner1/tool.git")
	for _, path := range []string{"README.md", "CLAUDE.md", "AGENTS.override.md", "GEMINI.md", ".claude/settings.json"} {
		writeFile(t, repo+"/"+path, "x\n")
	}
	gitRun(t, "-C", repo, "add", ".")
	gitRun(t, "-C", repo, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "c")
	exclude := repo + "/.git/info/exclude"
	original := readFile(exclude)
	material := func(runs []checkRun) string {
		var parts []string
		for _, r := range runs {
			parts = append(parts, fmt.Sprint(r.OK, r.Applicable, len(r.Findings)))
		}
		return strings.Join(parts, " ")
	}
	adopt := func() []string {
		t.Helper()
		var changes []string
		for _, c := range callJSON(t, 0, "project", "adopt", repo)["changes"].([]any) {
			c := c.(map[string]any)
			changes = append(changes, fmt.Sprint(c["action"], " ", c["line"]))
		}
		return changes
	}
	manifest := t.TempDir() + "/nutshell.json"
	writeManifest(t, manifest, `{"tool":"setting","section":{"settings":{"project.keep_ai_files_out":true},"codex_rules":[]}}`)

	// Off: the check does not apply, so check and exam pass; adopt writes
	// the notes only; the command on its own still checks.
	c := checkCall(t, "check", "--repo", repo)
	if !passed(t, c) || material(byCheck(c)["no-ai-material"]) != "true false 0" {
		t.Errorf("check, off: %s", c.raw)
	}
	e := checkCall(t, "exam", "--manifest", manifest, "--repo", repo)
	if !passed(t, e) || material(byCheck(e)["no-ai-material"]) != "true false 0" || e.Sections[0].State != "to-do" {
		t.Errorf("exam, off: %s", e.raw)
	}
	if got := callJSON(t, 0, "no-ai-material", "--repo", repo); got["ok"] != false || got["applicable"] != true || len(got["findings"].([]any)) != 4 {
		t.Errorf("no-ai-material on its own, off: %v", got)
	}
	if got := adopt(); strings.Join(got, ",") != "create <nil>,create <nil>" || readFile(exclude) != original {
		t.Errorf("adopt, off: %q, exclude %q", got, readFile(exclude))
	}

	// On, through the manifest: everything checks and adopt adds the lines.
	agent(t, manifest)
	if got := callJSON(t, 0, "setting", "get", "project.keep_ai_files_out"); mustJSON(got["settings"]) != `{"project.keep_ai_files_out":true}` {
		t.Errorf("after apply: %v", got)
	}
	c = checkCall(t, "check", "--repo", repo)
	if passed(t, c) || material(byCheck(c)["no-ai-material"]) != "false true 4" ||
		byCheck(c)["no-ai-material"][0].Findings[2].Fix != "run git -C "+repo+" rm -r --cached -- CLAUDE.md, then nutshell project adopt "+repo+" to keep it out" {
		t.Errorf("check, on: %s", c.raw)
	}
	e = checkCall(t, "exam", "--manifest", manifest, "--repo", repo)
	if passed(t, e) || material(byCheck(e)["no-ai-material"]) != "false true 4" || e.Sections[0].State != "done" {
		t.Errorf("exam, on: %s", e.raw)
	}
	if got := adopt(); strings.Join(got, ",") != "add CLAUDE.md,add AGENTS.override.md,add GEMINI.md,add .claude/" ||
		readFile(exclude) != original+"CLAUDE.md\nAGENTS.override.md\nGEMINI.md\n.claude/\n" {
		t.Errorf("adopt, on: %q, exclude %q", got, readFile(exclude))
	}
	if got := callJSON(t, 0, "setting", "export"); !strings.Contains(mustJSON(got["settings"]), `"project.keep_ai_files_out":true`) {
		t.Errorf("export: %v", got)
	}

	// Off again.
	callJSON(t, 0, "setting", "set", "project.keep_ai_files_out", "false")
	if c := checkCall(t, "check", "--repo", repo); !passed(t, c) || material(byCheck(c)["no-ai-material"]) != "true false 0" {
		t.Errorf("check, off again: %s", c.raw)
	}

	// A state file nutshell cannot read is a finding that names it.
	state := os.Getenv("XDG_STATE_HOME") + "/nutshell/settings.json"
	writeFile(t, state, "not json\n")
	c = checkCall(t, "check", "--repo", repo)
	if runs := byCheck(c)["no-ai-material"]; passed(t, c) || len(runs) != 1 || len(runs[0].Findings) != 1 || runs[0].Findings[0].Where != state ||
		!strings.Contains(runs[0].Findings[0].Fix, "repair or remove "+state) {
		t.Errorf("unreadable state: %s", c.raw)
	}
}

func toReports(runs []checkRun) []check.Report {
	var reports []check.Report
	for _, r := range runs {
		reports = append(reports, check.Report{Check: r.Check, Args: r.Args, Result: check.Result{OK: r.OK, Applicable: r.Applicable, Findings: r.Findings}})
	}
	return reports
}
