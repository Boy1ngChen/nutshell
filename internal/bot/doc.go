// =============================================================================
// bot: carries an Orca bot's home to a new machine as files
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
//	│            orca  ◄── you are here: its bot homes                     │
//	│            rebuild                                                   │
//	│            repo                                                      │
//	│            secret                                                    │
//	│            key                                                       │
//	│            pack, unpack                                              │
//	│  external: nutshell-<name> in registered tools sources               │
//	│                                                                      │
//	│  `orca export`: each home in ~/.orca/bots ──► name, home, soul (the  │
//	│  source file its SOUL.md links to), memory, skills, tools, the       │
//	│  credential files withheld, left_behind (Orca's files, Claude memory)│
//	│  `orca apply [--dry-run] [--replace]`, once Orca made the home (its  │
//	│  bot.json names the bot; until then pending orca:bot:<name>, checked │
//	│  by the tool): SOUL.md ──► absolute link; once per machine,          │
//	│  MEMORY.md, memory/, skills/, tools/ (never a __pycache__/) in       │
//	│  <root>/bots/<name> ──► copied into the home (same: left; different, │
//	│  Orca's own SOUL.md and MEMORY.md too: conflict, or with --replace   │
//	│  backed up, then copied) ──► restored in orca.json; Orca's bot.json, │
//	│  AGENTS.md and CLAUDE.md are never written; no Orca call             │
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
// This package is the bot homes part of the built-in orca tool (package orca
// runs it before Orca's items and automations). Orca keeps each bot's home
// in ~/.orca/bots/<name>/. Some of it Orca writes itself when the bot is
// created (AGENTS.md, CLAUDE.md, bot.json, the skills links, webhook
// records); the rest is the bot's own: SOUL.md, who the bot is; MEMORY.md
// and memory/, its notes; skills/, its skills; tools/, its programs (copied
// with the bot, not rebuilt). bot carries the bot's own part as files and
// leaves creating the bot to the user in Orca: until the home Orca made
// names the bot in its bot.json, the bot is one pending entry apply checks
// itself, and nothing is written there. It never runs Orca, reads its
// database or writes Orca's files.
//
// Export reads names, link targets and file names, never what a file holds.
// SOUL.md travels as a link: when the home's SOUL.md links into a
// registered content source, the section names that source file, and apply
// links the new home's SOUL.md to it, recorded in managed.json like a rule
// file; a SOUL.md in no source is left behind and listed. Memory, skills
// and tools travel in the move package, in the carried folder
// <root>/bots/<name>/, where <root> is the recorded root, else ~/src; apply
// copies each regular file that is not a credential file by name (package
// credfile) and lists the ones it withholds. A __pycache__ folder, Python's
// byte-code cache, is never listed or copied; Python writes it again on the
// first run. Claude Code's auto memory for the home stays behind and is
// listed, so the agent sees it.
//
// A home is restored only after Orca made it: the owner creates the bot in
// Orca first, Orca writes bot.json (naming the bot), AGENTS.md, CLAUDE.md
// and its own SOUL.md and MEMORY.md, and apply then puts the carried files
// in. Orca's SOUL.md and MEMORY.md are ordinary conflicts the agent clears
// with --replace; bot.json, AGENTS.md and CLAUDE.md are Orca's and never
// written. Placing the home before the bot exists does not work: Orca then
// makes the bot's home in another folder.
//
// orca.json holds one record per bot: its name, its home, and whether its
// memory, skills and tools were restored (package orca adds the Orca ids
// and its own records, which apply here keeps as they are). The record
// makes the home's SOUL.md the orca tool's, so link neither lists nor exports it, and once
// restored is set, apply never compares those files again: the bot edits
// them every turn, and its edits must never become conflicts or be rolled
// back. A bot whose carried folder lacks what the section asks for fails
// before anything is written for it, so a missing or misplaced copy is
// never marked restored. A file already in the home that differs is a
// conflict and stays; --replace moves it to a backup first.
//
// Intuition: the removal van. The movers bring the boxes the owner packed
// and set them in the new rooms, but only once the town hall (Orca) has
// handed the family the keys to the house; the furniture the town hall put
// in is moved aside only when the family says so (--replace), and once
// the family has moved in, the movers do not come back to rearrange.
//
// Reading order: Section, Bot, Export, inventory, Owns, Check, Apply,
// applier.apply, applier.copy, applier.keep.
package bot
