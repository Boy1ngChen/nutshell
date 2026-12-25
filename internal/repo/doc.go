// =============================================================================
// repo: lists the user's git repositories and their unpushed work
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
//	│            repo  ◄── you are here                                    │
//	│            secret                                                    │
//	│            key                                                       │
//	│            pack, unpack                                              │
//	│  external: nutshell-<name> in registered tools sources               │
//	│                                                                      │
//	│  `repo export --scan <dir>...`: each scan folder walked ──► every    │
//	│  repository (a .git folder) with root (~/... inside HOME), path,     │
//	│  origin as written, branch or commit and tag; links, local-only and  │
//	│  credential origins, linked worktrees ──► skipped with the reason;   │
//	│  registered sources ──► left to register, their unpushed work in     │
//	│  sources_unpushed; unpushed: uncommitted changes, stashes, branches  │
//	│  without upstream, commits no current remote head reaches (git       │
//	│  ls-remote), dirty linked worktrees; writes nothing                  │
//	│  `repo apply [--dry-run]`: each repository missing at root/path ──►  │
//	│  ls-remote for access and the branch, then cloned into a hidden      │
//	│  folder (checked out at its commit when detached) and renamed into   │
//	│  place; same origin there ──► left; anything else ──► conflict; host │
//	│  key, login, a branch or commit the remote lacks ──► pending         │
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
// This package is the built-in repo tool. The user's working repositories
// are part of the standard: on the new machine each comes back at the same
// place under the same root, cloned from its origin with the same checkout.
// Export lists them; what each one is for and the open line of work live in
// its project notes, which travel with agent-work.
//
// Export walks the folders the agent names (--scan), never the whole disk:
// a folder holding a .git folder is a repository and the walk stops there;
// hidden folders are entered only when they are repositories; links are
// not followed. A repository whose work could be lost in the move says so
// in unpushed. Remote heads come from git ls-remote, because remote-tracking
// refs stay behind after a branch is deleted or rewritten on the remote;
// when a remote cannot be asked, the repository says "remote state unknown"
// instead of guessing. Every git call runs without optional locks, so
// export writes nothing, .git/index included.
//
// Apply clones each repository that is missing at its root and path, with
// git as register uses it (never a prompt; ssh in batch mode), and leaves a
// repository already there with exactly the same origin alone: from then on
// its checkout is the user's. Anything else at the place is a conflict,
// never moved aside: a working repository is not something to replace.
// Roots are ~/... inside HOME, so another user name needs no edit; to
// place a repository elsewhere the agent edits its root in the manifest.
//
// Intuition: the moving company's inventory sheet. Before the truck is
// loaded someone walks the rooms the owner points at and writes down each
// bookcase and where it stands, and flags the boxes still open on the
// floor, so the owner closes or carries them before the truck leaves.
//
// Reading order: Section, Repo, Export, walker, walk, add, mainOf, unpushed,
// remoteHeads, then apply.go: Check, Apply, apply.
package repo
