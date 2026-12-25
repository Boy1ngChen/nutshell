// Layer 2 (tools) brings the user's repositories back with repo apply, in a
// temporary HOME whose origins https://example.invalid/<name>.git are local
// bare repositories reached through url.<base>.insteadOf. TestRepoApply: a
// section exported on one machine, one root edited, clones each repository
// at root/path with its branch, or detached at its commit; a second apply
// is unchanged without a network call; another repository or a plain folder
// at the place is a conflict and stays; a branch or a commit the remote
// lacks is pending and leaves nothing behind (the dry run cannot see a
// missing commit and reports a clone); an unknown host key and a refused
// login are pending without a prompt; a bad entry fails; the dry run writes
// nothing; a real apply is logged. TestRepoWalk: not_scanned is a manual
// pending entry nutshell done clears, and a section that lists repositories
// waits for need on a machine without git. TestRepoExportScan: nutshell
// export --scan carries the section and without it says not_scanned.
// Run go test -run '^TestRepo(Apply|Walk|ExportScan)$'.
package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

// repoSection is the section for repo apply with the given repository
// entries.
func repoSection(repos ...string) string {
	return `{"repos":[` + strings.Join(repos, ",") + `]}`
}

func TestRepoApply(t *testing.T) {
	useTempHome(t)
	home := os.Getenv("HOME")
	fixtures := repoFixture(t)
	// The old machine: alpha on a branch, beta detached at a tag.
	repoGit(t, home, "clone", "-q", "https://example.invalid/alpha.git", home+"/sandbox/alpha")
	repoGit(t, home+"/sandbox/alpha", "checkout", "-q", "-b", "topic")
	repoGit(t, home+"/sandbox/alpha", "push", "-q", "-u", "origin", "topic")
	beta := home + "/work/beta"
	repoGit(t, home, "clone", "-q", "https://example.invalid/beta.git", beta)
	writeFile(t, beta+"/two", "2\n")
	repoGit(t, beta, "add", "two")
	repoGit(t, beta, "commit", "-q", "-m", "two")
	repoGit(t, beta, "push", "-q", "origin", "main")
	repoGit(t, beta, "checkout", "-q", "--detach", "HEAD~1")
	commit := repoGit(t, beta, "rev-parse", "HEAD")
	got, _ := botRun(t, 0, "", "repo", "export", "--scan", "~/sandbox", "--scan", "~/work")
	repos := got["repos"].([]any)
	repos[1].(map[string]any)["root"] = "~/projects" // the user wants beta there now
	section, _ := json.Marshal(map[string]any{"repos": repos})
	os.RemoveAll(home + "/sandbox")
	os.RemoveAll(home + "/work")

	// The dry run reports both clones and writes nothing.
	before := treeHash(t, os.Getenv("XDG_STATE_HOME"), home)
	if got, text := botRun(t, 0, string(section), "repo", "apply", "--dry-run"); got["status"] != "changed" || len(got["changes"].([]any)) != 2 {
		t.Errorf("dry run: %s", text)
	}
	if treeHash(t, os.Getenv("XDG_STATE_HOME"), home) != before {
		t.Error("the dry run wrote")
	}
	got, text := botRun(t, 0, string(section), "repo", "apply")
	if want := `[{"action":"clone","path":"~/sandbox/alpha"},{"action":"clone","path":"~/projects/beta"}]`; got["status"] != "changed" ||
		mustJSON(got["changes"]) != want {
		t.Errorf("apply: %s", text)
	}
	if b := repoGit(t, home+"/sandbox/alpha", "symbolic-ref", "--short", "HEAD"); b != "topic" {
		t.Errorf("alpha is on %s", b)
	}
	if c := repoGit(t, home+"/projects/beta", "rev-parse", "HEAD"); c != commit {
		t.Errorf("beta is at %s, want %s", c, commit)
	}
	if log := callJSON(t, 0, "log")["log"].([]any); len(log) != 1 || !strings.Contains(mustJSON(log[0]), `"repo"`) {
		t.Errorf("log: %v", log)
	}

	// A second apply finds both and asks no server: every request fails now.
	writeFile(t, os.Getenv("GIT_CONFIG_GLOBAL"), "[url \"file:///nonexistent/\"]\n\tinsteadOf = https://example.invalid/\n")
	if got, text := botRun(t, 0, string(section), "repo", "apply"); got["status"] != "unchanged" {
		t.Errorf("second apply: %s", text)
	}
	writeFile(t, os.Getenv("GIT_CONFIG_GLOBAL"), "[url \"file://"+fixtures+"/\"]\n\tinsteadOf = https://example.invalid/\n")

	// Another repository, or a plain folder, at the place is the agent's call.
	entry := func(path, origin, checkout string) string {
		return `{"root":"~/sandbox","path":"` + path + `","origin":"` + origin + `",` + checkout + `}`
	}
	os.MkdirAll(home+"/sandbox/plain", 0755)
	before = treeHash(t, os.Getenv("XDG_STATE_HOME"), home)
	got, text = botRun(t, 3, repoSection(entry("alpha", "https://example.invalid/gamma.git", `"branch":"main"`),
		entry("plain", "https://example.invalid/gamma.git", `"branch":"main"`)), "repo", "apply")
	if conflicts, _ := got["conflicts"].([]any); got["status"] != "conflict" || len(conflicts) != 2 {
		t.Errorf("conflicts: %s", text)
	}
	if treeHash(t, os.Getenv("XDG_STATE_HOME"), home) != before {
		t.Error("a conflict changed something")
	}

	// What the remote lacks is pending, and nothing is left behind. The dry
	// run cannot see a missing commit without a clone.
	missing := repoSection(entry("nobranch", "https://example.invalid/gamma.git", `"branch":"nope"`),
		entry("nocommit", "https://example.invalid/gamma.git", `"commit":"`+strings.Repeat("0", 40)+`"`))
	got, text = botRun(t, 0, missing, "repo", "apply", "--dry-run")
	if mustJSON(got["changes"]) != `[{"action":"clone","path":"~/sandbox/nocommit"}]` || !strings.Contains(text, "repo:unresolved:~/sandbox/nobranch") {
		t.Errorf("dry run of what the remote lacks: %s", text)
	}
	got, text = botRun(t, 0, missing, "repo", "apply")
	if got["status"] != "pending" || !strings.Contains(text, "repo:unresolved:~/sandbox/nobranch") ||
		!strings.Contains(text, "repo:unresolved:~/sandbox/nocommit") || len(got["changes"].([]any)) != 0 {
		t.Errorf("what the remote lacks: %s", text)
	}
	if entries, _ := os.ReadDir(home + "/sandbox"); len(entries) != 2 {
		t.Errorf("left behind: %v", entries)
	}

	// ssh in batch mode: an unknown host key and a refused login are pending.
	fake := t.TempDir()
	writeFile(t, fake+"/ssh", `case "$*" in *BatchMode=yes*) ;; *) echo "no batch mode" >&2; exit 1;; esac
case "$*" in *newhost*) echo "Host key verification failed." >&2;; *) echo "git@locked: Permission denied (publickey)." >&2;; esac
exit 255
`)
	os.Chmod(fake+"/ssh", 0755)
	t.Setenv("PATH", fake+":"+os.Getenv("PATH"))
	got, text = botRun(t, 0, repoSection(entry("hk", "git@newhost:me/a.git", `"branch":"main"`), entry("login", "git@locked:me/b.git", `"branch":"main"`)),
		"repo", "apply")
	if got["status"] != "pending" || !strings.Contains(text, `"id":"repo:host-key:~/sandbox/hk","need":"accept the host key for newhost"`) ||
		!strings.Contains(text, `"id":"repo:login:~/sandbox/login","need":"log in to locked"`) {
		t.Errorf("ssh: %s", text)
	}

	// A bad entry fails before anything runs.
	for _, bad := range []string{entry("../out", "https://example.invalid/gamma.git", `"branch":"main"`),
		entry("x", "https://u:SECRET@example.invalid/gamma.git", `"branch":"main"`),
		entry("y", "https://example.invalid/gamma.git", `"branch":"main","commit":"`+commit+`"`),
		`{"root":"relative","path":"z","origin":"https://example.invalid/gamma.git","branch":"main"}`,
		entry("c", "https://example.invalid/gamma.git", `"commit":"--upload-pack=touch /tmp/x"`),
		entry("b", "https://example.invalid/gamma.git", `"branch":"-x"`)} {
		if got, text := botRun(t, 1, repoSection(bad), "repo", "apply"); got["error"].(map[string]any)["code"] != "invalid_arguments" ||
			strings.Contains(text, "SECRET") {
			t.Errorf("bad entry %s: %s", bad, text)
		}
	}
}

func TestRepoWalk(t *testing.T) {
	useTempHome(t)
	manifest := t.TempDir() + "/nutshell.json"
	writeManifest(t, manifest, `{"tool":"repo","section":{"repos":[],"not_scanned":"no folder was scanned"}}`)
	byTool, _ := plan(t, manifest)
	if p := byTool["repo"]; p.State != "pending" || !strings.Contains(fmt.Sprint(p.Pending), "repo:not-scanned") {
		t.Errorf("not scanned: %+v", p)
	}
	if got := callJSON(t, 0, "done", "repo:not-scanned", "--manifest", manifest); got["status"] != "changed" {
		t.Errorf("done: %v", got)
	}
	if byTool, _ := plan(t, manifest); byTool["repo"].State != "done" {
		t.Errorf("after done: %+v", byTool["repo"])
	}
	t.Setenv("PATH", t.TempDir())
	writeManifest(t, manifest, `{"tool":"repo","section":`+repoSection(
		`{"root":"~/sandbox","path":"a","origin":"https://example.invalid/a.git","branch":"main"}`)+`}`)
	if byTool, _ := plan(t, manifest); fmt.Sprint(byTool["repo"].BlockedBy) != "[need]" {
		t.Errorf("without git: %+v", byTool["repo"])
	}
}

func TestRepoExportScan(t *testing.T) {
	useTempHome(t)
	home := os.Getenv("HOME")
	repoFixture(t)
	repoGit(t, home, "clone", "-q", "https://example.invalid/alpha.git", home+"/code/alpha")
	if got, _ := botRun(t, 1, "", "repo", "export", "--scan", "~/nowhere"); got["error"].(map[string]any)["code"] != "invalid_arguments" {
		t.Errorf("missing scan folder: %v", got)
	}
	section := func(got map[string]any) map[string]any {
		for _, s := range got["sections"].([]any) {
			if s := s.(map[string]any); s["tool"] == "repo" {
				return s["section"].(map[string]any)
			}
		}
		t.Fatalf("no repo section: %v", got)
		return nil
	}
	walkPath(t, "claude", "codex") // the whole export asks the agents' CLIs: fakes
	fakeHome(t)
	got, _ := botRun(t, 0, "", "export", "--scan", "~/code")
	if repos := section(got)["repos"].([]any); len(repos) != 1 || repos[0].(map[string]any)["path"] != "alpha" {
		t.Errorf("export --scan: %v", section(got))
	}
	got, _ = botRun(t, 0, "", "export")
	if s := section(got); len(s["repos"].([]any)) != 0 || !strings.Contains(s["not_scanned"].(string), "--scan <dir>") {
		t.Errorf("export without --scan: %v", s)
	}
}
