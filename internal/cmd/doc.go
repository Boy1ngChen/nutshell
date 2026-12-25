// =============================================================================
// cmd: the command line, from os.Args to one JSON object
// =============================================================================
//
//	┌──────────────────────────────────────────────────────────────────────┐
//	│ the agent (Claude, Codex, AGY): runs one nutshell command at a time  │
//	└──────────────────────────────────────────────────────────────────────┘
//	     │ (1) `nutshell plan`                     ▲ (6) states: done,
//	     │ (5) `nutshell <tool> apply --manifest`  │     to-do, pending,
//	     ▼                                         │     conflict, blocked
//	┌──────────────────────────────────────────────────────────────────────┐
//	│ 3. the agent's view: manifest, export, plan, done, check, exam,      │
//	│    tool new, init                                                    │
//	└──────────────────────────────────────────────────────────────────────┘
//	     │ (2) "which tool owns this section?"
//	     ▼
//	┌─ 1. contract ────────────────────────────────────────────────────────┐
//	│                                                                      │
//	│ main.go ──► Main(args, skills)  ◄── you are here: internal/cmd       │
//	│               │ NUTSHELL_ASKPASS=1: be ssh's password prompt instead │
//	│               ▼                                                      │
//	│ run: `<tool> apply --manifest <file>` puts the tool's section on     │
//	│      stdin, or refuses a blocked one before it runs (walk.go)        │
//	│               │                                                      │
//	│               ▼                                                      │
//	│ command: the switch; each built-in's handler is in its               │
//	│          <command>cmd.go; any other name goes to runTool, which      │
//	│          runs nutshell-<name> through runner (toolscmd.go)           │
//	│               │ a built-in write runs inside logged, which adds      │
//	│               ▼ its line to log.jsonl (logcmd.go)                    │
//	│ response.go: one JSON object on stdout; exit 1 failed, 3 conflict,   │
//	│              4 blocked; an external tool's output and exit as is     │
//	│ register, cards, runner + log: their own packages                    │
//	└──────────────────────────────────────────────────────────────────────┘
//	     │ (3) `apply --dry-run` or `apply`, the section on stdin
//	     ▼                                         ▲ (4) outcome JSON:
//	┌──────────────────────────────────────────────┴───────────────────────┐
//	│ 2. tools: scout, need, rules, link, skill, workdir, setting,         │
//	│    plugin, review, project, orca, rebuild, repo, secret, key,        │
//	│    pack, unpack built in; nutshell-<name> externals                  │
//	└──────────────────────────────────────────────────────────────────────┘
//	     │ (7) read or change links, config files, git, installers
//	     ▼
//	┌──────────────────────────────────────────────────────────────────────┐
//	│ the machine                                                          │
//	└──────────────────────────────────────────────────────────────────────┘
//
// Data flow, numbered as above:
//
//	(1) the agent asks where things stand.
//	(2) the view looks up each section's tool through the contract.
//	(3) the runner calls that one tool, a dry run for plan, a real apply
//	    when the agent asks for it.
//	(4) the tool answers with an outcome: unchanged, changed, pending,
//	    conflict, blocked or failed.
//	(5) the agent picks one section and applies it.
//	(6) plan reports every section's state; the agent runs plan again.
//	(7) only tools touch the machine; the view and the contract never do,
//	    except nutshell's own state folder.
//
// What each layer does:
//  1. contract: the promises every tool keeps (JSON out, a name card, a
//     dry run that writes nothing) and the plumbing that finds and calls
//     tools and logs what they changed.
//  2. tools: one kind of thing per tool (rule links, skills, settings,
//     plugins, repositories, keys), each answering in the contract's JSON.
//  3. the agent's view: what the manifest asks for versus what the
//     machine has, shown to the agent; it never walks the list itself.
//
// This package is the one door from the command line to every command, of
// every layer. The root main.go calls Main with the arguments and the skills
// compiled into the binary. run resets cfgfile for the new command, turns
// `<tool> apply --manifest <file>` into that tool's own apply, logs a
// built-in write, hands the words to command, drops the pending entries
// marked done from an apply outcome, and prints the result: a built-in's
// response as one JSON object with its exit code, an external tool's output
// and exit code as they are. Each built-in command has one file,
// <command>cmd.go, holding its part of the help, its usage line, its flags,
// how a dry run is told apart (for the log) and its handler. Closely related
// commands share a file: registercmd.go also holds unregister, and
// checkcmd.go exam and the four built-in checks. Tests sit beside the code
// they test, as <command>cmd_test.go or, for a command with several,
// <command>cmd_<topic>_test.go; cmd_test.go and walk_test.go cover what all
// commands share.
//
// Intuition: the front desk of a workshop. Every request comes through one
// door; the desk writes in the logbook anything that will change the
// workshop, passes the request to the right bench (a built-in) or to a
// visiting craftsman (an external tool), and hands the answer back on the
// one standard form.
//
// Reading order: Main, run and command in cmd.go; response and exit in
// response.go; fromManifest and walk in walk.go; builtinWrite and logged in
// logcmd.go; helpFor in helpcmd.go; then any <command>cmd.go, such as
// rulescmd.go.
package cmd
