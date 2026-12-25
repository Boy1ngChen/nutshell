// Layer 2 (tools) makes generic managed links with link, in a temporary HOME,
// on the review link ~/.config/my-setup/review -> review/: a fresh home
// gets the link and the script behind it runs; a second apply is unchanged; a
// folder in place is a conflict and stays untouched; --replace backs it up
// first and then links; a section that lists some links touches only those;
// export lists the managed links no other tool owns, an adopted one included,
// and applies as is on a new home. Run go test -run '^TestLink$'.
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

func TestLink(t *testing.T) {
	useTempHome(t)
	home := os.Getenv("HOME")
	write := func(path, text string, mode os.FileMode) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), mode); err != nil {
			t.Fatal(err)
		}
	}
	src := t.TempDir()
	write(src+"/review/review.sh", "#!/bin/sh\necho reviewed\n", 0755)
	write(src+"/rules/global.md", "rules\n", 0644)
	callJSON(t, 0, "register", "setup", "--kind", "content", "--path", src)
	apply := func(code int, section string, args ...string) map[string]any {
		t.Helper()
		stdin = strings.NewReader(section)
		defer func() { stdin = os.Stdin }()
		return callJSON(t, code, append([]string{"link", "apply"}, args...)...)
	}
	runs := func(dir string) bool {
		out, err := exec.Command(dir + "/review.sh").Output()
		return err == nil && string(out) == "reviewed\n"
	}
	dest, target := home+"/.config/my-setup/review", src+"/review"
	const review = `{"links":[{"dest":"~/.config/my-setup/review","source":"setup","path":"review"}]}`

	// A dry run changes nothing; a fresh home gets the link, its folders
	// included, and the script behind it runs; a second apply is unchanged.
	if got := apply(0, review, "--dry-run"); got["status"] != "changed" || len(got["changes"].([]any)) != 1 {
		t.Errorf("dry run: %v", got)
	}
	if _, err := os.Lstat(dest); err == nil {
		t.Error("dry run made the link")
	}
	got := apply(0, review)
	want := []any{map[string]any{"dest": "~/.config/my-setup/review", "action": "link", "target": target}}
	if link, _ := os.Readlink(dest); got["status"] != "changed" || !reflect.DeepEqual(got["changes"], want) || link != target || !runs(dest) {
		t.Errorf("fresh home: %v, link %q", got, link)
	}
	unchanged := map[string]any{"status": "unchanged", "changes": []any{}, "pending": []any{}, "conflicts": []any{}, "failures": []any{},
		"blocked_by": []any{}}
	if got := apply(0, review); !reflect.DeepEqual(got, unchanged) {
		t.Errorf("second apply: %v", got)
	}
	// add takes the destination as ~/... or as an absolute path in HOME.
	if got := callJSON(t, 0, "link", "add", dest, "--source", "setup", "--path", "review"); got["status"] != "unchanged" {
		t.Errorf("add of the same link: %v", got)
	}
	if got := callJSON(t, 0, "link", "add", "~/bin/rules.md", "--source", "setup", "--path", "rules/global.md"); got["status"] != "changed" {
		t.Errorf("add: %v", got)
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
		if e.Tool == "link" {
			logged = append(logged, strings.Join(append([]string{e.Command}, e.Args...), " "))
		}
	}
	addLine := "add … --source … --path …"
	if !reflect.DeepEqual(logged, []string{"apply", "apply", addLine, addLine}) {
		t.Errorf("log: %q", logged)
	}

	// A folder in place is a conflict and stays; a section that lists only
	// the other link leaves it alone; list shows it changed.
	os.Remove(dest)
	write(dest+"/mine.txt", "mine\n", 0644)
	if got := apply(0, `{"links":[{"dest":"~/bin/rules.md","source":"setup","path":"rules/global.md"}]}`); !reflect.DeepEqual(got, unchanged) {
		t.Errorf("partial section: %v", got)
	}
	got = apply(3, review)
	if conflicts := got["conflicts"].([]any); got["status"] != "conflict" || len(conflicts) != 1 || conflicts[0].(map[string]any)["target"] != target {
		t.Errorf("conflict: %v", got)
	}
	if data, err := os.ReadFile(dest + "/mine.txt"); err != nil || string(data) != "mine\n" {
		t.Errorf("the folder changed: %q, %v", data, err)
	}
	wantList := []any{
		map[string]any{"dest": "~/.config/my-setup/review", "source": "setup", "target": target, "state": "changed"},
		map[string]any{"dest": "~/bin/rules.md", "source": "setup", "target": src + "/rules/global.md", "state": "linked"},
	}
	if got := callJSON(t, 0, "link", "list"); !reflect.DeepEqual(got["links"], wantList) {
		t.Errorf("list: %v", got)
	}

	// --replace moves the folder into backups/<date>/ under its path in HOME
	// and then links.
	backups := os.Getenv("XDG_STATE_HOME") + "/nutshell/backups/" + time.Now().Format("2006-01-02")
	got = apply(0, review, "--replace")
	change := got["changes"].([]any)[0].(map[string]any)
	if link, _ := os.Readlink(dest); got["status"] != "changed" || change["action"] != "replace" || link != target ||
		change["backup"] != backups+"/.config/my-setup/review" {
		t.Errorf("replace: %v", got)
	}
	if data, err := os.ReadFile(backups + "/.config/my-setup/review/mine.txt"); err != nil || string(data) != "mine\n" {
		t.Errorf("backup: %q, %v", data, err)
	}

	// export lists the managed links, not the rules tool's; applied as is to a
	// new home whose source is a copy, with the original unreadable, it links
	// there and the script runs.
	callJSON(t, 0, "rules", "link", "--source", "setup", "--path", "rules/global.md", "--agents", "claude")
	got = callJSON(t, 0, "link", "export")
	wantExport := []any{
		map[string]any{"dest": "~/.config/my-setup/review", "source": "setup", "path": "review"},
		map[string]any{"dest": "~/bin/rules.md", "source": "setup", "path": "rules/global.md"},
	}
	if !reflect.DeepEqual(got, map[string]any{"links": wantExport}) {
		t.Errorf("export: %v", got)
	}
	exported, _ := json.Marshal(got)
	state := os.Getenv("XDG_STATE_HOME")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	home = os.Getenv("HOME")
	moved := t.TempDir()
	write(moved+"/review/review.sh", "#!/bin/sh\necho reviewed\n", 0755)
	write(moved+"/rules/global.md", "rules\n", 0644)
	callJSON(t, 0, "register", "setup", "--kind", "content", "--path", moved)
	if err := os.Chmod(src, 0); err != nil {
		t.Fatal(err)
	}
	got = apply(0, string(exported))
	os.Chmod(src, 0755)
	if link, _ := os.Readlink(home + "/.config/my-setup/review"); got["status"] != "changed" || link != moved+"/review" ||
		!runs(home+"/.config/my-setup/review") {
		t.Errorf("new home: %v, link %q", got, link)
	}

	// A review link made by hand into a checkout is exported once adopt has
	// recorded it; with nothing managed, export is empty.
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	home = os.Getenv("HOME")
	if got := callJSON(t, 0, "link", "export"); !reflect.DeepEqual(got, map[string]any{"links": []any{}}) {
		t.Errorf("empty export: %v", got)
	}
	repo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo += "/my-setup"
	write(repo+"/review/review.sh", "#!/bin/sh\necho reviewed\n", 0755)
	for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", "https://github.com/o/my-setup.git"}} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %q: %v %s", args, err, out)
		}
	}
	if err := os.MkdirAll(home+"/.config/my-setup", 0755); err != nil {
		t.Fatal(err)
	}
	linkDir, err := filepath.EvalSymlinks(home + "/.config/my-setup")
	if err != nil {
		t.Fatal(err)
	}
	relative, err := filepath.Rel(linkDir, repo+"/review")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(relative, home+"/.config/my-setup/review"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(repo, home+"/.config/whole"); err != nil {
		t.Fatal(err)
	}
	callJSON(t, 0, "adopt")
	want = []any{
		map[string]any{"dest": "~/.config/my-setup/review", "source": "my-setup", "path": "review"},
		map[string]any{"dest": "~/.config/whole", "source": "my-setup", "path": "."},
	}
	if got := callJSON(t, 0, "link", "export"); !reflect.DeepEqual(got["links"], want) {
		t.Errorf("export after adopt: %v", got)
	}
	// A link to the whole checkout reads back as the same link.
	if got := apply(0, `{"links":[{"dest":"~/.config/whole","source":"my-setup","path":"."}]}`, "--dry-run"); !reflect.DeepEqual(got, unchanged) {
		t.Errorf("checkout root: %v", got)
	}
	os.Remove(home + "/.config/whole")
	// The review link, once removed by hand, is listed missing and no longer
	// exported.
	os.Remove(home + "/.config/my-setup/review")
	wantList = []any{
		map[string]any{"dest": "~/.config/my-setup/review", "source": "my-setup", "target": relative, "state": "missing"},
		map[string]any{"dest": "~/.config/whole", "source": "my-setup", "target": repo, "state": "missing"},
	}
	if got := callJSON(t, 0, "link", "list"); !reflect.DeepEqual(got["links"], wantList) {
		t.Errorf("list after removal: %v", got)
	}
	if got := callJSON(t, 0, "link", "export"); !reflect.DeepEqual(got, map[string]any{"links": []any{}}) {
		t.Errorf("export after removal: %v", got)
	}
	t.Setenv("XDG_STATE_HOME", state)

	// An unregistered source blocks (exit 4); a missing path, a tools source or
	// a folder that is a link out of its source fails; none of them touches
	// anything; bad input is refused.
	t.Setenv("HOME", t.TempDir())
	home = os.Getenv("HOME")
	if got := apply(4, `{"links":[{"dest":"~/x","source":"absent","path":"review"}]}`); got["status"] != "blocked" ||
		!reflect.DeepEqual(got["blocked_by"], []any{"register"}) {
		t.Errorf("unregistered source: %v", got)
	}
	if got := apply(1, `{"links":[{"dest":"~/x","source":"setup","path":"none"}]}`); got["status"] != "failed" {
		t.Errorf("missing path: %v", got)
	}
	callJSON(t, 0, "register", "mytools", "--kind", "tools", "--path", src)
	if got := apply(1, `{"links":[{"dest":"~/x","source":"mytools","path":"review"}]}`); got["status"] != "failed" {
		t.Errorf("tools source: %v", got)
	}
	if err := os.Symlink(t.TempDir(), src+"/elsewhere"); err != nil {
		t.Fatal(err)
	}
	if got := apply(1, `{"links":[{"dest":"~/x","source":"setup","path":"elsewhere"}]}`); got["status"] != "failed" {
		t.Errorf("folder outside its source: %v", got)
	}
	if entries, _ := os.ReadDir(home); len(entries) != 0 {
		t.Errorf("home changed: %v", entries)
	}
	// A destination that is its own source fails and stays.
	write(home+"/.config/my-setup/review/review.sh", "mine\n", 0755)
	callJSON(t, 0, "register", "inhome", "--kind", "content", "--path", home+"/.config/my-setup/review")
	if got := apply(1, `{"links":[{"dest":"~/.config/my-setup/review","source":"inhome","path":"."}]}`, "--replace"); got["status"] != "failed" {
		t.Errorf("destination holding its source: %v", got)
	}
	if data, _ := os.ReadFile(home + "/.config/my-setup/review/review.sh"); string(data) != "mine\n" {
		t.Errorf("the source changed: %q", data)
	}
	// So does a destination where a registered source lies, whichever entry
	// of the section comes first.
	write(home+"/pack/review/review.sh", "#!/bin/sh\necho reviewed\n", 0755)
	callJSON(t, 0, "register", "pack", "--kind", "content", "--path", home+"/pack")
	first, second := `{"dest":"~/y","source":"pack","path":"review"}`, `{"dest":"~/pack","source":"setup","path":"review"}`
	for _, section := range []string{`{"links":[` + first + `,` + second + `]}`, `{"links":[` + second + `,` + first + `]}`} {
		if got := apply(1, section, "--replace"); got["status"] != "failed" {
			t.Errorf("section %s: %v", section, got)
		}
		if !runs(home + "/pack/review") {
			t.Error("the source moved")
		}
	}
	// So does a destination behind another link, inside a source, also in a
	// folder not made yet.
	callJSON(t, 0, "link", "add", "~/app", "--source", "setup", "--path", "review")
	if got := callJSON(t, 1, "link", "add", "~/app/review.sh", "--source", "setup", "--path", "rules/global.md", "--replace"); got["status"] != "failed" {
		t.Errorf("destination inside a source: %v", got)
	}
	if !runs(src + "/review") {
		t.Error("the source's script changed")
	}
	if got := callJSON(t, 1, "link", "add", "~/app/config/rules.md", "--source", "setup", "--path", "rules/global.md"); got["status"] != "failed" {
		t.Errorf("new folder inside a source: %v", got)
	}
	if _, err := os.Lstat(src + "/review/config"); err == nil {
		t.Error("a folder was made inside the source")
	}
	// rules keeps out of a source too, when an agent's folder is a link into it.
	write(src+"/claude/CLAUDE.md", "tracked\n", 0644)
	callJSON(t, 0, "link", "add", "~/.claude", "--source", "setup", "--path", "claude")
	if got := callJSON(t, 1, "rules", "link", "--source", "setup", "--path", "rules/global.md", "--agents", "claude", "--replace"); got["status"] != "failed" {
		t.Errorf("rules inside a source: %v", got)
	}
	if data, err := os.ReadFile(src + "/claude/CLAUDE.md"); err != nil || string(data) != "tracked\n" {
		t.Errorf("the source's CLAUDE.md changed: %q, %v", data, err)
	}
	for _, args := range [][]string{
		{"add", "/etc/x", "--source", "setup", "--path", "review"},
		{"add", "~/x", "--path", "review"},
		{"add", "--source", "setup", "--path", "review"},
		{"add", "~/.claude/CLAUDE.md", "--source", "setup", "--path", "rules/global.md"},
		{"apply", "--force"},
		{"remove", "~/x"},
	} {
		if got := callJSON(t, 1, append([]string{"link"}, args...)...); got["error"].(map[string]any)["code"] != "invalid_arguments" {
			t.Errorf("%q: %v", args, got)
		}
	}
	for _, section := range []string{
		`{"links":[{"dest":"~/../x","source":"setup","path":"review"}]}`,
		`{"links":[{"dest":"~/./x","source":"setup","path":"review"}]}`,
		`{"links":[{"dest":"~/x","source":"setup","path":"../x"}]}`,
		`{"links":[{"dest":"~/x","source":"setup","path":"review"},{"dest":"~/x","source":"setup","path":"rules"}]}`,
		`{"links":[{"dest":"~/x","source":"setup","path":"review","x":1}]}`,
		`{}`,
	} {
		if got := apply(1, section); got["error"].(map[string]any)["code"] != "invalid_arguments" {
			t.Errorf("section %s: %v", section, got)
		}
	}
}
