# Agent setup

This folder holds the text that sets up the AI agents on your machines. Keep it in a git repository of your own so every machine gets the same setup.

- `rules/global.md`: the rules every agent reads. Each supported agent's rules file is a link to it, so one edit reaches all of them.
- `skills/`: skills of your own, one folder per skill, each with a `SKILL.md`. nutshell links them into every agent's skill folder.
- `nutshell.json`: the manifest, which says what this machine should look like. `nutshell plan --manifest nutshell.json` shows what is done and what is left.

Work material does not belong here. It lives in `agent-work/`, next to this folder:

- `agent-work/projects/<owner>/notes.md`: how to work in every repository of one GitHub owner, for example how to commit and push.
- `agent-work/projects/<owner>/<repo>/notes.md`: what matters only on this machine in one repository.
- `agent-work/plans/` and `agent-work/handoff/`: plans and handoffs of work in progress.

To move to a new machine, run `nutshell --help` there and follow the `nutshell` skill.
