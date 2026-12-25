---
name: nutshell
description: "Use when setting up an agent workspace on a machine, moving one to a new machine, checking that a workspace is in order, entering a repository you have not worked in before, or finding that a program or tool you need is missing. nutshell is a command-line tool built for agents: every command prints one JSON object, never prompts (but for one SSH password dialog per machine in nutshell key), and is safe to run twice."
---

# nutshell

nutshell gives every machine the same standard agent workspace: one rules file every agent reads, the skills in every agent's skill folders, the agent-work folder, the review process, and the homes of Orca bots. That part is deterministic: tools build it, it comes out the same everywhere, and `nutshell check` proves it.

What the user made themselves (their services, scripts and tools) is theirs. nutshell does not copy it to a new machine; it carries a rebuild note of what it does and how to check it, and an agent on the new machine builds it again.

What nutshell cannot give you is what the user wants, likes, is used to and considers good. That is the most valuable thing to carry, and only you can collect it: write it down as it comes up (below).

nutshell does not do the work for you. It gives you small tools and tells you where things stand; you run the tools one at a time and check each result.

## When to reach for it

- **A new or empty machine.** Run `nutshell scout` first: it reports the system, whether `sudo` works without a password, the network, and which programs are installed. Then build the standard (below).
- **Moving.** See "Moving".
- **Something seems off.** See "Checking".
- **A program is missing.** `nutshell need` installs it, or tells you the exact command when it needs a password or a person.
- **No tool fits.** Use the `nutshell-make-tool` skill to write one.

For the commands themselves, run `nutshell --help`, `nutshell tools` (every tool with its card: what each command does and whether it writes) and `nutshell <tool> --help`. This skill does not copy them, because the tool's own help is always the current version.

## Record what the user wants, as it comes up

What you cannot know on your own is what the user wants, likes, is used to and considers good. When the user states a preference, corrects you, or accepts or turns down a way of working, write it down the same day, in exactly one place:

- it applies to every repository and every agent: the user's rules file (the one every agent reads; edit it in its repository like any other file);
- it applies to one GitHub owner, or to one repository: that owner's or that repository's notes in the agent-work folder (`projects/<owner>/notes.md`, `projects/<owner>/<repo>/notes.md`);
- it belongs to one bot: that bot's memory;
- it is about one of the user's own tools or services: that tool's rebuild note (read it with `nutshell rebuild show <name>`, add the preference under the part it concerns, and save it again with `nutshell rebuild note <name> --covers <id> [--covers <id>]... --file <note.md>`, passing every id it already covers: `nutshell rebuild scan` shows them as noted with that name); if the tool has no note yet, write the whole note now when you know enough, or else put the preference in the repository's or the owner's notes until the note is written.

Quote the user's own words, with the date, for example: "keep replies short" (user, 2026-03-02). Write what you inferred from it separately and mark it as your inference. Where the preference can be checked, write how, as a check another agent can follow and judge pass or fail: what to do and what passes; a check that should run again and again can become a check tool. If you are unsure where it belongs or what the user meant, ask before you write.

When you set a setting or a plugin because the user wants it, write the value and why in the rules file together; on another machine the value alone cannot tell the next agent which way to decide. Your agent's own memory notes are drafts: move what lasts into one of these places.

Never record a secret: name a credential, never its value.

## Building the standard

On a machine with no move package, `nutshell init <dir>` writes a starter setup folder and manifest; on a new machine after a move, use the manifest from the old one. Either way, build the standard by walking the manifest:

1. `nutshell plan` lists each section of the manifest with its state and the exact command that applies it.
2. Pick a section that is `to-do` or `conflict` and not `blocked`. The order in the manifest is advice; any actionable section will do.
3. Run the command `plan` printed. Read the outcome.
4. Run `nutshell plan` again. The section you applied should now be `done` or `pending`. If it is still `to-do`, stop and look: the tool left something unfinished.

Repeat until every section is `done` or `pending`. There is no progress file: if you are interrupted, run `plan` again.

The walk builds the standard; it is not how the user's own things move (see "Moving"). Settings and plugins are the user's choice: read in the rules file why the user chose each value and set it by that, with `nutshell setting apply` or `nutshell plugin apply` when the recorded values still fit. Install programs your own way when `nutshell need` does not fit. The review process is standard, the reviewer is not: when `nutshell review` says `reviewer_not_set`, ask the user which CLI and model should review.

## Moving

Before the move, on the old machine:

- Go through your own memory notes and the agents' preference files: anything lasting that is not yet in the rules file, the notes, a bot's memory or a rebuild note goes there now.
- For each setting and plugin, check the rules file says what the user chose and why; where it does not, ask, and write the value and the answer down together.
- Write a rebuild note for each of the user's own tools, services and registered tool sources (`nutshell rebuild scan` lists what nutshell can see), or mark it as not to carry (see "Rebuild notes"). A bot's own programs (`tools/`, scripts under `memory/`) move with the bot and need no note.
- Look in each agent's skill folders: a skill that is not one of nutshell's links (a real folder, or a link made by hand) is not carried yet; ask the user whether to move it into their content source (then `nutshell skill add`) or leave it.
- For each Orca bot, write its model and effort, with why, into the bot's memory (Orca's CLI cannot read them; take them from Orca's window or ask the user).
- Ask the user which folders hold their repositories, and run `nutshell repo export --scan <dir>` for them: settle each `unpushed` fact and each skipped entry with the user (push it, carry it yourself, or let it go) before the move.
- Run `nutshell secret export`: it names each login and SSH key, the places each key logs in to, and under `skipped` what it could not carry. Ask the user about each skipped entry and where else a key logs in; once `nutshell export` (next) has written the manifest, add those hosts to its secret section. Never copy a key or token.
- `nutshell export --scan <dir>` (the same folders) to a file: the standard as it stands (including the user's repositories, each Orca bot's home, its open Items and the automations), and the rebuild notes. When the user wants a repository's root elsewhere on the new machine, edit that root in the manifest.
- With the user's go-ahead, `nutshell pack --manifest <file> --out <package> --scan <dir>` (the same folders; add `--build <file>` for each other platform the new machine may need, a nutshell build you made or downloaded) writes the move package: the manifest, the nutshell builds, each content source without a git URL, each bot's `MEMORY.md`, `memory/`, `skills/` and `tools/`, and the agent-work folder. Settle each `withheld` entry and each `repo` fact in its output with the user (carry it another way or let it go; never a credential). The package holds the user's notes and memory: never upload it anywhere public.

On the new machine, take nutshell out of the package first with `tar -xzf <package> nutshell-move/bin`, copy the build for this machine to a folder on PATH as `nutshell`, then run `nutshell unpack <package> --root <R>` (`<R>` is the root `nutshell register apply` will use, `~/src` by default) and walk with `--manifest <R>/nutshell.json`. Write back into `~/.ssh/config` each `Host` entry the manifest's secret section lists (alias, HostName, User, Port, ProxyJump, IdentityFile) before `nutshell key new` or `nutshell repo apply` uses its alias; `~/.ssh` does not travel. Build the standard from that manifest (the walk above); `nutshell repo apply` clones each repository back at its root and path with its branch or commit. A branch or commit the old machine never pushed comes back as `repo:unresolved`: push it from the old machine, or edit or remove that entry in the manifest with the user. `nutshell secret apply` lists each login to make again and each key to make or get again. For a key to make, tell the user which places it will be registered at and that each machine reached by password asks one password in a dialog, then run `nutshell key new <path> --at <host>` with every place it lists, jump hosts first; secret apply then checks each place with a login only that key can make. When a place comes back asking for the terminal, ask the user to run that `nutshell key authorize ... --terminal` command in a terminal on this machine; never run `--terminal` yourself, and never take a password in the chat. A place another key could also log in to, a key with a passphrase, and a key an agent holds stay manual entries: confirm with the user, then mark them done. For Orca, ask the user to create each bot in Orca first, under the same name, with the purpose `nutshell orca apply` lists; Orca makes its home, and apply then puts the carried files in. Orca's own SOUL.md and MEMORY.md there show as conflicts: look at them, and when they are only what Orca wrote at creation, run apply again with `--replace`, which backs them up first. Once the bot exists, set its model and effort from its memory with Orca's `orca bot set`. Then have each bot run `nutshell orca apply --manifest <file>` from its own chat in Orca, since an Item belongs to the bot whose chat adds it: apply rebuilds the bot's chats, Items and automations, every automation switched off, and lists what is left to do by hand. Read its `prompt_edits` and fix a prompt with `orca automations edit` where needed; switch each automation on only once the old machine's copy is off.

Then set the settings and plugins by the user's preference as the rules file says (where it gives no why for a recorded value, ask the user; until they answer, keep the recorded value and say so), and expect the move to take longer than a copy: the user's own things are rebuilt, not copied. Each of the user's own things is a reminder in `nutshell plan`: make a new one your own way from its record, run the checks its record gives, show the user what the record says to show, then `nutshell done <id> --manifest <file>`.

## Rebuild notes: carry what the user wants, not their tools

A user's own services and scripts are rebuilt on the new machine, not copied: they come in endless shapes with their own paths, and an agent can write them again. What cannot be written again is what the user wants. Before the move, run `nutshell rebuild scan`: it lists what nutshell can see (user services, launchd agents, each registered tools source, what is in `~/.local/bin`, the crontab, autostart entries). For each one, write a rebuild note, or mark it skipped with `nutshell rebuild skip <id> --reason ...` when the user does not want it carried. If you do not know whether they want it, ask.

A rebuild note is a short prompt another agent can rebuild from. Gather everything first: your memory and the user's words in it, the user's answers in Items and chats, the old code with its comments, history and logs, and what you know yourself. Then write these headings, in this order:

1. `## What the user wants`: the most important part, and first. Quote the user's own words where you have them, with the date and where you found them, and mark everything else as your inference. What the user wants lives only in their head: if you cannot find it, ask them before you write.
2. `## Purpose`: why it exists, in a sentence or two.
3. `## End-to-end behaviour`: what happens as seen from outside: what comes in, what goes out, what the user sees, and what must not happen.
4. `## How to verify`: checks an agent on the new machine can follow, each with how to run it and what passes. Put end-to-end checks the user would recognise first. Say which checks need the user's go-ahead (anything that sends messages or touches other people).
5. `## What a rewrite cannot recover`: only three things: accounts and credentials to set up again (names and where they are configured, never values); choices the user made, such as who is on an allow list; data or state that must carry on, and where its carried copy is.

Leave out how it runs, which programs it needs, code details and paths: the rebuilding agent works those out and may build it differently. A note is good when an agent that never saw the old machine can rebuild something the user accepts and prove it with the checks.

A tool often has parts scan cannot see: a file in a system folder, a crontab line, an automation that runs it. Describe them in the note as behaviour to rebuild. Write short choices (who is on an allow list) into the note itself. Copy data that must carry on (an allow list file, a cursor) into the agent-work folder under `rebuild/<note name>/`, which travels with the agent-work folder, and write that place in the note; take that copy right before the final export, after stopping the old one with the user's OK when two copies would act on the same account, and say in the note when you took it; if the move then does not go ahead, start the old one again and tell the user. Never copy a credential; name it instead.

Save it with `nutshell rebuild note <name> --covers <id> --covers <id> --file <note.md>`. It reports lines that hold credential words (`may_hold_credentials`); it catches words, not values, so read the whole note for any value before you save it. Run `nutshell rebuild scan` again: anything still `missing` needs a note or a skip.

On the new machine each note is a manual pending entry: read it with `nutshell rebuild show <name> --manifest <file>`, rebuild it your own way, run the checks under How to verify (asking the user's go-ahead where the note says so), then `nutshell done rebuild:<name> --manifest <file>`. Afterwards save the note on the new machine too (`nutshell rebuild note`, with the ids it covers there, and any lesson under the part it concerns), so the next move carries it.

## Checking

`nutshell plan` shows every section's state without changing anything; on the machine you work on every day, `nutshell check` says whether the standard is in order; `nutshell exam --manifest <file>` is for after a move. A finding of `check` says what is wrong, where, and how to fix it. `exam` leaves settings, plugins and programs out of its verdict, since they are the user's choice, and lists their states; `rebuild:` and `orca:` entries stay pending until you have done them and marked each with `nutshell done`.

## What the states mean

- `done` / `unchanged`: nothing to do.
- `to-do` / `changed`: there was something to do; `changes` lists it.
- `pending`: the tool did what a tool can do; the rest needs someone else, such as a login, a key added on a website, or a step inside another system. Each entry has an id and says what is needed. Some are checked again automatically; for the others, do the step and then mark it with `nutshell done <id>`. Tell your user about anything only they can do.
- `conflict` (exit 3): something nutshell does not manage is where it wants to put something; nothing was touched. Look at what is there. Either take it over with `--replace` (the old one is moved to a backup first), or keep it and edit the manifest so it no longer asks for that place.
- `blocked` (exit 4): another section or a program must come first; `blocked_by` names it.
- `failed` (exit 1): read the message; it says what went wrong.

## Its things and my things

- nutshell holds only general behaviour. Everything personal lives in the user's own repositories, registered as **sources**: content sources hold rules, skills and scripts; tool sources hold the user's private tools.
- nutshell's own state (the register of sources, the record of what it manages, the log of every write, backups) lives under `$XDG_STATE_HOME/nutshell/`, by default `~/.local/state/nutshell/`.
- **Managed** means nutshell recorded it as its own, because a tool created it or `nutshell adopt` took over an existing installation. Only managed things are ever removed.
- `nutshell log` shows recent writes: which tool, which command, and what changed. There is no undo; backups are in the state folder.

## Safety rules

- Never print or paste secrets: tokens, passwords, private keys, signed URLs. nutshell refuses URLs with credentials in them; do not work around it.
- Never overwrite what nutshell does not manage. Use `--replace` only when you have looked at what is there and taking it over is right; tell your user what was backed up.
- Change only what is registered. No tool writes inside a registered source, except `nutshell tool new`, which only creates the new tool file you ask for; edit the user's repositories with git like any other code, not through nutshell.
- Do not run a level-0 program from a tool directory (one not named `nutshell-<name>`) without reading its `--help` first; nutshell never runs those itself.
