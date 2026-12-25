// =============================================================================
// need: installs the programs the machine is missing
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
//	│            need  ◄── you are here                                    │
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
//	│  `need ensure <program>...`, `need apply [--dry-run]` (section on    │
//	│  stdin): each program not on PATH ──► the first install method for   │
//	│  the package manager (apt-get, brew, dnf), or the vendor's           │
//	│  installer fetched with curl over HTTPS; root steps use sudo -n;     │
//	│  sudo with a password ──► pending with the exact command             │
//	│  `need export`: the known programs found on PATH                     │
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
// This package is the built-in need tool, which installs missing programs
// itself. A table maps each known program to its install methods, each a short
// shell script run in a fresh temporary folder without stdin and cut off after
// a timeout; its output is dropped, since it may hold a proxy password, so a
// failure says only how the script ended. Steps that need root run as root or
// with sudo -n; when sudo would ask for a password or is missing, need runs
// nothing and reports pending with the exact command, and it finds the
// program on PATH by itself on the next run. A program the table does not
// know is pending too.
//
// The agents come from their vendors' installer scripts, fetched with the
// curl on PATH, only from the URL in the table and only over HTTPS; curl is
// installed first when it is asked for too. Each installer puts its program
// in ~/.local/bin, which a fresh shell often lacks on PATH; a program found
// there is pending with that folder rather than failed or installed again;
// an install that just put it there is reported as a change too.
//
// Files an install adds outside the package manager (gh's APT keyring and
// source list) are created only when none exists, and never over a file that
// appears meanwhile; when all exist, only the package is installed; when some
// do, or one cannot be inspected, need reports a conflict and leaves them
// alone.
//
// The section lists only the programs asked for by name; the manifest layer
// adds the programs every other section requires before the section reaches
// apply.
//
// Intuition: the quartermaster. Handed the list of what the expedition
// needs, they check the shelves, order what is missing from the usual
// suppliers, and leave a signed requisition where only the captain can
// sign.
//
// Reading order: methods, Ensure, uncreated, pick, privilege, install, run,
// Export.
package need
