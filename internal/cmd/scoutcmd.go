package cmd

import (
	"github.com/Boy1ngChen/nutshell/internal/scout"
)

const scoutHelp = `Run nutshell scout first on a new machine: a read-only survey of OS, user and home, passwordless sudo, proxy
variables (host and port only), whether GitHub answers, free space in home, the package manager, and the version
of git, gh, go and the agents claude, codex and agy. Orca IDE is reported only from $ORCA_CLI_COMMAND.
When GitHub does not answer, github_problem says why: a proxy that did not answer, a timeout, a name that does
not resolve, a certificate not trusted here (the CA certificates may be missing) or a failed connection.
With --manifest <file> it adds gaps: programs the manifest's sections require that are not on PATH.`

// scoutTool surveys the machine read-only, with the gaps of a manifest when one
// is given.
func scoutTool(args []string) response {
	var gaps []string
	if len(args) == 3 && args[1] == "--manifest" {
		var err error
		if gaps, err = scout.Gaps(args[2]); err != nil {
			return response{Error: &cliError{"invalid_arguments", err.Error()}}
		}
	} else if len(args) != 1 {
		return response{Error: &cliError{"invalid_arguments", "Usage: nutshell scout [--manifest <file>]"}}
	}
	report := scout.Survey()
	report.Gaps = gaps
	return response{Scout: &report}
}
