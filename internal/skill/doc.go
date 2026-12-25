// =============================================================================
// skill: links skill folders into the agents' skill folders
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
//	│            skill  ◄── you are here                                   │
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
//	│  `skill add --source S --path P`, `skill apply [--dry-run]`: S's     │
//	│  folder P ──► <P's name> in ~/.claude/skills/, ~/.agents/skills/     │
//	│  and ~/.gemini/config/skills/; anything else in place ──► conflict,  │
//	│  or with --replace moved to a backup, then linked                    │
//	│  `skill remove <name>`: only links skill added or adopt recorded     │
//	│  `skill export`, `skill list`: the managed skill links               │
//	│  `skill bundled`: the skills inside nutshell ──► data folder ──►     │
//	│  every agent's skill folder; the user's own of that name stays       │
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
// This package is the built-in skill tool. A skill is a folder holding a
// SKILL.md in a registered content source and is named after that folder;
// apply makes it an absolute link, through package ensure, in
// ~/.claude/skills/ for Claude Code, ~/.agents/skills/ for Codex and
// ~/.gemini/config/skills/ for Antigravity. Conflicts, --replace, blocked
// and failures work as for rules and link; a folder without SKILL.md fails,
// a folder reached through its own link fails, a place where a registered
// source lies (a checkout cloned where the link goes) fails, and neither
// apply nor remove writes inside a registered source. Links that are right
// after apply are recorded in managed.json, and link leaves these places to
// skill.
//
// Remove takes down only a link this tool manages: recorded in managed.json,
// by skill or by adopt, and still pointing where it was recorded, into its
// registered source. Every place is judged before any link goes. Anything
// else in a place, such as a real folder of synced skills or a link made by
// hand, is a conflict and stays; a recorded link that is already gone is
// forgotten; when two folders are one (one linked to the other), the shared
// link goes once and both records are forgotten.
//
// Export and list read the managed links in the skill folders. Export gives
// each skill folder once, from a link that still points at a folder of the
// same name holding a SKILL.md in a registered source; when one name leads
// to several folders it gives each, and apply refuses that section until one
// entry per name is left. List shows every link with its state: linked,
// missing, or changed when something else is in its place.
//
// Bundled installs the skills shipped inside the binary, nutshell and
// nutshell-make-tool: each is written to
// $XDG_DATA_HOME/nutshell/skills/<name>/ when its content differs (so a new
// version refreshes it) and linked into the same three skill folders. These
// links are recorded with source (nutshell), a name no registered source can
// have, and left out of list and export. A data folder or SKILL.md the user
// replaced with a link is theirs and is not written. A folder or link of the
// user's own with the same name stays and is reported as kept; only a link
// Bundled recorded, still pointing where it was recorded at an older data
// folder, is moved to the current one, so a registered source is never moved
// or written into. A section with bundled set, as export always writes it,
// asks apply for the same after its own skills (WithBundled).
//
// Intuition: the coat check. skill hangs each skill on every agent's rack
// and writes a ticket for it; it hands back only coats it holds a ticket
// for, and a coat someone hung there themselves stays where it is.
//
// Reading order: Entry, Section, Owns, Name, Check, Apply, Remove, managedBy,
// Export, List, Bundled, Outcome.WithBundled.
package skill
