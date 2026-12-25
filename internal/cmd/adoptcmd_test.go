// Layer 1 (contract) adopts an existing installation: links under the known
// agent folders that point into a git checkout register that checkout and
// are recorded as managed, everything else is listed as skipped, nothing
// outside nutshell's state folder is written, and a second run changes
// nothing; the first run reports what it took over as changes, which reach
// the log, and the second reports none. TestAdopted: on a home set up by
// hand, with its setup checkout at ~/my-setup, plan against the machine's
// own export shows the register done and only the skill section to do, for
// the bundled skills and the AGY skill folder that setup leaves out; exam
// without a manifest names nutshell export; check without a manifest checks
// the rules of the agents whose rule files adopt recorded, and with a
// manifest that has no rules section checks none.
// Run go test -run '^TestAdopt(ed)?$'.
package cmd

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// treeHash hashes names, types, link targets and file contents under roots,
// leaving out the folder skip. A folder it cannot read counts by its name.
func treeHash(t *testing.T, skip string, roots ...string) string {
	t.Helper()
	h := sha256.New()
	for _, root := range roots {
		filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				fmt.Fprintf(h, "%s unreadable\n", path)
				return nil
			}
			if path == skip && d.IsDir() {
				return fs.SkipDir
			}
			if path == skip {
				return nil
			}
			target, _ := os.Readlink(path)
			data, _ := os.ReadFile(path)
			fmt.Fprintf(h, "%s %v %s %x\n", path, d.Type(), target, sha256.Sum256(data))
			return nil
		})
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

func TestAdopt(t *testing.T) {
	useTempHome(t)
	home, state := os.Getenv("HOME"), os.Getenv("XDG_STATE_HOME")
	nutshellState := state + "/nutshell"
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo, leaky := parent+"/my-setup", parent+"/leaky"
	// The Codex plugin folder is a link to a cache kept elsewhere.
	dotfiles, plugin := home+"/.config/dotfiles", parent+"/codex-plugins/cache/superpowers"
	for _, dir := range []string{repo + "/rules", repo + "/review", repo + "/skills/a", repo + "/skills/b",
		parent + "/agent-work", leaky, dotfiles + "/skills/d", plugin + "/skills/brainstorming",
		home + "/.claude/skills/synced", home + "/.claude/locked", home + "/.codex", home + "/plain", state} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{repo + "/rules/global.md", home + "/.claude/skills/synced/SKILL.md"} {
		if err := os.WriteFile(file, []byte("x\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{
		{repo, "init", "-q"}, {repo, "remote", "add", "origin", "https://github.com/o/my-setup.git"},
		{repo, "config", "--add", "remote.origin.url", "https://github.com/o/second.git"},
		{leaky, "init", "-q"}, {leaky, "remote", "add", "origin", "https://u:SECRET@github.com/o/leaky.git"},
		{dotfiles, "init", "-q"}, {plugin, "init", "-q"},
	} {
		if out, err := exec.Command("git", append([]string{"-C"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %q: %v %s", args, err, out)
		}
	}
	// A layout set up by hand, including AGY's link into a plugin cache that
	// is itself a checkout, plus a checkout kept under ~/.config, a link
	// outside any checkout, one with a non-UTF-8 name, one into a checkout
	// whose origin holds a token, and a hand-made link outside the known
	// folders.
	links := map[string]string{
		".agents/skills/a":                    repo + "/skills/a",
		".agents/skills/b":                    repo + "/skills/b",
		".claude/CLAUDE.md":                   repo + "/rules/global.md",
		".claude/skills/a":                    repo + "/skills/a",
		".claude/skills/b":                    repo + "/skills/b",
		".claude/skills/d":                    dotfiles + "/skills/d",
		".codex/AGENTS.md":                    repo + "/rules/global.md",
		".config/my-setup/review":             repo + "/review",
		".gemini/config/GEMINI.md":            repo + "/rules/global.md",
		".claude/skills/odd\xff":              repo + "/skills/a",
		".codex/leaky":                        leaky,
		".config/plain":                       home + "/plain",
		".codex/plugins":                      parent + "/codex-plugins",
		".gemini/config/skills/brainstorming": plugin + "/skills/brainstorming",
		"bin/review":                          repo + "/review",
	}
	for link, target := range links {
		if err := os.MkdirAll(filepath.Dir(home+"/"+link), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, home+"/"+link); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(home+"/.claude/locked", 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(home+"/.claude/locked", 0700) })
	realDotfiles, err := filepath.EvalSymlinks(dotfiles)
	if err != nil {
		t.Fatal(err)
	}
	// Inherited repository variables, as in a git hook, must not change discovery.
	t.Setenv("GIT_DIR", repo+"/.git")
	t.Setenv("GIT_WORK_TREE", repo)

	type link struct{ Path, Target, Source string }
	type workdir struct {
		Path      string
		SiblingOf string `json:"sibling_of"`
	}
	var wantLinks []link
	for _, name := range []string{".agents/skills/a", ".agents/skills/b", ".claude/CLAUDE.md", ".claude/skills/a",
		".claude/skills/b", ".claude/skills/d", ".codex/AGENTS.md", ".config/my-setup/review", ".gemini/config/GEMINI.md"} {
		source := "my-setup"
		if name == ".claude/skills/d" {
			source = "dotfiles"
		}
		wantLinks = append(wantLinks, link{home + "/" + name, links[name], source})
	}
	wantSources := []map[string]string{
		{"name": "dotfiles", "kind": "content", "path": realDotfiles},
		{"name": "my-setup", "kind": "content", "git": "https://github.com/o/my-setup.git", "path": repo},
	}
	wantWorkdir := &workdir{parent + "/agent-work", "my-setup"}
	wantSkipped := [][2]string{
		{".claude/locked", "permission denied"}, {".claude/skills/odd\uFFFD", "not UTF-8"}, {".codex/leaky", "credentials"},
		{".codex/plugins", "not in a git checkout"}, {".config/plain", "not in a git checkout"},
		{".gemini/config/skills/brainstorming", "plugin folder"},
	}
	if _, err := os.ReadDir(home + "/.claude/locked"); err == nil {
		wantSkipped = wantSkipped[1:] // root reads any folder
	}

	outside := treeHash(t, nutshellState, home, parent)
	var first, second bytes.Buffer
	if run([]string{"adopt"}, &first) != 0 {
		t.Fatal(first.String())
	}
	stateHash := treeHash(t, nutshellState+"/log.jsonl", nutshellState)
	before, err := os.Stat(nutshellState + "/managed.json")
	if err != nil {
		t.Fatal(err)
	}
	if run([]string{"adopt"}, &second) != 0 {
		t.Fatal(second.String())
	}
	if treeHash(t, nutshellState, home, parent) != outside {
		t.Error("adopt wrote outside nutshell's state folder")
	}
	after, err := os.Stat(nutshellState + "/managed.json")
	if treeHash(t, nutshellState+"/log.jsonl", nutshellState) != stateHash || err != nil || !os.SameFile(before, after) {
		t.Errorf("second adopt changed the state folder (%v)", err)
	}

	type adopted struct {
		Status  string
		Changes []map[string]string
		Adopt   struct {
			Sources []map[string]string
			Links   []link
			Workdir *workdir
			Skipped []struct{ Path, Reason string }
		}
	}
	var got, again adopted
	if err := json.Unmarshal(first.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(second.Bytes(), &again); err != nil {
		t.Fatal(err)
	}
	if again.Status != "unchanged" || again.Changes == nil || len(again.Changes) != 0 || !reflect.DeepEqual(again.Adopt, got.Adopt) {
		t.Errorf("second run:\n%s\nfirst:\n%s", second.String(), first.String())
	}
	wantChanges := []map[string]string{
		{"action": "register", "source": "dotfiles", "path": realDotfiles},
		{"action": "register", "source": "my-setup", "path": repo},
	}
	for _, l := range wantLinks {
		wantChanges = append(wantChanges, map[string]string{"action": "record", "source": l.Source, "path": l.Path})
	}
	wantChanges = append(wantChanges, map[string]string{"action": "record", "path": parent + "/agent-work"})
	if got.Status != "changed" || !reflect.DeepEqual(got.Changes, wantChanges) {
		t.Errorf("first run: %s %v", got.Status, got.Changes)
	}
	var line struct{ Changes []map[string]string }
	log := strings.Split(strings.TrimSpace(readFile(nutshellState+"/log.jsonl")), "\n")
	if len(log) != 2 || json.Unmarshal([]byte(log[0]), &line) != nil || !reflect.DeepEqual(line.Changes, wantChanges) {
		t.Errorf("log: %q", log)
	}
	if !reflect.DeepEqual(got.Adopt.Sources, wantSources) || !reflect.DeepEqual(got.Adopt.Links, wantLinks) ||
		!reflect.DeepEqual(got.Adopt.Workdir, wantWorkdir) || len(got.Adopt.Skipped) != len(wantSkipped) ||
		strings.Contains(first.String(), "SECRET") {
		t.Fatalf("unexpected inventory: %s", first.String())
	}
	for i, want := range wantSkipped {
		if skip := got.Adopt.Skipped[i]; skip.Path != home+"/"+want[0] || !strings.Contains(skip.Reason, want[1]) {
			t.Errorf("skipped %d: want %q, got %v", i, want, skip)
		}
	}

	var managed struct {
		Links   []link
		Workdir *workdir
	}
	data, err := os.ReadFile(nutshellState + "/managed.json")
	if err != nil || json.Unmarshal(data, &managed) != nil ||
		!reflect.DeepEqual(managed.Links, wantLinks) || !reflect.DeepEqual(managed.Workdir, wantWorkdir) {
		t.Errorf("managed.json: %s (%v)", data, err)
	}
	var register struct{ Sources []map[string]string }
	data, err = os.ReadFile(nutshellState + "/register.json")
	if err != nil || json.Unmarshal(data, &register) != nil || !reflect.DeepEqual(register.Sources, wantSources) {
		t.Errorf("register.json: %s (%v)", data, err)
	}

	if err := os.WriteFile(nutshellState+"/register.json", []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	var broken bytes.Buffer
	if run([]string{"adopt"}, &broken) != 1 || !strings.Contains(broken.String(), "state_error") {
		t.Errorf("a broken register should stop adopt: %s", broken.String())
	}
	missing := parent + "/missing-home"
	t.Setenv("HOME", missing)
	for _, state := range []string{"", missing + "/.local/state", missing} {
		t.Setenv("XDG_STATE_HOME", state)
		if run([]string{"adopt"}, &broken) != 1 {
			t.Errorf("adopt with a missing HOME and state %q should fail", state)
		}
		if _, err := os.Stat(missing); !os.IsNotExist(err) {
			t.Errorf("adopt created the missing HOME: %v", err)
		}
	}
}

func TestAdopted(t *testing.T) {
	useTempHome(t)
	walkPath(t)
	home := os.Getenv("HOME")
	repo := home + "/my-setup"
	writeFile(t, repo+"/rules/global.md", "rules\n")
	writeFile(t, repo+"/skills/a/SKILL.md", "---\nname: a\n---\n")
	gitRun(t, "-C", repo, "init", "-q")
	gitRun(t, "-C", repo, "remote", "add", "origin", "https://github.com/o/my-setup.git")
	for _, dir := range []string{"plans", "handoff", "projects", "reports", "notes", "backups"} {
		if err := os.MkdirAll(home+"/agent-work/"+dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	for link, target := range map[string]string{".claude/CLAUDE.md": "rules/global.md", ".codex/AGENTS.md": "rules/global.md",
		".gemini/config/GEMINI.md": "rules/global.md", ".claude/skills/a": "skills/a", ".agents/skills/a": "skills/a"} {
		if err := os.MkdirAll(filepath.Dir(home+"/"+link), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(repo+"/"+target, home+"/"+link); err != nil {
			t.Fatal(err)
		}
	}
	callJSON(t, 0, "adopt")
	var out bytes.Buffer
	if run([]string{"export", "--scan", t.TempDir()}, &out) != 0 {
		t.Fatal(out.String())
	}
	manifest := t.TempDir() + "/nutshell.json"
	writeFile(t, manifest, out.String())
	byTool, order := plan(t, manifest)
	for _, tool := range order {
		if want := map[bool]string{true: "to-do", false: "done"}[tool == "skill"]; byTool[tool].State != want {
			t.Errorf("%s: want %s, got %+v", tool, want, byTool[tool])
		}
	}
	if got := fmt.Sprint(byTool["skill"].WouldChange); !strings.Contains(got, "nutshell-make-tool") || !strings.Contains(got, "dest:~/.gemini/config/skills/a ") ||
		strings.Contains(got, "dest:~/.claude/skills/a ") || strings.Contains(got, "dest:~/.agents/skills/a ") {
		t.Errorf("skill would change more than the bundled skills and the AGY link: %s", got)
	}

	exam := callJSON(t, 1, "exam")
	if e, _ := exam["error"].(map[string]any); e["code"] != "no_manifest" || !strings.Contains(fmt.Sprint(e["message"]), "run nutshell check") {
		t.Errorf("exam without a manifest: %v", exam)
	}
	// adopt takes over what is there; the bundled skills come from skill
	// bundled, and check says so until it runs.
	c := checkCall(t, "check")
	if skills := byCheck(c)["skills-in-place"]; passed(t, c) || len(skills) != 1 || skills[0].OK ||
		!strings.Contains(fmt.Sprint(skills[0].Findings), "run nutshell skill bundled") || !byCheck(c)["agent-work-in-place"][0].OK {
		t.Errorf("check before skill bundled: %s", c.raw)
	}
	callJSON(t, 0, "skill", "bundled")
	c = checkCall(t, "check")
	rules := byCheck(c)["rules-agree"]
	if !passed(t, c) || len(rules) != 1 || !reflect.DeepEqual(rules[0].Args, []string{"--agents", "claude,codex,agy"}) || !rules[0].Applicable {
		t.Errorf("check without a manifest: %s", c.raw)
	}
	noRules := t.TempDir() + "/no-rules.json"
	writeManifest(t, noRules, `{"tool":"need","section":{"programs":["git"]}}`)
	c = checkCall(t, "check", "--manifest", noRules)
	if rules := byCheck(c)["rules-agree"]; !passed(t, c) || len(rules) != 1 || !reflect.DeepEqual(rules[0].Args, []string{"--agents", ""}) {
		t.Errorf("check with a manifest without rules: %s", c.raw)
	}
}
