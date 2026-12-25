package cmd

import (
	"encoding/json"
	"flag"
	"io"

	"github.com/Boy1ngChen/nutshell/internal/need"
)

const needHelp = `Run nutshell need ensure <program>... to install programs that are not on PATH with apt-get, brew or dnf
(git, git-lfs, curl, go and gh). Steps that need root run with sudo -n; when sudo asks for a password or is missing,
the program is pending with the exact command to run yourself. A program nutshell knows no way to install is
pending too; need finds it on PATH on the next run. A failed install shows only how it ended, not its output.
claude, codex and agy come from the vendor's installer, fetched with curl over HTTPS; each puts its program in
~/.local/bin. One of them there while that folder is not on PATH is pending need:path:<program> with the folder and the
line that adds it to PATH, and is not installed again.
gh with apt-get adds GitHub's APT keyring and source list only when neither exists; one without the other is a
conflict (exit 3), left untouched.
Run nutshell need export to print the need section {"programs": [...]}: the known programs found here. Run
nutshell need apply [--dry-run] with that section on stdin to install its programs; the manifest layer adds the
programs every other section requires before the section reaches apply.`

const needUsage = "Usage: nutshell need ensure <program>..., nutshell need export, or nutshell need apply [--dry-run] " +
	"with the need section as JSON on stdin"

// needFlags declares the flags of need apply, so the command and its log line
// read them the same way.
func needFlags() (flags *flag.FlagSet, dryRun *bool) {
	flags = flag.NewFlagSet("need", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	return flags, flags.Bool("dry-run", false, "")
}

func needDryRun(args []string) bool {
	flags, dryRun := needFlags()
	return flags.Parse(args) == nil && *dryRun
}

func needTool(args []string) response {
	var o need.Outcome
	var err error
	switch {
	case len(args) == 1 && args[0] == "export":
		return response{Programs: need.Export().Programs}
	case len(args) > 1 && args[0] == "ensure":
		o, err = need.Ensure(args[1:], false)
	case len(args) > 0 && args[0] == "apply":
		flags, dryRun := needFlags()
		if flags.Parse(args[1:]) != nil || flags.NArg() != 0 {
			return response{Error: &cliError{"invalid_arguments", needUsage}}
		}
		var section need.Section
		decoder := json.NewDecoder(stdin)
		decoder.DisallowUnknownFields()
		if decoder.Decode(&section) != nil || section.Programs == nil || decoder.Decode(&struct{}{}) != io.EOF {
			return response{Error: &cliError{"invalid_arguments", needUsage}}
		}
		o, err = need.Ensure(section.Programs, *dryRun)
	default:
		return response{Error: &cliError{"invalid_arguments", needUsage}}
	}
	if err != nil {
		return response{Error: &cliError{"invalid_arguments", err.Error()}}
	}
	return response{Status: o.Status, Changes: o.Changes, Pending: o.Pending, Conflicts: o.Conflicts, Failures: o.Failures,
		BlockedBy: o.BlockedBy}
}
