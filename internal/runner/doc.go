// =============================================================================
// runner: call one tool command and log what it writes in log.jsonl
// =============================================================================
//
//	┌──────────────────────────────────────────────────────────────────────┐
//	│ the agent (Claude, Codex, AGY): runs one nutshell command at a time  │
//	└──────────────────────────────────────────────────────────────────────┘
//	     │ (1) `nutshell plan`                     ▲ (6) states: done,
//	     │ (5) `nutshell <tool> apply --manifest`  │     to-do, pending,
//	     ▼                                         │     conflict, blocked
//	┌──────────────────────────────────────────────────────────────────────┐
//	│ 3. the agent's view: manifest, export, plan, done, check, exam       │
//	└──────────────────────────────────────────────────────────────────────┘
//	     │ (2) "which tool owns this section?"
//	     ▼
//	┌─ 1. contract ────────────────────────────────────────────────────────┐
//	│                                                                      │
//	│  adopt ──► register ──► discover ──► card cache ──► cards            │
//	│                                                       │              │
//	│                                                       ▼              │
//	│  runner + log  ◄── you are here                                      │
//	│  `nutshell <name> <command> [args]`: find nutshell-<name> in a       │
//	│  registered tools source and match the longest declared command;     │
//	│  an undeclared command never runs                                    │
//	│     │ effect read                 │ effect write or delete           │
//	│     ▼                             ▼                                  │
//	│  run it; its JSON and exit     open log.jsonl first, run it, append  │
//	│  code pass through             {time, tool, command, args shape,     │
//	│                                exit, changes}, also when it fails    │
//	│  built-in writes (register, register apply, unregister, adopt)       │
//	│  append the same line          `nutshell log`: the last 20 lines     │
//	│  envelope: every output is one JSON object                           │
//	│  state: $XDG_STATE_HOME/nutshell/: register.json, root.json,         │
//	│         managed.json, settings.json, log.jsonl, cache/               │
//	└──────────────────────────────────────────────────────────────────────┘
//	     │ (3) `apply --dry-run` or `apply`, the section on stdin
//	     ▼                                         ▲ (4) outcome JSON:
//	┌──────────────────────────────────────────────┴───────────────────────┐
//	│ 2. tools: scout, need, rules, link, skill, workdir, setting,         │
//	│    plugin, review, project built in, more; externals                 │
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
// This package runs one command of an external tool and keeps log.jsonl. It
// runs only a command the tool's card declares, picking the longest match so
// `apply --dry-run` can be a read while `apply` writes. A write or delete opens
// the log before the tool starts, so a log that cannot be written stops the
// command, and appends one line afterwards, also when the tool fails. The line
// holds the shape of the arguments: the command's words from the card, flag
// names, and "…" for everything else (also a flag-shaped argument after "--",
// right after a flag given without "=", or in the source name slot of register
// and unregister). Any other argument that starts with "--" is kept as
// written, because the runner cannot tell it from a flag name.
// A child the tool leaves running holds its output for at most a second.
//
// The convention for an external tool is loose: answer `describe` with a card,
// implement the commands it declares, and print one JSON object from each,
// and nutshell can discover, register and run it. The log keeps the changes a
// tool reports as they are, so a tool should name keys and paths there, not
// secret values; this is advice, not a check.
//
// Intuition: the base's logbook by the door. Anyone who goes out to change
// something signs the book first and writes what they changed when they come
// back, even if the job went wrong; someone who only looks around does not
// sign. The book records which door and which tools were taken, not the
// combination of the lock; each person's own note on the job is copied as is.
//
// Reading order: Entry, Shape, Log, OpenLog, Log.Append, Recent, Match, Run.
package runner
