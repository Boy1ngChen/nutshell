// Layer 3 (the agent's view) starts a machine with no move package the way an
// agent does, in a temporary HOME, from an unrelated working folder, with a
// PATH of only real git and shell tools (no agent installed).
// TestInit: init <dir> outside ~/src writes exactly the starter files and an
// empty skills/, lists every file and folder it created, parents included,
// registers <dir> as setup, and the agent's walk of <dir>/nutshell.json,
// trimmed to two agents, reaches only the pending review.order, with
// the bundled skills done and rules links for agents that are not installed;
// exam passes and lists them pending, since settings are the user's
// choice; adding the trimmed agent back makes rules to-do and its apply
// gives that agent the link; a non-empty <dir>, a file, a <dir> inside a
// registered source, or any <dir> while setup is registered already is
// refused untouched, so a second init while setup points at the
// first leaves the first manifest, the registration and the new folder as
// they were; each init is logged with <dir> written as ….
// TestStarterContent: the starter texts hold no home path, IP address,
// e-mail address or GitHub account link, and the test finds each of those
// when one is put in; the starter rules say where to record what the user
// wants (the four layers, the user's words with the date, inference apart,
// how to check it) and what each agent-work folder is for.
// Run go test -run '^Test(Init|StarterContent)$'.
package cmd

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Boy1ngChen/nutshell/internal/manifest"
	"github.com/Boy1ngChen/nutshell/internal/register"
	"github.com/Boy1ngChen/nutshell/internal/starter"
	"github.com/Boy1ngChen/nutshell/internal/workdir"
)

func TestInit(t *testing.T) {
	useTempHome(t)
	walkPath(t, "curl")
	fakeHome(t)
	home := os.Getenv("HOME")
	t.Chdir(t.TempDir())
	parent := t.TempDir()
	dir := parent + "/deep/setup"
	registered := func() []register.Source {
		t.Helper()
		sources, err := register.Load()
		if err != nil {
			t.Fatal(err)
		}
		return sources
	}

	// A folder that is not empty, or a file, is refused and left alone.
	full := t.TempDir()
	writeFile(t, full+"/mine.txt", "mine\n")
	writeFile(t, parent+"/file", "x\n")
	for _, target := range []string{full, parent + "/file"} {
		before := snapshot(t, target)
		if got := callJSON(t, 1, "init", target); got["error"].(map[string]any)["code"] != "conflict" {
			t.Errorf("init %s: %v", target, got)
		}
		if !reflect.DeepEqual(snapshot(t, target), before) || len(registered()) != 0 {
			t.Errorf("a refused init of %s changed something", target)
		}
	}
	os.Remove(parent + "/file")
	// setup registered already, even at the folder itself, is refused too.
	taken := t.TempDir()
	callJSON(t, 0, "register", "setup", "--kind", "tools", "--path", taken)
	for _, target := range []string{taken, t.TempDir()} {
		if got := callJSON(t, 1, "init", target); got["error"].(map[string]any)["code"] != "conflict" {
			t.Errorf("init %s with setup taken: %v", target, got)
		}
		if entries, _ := os.ReadDir(target); len(entries) != 0 {
			t.Errorf("init with setup taken wrote into %s", target)
		}
	}
	callJSON(t, 0, "unregister", "setup")
	// Nor does init write inside another registered source.
	dotfiles := t.TempDir()
	callJSON(t, 0, "register", "dotfiles", "--kind", "content", "--path", dotfiles)
	if got := callJSON(t, 1, "init", dotfiles+"/agent"); got["error"].(map[string]any)["code"] != "conflict" {
		t.Errorf("init inside a source: %v", got)
	}
	if entries, _ := os.ReadDir(dotfiles); len(entries) != 0 {
		t.Error("init wrote inside a registered source")
	}
	callJSON(t, 0, "unregister", "dotfiles")

	// init writes exactly the starter files and registers dir as setup.
	got := callJSON(t, 0, "init", dir)
	if got["status"] != "changed" || got["path"] != dir+"/nutshell.json" ||
		!slices.ContainsFunc(got["changes"].([]any), func(c any) bool {
			return reflect.DeepEqual(c, map[string]any{"source": "setup", "action": "register", "path": dir})
		}) || len(got["changes"].([]any)) != 8 {
		t.Errorf("init: %v", got)
	}
	var created []string
	for _, c := range got["changes"].([]any) {
		if path, ok := c.(map[string]any)["path"].(string); ok && c.(map[string]any)["action"] == "create" {
			created = append(created, strings.TrimPrefix(path, parent))
		}
	}
	if strings.Join(created, " ") != "/deep /deep/setup /deep/setup/README.md /deep/setup/nutshell.json /deep/setup/rules /deep/setup/rules/global.md /deep/setup/skills" {
		t.Errorf("created: %q", created)
	}
	var files []string
	filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(dir, path)
		if d.IsDir() {
			rel += "/"
		}
		files = append(files, rel)
		return err
	})
	if strings.Join(files, " ") != "./ README.md nutshell.json rules/ rules/global.md skills/" {
		t.Errorf("skeleton: %v", files)
	}
	for _, name := range []string{"README.md", "nutshell.json", "rules/global.md"} {
		want, _ := fs.ReadFile(starter.Files, name)
		if readFile(dir+"/"+name) != string(want) || len(want) == 0 {
			t.Errorf("%s is not the starter text", name)
		}
	}
	if s := registered(); len(s) != 1 || s[0] != (register.Source{Name: "setup", Kind: "content", Path: dir}) {
		t.Errorf("register: %v", s)
	}
	// Its sections are in the order export would put them.
	m, err := manifest.Load(dir + "/nutshell.json")
	if err != nil || !reflect.DeepEqual(manifest.Order(m.Sections), m.Sections) {
		t.Errorf("starter manifest: %v %v", m.Sections, err)
	}

	// The agent trims agy, then walks: only the review settings stay pending.
	path := dir + "/nutshell.json"
	three := `"agents": ["claude", "codex", "agy"]`
	if !strings.Contains(readFile(path), three) {
		t.Fatalf("no rules agents in %s", readFile(path))
	}
	writeFile(t, path, strings.Replace(readFile(path), three, `"agents": ["claude", "codex"]`, 1))
	if applied := agent(t, path); !reflect.DeepEqual(applied, []string{"rules", "skill", "workdir"}) {
		t.Errorf("applied %v", applied)
	}
	byTool, _ := plan(t, path)
	var pending []string
	for _, p := range byTool["setting"].Pending {
		pending = append(pending, p.(map[string]any)["id"].(string))
	}
	if got := states(t, path); got != "need:done register:done rules:done setting:pending skill:done workdir:done" ||
		strings.Join(pending, " ") != "setting:unset:review.order" {
		t.Errorf("after the walk: %s %v", got, pending)
	}
	for _, rel := range []string{".claude/CLAUDE.md", ".codex/AGENTS.md"} {
		if target, _ := os.Readlink(home + "/" + rel); target != dir+"/rules/global.md" {
			t.Errorf("%s links to %q", rel, target)
		}
	}
	if _, err := os.Lstat(home + "/.gemini/config/GEMINI.md"); !os.IsNotExist(err) {
		t.Error("the trimmed agent got a link")
	}
	if info, err := os.Stat(parent + "/deep/agent-work/plans"); err != nil || !info.IsDir() {
		t.Errorf("agent-work next to setup: %v", err)
	}
	// Review settings are the user's choice: exam lists them pending and
	// passes.
	if e := checkCall(t, "exam", "--manifest", path); !passed(t, e) || !strings.Contains(e.raw, `"tool":"setting","state":"pending"`) {
		t.Errorf("exam with pending review settings: %s", e.raw)
	}
	callJSON(t, 0, "setting", "set", "review.order", "codex")
	if e := checkCall(t, "exam", "--manifest", path); !passed(t, e) {
		t.Errorf("exam after the review settings: %s", e.raw)
	}

	// Adding agy back makes rules to-do; its apply gives agy the link.
	writeFile(t, path, strings.Replace(readFile(path), `"agents": ["claude", "codex"]`, three, 1))
	if got := states(t, path); !strings.Contains(got, "rules:to-do") {
		t.Errorf("after adding agy back: %s", got)
	}
	if applied := agent(t, path); !reflect.DeepEqual(applied, []string{"rules"}) {
		t.Errorf("applied %v", applied)
	}
	if target, _ := os.Readlink(home + "/.gemini/config/GEMINI.md"); target != dir+"/rules/global.md" {
		t.Errorf("agy's link: %q", target)
	}

	// A second init while setup points at the first changes nothing.
	first, sources := readFile(path), registered()
	empty := t.TempDir()
	for _, target := range []string{empty, t.TempDir() + "/new", dir} {
		if got := callJSON(t, 1, "init", target); got["error"].(map[string]any)["code"] != "conflict" {
			t.Errorf("second init in %s: %v", target, got)
		}
	}
	if entries, _ := os.ReadDir(empty); len(entries) != 0 || readFile(path) != first || !reflect.DeepEqual(registered(), sources) {
		t.Error("a second init changed something")
	}
	for _, args := range [][]string{{"init"}, {"init", "a", "b"}, {"init", "--dir", "x"}, {"init", "--force"}} {
		if got := callJSON(t, 1, args...); got["error"].(map[string]any)["code"] != "invalid_arguments" {
			t.Errorf("%q: %v", args, got)
		}
	}
	if log := readFile(os.Getenv("XDG_STATE_HOME") + "/nutshell/log.jsonl"); strings.Contains(log, `"args":["/`) ||
		strings.Count(log, `"tool":"init","command":"","args":["…"]`) != 10 {
		t.Errorf("log: %s", log)
	}
}

// starterBans are what a starter text must never hold: details of one
// person's machine or accounts.
var starterBans = []*regexp.Regexp{
	regexp.MustCompile(`/home/|/Users/`),
	regexp.MustCompile(`\b\d{1,3}(\.\d{1,3}){3}\b`),
	regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`),
	regexp.MustCompile(`github\.com/[A-Za-z0-9-]+`),
}

func starterProblems(text string) []string {
	var found []string
	for _, ban := range starterBans {
		found = append(found, ban.FindAllString(text, -1)...)
	}
	return found
}

func TestStarterContent(t *testing.T) {
	fs.WalkDir(starter.Files, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, _ := fs.ReadFile(starter.Files, path)
		if problems := starterProblems(string(data)); len(problems) > 0 {
			t.Errorf("%s holds %q", path, problems)
		}
		return nil
	})
	// AGY reads at most 24 KB of rules.
	if data, _ := fs.ReadFile(starter.Files, "rules/global.md"); len(data) == 0 || len(data) > 24000 {
		t.Errorf("rules/global.md is %d bytes", len(data))
	}
	rules, _ := fs.ReadFile(starter.Files, "rules/global.md")
	text := string(rules)
	_, rule, _ := strings.Cut(text, "- Record what I want")
	rule, _, _ = strings.Cut(rule, "\n")
	for _, want := range []string{"the rules file (this file)", "for one GitHub owner, `agent-work/projects/<owner>/notes.md`",
		"for one repository, `agent-work/projects/<owner>/<repo>/notes.md`", "for one bot, that bot's memory",
		"its rebuild note", "every `--covers` id `nutshell rebuild scan` lists", "with no note yet, the repository's or the owner's notes",
		"Quote my own words with the date", "mark your inference apart", "how to check it",
		"write the value and why", "work in progress in a plan or handoff"} {
		if !strings.Contains(rule, want) {
			t.Errorf("the recording rule does not say %q", want)
		}
	}
	_, files, _ := strings.Cut(text, "## Where files go")
	files, _, _ = strings.Cut(files, "\n## ")
	for _, f := range workdir.Folders {
		before, _, found := strings.Cut(files, "`agent-work/"+f+"/`")
		if !found || !strings.HasSuffix(strings.TrimRight(before, " "), "in") {
			t.Errorf("Where files go does not give agent-work/%s/ a purpose (\"<purpose> in `agent-work/%s/`\")", f, f)
		}
	}
	for _, planted := range []string{"/home/someone/src", "/Users/someone", "10.0.0.12", "someone@example.com",
		"https://github.com/someone/setup"} {
		if len(starterProblems("Some text with "+planted+" in it.")) == 0 {
			t.Errorf("the content test misses %q", planted)
		}
	}
}
