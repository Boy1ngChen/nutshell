---
name: nutshell-make-tool
description: Use when nutshell has no tool for something you need to set up, move or check in an agent workspace, and you are about to write one. Covers creating the tool with `nutshell tool new`, the name-card contract it must keep, testing it, and handing it to your user for review.
---

# Making a nutshell tool

A nutshell tool you write for your user is theirs: it works on this machine, and a move carries a rebuild note of what it does and how to check it, not the tool itself (`nutshell rebuild scan` lists its tools source; write the note with `nutshell rebuild note`). A check that verifies something your user prefers is a good thing to write as a tool.

A nutshell tool is a small program that does one kind of thing to a machine: links one kind of file, sets one kind of setting, checks one rule. Writing one is better than doing the job by hand when you or your user will run it again, or want to check the result again later.

## Before you write

- Run `nutshell tools`. A built-in or registered tool may already do it, perhaps with an argument you did not try.
- Decide where it will live: a registered **tool source**, usually the user's private tools repository. If there is none, ask your user which repository to use and register it with `nutshell register`. Never put a private tool inside nutshell itself.
- Owner-specific rules (for example "main checkouts stay clean") belong in private tools, not in the shared ones.

## Create it

`nutshell tool new <name> --source <tool source>` writes `nutshell-<name>` from a template with a working `describe`, makes it executable and runs `describe` once. It refuses if the file already exists. Edit the file it wrote; any language works as long as the file is executable. Add `--kind check` to start from a check instead: its card already declares `--repo` and it prints `{"ok", "applicable", "findings"}`.

## The contract

- **The name is the opt-in.** Only files named `nutshell-<name>` are run during discovery, and only as `nutshell-<name> describe`.
- **`describe` prints the name card** and nothing else: read-only, fast, no side effects, no network. The card gives the name, a one-line summary, each command with its effect (`read`, `write` or `delete`) and whether running it twice is safe, the kind (`tool` or `check`), the tools whose sections must come first (`needs`) and the programs it requires (`requires`), both shown by `nutshell tools` for a private tool, and its level. `nutshell tools` shows the cards of existing tools; copy their shape.
- **Every command prints one JSON object** on stdout and never prompts. Errors are `{"error": {"code", "message"}}` with a non-zero exit.
- **Level 2** (the tool keeps a section of state for this machine; a manifest never carries it): `export` prints the tool's section; `apply` reads a section on stdin and reports `status` (`unchanged`, `changed`, `pending`, `conflict`, `blocked`, `failed`) with `changes`, `pending` and `conflicts`; `apply --dry-run` reports what it would do and writes nothing. Exit codes: 0 for unchanged, changed and pending; 3 for conflict; 4 for blocked; 1 for failed.
- **A check** prints `{"ok", "applicable", "findings": [{"what", "where", "fix"}]}`, and says `applicable: false` when it cannot run where it was asked.
  Exit 0 also when there are findings: nutshell takes a non-zero exit to mean the check itself is broken.
  On a check's card, the read command's words say how `nutshell check` calls it: none to run once, `--repo` to run once per repository, `--agents` to run once with the agents of the manifest's `rules` section, or without a manifest the agents whose rule files nutshell manages.

## Behave like the built-in tools

- Running `apply` twice must give `unchanged` the second time.
- Never overwrite what is there: report a `conflict` with what is there and what you wanted. Take over only with `--replace`, after moving the old one into a backup.
- Never write inside a registered source.
- Never print secrets. nutshell logs each write command and the `changes` your tool reports, as your tool reports them, so put key names and paths in `changes`, never values.
- When something needs a person (a login, a step on a website), report it as `pending` with a stable id and what is needed, instead of failing, and check it again by yourself on the next run, as for a login.
  `nutshell done` marks only the manual entries of manifest sections, which your tool never has; if your user must confirm something your tool cannot check, keep that record in your tool's own state.

## Test and hand over

- Run `nutshell tools` and check that your card shows up without an error.
- Run `apply --dry-run`, then `apply`, then `apply` again on a scratch home (`HOME` pointed at a temporary folder), and check each outcome.
- Commit the tool to the tool source and open a pull request for your user to review. Say what the tool does, which command writes what, and how you tested it. Do not start using it on the real machine until your user has looked at it.
