// =============================================================================
// adopt: take over an installation made by hand, by writing nutshell's state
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
//	┌─ 1. contract ────────────────────────────────────────────────────────┐
//	│                                                                      │
//	│  adopt  ◄── you are here                                             │
//	│  walk ~/.agents ~/.claude ~/.codex ~/.config ~/.gemini for links     │
//	│     │ resolve each link, `git rev-parse --show-toplevel`             │
//	│     ├──► broken, not in a checkout, or a checkout in a plugin        │
//	│     │    folder (~/.claude/plugins, ~/.codex/plugins): skipped       │
//	│     ▼                                                                │
//	│  checkout ──► register: content source, name and git URL from origin │
//	│     │         (an origin with credentials: skipped, never written)   │
//	│     ▼                                                                │
//	│  managed.json: each link's path, target and source, and agent-work   │
//	│  when it sits next to a registered checkout                          │
//	│                                                                      │
//	│  register ──► discover ──► card cache ──► cards                      │
//	│  runner + log: call one declared tool command, append each write     │
//	│  to log.jsonl          envelope: every output is one JSON object     │
//	│  state: $XDG_STATE_HOME/nutshell/: register.json, root.json,         │
//	│         managed.json, settings.json, log.jsonl, cache/               │
//	└──────────────────────────────────────────────────────────────────────┘
//	     │ (3) `apply --dry-run` or `apply`, the section on stdin
//	     ▼                                         ▲ (4) outcome JSON:
//	┌──────────────────────────────────────────────┴───────────────────────┐
//	│ 2. tools: scout, need, rules, link, skill, workdir, setting,         │
//	│    plugin, review, project built in, more; externals                 │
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
// This package walks the known agent folders without following links into
// them. Each link that resolves into a git checkout, other than one in an
// agent's plugin folder, makes that checkout a content source (named after
// the origin repository, or the folder when there is no origin) and is
// recorded in managed.json with its exact path and target; only recorded
// links count as nutshell's to remove later. The agent-work folder is
// recorded when it sits next to such a checkout. It writes only nutshell's
// state and names what it wrote as changes (sources registered, links and
// the agent-work folder recorded), so the log keeps what adopt took over; a
// second run changes nothing.
//
// Intuition: moving into a house someone wired by hand. Before touching
// anything, you walk the rooms with a clipboard: every lamp plugged into your
// own power strip (a checkout) gets a line on the inventory, lamps on someone
// else's strip (a plugin cache) are noted and left alone, and nothing is
// unplugged.
//
// Reading order: Run, adopter.add, checkoutOf, adoptCheckout, record, then
// git.
package adopt
