// =============================================================================
// register: the named sources nutshell knows, kept in register.json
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
//	│  adopt: links in agent folders ──► `register` each checkout found    │
//	│     │                                                                │
//	│     ▼                                                                │
//	│  register  ◄── you are here                                          │
//	│  `register <name>` ──► register.json ◄── `unregister <name>`         │
//	│  refuses a git URL     {name, kind: tools | content, git, path}      │
//	│  with credentials        ▲    │                                      │
//	│  `register apply --root R`    ├──► `register export`: the manifest   │
//	│  reads the section on stdin,  │    section {name, kind, git},        │
//	│  clones each missing git      │    no paths                          │
//	│  source to R/<name> and       │                                      │
//	│  registers it; outcome:       │                                      │
//	│  unchanged, changed, pending, │                                      │
//	│  conflict or failed           ▼ paths of kind tools; one that        │
//	│                               │ cannot be read is listed as          │
//	│                               │ skipped, not fatal                   │
//	│                               ▼                                      │
//	│  discover ──► card cache: run `describe` only on nutshell-<name>     │
//	│                    │                                                 │
//	│                    ▼ cards                                           │
//	│  runner + log: call one declared tool command, append each write     │
//	│  to log.jsonl          envelope: every output is one JSON object     │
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
// This package reads and writes register.json. A source is a name, a kind
// (tools: a directory scanned for tools; content: files other tools point at),
// an optional git URL and the absolute path where it lives on this machine.
// Registering the same source twice changes nothing; the same name with other
// values is a conflict until the agent unregisters it.
//
// The register is also a level-2 tool. export writes its manifest section,
// the content sources' names, kinds and git URLs without paths (a git URL
// that is a local path is left out too, and tools sources, which move as
// rebuild notes, are left out entirely), so the section works on a machine
// with another user name and checkout location. apply reads that section on
// stdin and brings each source to R/<name>, where R is the root given once and
// recorded (default ~/src; a given root other than the recorded one is a
// change): a folder already there is registered, a missing git
// source is cloned (into a hidden folder renamed into place once checkout has
// succeeded) after `git ls-remote` shows it can be read, and a source
// without a git URL must come in the move package. A source already
// registered with the same kind and git URL at a folder that exists counts as
// there, wherever that is: init registers its setup folder so, and adopt the
// checkouts it finds. git never prompts: a login
// or an unknown SSH host key it would need becomes a pending entry that apply
// checks again next time. A dry run, which plan uses, checks access the same
// way but clones, registers and records nothing. Requires names git only for
// a section with a git URL.
//
// Intuition: the base's address book. Each entry says who a source is, what
// kind it is and where it lives; discovery opens only the tools entries, and an
// entry whose address is empty is reported, not a reason to stop. A phone
// number with a password written in it is never copied into the book. On a new
// base, apply goes down the copied book and fetches each crew member whose
// address can be reached, leaving a note for the ones behind a locked door.
//
// Reading order: Source, Add, HasCredentials, Remove, Load, save; then
// apply.go: Section, Outcome, Export, Root, Requires, Apply, Outcome.apply,
// clone; then
// git.go: GitCommand, GitFails.
package register
