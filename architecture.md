# Architecture

nutshell is one Go binary that gives agents small tools to set up, check and move an agent workspace. It is built for agents, not people: every command prints one JSON object, never prompts (but for the one password dialog per machine that `key` shows), and is safe to run twice. Everything is a tool, and the agent is the one who uses them; nutshell never chains tools on its own.

## Its things and my things

nutshell itself holds only general behaviour. Everything personal lives outside it:

- **Text configuration** (rules, skills, notes) lives in the user's own repositories, registered as content sources.
- **Private tools** live in registered tool directories, in any language. They are local to the machine: a move carries a rebuild note for each tool directory, not the directory itself.
- **Machine state** (the register, ownership records, the log, backups) lives under `$XDG_STATE_HOME/nutshell/`.

nutshell changes nothing it does not manage unless the agent explicitly asks for `--replace`, and it hard-codes no user paths.

## Three layers

1. **Contract.** The output envelope and error codes, name cards, discovery, the register of sources, `adopt` (which records an installation made by hand as nutshell's own without touching it), and the runner that logs every write.
2. **Tools.** Built-in tools compiled into the binary (`scout`, `need`, `rules`, `link`, `skill`, `workdir`, `setting`, `plugin`, `review`, `project`, `orca`, `rebuild`, `repo`, `secret`, `key`, and the move tools `pack` and `unpack`), all obeying the same contract as external tools.
3. **The agent's view.** The manifest `nutshell.json`, `export`, `plan`, `check`, `exam`, `tool new` and `init`. These show the agent where things stand; they do not act for it.

The agent sits above the three layers and the machine below them. Data moves in seven steps, numbered the same way in every package's `doc.go` diagram:

```
  agent
    │ (1) nutshell plan            ▲ (6) each section's state
    │ (5) nutshell <tool> apply    │
    ▼                              │
  3. the agent's view
    │ (2) which tool owns this section?
    ▼
  1. contract: register, discover, cards, runner + log, state
    │ (3) apply --dry-run or apply, section on stdin
    ▼                              ▲ (4) outcome JSON
  2. tools: built-in subcommands and nutshell-<name> files
    │ (7) read or change links, config files, git, installers
    ▼
  the machine
```

Only tools touch the machine; the view and the contract write nothing but nutshell's own state folder.

## Where the code lives

`main.go` hands the command line and the bundled skills to `internal/cmd`, which has one file per command (`rulescmd.go` runs `nutshell rules`); tests sit beside the code they test. Every other folder under `internal/` is one package, named after what it does; the tree groups them by the three layers above. `skills/` holds the skills compiled into the binary. A release binary carries its tag, set at build time; `nutshell version` prints it, or the tag `go install` recorded, or `dev` for a build from a checkout.

```
main.go          starts internal/cmd with the bundled skills
internal/cmd/    the command line: one <command>cmd.go per command
internal/
  contract:      card register runner adopt
  tools:         scout need rules link skill workdir setting plugin review
                 project orca bot rebuild repo secret key pack
  shared:        cfgfile credfile ensure (used by several tools)
  agent's view:  manifest check tool starter
skills/          the skills shipped inside the binary
.github/workflows/ci.yml
                 tests every push to main; for a v* tag, builds the four
                 release binaries and publishes them with a checksum file
```

## Tools and name cards

A built-in tool is a subcommand (`nutshell rules ...`). An external tool is an executable named `nutshell-<name>` in a registered tool directory; the name is its opt-in to the contract. Discovery runs only `<tool> describe`, which must be read-only and returns the tool's name card: name, summary, commands (each with its effect, `read`, `write` or `delete`, and whether it is idempotent), kind (`tool` or `check`), the tools whose sections must be applied first (`needs`), the programs it requires, and its contract level. Any other executable in a tool directory is listed by file name only and never run during discovery.

A level-2 tool can `export` its section and `apply` a section read on stdin; a built-in tool's section is part of the manifest, a private tool's stays on its machine. `apply` reports one of `unchanged`, `changed`, `pending`, `conflict`, `blocked` or `failed`. A conflict means something nutshell does not manage is in the way; nothing is touched unless the agent asks for `--replace`, which first moves the existing entry into a backup. A pending entry is work a tool cannot finish alone: either the tool can verify it later (a login, a key), or, for a manifest section, the agent marks it done with `nutshell done <id>` (a step inside another system; the tool marks such an entry `"manual": true`).

A check's card says how `check` may call it: a read command with no words runs once, `--repo` once per repository, `--agents` once with the agents of the manifest's `rules` section, or without a manifest the agents whose rule files nutshell manages. It prints `{"ok", "applicable", "findings"}`, each finding with what is wrong, where, and the fix. A check that exits non-zero, prints anything else or runs longer than 30 seconds fails with a finding against itself, as does a tool whose card cannot be read; it is never skipped. The built-in checks are generic and together prove the standard's files: one rules file every agent reads (`rules-agree`), no AI material in a repository (`no-ai-material`; it applies in `check` and `exam`, and `project adopt` writes its exclude lines, only once the user turns on the setting `project.keep_ai_files_out`), the managed and bundled skills in the agents' skill folders (`skills-in-place`) and the recorded agent-work folder with its fixed folders (`agent-work-in-place`). Owner-specific checks are private tools.

`review` is the standard review process: a separate reviewer with a clean context and read-only access reviews a plan, a diff or one Orca round with nutshell's prompts and answers with the counts line `P0=<n> P1=<n> P2=<n> P3=<n>`. Which reviewers, and their models, are the user's choice: the setting `review.order` lists the CLIs to try in turn (`codex`, `claude`), each with its own model and effort for full reviews and for rounds, and nutshell knows only each one's read-only way to run (Codex's read-only sandbox; Claude with `--safe-mode` and only Read, Grep and Glob, so it reads the change from a patch nutshell writes). Every run starts with the first CLI; the next one runs only when codex says it is out of credits, and nothing remembers that it did. With no order set it fails with `reviewer_not_set`, which tells the agent to ask the user. The result and the review file name the CLI, model and effort that reviewed.

## The manifest and the agent's walk

`nutshell.json` lists what a machine should have, not how to build it: an ordered array of sections, one per built-in tool. `export` writes it on the old machine. The user's own tools, in registered tools sources, stay out of it: they are local to the machine, and a move carries each as a rebuild note (`rebuild scan` lists a tools source as a candidate); a manifest that holds a section of any other tool is refused with that advice. On a new machine the agent walks it:

1. `nutshell plan` reads the manifest and dry-runs each section, reporting it as `done`, `pending`, `to-do`, `conflict`, `blocked` or `failed`, with the exact command for that section. It changes nothing on the machine. The agents' own CLIs, which plan calls to list plugins and to ask whether they are logged in, may refresh their own caches and files. For each SSH key place in the secret section, plan logs in with nothing but that key (no prompt), which takes up to ten seconds for a place it cannot reach.
2. The agent picks a section and runs that tool's `apply`, then reads the outcome and decides about any conflict.
3. The agent runs `plan` again to confirm the section is now done.

A section is `blocked`, and not dry-run, while a section in its `needs` is not done, or a program it requires is missing; a built-in tool's requires come from its section, so trimming a section trims them, and `need` installs its own programs plus every program the other sections require. `apply --manifest` refuses a blocked section the same way. There is no progress file; `plan` derives everything from dry runs and recorded state. `exam` passes after a move when every check passes and every section is done, except the setting, plugin and need sections, which it lists without counting: their values are the user's choice and may differ from the old machine on purpose. On the machine in daily use, `check` is the command.

A machine with no move package starts from `init <dir>`, which writes a starter setup folder (generic rules, a README, an empty `skills/`) and a starter manifest into an empty `<dir>` and registers `<dir>` as the local content source `setup`; a source registered where it is, with the same kind and git URL, counts as present wherever the root is, which also covers the checkouts adopt registers. The starter manifest leaves `review.order` `null`, which the setting tool reports as pending until it is set (review itself then names each listed CLI's missing model and effort), and asks for the bundled skills as every export does.

## Safety

nutshell never prints or packs credentials, refuses URLs with credentials in them, removes only links it recorded as its own, and backs up before replacing anything. Nothing writes inside a registered source except `tool new`, which only creates the one new file it names. Keys are created fresh on each machine and never copied.
