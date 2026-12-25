package cmd

import (
	"bytes"
	"encoding/json"
	"flag"
	"io"

	"github.com/Boy1ngChen/nutshell/internal/workdir"
)

const workdirHelp = `Run nutshell workdir init <path> to make <path>, given as ~/... or an absolute path, the agent-work folder:
it and its folders plans, handoff, projects, reports, notes and backups are created when missing, anything in
them is left alone, and the folder is recorded; recording a folder other than the recorded one is a change
{"path", "action": "record"} of its own, so a complete folder unpack put in place still needs apply. A file in
the place of one is a conflict (exit 3), left
untouched; a folder inside a registered source fails. Run nutshell workdir export to print the workdir section:
{"sibling_of": "<source>", "name": "<folder>"} when the folder sits next to a registered content source, so it
follows that source to a new root, else {"path": "~/..."}, or {} when none is recorded; a folder outside HOME and
next to no content source cannot be exported. Run nutshell workdir apply [--dry-run] with that section on stdin; a source
that is not registered is blocked (exit 4, blocked_by ["register"]).`

const workdirUsage = "Usage: nutshell workdir init <path>, nutshell workdir export, or nutshell workdir apply [--dry-run] " +
	"with the workdir section as JSON on stdin"

// workdirFlags declares the flags of workdir apply, so the command and its
// log line read them the same way.
func workdirFlags() (flags *flag.FlagSet, dryRun *bool) {
	flags = flag.NewFlagSet("workdir", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	return flags, flags.Bool("dry-run", false, "")
}

func workdirDryRun(args []string) bool {
	flags, dryRun := workdirFlags()
	return flags.Parse(args) == nil && *dryRun
}

func workdirTool(args []string) response {
	var s workdir.Section
	var err error
	dryRun := new(bool)
	switch {
	case len(args) == 1 && args[0] == "export":
		if s, err = workdir.Export(); err != nil {
			return response{Error: &cliError{"state_error", err.Error()}}
		}
		return response{SiblingOf: s.SiblingOf, Name: s.Name, Path: s.Path}
	case len(args) == 2 && args[0] == "init":
		if s, err = workdir.Locate(args[1]); err != nil {
			return response{Error: &cliError{"invalid_arguments", err.Error()}}
		}
	case len(args) > 0 && args[0] == "apply":
		var flags *flag.FlagSet
		var raw json.RawMessage
		flags, dryRun = workdirFlags()
		decoder := json.NewDecoder(stdin)
		if flags.Parse(args[1:]) != nil || flags.NArg() != 0 || decoder.Decode(&raw) != nil || decoder.Decode(&struct{}{}) != io.EOF {
			return response{Error: &cliError{"invalid_arguments", workdirUsage}}
		}
		strict := json.NewDecoder(bytes.NewReader(raw))
		strict.DisallowUnknownFields()
		var empty map[string]any
		if strict.Decode(&s) != nil || s == (workdir.Section{}) && (json.Unmarshal(raw, &empty) != nil || empty == nil || len(empty) != 0) {
			return response{Error: &cliError{"invalid_arguments", workdirUsage}}
		}
	default:
		return response{Error: &cliError{"invalid_arguments", workdirUsage}}
	}
	if err := s.Check(); err != nil {
		return response{Error: &cliError{"invalid_arguments", err.Error()}}
	}
	o, err := workdir.Apply(s, *dryRun)
	if err != nil {
		return response{Error: &cliError{"state_error", err.Error()}}
	}
	return response{Status: o.Status, Changes: o.Changes, Pending: o.Pending, Conflicts: o.Conflicts, Failures: o.Failures,
		BlockedBy: o.BlockedBy}
}
