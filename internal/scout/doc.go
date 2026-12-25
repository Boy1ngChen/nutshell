// =============================================================================
// scout: a read-only survey of the machine, the first tool after landing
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
//	│  built in: scout  ◄── you are here                                   │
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
//	│  external: nutshell-<name> in registered tools sources               │
//	│                                                                      │
//	│  scout (read only): OS and arch, user and home, `sudo -n true`,      │
//	│  proxy host and port, GitHub within a timeout, free space in home,   │
//	│  package manager, git, gh, go, claude, codex, agy and versions,      │
//	│  Orca IDE from $ORCA_CLI_COMMAND; with --manifest, gaps: programs    │
//	│  the sections' cards require that are not on PATH                    │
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
// This package is the built-in scout tool, the first one an agent runs after
// landing. Survey reads the machine and changes nothing. Every program it
// asks runs without stdin and is cut off after a timeout, so a sudo that
// would ask for a password counts as "no passwordless sudo" instead of
// hanging, and `go version` runs with GOTOOLCHAIN=local so it never fetches a
// toolchain. Proxy variables show only their host and port, never a user or a
// password. When GitHub gives no answer, the report says why in a fixed
// phrase, never the error's text, which may carry a proxy URL; an untrusted
// certificate points at missing CA certificates, which a fresh container
// often lacks. Orca IDE is reported only from $ORCA_CLI_COMMAND: an orca on PATH
// may be the GNOME screen reader, and the IDE's own --version names nothing.
// Gaps reads a manifest and lists the programs its sections require that are
// not on PATH, as plan counts them: each built-in section's requires come
// from the section itself.
//
// Intuition: the first crew member off the landing craft. They look at the
// sky, the ground and the radio, count the supplies, and note what the plan
// will need that is not on board, touching nothing on the way.
//
// Reading order: Report, Survey, proxies, reachable, problem, orca, output,
// Gaps, discovered.
package scout
