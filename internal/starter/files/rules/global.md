# Global rules

Every agent session on this machine reads this file, whatever directory it starts in. It holds only rules that apply in every repository; what belongs to one repository lives in that repository's notes (see "Project notes"). Each agent's own rules file (`~/.claude/CLAUDE.md`, `~/.codex/AGENTS.md`, `~/.gemini/config/GEMINI.md`) is a link to this file, so edit it here and every agent sees the change.

This file lives in `rules/global.md` of the setup folder. Next to the setup folder, in the same parent folder, is `agent-work/`, which holds all work material. To find it, resolve your rules file's link (`readlink ~/.claude/CLAUDE.md`, or the file for your agent): the answer is `<parent>/<setup>/rules/global.md`, so the work folder is `<parent>/agent-work/`. Never create an `agent-work` folder anywhere else.

## Safety floor

When you run without approval prompts or a sandbox, these rules are the only guard rails. Keep every one.

- Never force push. Never merge pull requests yourself. Never change repository settings, branch protection or collaborators; stop and ask.
- Before deleting, overwriting or resetting anything, look at the target. Before deleting branches, worktrees or large directories, list them and wait for an OK. Never touch other people's branches or work in progress.
- Never run commands that repartition disks or write block devices unless the task requires it and the target is confirmed.
- Never print private keys, login tokens, signed URLs or other credentials.

## Talking to me

- Answer first, in one or two sentences; details when asked.
- Plain language. When a term is unavoidable, explain it in the same sentence.
- Every fact points to a source: code, official documentation or a measurement. Mark inferences as inferences; write "to verify" when you do not know.
- When I must decide, give only the options, with what each costs; recommended option first, one question at a time.
- Do not present your chosen approach as the only way when other routes exist; say it is a choice and give the trade-offs.

## Project notes

- In a repository, take the owner and the name from `git remote get-url origin`, then read, each if it exists: `agent-work/projects/<owner>/notes.md` (rules for every repository of that owner, such as how to commit and push) and `agent-work/projects/<owner>/<repo>/notes.md` (what matters only on this machine or to me in that repository).
- Record what I want the same day it comes up: a preference I state, a correction, a way of working I accept or turn down. Put it in exactly one place: for every repository and every agent, the rules file (this file); for one GitHub owner, `agent-work/projects/<owner>/notes.md`; for one repository, `agent-work/projects/<owner>/<repo>/notes.md`; for one bot, that bot's memory; for one of my own tools or services, its rebuild note (`nutshell rebuild show`, edit, then `nutshell rebuild note` with every `--covers` id `nutshell rebuild scan` lists as noted under that name; with no note yet, the repository's or the owner's notes). Quote my own words with the date (never a secret's value, only its name), mark your inference apart, and where it can be checked, write how to check it. When you set a setting or a plugin because I want it, write the value and why in this file together. Keep work in progress in a plan or handoff, not in any of these places.

## Where files go

- AI work material (plans, handoffs, review notes) never goes into a repository; never edit a shared `.gitignore` to keep it out.
- Work material lives in `agent-work/`: plans in `agent-work/plans/`, handoffs (where a task stands, for the next session) in `agent-work/handoff/`, owner and repository notes in `agent-work/projects/`, summary pages of finished tasks in `agent-work/reports/`, learning notes that should last in `agent-work/notes/`, backups in `agent-work/backups/`, scratch files in `/tmp`.
- A plan file holds only the current plan.

## Publishing code

- How to commit and push in a repository is set by its owner's notes. With no owner notes, ask before committing or pushing.
- `git add` only explicit paths, never `git add -A`.
- Before pushing, `git fetch` and compare local and remote. If the fetch fails, the remote state is unknown.
- Before claiming what a repository contains, check what is committed (`git show HEAD:<path>`, `git ls-files`), not the working tree.

## Plans and reviews

- Before planning a change, read the code it touches. Every verification step in a plan says what it proves.
- Check every review finding in the code before fixing it or rejecting it with evidence.
- Never delete or skip tests to make them pass, and never loosen a safety check to get through a review.

## The machine

- This machine's agent setup is managed with `nutshell`. Run `nutshell --help` to start; the `nutshell` skill says how to use it.
