package cmd

import (
	"encoding/json"

	"github.com/Boy1ngChen/nutshell/internal/runner"
	"github.com/Boy1ngChen/nutshell/internal/setting"
)

const logHelp = `Each register, register apply, unregister, adopt, need ensure, need apply, rules link, rules apply, link add,
link apply, skill add, skill remove, skill apply, skill bundled, workdir init, workdir apply, setting set,
setting apply, plugin apply, review round, project adopt, tool new, init and done, and each tool command whose effect is write or delete,
appends one line to the log, also when it fails: time, tool, command words, flag names (other arguments are
written as …, except one that itself looks like --name), exit code and the changes as the tool reports them.
Run nutshell log to print the last 20 lines, oldest first.`

// builtinWrite splits a built-in command that changes state into the tool,
// its literal command words and the shape of the other arguments, where the
// source name of register and unregister is positional; reads and help are
// not logged.
func builtinWrite(args []string) (tool string, words, shape []string, write bool) {
	if _, ok := helpFor(args); ok {
		return "", nil, nil, false
	}
	switch {
	case len(args) > 1 && args[0] == "register" && args[1] == "export":
		return "", nil, nil, false
	case len(args) > 1 && args[0] == "register" && args[1] == "apply":
		if registerDryRun(args[2:]) {
			return "", nil, nil, false
		}
		return "register", args[1:2], runner.Shape(args[2:], 0), true
	case len(args) > 0 && (args[0] == "register" || args[0] == "unregister"):
		return args[0], nil, runner.Shape(args[1:], 1), true
	case len(args) > 1 && args[0] == "need" && args[1] == "ensure":
		return "need", args[1:2], runner.Shape(args[2:], len(args)-2), true
	case len(args) > 1 && args[0] == "need" && args[1] == "apply" && !needDryRun(args[2:]):
		return "need", args[1:2], runner.Shape(args[2:], 0), true
	case len(args) > 1 && args[0] == "rules" && (args[1] == "link" || args[1] == "apply" && !rulesDryRun(args[2:])):
		return "rules", args[1:2], runner.Shape(args[2:], 0), true
	case len(args) > 1 && args[0] == "link" && args[1] == "add":
		return "link", args[1:2], runner.Shape(args[2:], 1), true
	case len(args) > 1 && args[0] == "link" && args[1] == "apply" && !linkDryRun(args[2:]):
		return "link", args[1:2], runner.Shape(args[2:], 0), true
	case len(args) > 1 && args[0] == "skill" && args[1] == "add":
		return "skill", args[1:2], runner.Shape(args[2:], 0), true
	case len(args) > 1 && args[0] == "skill" && args[1] == "remove":
		return "skill", args[1:2], runner.Shape(args[2:], 1), true
	case len(args) > 1 && args[0] == "skill" && args[1] == "bundled" && !skillDryRun(args[2:]):
		return "skill", args[1:2], runner.Shape(args[2:], 0), true
	case len(args) > 1 && args[0] == "skill" && args[1] == "apply" && !skillDryRun(args[2:]):
		return "skill", args[1:2], runner.Shape(args[2:], 0), true
	case len(args) > 1 && args[0] == "workdir" && args[1] == "init":
		return "workdir", args[1:2], runner.Shape(args[2:], 1), true
	case len(args) > 1 && args[0] == "workdir" && args[1] == "apply" && !workdirDryRun(args[2:]):
		return "workdir", args[1:2], runner.Shape(args[2:], 0), true
	case len(args) > 2 && args[0] == "setting" && args[1] == "set":
		if _, ok := setting.Lookup(args[2]); ok {
			return "setting", args[1:3], runner.Shape(args[3:], len(args)-3), true
		}
		return "setting", args[1:2], runner.Shape(args[2:], len(args)-2), true
	case len(args) > 1 && args[0] == "setting" && args[1] == "apply" && !settingDryRun(args[2:]):
		return "setting", args[1:2], runner.Shape(args[2:], 0), true
	case len(args) > 1 && args[0] == "plugin" && args[1] == "apply" && !pluginDryRun(args[2:]):
		return "plugin", args[1:2], runner.Shape(args[2:], 0), true
	case len(args) > 1 && args[0] == "rebuild" && (args[1] == "note" || args[1] == "skip" || args[1] == "forget"):
		return "rebuild", args[1:2], runner.Shape(args[2:], 1), true
	case len(args) > 1 && args[0] == "orca" && args[1] == "apply" && !orcaDryRun(args[2:]):
		return "orca", args[1:2], runner.Shape(args[2:], 0), true
	case len(args) > 1 && args[0] == "key" && (args[1] == "new" || args[1] == "authorize") && !keyDryRun(args[2:]):
		return "key", args[1:2], runner.Shape(args[2:], 1), true
	case len(args) > 1 && args[0] == "repo" && args[1] == "apply" && !repoDryRun(args[2:]):
		return "repo", args[1:2], runner.Shape(args[2:], 0), true
	case len(args) > 1 && args[0] == "review" && args[1] == "round":
		return "review", args[1:2], runner.Shape(args[2:], len(args)-2), true
	case len(args) > 1 && args[0] == "project" && args[1] == "adopt" && !projectDryRun(args[2:]):
		return "project", args[1:2], runner.Shape(args[2:], 1), true
	case len(args) > 1 && args[0] == "tool" && args[1] == "new":
		return "tool", args[1:2], runner.Shape(args[2:], 1), true
	case len(args) > 0 && args[0] == "adopt":
		return args[0], nil, runner.Shape(args[1:], 0), true
	case len(args) > 0 && args[0] == "pack":
		return args[0], nil, runner.Shape(args[1:], 0), true
	case len(args) > 0 && args[0] == "unpack" && !unpackDryRun(args[1:]):
		return args[0], nil, runner.Shape(args[1:], 1), true
	case len(args) > 0 && args[0] == "init":
		return args[0], nil, runner.Shape(args[1:], 1), true
	case len(args) > 0 && args[0] == "done":
		return args[0], nil, runner.Shape(args[1:], 1), true
	}
	return "", nil, nil, false
}

// logged runs a built-in write and appends its line, with the outcome's changes.
func logged(tool string, words, shape []string, do func() response) response {
	log, err := runner.OpenLog()
	if err != nil {
		return response{Error: &cliError{"log_error", err.Error()}}
	}
	result := do()
	changes, _ := json.Marshal(result.Changes)
	if err := log.Append(tool, words, shape, result.exit(), changes); err != nil {
		return response{Error: &cliError{"log_error", "the command ran, but " + err.Error()}}
	}
	return result
}

// logTool prints the last 20 lines of the log; log takes no other words.
func logTool(args []string) response {
	if len(args) == 1 {
		entries, err := runner.Recent(20)
		if err != nil {
			return response{Error: &cliError{"state_error", err.Error()}}
		}
		return response{Log: entries}
	}
	return noArguments()
}
