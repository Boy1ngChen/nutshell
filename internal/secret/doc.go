// =============================================================================
// secret: lists the logins and SSH keys to make again, by name only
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
//	│            secret  ◄── you are here                                  │
//	│            key                                                       │
//	│            pack, unpack                                              │
//	│  external: nutshell-<name> in registered tools sources               │
//	│                                                                      │
//	│  `secret export`: gh auth status ──► every gh account; codex and     │
//	│  claude when installed; ~/.ssh key pairs and every identity file of  │
//	│  a host ──► each key by path (never opened), with its places merged  │
//	│  from ~/.ssh/config as ssh merges blocks (alias, address, jump)      │
//	│  `secret apply`: writes nothing; a login that does not work, a key   │
//	│  file missing, a key place where a login with only that key fails    │
//	│  ──► pending until it works; a place ssh would offer another key, a  │
//	│  key with a passphrase or one an agent holds ──► a manual entry for  │
//	│  nutshell done                                                       │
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
// This package is the built-in secret tool. Credentials are part of the
// standard as a checklist, never as values: a login or key is made again on
// each machine, never copied. Export names what the agents rely on: each gh
// account (whatever gh says of it right now), codex and claude when
// installed, and each SSH key with the places that use it, so the new
// machine knows where to authorize a new key; ~/.ssh does not travel. The
// places are worked out the way ssh reads its config: every block that
// applies to an alias, first value wins, default identities when none is
// named; a Match block on anything but host names is never evaluated, since
// it could run a command.
//
// Apply writes nothing. A login, a key file and a key's place are pending
// until their check passes; a place is checked with a login only that key
// can make (key.Check, passed in so secret does not import key). Where
// that cannot prove anything (ssh would offer another key, the key has a
// passphrase, or an agent holds it) the place is a manual entry for
// nutshell done.
//
// Intuition: the list of keys taped inside the old front door. Nobody
// takes the keys to the new house; the list says which locks the family
// had and which doors each key opened, and the locksmith cuts new keys and
// tries each door before the list is thrown away.
//
// Reading order: Section, Export, ghAccounts, works, config.go (readConfig,
// fields, resolve, files, matches), apply.go (Check, placeError, Requires,
// Apply, place).
package secret
