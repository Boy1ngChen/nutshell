// =============================================================================
// project: brings a repository inside nutshell's borders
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
//	│            project  ◄── you are here                                 │
//	│            orca                                                      │
//	│            rebuild                                                   │
//	│            repo                                                      │
//	│            secret                                                    │
//	│            key                                                       │
//	│            pack, unpack                                              │
//	│  shared:   ensure                                                    │
//	│            cfgfile                                                   │
//	│            credfile                                                  │
//	│  external: nutshell-<name> in registered tools sources               │
//	│                                                                      │
//	│  `project adopt <repo>`: owner and name from origin ──►              │
//	│  <agent-work>/projects/<owner>/notes.md and <owner>/<repo>/notes.md, │
//	│  only when absent; with project.keep_ai_files_out on, CLAUDE.md,     │
//	│  AGENTS.override.md, GEMINI.md, .claude/ ──► the exclude file of git │
//	│  rev-parse --git-path info/exclude                                   │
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
// This package is the built-in project tool. project adopt makes a
// repository nutshell has not seen fit the owner's rules before an agent
// works in it. The rules keep notes per owner and per repository in
// agent-work, found from origin: projects/<owner>/notes.md and
// projects/<owner>/<repo>/notes.md get a title line when absent; an existing
// note is never touched, and an existing folder whose name differs only in
// case is used, since a clone URL may spell a name in another case than the
// folder. The outcome says whether architecture.md exists and which notes
// existed, so the agent knows what to read first. Without origin the owner
// is not guessed: the repository is pending until origin is added. Without a
// recorded agent-work folder that exists nothing is written.
//
// A user who wants AI material (CLAUDE.md, AGENTS.override.md, GEMINI.md,
// .claude/) kept out of every repository turns that on with nutshell
// setting set project.keep_ai_files_out true; it is off until then. When
// on, the four patterns go into the repository's exclude file, never a
// shared .gitignore. Git names that file with rev-parse --git-path
// info/exclude; in a linked worktree, where .git is a file, it is the main
// checkout's, shared by all worktrees
// (https://git-scm.com/docs/gitrepository-layout). A pattern is added only
// when no line holds it as git reads the line (trailing spaces dropped,
// leading ones kept), and other lines stay.
//
// Intuition: signing a new tenant in. The caretaker opens a folder for the
// tenant and the landlord in the office cabinet, leaving any folder
// already there exactly as it was, and, if the landlord asked for it,
// hangs the house rules by the tenant's own door (the exclude file, not
// the shared notice board).
//
// Reading order: Patterns, KeepAIFilesOut, Outcome, Report, Adopt,
// ownerAndName, Outcome.exclude, Outcome.note, git.
package project
