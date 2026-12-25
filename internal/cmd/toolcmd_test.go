// Layer 3 (the agent's view) writes a new tool the way an agent asks for
// one, in a temporary HOME with a temporary tools source and a PATH of only
// sh and git. TestToolNew: tool new writes nutshell-<name>, executable, whose
// card parses and shows in nutshell tools, and whose command runs; with
// --kind check the template is a check that nutshell check calls once per
// repository and that does not apply outside one; nothing else in the source
// changes; a second run refuses with conflict and leaves the edited file
// byte-identical, as it leaves a link in the way; bad names, built-in names,
// bad kinds and sources that are not registered tools folders are refused
// and write nothing; each run is logged with the name in its arguments
// written as …; another write command still refuses to write into the
// source. Run go test -run '^TestToolNew$'.
package cmd

import (
	"fmt"
	"os"
	"reflect"
	"strings"
	"syscall"
	"testing"
)

func TestToolNew(t *testing.T) {
	useTempHome(t)
	walkPath(t)
	home := os.Getenv("HOME")
	t.Chdir(t.TempDir())
	tools := home + "/src/tools"
	writeFile(t, tools+"/README.md", "# my tools\n")
	callJSON(t, 0, "register", "mine", "--kind", "tools", "--path", tools)
	writeFile(t, home+"/src/setup/notes.md", "notes\n")
	callJSON(t, 0, "register", "setup", "--kind", "content", "--path", home+"/src/setup")
	before := snapshot(t, tools)

	// A tool: its card parses, it shows in nutshell tools and its command
	// runs, also under a umask that would leave it not executable.
	umask := syscall.Umask(0177)
	got := callJSON(t, 0, "tool", "new", "hello", "--source", "mine")
	syscall.Umask(umask)
	card, _ := got["tools"].([]any)
	if got["status"] != "changed" || len(card) != 1 ||
		!reflect.DeepEqual(got["changes"], []any{map[string]any{"tool": "hello", "path": tools + "/nutshell-hello", "action": "create"}}) {
		t.Fatalf("tool new: %v", got)
	}
	if c := card[0].(map[string]any); c["name"] != "hello" || c["level"] != float64(1) || c["kind"] != "tool" || c["error"] != nil ||
		c["summary"] != "Say in one line what hello does" {
		t.Errorf("card: %v", c)
	}
	if info, err := os.Stat(tools + "/nutshell-hello"); err != nil || info.Mode().Perm()&0100 == 0 {
		t.Errorf("not executable: %v %v", info, err)
	}
	listed := false
	for _, c := range callJSON(t, 0, "tools")["tools"].([]any) {
		c := c.(map[string]any)
		listed = listed || c["name"] == "hello" && c["error"] == nil
	}
	if !listed {
		t.Error("nutshell tools does not list hello")
	}
	if got := callJSON(t, 0, "hello", "show"); !reflect.DeepEqual(got, map[string]any{"name": "hello"}) {
		t.Errorf("hello show: %v", got)
	}

	// A check: nutshell check calls it once per repository; outside one it
	// does not apply.
	got = callJSON(t, 0, "tool", "new", "clean", "--kind", "check", "--source", "mine")
	if c := got["tools"].([]any)[0].(map[string]any); c["kind"] != "check" || c["error"] != nil ||
		!reflect.DeepEqual(c["commands"], []any{map[string]any{"args": []any{"--repo"}, "effect": "read", "idempotent": true}}) {
		t.Errorf("check card: %v", c)
	}
	repo := t.TempDir()
	gitRun(t, "init", "-q", repo)
	outside := t.TempDir()
	standardFiles(t)
	c := checkCall(t, "check", "--repo", repo, "--repo", outside)
	if !passed(t, c) || fmt.Sprint(byCheck(c)["clean"]) != fmt.Sprintf("[{clean [--repo %s] true true []} {clean [--repo %s] true false []}]", repo, outside) {
		t.Errorf("check with the new check: %s", c.raw)
	}

	// Only the two new files were added to the source.
	after := snapshot(t, tools)
	delete(after, tools+"/nutshell-hello")
	delete(after, tools+"/nutshell-clean")
	if !reflect.DeepEqual(after, before) {
		t.Errorf("the source changed beyond the new files:\n%v\n%v", before, after)
	}

	// A second run refuses and leaves the edited file as it is, as it leaves
	// a link in the way.
	edited := readFile(tools+"/nutshell-hello") + "# edited\n"
	writeFile(t, tools+"/nutshell-hello", edited)
	os.Chmod(tools+"/nutshell-hello", 0755)
	os.Symlink(home+"/nowhere", tools+"/nutshell-dangling")
	before = snapshot(t, tools)
	for _, args := range [][]string{{"tool", "new", "hello", "--source", "mine"}, {"tool", "new", "hello", "--kind", "check", "--source", "mine"},
		{"tool", "new", "dangling", "--source", "mine"}} {
		if got := callJSON(t, 1, args...); got["error"].(map[string]any)["code"] != "conflict" ||
			!strings.Contains(got["error"].(map[string]any)["message"].(string), "already exists") {
			t.Errorf("%q: %v", args, got)
		}
	}
	if readFile(tools+"/nutshell-hello") != edited || !reflect.DeepEqual(snapshot(t, tools), before) {
		t.Error("a refused tool new changed the source")
	}

	// Bad names, built-in names, bad kinds and bad sources write nothing.
	gone := home + "/src/gone"
	os.MkdirAll(gone, 0755)
	callJSON(t, 0, "register", "gone", "--kind", "tools", "--path", gone)
	os.Remove(gone)
	for _, args := range [][]string{
		{"tool", "new", "Hello", "--source", "mine"}, {"tool", "new", "1x", "--source", "mine"}, {"tool", "new", "a/b", "--source", "mine"},
		{"tool", "new", "", "--source", "mine"}, {"tool", "new", "a_b", "--source", "mine"}, {"tool", "new", "-x", "--source", "mine"},
		{"tool", "new", "plan", "--source", "mine"}, {"tool", "new", "rules", "--source", "mine"}, {"tool", "new", "help", "--source", "mine"},
		{"tool", "new", "tool", "--source", "mine"}, {"tool", "new", "rules-agree", "--source", "mine"},
		{"tool", "new", "x", "--kind", "plugin", "--source", "mine"}, {"tool", "new", "x"}, {"tool", "new", "x", "--source", "nobody"},
		{"tool", "new", "x", "--source", "setup"}, {"tool", "new", "x", "--source", "gone"}, {"tool", "new", "x", "y", "--source", "mine"}, {"tool", "new", "x", "--source", "mine", "y"},
		{"tool"}, {"tool", "old", "x", "--source", "mine"},
	} {
		if got := callJSON(t, 1, args...); got["error"].(map[string]any)["code"] != "invalid_arguments" {
			t.Errorf("%q: %v", args, got)
		}
	}
	if !reflect.DeepEqual(snapshot(t, tools), before) || readFile(home+"/src/setup/notes.md") != "notes\n" {
		t.Error("a refused tool new wrote something")
	}
	if _, err := os.Stat(gone); !os.IsNotExist(err) {
		t.Error("tool new created a missing source folder")
	}

	// Every run is logged, also a refused one, with the name written as …
	// in the arguments; the changes name the file, as the tool reports them.
	if log := readFile(os.Getenv("XDG_STATE_HOME") + "/nutshell/log.jsonl"); strings.Contains(log, `"args":["hello"`) ||
		!strings.Contains(log, `"tool":"tool","command":"new","args":["…","--source","…"]`) ||
		!strings.Contains(log, `"tool":"tool","command":"new","args":["…","--kind","…","--source","…"]`) ||
		strings.Count(log, `"tool":"tool","command":"new"`) != 23 {
		t.Errorf("log: %s", log)
	}

	// Another write command still refuses to write into the source.
	got = callJSON(t, 1, "link", "add", "~/src/tools/notes", "--source", "setup", "--path", "notes.md")
	if got["status"] != "failed" || !strings.Contains(fmt.Sprint(got["failures"]), "lies inside source mine") {
		t.Errorf("link add into the source: %v", got)
	}
	if _, err := os.Lstat(tools + "/notes"); !os.IsNotExist(err) {
		t.Error("link add wrote into the source")
	}
}
