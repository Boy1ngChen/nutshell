// The bundled skills name only commands that exist, and the nutshell skill
// has its parts in order. TestSkillText: every `nutshell <command> ...` in
// a backticked span of a bundled SKILL.md is a command whose --help exits
// 0, its second word, if any, appears after the command in that help, and
// the nutshell skill's sections come in the order the standard
// gives them: what to record, building the standard, moving, rebuild
// notes, checking; and it tells the agent never to run --terminal itself
// nor take a password in the chat. Run go test -run '^TestSkillText$'.
package cmd

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestSkillText(t *testing.T) {
	useTempHome(t)
	// The password never passes through the agent.
	if text := readFile(repoRoot + "/skills/nutshell/SKILL.md"); !strings.Contains(text, "never run `--terminal` yourself, and never take a password in the chat") {
		t.Error("the nutshell skill does not keep the agent off --terminal")
	}
	command := regexp.MustCompile("`nutshell ([a-z][a-z-]*)( [a-z][a-z-]*)?[ `]")
	for _, name := range []string{"nutshell", "nutshell-make-tool"} {
		text, err := os.ReadFile(repoRoot + "/skills/" + name + "/SKILL.md")
		if err != nil {
			t.Fatal(err)
		}
		seen := map[string]bool{}
		for _, m := range command.FindAllStringSubmatch(string(text), -1) {
			if seen[m[0]] {
				continue
			}
			seen[m[0]] = true
			var out strings.Builder
			if code := run([]string{m[1], "--help"}, &out); code != 0 {
				t.Errorf("%s names nutshell %s, which is no command (exit %d)", name, m[1], code)
			}
			// A second word is a subcommand when the tool's help names it so.
			if sub := strings.TrimSpace(m[2]); sub != "" && !strings.Contains(strings.Join(strings.Fields(out.String()), " "), m[1]+" "+sub) {
				t.Errorf("%s names nutshell %s %s, which %s --help does not name", name, m[1], sub, m[1])
			}
		}
		if len(seen) == 0 {
			t.Errorf("%s names no nutshell command", name)
		}
	}
	text, _ := os.ReadFile(repoRoot + "/skills/nutshell/SKILL.md")
	last := -1
	for _, heading := range []string{"## Record what the user wants, as it comes up", "## Building the standard", "## Moving",
		"## Rebuild notes", "## Checking", "## What the states mean", "## Safety rules"} {
		i := strings.Index(string(text), "\n"+heading)
		if i < 0 || i < last {
			t.Errorf("the nutshell skill lacks %q, or has it out of order", heading)
		}
		last = i
	}
}
