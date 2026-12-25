package cmd

import (
	"encoding/json"
	"flag"
	"io"

	"github.com/Boy1ngChen/nutshell/internal/skill"
)

const skillHelp = `Run nutshell skill add --source <name> --path <rel> [--replace] to link the skill folder <rel> (it holds a
SKILL.md) in the registered content source <name> into ~/.claude/skills/, ~/.agents/skills/ and
~/.gemini/config/skills/ under the folder's name; conflicts, --replace, blocked and failures work as for rules. Run nutshell skill remove <name> to
remove the skill's links that skill added or adopt recorded, while they still point there; anything else in
their place, such as a real folder or a link made by hand, is a conflict, left untouched. Run nutshell skill
list to see each managed skill link and its state, and nutshell skill export to print the skill section
{"skills": [{"source", "path"}]}, including links adopt recorded; a name whose links lead to different folders
is listed once per folder, and apply refuses it until one entry per name is left. Run nutshell skill apply [--dry-run]
[--replace] with that section on stdin.
Run nutshell skill bundled [--dry-run] to install the skills shipped inside nutshell (nutshell, how to use it, and
nutshell-make-tool, how to write a tool): each is written to $XDG_DATA_HOME/nutshell/skills/<name>/ when its
content changed and linked into the same three skill folders. A folder or
link of your own with the same name is left alone and listed under kept; a link of nutshell's to an older data
folder is moved to the current one. A skill section with "bundled": true, as export always writes it, makes skill
apply do the same after the section's own skills.`

const skillUsage = "Usage: nutshell skill add --source <name> --path <rel> [--replace], nutshell skill remove <name>, " +
	"nutshell skill list, nutshell skill export, nutshell skill apply [--dry-run] [--replace] with the skill section as JSON on stdin, " +
	"or nutshell skill bundled [--dry-run]"

// skillFlags declares the flags of skill add, skill apply or skill bundled,
// so the command and its log line read them the same way.
func skillFlags(command string, e *skill.Entry) (flags *flag.FlagSet, replace, dryRun *bool) {
	flags = flag.NewFlagSet("skill", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	replace, dryRun = new(bool), new(bool)
	if command != "bundled" {
		replace = flags.Bool("replace", false, "")
	}
	if command == "add" {
		flags.StringVar(&e.Source, "source", "", "")
		flags.StringVar(&e.Path, "path", "", "")
	} else {
		dryRun = flags.Bool("dry-run", false, "")
	}
	return flags, replace, dryRun
}

func skillDryRun(args []string) bool {
	flags, _, dryRun := skillFlags("apply", &skill.Entry{})
	return flags.Parse(args) == nil && *dryRun
}

func skillTool(args []string) response {
	var s skill.Section
	var e skill.Entry
	switch {
	case len(args) == 1 && args[0] == "export":
		s, err := skill.Export()
		if err != nil {
			return response{Error: &cliError{"state_error", err.Error()}}
		}
		return response{Skills: s.Skills, Bundled: s.Bundled}
	case len(args) == 1 && args[0] == "list":
		l, err := skill.List()
		if err != nil {
			return response{Error: &cliError{"state_error", err.Error()}}
		}
		return response{Skills: l}
	case len(args) > 0 && args[0] == "bundled":
		flags, _, dryRun := skillFlags("bundled", &e)
		if flags.Parse(args[1:]) != nil || flags.NArg() != 0 {
			return response{Error: &cliError{"invalid_arguments", skillUsage}}
		}
		b, err := skill.Bundled(bundledSkills, *dryRun)
		if err != nil {
			return response{Error: &cliError{"state_error", err.Error()}}
		}
		return response{Status: b.Status, Changes: b.Changes, Kept: b.Kept, Failures: b.Failures}
	case len(args) == 2 && args[0] == "remove" && skill.IsName(args[1]):
		o, err := skill.Remove(args[1])
		if err != nil {
			return response{Error: &cliError{"state_error", err.Error()}}
		}
		return skillOutcome(o)
	case len(args) > 0 && args[0] == "add":
		flags, replace, _ := skillFlags("add", &e)
		if flags.Parse(args[1:]) != nil || flags.NArg() != 0 {
			return response{Error: &cliError{"invalid_arguments", skillUsage}}
		}
		s.Skills = []skill.Entry{e}
		return skillApply(s, *replace, false)
	case len(args) > 0 && args[0] == "apply":
		flags, replace, dryRun := skillFlags("apply", &e)
		if flags.Parse(args[1:]) != nil || flags.NArg() != 0 {
			return response{Error: &cliError{"invalid_arguments", skillUsage}}
		}
		decoder := json.NewDecoder(stdin)
		decoder.DisallowUnknownFields()
		if decoder.Decode(&s) != nil || s.Skills == nil || decoder.Decode(&struct{}{}) != io.EOF {
			return response{Error: &cliError{"invalid_arguments", skillUsage}}
		}
		return skillApply(s, *replace, *dryRun)
	}
	return response{Error: &cliError{"invalid_arguments", skillUsage}}
}

func skillApply(s skill.Section, replace, dryRun bool) response {
	if err := s.Check(); err != nil {
		return response{Error: &cliError{"invalid_arguments", err.Error()}}
	}
	o, err := skill.Apply(s, replace, dryRun)
	if err != nil {
		return response{Error: &cliError{"state_error", err.Error()}}
	}
	if !s.Bundled || o.Status == "blocked" {
		return skillOutcome(o)
	}
	b, err := skill.Bundled(bundledSkills, dryRun)
	if err != nil {
		return response{Error: &cliError{"state_error", err.Error()}}
	}
	result := skillOutcome(o.WithBundled(b))
	result.Kept = b.Kept
	return result
}

func skillOutcome(o skill.Outcome) response {
	return response{Status: o.Status, Changes: o.Changes, Pending: o.Pending, Conflicts: o.Conflicts, Failures: o.Failures,
		BlockedBy: o.BlockedBy}
}
