package cmd

import (
	"slices"
)

// The help is put together from one part per command, so nutshell <command>
// --help prints the same words the full help does.
const helpHead = `Use nutshell to set up, check and move an agent workspace.
This build supports nutshell version, scout, need, rules, link, skill, workdir, setting, plugin, review, project, orca, rebuild, repo, secret, key, pack, unpack, register, unregister, tools, tool, init, adopt, log, export, plan, done, check, exam, rules-agree, no-ai-material, skills-in-place, agent-work-in-place and --help (also nutshell help or no arguments).
Run nutshell <command> --help or -h, also after its command words (nutshell rules link --help), to print only that
command's part of this help; an external tool's commands are on its card in nutshell tools.`

const helpTail = `Each command prints one JSON object on stdout, never prompts (but for one password dialog per machine in
nutshell key) and is safe to re-run.
On error, read error.code and error.message and expect a nonzero exit.

The walk:
1. Run nutshell plan --manifest <file> to see each manifest section's state and command.
2. Pick one to-do section. Run its command (nutshell <tool> apply --manifest <file>) and read the result.
3. Run nutshell plan again. If the section is still to-do, stop and investigate.

A done section needs no work. For pending entries, complete the requested action.
Run nutshell done <id> only for manual entries. Tools recheck logins and keys themselves.
A conflict leaves the existing entry untouched. Edit the manifest to keep it, or repeat apply
with --replace to move the entry to a backup before replacing it.
A manifest carries only nutshell's own tools; the user's own tools and services travel as rebuild
notes (nutshell rebuild) and are rebuilt on the new machine.
Choose each tool yourself.`

const help = helpHead + "\n" +
	versionHelp + "\n" +
	scoutHelp + "\n" +
	needHelp + "\n" +
	rulesHelp + "\n" +
	linkHelp + "\n" +
	skillHelp + "\n" +
	workdirHelp + "\n" +
	settingHelp + "\n" +
	pluginHelp + "\n" +
	orcaHelp + "\n" +
	rebuildHelp + "\n" +
	repoHelp + "\n" +
	secretHelp + "\n" +
	keyHelp + "\n" +
	packHelp + "\n" +
	unpackHelp + "\n" +
	reviewHelp + "\n" +
	projectHelp + "\n" +
	registerHelp + "\n" +
	adoptHelp + "\n" +
	toolsHelp + "\n" +
	toolHelp + "\n" +
	initHelp + "\n" +
	logHelp + "\n" +
	exportHelp + "\n" +
	planHelp + "\n" +
	doneHelp + "\n" +
	checkHelp + "\n" +
	examHelp + "\n" +
	builtinCheckHelp + "\n" +
	helpTail

// commandHelp is each command's part of the help, printed for --help or -h.
var commandHelp = map[string]string{
	"version": versionHelp, "scout": scoutHelp, "need": needHelp, "rules": rulesHelp, "link": linkHelp, "skill": skillHelp, "workdir": workdirHelp, "setting": settingHelp,
	"plugin": pluginHelp, "orca": orcaHelp, "rebuild": rebuildHelp, "repo": repoHelp, "secret": secretHelp, "key": keyHelp, "pack": packHelp, "unpack": unpackHelp, "review": reviewHelp, "project": projectHelp,
	"register": registerHelp, "unregister": registerHelp, "adopt": adoptHelp, "tools": toolsHelp, "tool": toolHelp, "init": initHelp, "log": logHelp,
	"export": exportHelp, "plan": planHelp, "done": doneHelp,
	"check": checkHelp, "exam": examHelp, "rules-agree": builtinCheckHelp, "no-ai-material": builtinCheckHelp,
	"skills-in-place": builtinCheckHelp, "agent-work-in-place": builtinCheckHelp,
}

// helpFor returns the part of the help for a built-in command asked with
// --help or -h anywhere after its name.
func helpFor(args []string) (string, bool) {
	if len(args) == 0 {
		return "", false
	}
	help, ok := commandHelp[args[0]]
	return help, ok && slices.ContainsFunc(args[1:], func(a string) bool { return a == "--help" || a == "-h" })
}

// helpTool prints the full help for help and --help, which take no other
// words.
func helpTool(args []string) response {
	if len(args) == 1 {
		return response{Help: help}
	}
	return noArguments()
}
