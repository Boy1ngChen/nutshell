// Layer 3 (the agent's view) walks a manifest the way an agent does: plan,
// apply one to-do section with the command plan printed, plan again, in a
// temporary HOME with fake claude, codex and curl.
// TestWalkMove: an export from machine A, applied after A is unreadable on
// an empty machine B, exports the same sections except rebuild, whose notes
// and marks stay in the old machine's state; every entry holds only its
// tool and section, and a tool in a registered tools source stays out; a
// section that needs register is blocked until register is applied; plan
// changes nothing, and drift reaches plan through the tool's dry run.
// TestWalkOrder: a section whose needs are not done is blocked and applies
// after them; a missing program is blocked by need; a direct apply of a
// blocked section runs nothing and exits 4; a failing dry run is failed
// with its dependants blocked; a failed apply is failed and the next plan
// shows the dry-run state; a manifest that is not one is refused, and a
// section of the user's own tool is refused with the way to carry it as a
// rebuild note. TestWalkLogin: a register section
// behind a login goes pending, then to-do after the login, then done, with
// its dependant blocked throughout. TestWalkConflict: a conflict the agent
// keeps does not stop an independent section and stays until the manifest
// is edited; register apply of a name registered at another path is a
// conflict and leaves the registration alone. TestWalkManual: manual pending
// entries (rebuild notes) show without an apply, done clears them one by
// one from a manifest outside the working folder, and refuses an unknown or
// a tool-checked id (a register login); a tool-checked entry stays whatever
// the done list holds. TestWalkTrim: trimming a Claude-and-Codex plugin
// section to Claude makes plan, scout, need and plugin agree codex is not
// needed, and git is needed only by a git setting or a source with a git
// URL.
// Run go test -run '^TestWalk'.
package cmd

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Boy1ngChen/nutshell/internal/scout"
)

// walkPath makes PATH real git and shell tools plus the named fakes, which
// record each call in $HOME/fake/calls: claude and codex as in TestPlugin,
// and curl, which never downloads.
func walkPath(t *testing.T, fakes ...string) {
	t.Helper()
	dir := t.TempDir()
	for _, real := range []string{"sh", "git", "awk", "grep", "mv", "mkdir", "dirname", "basename", "cat"} {
		found, err := lookReal(real)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(found, dir+"/"+real); err != nil {
			t.Fatal(err)
		}
	}
	scripts := map[string]string{"claude": fakeClaude, "codex": fakeCodex, "curl": `echo "curl $*" >> $HOME/fake/calls; exit 22`}
	for _, name := range fakes {
		if err := os.WriteFile(dir+"/"+name, []byte("#!/bin/sh\n"+scripts[name]), 0755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
}

// fakeHome gives the current HOME the empty state files of the fakes.
func fakeHome(t *testing.T) {
	t.Helper()
	dir := os.Getenv("HOME") + "/fake"
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"claude.markets", "claude.plugins", "codex.markets", "codex.plugins", "fail", "calls", "dirs", "names"} {
		if err := os.WriteFile(dir+"/"+name, nil, 0644); err != nil {
			t.Fatal(err)
		}
	}
}

type planned struct {
	Tool        string
	State       string
	Command     string
	WouldChange []any `json:"would_change"`
	Pending     []any
	Conflicts   []any
	Failures    []any
	BlockedBy   []string `json:"blocked_by"`
	Error       map[string]any
}

// plan runs nutshell plan and returns each section by tool, and the tools in
// the order plan listed them.
func plan(t *testing.T, manifest string) (map[string]planned, []string) {
	t.Helper()
	var out bytes.Buffer
	if exit := run([]string{"plan", "--manifest", manifest}, &out); exit != 0 {
		t.Fatalf("plan exited %d: %s", exit, out.String())
	}
	var result struct{ Sections []planned }
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatalf("plan printed %s: %v", out.String(), err)
	}
	byTool, order := map[string]planned{}, []string{}
	for _, e := range result.Sections {
		byTool[e.Tool] = e
		order = append(order, e.Tool)
	}
	return byTool, order
}

// states is "tool:state" for each section, in plan's order.
func states(t *testing.T, manifest string) string {
	t.Helper()
	byTool, order := plan(t, manifest)
	var parts []string
	for _, tool := range order {
		parts = append(parts, tool+":"+byTool[tool].State)
	}
	return strings.Join(parts, " ")
}

// agent walks as the bundled skill says: plan, run the command of the first
// to-do section, plan again, and stop to look when that section is not done
// or pending. It returns the tools it applied, in order, once nothing is
// to-do.
func agent(t *testing.T, manifest string) []string {
	t.Helper()
	var applied []string
	for range 20 {
		byTool, order := plan(t, manifest)
		next := slices.IndexFunc(order, func(tool string) bool { return byTool[tool].State == "to-do" })
		if next < 0 {
			return applied
		}
		e := byTool[order[next]]
		var out bytes.Buffer
		if exit := run(strings.Fields(e.Command)[1:], &out); exit != 0 {
			t.Fatalf("%s exited %d: %s", e.Command, exit, out.String())
		}
		applied = append(applied, e.Tool)
		if after, _ := plan(t, manifest); after[e.Tool].State != "done" && after[e.Tool].State != "pending" {
			t.Fatalf("after %s, %s is %+v", e.Command, e.Tool, after[e.Tool])
		}
	}
	t.Fatalf("the walk did not end; applied %v", applied)
	return nil
}

// bareRepo commits files into a new bare repository at dir/<name>.git.
func bareRepo(t *testing.T, dir, name string, files map[string]string) {
	t.Helper()
	work := dir + "/" + name + "-work"
	gitRun(t, "init", "-q", work)
	for path, text := range files {
		writeFile(t, work+"/"+path, text)
		if strings.HasPrefix(filepath.Base(path), "nutshell-") {
			os.Chmod(work+"/"+path, 0755)
		}
	}
	gitRun(t, "-C", work, "add", ".")
	gitRun(t, "-C", work, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "init")
	gitRun(t, "clone", "-q", "--bare", work, dir+"/"+name+".git")
}

// insteadOf makes git fetch https://example.invalid/<name> from base/<name>.
func insteadOf(t *testing.T, base string) {
	t.Helper()
	writeFile(t, os.Getenv("GIT_CONFIG_GLOBAL"), "[url \""+base+"/\"]\n\tinsteadOf = https://example.invalid/\n")
}

// snapshot lists every path under dir with its mode and content or target,
// leaving out the card cache and the recordings of the fakes.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == os.Getenv("XDG_CACHE_HOME") {
			return filepath.SkipDir
		}
		if strings.HasSuffix(path, "/fake/calls") || strings.HasSuffix(path, "/fake/dirs") || strings.HasSuffix(path, ".calls") {
			return nil
		}
		info, _ := d.Info()
		target, _ := os.Readlink(path)
		sum := ""
		if info.Mode().IsRegular() {
			data, _ := os.ReadFile(path)
			sum = fmt.Sprintf("%x", sha256.Sum256(data))
		}
		files[path] = info.Mode().String() + " " + target + " " + sum
		return nil
	})
	return files
}

func TestWalkMove(t *testing.T) {
	fixtures := t.TempDir()
	bareRepo(t, fixtures, "setup", map[string]string{"rules/global.md": "# rules\n", "skills/alpha/SKILL.md": "# alpha\n",
		"review/run.sh": "echo review\n"})
	bareRepo(t, fixtures, "mytools", map[string]string{"nutshell-greet": "#!/bin/sh\necho hi\n"})
	walkPath(t, "claude", "codex", "curl")

	// Machine A, set up by hand.
	useTempHome(t)
	fakeHome(t)
	homeA := os.Getenv("HOME")
	insteadOf(t, "file://"+fixtures)
	gitRun(t, "clone", "-q", "https://example.invalid/setup.git", homeA+"/src/setup")
	gitRun(t, "clone", "-q", "https://example.invalid/mytools.git", homeA+"/src/mytools")
	callJSON(t, 0, "register", "setup", "--kind", "content", "--git", "https://example.invalid/setup.git", "--path", homeA+"/src/setup")
	callJSON(t, 0, "register", "mytools", "--kind", "tools", "--git", "https://example.invalid/mytools.git", "--path", homeA+"/src/mytools")
	callJSON(t, 0, "rules", "link", "--source", "setup", "--path", "rules/global.md", "--agents", "claude,codex,agy")
	callJSON(t, 0, "skill", "add", "--source", "setup", "--path", "skills/alpha")
	callJSON(t, 0, "link", "add", "~/.config/my-setup/review", "--source", "setup", "--path", "review")
	callJSON(t, 0, "workdir", "init", homeA+"/src/agent-work")
	callJSON(t, 0, "setting", "set", "codex.model", "gpt-test")
	callJSON(t, 0, "rebuild", "skip", "tool-source:mytools", "--reason", "the user's own tool, rebuilt by hand")

	var out bytes.Buffer
	os.MkdirAll(homeA+"/code", 0755) // the user keeps no repository there yet
	if run([]string{"export", "--scan", "~/code"}, &out) != 0 {
		t.Fatal(out.String())
	}
	exported := out.String()
	manifest := t.TempDir() + "/nutshell.json"
	writeFile(t, manifest, exported)
	var raw struct {
		Nutshell int
		Sections []map[string]json.RawMessage
	}
	json.Unmarshal([]byte(exported), &raw)
	var tools []string
	for _, s := range raw.Sections {
		var tool string
		json.Unmarshal(s["tool"], &tool)
		tools = append(tools, tool)
		if len(s) != 2 || s["section"] == nil {
			t.Errorf("entry %s: %v", tool, s)
		}
	}
	if raw.Nutshell != 1 || strings.Join(tools, " ") != "need register link orca plugin rebuild repo rules secret setting skill workdir" ||
		strings.Contains(exported, "greet") || strings.Contains(string(raw.Sections[1]["section"]), "mytools") ||
		!strings.Contains(exported, `"bundled":true`) || strings.Contains(exported, homeA) ||
		!strings.Contains(exported, `{"tool":"need","section":{"programs":["claude","codex","curl","git"]}}`) {
		t.Errorf("export: %s", exported)
	}

	// Machine A becomes unreadable; machine B starts empty.
	if err := os.Chmod(homeA, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(homeA, 0755) })
	useTempHome(t)
	fakeHome(t)
	homeB := os.Getenv("HOME")
	insteadOf(t, "file://"+fixtures)

	before := snapshot(t, homeB)
	byTool, _ := plan(t, manifest)
	if got := states(t, manifest); got != "need:done register:to-do link:blocked orca:blocked plugin:done rebuild:done repo:done rules:blocked secret:done setting:to-do "+
		"skill:blocked workdir:blocked" || !reflect.DeepEqual(byTool["rules"].BlockedBy, []string{"register"}) ||
		byTool["rules"].Command != "nutshell rules apply --manifest "+manifest {
		t.Errorf("first plan: %s %+v", got, byTool["rules"])
	}
	if after := snapshot(t, homeB); !reflect.DeepEqual(before, after) {
		t.Errorf("plan changed the machine:\n%v\n%v", before, after)
	}

	applied := agent(t, manifest)
	if slices.Index(applied, "register") > slices.Index(applied, "rules") || len(applied) != 6 {
		t.Errorf("applied %v", applied)
	}
	if got := states(t, manifest); strings.Count(got, ":done") != 12 {
		t.Errorf("after the walk: %s", got)
	}
	out.Reset()
	os.MkdirAll(homeB+"/code", 0755)
	if run([]string{"export", "--scan", "~/code"}, &out) != 0 {
		t.Fatal(out.String())
	}
	// The rebuild section is the old machine's notes and marks, kept in its
	// own state, so it is left out of the round trip.
	var a, b struct{ Sections []map[string]any }
	json.Unmarshal([]byte(exported), &a)
	json.Unmarshal(out.Bytes(), &b)
	noRebuild := func(s map[string]any) bool { return s["tool"] == "rebuild" }
	a.Sections, b.Sections = slices.DeleteFunc(a.Sections, noRebuild), slices.DeleteFunc(b.Sections, noRebuild)
	if !reflect.DeepEqual(a, b) {
		t.Errorf("B exports\n%s\nA exported\n%s", out.String(), exported)
	}

	// Drift reaches plan through the tool's dry run, the only call plan
	// makes to it; nothing else on the machine changes.
	callJSON(t, 0, "setting", "set", "codex.model", "gpt-other")
	writeFile(t, homeB+"/fake/calls", "")
	log := readFile(os.Getenv("XDG_STATE_HOME") + "/nutshell/log.jsonl")
	before = snapshot(t, homeB)
	byTool, _ = plan(t, manifest)
	if e := byTool["setting"]; e.State != "conflict" {
		t.Errorf("drift: %+v", e)
	}
	for _, call := range strings.Split(strings.TrimSpace(readFile(homeB+"/fake/calls")), "\n") {
		// Plan reads: plugin lists and the login status secret checks.
		if call != "" && !strings.HasSuffix(call, "list --json") && !strings.HasSuffix(call, " auth status") && !strings.HasSuffix(call, " login status") {
			t.Errorf("plan called %q", call)
		}
	}
	if after := snapshot(t, homeB); !reflect.DeepEqual(before, after) || readFile(os.Getenv("XDG_STATE_HOME")+"/nutshell/log.jsonl") != log {
		t.Errorf("plan changed the machine or the log")
	}
}

func writeManifest(t *testing.T, path string, sections ...string) {
	t.Helper()
	writeFile(t, path, `{"nutshell":1,"sections":[`+strings.Join(sections, ",")+`]}`)
}

func TestWalkOrder(t *testing.T) {
	fixtures := t.TempDir()
	bareRepo(t, fixtures, "setup", map[string]string{"rules/global.md": "# rules\n"})
	bareRepo(t, fixtures, "more", map[string]string{"notes.md": "notes\n"})
	useTempHome(t)
	walkPath(t, "claude", "curl")
	fakeHome(t)
	home := os.Getenv("HOME")
	insteadOf(t, "file://"+fixtures)
	// setup is here already, so rules and setting would each apply on their
	// own; only the manifest's needs and requires hold them back.
	gitRun(t, "clone", "-q", "https://example.invalid/setup.git", home+"/src/setup")
	callJSON(t, 0, "register", "setup", "--kind", "content", "--git", "https://example.invalid/setup.git", "--path", home+"/src/setup")
	manifest := t.TempDir() + "/nutshell.json"
	writeManifest(t, manifest, `{"tool":"register","section":{"sources":[{"name":"setup","kind":"content","git":"https://example.invalid/setup.git"},`+
		`{"name":"more","kind":"content","git":"https://example.invalid/more.git"}]}}`,
		`{"tool":"rules","section":{"source":"setup","path":"rules/global.md","agents":["claude"]}}`,
		`{"tool":"setting","section":{"settings":{"git.filter.lfs.required":true},"codex_rules":[]}}`)
	byTool, _ := plan(t, manifest)
	if got := states(t, manifest); got != "register:to-do rules:blocked setting:blocked" ||
		fmt.Sprint(byTool["rules"].BlockedBy, byTool["setting"].BlockedBy) != "[register] [need]" {
		t.Errorf("first plan: %s %v", got, byTool)
	}

	// Applying a blocked section directly runs nothing.
	gitconfig := readFile(os.Getenv("GIT_CONFIG_GLOBAL"))
	got := callJSON(t, 4, "rules", "apply", "--manifest", manifest)
	if got["status"] != "blocked" || fmt.Sprint(got["blocked_by"]) != "[register]" || len(got["changes"].([]any)) != 0 {
		t.Errorf("blocked apply: %v", got)
	}
	if got := callJSON(t, 4, "setting", "apply", "--manifest="+manifest); fmt.Sprint(got["blocked_by"]) != "[need]" {
		t.Errorf("missing program: %v", got)
	}
	if _, err := os.Lstat(home + "/.claude/CLAUDE.md"); !os.IsNotExist(err) || readFile(os.Getenv("GIT_CONFIG_GLOBAL")) != gitconfig {
		t.Errorf("a blocked apply wrote: %v", err)
	}
	for _, args := range [][]string{{"workdir", "apply", "--manifest", manifest}, {"rules", "apply", "--manifest"}} {
		if got := callJSON(t, 1, args...); got["error"].(map[string]any)["code"] != "invalid_arguments" {
			t.Errorf("%q: %v", args, got)
		}
	}
	if applied := agent(t, manifest); !reflect.DeepEqual(applied, []string{"register", "rules"}) {
		t.Errorf("applied %v", applied)
	}
	if got := states(t, manifest); got != "register:done rules:done setting:blocked" {
		t.Errorf("after the walk: %s", got)
	}

	// A dry run that fails is failed and its dependants stay blocked; an
	// apply that fails is failed and the next plan shows the dry-run state.
	other := t.TempDir() + "/nutshell.json"
	writeManifest(t, other, `{"tool":"register","section":{"sources":[{"name":"leak","kind":"content","git":"https://u:p@example.invalid/r.git"}]}}`,
		`{"tool":"rules","section":{"source":"leak","path":"rules/global.md","agents":["claude"]}}`)
	if got := states(t, other); got != "register:failed rules:blocked" {
		t.Errorf("failing dry run: %s", got)
	}
	os.Mkdir(home+"/locked", 0555)
	t.Cleanup(func() { os.Chmod(home+"/locked", 0755) })
	writeManifest(t, other, `{"tool":"workdir","section":{"path":"~/locked/agent-work"}}`)
	if got := states(t, other); got != "workdir:to-do" {
		t.Errorf("before the failed apply: %s", got)
	}
	if got := callJSON(t, 1, "workdir", "apply", "--manifest", other); got["status"] != "failed" {
		t.Errorf("failed apply: %v", got)
	}
	if got := states(t, other); got != "workdir:to-do" {
		t.Errorf("after the failed apply: %s", got)
	}

	// A manifest plan cannot read as one is refused; a section of the
	// user's own tool is refused with the way to carry it instead.
	for _, bad := range []string{`{"nutshell":2,"sections":[]}`, `{"nutshell":1}`, `{"nutshell":1,"sections":[],"x":1}`,
		`{"nutshell":1,"sections":[{"tool":"rules","needs":[],"section":{}}]}`,
		`{"nutshell":1,"sections":[{"tool":"rules","source":"t","section":{}}]}`,
		`{"nutshell":1,"sections":[{"tool":"review","section":{}}]}`,
		`{"nutshell":1,"sections":[{"tool":"rules","section":null}]}`, `{"nutshell":1,"sections":[{"section":{}}]}`,
		`{"nutshell":1,"sections":[{"tool":"rules","section":{}},{"tool":"rules","section":{}}]}`,
		`{"nutshell":1,"sections":[]} {}`} {
		writeFile(t, other, bad)
		if got := callJSON(t, 1, "plan", "--manifest", other); got["error"].(map[string]any)["code"] != "invalid_arguments" {
			t.Errorf("%s: %v", bad, got)
		}
	}
	writeFile(t, other, `{"nutshell":1,"sections":[{"tool":"greet","source":"t","needs":[],"requires":[],"section":{}}]}`)
	for _, args := range [][]string{{"plan", "--manifest", other}, {"greet", "apply", "--manifest", other}} {
		got := callJSON(t, 1, args...)
		if msg := got["error"].(map[string]any)["message"].(string); !strings.Contains(msg, "write a rebuild note for greet") {
			t.Errorf("%q: %v", args, got)
		}
	}
	if got := callJSON(t, 1, "plan"); got["error"].(map[string]any)["code"] != "no_manifest" {
		t.Errorf("plan without a manifest: %v", got)
	}
}

func TestWalkLogin(t *testing.T) {
	useTempHome(t)
	walkPath(t, "curl")
	fakeHome(t)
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

	// With a source it can clone as well, register has work left: to-do.
	both := t.TempDir() + "/nutshell.json"
	writeManifest(t, both, `{"tool":"register","section":{"sources":[{"name":"private","kind":"content","git":"https://example.invalid/private.git"},`+
		`{"name":"public","kind":"content","git":"file://`+fixtures+`/private.git"}]}}`)
	if byTool, _ := plan(t, both); byTool["register"].State != "to-do" || len(byTool["register"].Pending) != 1 {
		t.Errorf("a clone and a login: %v", byTool["register"])
	}

	byTool, _ := plan(t, manifest)
	if got := states(t, manifest); got != "register:pending rules:blocked" ||
		!strings.Contains(fmt.Sprint(byTool["register"].Pending), "register:login:private") {
		t.Errorf("before the login: %s %v", got, byTool["register"])
	}
	insteadOf(t, "file://"+fixtures)
	if got := states(t, manifest); got != "register:to-do rules:blocked" {
		t.Errorf("after the login: %s", got)
	}
	if applied := agent(t, manifest); !reflect.DeepEqual(applied, []string{"register", "rules"}) {
		t.Errorf("applied %v", applied)
	}
	if target, _ := os.Readlink(os.Getenv("HOME") + "/.claude/CLAUDE.md"); target != os.Getenv("HOME")+"/src/private/rules/global.md" {
		t.Errorf("rule link: %q", target)
	}
}

func TestWalkConflict(t *testing.T) {
	useTempHome(t)
	walkPath(t, "curl")
	fakeHome(t)
	home := os.Getenv("HOME")
	setup := t.TempDir()
	writeFile(t, setup+"/rules/global.md", "# rules\n")
	callJSON(t, 0, "register", "setup", "--kind", "content", "--path", setup)
	writeFile(t, home+"/.claude/CLAUDE.md", "mine\n")
	manifest := t.TempDir() + "/nutshell.json"
	rules := func(agents string) string {
		return `{"tool":"rules","section":{"source":"setup","path":"rules/global.md","agents":` + agents + `}}`
	}
	workdir := `{"tool":"workdir","section":{"path":"~/agent-work"}}`
	writeManifest(t, manifest, rules(`["claude","codex"]`), workdir)
	if got := states(t, manifest); got != "rules:conflict workdir:to-do" {
		t.Errorf("first plan: %s", got)
	}
	// The agent keeps its own CLAUDE.md and goes on with workdir.
	if applied := agent(t, manifest); !reflect.DeepEqual(applied, []string{"workdir"}) {
		t.Errorf("applied %v", applied)
	}
	if got := states(t, manifest); got != "rules:conflict workdir:done" || readFile(home+"/.claude/CLAUDE.md") != "mine\n" {
		t.Errorf("kept conflict: %s", got)
	}
	writeManifest(t, manifest, rules(`["codex"]`), workdir)
	if applied := agent(t, manifest); !reflect.DeepEqual(applied, []string{"rules"}) || states(t, manifest) != "rules:done workdir:done" {
		t.Errorf("after the edit: applied %v", applied)
	}

	// A tool that blocks itself shows blocked with its own reason.
	writeManifest(t, manifest, `{"tool":"rules","section":{"source":"nowhere","path":"rules/global.md","agents":["codex"]}}`)
	if byTool, _ := plan(t, manifest); byTool["rules"].State != "blocked" || fmt.Sprint(byTool["rules"].BlockedBy) != "[register]" {
		t.Errorf("rules without its source: %v", byTool["rules"])
	}

	// The register section names setup, registered here at another path.
	registered := readFile(os.Getenv("XDG_STATE_HOME") + "/nutshell/register.json")
	writeManifest(t, manifest, `{"tool":"register","section":{"sources":[{"name":"setup","kind":"content","git":"https://example.invalid/setup.git"}]}}`)
	if got := states(t, manifest); got != "register:conflict" {
		t.Errorf("register plan: %s", got)
	}
	got := callJSON(t, 3, "register", "apply", "--manifest", manifest)
	if got["status"] != "conflict" || readFile(os.Getenv("XDG_STATE_HOME")+"/nutshell/register.json") != registered {
		t.Errorf("register apply: %v", got)
	}
}

func TestWalkManual(t *testing.T) {
	useTempHome(t)
	walkPath(t, "curl")
	fakeHome(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WWW-Authenticate", `Basic realm="git"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	insteadOf(t, server.URL)
	notes, _ := json.Marshal(map[string]any{"notes": []map[string]any{{"name": "relay", "covers": []string{"local-bin:relay"}, "text": goodNote},
		{"name": "backup", "covers": []string{"local-bin:backup"}, "text": goodNote}}, "skips": []any{}, "missing": []any{}})
	manifest := t.TempDir() + "/nutshell.json"
	writeManifest(t, manifest, `{"tool":"register","section":{"sources":[{"name":"private","kind":"content","git":"https://example.invalid/private.git"}]}}`,
		`{"tool":"rebuild","section":`+string(notes)+`}`)
	t.Chdir(t.TempDir())
	ids := func() string {
		t.Helper()
		byTool, _ := plan(t, manifest)
		var words []string
		for _, tool := range []string{"rebuild", "register"} {
			words = append(words, tool+":"+byTool[tool].State)
			for _, p := range byTool[tool].Pending {
				words = append(words, p.(map[string]any)["id"].(string))
			}
		}
		return strings.Join(words, " ")
	}
	if got := ids(); got != "rebuild:pending rebuild:relay rebuild:backup register:pending register:login:private" {
		t.Errorf("before any apply: %s", got)
	}
	if got := callJSON(t, 0, "done", "rebuild:relay", "--manifest", manifest); got["status"] != "changed" {
		t.Errorf("done: %v", got)
	}
	if got := ids(); got != "rebuild:pending rebuild:backup register:pending register:login:private" {
		t.Errorf("after one done: %s", got)
	}
	// A real apply no longer reports the entry marked done.
	if got := callJSON(t, 0, "rebuild", "apply", "--manifest", manifest); got["status"] != "pending" || len(got["pending"].([]any)) != 1 {
		t.Errorf("apply after done: %v", got)
	}
	for _, id := range []string{"rebuild:unknown", "register:login:private"} {
		if got := callJSON(t, 1, "done", id, "--manifest", manifest); got["error"].(map[string]any)["code"] != "invalid_arguments" {
			t.Errorf("done %s: %v", id, got)
		}
	}
	callJSON(t, 0, "done", "rebuild:backup", "--manifest", manifest)
	if got := callJSON(t, 0, "done", "rebuild:backup", "--manifest", manifest); got["status"] != "unchanged" {
		t.Errorf("second done: %v", got)
	}
	if got := ids(); got != "rebuild:done register:pending register:login:private" {
		t.Errorf("after both: %s", got)
	}
	// An entry the tool checks itself stays even when its id is in the done
	// list, as it would be if another tool had used the id for a manual one.
	writeFile(t, os.Getenv("XDG_STATE_HOME")+"/nutshell/done.json", `{"done":["rebuild:relay","rebuild:backup","register:login:private"]}`)
	if got := ids(); got != "rebuild:done register:pending register:login:private" {
		t.Errorf("tool-checked id in the done list: %s", got)
	}
	if got := callJSON(t, 1, "done", "rebuild:backup"); got["error"].(map[string]any)["code"] != "no_manifest" {
		t.Errorf("done without a manifest: %v", got)
	}
	// A manifest named relative to the working folder is printed absolute.
	t.Chdir(filepath.Dir(manifest))
	if byTool, _ := plan(t, "nutshell.json"); byTool["rebuild"].Command != "nutshell rebuild apply --manifest "+manifest {
		t.Errorf("relative manifest: %q", byTool["rebuild"].Command)
	}
	// Every done is logged, also a refused one, with the id written as ….
	if log := readFile(os.Getenv("XDG_STATE_HOME") + "/nutshell/log.jsonl"); strings.Contains(log, `"args":["rebuild:`) ||
		strings.Count(log, `"tool":"done","command":"","args":["…","--manifest","…"]`) != 5 {
		t.Errorf("log: %s", log)
	}
}

// TestWalkTrim uses a hand-written manifest: export lists every known
// program installed on the old machine in need, so a program need names
// stays wanted until it is removed from need too.
func TestWalkTrim(t *testing.T) {
	useTempHome(t)
	walkPath(t, "claude", "curl")
	fakeHome(t)
	manifest := t.TempDir() + "/nutshell.json"
	claude := `{"agent":"claude","marketplace":{"name":"m","source":"o/m"},"id":"p@m","enabled":true}`
	codex := `{"agent":"codex","marketplace":{"name":"m","source":"o/m"},"id":"p@m","enabled":true}`
	write := func(plugins string) {
		writeManifest(t, manifest, `{"tool":"need","section":{"programs":[]}}`, `{"tool":"plugin","section":{"plugins":[`+plugins+`]}}`)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer server.Close()
	url := scout.GitHubURL
	scout.GitHubURL = server.URL
	t.Cleanup(func() { scout.GitHubURL = url })
	gaps := func() string {
		t.Helper()
		return fmt.Sprint(callJSON(t, 0, "scout", "--manifest", manifest)["scout"].(map[string]any)["gaps"])
	}
	write(claude + "," + codex)
	byTool, _ := plan(t, manifest)
	if got := states(t, manifest); got != "need:to-do plugin:blocked" || !strings.Contains(fmt.Sprint(byTool["need"].WouldChange), "codex") ||
		gaps() != "[codex]" {
		t.Errorf("both agents: %s %v, gaps %s", got, byTool["need"], gaps())
	}
	write(claude)
	if got := states(t, manifest); got != "need:done plugin:to-do" || gaps() != "[]" {
		t.Errorf("trimmed: %s, gaps %s", got, gaps())
	}
	if got := callJSON(t, 0, "need", "apply", "--manifest", manifest); got["status"] != "unchanged" {
		t.Errorf("need apply: %v", got)
	}
	if got := callJSON(t, 0, "plugin", "apply", "--manifest", manifest); got["status"] != "changed" {
		t.Errorf("plugin apply: %v", got)
	}
	if calls := readFile(os.Getenv("HOME") + "/fake/calls"); strings.Contains(calls, "curl") || strings.Contains(calls, "codex") {
		t.Errorf("calls: %s", calls)
	}

	// Without git, a git setting and a git source wait for need; a source
	// without a git URL does not need git, so its dry run runs (and fails:
	// nothing is at ~/src/local).
	t.Setenv("PATH", t.TempDir())
	writeManifest(t, manifest, `{"tool":"register","section":{"sources":[{"name":"local","kind":"content"}]}}`,
		`{"tool":"setting","section":{"settings":{"git.format.signoff":true},"codex_rules":[]}}`)
	if got := states(t, manifest); got != "register:failed setting:blocked" {
		t.Errorf("without git: %s", got)
	}
	writeManifest(t, manifest, `{"tool":"register","section":{"sources":[{"name":"r","kind":"content","git":"https://example.invalid/r.git"}]}}`)
	if byTool, _ := plan(t, manifest); fmt.Sprint(byTool["register"].BlockedBy) != "[need]" {
		t.Errorf("git source without git: %v", byTool["register"])
	}
}
