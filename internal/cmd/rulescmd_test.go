// Layer 2 (tools) links the agents' rule files with rules, in a temporary
// HOME: a fresh home gets links; a second apply is unchanged; a regular file
// in place is a conflict and stays untouched; --replace backs it up first and
// then links; a partial agent list touches only those agents; export takes the
// file the first linked agent uses and always lists all three agents. Run go
// test -run '^TestRules$'.
package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestRules(t *testing.T) {
	useTempHome(t)
	home := os.Getenv("HOME")
	src := t.TempDir()
	if err := os.MkdirAll(src+"/rules", 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src+"/rules/global.md", []byte("rules\n"), 0644); err != nil {
		t.Fatal(err)
	}
	callJSON(t, 0, "register", "setup", "--kind", "content", "--path", src)
	target := src + "/rules/global.md"
	paths := map[string]string{"claude": home + "/.claude/CLAUDE.md", "codex": home + "/.codex/AGENTS.md",
		"agy": home + "/.gemini/config/GEMINI.md"}
	linked := func(agent string) bool {
		got, err := os.Readlink(paths[agent])
		return err == nil && got == target
	}
	link := func(code int, args ...string) map[string]any {
		t.Helper()
		return callJSON(t, code, append([]string{"rules", "link", "--source", "setup", "--path", "rules/global.md"}, args...)...)
	}
	apply := func(code int, section string, args ...string) map[string]any {
		t.Helper()
		stdin = strings.NewReader(section)
		defer func() { stdin = os.Stdin }()
		return callJSON(t, code, append([]string{"rules", "apply"}, args...)...)
	}
	const all = `{"source":"setup","path":"rules/global.md","agents":["claude","codex","agy"]}`

	// A partial agent list touches only those agents.
	if got := link(0, "--agents", "codex"); got["status"] != "changed" || !linked("codex") {
		t.Errorf("codex only: %v", got)
	}
	for _, agent := range []string{"claude", "agy"} {
		if _, err := os.Lstat(paths[agent]); err == nil {
			t.Errorf("%s touched by a codex-only link", agent)
		}
	}

	// A dry run changes nothing; a fresh home gets every link, folders included;
	// a second apply is unchanged.
	if got := apply(0, all, "--dry-run"); got["status"] != "changed" || len(got["changes"].([]any)) != 2 || linked("claude") {
		t.Errorf("dry run: %v", got)
	}
	got := apply(0, all)
	wantChanges := []any{
		map[string]any{"agent": "claude", "path": paths["claude"], "action": "link", "target": target},
		map[string]any{"agent": "agy", "path": paths["agy"], "action": "link", "target": target},
	}
	if got["status"] != "changed" || !reflect.DeepEqual(got["changes"], wantChanges) || !linked("claude") || !linked("agy") {
		t.Errorf("fresh home: %v", got)
	}
	if got := apply(0, all); !reflect.DeepEqual(got, map[string]any{"status": "unchanged", "changes": []any{}, "pending": []any{},
		"conflicts": []any{}, "failures": []any{}, "blocked_by": []any{}}) {
		t.Errorf("second apply: %v", got)
	}
	if got := link(0, "--agents", "claude,codex,agy"); got["status"] != "unchanged" {
		t.Errorf("second link: %v", got)
	}
	if got := callJSON(t, 0, "rules", "link", "--source", "setup", "--path", "rules/./global.md", "--agents", "claude"); got["status"] != "unchanged" {
		t.Errorf("same file, path not clean: %v", got)
	}
	managed, _ := os.ReadFile(os.Getenv("XDG_STATE_HOME") + "/nutshell/managed.json")
	for _, agent := range []string{"claude", "codex", "agy"} {
		if !strings.Contains(string(managed), `"path": "`+paths[agent]+`"`) {
			t.Errorf("%s not recorded as managed: %s", agent, managed)
		}
	}

	// Writes are logged with their values hidden; a dry run is not logged.
	data, _ := os.ReadFile(os.Getenv("XDG_STATE_HOME") + "/nutshell/log.jsonl")
	var logged []string
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var e struct {
			Tool, Command string
			Args          []string
		}
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatal(err)
		}
		if e.Tool == "rules" {
			logged = append(logged, strings.Join(append([]string{e.Command}, e.Args...), " "))
		}
	}
	linkLine := "link --source … --path … --agents …"
	if !reflect.DeepEqual(logged, []string{linkLine, "apply", "apply", linkLine, linkLine}) {
		t.Errorf("log: %q", logged)
	}

	// A regular file or another link in place is a conflict and stays as it
	// is; the other agents are still linked.
	os.Remove(paths["claude"])
	os.Remove(paths["agy"])
	if err := os.WriteFile(paths["claude"], []byte("mine\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/elsewhere", paths["codex"]+".tmp"); err != nil {
		t.Fatal(err)
	}
	os.Remove(paths["codex"])
	os.Rename(paths["codex"]+".tmp", paths["codex"])
	got = apply(3, all)
	if conflicts := got["conflicts"].([]any); got["status"] != "conflict" || len(conflicts) != 2 || !linked("agy") {
		t.Errorf("conflicts: %v", got)
	}
	for _, c := range got["conflicts"].([]any) {
		if c.(map[string]any)["target"] != target {
			t.Errorf("conflict without the wanted target: %v", c)
		}
	}
	if data, _ := os.ReadFile(paths["claude"]); string(data) != "mine\n" {
		t.Errorf("claude's file changed: %q", data)
	}
	if got, _ := os.Readlink(paths["codex"]); got != "/elsewhere" {
		t.Errorf("codex's link changed: %q", got)
	}

	// --replace moves each one into backups/<date>/ under its path in HOME (a
	// link stays a link, a folder moves whole), never over an earlier backup,
	// and then links.
	backups := os.Getenv("XDG_STATE_HOME") + "/nutshell/backups/" + time.Now().Format("2006-01-02")
	if err := os.MkdirAll(backups+"/.claude", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(backups+"/.claude/CLAUDE.md", []byte("older\n"), 0644); err != nil {
		t.Fatal(err)
	}
	os.Remove(paths["agy"])
	if err := os.MkdirAll(paths["agy"]+"/notes", 0755); err != nil {
		t.Fatal(err)
	}
	got = apply(0, all, "--replace")
	if got["status"] != "changed" || len(got["changes"].([]any)) != 3 || !linked("claude") || !linked("codex") || !linked("agy") {
		t.Errorf("replace: %v", got)
	}
	if info, err := os.Stat(backups + "/.gemini/config/GEMINI.md/notes"); err != nil || !info.IsDir() {
		t.Errorf("agy's folder is not in the backup: %v", err)
	}
	if data, _ := os.ReadFile(backups + "/.claude/CLAUDE.md.1"); string(data) != "mine\n" {
		t.Errorf("claude's backup: %q", data)
	}
	if data, _ := os.ReadFile(backups + "/.claude/CLAUDE.md"); string(data) != "older\n" {
		t.Errorf("earlier backup changed: %q", data)
	}
	if got, _ := os.Readlink(backups + "/.codex/AGENTS.md"); got != "/elsewhere" {
		t.Errorf("codex's backup is not the link: %q", got)
	}
	for _, c := range got["changes"].([]any) {
		if c := c.(map[string]any); c["action"] != "replace" || !strings.HasPrefix(c["backup"].(string), backups) {
			t.Errorf("replace change: %v", c)
		}
	}

	// export takes the file of the first agent linked into a registered source
	// and lists all three agents, whatever the others are; applied to the same
	// home, the regular file is a conflict and stays; applied as is to a new
	// home whose source is a copy, with the original unreadable, all three link
	// to the copy.
	os.Remove(paths["claude"])
	os.Remove(paths["agy"])
	os.WriteFile(paths["agy"], []byte("mine\n"), 0644)
	got = callJSON(t, 0, "rules", "export")
	want := map[string]any{"source": "setup", "path": "rules/global.md", "agents": []any{"claude", "codex", "agy"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("export: %v", got)
	}
	if got := apply(3, all); got["status"] != "conflict" || len(got["conflicts"].([]any)) != 1 || !linked("claude") {
		t.Errorf("apply on the old home: %v", got)
	}
	if data, _ := os.ReadFile(paths["agy"]); string(data) != "mine\n" {
		t.Errorf("agy's file changed: %q", data)
	}
	exported, _ := json.Marshal(got)
	state := os.Getenv("XDG_STATE_HOME")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	moved := t.TempDir()
	if err := os.MkdirAll(moved+"/rules", 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(moved+"/rules/global.md", []byte("rules\n"), 0644); err != nil {
		t.Fatal(err)
	}
	callJSON(t, 0, "register", "setup", "--kind", "content", "--path", moved)
	if err := os.Chmod(src, 0); err != nil {
		t.Fatal(err)
	}
	got = apply(0, string(exported))
	os.Chmod(src, 0755)
	home = os.Getenv("HOME")
	for agent, path := range map[string]string{"claude": "/.claude/CLAUDE.md", "codex": "/.codex/AGENTS.md", "agy": "/.gemini/config/GEMINI.md"} {
		if link, _ := os.Readlink(home + path); got["status"] != "changed" || link != moved+"/rules/global.md" {
			t.Errorf("new home, %s: %q, %v", agent, link, got)
		}
	}
	// With no agent linked into a registered source, export is an empty section,
	// and applying it is unchanged.
	t.Setenv("HOME", t.TempDir())
	if got := callJSON(t, 0, "rules", "export"); !reflect.DeepEqual(got, map[string]any{"agents": []any{}}) {
		t.Errorf("empty export: %v", got)
	}
	if got := apply(0, `{"agents":[]}`); got["status"] != "unchanged" {
		t.Errorf("empty apply: %v", got)
	}
	t.Setenv("XDG_STATE_HOME", state)

	// An unregistered source blocks (exit 4) and a missing file fails, both
	// without touching anything; bad arguments are refused.
	t.Setenv("HOME", t.TempDir())
	home = os.Getenv("HOME")
	if got := apply(4, `{"source":"absent","path":"rules/global.md","agents":["claude"]}`); got["status"] != "blocked" ||
		!reflect.DeepEqual(got["blocked_by"], []any{"register"}) {
		t.Errorf("unregistered source: %v", got)
	}
	if got := apply(1, `{"source":"setup","path":"rules/none.md","agents":["claude"]}`); got["status"] != "failed" {
		t.Errorf("missing file: %v", got)
	}
	if entries, _ := os.ReadDir(home); len(entries) != 0 {
		t.Errorf("home changed: %v", entries)
	}
	for _, args := range [][]string{{"--agents", "gemini"}, {"--agents", "claude,claude"}, {"--agents", ""}, {"--agents", "claude", "x"}} {
		if got := link(1, args...); got["error"].(map[string]any)["code"] != "invalid_arguments" {
			t.Errorf("%q: %v", args, got)
		}
	}
	for _, section := range []string{`{"source":"setup","path":"../x","agents":["claude"]}`, `{"source":"setup","path":"/etc/x","agents":["claude"]}`,
		`{"source":"setup","path":"rules/global.md","agents":["gemini"]}`, `{"source":"","path":"x","agents":["claude"]}`, `{"source":"setup","path":"rules/global.md","agents":["claude"],"x":1}`} {
		if got := apply(1, section); got["error"].(map[string]any)["code"] != "invalid_arguments" {
			t.Errorf("section %s: %v", section, got)
		}
	}
	if got := callJSON(t, 1, "rules", "apply", "--force"); got["error"].(map[string]any)["code"] != "invalid_arguments" {
		t.Errorf("apply --force: %v", got)
	}
}

// TestRulesEdges covers what rules refuses or works around: a rule file that
// is the source file itself, a source file that leads outside its source, a
// source registered through link/.., a relative link in an agent folder that
// is itself a link, a HOME that is not a folder, a managed.json that cannot be
// read, a state folder reached through link/.., and how the log tells a dry
// run. Run go test -run '^TestRulesEdges$'.
func TestRulesEdges(t *testing.T) {
	useTempHome(t)
	home := os.Getenv("HOME")
	apply := func(code int, section string, args ...string) map[string]any {
		t.Helper()
		stdin = strings.NewReader(section)
		defer func() { stdin = os.Stdin }()
		return callJSON(t, code, append([]string{"rules", "apply"}, args...)...)
	}
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}

	// A rule file that is the source file itself fails and stays, even with
	// --replace.
	write(home+"/.codex/AGENTS.md", "mine\n")
	callJSON(t, 0, "register", "codexdir", "--kind", "content", "--path", home+"/.codex")
	if got := callJSON(t, 1, "rules", "link", "--source", "codexdir", "--path", "AGENTS.md", "--agents", "codex", "--replace"); got["status"] != "failed" {
		t.Errorf("source file itself: %v", got)
	}
	if data, err := os.ReadFile(home + "/.codex/AGENTS.md"); err != nil || string(data) != "mine\n" {
		t.Errorf("the source file changed: %q, %v", data, err)
	}
	// So does a rule file the source file is reached through, as the link the
	// section names or further along, also in a dry run.
	os.Remove(home + "/.codex/AGENTS.md")
	write(home+"/.codex/global.md", "mine\n")
	if err := os.Symlink("global.md", home+"/.codex/AGENTS.md"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("AGENTS.md", home+"/.codex/via.md"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(home+"/.codex/sub/../AGENTS.md", home+"/.codex/absolute.md"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(home+"/.codex/sub", 0755); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"AGENTS.md", "via.md", "absolute.md"} {
		if got := callJSON(t, 1, "rules", "link", "--source", "codexdir", "--path", path, "--agents", "codex", "--replace"); got["status"] != "failed" {
			t.Errorf("source file through %s: %v", path, got)
		}
		if link, _ := os.Readlink(home + "/.codex/AGENTS.md"); link != "global.md" {
			t.Errorf("source file through %s: the rule file is now %q", path, link)
		}
	}
	for _, path := range []string{"AGENTS.md", "via.md", "absolute.md"} {
		if got := apply(1, `{"source":"codexdir","path":"`+path+`","agents":["codex"]}`, "--dry-run", "--replace"); got["status"] != "failed" {
			t.Errorf("source file through %s, dry run: %v", path, got)
		}
	}
	callJSON(t, 0, "unregister", "codexdir")

	// A file that is a link out of its source, or not a regular file, fails; a
	// source registered as link/.. is the folder the kernel finds there, not the
	// lexical one.
	parent, dir := linkedDir(t)
	write(parent+"/rules/global.md", "physical\n")
	write(filepath.Dir(dir)+"/rules/global.md", "lexical\n")
	write(parent+"/outside.md", "outside\n")
	if err := os.Symlink(parent+"/outside.md", parent+"/rules/out.md"); err != nil {
		t.Fatal(err)
	}
	callJSON(t, 0, "register", "linked", "--kind", "content", "--path", dir+"/..")
	callJSON(t, 0, "register", "inner", "--kind", "content", "--path", parent+"/rules")
	if err := syscall.Mkfifo(parent+"/rules/fifo.md", 0644); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"out.md", "fifo.md"} {
		if got := apply(1, `{"source":"inner","path":"`+path+`","agents":["claude"]}`); got["status"] != "failed" {
			t.Errorf("%s: %v", path, got)
		}
	}
	if err := os.MkdirAll(home+"/.claude", 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(parent+"/rules/fifo.md", home+"/.claude/CLAUDE.md"); err != nil {
		t.Fatal(err)
	}
	if got := callJSON(t, 0, "rules", "export"); !reflect.DeepEqual(got, map[string]any{"agents": []any{}}) {
		t.Errorf("export of a link to a fifo: %v", got)
	}
	os.Remove(home + "/.claude/CLAUDE.md")
	callJSON(t, 0, "unregister", "inner")
	if got := apply(0, `{"source":"linked","path":"rules/global.md","agents":["claude"]}`); got["status"] != "changed" {
		t.Errorf("source through link/..: %v", got)
	}
	if data, _ := os.ReadFile(home + "/.claude/CLAUDE.md"); string(data) != "physical\n" {
		t.Errorf("source through link/.. reads %q", data)
	}
	want := map[string]any{"source": "linked", "path": "rules/global.md", "agents": []any{"claude", "codex", "agy"}}
	if got := callJSON(t, 0, "rules", "export"); !reflect.DeepEqual(got, want) {
		t.Errorf("export through link/..: %v", got)
	}

	// A relative link counts from the folder it is really in, and its .. after
	// a link goes where the kernel goes; that folder registered by its real
	// path still holds the rule file.
	t.Setenv("HOME", t.TempDir())
	home = os.Getenv("HOME")
	base := t.TempDir()
	write(base+"/src/rules/global.md", "rules\n")
	if err := os.MkdirAll(base+"/src/sub", 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(base+"/codex", 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(base+"/src/sub", base+"/codex/jump"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("jump/../rules/global.md", base+"/codex/AGENTS.md"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(base+"/codex", home+"/.codex"); err != nil {
		t.Fatal(err)
	}
	callJSON(t, 0, "register", "relative", "--kind", "content", "--path", base+"/src")
	want = map[string]any{"source": "relative", "path": "rules/global.md", "agents": []any{"claude", "codex", "agy"}}
	if got := callJSON(t, 0, "rules", "export"); !reflect.DeepEqual(got, want) {
		t.Errorf("export through a linked agent folder: %v", got)
	}
	callJSON(t, 0, "register", "codexreal", "--kind", "content", "--path", base)
	if got := callJSON(t, 1, "rules", "link", "--source", "codexreal", "--path", "codex/AGENTS.md", "--agents", "codex", "--replace"); got["status"] != "failed" ||
		!strings.Contains(got["failures"].([]any)[0].(map[string]any)["message"].(string), "reached through the rule file") {
		t.Errorf("source file through a linked agent folder: %v", got)
	}
	callJSON(t, 0, "unregister", "codexreal")

	// A HOME that is not an absolute folder is an error, except for an empty
	// section, which needs no HOME.
	for _, bad := range []string{"relative", "", base + "/missing"} {
		t.Setenv("HOME", bad)
		if got := apply(1, `{"source":"relative","path":"rules/global.md","agents":["claude"]}`); got["error"].(map[string]any)["code"] != "state_error" {
			t.Errorf("HOME %q, apply: %v", bad, got)
		}
		if got := callJSON(t, 1, "rules", "export"); got["error"].(map[string]any)["code"] != "state_error" {
			t.Errorf("HOME %q, export: %v", bad, got)
		}
		if got := apply(0, `{"agents":[]}`); got["status"] != "unchanged" {
			t.Errorf("HOME %q, empty section: %v", bad, got)
		}
	}

	// When managed.json cannot be updated, the links made are still reported,
	// with a failure.
	t.Setenv("HOME", t.TempDir())
	home = os.Getenv("HOME")
	write(os.Getenv("XDG_STATE_HOME")+"/nutshell/managed.json", "{")
	got := apply(1, `{"source":"relative","path":"rules/global.md","agents":["claude","codex","agy"]}`)
	if got["status"] != "failed" || len(got["changes"].([]any)) != 3 || len(got["failures"].([]any)) != 1 {
		t.Errorf("managed.json unreadable: %v", got)
	}
	if link, _ := os.Readlink(home + "/.claude/CLAUDE.md"); link != base+"/src/rules/global.md" {
		t.Errorf("link not made: %q", link)
	}

	// Backups go to the state folder the kernel finds through link/...
	parent, dir = linkedDir(t)
	t.Setenv("XDG_STATE_HOME", dir+"/../state")
	t.Setenv("HOME", t.TempDir())
	home = os.Getenv("HOME")
	callJSON(t, 0, "register", "relative", "--kind", "content", "--path", base+"/src")
	write(home+"/.claude/CLAUDE.md", "mine\n")
	if got := apply(0, `{"source":"relative","path":"rules/global.md","agents":["claude"]}`, "--replace"); got["status"] != "changed" {
		t.Errorf("replace with state through link/..: %v", got)
	}
	backup := parent + "/state/nutshell/backups/" + time.Now().Format("2006-01-02") + "/.claude/CLAUDE.md"
	if data, err := os.ReadFile(backup); err != nil || string(data) != "mine\n" {
		t.Errorf("backup with state through link/..: %q, %v", data, err)
	}

	// The log reads --dry-run as the command does.
	for _, tc := range []struct {
		args  []string
		write bool
	}{
		{[]string{"rules", "apply"}, true},
		{[]string{"rules", "apply", "--dry-run"}, false},
		{[]string{"rules", "apply", "-dry-run"}, false},
		{[]string{"rules", "apply", "--dry-run=true"}, false},
		{[]string{"rules", "apply", "--dry-run", "--dry-run=false"}, true},
		{[]string{"rules", "link", "--dry-run"}, true},
	} {
		if _, _, _, write := builtinWrite(tc.args); write != tc.write {
			t.Errorf("%q logged %v, want %v", tc.args, write, tc.write)
		}
	}
}
