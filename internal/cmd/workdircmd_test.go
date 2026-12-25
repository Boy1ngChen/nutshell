// Layer 2 (tools) makes the agent-work folder with workdir, in a temporary
// HOME: init creates the folder and its missing plans, handoff, projects,
// reports, notes and backups, leaves existing ones and their contents alone
// and records the folder; a second run is unchanged; export writes it as a
// sibling of a registered content source when it is one, else as ~/...;
// with that source registered under a different root on a new machine,
// apply puts the folder next to it and nowhere else. A file in the way is a
// conflict and stays, a folder inside a registered source fails, an
// unregistered source blocks. tools shows its card. A folder that is
// already complete but not recorded, as unpack leaves it, is a change to
// record, so plan does not call the section done before check passes.
// Run go test -run '^TestWorkdir'.
package cmd

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestWorkdir(t *testing.T) {
	useTempHome(t)
	home := os.Getenv("HOME")
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	apply := func(code int, section string, args ...string) map[string]any {
		t.Helper()
		stdin = strings.NewReader(section)
		defer func() { stdin = os.Stdin }()
		return callJSON(t, code, append([]string{"workdir", "apply"}, args...)...)
	}
	creates := func(paths ...string) []any {
		changes := []any{}
		for _, p := range paths {
			changes = append(changes, map[string]any{"path": p, "action": "create"})
		}
		return changes
	}
	// records is the change of recording dir as the work folder, which
	// follows the folders made.
	records := func(changes []any, dir string) []any {
		return append(changes, map[string]any{"path": dir, "action": "record"})
	}
	all := func(dir string) []string {
		return []string{dir, dir + "/plans", dir + "/handoff", dir + "/projects", dir + "/reports", dir + "/notes", dir + "/backups"}
	}
	folders := func(dir string) bool {
		for _, p := range all(dir) {
			if info, err := os.Stat(p); err != nil || !info.IsDir() {
				return false
			}
		}
		return true
	}
	unchanged := map[string]any{"status": "unchanged", "changes": []any{}, "pending": []any{}, "conflicts": []any{}, "failures": []any{},
		"blocked_by": []any{}}

	// A folder next to a registered source: init creates only the missing
	// folders, leaves notes/ and its file alone, and a second run is
	// unchanged.
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := root + "/agent-work"
	write(root+"/setup/rules/global.md", "rules\n")
	write(dir+"/notes/keep.md", "keep\n")
	callJSON(t, 0, "register", "setup", "--kind", "content", "--path", root+"/setup")
	got := callJSON(t, 0, "workdir", "init", dir)
	if want := records(creates(dir+"/plans", dir+"/handoff", dir+"/projects", dir+"/reports", dir+"/backups"), dir); got["status"] != "changed" ||
		!reflect.DeepEqual(got["changes"], want) || !folders(dir) {
		t.Errorf("init: %v", got)
	}
	if data, err := os.ReadFile(dir + "/notes/keep.md"); err != nil || string(data) != "keep\n" {
		t.Errorf("an existing file changed: %q, %v", data, err)
	}
	if got := callJSON(t, 0, "workdir", "init", dir); !reflect.DeepEqual(got, unchanged) {
		t.Errorf("second init: %v", got)
	}
	sibling := map[string]any{"sibling_of": "setup", "name": "agent-work"}
	got = callJSON(t, 0, "workdir", "export")
	if !reflect.DeepEqual(got, sibling) {
		t.Errorf("export: %v", got)
	}
	if got := apply(0, `{"sibling_of":"setup","name":"agent-work"}`); !reflect.DeepEqual(got, unchanged) {
		t.Errorf("apply of the export here: %v", got)
	}

	// On a new machine the source is registered under another root and the
	// old root cannot be read: a dry run creates nothing, apply creates the
	// folder next to the source and nowhere else, and exports the same.
	exported, _ := json.Marshal(got)
	if err := os.Chmod(root, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(root, 0755) })
	useTempHome(t)
	state := os.Getenv("XDG_STATE_HOME")
	other, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(other+"/setup", 0755); err != nil {
		t.Fatal(err)
	}
	callJSON(t, 0, "register", "setup", "--kind", "content", "--path", other+"/setup")
	if state, err = filepath.EvalSymlinks(state); err != nil {
		t.Fatal(err)
	}
	tests := filepath.Dir(other)
	everything := tree(t, tests, "")
	if got := apply(0, string(exported), "--dry-run"); !reflect.DeepEqual(got["changes"], records(creates(all(other+"/agent-work")...), other+"/agent-work")) {
		t.Errorf("dry run: %v", got)
	}
	if after := tree(t, tests, ""); !reflect.DeepEqual(after, everything) {
		t.Errorf("the dry run wrote: %v", after)
	}
	before := tree(t, tests, state)
	if got := apply(0, string(exported)); got["status"] != "changed" || !reflect.DeepEqual(got["changes"], records(creates(all(other+"/agent-work")...), other+"/agent-work")) {
		t.Errorf("apply on a new machine: %v", got)
	}
	added := slices.DeleteFunc(tree(t, tests, state), func(p string) bool { return slices.Contains(before, p) })
	want := all(other + "/agent-work")
	slices.Sort(want)
	if !reflect.DeepEqual(added, want) {
		t.Errorf("apply wrote %v", added)
	}
	if got := callJSON(t, 0, "workdir", "export"); !reflect.DeepEqual(got, sibling) {
		t.Errorf("export on the new machine: %v", got)
	}

	// A folder in HOME and next to no source is exported as ~/..., given
	// either way, and applies there on another home.
	home = os.Getenv("HOME")
	for _, path := range []string{"~/work", home + "/work"} {
		callJSON(t, 0, "workdir", "init", path)
		if got := callJSON(t, 0, "workdir", "export"); !reflect.DeepEqual(got, map[string]any{"path": "~/work"}) || !folders(home+"/work") {
			t.Errorf("export of %s: %v", path, got)
		}
	}
	t.Setenv("HOME", t.TempDir())
	if got := apply(0, `{"path":"~/work"}`); len(got["changes"].([]any)) != 8 || !folders(os.Getenv("HOME")+"/work") {
		t.Errorf("apply of ~/work: %v", got)
	}

	// A file in the place of a folder is a conflict and stays; the other
	// folders are still made.
	write(os.Getenv("HOME")+"/busy/notes", "a file\n")
	got = apply(3, `{"path":"~/busy"}`)
	busy := os.Getenv("HOME") + "/busy"
	wantConflicts := []any{map[string]any{"path": busy + "/notes", "reason": "a file is in place; move it away, or keep it and drop this section"}}
	if !reflect.DeepEqual(got["conflicts"], wantConflicts) || len(got["changes"].([]any)) != 6 {
		t.Errorf("file in place: %v", got)
	}
	if data, err := os.ReadFile(busy + "/notes"); err != nil || string(data) != "a file\n" {
		t.Errorf("the file changed: %q, %v", data, err)
	}
	// A file in the place of the folder itself is the one conflict.
	write(os.Getenv("HOME")+"/taken", "a file\n")
	got = apply(3, `{"path":"~/taken"}`)
	wantConflicts = []any{map[string]any{"path": os.Getenv("HOME") + "/taken", "reason": "a file is in place; move it away, or keep it and drop this section"}}
	if !reflect.DeepEqual(got["conflicts"], wantConflicts) || len(got["changes"].([]any)) != 0 || len(got["failures"].([]any)) != 0 {
		t.Errorf("file in place of the folder: %v", got)
	}

	// An unregistered source blocks (exit 4); a folder inside a registered
	// source fails; neither touches anything. A place outside HOME and next to
	// no source cannot be written in a manifest, so init refuses it.
	if got := apply(4, `{"sibling_of":"absent","name":"agent-work"}`); !reflect.DeepEqual(got["blocked_by"], []any{"register"}) {
		t.Errorf("unregistered source: %v", got)
	}
	write(os.Getenv("HOME")+"/dots/rules.md", "rules\n")
	callJSON(t, 0, "register", "dots", "--kind", "content", "--path", os.Getenv("HOME")+"/dots")
	if got := callJSON(t, 1, "workdir", "init", "~/dots/work"); got["status"] != "failed" {
		t.Errorf("inside a source: %v", got)
	}
	if _, err := os.Lstat(os.Getenv("HOME") + "/dots/work"); err == nil {
		t.Error("init wrote inside a source")
	}
	if got := callJSON(t, 1, "workdir", "init", t.TempDir()+"/work"); got["error"].(map[string]any)["code"] != "invalid_arguments" {
		t.Errorf("outside HOME: %v", got)
	}

	// Writes are logged with the path hidden; a dry run and export are not.
	data, _ := os.ReadFile(state + "/nutshell/log.jsonl")
	var logged []string
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var e struct {
			Tool, Command string
			Args          []string
		}
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatal(err)
		}
		if e.Tool == "workdir" {
			logged = append(logged, strings.Join(append([]string{e.Command}, e.Args...), " "))
		}
	}
	wantLog := []string{"apply", "init …", "init …", "apply", "apply", "apply", "apply", "init …", "init …"}
	if !reflect.DeepEqual(logged, wantLog) {
		t.Errorf("log: %q", logged)
	}

	// A source registered through link/.. is the folder the kernel finds
	// there, and the work folder goes next to that.
	parent, link := t.TempDir()+"/deep/checkout", t.TempDir()+"/link"
	if err := os.MkdirAll(parent+"/child", 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(parent+"/child", link); err != nil {
		t.Fatal(err)
	}
	callJSON(t, 0, "register", "far", "--kind", "content", "--path", link+"/..")
	if got := apply(0, `{"sibling_of":"far","name":"far-work"}`); !folders(filepath.Dir(parent) + "/far-work") {
		t.Errorf("apply next to a source through link/..: %v", got)
	}
	callJSON(t, 0, "workdir", "init", filepath.Dir(parent)+"/far-work")
	if got := callJSON(t, 0, "workdir", "export"); !reflect.DeepEqual(got, map[string]any{"sibling_of": "far", "name": "far-work"}) {
		t.Errorf("export next to a source through link/..: %v", got)
	}
	callJSON(t, 0, "unregister", "far")

	// With the source's folder gone and its parent reached through a link,
	// export still writes the work folder as its sibling.
	repos := os.Getenv("HOME") + "/repos"
	if err := os.MkdirAll(repos, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(repos, os.Getenv("HOME")+"/src"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/src/gone", "/src/gone/"} {
		write(repos+"/gone/rules.md", "rules\n")
		callJSON(t, 0, "register", "gone", "--kind", "content", "--path", os.Getenv("HOME")+path)
		callJSON(t, 0, "workdir", "init", "~/src/agent-work")
		if err := os.RemoveAll(repos + "/gone"); err != nil {
			t.Fatal(err)
		}
		if got := callJSON(t, 0, "workdir", "export"); !reflect.DeepEqual(got, map[string]any{"sibling_of": "gone", "name": "agent-work"}) {
			t.Errorf("export next to a source that is gone, registered as %s: %v", path, got)
		}
		callJSON(t, 0, "unregister", "gone")
	}

	// A tools source does not move, so a work folder next to one is written
	// as ~/..., not as its sibling.
	write(os.Getenv("HOME")+"/code/mytools/nutshell-x", "x\n")
	callJSON(t, 0, "register", "mytools", "--kind", "tools", "--path", os.Getenv("HOME")+"/code/mytools")
	callJSON(t, 0, "workdir", "init", "~/code/agent-work")
	if got := callJSON(t, 0, "workdir", "export"); !reflect.DeepEqual(got, map[string]any{"path": "~/code/agent-work"}) {
		t.Errorf("export next to a tools source: %v", got)
	}
	callJSON(t, 0, "unregister", "mytools")

	// tools lists workdir as a level-2 built-in whose init and apply write.
	var card map[string]any
	for _, c := range callJSON(t, 0, "tools")["tools"].([]any) {
		if c.(map[string]any)["name"] == "workdir" {
			card = c.(map[string]any)
		}
	}
	if card == nil || card["level"] != 2.0 || len(card["commands"].([]any)) != 4 ||
		card["commands"].([]any)[0].(map[string]any)["effect"] != "write" {
		t.Errorf("card: %v", card)
	}

	// Bad input is refused.
	for _, args := range [][]string{{"init"}, {"init", "work"}, {"init", "~/a", "~/b"}, {"init", "~/../x"}, {"init", "~/"},
		{"apply", "--force"}, {"export", "x"}, {"frob"}, {}} {
		if got := callJSON(t, 1, append([]string{"workdir"}, args...)...); got["error"].(map[string]any)["code"] != "invalid_arguments" {
			t.Errorf("%q: %v", args, got)
		}
	}
	for _, section := range []string{`{"path":"/abs"}`, `{"path":"~/../x"}`, `{"path":"~/a/../b"}`, `{"sibling_of":"setup"}`,
		`{"sibling_of":"setup","name":"a/b"}`, `{"sibling_of":"setup","name":".."}`, `{"path":"~/x","name":"y"}`, `{"path":"~/x","x":1}`,
		`{"path":"~/x"}{}`, `[]`, `null`, `{"path":null}`, `{"path":""}`, `{"sibling_of":"","name":""}`} {
		if got := apply(1, section); got["error"].(map[string]any)["code"] != "invalid_arguments" {
			t.Errorf("section %s: %v", section, got)
		}
	}
	if got := apply(0, `{}`); !reflect.DeepEqual(got, unchanged) {
		t.Errorf("empty section: %v", got)
	}
}

// TestWorkdirRecordsExisting: a complete folder that is not recorded is a
// change to record; the recorded folder is not, whatever source it is next
// to now and whether its path goes through a link.
func TestWorkdirRecordsExisting(t *testing.T) {
	useTempHome(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := root + "/agent-work"
	for _, f := range []string{"setup", "agent-work/plans", "agent-work/handoff", "agent-work/projects", "agent-work/reports",
		"agent-work/notes", "agent-work/backups"} {
		if err := os.MkdirAll(root+"/"+f, 0755); err != nil {
			t.Fatal(err)
		}
	}
	callJSON(t, 0, "register", "setup", "--kind", "content", "--path", root+"/setup")
	apply := func(args ...string) map[string]any {
		t.Helper()
		stdin = strings.NewReader(`{"sibling_of":"setup","name":"agent-work"}`)
		defer func() { stdin = os.Stdin }()
		return callJSON(t, 0, append([]string{"workdir", "apply"}, args...)...)
	}
	record := []any{map[string]any{"path": dir, "action": "record"}}
	for _, args := range [][]string{{"--dry-run"}, {}} {
		if got := apply(args...); got["status"] != "changed" || !reflect.DeepEqual(got["changes"], record) {
			t.Errorf("apply %v of a complete folder not recorded: %v", args, got)
		}
	}
	if got := apply(); got["status"] != "unchanged" {
		t.Errorf("second apply: %v", got)
	}
	if got := callJSON(t, 0, "agent-work-in-place"); got["ok"] != true {
		t.Errorf("check after apply: %v", got)
	}

	// The recorded folder, recorded when no source was next to it, with a
	// source registered beside it afterwards: export names that source, and
	// applying the export is unchanged, in a dry run and for real.
	home := os.Getenv("HOME")
	callJSON(t, 0, "workdir", "init", "~/work")
	if err := os.MkdirAll(home+"/notes", 0755); err != nil {
		t.Fatal(err)
	}
	callJSON(t, 0, "register", "notes", "--kind", "content", "--path", home+"/notes")
	exported := callJSON(t, 0, "workdir", "export")
	if !reflect.DeepEqual(exported, map[string]any{"sibling_of": "notes", "name": "work"}) {
		t.Fatalf("export after registering a sibling: %v", exported)
	}
	for _, args := range [][]string{{"--dry-run"}, {}} {
		stdin = strings.NewReader(`{"sibling_of":"notes","name":"work"}`)
		got := callJSON(t, 0, append([]string{"workdir", "apply"}, args...)...)
		stdin = os.Stdin
		if got["status"] != "unchanged" {
			t.Errorf("apply %v of the recorded folder next to a new source: %v", args, got)
		}
	}

	// The same with HOME reached through a link, as /home -> /var/home: the
	// folder recorded by its linked path is still the folder, unchanged.
	useTempHome(t)
	real := t.TempDir()
	linked := t.TempDir() + "/home"
	if err := os.Symlink(real, linked); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", linked)
	callJSON(t, 0, "workdir", "init", "~/work")
	if err := os.MkdirAll(linked+"/notes", 0755); err != nil {
		t.Fatal(err)
	}
	callJSON(t, 0, "register", "notes", "--kind", "content", "--path", linked+"/notes")
	stdin = strings.NewReader(`{"sibling_of":"notes","name":"work"}`)
	got := callJSON(t, 0, "workdir", "apply", "--dry-run")
	stdin = os.Stdin
	if got["status"] != "unchanged" {
		t.Errorf("dry run of the recorded folder under a linked HOME: %v", got)
	}
}

// tree lists every path under root, except those under skip, sorted.
func tree(t *testing.T, root, skip string) []string {
	t.Helper()
	var paths []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil && errors.Is(err, fs.ErrPermission) {
			return filepath.SkipDir
		}
		if err != nil {
			return err
		}
		if path == skip {
			return filepath.SkipDir
		}
		paths = append(paths, path)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return paths
}
