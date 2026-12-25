// =============================================================================
// orca: moves Orca bots, their chats, items and automations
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
//	│            orca  ◄── you are here                                    │
//	│            rebuild                                                   │
//	│            repo                                                      │
//	│            secret                                                    │
//	│            key                                                       │
//	│            pack, unpack                                              │
//	│  external: nutshell-<name> in registered tools sources               │
//	│                                                                      │
//	│  `orca export`: the bot homes (package bot), then through            │
//	│  $ORCA_CLI_COMMAND bot list, bot item list --all (each page),        │
//	│  automations list, bot chats ──► this computer's bots, their open and│
//	│  closed items, every automation and the chats automations run in; a  │
//	│  field that may hold a credential ──► left out, named in             │
//	│  withheld_text; no $ORCA_CLI_COMMAND ──► homes only, with not_asked; │
//	│  Orca failing ──► the export fails, never an empty snapshot          │
//	│  `orca apply [--dry-run] [--replace]`: the bot homes restored        │
//	│  (package bot), closed items archived, then through                  │
//	│  $ORCA_CLI_COMMAND, from each bot's own chat: bot checked, agent set,│
//	│  chats found or opened, open items added, automations recreated      │
//	│  switched off ──► old and new ids in orca.json; what apply does not  │
//	│  do ──► a manual pending entry saying why                            │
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
// This package is the built-in orca tool, which moves Orca bots. It first
// carries each bot's home as files (package bot: SOUL.md linked from its
// source, memory, skills and tools copied once), then Orca's own work,
// which lives in no file nutshell carries: a bot's items (deliverables and
// decisions it tracks for its owner, each with a status), its chats, and
// automations (prompts Orca runs for a bot on a schedule, on an event, or
// once as a wait). Export asks Orca for them with its own list commands,
// through the CLI $ORCA_CLI_COMMAND names (an orca on PATH may be another
// program), and writes a snapshot into the manifest; it changes nothing in
// Orca.
//
// Apply rebuilds that work with Orca's own commands once the user created
// each bot in Orca. It checks the bot Orca lists against the id in the home
// Orca made, sets the agent, finds or opens the chats automations run in,
// adds the open items and recreates the automations, all switched off,
// with the new chat, item numbers and home paths in them. An item belongs
// to the bot whose chat adds it, so items, and the automations that wait
// for them, are written only when apply runs in that bot's chat. Each
// thing apply creates is recorded at once in nutshell's orca.json, old id
// against new, so a run that stops halfway resumes and a second run
// creates nothing; a recorded thing Orca no longer lists is reported as
// gone, never recreated.
//
// The tool decides nothing for the agent. Export carries every open item
// and every automation with the facts to judge them by, and the agent may
// delete entries before packing. What apply cannot do faithfully is a
// manual pending entry saying why: switching an automation on, model and
// effort, text withheld as a possible credential, a bot on a paired
// computer, an event trigger, a wait whose deadline passed. A failing Orca
// fails the export, because an empty snapshot would silently drop the
// work; with no $ORCA_CLI_COMMAND the homes are still exported and
// restored, and the section says Orca was not asked.
//
// Intuition: the movers' inventory list. Before the move someone writes
// down every open job on the noticeboard and every alarm on the timer,
// without touching them; after the move the movers pin each job up again
// and set each alarm, switched off, ticking the list as they go, and leave
// a note for what only the family can do.
//
// Reading order: Section, Item, Automation, Export, ask, check, Apply; then
// mover (move.go), archive, automations, prompt and links; package bot for
// the homes.
package orca
