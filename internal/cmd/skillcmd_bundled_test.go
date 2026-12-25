// Layer 2 (tools) installs the skills shipped inside nutshell with skill
// bundled, in a temporary HOME: the bundled SKILL.md files (the repository's
// skills/, which the root main_test.go proves the binary embeds) carry name
// and description front matter that YAML reads (no unquoted value holding
// ": "); each skill is written to the data folder and linked for every agent;
// a folder or link of the user's own
// with the same name stays and is reported; a second run is unchanged; new
// content after a version change is written again; a link to an older data
// folder moves to the current one; nothing is written inside a registered
// source. Run go test -run '^TestBundled$'.
package cmd

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
)

func TestBundled(t *testing.T) {
	// Each bundled skill has name and description front matter.
	var names []string
	entries, err := fs.ReadDir(bundledSkills, "skills")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		names = append(names, e.Name())
		embedded, err := fs.ReadFile(bundledSkills, "skills/"+e.Name()+"/SKILL.md")
		if err != nil {
			t.Fatal(err)
		}
		front, err := frontMatter(string(embedded))
		if err != nil || front["name"] != e.Name() || front["description"] == "" {
			t.Errorf("%s: no valid name and description front matter (%v)", e.Name(), err)
		}
	}
	if !reflect.DeepEqual(names, []string{"nutshell", "nutshell-make-tool"}) {
		t.Errorf("bundled skills: %v", names)
	}
	// The front matter check rejects what YAML rejects: an unquoted value
	// holding ": " is an easy mistake in a description.
	for _, bad := range []string{
		"---\nname: x\ndescription: built for agents: every command\n---\n",
		"---\nname: x\ndescription: one # two\n---\n",
		"---\nname: x\ndescription: \"open\n---\n",
		"---\nname: x\ndescription: \"a\" b\n---\n",
		"---\nname: x\ndescription: - x\n---\n",
		"---\nname: x\n  description: x\n---\n",
		"---\nname: x\n",
	} {
		if _, err := frontMatter(bad); err == nil {
			t.Errorf("front matter accepted: %q", bad)
		}
	}
	if front, err := frontMatter("---\nname: x\ndescription: \"built for agents: every\"\n---\nbody\n"); err != nil ||
		front["description"] != "built for agents: every" {
		t.Errorf("quoted front matter: %v %v", front, err)
	}

	useTempHome(t)
	home := os.Getenv("HOME")
	data := os.Getenv("XDG_DATA_HOME") + "/nutshell/skills"
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	folders := []string{".claude/skills", ".agents/skills", ".gemini/config/skills"}
	points := func(dir string) int {
		n := 0
		for _, name := range names {
			for _, f := range folders {
				if link, _ := os.Readlink(home + "/" + f + "/" + name); link == dir+"/"+name {
					n++
				}
			}
		}
		return n
	}
	// The user's own nutshell skill folder for Claude and a link of their own
	// for AGY.
	write(home+"/.claude/skills/nutshell/SKILL.md", "mine\n")
	mine := t.TempDir()
	if err := os.MkdirAll(home+"/.gemini/config/skills", 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(mine, home+"/.gemini/config/skills/nutshell-make-tool"); err != nil {
		t.Fatal(err)
	}
	wantKept := []any{
		map[string]any{"skill": "nutshell", "dest": "~/.claude/skills/nutshell", "reason": "a folder is in place and is not nutshell's; left alone"},
		map[string]any{"skill": "nutshell-make-tool", "dest": "~/.gemini/config/skills/nutshell-make-tool",
			"reason": "a link to " + mine + " is in place and is not nutshell's; left alone"},
	}

	// A dry run writes nothing; a real run writes both skills and makes the
	// four links that are free, keeping the user's two; a second run is
	// unchanged.
	if got := callJSON(t, 0, "skill", "bundled", "--dry-run"); got["status"] != "changed" || len(got["changes"].([]any)) != 6 {
		t.Errorf("dry run: %v", got)
	}
	if _, err := os.Lstat(data); err == nil {
		t.Error("dry run wrote the data folder")
	}
	if _, err := os.Lstat(os.Getenv("XDG_STATE_HOME") + "/nutshell/managed.json"); err == nil {
		t.Error("dry run recorded links")
	}
	got := callJSON(t, 0, "skill", "bundled")
	if got["status"] != "changed" || len(got["changes"].([]any)) != 6 || !reflect.DeepEqual(got["kept"], wantKept) || points(data) != 4 {
		t.Errorf("first run: %v", got)
	}
	for _, name := range names {
		embedded, _ := fs.ReadFile(bundledSkills, "skills/"+name+"/SKILL.md")
		if written, err := os.ReadFile(data + "/" + name + "/SKILL.md"); err != nil || string(written) != string(embedded) {
			t.Errorf("%s written as %q, %v", name, written, err)
		}
	}
	if data, err := os.ReadFile(home + "/.claude/skills/nutshell/SKILL.md"); err != nil || string(data) != "mine\n" {
		t.Errorf("the user's folder changed: %q, %v", data, err)
	}
	if link, _ := os.Readlink(home + "/.gemini/config/skills/nutshell-make-tool"); link != mine {
		t.Errorf("the user's link changed: %q", link)
	}
	unchanged := map[string]any{"status": "unchanged", "changes": []any{}, "kept": wantKept, "failures": []any{}}
	if got := callJSON(t, 0, "skill", "bundled"); !reflect.DeepEqual(got, unchanged) {
		t.Errorf("second run: %v", got)
	}
	// The bundled links are neither skill's nor link's to list or export.
	for _, args := range [][]string{{"skill", "list"}, {"skill", "export"}, {"link", "list"}, {"link", "export"}} {
		if got := callJSON(t, 0, args...); len(got[args[0]+"s"].([]any)) != 0 {
			t.Errorf("%q: %v", args, got)
		}
	}

	// After a version change with new content for one skill, that skill is
	// written again and the links stay.
	saved := bundledSkills
	bundledSkills = fstest.MapFS{
		"skills/nutshell/SKILL.md":           {Data: []byte("---\nname: nutshell\ndescription: new\n---\n")},
		"skills/nutshell-make-tool/SKILL.md": {Data: must(fs.ReadFile(saved, "skills/nutshell-make-tool/SKILL.md"))},
	}
	got = callJSON(t, 0, "skill", "bundled")
	bundledSkills = saved
	want := []any{map[string]any{"skill": "nutshell", "dest": data + "/nutshell", "action": "write"}}
	if written, _ := os.ReadFile(data + "/nutshell/SKILL.md"); !reflect.DeepEqual(got["changes"], want) || !strings.Contains(string(written), "new") {
		t.Errorf("new version: %v", got)
	}

	// With the data folder moved, nutshell's links move to the new one,
	// the old link kept in backups; the user's stay.
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	moved := os.Getenv("XDG_DATA_HOME") + "/nutshell/skills"
	got = callJSON(t, 0, "skill", "bundled")
	relinked := 0
	for _, c := range got["changes"].([]any) {
		if c := c.(map[string]any); c["action"] == "relink" && c["target"] == moved+"/"+c["skill"].(string) && c["backup"] != nil {
			relinked++
		}
	}
	if relinked != 4 || points(moved) != 4 || !reflect.DeepEqual(got["kept"], wantKept) {
		t.Errorf("moved data folder: %v", got)
	}

	// A link of nutshell's that the user pointed elsewhere, and a skill of the
	// user's own of that name added with skill from a source named nutshell,
	// are theirs and stay, and skill lists that source's links.
	other := t.TempDir()
	os.Remove(home + "/.agents/skills/nutshell")
	if err := os.Symlink(other, home+"/.agents/skills/nutshell"); err != nil {
		t.Fatal(err)
	}
	src := t.TempDir()
	write(src+"/skills/nutshell-make-tool/SKILL.md", "---\nname: nutshell-make-tool\ndescription: mine\n---\n")
	callJSON(t, 0, "register", "nutshell", "--kind", "content", "--path", src)
	callJSON(t, 0, "skill", "add", "--source", "nutshell", "--path", "skills/nutshell-make-tool", "--replace")
	got = callJSON(t, 0, "skill", "bundled")
	if kept := got["kept"].([]any); got["status"] != "unchanged" || len(kept) != 5 {
		t.Errorf("the user's links: %v", got)
	}
	if link, _ := os.Readlink(home + "/.agents/skills/nutshell"); link != other {
		t.Errorf("the re-pointed link changed: %q", link)
	}
	if got := callJSON(t, 0, "skill", "list"); len(got["skills"].([]any)) != 3 {
		t.Errorf("list of the source named nutshell: %v", got)
	}
	callJSON(t, 0, "unregister", "nutshell")

	// The log has the real runs only, with values hidden.
	if got := callJSON(t, 0, "log"); !strings.Contains(strings.Join(logLines(got, "skill"), ","), "bundled,bundled,bundled,bundled,add --source … --path … --replace,bundled") ||
		strings.Contains(strings.Join(logLines(got, "skill"), ","), "--dry-run") {
		t.Errorf("log: %v", got)
	}

	// With an agent's skill folder a link into a registered source, nothing
	// is written there; a checkout of the user's own where a skill would go
	// is kept, not moved.
	t.Setenv("HOME", t.TempDir())
	home = os.Getenv("HOME")
	src = t.TempDir()
	write(src+"/skills/keep.md", "tracked\n")
	write(home+"/.gemini/config/skills/nutshell/SKILL.md", "checkout\n")
	callJSON(t, 0, "register", "setup", "--kind", "content", "--path", src)
	callJSON(t, 0, "register", "mycheckout", "--kind", "content", "--path", home+"/.gemini/config/skills/nutshell")
	if err := os.MkdirAll(home+"/.agents", 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(src+"/skills", home+"/.agents/skills"); err != nil {
		t.Fatal(err)
	}
	got = callJSON(t, 1, "skill", "bundled")
	if failures := got["failures"].([]any); got["status"] != "failed" || len(failures) != 2 || len(got["kept"].([]any)) != 1 {
		t.Errorf("source in the way: %v", got)
	}
	if entries, _ := os.ReadDir(src + "/skills"); len(entries) != 1 {
		t.Errorf("wrote inside the source: %v", entries)
	}
	if data, _ := os.ReadFile(home + "/.gemini/config/skills/nutshell/SKILL.md"); string(data) != "checkout\n" {
		t.Errorf("the checkout changed: %q", data)
	}

	for _, args := range [][]string{{"bundled", "x"}, {"bundled", "--replace"}, {"bundled", "--force"}} {
		if got := callJSON(t, 1, append([]string{"skill"}, args...)...); got["error"].(map[string]any)["code"] != "invalid_arguments" {
			t.Errorf("%q: %v", args, got)
		}
	}

	// A copy in the data folder that the user replaced with a link is theirs:
	// it is not written through, and the source file behind it stays.
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	data = os.Getenv("XDG_DATA_HOME") + "/nutshell/skills"
	write(src+"/mine/SKILL.md", "my nutshell\n")
	if err := os.MkdirAll(data+"/nutshell", 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(src+"/mine/SKILL.md", data+"/nutshell/SKILL.md"); err != nil {
		t.Fatal(err)
	}
	got = callJSON(t, 0, "skill", "bundled")
	wantKept = []any{map[string]any{"skill": "nutshell", "dest": data + "/nutshell", "reason": "a link is in place of nutshell's copy; left alone"}}
	if content, _ := os.ReadFile(src + "/mine/SKILL.md"); !reflect.DeepEqual(got["kept"], wantKept) || string(content) != "my nutshell\n" {
		t.Errorf("linked copy: %v, %q", got, content)
	}
	// Once that link leads nowhere, the skill fails and no agent link is
	// made to it.
	os.Remove(src + "/mine/SKILL.md")
	t.Setenv("HOME", t.TempDir())
	got = callJSON(t, 1, "skill", "bundled")
	if _, err := os.Lstat(os.Getenv("HOME") + "/.claude/skills/nutshell"); got["status"] != "failed" || err == nil {
		t.Errorf("dangling copy: %v", got)
	}
	// A write that fails is a failure, not a change.
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	write(os.Getenv("XDG_DATA_HOME")+"/nutshell", "not a folder\n")
	got = callJSON(t, 1, "skill", "bundled")
	for _, c := range got["changes"].([]any) {
		if c.(map[string]any)["action"] == "write" {
			t.Errorf("failed write reported as a change: %v", got)
		}
	}
}

// frontMatter reads the flat "key: value" lines between the --- fences,
// holding them to YAML's rules: a plain value may not open with an indicator
// character, hold ": " or " #", or end with ":"; a quoted value must be
// exactly one quoted string.
func frontMatter(content string) (map[string]string, error) {
	front, _, ok := strings.Cut(strings.TrimPrefix(content, "---\n"), "\n---\n")
	if !strings.HasPrefix(content, "---\n") || !ok {
		return nil, fmt.Errorf("no front matter fences")
	}
	values := map[string]string{}
	for _, line := range strings.Split(front, "\n") {
		key, value, ok := strings.Cut(line, ": ")
		if !ok || key == "" || strings.ContainsAny(key, " \t:#\"'") {
			return nil, fmt.Errorf("not a key: value line: %q", line)
		}
		switch {
		case strings.HasPrefix(value, "\""):
			unquoted, err := strconv.Unquote(value)
			if err != nil {
				return nil, fmt.Errorf("%s: bad double-quoted value", key)
			}
			value = unquoted
		case strings.HasPrefix(value, "'"):
			inner := strings.TrimSuffix(value[1:], "'")
			if len(value) < 2 || !strings.HasSuffix(value, "'") || strings.Contains(strings.ReplaceAll(inner, "''", ""), "'") {
				return nil, fmt.Errorf("%s: bad single-quoted value", key)
			}
			value = strings.ReplaceAll(inner, "''", "'")
		case value == "" || strings.ContainsRune("-?:,[]{}#&*!|>%@`", rune(value[0])) ||
			strings.Contains(value, ": ") || strings.Contains(value, " #") || strings.HasSuffix(value, ":"):
			return nil, fmt.Errorf("%s: plain value YAML would misread: %q", key, value)
		}
		values[key] = value
	}
	return values, nil
}

// logLines returns the command and argument shape of each log entry of tool.
func logLines(log map[string]any, tool string) []string {
	var lines []string
	entries, _ := log["log"].([]any)
	for _, e := range entries {
		e := e.(map[string]any)
		if e["tool"] != tool {
			continue
		}
		line := e["command"].(string)
		for _, a := range e["args"].([]any) {
			line += " " + a.(string)
		}
		lines = append(lines, line)
	}
	return lines
}
