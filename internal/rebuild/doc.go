// =============================================================================
// rebuild: keeps notes to rebuild a user's own tools on a new machine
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
//	│            rebuild  ◄── you are here                                 │
//	│            repo                                                      │
//	│            secret                                                    │
//	│            key                                                       │
//	│            pack, unpack                                              │
//	│  external: nutshell-<name> in registered tools sources               │
//	│                                                                      │
//	│  `rebuild scan`: names and places only ──► candidates (user units,   │
//	│  drop-ins, launchd agents, registered tools sources, ~/.local/bin,   │
//	│  the crontab, autostart), each noted, skipped or missing             │
//	│  `rebuild note|skip|forget` ──► notes and skip marks in nutshell's   │
//	│  state (a note: five fixed Markdown headings, shape checked only)    │
//	│  `rebuild export` ──► {notes, skips, missing}; `rebuild apply`:      │
//	│  each note or missing candidate ──► a manual pending entry; runs     │
//	│  and writes nothing                                                  │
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
// This package is the built-in rebuild tool. A user's own services and
// scripts come in endless shapes with their own paths, so they do not
// travel: an agent rebuilds them on the new machine from a rebuild note, a
// short Markdown prompt with five parts in a fixed order: what the user
// wants (their own words first, inference marked), the purpose, the
// end-to-end behaviour, how to verify it, and what a rewrite cannot recover
// (accounts and credentials by name, the user's choices, data to carry on).
// How it runs and what it needs are left to the rebuilding agent.
//
// The tool does three things and decides nothing. Scan lists candidates by
// directory listings and link targets, never reading a file (the crontab's
// lines are only counted). Note, skip and forget keep notes and skip marks
// in nutshell's state, rebuild/<name>.md and rebuild/rebuild.json; a note's
// shape is checked, its content is not, and lines with credential words are
// reported, not refused. Export copies the notes and marks into the
// manifest with every candidate that has neither; apply turns each note and
// each such candidate into a manual pending entry the agent clears with
// nutshell done, and installs, starts and writes nothing.
//
// Intuition: the recipe card. Before the move nobody packs the cooked
// dishes; someone writes down what the family likes, what each dish is for,
// how it should taste and how to tell it came out right, and the cook in the
// new kitchen makes it again with whatever pans are there.
//
// Reading order: Candidate, Scan, candidates, CheckShape, SaveNote,
// MarkSkipped, Forget, Export, Apply.
package rebuild
