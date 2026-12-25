package cmd

import (
	"encoding/json"
	"flag"
	"io"
	"strings"

	"github.com/Boy1ngChen/nutshell/internal/ensure"
	"github.com/Boy1ngChen/nutshell/internal/link"
)

const linkHelp = `Run nutshell link add <dest> --source <name> --path <rel> [--replace] to make <dest>, a place in HOME given as
~/... or an absolute path, an absolute link to the file or folder <rel> in the registered content source <name>,
for links no other tool handles (the rule files belong to rules, the entries of the skill folders to skill);
<rel> . is the whole source. Conflicts,
--replace, blocked and failures work as for rules. Run nutshell link list to see each managed link and its state (linked, missing or changed), and nutshell
link export to print the link section {"links": [{"dest", "source", "path"}]}: the managed links that still
point into a registered source, including those adopt recorded. Run nutshell link apply [--dry-run] [--replace]
with that section on stdin.`

const linkUsage = "Usage: nutshell link add <dest> --source <name> --path <rel> [--replace], nutshell link list, " +
	"nutshell link export, or nutshell link apply [--dry-run] [--replace] with the link section as JSON on stdin"

// linkFlags declares the flags of link add or link apply, so the command and
// its log line read them the same way.
func linkFlags(command string, e *link.Entry) (flags *flag.FlagSet, replace, dryRun *bool) {
	flags = flag.NewFlagSet("link", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	replace, dryRun = flags.Bool("replace", false, ""), new(bool)
	if command == "add" {
		flags.StringVar(&e.Source, "source", "", "")
		flags.StringVar(&e.Path, "path", "", "")
	} else {
		dryRun = flags.Bool("dry-run", false, "")
	}
	return flags, replace, dryRun
}

func linkDryRun(args []string) bool {
	flags, _, dryRun := linkFlags("apply", &link.Entry{})
	return flags.Parse(args) == nil && *dryRun
}

func linkTool(args []string) response {
	switch {
	case len(args) == 1 && args[0] == "export":
		s, err := link.Export()
		if err != nil {
			return response{Error: &cliError{"state_error", err.Error()}}
		}
		return response{Links: s.Links}
	case len(args) == 1 && args[0] == "list":
		l, err := link.List()
		if err != nil {
			return response{Error: &cliError{"state_error", err.Error()}}
		}
		return response{Links: l}
	}
	var s link.Section
	var e link.Entry
	switch {
	case len(args) > 1 && args[0] == "add" && !strings.HasPrefix(args[1], "-"):
		flags, replace, _ := linkFlags("add", &e)
		dest, ok := ensure.Dest(args[1])
		if flags.Parse(args[2:]) != nil || flags.NArg() != 0 || !ok {
			return response{Error: &cliError{"invalid_arguments", linkUsage}}
		}
		e.Dest = dest
		s.Links = []link.Entry{e}
		return linkApply(s, *replace, false)
	case len(args) > 0 && args[0] == "apply":
		flags, replace, dryRun := linkFlags("apply", &e)
		if flags.Parse(args[1:]) != nil || flags.NArg() != 0 {
			return response{Error: &cliError{"invalid_arguments", linkUsage}}
		}
		decoder := json.NewDecoder(stdin)
		decoder.DisallowUnknownFields()
		if decoder.Decode(&s) != nil || s.Links == nil || decoder.Decode(&struct{}{}) != io.EOF {
			return response{Error: &cliError{"invalid_arguments", linkUsage}}
		}
		return linkApply(s, *replace, *dryRun)
	}
	return response{Error: &cliError{"invalid_arguments", linkUsage}}
}

func linkApply(s link.Section, replace, dryRun bool) response {
	if err := s.Check(); err != nil {
		return response{Error: &cliError{"invalid_arguments", err.Error()}}
	}
	o, err := link.Apply(s, replace, dryRun)
	if err != nil {
		return response{Error: &cliError{"state_error", err.Error()}}
	}
	return response{Status: o.Status, Changes: o.Changes, Pending: o.Pending, Conflicts: o.Conflicts, Failures: o.Failures,
		BlockedBy: o.BlockedBy}
}
