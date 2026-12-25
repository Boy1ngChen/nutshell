package cmd

import (
	"encoding/json"
	"errors"
	"flag"
	"io"

	"github.com/Boy1ngChen/nutshell/internal/setting"
)

const settingHelp = `Run nutshell setting get <key> to print {"settings": {"<key>": <value>}}, or {"settings": {}} when it is not set, and
nutshell setting set <key> <value> to set it. Keys: codex.approval_policy, codex.sandbox_mode,
codex.project_doc_max_bytes (an integer), codex.model and codex.model_reasoning_effort in ~/.codex/config.toml
(top-level keys); claude.model, claude.effortLevel, claude.modelSettings (a JSON object),
claude.skipDangerousModePermissionPrompt and claude.switchModelsOnFlag (true or false) in ~/.claude/settings.json;
git.format.signoff, git.init.defaultBranch and git.filter.lfs.required, .clean, .smudge and .process in git's global
config, set with git config; review.order, the reviewer CLIs the review tool tries in turn (codex, claude, each once,
given with commas or spaces), and review.codex.model, .effort, .round_model and .round_effort and the same four of
review.claude, each CLI's model and effort, and project.keep_ai_files_out (true or false, off until set), whether
check, exam and project adopt keep CLAUDE.md, AGENTS.override.md, GEMINI.md and .claude/ out of repositories, in
nutshell's state ($XDG_STATE_HOME/nutshell/settings.json, not backed up).
Any other key is refused. Before its first change to a file in a run, nutshell copies the file to
$XDG_STATE_HOME/nutshell/backups/<date>/ (or notes that it was absent); if that copy fails, the file is not
changed at all in that run. Other keys, comments and layout stay as they were, and a linked file stays a link. A
file inside a registered source is a failure. Run nutshell setting export to print the setting section
{"settings": {...}, "codex_rules": [...]}: every key above that is set, and the prefix_rule lines of
~/.codex/rules/default.rules, so you can drop one that was only for one occasion. A setting whose value may hold a
credential is left out and named in "withheld_settings" (get prints it there too); a rule that spans lines, has
a comment after it or may hold a credential is left out and listed in "withheld_rules" by line number. Run
nutshell setting apply [--replace] [--dry-run] with that section on stdin: each setting that is not set is set,
and each rule line that is missing is added (lines already there stay). A setting already set to another value
is a conflict (exit 3), left as it is, showing both values unless one may hold a credential; --replace changes
it, after the backup. set is one change you asked for, so it changes a value that is there without --replace.
A setting given as null in the section is left to you: it is pending ("setting:unset:<key>") until you set
it to any value with nutshell setting set, and apply never writes it. A section with git settings is blocked
(exit 4, blocked_by ["need"]) when git is missing, before anything is written. The git.filter.lfs settings also
require git-lfs, so plan holds the section back until need has installed it. Changes name the key, never its value.`

const settingUsage = "Usage: nutshell setting get <key>, nutshell setting set <key> <value>, nutshell setting export, " +
	"or nutshell setting apply [--replace] [--dry-run] with the setting section as JSON on stdin"

// settingFlags declares the flags of setting apply, so the command and its
// log line read them the same way.
func settingFlags() (flags *flag.FlagSet, replace, dryRun *bool) {
	flags = flag.NewFlagSet("setting", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	return flags, flags.Bool("replace", false, ""), flags.Bool("dry-run", false, "")
}

func settingDryRun(args []string) bool {
	flags, _, dryRun := settingFlags()
	return flags.Parse(args) == nil && *dryRun
}

func settingTool(args []string) response {
	var s setting.Section
	replace, dryRun := new(bool), new(bool)
	switch {
	case len(args) == 1 && args[0] == "export":
		s, err := setting.Export()
		if err != nil {
			return response{Error: &cliError{"state_error", err.Error()}}
		}
		return response{Settings: s.Settings, CodexRules: s.CodexRules, WithheldSettings: s.WithheldSettings, WithheldRules: s.WithheldRules}
	case len(args) == 2 && args[0] == "get":
		raw, found, err := setting.Get(args[1])
		if _, ok := setting.Lookup(args[1]); !ok {
			return response{Error: &cliError{"invalid_arguments", err.Error()}}
		}
		if errors.Is(err, setting.ErrWithheld) {
			return response{Settings: map[string]json.RawMessage{}, WithheldSettings: []string{args[1]}}
		}
		if err != nil {
			return response{Error: &cliError{"state_error", err.Error()}}
		}
		settings := map[string]json.RawMessage{}
		if found {
			settings[args[1]] = raw
		}
		return response{Settings: settings}
	case len(args) == 3 && args[0] == "set":
		raw, err := setting.Value(args[1], args[2])
		if err != nil {
			return response{Error: &cliError{"invalid_arguments", err.Error()}}
		}
		s = setting.Section{Settings: map[string]json.RawMessage{args[1]: raw}, CodexRules: []string{}}
		*replace = true
	case len(args) > 0 && args[0] == "apply":
		var flags *flag.FlagSet
		flags, replace, dryRun = settingFlags()
		decoder := json.NewDecoder(stdin)
		decoder.DisallowUnknownFields()
		if flags.Parse(args[1:]) != nil || flags.NArg() != 0 || decoder.Decode(&s) != nil || s.Settings == nil || s.CodexRules == nil ||
			decoder.Decode(&struct{}{}) != io.EOF {
			return response{Error: &cliError{"invalid_arguments", settingUsage}}
		}
	default:
		return response{Error: &cliError{"invalid_arguments", settingUsage}}
	}
	if err := s.Check(); err != nil {
		return response{Error: &cliError{"invalid_arguments", err.Error()}}
	}
	o, err := setting.Apply(s, *replace, *dryRun)
	if err != nil {
		return response{Error: &cliError{"state_error", err.Error()}}
	}
	r := response{Status: o.Status, Changes: o.Changes, Pending: o.Pending, Conflicts: o.Conflicts, Failures: o.Failures,
		BlockedBy: o.BlockedBy}
	if args[0] == "set" && args[1] == "review.order" {
		r.Note = "each CLI of the order needs review.<cli>.model, review.<cli>.effort, review.<cli>.round_model and review.<cli>.round_effort; " +
			"check them with nutshell setting get review.<cli>.model"
	}
	return r
}
