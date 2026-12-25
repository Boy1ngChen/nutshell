package cmd

import (
	"encoding/json"
	"flag"
	"io"
	"strings"

	"github.com/Boy1ngChen/nutshell/internal/rules"
)

const rulesHelp = `Run nutshell rules link --source <name> --path <rel> --agents claude,codex,agy [--replace] to make each agent's
rule file (~/.claude/CLAUDE.md, ~/.codex/AGENTS.md, ~/.gemini/config/GEMINI.md) an absolute link to the file
<rel> in the registered content source <name>; the links are recorded as managed. Anything else in its place is
a conflict (exit 3), left untouched; with --replace it is moved to $XDG_STATE_HOME/nutshell/backups/<date>/ first.
An unregistered source is blocked (exit 4, blocked_by ["register"]); a file missing from the source or leading
out of it through a link, a rule file that is the source file or a link on the way to it, and a rule file
inside a registered source, are failures.
Run nutshell rules export to print the rules section {"source", "path", "agents"}: the file the first linked
agent uses, always for all three agents, or {"agents": []} when none is linked. Run nutshell rules apply
[--dry-run] [--replace] with that section on stdin.`

const rulesUsage = "Usage: nutshell rules link --source <name> --path <rel> --agents claude,codex,agy [--replace], " +
	"nutshell rules export, or nutshell rules apply [--dry-run] [--replace] with the rules section as JSON on stdin"

// rulesFlags declares the flags of rules link or rules apply, so the command
// and its log line read them the same way.
func rulesFlags(command string, s *rules.Section, list *string) (flags *flag.FlagSet, replace, dryRun *bool) {
	flags = flag.NewFlagSet("rules", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	replace, dryRun = flags.Bool("replace", false, ""), new(bool)
	if command == "link" {
		flags.StringVar(&s.Source, "source", "", "")
		flags.StringVar(&s.Path, "path", "", "")
		flags.StringVar(list, "agents", "", "")
	} else {
		dryRun = flags.Bool("dry-run", false, "")
	}
	return flags, replace, dryRun
}

func rulesDryRun(args []string) bool {
	flags, _, dryRun := rulesFlags("apply", &rules.Section{}, new(string))
	return flags.Parse(args) == nil && *dryRun
}

func rulesTool(args []string) response {
	if len(args) == 1 && args[0] == "export" {
		s, err := rules.Export()
		if err != nil {
			return response{Error: &cliError{"state_error", err.Error()}}
		}
		return response{Source: s.Source, Path: s.Path, Agents: s.Agents}
	}
	if len(args) == 0 || (args[0] != "link" && args[0] != "apply") {
		return response{Error: &cliError{"invalid_arguments", rulesUsage}}
	}
	var s rules.Section
	var list string
	flags, replace, dryRun := rulesFlags(args[0], &s, &list)
	if flags.Parse(args[1:]) != nil || flags.NArg() != 0 {
		return response{Error: &cliError{"invalid_arguments", rulesUsage}}
	}
	if args[0] == "link" {
		s.Agents = strings.Split(list, ",")
	} else {
		decoder := json.NewDecoder(stdin)
		decoder.DisallowUnknownFields()
		if decoder.Decode(&s) != nil || s.Agents == nil || decoder.Decode(&struct{}{}) != io.EOF {
			return response{Error: &cliError{"invalid_arguments", rulesUsage}}
		}
	}
	if err := s.Check(); err != nil {
		return response{Error: &cliError{"invalid_arguments", err.Error()}}
	}
	o, err := rules.Apply(s, *replace, *dryRun)
	if err != nil {
		return response{Error: &cliError{"state_error", err.Error()}}
	}
	return response{Status: o.Status, Changes: o.Changes, Pending: o.Pending, Conflicts: o.Conflicts, Failures: o.Failures,
		BlockedBy: o.BlockedBy}
}
