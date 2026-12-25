package cmd

import (
	"encoding/json"
	"errors"
	"flag"
	"io"

	"github.com/Boy1ngChen/nutshell/internal/orca"
)

const orcaHelp = `Run nutshell orca export to print the orca section {"bots": [{"name", "home", "soul", "memory", "skills",
"tools", "withheld_files", "left_behind"}], "skipped_bots", "orca_bots", "items", "closed_items", "automations", "chats",
"withheld_text"}. bots are the Orca bot homes in ~/.orca/bots (a folder holding SOUL.md or MEMORY.md), read by names
only, never by contents: soul is the file in a registered content source that the home's SOUL.md links to; memory,
skills and tools say whether MEMORY.md and memory/, skills/, and tools/ (the bot's programs) travel, never a
__pycache__/ folder; withheld_files are the credential files among them, which never travel; left_behind is everything
else with the reason, Claude Code's auto memory for the home included. The rest is a snapshot of this computer's Orca
bots (name, id, agent), their open and closed items, every Orca automation and the chats automations run in, read with
Orca's own list commands through $ORCA_CLI_COMMAND (set in Orca's terminals); nothing in Orca changes. Each automation
carries the facts to judge it by: enabled, one_shot (a wait Orca deletes once it fires) and bot_found (here, paired or
none: where its bot was found). A text field that may hold a credential is left out and named in withheld_text; copy
it by hand if you want it. Without $ORCA_CLI_COMMAND the homes are still exported, the rest is empty, and not_asked
says so; a failing Orca fails the export (exit 1). What to carry is yours to decide: delete the entries you do not want
from the manifest before packing.
Before apply, put each bot's MEMORY.md, memory/, skills/ and tools/ in <root>/bots/<name>/ (the move package does,
or copy them there), <root> being the recorded root, else ~/src. Run nutshell orca apply [--dry-run] [--replace]
with the section on stdin: each home's SOUL.md becomes a link to the source file, and memory, skills and tools are
copied in once per machine; a file already there and the same is left, a different one is a conflict (exit 3), and
--replace moves it to a backup first; credential files are never copied. After that the files are the bot's and
apply leaves them alone. A missing carried folder fails (exit 1) and writes nothing for that bot. A home is
restored only after Orca made it: until <home>/bot.json names the bot, the bot is pending ("orca:bot:<name>",
checked by apply itself) with the purpose to give when the user creates it in Orca, and nothing is written there.
Orca's own SOUL.md and MEMORY.md in the new home are conflicts: use --replace once you have seen them; Orca's
bot.json, AGENTS.md and CLAUDE.md are never written. The closed items are written once into the home's
memory/orca-closed-items-<old bot id>.md (those of a bot with no home in the section are not moved). Then, through $ORCA_CLI_COMMAND, apply checks that Orca lists each bot with the id in
its bot.json, sets its agent once as on the old machine, finds or opens each chat its automations ran in, adds its
open items (old number, PR, URL and file links, waiting note, needs-you question) and recreates its automations, all
switched off, with the new chat, item numbers and home paths. An item belongs to the bot whose chat adds it, so run
apply from each bot's own chat; elsewhere that bot's items, and the automations linked to them, are pending
("orca:items:<bot>", "orca:automation:<id>", checked by apply itself). Old and new ids are recorded in nutshell's
orca.json, so a second run creates nothing, and applies started at once take turns; an open item or automation already there with the same title, or name
and prompt, is a conflict that --replace takes as the moved one. What apply does not do is a manual pending entry:
model, effort and paused ("orca:bot-settings:<name>"), switching on each automation that was enabled
("orca:switch-on:<id>"), items and automations with withheld text or a bot elsewhere ("orca:item-by-hand:<uid>",
"orca:automation-by-hand:<id>"), event triggers ("orca:event-automation:<id>") and waits whose deadline passed
("orca:stale-wait:<id>"). Mark each with nutshell done <id> --manifest <file>, in any order, from an Orca terminal
(done finds the entry in apply's dry run, which asks Orca). The outcome also lists
may_be_stale, gone (a recorded thing Orca no longer lists, never recreated) and prompt_edits (each change apply made
to a prompt, and old numbers or worker ids left in it), which do not keep the section from done.`

const orcaUsage = "Usage: nutshell orca export, or nutshell orca apply [--dry-run] [--replace] with the orca section as JSON on stdin"

func orcaFlags() (flags *flag.FlagSet, replace, dryRun *bool) {
	flags = flag.NewFlagSet("orca", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	return flags, flags.Bool("replace", false, ""), flags.Bool("dry-run", false, "")
}

func orcaDryRun(args []string) bool {
	flags, _, dryRun := orcaFlags()
	return flags.Parse(args) == nil && *dryRun
}

func orcaTool(args []string) response {
	if len(args) == 1 && args[0] == "export" {
		s, err := orca.Export()
		if errors.Is(err, orca.ErrHomes) {
			return response{Error: &cliError{"state_error", err.Error()}}
		} else if err != nil {
			return response{Error: &cliError{"orca_failed", err.Error() + "; to export without Orca's items and automations, run it with ORCA_CLI_COMMAND unset"}}
		}
		return response{Bots: s.Bots, SkippedBots: s.SkippedBots, OrcaBots: s.OrcaBots, Items: s.Items, ClosedItems: s.ClosedItems,
			Automations: s.Automations, Chats: s.Chats, WithheldText: s.WithheldText, NotAsked: s.NotAsked}
	}
	flags, replace, dryRun := orcaFlags()
	if len(args) == 0 || args[0] != "apply" || flags.Parse(args[1:]) != nil || flags.NArg() != 0 {
		return response{Error: &cliError{"invalid_arguments", orcaUsage}}
	}
	var s orca.Section
	decoder := json.NewDecoder(stdin)
	decoder.DisallowUnknownFields()
	if decoder.Decode(&s) != nil || decoder.Decode(&struct{}{}) != io.EOF {
		return response{Error: &cliError{"invalid_arguments", orcaUsage}}
	}
	if err := s.Check(); err != nil {
		return response{Error: &cliError{"invalid_arguments", err.Error()}}
	}
	o, err := orca.Apply(s, *replace, *dryRun)
	if err != nil {
		return response{Error: &cliError{"state_error", err.Error()}}
	}
	return response{Status: o.Status, Changes: o.Changes, Pending: o.Pending, Conflicts: o.Conflicts, Failures: o.Failures,
		BlockedBy: o.BlockedBy, WithheldFiles: o.WithheldFiles, SkippedEntries: o.SkippedEntries, MayBeStale: o.MayBeStale, Gone: o.Gone,
		PromptEdits: o.PromptEdits}
}
