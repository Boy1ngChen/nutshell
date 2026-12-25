package cmd

import (
	"slices"
	"strings"

	"github.com/Boy1ngChen/nutshell/internal/manifest"
)

const doneHelp = `Run nutshell done <id> --manifest <file> after you did the step of a manual pending entry ("manual": true) that
plan shows; the id is recorded in $XDG_STATE_HOME/nutshell/done.json and never reported again by plan or apply. Any
other id is refused. Entries without "manual" are checked again by their tool, like a login.`

// done marks one manual pending entry that a dry run of the manifest
// reports; any other id is refused.
func doneTool(args []string) response {
	if len(args) < 1 || strings.HasPrefix(args[0], "-") {
		return response{Error: &cliError{"invalid_arguments", "Usage: nutshell done <id> --manifest <file>"}}
	}
	path, ok := manifestFlag(args[1:])
	if !ok {
		return response{Error: &cliError{"invalid_arguments", "Usage: nutshell done <id> --manifest <file>"}}
	}
	w, failure := walk(path)
	if failure != nil {
		return *failure
	}
	id := args[0]
	known := slices.Contains(w.Done, id)
	for _, e := range w.Plan() {
		known = known || slices.Contains(manifest.Manual(manifest.Outcome{Pending: e.Pending}), id)
	}
	if !known {
		return response{Error: &cliError{"invalid_arguments", id + " is not a manual pending entry of " + w.Path + "; run nutshell plan"}}
	}
	added, err := manifest.MarkDone(id)
	if err != nil {
		return response{Error: &cliError{"state_error", err.Error()}}
	}
	if !added {
		return response{Status: "unchanged"}
	}
	return response{Status: "changed", Changes: []map[string]string{{"id": id, "action": "done"}}}
}
