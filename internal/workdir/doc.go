// =============================================================================
// workdir: makes the agent-work folder next to the repositories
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
//	│            link                                                      │
//	│            skill                                                     │
//	│            workdir  ◄── you are here                                 │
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
//	│  `workdir init <path>`, `workdir apply [--dry-run]`: the folder      │
//	│  and its plans, handoff, projects, reports, notes, backups ──►       │
//	│  created when missing; what is there stays; a file in place ──►      │
//	│  conflict                                                            │
//	│  `workdir export`: {sibling_of, name} next to a source, else         │
//	│  {path: ~/...}                                                       │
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
// This package is the built-in workdir tool. The agent-work folder holds an
// agent's work material, plans, handoffs, notes, reports and backups, beside
// the repositories and never inside them. Apply creates the folder and its
// six folders when they are missing and leaves whatever is already there
// alone; it only ever creates folders, so it has nothing to replace and no
// --replace. A file in the place of one is a conflict and stays, and a
// folder inside a registered source fails, since no tool writes inside a
// source. After a real apply the folder is recorded in managed.json, where
// adopt records it too. Recording a folder that is not the recorded one is
// a change of its own, so a complete folder that unpack put in place shows
// as to-do in plan until apply records it, and check then passes.
//
// Export writes the recorded folder in a form a new machine can use. Next to
// a registered source it is {"sibling_of", "name"}, so when register apply
// clones that source under another root, apply puts the folder beside it
// there; otherwise it is ~/... in HOME. A folder outside HOME and next to no
// source has no such form, and init refuses it.
//
// Intuition: pitching camp beside the supply crate. Wherever the crate, the
// rules repository, is unloaded, the tent goes up next to it with the same
// six pockets; pockets already sewn keep what is in them, and a rock where a
// pocket should go is left for the agent to move.
//
// Reading order: Folders, Section, Check, Locate, Export, Apply, make.
package workdir
