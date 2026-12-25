// Layer 2 (tools) links skill folders with skill, in a temporary HOME: a
// fresh home gets each skill in ~/.claude/skills/, ~/.agents/skills/ and
// ~/.gemini/config/skills/; a second apply is unchanged; a folder in place
// is a conflict and stays; --replace backs it up first and then links; a
// section that lists some skills touches only those; export and list show
// the managed skills, link leaves them out, and the export, which always
// asks for the skills bundled in nutshell, applies as is on a new home and
// installs those too, unless the section is blocked. remove takes down only links skill added or adopt recorded: a
// real folder such as ~/.claude/skills/synced and a link made by hand stay,
// and the hand-made link goes once adopt has recorded it. The Antigravity
// place keeps the same rules for conflicts, --replace, sources and link.
// Run go test -run '^TestSkill$'.
package cmd

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestSkill(t *testing.T) {
	useTempHome(t)
	home, state := os.Getenv("HOME"), os.Getenv("XDG_STATE_HOME")
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	src, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	src += "/my-setup"
	for _, name := range []string{"skills/alpha", "skills/beta", "skills/handmade", "skills/delta", "skills/chain", "claude/variant",
		"codex/variant"} {
		write(src+"/"+name+"/SKILL.md", "# "+name+"\n")
	}
	write(src+"/skills/empty/notes.md", "not a skill\n")
	for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", "https://github.com/o/my-setup.git"}} {
		if out, err := exec.Command("git", append([]string{"-C", src}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %q: %v %s", args, err, out)
		}
	}
	callJSON(t, 0, "register", "my-setup", "--kind", "content", "--git", "https://github.com/o/my-setup.git", "--path", src)
	apply := func(code int, section string, args ...string) map[string]any {
		t.Helper()
		stdin = strings.NewReader(section)
		defer func() { stdin = os.Stdin }()
		return callJSON(t, code, append([]string{"skill", "apply"}, args...)...)
	}
	points := func(dest, name string) bool {
		link, _ := os.Readlink(home + "/" + dest)
		return link == src+"/skills/"+name
	}
	linked := func(name string) bool {
		return points(".claude/skills/"+name, name) && points(".agents/skills/"+name, name) &&
			points(".gemini/config/skills/"+name, name)
	}
	const alpha = `{"skills":[{"source":"my-setup","path":"skills/alpha"}]}`
	target := src + "/skills/alpha"

	// A dry run changes nothing; a fresh home gets the skill in all three
	// folders, the folders included; a second apply is unchanged.
	if got := apply(0, alpha, "--dry-run"); got["status"] != "changed" || len(got["changes"].([]any)) != 3 {
		t.Errorf("dry run: %v", got)
	}
	if _, err := os.Lstat(home + "/.claude/skills"); err == nil {
		t.Error("dry run made a folder")
	}
	if got := callJSON(t, 0, "skill", "list"); !reflect.DeepEqual(got["skills"], []any{}) {
		t.Errorf("dry run recorded links: %v", got)
	}
	got := apply(0, alpha)
	want := []any{
		map[string]any{"skill": "alpha", "dest": "~/.claude/skills/alpha", "action": "link", "target": target},
		map[string]any{"skill": "alpha", "dest": "~/.agents/skills/alpha", "action": "link", "target": target},
		map[string]any{"skill": "alpha", "dest": "~/.gemini/config/skills/alpha", "action": "link", "target": target},
	}
	if got["status"] != "changed" || !reflect.DeepEqual(got["changes"], want) || !linked("alpha") {
		t.Errorf("fresh home: %v", got)
	}
	unchanged := map[string]any{"status": "unchanged", "changes": []any{}, "pending": []any{}, "conflicts": []any{}, "failures": []any{},
		"blocked_by": []any{}}
	if got := apply(0, alpha); !reflect.DeepEqual(got, unchanged) {
		t.Errorf("second apply: %v", got)
	}
	if got := callJSON(t, 0, "skill", "add", "--source", "my-setup", "--path", "skills/beta"); got["status"] != "changed" || !linked("beta") {
		t.Errorf("add: %v", got)
	}

	// A folder in place is a conflict and stays; a section that lists only
	// the other skill leaves it alone; list shows it changed.
	os.Remove(home + "/.claude/skills/alpha")
	write(home+"/.claude/skills/alpha/mine.txt", "mine\n")
	if got := apply(0, `{"skills":[{"source":"my-setup","path":"skills/beta"}]}`); !reflect.DeepEqual(got, unchanged) {
		t.Errorf("partial section: %v", got)
	}
	got = apply(3, alpha)
	wantConflicts := []any{map[string]any{"skill": "alpha", "dest": "~/.claude/skills/alpha", "target": target,
		"reason": "a folder is in place; use --replace to move it to a backup"}}
	if got["status"] != "conflict" || !reflect.DeepEqual(got["conflicts"], wantConflicts) || len(got["changes"].([]any)) != 0 {
		t.Errorf("conflict: %v", got)
	}
	if data, err := os.ReadFile(home + "/.claude/skills/alpha/mine.txt"); err != nil || string(data) != "mine\n" {
		t.Errorf("the folder changed: %q, %v", data, err)
	}
	listed := func(dest, name, state string) map[string]any {
		return map[string]any{"skill": name, "dest": dest, "source": "my-setup", "target": src + "/skills/" + name, "state": state}
	}
	wantList := []any{
		listed("~/.agents/skills/alpha", "alpha", "linked"), listed("~/.agents/skills/beta", "beta", "linked"),
		listed("~/.claude/skills/alpha", "alpha", "changed"), listed("~/.claude/skills/beta", "beta", "linked"),
		listed("~/.gemini/config/skills/alpha", "alpha", "linked"), listed("~/.gemini/config/skills/beta", "beta", "linked"),
	}
	if got := callJSON(t, 0, "skill", "list"); !reflect.DeepEqual(got["skills"], wantList) {
		t.Errorf("list: %v", got)
	}

	// --replace moves the folder into backups/<date>/ under its path in HOME
	// and then links.
	backups := state + "/nutshell/backups/" + time.Now().Format("2006-01-02")
	got = apply(0, alpha, "--replace")
	want = []any{map[string]any{"skill": "alpha", "dest": "~/.claude/skills/alpha", "action": "replace", "target": target,
		"backup": backups + "/.claude/skills/alpha"}}
	if got["status"] != "changed" || !reflect.DeepEqual(got["changes"], want) || !linked("alpha") {
		t.Errorf("replace: %v", got)
	}
	if data, err := os.ReadFile(backups + "/.claude/skills/alpha/mine.txt"); err != nil || string(data) != "mine\n" {
		t.Errorf("backup: %q, %v", data, err)
	}

	// export lists each skill once and asks for the bundled skills; link
	// leaves the skill links to skill.
	wantExport := map[string]any{"skills": []any{
		map[string]any{"source": "my-setup", "path": "skills/alpha"}, map[string]any{"source": "my-setup", "path": "skills/beta"},
	}, "bundled": true}
	got = callJSON(t, 0, "skill", "export")
	if !reflect.DeepEqual(got, wantExport) {
		t.Errorf("export: %v", got)
	}
	if got := callJSON(t, 0, "link", "export"); !reflect.DeepEqual(got, map[string]any{"links": []any{}}) {
		t.Errorf("link export: %v", got)
	}
	for _, dest := range []string{"~/.agents/skills/x", "~/.gemini/config/skills/x"} {
		if got := callJSON(t, 1, "link", "add", dest, "--source", "my-setup", "--path", "skills/alpha"); got["error"].(map[string]any)["code"] != "invalid_arguments" {
			t.Errorf("link add in a skill folder: %v", got)
		}
	}
	// Applied as is to a new home whose source is a copy, the export links
	// both skills there, and the bundled skills next to them, keeping a
	// skill of the user's own with a bundled skill's name.
	exported, _ := json.Marshal(got)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	moved := t.TempDir()
	write(moved+"/skills/alpha/SKILL.md", "# alpha\n")
	write(moved+"/skills/beta/SKILL.md", "# beta\n")
	callJSON(t, 0, "register", "my-setup", "--kind", "content", "--path", moved)
	write(os.Getenv("HOME")+"/.claude/skills/nutshell-make-tool/SKILL.md", "mine\n")
	got = apply(0, string(exported))
	ours := 0
	for _, c := range got["changes"].([]any) {
		if skill := c.(map[string]any)["skill"]; skill == "alpha" || skill == "beta" {
			ours++
		}
	}
	bundled, _ := os.Readlink(os.Getenv("HOME") + "/.claude/skills/nutshell")
	if link, _ := os.Readlink(os.Getenv("HOME") + "/.gemini/config/skills/beta"); got["status"] != "changed" || ours != 6 ||
		link != moved+"/skills/beta" || !strings.HasSuffix(bundled, "/nutshell/skills/nutshell") || len(got["kept"].([]any)) != 1 {
		t.Errorf("new home: %v, link %q, bundled %q", got, link, bundled)
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", state)

	// remove refuses a real folder and leaves it intact.
	write(home+"/.claude/skills/synced/SKILL.md", "synced\n")
	got = callJSON(t, 3, "skill", "remove", "synced")
	wantConflicts = []any{map[string]any{"skill": "synced", "dest": "~/.claude/skills/synced",
		"reason": "a folder is in place, and skill never added or adopted it"}}
	if !reflect.DeepEqual(got["conflicts"], wantConflicts) {
		t.Errorf("remove a real folder: %v", got)
	}
	if data, err := os.ReadFile(home + "/.claude/skills/synced/SKILL.md"); err != nil || string(data) != "synced\n" {
		t.Errorf("the real folder changed: %q, %v", data, err)
	}
	// remove takes down every link of a managed skill and forgets them; a
	// second remove is unchanged.
	got = callJSON(t, 0, "skill", "remove", "beta")
	want = []any{
		map[string]any{"skill": "beta", "dest": "~/.claude/skills/beta", "action": "remove", "target": src + "/skills/beta"},
		map[string]any{"skill": "beta", "dest": "~/.agents/skills/beta", "action": "remove", "target": src + "/skills/beta"},
		map[string]any{"skill": "beta", "dest": "~/.gemini/config/skills/beta", "action": "remove", "target": src + "/skills/beta"},
	}
	if _, err := os.Lstat(home + "/.gemini/config/skills/beta"); err == nil || !reflect.DeepEqual(got["changes"], want) {
		t.Errorf("remove: %v", got)
	}
	if got := callJSON(t, 0, "skill", "remove", "beta"); !reflect.DeepEqual(got, unchanged) {
		t.Errorf("second remove: %v", got)
	}
	if got := callJSON(t, 0, "skill", "export"); !reflect.DeepEqual(got["skills"], wantExport["skills"].([]any)[:1]) {
		t.Errorf("export after remove: %v", got)
	}

	// Writes are logged with their values hidden; a dry run is not logged.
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
		if e.Tool == "skill" {
			logged = append(logged, strings.Join(append([]string{e.Command}, e.Args...), " "))
		}
	}
	wantLog := []string{"apply", "apply", "add --source … --path …", "apply", "apply", "apply --replace", "remove …", "remove …", "remove …"}
	if !reflect.DeepEqual(logged, wantLog) {
		t.Errorf("log: %q", logged)
	}

	// A link made by hand into a registered source stays; once adopt has
	// recorded it, remove takes it down. Export leaves out what apply would
	// refuse or rename: a link named apart from its folder, a folder without
	// SKILL.md; when the two places of one name lead to different folders, it
	// gives both and apply refuses the section. remove takes down a link that
	// leads through the other place too.
	dir, err := filepath.EvalSymlinks(home + "/.agents/skills")
	if err != nil {
		t.Fatal(err)
	}
	handmade, err := filepath.Rel(dir, src+"/skills/handmade")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(handmade, home+"/.agents/skills/handmade"); err != nil {
		t.Fatal(err)
	}
	for link, to := range map[string]string{
		"/.claude/skills/renamed": src + "/skills/delta", "/.claude/skills/empty": src + "/skills/empty",
		"/.claude/skills/chain": src + "/skills/chain", "/.agents/skills/chain": home + "/.claude/skills/chain",
		"/.claude/skills/variant": src + "/claude/variant", "/.agents/skills/variant": src + "/codex/variant",
	} {
		if err := os.Symlink(to, home+link); err != nil {
			t.Fatal(err)
		}
	}
	got = callJSON(t, 3, "skill", "remove", "handmade")
	wantConflicts = []any{map[string]any{"skill": "handmade", "dest": "~/.agents/skills/handmade",
		"reason": "a link to " + handmade + " is in place, and skill never added or adopted it"}}
	if link, _ := os.Readlink(home + "/.agents/skills/handmade"); !reflect.DeepEqual(got["conflicts"], wantConflicts) || link != handmade {
		t.Errorf("remove a hand-made link: %v", got)
	}
	callJSON(t, 0, "adopt")
	got = callJSON(t, 0, "skill", "remove", "handmade")
	want = []any{map[string]any{"skill": "handmade", "dest": "~/.agents/skills/handmade", "action": "remove", "target": handmade}}
	if _, err := os.Lstat(home + "/.agents/skills/handmade"); err == nil || !reflect.DeepEqual(got["changes"], want) {
		t.Errorf("remove after adopt: %v", got)
	}
	got = callJSON(t, 0, "skill", "export")
	wantSkills := []any{map[string]any{"source": "my-setup", "path": "skills/alpha"}, map[string]any{"source": "my-setup", "path": "skills/chain"},
		map[string]any{"source": "my-setup", "path": "codex/variant"}, map[string]any{"source": "my-setup", "path": "claude/variant"}}
	if !reflect.DeepEqual(got["skills"], wantSkills) {
		t.Errorf("export after adopt: %v", got)
	}
	exported, _ = json.Marshal(got)
	if got := apply(1, string(exported)); got["error"].(map[string]any)["message"] != "two skills are named variant" {
		t.Errorf("apply of two folders with one name: %v", got)
	}
	for _, name := range []string{"renamed", "empty", "chain", "variant"} {
		if got := callJSON(t, 0, "skill", "remove", name); got["status"] != "changed" {
			t.Errorf("remove %s: %v", name, got)
		}
	}
	if _, err := os.Lstat(home + "/.agents/skills/chain"); err == nil {
		t.Error("the link through the other place stayed")
	}

	// A managed link pointed elsewhere by hand stays; once removed by hand,
	// remove forgets it.
	os.Remove(home + "/.claude/skills/alpha")
	if err := os.Symlink(src+"/skills/delta", home+"/.claude/skills/alpha"); err != nil {
		t.Fatal(err)
	}
	got = callJSON(t, 3, "skill", "remove", "alpha")
	wantConflicts = []any{map[string]any{"skill": "alpha", "dest": "~/.claude/skills/alpha",
		"reason": "it no longer points at " + target + ", where it was recorded"}}
	if !reflect.DeepEqual(got["conflicts"], wantConflicts) || !points(".claude/skills/alpha", "delta") || len(got["changes"].([]any)) != 2 {
		t.Errorf("remove a changed link: %v", got)
	}
	if got := callJSON(t, 0, "skill", "list"); !reflect.DeepEqual(got["skills"], []any{listed("~/.claude/skills/alpha", "alpha", "changed")}) {
		t.Errorf("list of a changed link: %v", got)
	}
	if got := callJSON(t, 0, "skill", "export"); !reflect.DeepEqual(got["skills"], []any{}) {
		t.Errorf("export of a changed link: %v", got)
	}
	os.Remove(home + "/.claude/skills/alpha")
	if got := callJSON(t, 0, "skill", "list"); !reflect.DeepEqual(got["skills"], []any{listed("~/.claude/skills/alpha", "alpha", "missing")}) {
		t.Errorf("list of a link removed by hand: %v", got)
	}
	got = callJSON(t, 0, "skill", "remove", "alpha")
	want = []any{map[string]any{"skill": "alpha", "dest": "~/.claude/skills/alpha", "action": "forget", "target": target}}
	if !reflect.DeepEqual(got["changes"], want) {
		t.Errorf("remove a link removed by hand: %v", got)
	}
	if got := callJSON(t, 0, "skill", "list"); !reflect.DeepEqual(got["skills"], []any{}) {
		t.Errorf("list after remove: %v", got)
	}

	// A managed skill whose source is no longer registered, or registered
	// elsewhere, stays.
	second := t.TempDir()
	write(second+"/skills/gamma/SKILL.md", "# gamma\n")
	callJSON(t, 0, "register", "second", "--kind", "content", "--path", second)
	callJSON(t, 0, "skill", "add", "--source", "second", "--path", "skills/gamma")
	stays := func(reason string) {
		t.Helper()
		got := callJSON(t, 3, "skill", "remove", "gamma")
		conflicts := got["conflicts"].([]any)
		if link, _ := os.Readlink(home + "/.gemini/config/skills/gamma"); len(conflicts) != 3 || conflicts[2].(map[string]any)["reason"] != reason ||
			link != second+"/skills/gamma" {
			t.Errorf("remove: %v", got)
		}
	}
	callJSON(t, 0, "unregister", "second")
	stays("its source second is not registered")
	callJSON(t, 0, "register", "second", "--kind", "content", "--path", t.TempDir())
	stays("it does not point into source second")

	// With ~/.claude/skills a link into a source, neither add nor remove
	// writes there.
	callJSON(t, 0, "skill", "add", "--source", "my-setup", "--path", "skills/delta")
	if err := os.MkdirAll(src+"/other", 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(src+"/skills/delta", src+"/other/delta"); err != nil {
		t.Fatal(err)
	}
	callJSON(t, 0, "link", "add", "~/.claude/skills", "--source", "my-setup", "--path", "other", "--replace")
	if got := callJSON(t, 1, "skill", "remove", "delta"); got["status"] != "failed" {
		t.Errorf("remove inside a source: %v", got)
	}
	if _, err := os.Lstat(src + "/other/delta"); err != nil {
		t.Errorf("the source's link is gone: %v", err)
	}
	if got := callJSON(t, 1, "skill", "add", "--source", "my-setup", "--path", "skills/alpha"); got["status"] != "failed" {
		t.Errorf("add inside a source: %v", got)
	}
	if _, err := os.Lstat(src + "/other/alpha"); err == nil {
		t.Error("add wrote inside the source")
	}

	// An unregistered source blocks (exit 4); a folder without SKILL.md, a
	// missing folder, a file, a folder that is a link out of its source and a
	// tools source fail; none of them touches anything.
	t.Setenv("HOME", t.TempDir())
	if got := apply(4, `{"skills":[{"source":"absent","path":"skills/alpha"}]}`); got["status"] != "blocked" ||
		!reflect.DeepEqual(got["blocked_by"], []any{"register"}) {
		t.Errorf("unregistered source: %v", got)
	}
	callJSON(t, 0, "register", "mytools", "--kind", "tools", "--path", src)
	outside := t.TempDir()
	write(outside+"/SKILL.md", "# outside\n")
	if err := os.Symlink(outside, src+"/skills/elsewhere"); err != nil {
		t.Fatal(err)
	}
	for _, section := range []string{
		`{"skills":[{"source":"my-setup","path":"skills/empty"}]}`,
		`{"skills":[{"source":"my-setup","path":"skills/none"}]}`,
		`{"skills":[{"source":"my-setup","path":"skills/alpha/SKILL.md"}]}`,
		`{"skills":[{"source":"my-setup","path":"skills/elsewhere"}]}`,
	} {
		if got := apply(1, section); got["status"] != "failed" {
			t.Errorf("section %s: %v", section, got)
		}
	}
	got = apply(1, `{"skills":[{"source":"mytools","path":"skills/alpha"}]}`)
	if failures := got["failures"].([]any); len(failures) != 1 || failures[0].(map[string]any)["message"] != "mytools is a tools source, not a content source" {
		t.Errorf("tools source: %v", got)
	}
	if entries, _ := os.ReadDir(os.Getenv("HOME")); len(entries) != 0 {
		t.Errorf("home changed: %v", entries)
	}
	// So does a skill whose own checkout sits where its link would go.
	clone := os.Getenv("HOME") + "/.claude/skills/foo"
	write(clone+"/skills/foo/SKILL.md", "# foo\n")
	callJSON(t, 0, "register", "foo", "--kind", "content", "--path", clone)
	if got := callJSON(t, 1, "skill", "add", "--source", "foo", "--path", "skills/foo", "--replace"); got["status"] != "failed" {
		t.Errorf("checkout in place: %v", got)
	}
	if data, err := os.ReadFile(clone + "/skills/foo/SKILL.md"); err != nil || string(data) != "# foo\n" {
		t.Errorf("the checkout moved: %q, %v", data, err)
	}
	// So does a skill whose place holds another source's checkout, whichever
	// entry comes first.
	pack := os.Getenv("HOME") + "/.claude/skills/pack"
	write(pack+"/skills/lint/SKILL.md", "# lint\n")
	write(src+"/skills/pack/SKILL.md", "# pack\n")
	callJSON(t, 0, "register", "pack", "--kind", "content", "--path", pack)
	lint, other := `{"source":"pack","path":"skills/lint"}`, `{"source":"my-setup","path":"skills/pack"}`
	for _, section := range []string{`{"skills":[` + lint + `,` + other + `]}`, `{"skills":[` + other + `,` + lint + `]}`} {
		if got := apply(1, section, "--replace"); got["status"] != "failed" {
			t.Errorf("section %s: %v", section, got)
		}
		if data, err := os.ReadFile(pack + "/skills/lint/SKILL.md"); err != nil || string(data) != "# lint\n" {
			t.Errorf("the checkout moved: %q, %v", data, err)
		}
	}

	// With ~/.claude/skills a link to ~/.agents/skills, those two places are
	// one link: add makes it once, remove takes it down and forgets both
	// records, beside the Antigravity link.
	t.Setenv("HOME", t.TempDir())
	shared := os.Getenv("HOME")
	if err := os.MkdirAll(shared+"/.agents/skills", 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(shared+"/.claude", 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(shared+"/.agents/skills", shared+"/.claude/skills"); err != nil {
		t.Fatal(err)
	}
	if got := callJSON(t, 0, "skill", "add", "--source", "my-setup", "--path", "skills/alpha"); len(got["changes"].([]any)) != 2 {
		t.Errorf("add to shared folders: %v", got)
	}
	if got := callJSON(t, 0, "skill", "remove", "alpha"); len(got["changes"].([]any)) != 3 {
		t.Errorf("remove from shared folders: %v", got)
	}
	if got := callJSON(t, 0, "skill", "list"); !reflect.DeepEqual(got["skills"], []any{}) {
		t.Errorf("list after remove from shared folders: %v", got)
	}

	// The Antigravity place works as the other two: a folder there is a
	// conflict and stays, --replace moves it to a backup; a checkout of the
	// skill's own source or of another source there fails; with ~/.gemini/config/skills a link into a source,
	// nothing is written there; link export leaves the place to skill.
	t.Setenv("HOME", t.TempDir())
	agy := os.Getenv("HOME") + "/.gemini/config/skills"
	write(agy+"/alpha/mine.txt", "mine\n")
	got = callJSON(t, 3, "skill", "add", "--source", "my-setup", "--path", "skills/alpha")
	wantConflicts = []any{map[string]any{"skill": "alpha", "dest": "~/.gemini/config/skills/alpha", "target": target,
		"reason": "a folder is in place; use --replace to move it to a backup"}}
	if data, _ := os.ReadFile(agy + "/alpha/mine.txt"); !reflect.DeepEqual(got["conflicts"], wantConflicts) || string(data) != "mine\n" {
		t.Errorf("conflict at the Antigravity place: %v", got)
	}
	got = callJSON(t, 0, "skill", "add", "--source", "my-setup", "--path", "skills/alpha", "--replace")
	want = []any{map[string]any{"skill": "alpha", "dest": "~/.gemini/config/skills/alpha", "action": "replace", "target": target,
		"backup": backups + "/.gemini/config/skills/alpha"}}
	if data, _ := os.ReadFile(backups + "/.gemini/config/skills/alpha/mine.txt"); !reflect.DeepEqual(got["changes"], want) ||
		string(data) != "mine\n" {
		t.Errorf("replace at the Antigravity place: %v", got)
	}
	if got := callJSON(t, 0, "link", "export"); !reflect.DeepEqual(got, map[string]any{"links": []any{}}) {
		t.Errorf("link export with an Antigravity skill: %v", got)
	}
	write(agy+"/foo/skills/foo/SKILL.md", "# foo\n")
	callJSON(t, 0, "unregister", "foo")
	callJSON(t, 0, "register", "foo", "--kind", "content", "--path", agy+"/foo")
	if got := callJSON(t, 1, "skill", "add", "--source", "foo", "--path", "skills/foo", "--replace"); got["status"] != "failed" {
		t.Errorf("checkout at the Antigravity place: %v", got)
	}
	if data, err := os.ReadFile(agy + "/foo/skills/foo/SKILL.md"); err != nil || string(data) != "# foo\n" {
		t.Errorf("the checkout moved: %q, %v", data, err)
	}
	if link, _ := os.Readlink(agy + "/alpha"); link != target {
		t.Errorf("the Antigravity link: %q", link)
	}
	write(agy+"/lint/skills/x/SKILL.md", "# x\n")
	write(src+"/skills/lint/SKILL.md", "# lint\n")
	callJSON(t, 0, "register", "agylint", "--kind", "content", "--path", agy+"/lint")
	if got := callJSON(t, 1, "skill", "add", "--source", "my-setup", "--path", "skills/lint", "--replace"); got["status"] != "failed" {
		t.Errorf("another source's checkout at the Antigravity place: %v", got)
	}
	if data, err := os.ReadFile(agy + "/lint/skills/x/SKILL.md"); err != nil || string(data) != "# x\n" {
		t.Errorf("the checkout moved: %q, %v", data, err)
	}
	t.Setenv("HOME", t.TempDir())
	callJSON(t, 0, "link", "add", "~/.gemini/config/skills", "--source", "my-setup", "--path", "other")
	if got := callJSON(t, 1, "skill", "add", "--source", "my-setup", "--path", "skills/beta"); got["status"] != "failed" {
		t.Errorf("add inside a source at the Antigravity place: %v", got)
	}
	if _, err := os.Lstat(src + "/other/beta"); err == nil {
		t.Error("add wrote inside the source")
	}

	// Bad input is refused.
	for _, args := range [][]string{
		{"add", "--path", "skills/alpha"},
		{"add", "--source", "my-setup", "--path", "../x"},
		{"add", "--source", "my-setup", "--path", "."},
		{"add", "--source", "my-setup", "--path", "skills/alpha", "extra"},
		{"remove"},
		{"remove", "a/b"},
		{"remove", ".."},
		{"remove", "."},
		{"remove", "alpha", "beta"},
		{"apply", "--force"},
		{"list", "x"},
		{"frob"},
	} {
		if got := callJSON(t, 1, append([]string{"skill"}, args...)...); got["error"].(map[string]any)["code"] != "invalid_arguments" {
			t.Errorf("%q: %v", args, got)
		}
	}
	for _, section := range []string{
		`{"skills":[{"source":"my-setup","path":"skills/alpha"},{"source":"my-setup","path":"other/alpha"}]}`,
		`{"skills":[{"source":"my-setup","path":"/skills/alpha"}]}`,
		`{"skills":[{"source":"my-setup","path":"skills/alpha","x":1}]}`,
		`{"skills":[{"source":"my-setup","path":"skills/alpha"}]}{}`,
		`{}`,
	} {
		if got := apply(1, section); got["error"].(map[string]any)["code"] != "invalid_arguments" {
			t.Errorf("section %s: %v", section, got)
		}
	}
	// A blocked section installs no bundled skill either.
	t.Setenv("HOME", t.TempDir())
	if got := apply(4, `{"skills":[{"source":"nowhere","path":"skills/x"}],"bundled":true}`); got["kept"] != nil {
		t.Errorf("blocked with bundled: %v", got)
	}
	if _, err := os.Lstat(os.Getenv("HOME") + "/.claude/skills/nutshell"); !os.IsNotExist(err) {
		t.Errorf("a blocked section installed the bundled skills: %v", err)
	}
}
