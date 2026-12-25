// =============================================================================
// credfile: tells credential files apart by their names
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
//	│            cfgfile                                                   │
//	│            credfile  ◄── you are here                                │
//	│  external: nutshell-<name> in registered tools sources               │
//	│                                                                      │
//	│  Match(rel): true for a credential file by name, rel relative to     │
//	│  the folder being carried: under any .ssh/ (not *.pub, known_hosts), │
//	│  id_* (not .pub), *.pem, *.key, *.p12, *.pfx, *.kdbx, .env, .env.*,  │
//	│  auth.json, credentials*.json, .netrc; used by bot and pack          │
//	│  Text(s): true for text that may carry a credential (a header, a     │
//	│  word for a secret, a URL with a user); used by setting and orca     │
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
// This package is the one rule for which files never travel because they may
// hold a secret. It looks only at the file's name and the folders above it,
// never at the contents, so asking about a file never opens it. The rule is
// one list of names and folders, applied to paths relative to each folder
// being carried: the contents of ~/.ssh/, for example, become any file under
// a folder named .ssh, wherever it sits. The id_* pattern also matches
// ordinary names such as id_mapping.md; a tool that withholds such a file
// lists it, so the agent sees what stayed behind and why.
//
// Text is the same idea for text: it matches an authentication header, a
// word for a secret (token, password, secret, cookie, API key), a URL with
// a user part, or a user:password option of curl. setting withholds a value
// that matches; orca leaves out an item or automation field that matches
// and lists it. It looks at words only, so it also catches harmless text
// that mentions them, and misses a secret written as plain words.
//
// Intuition: the customs list. The officer checks each label against a
// printed list of goods that may not cross; a crate is never opened, and a
// crate held back is written on the declaration, never quietly kept.
//
// Reading order: Match, Text.
package credfile
