// =============================================================================
// plugin: installs the agents' plugins and sets them on or off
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
//	│            plugin  ◄── you are here                                  │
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
//	│  `plugin apply`: per entry, claude plugin marketplace add, install,  │
//	│  enable, disable (--scope user); codex plugin marketplace add, add,  │
//	│  and its [plugins."<id>"] enabled line ──► cfgfile saves the file    │
//	│  first; agy entries link the newest cached skills into               │
//	│  ~/.gemini/config/skills/                                            │
//	│  `plugin export`: what claude and codex list at user scope           │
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
// This package is the built-in plugin tool. A section entry names an
// agent, a plugin id (name@marketplace), its marketplace with the source to
// add it from, and whether it is enabled. Each agent's own commands do the
// work and are its source of truth: apply reads claude plugin list --json
// and codex plugin list -m <marketplace> --json, keeps only user scope, and
// then adds a missing marketplace, installs a missing plugin and enables or
// disables it to match (https://code.claude.com/docs/en/plugins/cli-reference,
// and each command's --help in claude 2.1 and codex-cli 0.179). Codex has no
// enable or disable command; its documentation turns a plugin off with
// enabled = false in the plugin's own [plugins."<id>"] table of
// ~/.codex/config.toml (https://developers.openai.com/codex/plugins), so
// that one line is written through cfgfile, leaving every other table
// alone. The native commands write ~/.claude/settings.json and
// ~/.codex/config.toml themselves, so cfgfile.Save keeps each file's
// original before the first of them runs. A section is blocked by need when
// claude or codex is missing for its entries (Requires), before anything
// runs; a failing command is a failure and the other entries go on.
//
// An agy entry gives Antigravity a plugin it cannot install: each skill (a
// folder with a SKILL.md) of the newest version that Claude or Codex cached
// is linked into ~/.gemini/config/skills/, Antigravity's global skill folder
// (https://antigravity.google/docs/skills); on equal versions Codex's cache
// wins. A link into an older cached version of the same plugin is moved on;
// anything else in place is a conflict unless --replace. A link to a skill
// the newest version no longer has is left as it is. This relies on
// Antigravity following a linked skill folder, which its documentation does
// not say (to verify).
//
// Intuition: the camp's equipment list. plugin asks each tent's own
// quartermaster what is issued, orders only what is missing, and switches
// items on or off at the quartermaster's desk; for the tent without a
// quartermaster it hangs signs pointing at the newest crate in the store.
//
// Reading order: Entry, Section, Check, Requires, Apply, native, write,
// claude, codex, switchCodex, newest, compareVersions, agy, Export.
package plugin
