package cmd

import (
	"encoding/json"
	"flag"
	"io"

	"github.com/Boy1ngChen/nutshell/internal/plugin"
)

const pluginHelp = `Run nutshell plugin export to print the plugin section {"plugins": [{"agent", "marketplace": {"name",
"source"}, "id", "enabled"}, ...]}: each plugin claude and codex list as installed at user scope, with its
marketplace, and an "agy" entry for each plugin whose cached skills ~/.gemini/config/skills/ links to. Run nutshell
plugin apply [--replace] [--dry-run] with that section on stdin: a missing marketplace is added and a missing plugin
installed, and each plugin is enabled or disabled to match, through claude plugin (always --scope user) and codex
plugin; Codex has no enable command, so its plugin's own [plugins."<id>"] enabled line is written. Before each
change to ~/.claude/settings.json or ~/.codex/config.toml, the file is copied to $XDG_STATE_HOME/nutshell/backups/.
An agy entry links each skill of the newest version of that plugin cached by Claude or Codex into
~/.gemini/config/skills/, moving links to an older version on; anything else there is a conflict (exit 3), left
untouched unless --replace moves it to a backup. A section is blocked (exit 4, blocked_by ["need"]) when claude or
codex is missing for its entries, before anything runs.`

const pluginUsage = "Usage: nutshell plugin export, or nutshell plugin apply [--replace] [--dry-run] with the plugin section as JSON on stdin"

// pluginFlags declares the flags of plugin apply, so the command and its log
// line read them the same way.
func pluginFlags() (flags *flag.FlagSet, replace, dryRun *bool) {
	flags = flag.NewFlagSet("plugin", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	return flags, flags.Bool("replace", false, ""), flags.Bool("dry-run", false, "")
}

func pluginDryRun(args []string) bool {
	flags, _, dryRun := pluginFlags()
	return flags.Parse(args) == nil && *dryRun
}

func pluginTool(args []string) response {
	switch {
	case len(args) == 1 && args[0] == "export":
		s, err := plugin.Export()
		if err != nil {
			return response{Error: &cliError{"state_error", err.Error()}}
		}
		return response{Plugins: s.Plugins}
	case len(args) > 0 && args[0] == "apply":
		var s plugin.Section
		flags, replace, dryRun := pluginFlags()
		decoder := json.NewDecoder(stdin)
		decoder.DisallowUnknownFields()
		if flags.Parse(args[1:]) != nil || flags.NArg() != 0 || decoder.Decode(&s) != nil || s.Plugins == nil ||
			decoder.Decode(&struct{}{}) != io.EOF {
			return response{Error: &cliError{"invalid_arguments", pluginUsage}}
		}
		if err := s.Check(); err != nil {
			return response{Error: &cliError{"invalid_arguments", err.Error()}}
		}
		o, err := plugin.Apply(s, *replace, *dryRun)
		if err != nil {
			return response{Error: &cliError{"state_error", err.Error()}}
		}
		return response{Status: o.Status, Changes: o.Changes, Pending: o.Pending, Conflicts: o.Conflicts, Failures: o.Failures,
			BlockedBy: o.BlockedBy}
	}
	return response{Error: &cliError{"invalid_arguments", pluginUsage}}
}
