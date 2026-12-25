// Layer 2 (tools) lists the user's repositories with repo export, in a
// temporary HOME whose origins https://example.invalid/<name>.git are local
// bare repositories reached through url.<base>.insteadOf. TestRepoExport:
// every repository under the scan folders is listed once with its root,
// its path under the root (a root inside HOME as ~/..., however given),
// its origin as written in its config and its checkout (a branch, or a
// detached commit with its tag); a hidden repository is listed; a link to
// a repository, a repository without origin, one with a local-path origin,
// one with credentials in its URL (never printed), an unreadable folder
// and a linked worktree are skipped with their reasons (a worktree whose
// repository is not listed with its own work); a repository whose .git
// file names its own git folder is listed; a registered
// content source is left to register, and one with unpushed work is listed
// in sources_unpushed even outside every scan folder; each kind of
// unpushed work is a fact, judged against the remotes' current heads (a
// deleted remote branch still cached locally does not count, a second
// remote does, a failing remote makes the state unknown), dirty linked
// worktrees anywhere included, a branch named like a folder too; a clean
// repository has none, also with a touched file; nothing is written,
// .git/index included. A relative scan folder is recorded as ~/... and a
// missing one fails. Run go test -run '^TestRepoExport$'.
package cmd

import (
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"
)

// repoGit runs git in dir with the test's identity and fails the test on
// error; it returns what git printed.
func repoGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)
	out, err := runGit(cmd...)
	if err != nil {
		t.Fatalf("git %q: %v %s", args, err, out)
	}
	return strings.TrimSpace(out)
}

func runGit(args ...string) (string, error) {
	out, err := exec.Command("git", args...).CombinedOutput()
	return string(out), err
}

// repoFixture makes bare repositories alpha, beta, gamma, delta, eps and zeta in
// a fixtures folder, points https://example.invalid/ at it, and returns it.
func repoFixture(t *testing.T) string {
	t.Helper()
	fixtures := t.TempDir()
	writeFile(t, os.Getenv("GIT_CONFIG_GLOBAL"), "[init]\n\tdefaultBranch = main\n[url \"file://"+fixtures+"/\"]\n\tinsteadOf = https://example.invalid/\n")
	for _, name := range []string{"alpha", "beta", "gamma", "delta", "eps", "zeta"} {
		bareRepo(t, fixtures, name, map[string]string{"README": name + "\n"})
	}
	return fixtures
}

func TestRepoExport(t *testing.T) {
	useTempHome(t)
	home := os.Getenv("HOME")
	fixtures := repoFixture(t)
	clone := func(name, dest string) string {
		t.Helper()
		repoGit(t, home, "clone", "-q", "https://example.invalid/"+name+".git", dest)
		return dest
	}

	// alpha on main, with every kind of unpushed work.
	alpha := clone("alpha", home+"/sandbox/alpha")
	repoGit(t, alpha, "checkout", "-q", "-b", "wip", "--track", "origin/main")
	writeFile(t, alpha+"/wip.txt", "wip\n")
	repoGit(t, alpha, "add", "wip.txt")
	repoGit(t, alpha, "commit", "-q", "-m", "wip")
	repoGit(t, alpha, "checkout", "-q", "-b", "solo")
	repoGit(t, alpha, "checkout", "-q", "-b", "old")
	repoGit(t, alpha, "push", "-q", "origin", "old")
	repoGit(t, alpha, "branch", "-q", "--set-upstream-to", "origin/old")
	repoGit(t, alpha, "push", "-q", "origin", "--delete", "old") // origin/old stays cached
	repoGit(t, alpha, "checkout", "-q", "main")
	writeFile(t, alpha+"/README", "stashed\n")
	repoGit(t, alpha, "stash", "-q")
	repoGit(t, alpha, "branch", "docs", "wip")
	repoGit(t, alpha, "tag", "solo", "main") // a tag named like a branch
	writeFile(t, alpha+"/docs", "untracked, and named like a branch\n")
	// beta detached at a tag that is on the remote, nested deeper: clean.
	beta := clone("beta", home+"/work/deep/beta")
	repoGit(t, beta, "tag", "v1")
	repoGit(t, beta, "push", "-q", "origin", "v1")
	repoGit(t, beta, "checkout", "-q", "--detach", "v1")
	commitBeta := repoGit(t, beta, "rev-parse", "HEAD")
	future := time.Now().Add(time.Hour)
	os.Chtimes(beta+"/README", future, future) // touched, not changed
	// two: a branch pushed only to a second remote counts as pushed.
	two := clone("beta", home+"/work/two")
	repoGit(t, two, "checkout", "-q", "-b", "side")
	writeFile(t, two+"/side.txt", "side\n")
	repoGit(t, two, "add", "side.txt")
	repoGit(t, two, "commit", "-q", "-m", "side")
	repoGit(t, two, "remote", "add", "backup", "https://example.invalid/zeta.git")
	repoGit(t, two, "fetch", "-q", "backup")
	repoGit(t, two, "push", "-q", "-u", "backup", "side")
	// sep: its .git file names its own git folder; its worktree is listed
	// with it.
	os.MkdirAll(home+"/gitdirs", 0755)
	repoGit(t, home, "clone", "-q", "--separate-git-dir", home+"/gitdirs/sep.git", "https://example.invalid/gamma.git", home+"/work/sep")
	repoGit(t, home+"/work/sep", "worktree", "add", "-q", "--detach", home+"/sandbox/sep-wt")
	// lost: a remote that fails makes the remote state unknown.
	lost := clone("gamma", home+"/work/lost")
	repoGit(t, lost, "remote", "add", "gone", "https://example.invalid/missing.git")
	// eps detached at a commit no remote branch has.
	eps := clone("eps", home+"/work/eps")
	repoGit(t, eps, "checkout", "-q", "--detach")
	writeFile(t, eps+"/x", "x\n")
	repoGit(t, eps, "add", "x")
	repoGit(t, eps, "commit", "-q", "-m", "local")
	commitEps := repoGit(t, eps, "rev-parse", "HEAD")
	// A hidden repository is listed; hidden folders that are not are not entered.
	clone("gamma", home+"/sandbox/.dots")
	clone("gamma", home+"/sandbox/.cache/inner")
	// Skipped: a link to a repository, no origin, a local-path origin,
	// credentials in the URL, an unreadable folder, a linked worktree.
	os.Symlink(beta, home+"/sandbox/linked")
	repoGit(t, home, "init", "-q", home+"/sandbox/local")
	repoGit(t, home, "clone", "-q", fixtures+"/alpha.git", home+"/sandbox/pathorigin")
	repoGit(t, home, "init", "-q", home+"/sandbox/creds")
	repoGit(t, home+"/sandbox/creds", "remote", "add", "origin", "https://me:SECRET-TOKEN@example.invalid/alpha.git")
	os.MkdirAll(home+"/sandbox/locked/inside", 0755)
	os.Chmod(home+"/sandbox/locked", 0)
	t.Cleanup(func() { os.Chmod(home+"/sandbox/locked", 0755) })
	repoGit(t, alpha, "worktree", "add", "-q", "-b", "task", home+"/sandbox/alpha-task")
	writeFile(t, home+"/sandbox/alpha-task/README", "edited\n")
	repoGit(t, alpha, "worktree", "add", "-q", "-b", "out", home+"/elsewhere/alpha-out")
	writeFile(t, home+"/elsewhere/alpha-out/new.txt", "new\n")
	repoGit(t, alpha, "worktree", "add", "-q", "--detach", home+"/elsewhere/alpha-det")
	writeFile(t, home+"/elsewhere/alpha-det/det.txt", "det\n")
	repoGit(t, home+"/elsewhere/alpha-det", "add", "det.txt")
	repoGit(t, home+"/elsewhere/alpha-det", "commit", "-q", "-m", "det")
	repoGit(t, home, "clone", "-q", "--bare", "https://example.invalid/gamma.git", home+"/unscanned/bare.git")
	repoGit(t, home+"/unscanned/bare.git", "worktree", "add", "-q", home+"/sandbox/bare-wt")
	os.Symlink(eps, home+"/work/deep/eps-link") // under two scan folders, skipped once
	omega := clone("gamma", home+"/unscanned/omega")
	repoGit(t, omega, "worktree", "add", "-q", "-b", "wt", home+"/sandbox/omega-wt")
	writeFile(t, home+"/sandbox/omega-wt/README", "edited\n")
	// Registered content sources: one under a scan folder, one dirty outside.
	clone("delta", home+"/sandbox/setup")
	callJSON(t, 0, "register", "setup", "--kind", "content", "--path", home+"/sandbox/setup")
	rules := clone("delta", home+"/src/rules")
	writeFile(t, rules+"/README", "my edit\n")
	callJSON(t, 0, "register", "rules", "--kind", "content", "--path", rules)

	before := treeHash(t, os.Getenv("XDG_STATE_HOME"), home)
	got, text := botRun(t, 0, "", "repo", "export", "--scan", "~/sandbox", "--scan", home+"/work", "--scan", "~/work/deep")
	if treeHash(t, os.Getenv("XDG_STATE_HOME"), home) != before {
		t.Error("export wrote")
	}
	want := []any{
		map[string]any{"root": "~/sandbox", "path": ".dots", "origin": "https://example.invalid/gamma.git", "branch": "main"},
		map[string]any{"root": "~/sandbox", "path": "alpha", "origin": "https://example.invalid/alpha.git", "branch": "main",
			"unpushed": []any{"uncommitted changes", "1 stash", "branch docs has no upstream", "branch docs has 1 commit on no remote branch",
				"branch old has 1 commit on no remote branch", "branch out has no upstream",
				"branch solo has no upstream", "branch solo has 1 commit on no remote branch", "branch task has no upstream",
				"branch wip has 1 commit on no remote branch", "worktree ~/elsewhere/alpha-det: the checked-out commit is on no remote branch",
				"worktree ~/elsewhere/alpha-out has uncommitted changes", "worktree ~/sandbox/alpha-task has uncommitted changes"}},
		map[string]any{"root": "~/work", "path": "deep/beta", "origin": "https://example.invalid/beta.git", "commit": commitBeta, "tag": "v1"},
		map[string]any{"root": "~/work", "path": "eps", "origin": "https://example.invalid/eps.git", "commit": commitEps,
			"unpushed": []any{"the checked-out commit is on no remote branch"}},
		map[string]any{"root": "~/work", "path": "lost", "origin": "https://example.invalid/gamma.git", "branch": "main",
			"unpushed": []any{"remote state unknown"}},
		map[string]any{"root": "~/work", "path": "sep", "origin": "https://example.invalid/gamma.git", "branch": "main"},
		map[string]any{"root": "~/work", "path": "two", "origin": "https://example.invalid/beta.git", "branch": "side"},
	}
	// The reason after "remote state unknown: gone: " is git's own words.
	for _, r := range got["repos"].([]any) {
		if r := r.(map[string]any); r["path"] == "lost" {
			if facts, _ := r["unpushed"].([]any); len(facts) == 1 && strings.HasPrefix(facts[0].(string), "remote state unknown: gone: ") {
				r["unpushed"] = []any{"remote state unknown"}
			}
		}
	}
	if !reflect.DeepEqual(got["repos"], want) {
		t.Errorf("repos:\n got %v\nwant %v", got["repos"], want)
	}
	skipped := map[string]string{}
	raw := got["skipped"].([]any)
	for _, s := range raw {
		s := s.(map[string]any)
		skipped[s["path"].(string)] = s["reason"].(string) + " " + mustJSON(s["unpushed"])
	}
	for path, says := range map[string]string{
		"~/sandbox/linked":     "a link to " + beta,
		"~/sandbox/local":      "a local-only repository",
		"~/sandbox/pathorigin": "a local-only repository",
		"~/sandbox/creds":      "credentials",
		"~/sandbox/locked":     "permission denied",
		"~/sandbox/alpha-task": "a linked worktree of " + alpha + "; its work is listed with that repository",
		"~/sandbox/omega-wt": "a linked worktree of " + omega + `, which is not listed; scan its folder to carry it ` +
			`["uncommitted changes","branch wt has no upstream"]`,
		"~/sandbox/bare-wt":    "a linked worktree of the bare repository " + home + "/unscanned/bare.git, which no scan can list",
		"~/sandbox/sep-wt":     "a linked worktree of " + home + "/work/sep; its work is listed with that repository",
		"~/work/deep/eps-link": "a link to " + eps,
	} {
		if !strings.Contains(skipped[path], says) {
			t.Errorf("skipped %s: %q, want it to say %q", path, skipped[path], says)
		}
	}
	if len(skipped) != 10 || len(raw) != 10 {
		t.Errorf("skipped: %v", skipped)
	}
	if want := []any{map[string]any{"name": "rules", "path": "~/src/rules", "unpushed": []any{"uncommitted changes"}}}; !reflect.DeepEqual(got["sources_unpushed"], want) {
		t.Errorf("sources_unpushed: %v", got["sources_unpushed"])
	}
	if strings.Contains(text, "SECRET-TOKEN") {
		t.Errorf("a credential reached the output: %s", text)
	}
	// A scan folder that is a repository, or a link to one, is listed under
	// the folder that holds it; one inside a repository names that
	// repository unless it is listed.
	os.MkdirAll(alpha+"/sub", 0755)
	os.Symlink(alpha, home+"/proj")
	for _, scans := range [][]string{{"~/sandbox/alpha", "~/sandbox/alpha/sub"}, {"~/proj"}} {
		got, _ = botRun(t, 0, "", append([]string{"repo", "export"}, "--scan", scans[0], "--scan", scans[len(scans)-1])...)
		if repos := got["repos"].([]any); len(repos) != 1 || repos[0].(map[string]any)["root"] != "~/sandbox" ||
			repos[0].(map[string]any)["path"] != "alpha" || strings.Contains(mustJSON(got["skipped"]), "holding") {
			t.Errorf("%v: %v", scans, got)
		}
	}
	got, _ = botRun(t, 0, "", "repo", "export", "--scan", "~/sandbox/alpha/sub")
	if want := `[{"path":"~/sandbox/alpha","reason":"a repository holding the scan folder ~/sandbox/alpha/sub; it is not listed: ` +
		`scan the folder that holds it to carry it"}]`; mustJSON(got["skipped"]) != want || len(got["repos"].([]any)) != 0 {
		t.Errorf("inside a repository: %v", got)
	}
	t.Chdir(home)
	if got, _ := botRun(t, 0, "", "repo", "export", "--scan", "work/deep"); !reflect.DeepEqual(got["repos"], []any{
		map[string]any{"root": "~/work/deep", "path": "beta", "origin": "https://example.invalid/beta.git", "commit": commitBeta, "tag": "v1"}}) {
		t.Errorf("relative scan folder: %v", got["repos"])
	}
	if got, _ := botRun(t, 1, "", "repo", "export", "--scan", "~/nowhere"); got["error"].(map[string]any)["code"] != "invalid_arguments" {
		t.Errorf("missing scan folder: %v", got)
	}
}

// TestRepoExportHome: a HOME that is itself a repository is walked when
// scanned and named as such; a registered source inside it does not take
// its worktrees, whose work is then listed with them; a scan folder that
// is a repository records its root as ~/... when HOME is reached through a
// link. Run go test -run '^TestRepoExportHome$'.
func TestRepoExportHome(t *testing.T) {
	useTempHome(t)
	home := os.Getenv("HOME")
	repoFixture(t)
	repoGit(t, home, "init", "-q")
	repoGit(t, home, "commit", "-q", "--allow-empty", "-m", "dotfiles")
	repoGit(t, home, "clone", "-q", "https://example.invalid/alpha.git", home+"/alpha")
	repoGit(t, home, "worktree", "add", "-q", "-b", "hb", home+"/code/hwt")
	writeFile(t, home+"/code/hwt/new.txt", "new\n")
	os.MkdirAll(home+"/setup", 0755)
	callJSON(t, 0, "register", "setup", "--kind", "content", "--path", home+"/setup")
	got, _ := botRun(t, 0, "", "repo", "export", "--scan", "~")
	if want := `[{"branch":"main","origin":"https://example.invalid/alpha.git","path":"alpha","root":"~/."}]`; mustJSON(got["repos"]) != want {
		t.Errorf("repos: %s", mustJSON(got["repos"]))
	}
	if want := `[{"path":"` + home + `","reason":"HOME is itself a repository, which no scan lists; push it, or carry it yourself"},` +
		`{"path":"~/code/hwt","reason":"a linked worktree of ` + home + `, which is not listed; scan its folder to carry it",` +
		`"unpushed":["uncommitted changes","branch hb has no upstream","branch hb has 1 commit on no remote branch"]}]`; mustJSON(got["skipped"]) != want {
		t.Errorf("skipped: %s", mustJSON(got["skipped"]))
	}

	link := t.TempDir() + "/home"
	os.Symlink(home, link)
	t.Setenv("HOME", link)
	if got, _ := botRun(t, 0, "", "repo", "export", "--scan", "~/alpha"); mustJSON(got["repos"]) !=
		`[{"branch":"main","origin":"https://example.invalid/alpha.git","path":"alpha","root":"~/."}]` {
		t.Errorf("through a linked HOME: %s", mustJSON(got["repos"]))
	}
}
