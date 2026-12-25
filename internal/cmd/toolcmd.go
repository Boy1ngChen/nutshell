package cmd

import (
	"errors"
	"flag"
	"io"
	"os"
	"slices"

	"github.com/Boy1ngChen/nutshell/internal/card"
	"github.com/Boy1ngChen/nutshell/internal/register"
	"github.com/Boy1ngChen/nutshell/internal/tool"
)

const toolHelp = `Run nutshell tool new <name> --source <tools source> [--kind tool|check] to write nutshell-<name> into that
registered tools source: a level-1 POSIX sh tool (the default) or check from a template with a working describe, made
executable, then describe is run once: {"status": "changed", "changes": [{"tool", "path", "action": "create"}],
"tools": [<its card>]}. Edit the file it wrote: the summary, the commands on the card and what each prints. A check's
template runs once per repository (--repo) and prints {"ok", "applicable", "findings"}. The name takes lowercase
letters, digits and hyphens and starts with a letter; the name of a built-in command is refused. Something already at
that path is refused with error conflict and left as it is. This is the only command that writes into a registered
source, and it writes only that one new file.`

// toolNew writes a new tool from a template into a registered tools source,
// the one write nutshell makes inside a source, and runs its describe.
func toolNew(args []string) response {
	usage := "Usage: nutshell tool new <name> --source <tools source> [--kind tool|check]"
	flags := flag.NewFlagSet("tool", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	source := flags.String("source", "", "")
	kind := flags.String("kind", "tool", "")
	if len(args) < 2 || args[0] != "new" || flags.Parse(args[2:]) != nil || flags.NArg() != 0 || *source == "" {
		return response{Error: &cliError{"invalid_arguments", usage}}
	}
	name := args[1]
	if _, builtin := commandHelp[name]; builtin || name == "help" || !tool.ValidName(name) {
		return response{Error: &cliError{"invalid_arguments", "A tool name takes lowercase letters, digits and hyphens, starts with a letter " +
			"and is not the name of a built-in command: " + name}}
	}
	if !tool.Kind(*kind) {
		return response{Error: &cliError{"invalid_arguments", usage}}
	}
	sources, err := register.Load()
	if err != nil {
		return response{Error: &cliError{"state_error", err.Error()}}
	}
	at := slices.IndexFunc(sources, func(s register.Source) bool { return s.Name == *source })
	if at < 0 || sources[at].Kind != "tools" {
		return response{Error: &cliError{"invalid_arguments", *source + " is not a registered tools source"}}
	}
	if info, err := os.Stat(sources[at].Path); err != nil || !info.IsDir() {
		return response{Error: &cliError{"invalid_arguments", "the tools source " + *source + " is not a folder at " + sources[at].Path}}
	}
	path, err := tool.New(sources[at].Path, name, *kind)
	switch {
	case errors.Is(err, tool.ErrExists):
		return response{Error: &cliError{"conflict", path + " already exists; edit it, or pick another name"}}
	case err != nil:
		return response{Error: &cliError{"write_failed", err.Error()}}
	}
	c, _, _ := card.Find(sources[at].Path, name)
	return response{Status: "changed", Changes: []map[string]string{{"tool": name, "path": path, "action": "create"}}, Tools: []card.Card{c}}
}
