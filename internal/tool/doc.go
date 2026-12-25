// =============================================================================
// tool: write a new tool from a template, for the agent to finish
// =============================================================================
//
//	┌──────────────────────────────────────────────────────────────────────┐
//	│ the agent (Claude, Codex, AGY): runs one nutshell command at a time  │
//	└──────────────────────────────────────────────────────────────────────┘
//	     │ (1) `nutshell tool new <name>           ▲ (4) changed, the new
//	     │      --source <s> [--kind check]`       │     file and its card
//	     ▼                                         │
//	┌──────────────────────────────────────────────────────────────────────┐
//	│                                                                      │
//	│  3. the agent's view  ◄── you are here                               │
//	│                                                                      │
//	│  ValidName ── lowercase letters, digits, hyphens; main also refuses  │
//	│               the name of a built-in command                         │
//	│  Kind ── tool or check, the two templates                            │
//	│  New ── <source>/nutshell-<name>, created only if nothing is there,  │
//	│         executable; the one file nutshell writes inside a source     │
//	│                                                                      │
//	└──────────────────────────────────────────────────────────────────────┘
//	     │ (2) "where is source <s>?"; run describe on the new file
//	     ▼
//	┌──────────────────────────────────────────────────────────────────────┐
//	│ 1. contract: register, discover, cards, runner + log, state          │
//	└──────────────────────────────────────────────────────────────────────┘
//	     │ (3) `nutshell-<name> describe`          ▲ its card
//	     ▼                                         │
//	┌──────────────────────────────────────────────────────────────────────┐
//	│ 2. tools: nutshell-<name> in registered tools sources, now one more  │
//	└──────────────────────────────────────────────────────────────────────┘
//
// Data flow, numbered as above:
//
//	(1) the agent needs a tool nutshell does not have and asks for a
//	    starting point in one of its tools sources.
//	(2) the main command finds the source in the register and has New
//	    write the file, then reads the card through discovery.
//	(3) describe runs once, as for any tool, so a template that does not
//	    run on this machine shows up at once.
//	(4) the agent gets the path and the card, edits the file, and hands
//	    it to its owner for review.
//
// What each layer does:
//  1. contract: the promises every tool keeps (JSON out, a name card, a
//     dry run that writes nothing) and the plumbing that finds and calls
//     tools and logs what they changed.
//  2. tools: one kind of thing per tool, each answering in the contract's
//     JSON.
//  3. the agent's view: what the manifest asks for versus what the
//     machine has, shown to the agent; it never walks the list itself.
//
// This package holds the two templates, POSIX sh using only shell built-ins
// (the check also uses git), with a card that already parses: a tool with
// one read command, show, and a check that runs once per repository and does
// not apply outside one. Every other command keeps out of registered
// sources (ensure.InSource); New is the exception, and it only creates the
// one file it names, refusing when anything is already there, so a tool the
// agent has started editing is never overwritten.
//
// Intuition: a printed form with the boxes already drawn. The clerk hands
// out a fresh one but never takes back a form someone has written on.
//
// Reading order: ValidName, Kind, templates, New, ErrExists.
package tool
