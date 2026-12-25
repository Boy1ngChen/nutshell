package cmd

import (
	"encoding/json"
	"errors"
	"flag"
	"io"

	"github.com/Boy1ngChen/nutshell/internal/register"
)

const registerHelp = `Run nutshell register <name> --kind tools|content [--git URL] --path P to record a named source.
A git URL must not contain credentials; let git use a credential helper or an SSH key.
Run nutshell unregister <name> to forget one. Both report status changed (with changes) or unchanged.
Run nutshell register export to print the register's manifest section {"sources": [...]}: names, kinds and git
URLs of content sources, no paths; a git URL that is a local path is left out, and so is every tools source (the
user's own tools move as rebuild notes). Run nutshell register apply [--root R] [--dry-run]
with that section on stdin (the output of export as is) to clone each missing git source into R/<name>
and register it; a source without a git URL must already be at R/<name>, put there by the move package. A source
registered with the same kind and git URL at a folder that exists counts as there, wherever it is, as init
registers setup and adopt the checkouts it finds.
--root is recorded, and one other than the recorded root is a change {"action": "root", "path"}; without it apply
uses the recorded root, else ~/src. export and apply are not source names.
--dry-run checks access the same way and reports the same, but clones, registers and records nothing.
apply reports status unchanged, changed or pending (exit 0), conflict (exit 3) or failed (exit 1), with changes,
pending, conflicts and failures. A pending login clears once git can reach the source; run apply again.`

// registered returns the path a source is registered at, for its changes.
func registered(name string) string {
	sources, _ := register.Load()
	for _, s := range sources {
		if s.Name == name {
			return s.Path
		}
	}
	return ""
}

// registerFlags declares the flags of register apply, so the command and its
// log line read them the same way.
func registerFlags() (flags *flag.FlagSet, root *string, dryRun *bool) {
	flags = flag.NewFlagSet("apply", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	return flags, flags.String("root", "", ""), flags.Bool("dry-run", false, "")
}

func registerDryRun(args []string) bool {
	flags, _, dryRun := registerFlags()
	return flags.Parse(args) == nil && *dryRun
}

func registerTool(args []string) response {
	if args[0] == "export" {
		if len(args) != 1 {
			return response{Error: &cliError{"invalid_arguments", "Usage: nutshell register export"}}
		}
		section, err := register.Export()
		if err != nil {
			return response{Error: &cliError{"state_error", err.Error()}}
		}
		return response{Sources: section.Sources}
	}
	flags, given, dryRun := registerFlags()
	var section register.Section
	decoder := json.NewDecoder(stdin)
	decoder.DisallowUnknownFields()
	if flags.Parse(args[1:]) != nil || flags.NArg() != 0 || decoder.Decode(&section) != nil || section.Sources == nil ||
		decoder.Decode(&struct{}{}) != io.EOF {
		return response{Error: &cliError{"invalid_arguments", "Usage: nutshell register apply [--root R] [--dry-run], with the register section as JSON on stdin"}}
	}
	root, newRoot, err := register.Root(*given, !*dryRun)
	if err != nil {
		return response{Error: &cliError{"state_error", err.Error()}}
	}
	o, err := register.Apply(section, root, newRoot, *dryRun)
	if err != nil {
		return response{Error: &cliError{"state_error", err.Error()}}
	}
	return response{Status: o.Status, Changes: o.Changes, Pending: o.Pending, Conflicts: o.Conflicts, Failures: o.Failures,
		BlockedBy: o.BlockedBy}
}

// unregisterTool forgets one named source.
func unregisterTool(args []string) response {
	if len(args) != 2 {
		return response{Error: &cliError{"invalid_arguments", "Usage: nutshell unregister <name>"}}
	}
	path := registered(args[1])
	result := status(register.Remove(args[1]))
	if result.Status == "changed" {
		result.Changes = []register.Change{{Source: args[1], Action: "unregister", Path: path}}
	}
	return result
}

// registerSource records one named source, or passes register export and
// register apply to registerTool.
func registerSource(args []string) response {
	if len(args) > 1 && (args[1] == "export" || args[1] == "apply") {
		return registerTool(args[1:])
	}
	flags := flag.NewFlagSet("register", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var s register.Source
	flags.StringVar(&s.Kind, "kind", "", "")
	flags.StringVar(&s.Git, "git", "", "")
	flags.StringVar(&s.Path, "path", "", "")
	if len(args) < 2 || flags.Parse(args[2:]) != nil || flags.NArg() != 0 {
		return response{Error: &cliError{"invalid_arguments", "Usage: nutshell register <name> --kind tools|content [--git URL] --path P"}}
	}
	s.Name = args[1]
	result := status(register.Add(s))
	if result.Status == "changed" {
		result.Changes = []register.Change{{Source: s.Name, Action: "register", Path: registered(s.Name)}}
	}
	return result
}

func status(changed bool, err error) response {
	switch {
	case errors.Is(err, register.ErrInvalid):
		return response{Error: &cliError{"invalid_arguments", err.Error()}}
	case errors.Is(err, register.ErrCredentials):
		return response{Error: &cliError{"credentials_in_url", err.Error()}}
	case errors.Is(err, register.ErrConflict):
		return response{Error: &cliError{"conflict", err.Error()}}
	case err != nil:
		return response{Error: &cliError{"state_error", err.Error()}}
	case changed:
		return response{Status: "changed"}
	}
	return response{Status: "unchanged"}
}
