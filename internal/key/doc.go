// =============================================================================
// key: makes a new SSH key and registers it at each place it logs in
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
//	│            key  ◄── you are here                                     │
//	│            pack, unpack                                              │
//	│  external: nutshell-<name> in registered tools sources               │
//	│                                                                      │
//	│  `key new <path> --at <host>`: ssh-keygen ──► a new key, never a     │
//	│  copied one; per place: a login only this key can make ──► passes,   │
//	│  or gh ssh-key add (GitHub), or one ssh login with a password from   │
//	│  a dialog that appends it to authorized_keys ──► the login again     │
//	│  `key authorize`: the same for a key that exists                     │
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
// This package is the built-in key tool. A key is made again on the new
// machine, never copied; the secret section lists where each key logs in.
// key new makes the key and registers it at each place by itself: the
// agent tells the user what it is about to do, runs the command, and the
// user types at most one password per machine. Each place is first checked
// with a login only this key can make (no agent, no prompt, its own
// session); ssh exits 255 when ssh itself fails, so any other exit is a
// login, a forge without a shell included. A GitHub place is registered
// with gh; another place that offers a password gets the key appended to
// its authorized_keys over one ssh login, and the check runs again.
//
// The password never passes through nutshell's output, its log or the
// agent: ssh runs nutshell itself as its askpass program (SSH_ASKPASS with
// SSH_ASKPASS_REQUIRE=force), and nutshell, called that way, shows a dialog
// (osascript, zenity or kdialog) whose answer goes straight to ssh. An
// agent's shell often has no display; the user's session gives one. With
// --terminal, which only the user passes in their own terminal, ssh asks
// on that terminal itself. Everything key cannot do is a pending report;
// the manifest's own entries for the places come from secret apply.
//
// Intuition: the locksmith at the new house. He cuts a new key, tries it
// in each door before he calls it done, and when a door needs the owner's
// word, the owner says it to the lock, not to the locksmith.
//
// A login without a prompt proves nothing when ssh would also offer another
// key at the place, or the key has a passphrase: such a place is reported
// unproven, for the user to confirm.
//
// Reading order: Result, New, Authorize, place, unprovable, Check, check,
// jumpFirst, password, ghAccount, askpass.go (Askpass, Ready, dialog).
package key
