// =============================================================================
// ensure: makes one link, the way every link tool needs it made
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
//	│  shared:   ensure  ◄── you are here                                  │
//	│            cfgfile                                                   │
//	│            credfile                                                  │
//	│  external: nutshell-<name> in registered tools sources               │
//	│                                                                      │
//	│  ensure.Link(link, target): right link ──► left alone; nothing       │
//	│  ──► linked; anything else ──► conflict, or with replace moved to    │
//	│  backups/<date>/ first; Inside, Through: where a target really is    │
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
// This package holds what every tool that makes links in HOME shares: the
// rules, link, skill and orca tools. Link leaves a link that already points
// at its target alone, makes a missing one (creating its folder) as an
// absolute link, and leaves anything else in place as a conflict; with
// replace it first moves that entry, as it is, to
// $XDG_STATE_HOME/nutshell/backups/<date>/<path under HOME>, adding .1, .2
// when the name is taken; Reserve claims that name, and package cfgfile uses
// it for the copies it keeps of config files. Backup is that move on its
// own, which bot uses before it replaces a copied file. A dry run reports
// the same and changes nothing. Dest writes a path as ~/... when it lies
// inside HOME.
//
// Inside tells whether a target is really in a registered content source and
// by what relative path; Through tells whether a target is reached through
// the link about to be replaced, which would make the link point at itself;
// InSource tells whether the folder a link would be written in lies inside a
// registered source (behind another link, say), so no tool writes into a
// source; Holds tells whether a registered source lies at a link's place, so
// replacing it would move that source away.
//
// Intuition: the locksmith's kit. Each tool decides which doors it wants;
// the kit fits the lock the same way every time, and a lock already in the
// door is taken out and kept, never thrown away.
//
// Reading order: Result, Link, Backup, Reserve, claim, Inside, Through,
// InSource, Holds, Dest, Home.
package ensure
