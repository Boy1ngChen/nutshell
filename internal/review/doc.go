// =============================================================================
// review: an independent, read-only reviewer for plans, diffs and rounds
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
//	│            review  ◄── you are here                                  │
//	│            project                                                   │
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
//	│  `review plan|diff|round` ──► review.order's CLIs in turn, read-only:│
//	│  codex exec --sandbox read-only, or claude -p --safe-mode with only  │
//	│  Read, Grep, Glob and a patch file; the embedded prompt on stdin     │
//	│  ◄── line 1 "P0=<n> P1=<n> P2=<n> P3=<n>", then the review           │
//	│  round writes <round-dir>/<cli>/prompt.md, log-<n> and review.md     │
//	│  the next CLI only when codex is out of credits                      │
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
// This package is the built-in review tool, with its prompts embedded. The
// process is fixed; the reviewers are the user's choice, listed in turn by
// the setting review.order, and without it no reviewer runs (ErrNotSet, so
// the agent asks the user). nutshell knows only each CLI's read-only way to
// run, in the clis table. codex: its own configuration skipped
// (--ignore-user-config, so interactive Codex's plugins and hooks stay out;
// the setting codex.project_doc_max_bytes, when set, is passed on with -c),
// nothing of the session kept (--ephemeral), Codex's read-only sandbox; the
// flags are those of codex exec --help in codex-cli 0.179. claude:
// --safe-mode keeps the user's CLAUDE.md, skills, plugins, hooks and MCP
// servers out, and --tools Read,Grep,Glob leaves no tool that writes or runs
// a command, as a probe with claude 2.1.353 showed. Having no shell, claude
// reads the change from a patch written to a fresh temporary folder (the
// working tree with its untracked files, or the range), gets
// prompts/claude.md after the mode's prompt, and prints the review on
// stdout.
//
// plan and diff review from the git repository of the current folder, plan
// also outside one; round reviews a worktree with the round folder's
// handoff.md and changes.patch. The prompt is the mode's embedded prompt
// followed by what this review is about: the folder under review, the plan
// or round paths, the diff, architecture.md when the repository has one,
// the author's notes and, for round, the handoff.
//
// Each run starts with the first CLI of review.order; the next one runs only
// when codex prints an ERROR line saying it is out of credits or at a usage,
// quota or spend limit (the wording of codex 0.180.0), and review then
// prints one line on stderr and returns it as Note. Nothing records that a
// CLI ran out. Each CLI's model and effort come from the settings
// review.<cli>.model and review.<cli>.effort, or review.<cli>.round_model
// and review.<cli>.round_effort for round, which setting keeps in nutshell's
// state; when one is missing for any CLI of the order, or an effort is one
// the CLI does not take, no reviewer runs. "at capacity" is retried, up to
// three attempts a minute apart, and each attempt stops after 45 minutes.
// The reviewer's line 1 gives the counts; when it is not the counts line the
// review is still returned, without counts. Line 2 of the review file is
// written by nutshell and names the CLI, model and effort, so every recorded
// verdict names its reviewer.
//
// Intuition: the outside examiner. The examiner gets the paper and the
// marking scheme in a sealed envelope, may read anything in the room but
// write on nothing, and hands back a mark sheet whose first line is the
// tally of faults by weight.
//
// Reading order: Prompts, Request, Counts, Result, Notices, outOfCredits,
// Reviewer, cli, clis, Run, writePrompt, writePatch, run.
package review
