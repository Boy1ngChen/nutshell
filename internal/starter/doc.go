// =============================================================================
// starter: the setup folder and manifest init writes on a new machine
// =============================================================================
//
//	┌──────────────────────────────────────────────────────────────────────┐
//	│ the agent (Claude, Codex, AGY): runs one nutshell command at a time  │
//	└──────────────────────────────────────────────────────────────────────┘
//	     │ (1) `nutshell init <dir>`               ▲ (4) changed, the files
//	     │ (5) `nutshell plan --manifest           │     and the manifest's
//	     ▼      <dir>/nutshell.json`, the walk     │     path
//	┌──────────────────────────────────────────────────────────────────────┐
//	│                                                                      │
//	│  3. the agent's view  ◄── you are here                               │
//	│                                                                      │
//	│  Files ── embedded with go:embed, written as they are:               │
//	│    rules/global.md   generic starter rules every agent reads         │
//	│    README.md         what the folder holds, where work goes          │
//	│    nutshell.json     need git; register setup; rules for claude,     │
//	│                      codex, agy; review settings left null; the      │
//	│                      bundled skills; agent-work next to setup        │
//	│  Write ── the files plus an empty skills/ into an empty <dir>        │
//	│                                                                      │
//	└──────────────────────────────────────────────────────────────────────┘
//	     │ (2) register <dir> as the content source setup
//	     ▼
//	┌──────────────────────────────────────────────────────────────────────┐
//	│ 1. contract: register, discover, cards, runner + log, state          │
//	└──────────────────────────────────────────────────────────────────────┘
//	     │ (3) later, each section's apply, one at a time
//	     ▼
//	┌──────────────────────────────────────────────────────────────────────┐
//	│ 2. tools: need, register, rules, setting, skill, workdir             │
//	└──────────────────────────────────────────────────────────────────────┘
//
// Data flow, numbered as above:
//
//	(1) on a machine with no move package, the agent asks for a start.
//	(2) the main command checks that <dir> is empty and setup is free,
//	    has Write put the files there, and registers <dir> as setup.
//	(3) nothing is applied yet; the tools act only when the agent walks.
//	(4) the agent gets the paths, trims the manifest with what scout
//	    shows (an agent it will never install, say).
//	(5) the agent walks the manifest like any other: plan, apply one
//	    section, plan again, then exam.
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
// This package holds what a first machine starts from, the way cargo init
// holds a first project. The texts hold no person's, company's or machine's
// details; a content test guards that. The manifest is an ordinary one:
// setup is a local source with no git URL, which register counts as there
// because init registered it where it is; review.order is null, so setting
// reports it pending until the user picks the reviewers, and review then
// names each one's missing model and effort; the skill section asks for the
// bundled skills, as every export does.
//
// Intuition: a new notebook with the first page printed: how to use it,
// and a checklist of what to set up. Nothing is ticked off until someone
// works through it.
//
// Reading order: Files, Write, then files/nutshell.json.
package starter
