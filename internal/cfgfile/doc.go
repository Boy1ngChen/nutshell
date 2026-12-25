// =============================================================================
// cfgfile: the one way config files are saved and written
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
//	│            pack, unpack                                              │
//	│  shared:   ensure                                                    │
//	│            cfgfile  ◄── you are here                                 │
//	│            credfile                                                  │
//	│  external: nutshell-<name> in registered tools sources               │
//	│                                                                      │
//	│  Save(file): untouched ──► saved (contents copied to backups/, or    │
//	│  noted absent) or refused (copy failed); saved and refused stay      │
//	│  Write(file, contents): Save, then a temporary file renamed over     │
//	│  the real file; TOMLGet/Set, JSONGet/Set: one key, other bytes       │
//	│  kept                                                                │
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
// This package is the one door to the config files that several tools and
// native commands write: ~/.codex/config.toml (setting, plugin),
// ~/.claude/settings.json (setting, and claude plugin itself) and git's
// global config. Its model is one record per config file, keyed by the real
// path, for one nutshell command, in one of three states. Untouched: nothing
// has written the file yet. Saved: its original contents were copied to
// backups/<date>/, following a link, or it was noted absent. Refused: that
// copy failed. Only Save moves a record, and only from untouched; a saved
// file is never backed up again in the command, so the backup holds the file
// as it was before the command; a refused file is never written in the
// command, by cfgfile or by a native command, because every writer calls
// Save first. Reset starts the next command.
//
// Write puts new contents in a temporary file in the real file's folder and
// renames it over the real file, so a linked config stays a link and the
// file keeps its mode. TOMLGet and TOMLSet edit one top-level key, and
// TOMLGetIn and TOMLSetIn one key of a table (plugin's [plugins."<id>"]
// enabled), line by line, since the standard library has no TOML parser;
// they skip the lines of other keys' multi-line strings and arrays; JSONGet
// and JSONSet replace one top-level value byte range for byte range. Either
// way, every other byte of the file stays as it was.
//
// Intuition: the notary's first copy. Before anyone changes a document the
// notary makes one certified copy of it as it stands; with no copy, nobody
// may touch it, and later changes the same day need no new copy.
//
// Reading order: record, Reset, Real, Save, Backup, Write, TOMLGet,
// TOMLGetIn, TOMLSet, TOMLSetIn, JSONGet, JSONSet.
package cfgfile
