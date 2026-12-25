package cmd

import (
	"github.com/Boy1ngChen/nutshell/internal/adopt"
)

const adoptHelp = `Run nutshell adopt on a machine set up by hand. It finds links under ~/.agents, ~/.claude, ~/.codex,
~/.config and ~/.gemini that point into a git checkout, registers each checkout as a content source,
and records those links as managed. It writes only nutshell's state and lists what it skipped. Its status is
changed or unchanged, and its changes name what this run wrote: each source registered ("register") and each
link and agent-work folder recorded ("record"); a second run is unchanged. To check the machine afterwards, run nutshell check.`

// adoptTool records an installation made by hand as nutshell's own; adopt takes
// no other words.
func adoptTool(args []string) response {
	if len(args) == 1 {
		result, err := adopt.Run()
		if err != nil {
			return response{Error: &cliError{"state_error", err.Error()}}
		}
		status := "unchanged"
		if len(result.Changes) > 0 {
			status = "changed"
		}
		return response{Status: status, Changes: result.Changes, Adopt: &result}
	}
	return noArguments()
}
