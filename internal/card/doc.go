// =============================================================================
// card: read a tool's name card and find tools in the directories passed to tools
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
//	│  adopt: links in agent folders ──► registered checkouts, managed.json│
//	│     │                                                                │
//	│     ▼                                                                │
//	│  register ────────────► discover ──► card cache  ◄── you are here    │
//	│  named sources:         list files   path, size and mtime            │
//	│  tool dirs, content         │        on a miss, run `describe`       │
//	│                             │        only on nutshell-<name>         │
//	│                             │                                        │
//	│                             ▼ cards                                  │
//	│  runner + log: call one declared tool command, append each write     │
//	│  to log.jsonl          envelope: every output is one JSON object     │
//	│  state: $XDG_STATE_HOME/nutshell/cache/                              │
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
// builtins holds the cards of the tools compiled in.
// This package lists every executable. For nutshell-<name>, it reuses the
// last valid Card if the path, size and modification time still match.
// Otherwise it runs `describe` and saves a successful answer. A failure,
// timeout or invalid answer appears beside the tool and is never cached.
// Find reads the card of one nutshell-<name> the same way, for the runner,
// only when the folder lists exactly that name.
//
// The convention for an external tool is loose: answer `describe` with a card,
// implement the commands it declares, and print one JSON object from each,
// and nutshell can discover, register and run it. nutshell logs the changes
// a tool reports as they are, so a tool should name keys and paths there, not
// secret values; this is advice, not a check.
//
// Intuition: a camp noticeboard. Every crew member who wants to be called
// pins a name card (`describe`): name, what they do, whether they only look
// or also change things. Anyone without a card is listed by name and never
// woken up.
//
// Reading order: Card, Command, builtins, Scan, Find, executable,
// cachedDescribe, cachePath, describe, then cacheEntry.save.
package card
