// =============================================================================
// check: run every check and say whether the machine passes
// =============================================================================
//
//	┌──────────────────────────────────────────────────────────────────────┐
//	│ the agent (Claude, Codex, AGY): runs one nutshell command at a time  │
//	└──────────────────────────────────────────────────────────────────────┘
//	     │ (1) `nutshell check [--manifest]`       ▲ (6) {"ok", "checks"},
//	     │     `nutshell exam --manifest`          │     exam adds plan's
//	     ▼                                         │     "sections"
//	┌──────────────────────────────────────────────────────────────────────┐
//	│                                                                      │
//	│  3. the agent's view  ◄── you are here                               │
//	│                                                                      │
//	│  Tool ── a check card: built in (no path) or nutshell-<name>         │
//	│  Run ── one run per way the card can be called:                      │
//	│           []         once                                            │
//	│           --repo     once per repository                             │
//	│           --agents   once, the manifest's or the linked agents       │
//	│         a run that cannot start, exits non-zero, prints no           │
//	│         {"ok", "applicable", "findings"} or runs past Timeout        │
//	│         becomes a finding against the check, never left out          │
//	│  OK ── the one verdict: every run passed or did not apply            │
//	│  RulesAgree, NoAIMaterial, SkillsInPlace, AgentWorkInPlace ── the    │
//	│         four built-in checks, which together prove the standard's    │
//	│         files                                                        │
//	│                                                                      │
//	└──────────────────────────────────────────────────────────────────────┘
//	     │ (2) "which checks are there?"
//	     ▼
//	┌──────────────────────────────────────────────────────────────────────┐
//	│ 1. contract: register, discover, cards, runner + log, state          │
//	└──────────────────────────────────────────────────────────────────────┘
//	     │ (3) run each check with only the arguments its card declares
//	     ▼                                         ▲ (4) result JSON
//	┌──────────────────────────────────────────────────────────────────────┐
//	│ 2. tools: rules-agree, no-ai-material, skills-in-place,              │
//	│    agent-work-in-place (built in); kind: check nutshell-<name> in    │
//	│    registered tools sources                                          │
//	└──────────────────────────────────────────────────────────────────────┘
//	     │ (5) read links, folders, git's list of tracked files, whatever
//	     ▼     the check looks at; never write
//	┌──────────────────────────────────────────────────────────────────────┐
//	│ the machine                                                          │
//	└──────────────────────────────────────────────────────────────────────┘
//
// Data flow, numbered as above:
//
//	(1) the agent asks whether the machine is in order.
//	(2) the main command lists the check cards: the built-in ones, then
//	    each registered tools source's.
//	(3) Run calls each check once per way its card declares.
//	(4) each run prints whether it passed, whether it applied, and what
//	    to fix.
//	(5) checks only read the machine.
//	(6) the agent reads ok and the findings; exam also lists each
//	    manifest section's state, worked out by plan.
//
// What each layer does:
//  1. contract: the promises every tool keeps (JSON out, a name card, a
//     dry run that writes nothing) and the plumbing that finds and calls
//     tools and logs what they changed.
//  2. tools: one kind of thing per tool; a check is a tool whose card says
//     kind: check and which only reads.
//  3. the agent's view: what the manifest asks for versus what the
//     machine has, shown to the agent; it never walks the list itself.
//
// This package is the check half of the agent's view. One record is one
// run of one check with its arguments, and its result: ok, applicable, and
// findings that each say what is wrong, where and how to fix it. A run
// that tells nothing about the machine, because the check could not be
// called or did not answer in the contract's shape, is a failed run with a
// finding against the check itself, so a broken check can never look like
// a pass. OK is the only place the runs become one verdict. The main
// command decides what a check is given (repositories from --repo,
// agents from the manifest's rules section, or without a manifest the
// agents whose rule files nutshell manages) and, for exam, adds plan's
// sections: exam passes only when OK holds and every section is done
// except setting, plugin and need sections, which it lists without
// counting, so it reuses plan's derivation instead of judging the machine
// twice. In check and exam, no-ai-material applies only when the user turned
// on project.keep_ai_files_out; run on its own, it checks whatever the
// setting.
//
// Intuition: a vehicle inspection. Each inspector checks one thing and
// writes down what to repair; an inspector who never hands in a sheet
// fails the car too, and the car passes only when every sheet is clean.
//
// Reading order: Result, Finding, Report, Tool, Run, run, broken, OK,
// RulesAgree, NoAIMaterial, keptOut, aiMaterial, SkillsInPlace,
// AgentWorkInPlace.
package check
