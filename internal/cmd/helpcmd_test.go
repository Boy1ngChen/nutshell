// Layer 1 (contract) prints a built-in command's own help: --help or -h
// after a tool or after its command words prints that tool's part of the
// full help as one JSON object and exits 0, runs nothing and writes no log
// line; the full help tells the agent so. TestHelpWays: the help and the
// bundled skill name the ways out an agent needs: export a manifest to check
// an adopted machine (also in the no_manifest error), what a check's
// --agents gets without a manifest, install the bundled skills while the
// skill section is blocked, and what "without changing anything" leaves to
// the agents' own CLIs. Run go test -run '^Test(ToolHelp|HelpWays)$'.
package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestToolHelp(t *testing.T) {
	useTempHome(t)
	full := callJSON(t, 0, "--help")["help"].(string)
	if !strings.Contains(full, "nutshell <command> --help or -h") {
		t.Error("the full help does not tell how to get one command's help")
	}
	stdin = strings.NewReader("not json")
	defer func() { stdin = os.Stdin }()
	for tool, commands := range map[string][][]string{
		"scout":               {{}, {"--manifest", "x"}},
		"need":                {{}, {"ensure", "git"}, {"export"}, {"apply", "--dry-run"}},
		"rules":               {{}, {"link", "--source", "s"}, {"export"}, {"apply"}, {"apply", "--manifest", "x"}},
		"link":                {{}, {"add", "~/x"}, {"list"}, {"export"}, {"apply", "--replace"}},
		"skill":               {{}, {"add"}, {"remove", "x"}, {"list"}, {"export"}, {"apply"}, {"bundled"}},
		"workdir":             {{}, {"init", "~/x"}, {"export"}, {"apply", "--dry-run"}},
		"setting":             {{}, {"get", "codex.model"}, {"set", "codex.model", "x"}, {"export"}, {"apply"}},
		"plugin":              {{}, {"export"}, {"apply"}},
		"orca":                {{}, {"export"}, {"apply", "--dry-run"}},
		"repo":                {{}, {"export"}, {"export", "--scan", "x"}, {"apply"}, {"apply", "--dry-run"}},
		"secret":              {{}, {"export"}, {"apply"}, {"apply", "--dry-run"}},
		"key":                 {{}, {"new"}, {"authorize", "x", "--at", "h", "--dry-run"}},
		"pack":                {{}, {"--manifest", "x", "--out", "y"}},
		"unpack":              {{}, {"x", "--root", "r", "--dry-run"}},
		"rebuild":             {{}, {"scan"}, {"note", "x"}, {"skip", "x"}, {"forget", "x"}, {"show", "x"}, {"export"}, {"apply"}},
		"review":              {{}, {"plan"}, {"diff"}, {"round"}},
		"project":             {{}, {"adopt"}, {"adopt", "x", "--dry-run"}},
		"register":            {{}, {"x", "--kind", "content"}, {"export"}, {"apply", "--root", "r"}},
		"unregister":          {{}, {"x"}},
		"adopt":               {{}},
		"tools":               {{}, {"--dir", "d"}},
		"tool":                {{}, {"new", "x", "--source", "s"}, {"new", "x", "--kind", "check"}},
		"init":                {{}, {"x"}},
		"log":                 {{}},
		"version":             {{}},
		"export":              {{}, {"--scan", "x"}},
		"plan":                {{}, {"--manifest", "x"}},
		"done":                {{}, {"x", "--manifest", "y"}},
		"check":               {{}, {"--repo", "x"}, {"--manifest", "y"}},
		"exam":                {{}, {"--manifest", "y"}},
		"rules-agree":         {{}, {"--agents", "claude"}},
		"no-ai-material":      {{}, {"--repo", "x"}},
		"skills-in-place":     {{}},
		"agent-work-in-place": {{}},
	} {
		for _, words := range commands {
			for _, flag := range []string{"--help", "-h"} {
				args := append(append([]string{tool}, words...), flag)
				var out bytes.Buffer
				exit := run(args, &out)
				var got map[string]any
				if err := json.Unmarshal(out.Bytes(), &got); err != nil || exit != 0 {
					t.Errorf("%q: exit %d, %v: %s", args, exit, err, out.String())
					continue
				}
				help, _ := got["help"].(string)
				if len(got) != 1 || !strings.Contains(full, help) || !strings.Contains(help, "Run nutshell "+tool) {
					t.Errorf("%q: %v", args, got)
				}
			}
		}
	}
	if got := callJSON(t, 0, "log"); len(got["log"].([]any)) != 0 {
		t.Errorf("help wrote to the log: %v", got)
	}
	if entries, err := os.ReadDir(os.Getenv("HOME")); err != nil || len(entries) != 0 {
		t.Errorf("help changed the home: %v %v", entries, err)
	}
}

func TestHelpWays(t *testing.T) {
	useTempHome(t)
	for _, c := range []struct{ tool, says string }{
		{"adopt", "To check the machine afterwards, run nutshell check"},
		{"exam", "setting, plugin and need sections are listed with their state but do not decide ok"},
		{"plan", "nutshell skill bundled installs the bundled skills on their own"},
		{"plan", "nutshell writes nothing outside its state folder"},
		{"export", "nutshell writes nothing outside its state folder"},
		{"export", "the tools in registered tools sources are not exported (write a rebuild note for each instead)"},
		{"plan", "a section of any other tool is refused with a message to write a rebuild note for it instead"},
		{"tools", "a move carries each tools source as a rebuild note"},
		{"register", "and so is every tools source (the user's own tools move as rebuild notes)"},
	} {
		if help := fmt.Sprint(callJSON(t, 0, c.tool, "--help")["help"]); !strings.Contains(strings.Join(strings.Fields(help), " "), c.says) {
			t.Errorf("%s --help does not say %q:\n%s", c.tool, c.says, help)
		}
	}
	if e, _ := callJSON(t, 1, "exam")["error"].(map[string]any); e["message"] !=
		"Name the manifest with --manifest <file>; to check this machine as it is, run nutshell check (exam is for after a move)." {
		t.Errorf("exam without a manifest: %v", e)
	}
	skill, err := os.ReadFile(repoRoot + "/skills/nutshell/SKILL.md")
	if err != nil || !strings.Contains(string(skill), "on the machine you work on every day, `nutshell check` says whether the standard is in order; `nutshell exam --manifest <file>` is for after a move.") {
		t.Errorf("the nutshell skill does not say how to check without a manifest (%v)", err)
	}
	makeTool, err := os.ReadFile(repoRoot + "/skills/nutshell-make-tool/SKILL.md")
	if err != nil || !strings.Contains(string(makeTool), "or without a manifest the agents whose rule files nutshell manages.") {
		t.Errorf("the nutshell-make-tool skill does not say what --agents gets without a manifest (%v)", err)
	}
}
