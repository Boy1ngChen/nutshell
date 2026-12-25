// =============================================================================
// setting: reads and sets the allowlisted agent and git settings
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
//	│            setting  ◄── you are here                                 │
//	│            plugin                                                    │
//	│            review                                                    │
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
//	│  `setting get <key>`, `setting set <key> <value>`: one allowlisted   │
//	│  key in ~/.codex/config.toml, ~/.claude/settings.json or git's       │
//	│  global config ──► cfgfile saves the file once, then edits it        │
//	│  `setting export`, `setting apply [--dry-run]`: every set key and    │
//	│  the prefix rules of ~/.codex/rules/default.rules                    │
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
// This package is the built-in setting tool. It reads and sets a short
// allowlist of settings: five top-level keys of Codex's
// ~/.codex/config.toml, five keys of Claude Code's ~/.claude/settings.json,
// a few keys of git's global config (format.signoff, init.defaultBranch and
// the Git LFS filter) and the review tool's reviewers (review.order, the
// CLIs codex and claude to try in turn, which the setting section then
// requires) with each one's model and effort (review.<cli>.model,
// .effort, .round_model and .round_effort) and project.keep_ai_files_out
// (whether check, exam and project adopt keep AI material out of
// repositories; off until set), kept in settings.json in nutshell's state
// folder, which needs no backup. Any other key is
// refused, and no key that holds a credential is on the list. Codex's and Claude's files are edited through
// package cfgfile; git's file is changed by git config itself, a native
// command, after cfgfile.Save has kept the original, and read with includes
// and git's own boolean reading, as git itself sees them; after a write the
// value is read again, so an include that overrides it is a failure. A
// value that is already right is left alone, a value that may hold a
// credential is never shown, and a file inside a registered source is never
// written.
//
// Export gives every allowlisted key that is set, so the first export of a
// machine needs no input, and the prefix_rule lines of Codex's approval
// rules file, so the agent can drop a rule that was for one occasion. A
// setting whose value may hold a credential is withheld by name; a rule that
// spans lines, has a comment after it or may hold a credential is withheld
// by line number and why. Neither text is given. Apply sets
// each key that is not set and adds each rule line that is missing; lines
// already in the rules file stay. A key set to another value is a conflict,
// left as it is unless the agent passes --replace, since nutshell keeps no
// record of which values it set; set is one change the agent asked for, so
// it changes the value without --replace. A key wanted as null (the starter
// manifest's review settings) is left to this machine: pending until it is
// set to any value, never written. A section with git settings requires git
// (Requires); without it Apply is blocked by need before it writes anything.
// git lfs filter settings require git-lfs too, so the manifest layer holds
// them back until need has installed it. Changes name the key and the file,
// never the value, because the log keeps them.
//
// Intuition: the camp's settings dials. setting turns only the dials on its
// list, writes down where each dial stood before it first touches a panel,
// and leaves alone every dial it does not know.
//
// Reading order: allowlist, Lookup, Section, Value, Check, Requires,
// ruleProblem, paths, Get, Export, Apply, writeState, applyFile, applyRules.
package setting
