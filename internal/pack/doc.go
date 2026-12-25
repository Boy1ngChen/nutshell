// =============================================================================
// pack: carries what the manifest only lists to the new machine in one file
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
//	│            pack, unpack  ◄── you are here                            │
//	│  external: nutshell-<name> in registered tools sources               │
//	│                                                                      │
//	│  `pack --manifest <f> --out <pkg>`: one tar.gz in nutshell-move/:    │
//	│  nutshell.json (its repo section fresh with --scan), one build per   │
//	│  platform in bin/, sources/<name> (no git URL), bots/<name> (what    │
//	│  orca apply copies), agent-work/<name>; credential files refuse a    │
//	│  source and are withheld elsewhere, as are links out of their folder │
//	│  `unpack <pkg> --root <R>`: each part where its section will look,   │
//	│  all or nothing: written, unchanged, or a conflict, never merged     │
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
// This package is the move package. Most of a workspace is made again
// on the new machine from the manifest; pack carries the rest, what the
// manifest only lists: the content sources that have no git URL, each
// bot's memory, skills and programs, and the agent-work folder with its
// notes and rebuild notes. It also carries nutshell itself, one build per
// platform, because the new machine needs a nutshell before it can read
// anything. The agent names the other platforms' builds; pack checks each
// is this nutshell for one platform by its Go build information and never
// builds anything.
//
// A file that may hold a secret by its name (package credfile), or a git
// config whose URL holds a credential, never travels: a source is the
// user's own content and travels whole, so it refuses the pack; in a bot
// home or the work folder the file is left out and listed. A link travels
// as a link when it lands inside its own folder, followed through the
// folder's other links as the kernel would (Inside, the one judge pack and
// unpack share); a link out would point at the old machine, so it is left
// out and listed.
//
// unpack puts each part where the walk on the new machine looks for it:
// the manifest and each source under the root, each bot under
// <root>/bots, the work folder where workdir apply will put it. A part is
// written only where nothing is; where exactly its files are, it is left;
// anything else is a conflict for the agent, never merged or replaced. The
// package is read twice: first checked whole, each file only hashed (only
// files, folders and links, each in its part, none climbing out), then
// streamed into the places, so nothing is ever written outside a part's
// place or through one of its links, and a large package needs no more
// memory than a small one.
//
// Intuition: the removal van's packing list. Each box is labelled with the
// room it goes to, the movers take only what is on the list, and what
// stays behind is written down, never quietly left; at the new house a box
// goes into an empty room, never on top of what is already there.
//
// Reading order: Pack, walk, credentialURL, binaries, write, link.go
// (Inside, resolve), unpack.go (Read, Unpack, differs, place).
package pack
