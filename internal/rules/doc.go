// =============================================================================
// rules: links every agent's rule file to one shared file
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
//	│            rules  ◄── you are here                                   │
//	│            link                                                      │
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
//	│  `rules link --source S --path P --agents claude,codex,agy`,         │
//	│  `rules apply [--dry-run]` (section on stdin): each agent's rule     │
//	│  file ──► an absolute link to S's file P; anything else in place ──► │
//	│  conflict, or with --replace moved to a backup, then linked          │
//	│  `rules export`: the file the first linked agent uses, for all three │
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
// This package is the built-in rules tool. Claude, Codex and AGY each read
// one rule file in a fixed place (~/.claude/CLAUDE.md, ~/.codex/AGENTS.md,
// ~/.gemini/config/GEMINI.md); rules makes each of them a symlink to the same
// file inside a registered content source, so editing that file changes what
// every agent reads. A source that is not registered is blocked on register;
// a source without a regular file there, a file that leads out of its
// source through a link, a rule file that is the source file or a link on
// the way to it, and a rule file inside a registered source (its agent
// folder being a link into one) are failures. Links are absolute and are recorded in
// managed.json, like the links adopt finds; check without a manifest asks
// rules-agree about the agents whose rule files are recorded there.
//
// A rule file that is already the right link is left alone. Anything else in
// its place (a regular file, a folder, a link elsewhere) is a conflict that
// names what is there and what was wanted, and is not touched. With --replace
// it is first moved, as it is, to
// $XDG_STATE_HOME/nutshell/backups/<date>/<path under HOME>, with .1, .2 added
// when that name is taken, never over an earlier backup; if the move fails,
// the file stays as it is.
//
// Every agent shares one file, so export takes the file of the first agent,
// in the order claude, codex, agy, that links into a registered content
// source, and lists all three agents whatever their state; applying it on the
// old machine shows each agent not yet linked to that file as a conflict.
// With no such link, the section has no source and applying it does nothing.
//
// Intuition: the noticeboard. Every crew quarters gets a pointer to the one
// board in the mess, not its own copy; a notice already pinned where the
// pointer goes is taken down and filed, never thrown away, and only when
// asked.
//
// Reading order: Section, Check, Export, Apply; making each link and its
// backup is package ensure.
package rules
