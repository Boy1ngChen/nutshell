package cmd

import (
	"errors"

	"github.com/Boy1ngChen/nutshell/internal/card"
	"github.com/Boy1ngChen/nutshell/internal/register"
	"github.com/Boy1ngChen/nutshell/internal/runner"
)

const toolsHelp = `Run nutshell tools [--dir DIR ...] to list built-ins and scan registered tools sources and trusted directories.
A registered source that cannot be read is listed under skipped. Only nutshell-<name> executables run,
with the argument describe. Check each entry for an error. A card must arrive within one second and fit in 1 MiB.
Run nutshell <name> <command> [args] to run a command declared on the card of nutshell-<name> from a registered
tools source; stdin, its JSON output and its exit code pass through, and an undeclared command never runs.
These tools are for this machine: export and plan leave them out, and a move carries each tools source as a rebuild
note (nutshell rebuild scan lists it as "tool-source:<name>").`

// runTool calls a command of nutshell-<name> from a registered tools source;
// the runner logs it when its card says the command writes or deletes.
func runTool(args []string) response {
	sources, err := register.Load()
	if err != nil {
		return response{Error: &cliError{"state_error", err.Error()}}
	}
	for _, s := range sources {
		if s.Kind != "tools" {
			continue
		}
		c, path, found := card.Find(s.Path, args[0])
		if !found {
			continue
		}
		if c.Error != "" {
			return response{Error: &cliError{"tool_unavailable", c.Error}}
		}
		out, exit, err := runner.Run(path, c, args[1:], stdin)
		switch {
		case errors.Is(err, runner.ErrNoCommand):
			return response{Error: &cliError{"invalid_arguments", err.Error()}}
		case errors.Is(err, runner.ErrOutput):
			return response{Error: &cliError{"invalid_tool_output", err.Error()}}
		case errors.Is(err, runner.ErrLog):
			return response{Error: &cliError{"log_error", err.Error()}}
		case err != nil:
			return response{Error: &cliError{"tool_failed", err.Error()}}
		}
		return response{raw: out, toolExit: exit}
	}
	return response{Error: &cliError{"unknown_command", "Unknown command. Run nutshell --help."}}
}

// toolsTool lists the built-ins and the tools found in registered tools sources
// and the --dir folders given.
func toolsTool(args []string) response {
	var dirs []string
	for i := 1; i < len(args); i += 2 {
		if args[i] != "--dir" || i+1 == len(args) || args[i+1] == "" {
			return response{Error: &cliError{"invalid_arguments", "Usage: nutshell tools [--dir DIR ...]"}}
		}
		dirs = append(dirs, args[i+1])
	}
	sources, err := register.Load()
	if err != nil {
		return response{Error: &cliError{"state_error", err.Error()}}
	}
	tools := card.Builtins()
	var skipped []skippedSource
	for _, s := range sources {
		if s.Kind != "tools" {
			continue
		}
		found, err := card.Scan(s.Path)
		if err != nil {
			skipped = append(skipped, skippedSource{s.Name, s.Path, err.Error()})
		}
		tools = append(tools, found...)
	}
	for _, dir := range dirs {
		found, err := card.Scan(dir)
		if err != nil {
			return response{Error: &cliError{"invalid_arguments", err.Error()}}
		}
		tools = append(tools, found...)
	}
	r := response{Tools: tools}
	if len(skipped) > 0 {
		r.Skipped = skipped
	}
	return r
}
