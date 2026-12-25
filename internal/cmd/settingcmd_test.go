// Layer 2 (tools) reads and sets allowlisted settings with setting, through
// cfgfile, in a temporary HOME with GIT_CONFIG_GLOBAL pointing at a fixture:
// export from a fixture holding a set of keys gives exactly those keys and
// values and no credential, withholds by name a value that may hold one, and
// withholds, by line, rules that may hold one or are not one line; a key off
// the allowlist is refused; set changes one value and keeps every other byte,
// comments included; apply leaves a value that differs as a conflict, byte
// for byte, and changes it with --replace; within one run a file is backed up
// once, before its first change, and the backup holds the original; when the
// backup fails the file is not changed; text inside a multi-line TOML value
// is not taken for a key; a linked config stays a link and the change goes
// through it; git, a native command, edits its file after the save, reads
// through includes, fails when a later include overrides its write, and reads
// a bare boolean as true; an absent file is noted absent and created, under a
// linked HOME too; the export applies on an empty home and exports the same;
// a file inside a registered source is not written; without git a section
// with git settings is blocked before any write; git lfs settings require
// git-lfs, so plan holds them back until need installs it; the log never
// holds a value. TestSettingUnset: a setting whose wanted value is null is
// pending until it is set to any value, the tool checks it again itself, and
// apply writes nothing for it. TestSettingReviewOrder: review.order takes
// known reviewers, each once, given with commas or spaces, stores them as a
// JSON list, and each reviewer it lists is a program the section requires.
// Run go test -run '^TestSetting'.
package cmd

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Boy1ngChen/nutshell/internal/setting"
)

const (
	codexFixture = `model = "model-a" # the main model
model_reasoning_effort = "high"
approval_policy = "on-request"
sandbox_mode = "workspace-write"
project_doc_max_bytes = 40000
[marketplaces.claude-plugins-official]
source = "anthropics/claude-plugins-official"
[tui]
model = "not top-level"
`
	claudeFixture = `{
  "enabledPlugins": {
    "superpowers@claude-plugins-official": true
  },
  "hooks": {},
  "statusLine": {"type": "command", "command": "x"},
  "model": "model-b",
  "effortLevel": "high",
  "modelSettings": {
    "model-c": {
      "effortLevel": "xhigh"
    }
  },
  "skipDangerousModePermissionPrompt": true,
  "switchModelsOnFlag": false
}
`
	gitFixture = `[credential "https://github.com"]
	helper = !/usr/bin/gh auth git-credential
[user]
	name = Someone
	email = someone@example.invalid
[filter "lfs"]
	required = true
	clean = git-lfs clean -- %f
	smudge = git-lfs smudge -- %f
	process = git-lfs filter-process
[format]
	signoff = true
`
	rulesFixture = `prefix_rule(pattern=["gh", "pr", "view"], decision="allow")
prefix_rule(pattern=["gh", "api", "repos/o/r/actions/runs/1/jobs"], decision="allow")
prefix_rule(pattern=["git", "fetch"], decision="allow")
prefix_rule(pattern=["git", "push", "-u", "origin"], decision="allow")
`
	// Rules export must withhold: lines 5 to 9 may hold a credential, 10 has
	// a comment after it, 11 starts a rule that spans lines.
	rulesWithheld = `prefix_rule(pattern=["curl", "-H", "Authorization: Bearer SECRET-MARKER-R"], decision="allow")
prefix_rule(pattern=["git", "clone", "https://u:SECRET-MARKER-U@example.invalid/r"], decision="allow")
prefix_rule(pattern=["curl", "--user", "alice:NEUTRAL-1"], decision="allow")
prefix_rule(pattern=["curl", "-u", "bob:NEUTRAL-2"], decision="allow")
prefix_rule(pattern=['curl', '--user', 'carol:NEUTRAL-3'], decision='allow')
prefix_rule(pattern=["ls"], decision="allow") # one-off
prefix_rule(
    pattern=["make"],
    decision="allow",
)
`
)

func TestSetting(t *testing.T) {
	path := os.Getenv("PATH")
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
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
	apply := func(code int, section string, args ...string) map[string]any {
		t.Helper()
		stdin = strings.NewReader(section)
		defer func() { stdin = os.Stdin }()
		return callJSON(t, code, append([]string{"setting", "apply"}, args...)...)
	}
	fixture := func() (home string) {
		useTempHome(t)
		home = os.Getenv("HOME")
		write(home+"/.codex/config.toml", codexFixture)
		write(home+"/.claude/settings.json", claudeFixture)
		write(home+"/.gitconfig", gitFixture)
		write(home+"/.codex/rules/default.rules", rulesFixture+rulesWithheld)
		return home
	}
	backups := func() string {
		return os.Getenv("XDG_STATE_HOME") + "/nutshell/backups/" + time.Now().Format("2006-01-02")
	}
	files := func(dir string) []string {
		var found []string
		filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				found = append(found, strings.TrimPrefix(path, dir+"/"))
			}
			return nil
		})
		return found
	}
	unchanged := map[string]any{"status": "unchanged", "changes": []any{}, "pending": []any{}, "conflicts": []any{}, "failures": []any{},
		"blocked_by": []any{}}

	// The first export from the fixture's keys holds exactly these, and nothing
	// of the credential helper or the user.
	home := fixture()
	want := map[string]any{
		"settings": map[string]any{
			"codex.model": "model-a", "codex.model_reasoning_effort": "high", "codex.approval_policy": "on-request",
			"codex.sandbox_mode": "workspace-write", "codex.project_doc_max_bytes": 40000.0,
			"claude.model": "model-b", "claude.effortLevel": "high",
			"claude.modelSettings":                     map[string]any{"model-c": map[string]any{"effortLevel": "xhigh"}},
			"claude.skipDangerousModePermissionPrompt": true, "claude.switchModelsOnFlag": false,
			"git.filter.lfs.required": "true", "git.filter.lfs.clean": "git-lfs clean -- %f",
			"git.filter.lfs.smudge": "git-lfs smudge -- %f", "git.filter.lfs.process": "git-lfs filter-process",
			"git.format.signoff": "true",
		},
		"codex_rules": []any{
			`prefix_rule(pattern=["gh", "pr", "view"], decision="allow")`,
			`prefix_rule(pattern=["gh", "api", "repos/o/r/actions/runs/1/jobs"], decision="allow")`,
			`prefix_rule(pattern=["git", "fetch"], decision="allow")`,
			`prefix_rule(pattern=["git", "push", "-u", "origin"], decision="allow")`,
		},
	}
	exported := callJSON(t, 0, "setting", "export")
	withheld := []any{map[string]any{"line": 5.0, "reason": "rule may hold a credential"},
		map[string]any{"line": 6.0, "reason": "rule may hold a credential"},
		map[string]any{"line": 7.0, "reason": "rule may hold a credential"},
		map[string]any{"line": 8.0, "reason": "rule may hold a credential"},
		map[string]any{"line": 9.0, "reason": "rule may hold a credential"},
		map[string]any{"line": 10.0, "reason": "rule is not one prefix_rule(...) line"},
		map[string]any{"line": 11.0, "reason": "rule is not one prefix_rule(...) line"}}
	if !reflect.DeepEqual(exported["withheld_rules"], withheld) {
		t.Errorf("withheld rules: %v", exported["withheld_rules"])
	}
	delete(exported, "withheld_rules")
	if !reflect.DeepEqual(exported, want) {
		t.Errorf("export: %v", exported)
	}
	if text, _ := json.Marshal(exported); strings.Contains(string(text), "someone@") || strings.Contains(string(text), "git-credential") ||
		strings.Contains(string(text), "SECRET-MARKER") || strings.Contains(string(text), "NEUTRAL") {
		t.Errorf("export holds a credential or the user: %s", text)
	}
	exported["withheld_rules"] = withheld
	if got := callJSON(t, 0, "setting", "get", "claude.switchModelsOnFlag"); !reflect.DeepEqual(got, map[string]any{"settings": map[string]any{"claude.switchModelsOnFlag": false}}) {
		t.Errorf("get: %v", got)
	}
	if got := callJSON(t, 0, "setting", "get", "git.init.defaultBranch"); !reflect.DeepEqual(got, map[string]any{"settings": map[string]any{}}) {
		t.Errorf("get of an unset key: %v", got)
	}

	// A key off the allowlist is refused by get, set and apply, and nothing
	// changes.
	for _, args := range [][]string{{"get", "git.http.extraHeader"}, {"set", "git.http.extraHeader", "Authorization: x"},
		{"get", "claude.hooks"}, {"set", "claude.enabledPlugins", "{}"}, {"get", "git.filter.lfs"}, {"get", "git.filter.lfs.token"}} {
		if got := callJSON(t, 1, append([]string{"setting"}, args...)...); got["error"].(map[string]any)["code"] != "invalid_arguments" {
			t.Errorf("%q: %v", args, got)
		}
	}
	if got := apply(1, `{"settings":{"git.http.extraHeader":"x"},"codex_rules":[]}`); got["error"] == nil {
		t.Errorf("apply off the allowlist: %v", got)
	}
	if read(home+"/.gitconfig") != gitFixture {
		t.Error("a refused key changed the git config")
	}

	// set changes one value and keeps every other byte: the comment after it,
	// the key of the same name in a table, the JSON layout. The file is
	// backed up before its first change, once in a run.
	got := callJSON(t, 0, "setting", "set", "codex.model", "model-new")
	wantChanges := []any{map[string]any{"key": "codex.model", "path": home + "/.codex/config.toml", "action": "set",
		"backup": backups() + "/.codex/config.toml"}}
	if !reflect.DeepEqual(got["changes"], wantChanges) ||
		read(home+"/.codex/config.toml") != strings.Replace(codexFixture, `"model-a" #`, `"model-new" #`, 1) {
		t.Errorf("set codex.model: %v\n%s", got, read(home+"/.codex/config.toml"))
	}
	if read(backups()+"/.codex/config.toml") != codexFixture {
		t.Error("the backup is not the original")
	}
	callJSON(t, 0, "setting", "set", "claude.modelSettings", `{"model-c":{"effortLevel":"high"},"x":{}}`)
	callJSON(t, 0, "setting", "set", "claude.switchModelsOnFlag", "true")
	wantJSON := strings.Replace(strings.Replace(claudeFixture, `"switchModelsOnFlag": false`, `"switchModelsOnFlag": true`, 1),
		"{\n    \"model-c\": {\n      \"effortLevel\": \"xhigh\"\n    }\n  }",
		"{\n    \"model-c\": {\n      \"effortLevel\": \"high\"\n    },\n    \"x\": {}\n  }", 1)
	if read(home+"/.claude/settings.json") != wantJSON {
		t.Errorf("settings.json:\n%s", read(home+"/.claude/settings.json"))
	}
	if got := callJSON(t, 0, "setting", "set", "codex.model", "model-new"); !reflect.DeepEqual(got, unchanged) {
		t.Errorf("second set: %v", got)
	}
	// apply leaves values that differ as conflicts, showing both, and
	// changes nothing; a value that may hold a credential is not shown.
	before := read(home + "/.codex/config.toml")
	old := files(backups())
	got = apply(3, `{"settings":{"codex.sandbox_mode":"read-only","codex.project_doc_max_bytes":32768,"git.filter.lfs.clean":"x --token=t"},"codex_rules":[]}`)
	reason := "set to another value, which nutshell did not set; use --replace to change it (the file is backed up first)"
	wantConflicts := []any{
		map[string]any{"key": "codex.project_doc_max_bytes", "path": home + "/.codex/config.toml", "current": 40000.0, "wanted": 32768.0, "reason": reason},
		map[string]any{"key": "codex.sandbox_mode", "path": home + "/.codex/config.toml", "current": "workspace-write", "wanted": "read-only", "reason": reason},
		map[string]any{"key": "git.filter.lfs.clean", "path": home + "/.gitconfig", "reason": reason}}
	if got["status"] != "conflict" || !reflect.DeepEqual(got["conflicts"], wantConflicts) || len(got["changes"].([]any)) != 0 ||
		read(home+"/.codex/config.toml") != before || read(home+"/.gitconfig") != gitFixture || len(files(backups())) != len(old) {
		t.Errorf("apply over differing values: %v", got)
	}
	// With --replace, two changes to one file in one run: one new backup,
	// holding the file as it was before the run.
	got = apply(0, `{"settings":{"codex.sandbox_mode":"read-only","codex.project_doc_max_bytes":32768},"codex_rules":[]}`, "--replace")
	added := files(backups())[len(old):]
	if len(got["changes"].([]any)) != 2 || !reflect.DeepEqual(added, []string{".codex/config.toml.1"}) ||
		read(backups()+"/.codex/config.toml.1") != before {
		t.Errorf("two edits: %v, new backups %v", got, added)
	}
	for _, c := range got["changes"].([]any) {
		if c.(map[string]any)["backup"] != backups()+"/.codex/config.toml.1" {
			t.Errorf("change without the run's backup: %v", c)
		}
	}
	// A multi-line value cannot be edited: failed, file unchanged.
	write(home+"/.codex/config.toml", "model = \"\"\"\nx\"\"\"\n")
	if got := callJSON(t, 1, "setting", "set", "codex.model", "y"); got["status"] != "failed" || read(home+"/.codex/config.toml") != "model = \"\"\"\nx\"\"\"\n" {
		t.Errorf("multi-line value: %v", got)
	}
	// A key of the same name in a table is not the top-level key; a new key
	// goes first, before any table.
	write(home+"/.codex/config.toml", "[tui]\nmodel = \"t\"\n")
	if got := callJSON(t, 0, "setting", "get", "codex.model"); !reflect.DeepEqual(got, map[string]any{"settings": map[string]any{}}) {
		t.Errorf("get of a key in a table: %v", got)
	}
	callJSON(t, 0, "setting", "set", "codex.model", "top")
	if read(home+"/.codex/config.toml") != "model = \"top\"\n[tui]\nmodel = \"t\"\n" {
		t.Errorf("new key: %q", read(home+"/.codex/config.toml"))
	}
	// Lines inside another key's multi-line string or array are part of
	// that value, not keys or table headers.
	multi := "developer_instructions = \"\"\"\nsay \\\"\"\" here\nmodel = \"example\"\n[x]\n\"\"\"\nnotify = [\n  \"a]\", # ]\n  [1],\n]\n" +
		"cmd = [\"sh\", \"\"\"say \"hi\"\"\"\"]\nlit = ['''a''''']\nmodel = 'real'\n"
	write(home+"/.codex/config.toml", multi)
	if got := callJSON(t, 0, "setting", "get", "codex.model"); !reflect.DeepEqual(got, map[string]any{"settings": map[string]any{"codex.model": "real"}}) {
		t.Errorf("get after a multi-line value: %v", got)
	}
	callJSON(t, 0, "setting", "set", "codex.model", "new")
	if read(home+"/.codex/config.toml") != strings.Replace(multi, "'real'", `"new"`, 1) {
		t.Errorf("set after a multi-line value: %q", read(home+"/.codex/config.toml"))
	}

	// When the backup cannot be made, the file is not changed, and every
	// later change to it in the run is skipped too.
	home = fixture()
	write(os.Getenv("XDG_STATE_HOME")+"/nutshell/backups", "a file where the backups go\n")
	got = apply(1, `{"settings":{"codex.model":"a","codex.sandbox_mode":"b"},"codex_rules":[]}`, "--replace")
	failures := got["failures"].([]any)
	if len(failures) != 2 || len(got["changes"].([]any)) != 0 || read(home+"/.codex/config.toml") != codexFixture {
		t.Errorf("backup failure: %v", got)
	}
	for _, f := range failures {
		if !strings.Contains(f.(map[string]any)["message"].(string), "nothing is written to it") {
			t.Errorf("failure: %v", f)
		}
	}

	// A linked config stays a link; the change goes through it and the
	// backup is a copy of the contents.
	home = fixture()
	write(home+"/dotfiles/config.toml", codexFixture)
	os.Remove(home + "/.codex/config.toml")
	if err := os.Symlink(home+"/dotfiles/config.toml", home+"/.codex/config.toml"); err != nil {
		t.Fatal(err)
	}
	callJSON(t, 0, "setting", "set", "codex.model", "linked")
	if link, _ := os.Readlink(home + "/.codex/config.toml"); link != home+"/dotfiles/config.toml" ||
		!strings.HasPrefix(read(home+"/dotfiles/config.toml"), `model = "linked"`) {
		t.Errorf("linked config: link %q, %q", link, read(home+"/dotfiles/config.toml"))
	}
	if info, err := os.Lstat(backups() + "/.codex/config.toml"); err != nil || !info.Mode().IsRegular() || read(backups()+"/.codex/config.toml") != codexFixture {
		t.Errorf("backup of a linked config: %v %v", info, err)
	}
	// A native command, git config, edits the file after the save: the
	// backup holds the original, and a linked git config stays a link.
	write(home+"/dotfiles/gitconfig", gitFixture)
	os.Remove(home + "/.gitconfig")
	if err := os.Symlink(home+"/dotfiles/gitconfig", home+"/.gitconfig"); err != nil {
		t.Fatal(err)
	}
	got = callJSON(t, 0, "setting", "set", "git.format.signoff", "false")
	if link, _ := os.Readlink(home + "/.gitconfig"); got["status"] != "changed" || link != home+"/dotfiles/gitconfig" ||
		!strings.Contains(read(home+"/dotfiles/gitconfig"), "signoff = false") || read(backups()+"/.gitconfig") != gitFixture {
		t.Errorf("git: %v, link %q\n%s", got, link, read(home+"/dotfiles/gitconfig"))
	}
	// A config file inside a registered source is not written.
	callJSON(t, 0, "register", "dotfiles", "--kind", "content", "--path", home+"/dotfiles")
	if got := callJSON(t, 1, "setting", "set", "codex.model", "inside"); got["status"] != "failed" ||
		!strings.HasPrefix(read(home+"/dotfiles/config.toml"), `model = "linked"`) {
		t.Errorf("inside a source: %v", got)
	}

	// git reads through [include], and reads a bare boolean as true.
	home = fixture()
	write(home+"/.gitconfig", "[format]\n\tsignoff\n[include]\n\tpath = more.gitconfig\n")
	write(home+"/more.gitconfig", "[init]\n\tdefaultBranch = trunk\n[filter \"lfs\"]\n\tclean = c\n")
	got = callJSON(t, 0, "setting", "export")
	if s := got["settings"].(map[string]any); s["git.format.signoff"] != "true" || s["git.init.defaultBranch"] != "trunk" || s["git.filter.lfs.clean"] != "c" {
		t.Errorf("git export through an include and a bare boolean: %v", s)
	}
	// A setting whose value may hold a credential is withheld by name from
	// get and export; an LFS key off the allowlist is never read.
	write(home+"/more.gitconfig", "[filter \"lfs\"]\n\tsmudge = curl --user alice:NEUTRAL-4 x\n\tclean = c --token=SECRET-MARKER-T\n\ttoken = NEUTRAL-5\n")
	got = callJSON(t, 0, "setting", "export")
	if text, _ := json.Marshal(got); strings.Contains(string(text), "SECRET-MARKER") || strings.Contains(string(text), "NEUTRAL") || !reflect.DeepEqual(got["withheld_settings"], []any{"git.filter.lfs.clean", "git.filter.lfs.smudge"}) {
		t.Errorf("export of a credential setting: %s", text)
	}
	if got := callJSON(t, 0, "setting", "get", "git.filter.lfs.smudge"); !reflect.DeepEqual(got,
		map[string]any{"settings": map[string]any{}, "withheld_settings": []any{"git.filter.lfs.smudge"}}) {
		t.Errorf("get of a credential setting: %v", got)
	}
	// An include later in the file that sets the key again wins over git
	// config's write: failed; the write to the file is still reported, with
	// its backup.
	write(home+"/.gitconfig", "[format]\n\tsignoff = true\n[include]\n\tpath = more.gitconfig\n")
	write(home+"/more.gitconfig", "[format]\n\tsignoff = false\n")
	got = callJSON(t, 1, "setting", "set", "git.format.signoff", "true")
	if failures := got["failures"].([]any); len(failures) != 1 || !strings.Contains(failures[0].(map[string]any)["message"].(string), "include") ||
		len(got["changes"].([]any)) != 0 {
		t.Errorf("an include overriding the write, the file already right: %v", got)
	}
	write(home+"/.gitconfig", "[format]\n\tsignoff = false\n[include]\n\tpath = more.gitconfig\n")
	got = callJSON(t, 1, "setting", "set", "git.format.signoff", "true")
	if changes := got["changes"].([]any); len(got["failures"].([]any)) != 1 || len(changes) != 1 ||
		read(changes[0].(map[string]any)["backup"].(string)) != "[format]\n\tsignoff = false\n[include]\n\tpath = more.gitconfig\n" ||
		!strings.Contains(read(home+"/.gitconfig"), "signoff = true") {
		t.Errorf("an include overriding a write that changed the file: %v", got)
	}
	// Without git on PATH, a section with git settings is blocked before
	// anything is written; one without them is not.
	t.Setenv("PATH", t.TempDir())
	got = apply(4, `{"settings":{"codex.model":"a","git.init.defaultBranch":"b"},"codex_rules":[]}`, "--replace")
	if got["status"] != "blocked" || !reflect.DeepEqual(got["blocked_by"], []any{"need"}) || read(home+"/.codex/config.toml") != codexFixture {
		t.Errorf("no git: %v", got)
	}
	if got := apply(0, `{"settings":{"codex.model":"a"},"codex_rules":[]}`, "--replace"); got["status"] != "changed" {
		t.Errorf("no git, no git settings: %v", got)
	}
	if r := setting.Requires(setting.Section{Settings: map[string]json.RawMessage{"codex.model": nil}}); !reflect.DeepEqual(r, []string{}) {
		t.Errorf("requires without git settings: %v", r)
	}
	if r := setting.Requires(setting.Section{Settings: map[string]json.RawMessage{"git.init.defaultBranch": nil}}); !reflect.DeepEqual(r, []string{"git"}) {
		t.Errorf("requires with git settings: %v", r)
	}
	if r := setting.Requires(setting.Section{Settings: map[string]json.RawMessage{"git.filter.lfs.clean": nil}}); !reflect.DeepEqual(r, []string{"git", "git-lfs"}) {
		t.Errorf("requires with git lfs settings: %v", r)
	}
	// The git lfs settings travel with git-lfs: without it, plan holds the
	// setting section back until need has installed it.
	walkPath(t)
	manifest := t.TempDir() + "/nutshell.json"
	writeManifest(t, manifest, `{"tool":"need","section":{"programs":["git"]}}`,
		`{"tool":"setting","section":{"settings":{"git.filter.lfs.required":"true"},"codex_rules":[]}}`)
	if byTool, _ := plan(t, manifest); byTool["need"].State == "done" || byTool["setting"].State != "blocked" ||
		!reflect.DeepEqual(byTool["setting"].BlockedBy, []string{"need"}) {
		t.Errorf("git lfs settings without git-lfs: %+v", byTool)
	}
	t.Setenv("PATH", path)

	// Under a HOME reached through a link, a config file in a folder that
	// does not exist yet is noted absent once: two keys, no backup.
	useTempHome(t)
	linked := t.TempDir() + "/home"
	if err := os.Symlink(os.Getenv("HOME"), linked); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", linked)
	got = apply(0, `{"settings":{"codex.model":"a","codex.sandbox_mode":"b"},"codex_rules":[]}`)
	if len(got["changes"].([]any)) != 2 || read(linked+"/.codex/config.toml") != "sandbox_mode = \"b\"\nmodel = \"a\"\n" {
		t.Errorf("linked HOME: %v", got)
	}
	if _, err := os.Stat(backups()); err == nil {
		t.Errorf("a file absent at the start was backed up: %v", files(backups()))
	}

	// The export applies on an empty home: a dry run writes nothing; apply
	// creates each file, noted absent so nothing is backed up; the new home
	// exports the same; a second apply is unchanged.
	section, _ := json.Marshal(exported)
	useTempHome(t)
	home = os.Getenv("HOME")
	got = apply(0, string(section), "--dry-run")
	if len(got["changes"].([]any)) != 19 {
		t.Errorf("dry run: %v", got)
	}
	if entries, _ := os.ReadDir(home); len(entries) != 0 {
		t.Errorf("the dry run wrote: %v", entries)
	}
	got = apply(0, string(section))
	if changes := got["changes"].([]any); got["status"] != "changed" || len(changes) != 19 ||
		changes[0].(map[string]any)["action"] != "create" || changes[1].(map[string]any)["action"] != "set" {
		t.Errorf("apply on an empty home: %v", got)
	}
	if _, err := os.Stat(backups()); err == nil {
		t.Error("absent files were backed up")
	}
	if got := callJSON(t, 0, "setting", "export"); !reflect.DeepEqual(got, want) {
		t.Errorf("export on the new home: %v", got)
	}
	if got := apply(0, string(section)); !reflect.DeepEqual(got, unchanged) {
		t.Errorf("second apply: %v", got)
	}
	// Rules already there stay, others included; only missing ones are
	// added.
	write(home+"/.codex/rules/default.rules", "prefix_rule(pattern=[\"ls\"], decision=\"allow\")\n"+rulesFixture[:strings.Index(rulesFixture, "\n")+1])
	got = apply(0, `{"settings":{},"codex_rules":["prefix_rule(pattern=[\"gh\", \"pr\", \"view\"], decision=\"allow\")","prefix_rule(pattern=[\"git\", \"fetch\"], decision=\"allow\")"]}`)
	if want := "prefix_rule(pattern=[\"ls\"], decision=\"allow\")\n" + rulesFixture[:strings.Index(rulesFixture, "\n")+1] +
		"prefix_rule(pattern=[\"git\", \"fetch\"], decision=\"allow\")\n"; read(home+"/.codex/rules/default.rules") != want ||
		len(got["changes"].([]any)) != 1 {
		t.Errorf("rules: %v\n%s", got, read(home+"/.codex/rules/default.rules"))
	}

	// Writes are logged with values hidden; a value never reaches the log.
	callJSON(t, 0, "setting", "set", "codex.model", "SECRET-MARKER-123")
	callJSON(t, 1, "setting", "set", "git.http.extraHeader", "SECRET-MARKER-456")
	log := read(os.Getenv("XDG_STATE_HOME") + "/nutshell/log.jsonl")
	if strings.Contains(log, "SECRET-MARKER") {
		t.Errorf("a value reached the log: %s", log)
	}
	var logged []string
	for _, line := range strings.Split(strings.TrimSpace(log), "\n") {
		var e struct {
			Tool, Command string
			Args          []string
		}
		json.Unmarshal([]byte(line), &e)
		if e.Tool == "setting" {
			logged = append(logged, strings.Join(append([]string{e.Command}, e.Args...), " "))
		}
	}
	if want := []string{"apply", "apply", "apply", "set codex.model …", "set … …"}; !reflect.DeepEqual(logged, want) {
		t.Errorf("log: %q", logged)
	}

	// tools shows the card; bad input is refused.
	var card map[string]any
	for _, c := range callJSON(t, 0, "tools")["tools"].([]any) {
		if c.(map[string]any)["name"] == "setting" {
			card = c.(map[string]any)
		}
	}
	if card == nil || card["level"] != 2.0 || len(card["commands"].([]any)) != 5 {
		t.Errorf("card: %v", card)
	}
	for _, args := range [][]string{{}, {"get"}, {"set", "codex.model"}, {"set", "codex.project_doc_max_bytes", "big"},
		{"set", "claude.switchModelsOnFlag", "yes"}, {"set", "claude.switchModelsOnFlag", "1"}, {"set", "git.format.signoff", "yes"}, {"set", "claude.modelSettings", "[1]"}, {"export", "x"}, {"apply", "--force"}, {"frob"}} {
		if got := callJSON(t, 1, append([]string{"setting"}, args...)...); got["error"].(map[string]any)["code"] != "invalid_arguments" {
			t.Errorf("%q: %v", args, got)
		}
	}
	for _, section := range []string{`{"settings":{}}`, `{"codex_rules":[]}`, `{"settings":{},"codex_rules":[],"x":1}`,
		`{"settings":{"codex.model":1},"codex_rules":[]}`, `{"settings":{"claude.switchModelsOnFlag":"true"},"codex_rules":[]}`,
		`{"settings":{"codex.project_doc_max_bytes":1.5},"codex_rules":[]}`, `{"settings":{},"codex_rules":["rm -rf /"]}`,
		`{"settings":{},"codex_rules":["prefix_rule(\n)"]}`, `{"settings":{},"codex_rules":[]}{}`,
		`{"settings":{"git.format.signoff":"1"},"codex_rules":[]}`, `{"settings":{"git.filter.lfs.required":"1"},"codex_rules":[]}`,
		`{"settings":{},"codex_rules":["prefix_rule(pattern=[\"ls\"]) # x"]}`, `{"settings":{},"codex_rules":["prefix_rule(pattern=[\"ls\"]); prefix_rule(pattern=[\"rm\"])"]}`,
		`{"settings":{},"codex_rules":["prefix_rule(pattern=[\"ls\"], # x)"]}`,
		`{"settings":{},"codex_rules":["prefix_rule(pattern=[\"ls\"], decision=\"allow\"]"]}`,
		`{"settings":{},"codex_rules":["prefix_rule(pattern=[\"curl\", \"-H\", \"Authorization: x\"])"]}`} {
		if got := apply(1, section); got["error"].(map[string]any)["code"] != "invalid_arguments" {
			t.Errorf("section %s: %v", section, got)
		}
	}
}

func TestSettingUnset(t *testing.T) {
	useTempHome(t)
	home := os.Getenv("HOME")
	apply := func(section string, args ...string) map[string]any {
		t.Helper()
		stdin = strings.NewReader(section)
		defer func() { stdin = os.Stdin }()
		return callJSON(t, 0, append([]string{"setting", "apply"}, args...)...)
	}
	section := `{"settings":{"review.codex.model":null,"codex.model":null,"claude.model":"m"},"codex_rules":[]}`
	for _, args := range [][]string{{"--dry-run"}, {}} {
		got := apply(section, args...)
		if got["status"] != "pending" || fmt.Sprint(got["pending"]) != "[map[check:setting apply checks again id:setting:unset:codex.model "+
			"need:set it with nutshell setting set codex.model <value>] map[check:setting apply checks again id:setting:unset:review.codex.model "+
			"need:set it with nutshell setting set review.codex.model <value>]]" || len(got["changes"].([]any)) != 1 {
			t.Errorf("apply %q: %v", args, got)
		}
	}
	if _, err := os.Stat(home + "/.codex/config.toml"); !os.IsNotExist(err) {
		t.Error("a null setting was written")
	}
	if got := callJSON(t, 0, "setting", "get", "review.codex.model"); fmt.Sprint(got["settings"]) != "map[]" {
		t.Errorf("review.codex.model after apply: %v", got)
	}
	// null is a manifest's way to leave a value open, not a value to set.
	if got := callJSON(t, 1, "setting", "set", "claude.modelSettings", "null"); got["error"].(map[string]any)["code"] != "invalid_arguments" {
		t.Errorf("set to null: %v", got)
	}
	callJSON(t, 0, "setting", "set", "review.codex.model", "any")
	callJSON(t, 0, "setting", "set", "codex.model", "other")
	if got := apply(section); got["status"] != "unchanged" || len(got["pending"].([]any)) != 0 {
		t.Errorf("after both are set: %v", got)
	}
	// plan shows the section pending, then done, with no done step.
	manifest := t.TempDir() + "/nutshell.json"
	writeManifest(t, manifest, `{"tool":"setting","section":{"settings":{"review.codex.effort":null},"codex_rules":[]}}`)
	if got := states(t, manifest); got != "setting:pending" {
		t.Errorf("plan before: %s", got)
	}
	callJSON(t, 0, "setting", "set", "review.codex.effort", "high")
	if got := states(t, manifest); got != "setting:done" {
		t.Errorf("plan after: %s", got)
	}
}

func TestSettingReviewOrder(t *testing.T) {
	useTempHome(t)
	for _, text := range []string{"codex,claude", "codex claude", " codex , claude "} {
		callJSON(t, 0, "setting", "set", "review.order", text)
		if got := callJSON(t, 0, "setting", "get", "review.order"); mustJSON(got["settings"]) != `{"review.order":["codex","claude"]}` {
			t.Errorf("%q: %v", text, got)
		}
	}
	for _, text := range []string{"", "codex,gemini", "codex codex"} {
		if got := callJSON(t, 1, "setting", "set", "review.order", text); !strings.Contains(fmt.Sprint(got["error"]), "review.order takes") {
			t.Errorf("%q: %v", text, got)
		}
	}
	callJSON(t, 0, "setting", "set", "review.claude.round_effort", "max")
	if got := callJSON(t, 0, "setting", "get", "review.claude.round_effort"); mustJSON(got["settings"]) != `{"review.claude.round_effort":"max"}` {
		t.Errorf("claude round effort: %v", got)
	}
	section := setting.Section{Settings: map[string]json.RawMessage{"review.order": json.RawMessage(`["claude","codex"]`)}}
	if err := section.Check(); err != nil {
		t.Errorf("check: %v", err)
	}
	if r := setting.Requires(section); !reflect.DeepEqual(r, []string{"claude", "codex"}) {
		t.Errorf("requires: %v", r)
	}
	if err := (setting.Section{Settings: map[string]json.RawMessage{"review.order": json.RawMessage(`[]`)}}).Check(); err == nil {
		t.Error("an empty order passed the check")
	}
}
