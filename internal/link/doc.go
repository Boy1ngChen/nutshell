// =============================================================================
// link: keeps the other links in HOME that point into a source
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
//	┌──────────────────────────────────────────────────────────────────────┐
//	│ 1. contract: register, discover, cards, runner + log, state          │
//	└──────────────────────────────────────────────────────────────────────┘
//	     │ (3) `apply --dry-run` or `apply`, the section on stdin
//	     ▼                                         ▲ (4) outcome JSON:
//	┌─ 2. tools ───────────────────────────────────┴───────────────────────┐
//	│                                                                      │
//	│  built in: scout                                                     │
//	│            need                                                      │
//	│            rules                                                     │
//	│            link  ◄── you are here                                    │
//	│            skill                                                     │
//	│            workdir                                                   │
//	│            setting                                                   │
//	│            plugin                                                    │
//	│            review                                                    │
//	│            project                                                   │
//	│            orca                                                      │
//	│            rebuild                                                   │
//	│            repo                                                      │
//	│            secret                                                    │
//	│            key                                                       │
//	│            pack, unpack                                              │
//	│  external: nutshell-<name> in registered tools sources               │
//	│                                                                      │
//	│  `link add <dest> --source S --path P`, `link apply [--dry-run]`     │
//	│  (section on stdin): ~/dest ──► an absolute link to S's file or      │
//	│  folder P; anything else in place ──► conflict, or with --replace    │
//	│  moved to a backup, then linked                                      │
//	│  `link export`, `link list`: the managed links no other tool owns    │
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
// This package is the built-in link tool, for links that are the user's own
// convention rather than a known agent path, such as a folder of scripts
// linked into ~/.config. Each entry of its section is a destination in HOME,
// written ~/..., and a file or folder in a registered content source; apply
// makes each one an absolute link through package ensure, so a right link
// stays, a missing one is made, anything else in place is a conflict, and
// --replace moves it to a backup first. A source that is not registered
// blocks the whole section; a missing file or folder, one that leads out of
// its source through a link, a destination its own source is reached
// through, a destination inside a registered source (behind an earlier link,
// say) and a destination where a registered source lies are failures, so
// link never writes into a source or moves one away. Path "." is the whole
// source. Links that are right after apply are recorded in managed.json.
//
// Export and list read managed.json, which adopt, rules, link, skill and
// orca all write, and keep the links no other tool owns (the rules tool's
// three rule files, the skill tool's entries of the skill folders and the
// orca tool's SOUL.md in each bot home are left out); link add refuses
// those places too. Export takes only those that still point at their
// target in a registered source (a relative link counts from the folder it
// is in), so an installation adopt has recorded exports as it stands; list
// shows every one with its state: linked, missing, or changed when
// something else is in its place.
//
// Intuition: the address book. Each entry says which door in the house leads
// to which room in the library; link puts the doors in, and reading the book
// back gives the same entries on the next house.
//
// Reading order: Entry, Section, Check, owner, Apply, mine, Export, List;
// Dest, the ~/... form of a path, is in package ensure.
package link
