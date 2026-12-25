// =============================================================================
// manifest: the manifest, and each section's state as plan shows it
// =============================================================================
//
//	┌──────────────────────────────────────────────────────────────────────┐
//	│ the agent (Claude, Codex, AGY): runs one nutshell command at a time  │
//	└──────────────────────────────────────────────────────────────────────┘
//	     │ (1) `nutshell plan --manifest`          ▲ (6) states: done,
//	     │ (5) `nutshell <tool> apply --manifest`  │     to-do, pending,
//	     ▼                                         │     conflict, blocked
//	┌──────────────────────────────────────────────────────────────────────┐
//	│                                                                      │
//	│  3. the agent's view  ◄── you are here                               │
//	│                                                                      │
//	│  nutshell.json: {"nutshell": 1, "sections": [{tool, section}, ...]}  │
//	│    Load ── each tool once, built-in tools only; any other tool is    │
//	│            refused with "write a rebuild note for it instead"        │
//	│    Deps ── needs from the tool's card, requires from its section     │
//	│    Walk ── for each section, the one place its state comes from:     │
//	│            Blockers (needs not done, need) or else                   │
//	│            DryRun ──► Filter (done ids) ──► State                    │
//	│    Order, Programs ── export's order; what need installs             │
//	│    Done, MarkDone ── $XDG_STATE_HOME/nutshell/done.json              │
//	│                                                                      │
//	└──────────────────────────────────────────────────────────────────────┘
//	     │ (2) "which tool owns this section?"
//	     ▼
//	┌──────────────────────────────────────────────────────────────────────┐
//	│ 1. contract: register, discover, cards, runner + log, state          │
//	└──────────────────────────────────────────────────────────────────────┘
//	     │ (3) `apply --dry-run` or `apply`, the section on stdin
//	     ▼                                         ▲ (4) outcome JSON
//	┌──────────────────────────────────────────────────────────────────────┐
//	│ 2. tools: the built-in level-2 tools only (need, register, rules,    │
//	│    link, skill, workdir, setting, plugin, orca, rebuild)             │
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
// This package is the agent's view. A manifest is an ordered list of
// sections, one per built-in tool (the user's own tools travel as rebuild
// notes, not as sections); a tool's needs come from the binary and its
// requires from the section itself (plugin needs codex only for Codex
// entries), so trimming a section trims what it waits for, and need
// installs its own programs plus every program another section requires.
// There is no progress file: Walk derives each section's state every time,
// in one place. A section is blocked, and not dry-run, when a section it
// needs is not done or a program it requires is missing; otherwise its dry
// run decides, after the manual pending entries the agent marked done are
// taken out: failed, blocked by the tool, conflict, to-do when anything
// would change, pending when only someone else's step is left, else done. A
// section met again while its own needs are being worked out is in a cycle
// and counts as not done. The main command gives Walk the dry run, so the
// same derivation serves plan, done, and the check a real apply makes
// before the tool runs.
//
// Intuition: a site foreman's checklist. Each trade is ticked off only
// when an inspector finds nothing left to do; a trade waiting on another
// is not inspected at all, and the foreman does none of the work.
//
// Reading order: Manifest, Section, Load, Deps, Walk, Walk.Blockers,
// Walk.entry, State, Walk.Filter, Manual, Programs, Order, Done, MarkDone.
package manifest
