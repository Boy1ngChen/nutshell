// Layer 2 (tools) brings a repository inside nutshell's borders with project
// adopt, on temporary repositories, a temporary agent-work and a temporary
// HOME, with project.keep_ai_files_out on (TestCheckKeepAIFilesOut covers
// it off): without a recorded agent-work it is blocked and writes nothing; a
// fixture repository gets exactly the owner and repository folders with
// their one-line notes and the four AI-material lines in its exclude file,
// existing exclude lines kept and .gitignore untouched; a dry run reports
// the same and writes nothing; a second run changes nothing; existing notes
// stay byte for byte; architecture.md and the notes that existed are
// reported; origin is read as stored, before a global insteadOf rewrite; an
// owner or repository folder that differs only in case is used, and one with
// the exact name wins; a pattern line counts as present as git reads it
// (leading spaces kept, trailing ones dropped); a recorded agent-work that
// is gone blocks the run; in a linked worktree the lines land in the exclude
// file shared with the main checkout and git check-ignore confirms a planted
// CLAUDE.md is ignored; a repository without origin is pending, not guessed,
// and still gets its exclude lines; an origin with credentials, a local
// origin or a name that is not one path part is a failure; the log holds the
// real run without the repository path, and not the dry run.
// Run go test -run '^TestProject$'.
package cmd

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestProject(t *testing.T) {
	useTempHome(t)
	home := os.Getenv("HOME")
	callJSON(t, 0, "setting", "set", "project.keep_ai_files_out", "true")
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
	git := func(dir string, args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %q: %v: %s", args, err, out)
		}
		return string(out)
	}
	// repo makes a repository with one commit, origin set unless empty, and
	// its exclude file holding a line of the user's.
	repo := func(name, origin string) string {
		t.Helper()
		dir := home + "/src/" + name
		git(home, "init", "-q", dir)
		git(dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "--allow-empty", "-m", "first")
		if origin != "" {
			git(dir, "remote", "add", "origin", origin)
		}
		write(dir+"/.git/info/exclude", "# the user's own\n*.log")
		return dir
	}
	// projects lists every path under agent-work/projects.
	projects := func() []string {
		var list []string
		filepath.WalkDir(home+"/aw/projects", func(path string, d os.DirEntry, err error) error {
			if err == nil && path != home+"/aw/projects" {
				list = append(list, strings.TrimPrefix(path, home+"/aw/projects/"))
			}
			return nil
		})
		return list
	}
	lines := "CLAUDE.md\nAGENTS.override.md\nGEMINI.md\n.claude/\n"
	adds := func(exclude string, patterns ...string) []any {
		var list []any
		for _, p := range patterns {
			list = append(list, map[string]any{"action": "add", "path": exclude, "line": p})
		}
		return list
	}

	// Without a recorded agent-work: blocked, nothing written.
	tool := repo("tool", "https://github.com/Owner1/tool.git")
	write(tool+"/.gitignore", "bin/\n")
	exclude := tool + "/.git/info/exclude"
	got := callJSON(t, 4, "project", "adopt", tool)
	if got["status"] != "blocked" || !reflect.DeepEqual(got["blocked_by"], []any{"workdir"}) || read(exclude) != "# the user's own\n*.log" {
		t.Errorf("without agent-work: %v", got)
	}
	callJSON(t, 0, "workdir", "init", home+"/aw")

	// A dry run reports the changes and writes nothing.
	ownerNotes, toolNotes := home+"/aw/projects/Owner1/notes.md", home+"/aw/projects/Owner1/tool/notes.md"
	changes := append(adds(exclude, "CLAUDE.md", "AGENTS.override.md", "GEMINI.md", ".claude/"),
		map[string]any{"action": "create", "path": ownerNotes}, map[string]any{"action": "create", "path": toolNotes})
	report := map[string]any{"owner": "Owner1", "repo": "tool", "architecture": false, "exclude": exclude,
		"notes": []any{map[string]any{"path": ownerNotes, "existed": false}, map[string]any{"path": toolNotes, "existed": false}}}
	check := func(got map[string]any, status string, changes []any) {
		t.Helper()
		if got["status"] != status || !reflect.DeepEqual(got["changes"], changes) || !reflect.DeepEqual(got["project"], report) ||
			len(got["pending"].([]any))+len(got["failures"].([]any))+len(got["blocked_by"].([]any)) != 0 {
			t.Errorf("project adopt: %v", got)
		}
	}
	check(callJSON(t, 0, "project", "adopt", tool, "--dry-run"), "changed", changes)
	if read(exclude) != "# the user's own\n*.log" || len(projects()) != 0 {
		t.Errorf("the dry run wrote: %q, %q", read(exclude), projects())
	}

	// adopt: exactly the two folders, their notes and the four lines; the
	// user's lines and .gitignore stay; a planted CLAUDE.md and .claude/
	// are ignored.
	check(callJSON(t, 0, "project", "adopt", tool), "changed", changes)
	if read(exclude) != "# the user's own\n*.log\n"+lines {
		t.Errorf("exclude:\n%s", read(exclude))
	}
	if p := projects(); !reflect.DeepEqual(p, []string{"Owner1", "Owner1/notes.md", "Owner1/tool", "Owner1/tool/notes.md"}) {
		t.Errorf("projects: %q", p)
	}
	if read(ownerNotes) != "# Owner1\n" || read(toolNotes) != "# Owner1/tool\n" || read(tool+"/.gitignore") != "bin/\n" {
		t.Errorf("notes or .gitignore: %q %q %q", read(ownerNotes), read(toolNotes), read(tool+"/.gitignore"))
	}
	write(tool+"/CLAUDE.md", "x\n")
	write(tool+"/.claude/settings.json", "{}\n")
	if out := git(tool, "status", "--porcelain"); out != "?? .gitignore\n" {
		t.Errorf("AI material shows in git status: %q", out)
	}

	// A second run changes nothing and reports the notes as there.
	report["notes"] = []any{map[string]any{"path": ownerNotes, "existed": true}, map[string]any{"path": toolNotes, "existed": true}}
	check(callJSON(t, 0, "project", "adopt", tool), "unchanged", []any{})

	// Another repository of the same owner, over scp-like SSH, with
	// architecture.md and one of the lines already excluded: the owner's
	// notes stay byte for byte, only the missing lines are added.
	write(ownerNotes, "# Owner1\n\nCommit straight to main.\n")
	other := repo("other", "git@github.com:Owner1/other.git")
	write(other+"/architecture.md", "notes\n")
	write(other+"/.git/info/exclude", "GEMINI.md\n")
	otherNotes := home + "/aw/projects/Owner1/other/notes.md"
	report = map[string]any{"owner": "Owner1", "repo": "other", "architecture": true, "exclude": other + "/.git/info/exclude",
		"notes": []any{map[string]any{"path": ownerNotes, "existed": true}, map[string]any{"path": otherNotes, "existed": false}}}
	check(callJSON(t, 0, "project", "adopt", other), "changed",
		append(adds(other+"/.git/info/exclude", "CLAUDE.md", "AGENTS.override.md", ".claude/"), map[string]any{"action": "create", "path": otherNotes}))
	if read(ownerNotes) != "# Owner1\n\nCommit straight to main.\n" || read(other+"/.git/info/exclude") != "GEMINI.md\nCLAUDE.md\nAGENTS.override.md\n.claude/\n" {
		t.Errorf("existing notes or lines: %q %q", read(ownerNotes), read(other+"/.git/info/exclude"))
	}

	// A linked worktree: the lines land in the exclude file it shares with
	// the main checkout, and git check-ignore sees a planted CLAUDE.md.
	main := repo("shared", "ssh://git@example.invalid/Team/shared.git")
	git(main, "worktree", "add", "-q", home+"/wt", "-b", "feature")
	report = map[string]any{"owner": "Team", "repo": "shared", "architecture": false, "exclude": main + "/.git/info/exclude",
		"notes": []any{map[string]any{"path": home + "/aw/projects/Team/notes.md", "existed": false},
			map[string]any{"path": home + "/aw/projects/Team/shared/notes.md", "existed": false}}}
	check(callJSON(t, 0, "project", "adopt", home+"/wt"), "changed",
		append(adds(main+"/.git/info/exclude", "CLAUDE.md", "AGENTS.override.md", "GEMINI.md", ".claude/"),
			map[string]any{"action": "create", "path": home + "/aw/projects/Team/notes.md"},
			map[string]any{"action": "create", "path": home + "/aw/projects/Team/shared/notes.md"}))
	write(home+"/wt/CLAUDE.md", "x\n")
	if out := git(home+"/wt", "check-ignore", "CLAUDE.md"); out != "CLAUDE.md\n" {
		t.Errorf("check-ignore in the worktree: %q", out)
	}
	if _, err := os.Stat(home + "/wt/.git/info"); err == nil {
		t.Error("the worktree got an exclude file of its own")
	}

	// An origin whose owner and name differ only in case uses the folders
	// that are there; a pattern after a leading space is not the pattern
	// (git keeps leading spaces), one before trailing spaces is.
	cased := repo("cased", "https://github.com/owner1/TOOL.git")
	write(cased+"/.git/info/exclude", " CLAUDE.md\nGEMINI.md  \n")
	report = map[string]any{"owner": "owner1", "repo": "TOOL", "architecture": false, "exclude": cased + "/.git/info/exclude",
		"notes": []any{map[string]any{"path": ownerNotes, "existed": true}, map[string]any{"path": toolNotes, "existed": true}}}
	before := projects()
	check(callJSON(t, 0, "project", "adopt", cased), "changed", adds(cased+"/.git/info/exclude", "CLAUDE.md", "AGENTS.override.md", ".claude/"))
	if !reflect.DeepEqual(projects(), before) || read(cased+"/.git/info/exclude") != " CLAUDE.md\nGEMINI.md  \nCLAUDE.md\nAGENTS.override.md\n.claude/\n" {
		t.Errorf("cased origin: %q %q", projects(), read(cased+"/.git/info/exclude"))
	}

	// A folder named exactly as origin wins over one that differs in case;
	// this needs a file system that tells the two apart (macOS's default
	// does not).
	write(home+"/case-probe", "")
	_, err := os.Stat(home + "/CASE-PROBE")
	caseSensitive := err != nil
	if caseSensitive {
		write(home+"/aw/projects/owner1/notes.md", "# owner1, by hand\n")
		exact := repo("exact", "https://github.com/owner1/exact.git")
		report = map[string]any{"owner": "owner1", "repo": "exact", "architecture": false, "exclude": exact + "/.git/info/exclude",
			"notes": []any{map[string]any{"path": home + "/aw/projects/owner1/notes.md", "existed": true},
				map[string]any{"path": home + "/aw/projects/owner1/exact/notes.md", "existed": false}}}
		check(callJSON(t, 0, "project", "adopt", exact), "changed", append(adds(exact+"/.git/info/exclude", "CLAUDE.md", "AGENTS.override.md", "GEMINI.md", ".claude/"),
			map[string]any{"action": "create", "path": home + "/aw/projects/owner1/exact/notes.md"}))
	}

	// origin is read as stored: a global insteadOf that adds a token does
	// not make it a URL with credentials.
	git(home, "config", "--global", "url.https://u:TOKEN-MARKER@github.com/.insteadOf", "https://github.com/")
	rewritten := repo("rewritten", "https://github.com/Owner4/rewritten.git")
	if got := callJSON(t, 0, "project", "adopt", rewritten); got["status"] != "changed" || got["project"].(map[string]any)["owner"] != "Owner4" ||
		strings.Contains(mustJSON(got), "TOKEN-MARKER") {
		t.Errorf("origin under an insteadOf rewrite: %v", got)
	}
	git(home, "config", "--global", "--unset", "url.https://u:TOKEN-MARKER@github.com/.insteadOf")

	// A recorded agent-work that is gone blocks the run, which recreates
	// nothing.
	os.Rename(home+"/aw", home+"/aw-moved")
	if got := callJSON(t, 4, "project", "adopt", cased); !reflect.DeepEqual(got["blocked_by"], []any{"workdir"}) {
		t.Errorf("agent-work gone: %v", got)
	}
	if _, err := os.Stat(home + "/aw"); err == nil {
		t.Error("a gone agent-work was recreated")
	}
	os.Rename(home+"/aw-moved", home+"/aw")

	// Without origin (another remote does not count): pending, nothing
	// guessed, the exclude lines written.
	bare := repo("bare", "")
	git(bare, "remote", "add", "upstream", "https://github.com/Owner3/bare.git")
	got = callJSON(t, 0, "project", "adopt", bare)
	if got["status"] != "pending" || !strings.Contains(mustJSON(got["pending"]), "origin") || got["project"].(map[string]any)["owner"] != nil ||
		!reflect.DeepEqual(got["changes"], adds(bare+"/.git/info/exclude", "CLAUDE.md", "AGENTS.override.md", "GEMINI.md", ".claude/")) {
		t.Errorf("without origin: %v", got)
	}
	if p := projects(); slices.ContainsFunc(p, func(s string) bool { return strings.Contains(s, "bare") }) {
		t.Errorf("notes for a repository without origin: %q", p)
	}

	// An origin with credentials, a local origin and a name that is not one
	// path part are failures; none is echoed or makes notes.
	before = projects()
	for name, origin := range map[string]string{"secret": "https://u:SECRET-MARKER@github.com/Owner2/secret.git", "local": "/srv/git/local.git",
		"dots": "https://example.invalid/../dots.git", "short": "https://example.invalid/short.git", "file": "file:///srv/git/file.git"} {
		dir := repo(name, origin)
		got = callJSON(t, 1, "project", "adopt", dir)
		if got["status"] != "failed" || len(got["failures"].([]any)) != 1 || strings.Contains(mustJSON(got), "SECRET-MARKER") {
			t.Errorf("origin %s: %v", name, got)
		}
	}
	if !reflect.DeepEqual(projects(), before) {
		t.Errorf("a refused origin made notes: %q", projects())
	}

	// Not a repository, and bad arguments.
	os.MkdirAll(home+"/plain", 0755)
	for _, args := range [][]string{{"adopt", home + "/plain"}, {"adopt"}, {"adopt", tool, tool}, {"adopt", "--force", tool}, {"frob"}, {}} {
		if got := callJSON(t, 1, append([]string{"project"}, args...)...); got["error"].(map[string]any)["code"] != "invalid_arguments" {
			t.Errorf("%q: %v", args, got)
		}
	}

	// The log holds each real adopt, with the path masked, and no dry run.
	log := callJSON(t, 0, "log")["log"].([]any)
	var adopts []string
	for _, e := range log {
		if e := e.(map[string]any); e["tool"] == "project" {
			adopts = append(adopts, mustJSON(e["command"])+mustJSON(e["args"]))
		}
	}
	if want := map[bool]int{true: 19, false: 18}[caseSensitive]; len(adopts) != want || strings.Contains(mustJSON(log), "--dry-run") || strings.Contains(strings.Join(adopts, ""), home) {
		t.Errorf("log: %q", adopts)
	}

	// The card.
	cards := callJSON(t, 0, "tools")["tools"].([]any)
	i := slices.IndexFunc(cards, func(c any) bool { return c.(map[string]any)["name"] == "project" })
	if c := mustJSON(cards[max(i, 0)]); i < 0 || c != `{"commands":[{"args":["adopt"],"effect":"write","idempotent":true},`+
		`{"args":["adopt","--dry-run"],"effect":"read","idempotent":true}],"kind":"tool","level":1,"name":"project","needs":["workdir"],`+
		`"requires":["git"],"summary":"Bring a repository inside the borders: notes folders in agent-work, and AI material kept out of git when project.keep_ai_files_out is on"}` {
		t.Errorf("card: %s", c)
	}
}
