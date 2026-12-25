package cmd

import (
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/Boy1ngChen/nutshell/internal/manifest"
	"github.com/Boy1ngChen/nutshell/internal/rebuild"
	"github.com/Boy1ngChen/nutshell/internal/register"
)

const rebuildHelp = `Run nutshell rebuild scan to list what may need rebuilding on a new machine, found by name and place only, never by
content: user systemd units and drop-ins, launchd agents, each registered tools source ("tool-source:<name>"),
everything in ~/.local/bin (links with their targets), the crontab when it has jobs, and autostart entries; each is
noted, skipped or missing. A bot's tools/ is no candidate: it moves with the bot.
A user's own tools are rebuilt, not copied: for each candidate, write a rebuild note, a Markdown prompt with exactly
the headings ## What the user wants, ## Purpose, ## End-to-end behaviour, ## How to verify and ## What a rewrite
cannot recover, in that order, and store it with nutshell rebuild note <name> --covers <id> [--covers <id>]...
--file <note.md> (lines with credential words are reported as may_hold_credentials; the note is stored anyway, so
never write a value); or mark it with nutshell rebuild skip <id> --reason <text>. nutshell rebuild forget
<name-or-id> removes a note or a mark, and nutshell rebuild show <name> [--manifest <file>] prints a note. Run
nutshell rebuild export to print the rebuild section {"notes", "skips", "missing"}: the notes from nutshell's state,
the marks, and every candidate with neither. Run nutshell rebuild apply [--dry-run] with that section on stdin to
list one manual pending entry per note ("rebuild:<name>") and per missing candidate ("rebuild:missing:<id>"); it
runs and writes nothing. Rebuild each from its note your own way, run its checks, then mark it with nutshell done
<id> --manifest <file>.`

const rebuildUsage = "Usage: nutshell rebuild scan, rebuild note <name> --covers <id>... --file <note.md>, rebuild skip <id> --reason <text>, " +
	"rebuild forget <name-or-id>, rebuild show <name> [--manifest <file>], rebuild export, or rebuild apply [--dry-run] with the section on stdin"

func rebuildTool(args []string) response {
	fail := func(err error) response {
		if errors.Is(err, register.ErrInvalid) {
			return response{Error: &cliError{"invalid_arguments", err.Error()}}
		}
		return response{Error: &cliError{"state_error", err.Error()}}
	}
	changed := func(c bool) string {
		if c {
			return "changed"
		}
		return "unchanged"
	}
	flags := flag.NewFlagSet("rebuild", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var covers []string
	flags.Func("covers", "", func(v string) error { covers = append(covers, v); return nil })
	file, reason, path := flags.String("file", "", ""), flags.String("reason", "", ""), flags.String("manifest", "", "")
	flags.Bool("dry-run", false, "")
	// only reports whether every flag given is one the subcommand takes.
	allowed := map[string][]string{"note": {"covers", "file"}, "skip": {"reason"}, "show": {"manifest"}, "apply": {"dry-run"}}
	only := func() bool {
		ok := true
		flags.Visit(func(f *flag.Flag) { ok = ok && slices.Contains(allowed[args[0]], f.Name) })
		return ok
	}
	// positional reads the one argument a command names before its flags.
	positional := func() (string, bool) {
		if len(args) < 2 || strings.HasPrefix(args[1], "-") || flags.Parse(args[2:]) != nil || flags.NArg() != 0 || !only() {
			return "", false
		}
		return args[1], true
	}
	switch {
	case len(args) == 1 && args[0] == "scan":
		found, err := rebuild.Scan()
		if err != nil {
			return fail(err)
		}
		return response{Candidates: found}
	case len(args) == 1 && args[0] == "export":
		s, err := rebuild.Export()
		if err != nil {
			return fail(err)
		}
		return response{Notes: s.Notes, Skips: s.Skips, Missing: s.Missing}
	case len(args) > 0 && args[0] == "note":
		name, ok := positional()
		if !ok || *file == "" {
			break
		}
		text, err := os.ReadFile(*file)
		if err != nil {
			return response{Error: &cliError{"invalid_arguments", err.Error()}}
		}
		r, err := rebuild.SaveNote(name, covers, string(text))
		if err != nil {
			return fail(err)
		}
		return response{Status: changed(r.Changed), NotSeen: r.NotSeen, MayHoldCreds: r.MayHoldCredentials}
	case len(args) > 0 && args[0] == "skip":
		id, ok := positional()
		if !ok {
			break
		}
		c, err := rebuild.MarkSkipped(id, *reason)
		if err != nil {
			return fail(err)
		}
		return response{Status: changed(c)}
	case len(args) > 0 && args[0] == "forget":
		key, ok := positional()
		if !ok {
			break
		}
		c, err := rebuild.Forget(key)
		if err != nil {
			return fail(err)
		}
		return response{Status: changed(c)}
	case len(args) > 0 && args[0] == "show":
		name, ok := positional()
		if !ok {
			break
		}
		if *path == "" {
			text, err := rebuild.Show(name)
			if err != nil {
				return fail(err)
			}
			return response{Name: name, Text: text}
		}
		m, err := manifest.Load(*path)
		if err != nil {
			return response{Error: &cliError{"invalid_arguments", err.Error()}}
		}
		for _, sec := range m.Sections {
			var s rebuild.Section
			if sec.Tool != "rebuild" || json.Unmarshal(sec.Section, &s) != nil {
				continue
			}
			for _, n := range s.Notes {
				if n.Name == name {
					return response{Name: name, Text: n.Text}
				}
			}
		}
		return response{Error: &cliError{"invalid_arguments", "the manifest has no rebuild note called " + name}}
	case len(args) > 0 && args[0] == "apply":
		if flags.Parse(args[1:]) != nil || flags.NArg() != 0 || !only() {
			break
		}
		var s rebuild.Section
		decoder := json.NewDecoder(stdin)
		decoder.DisallowUnknownFields()
		if decoder.Decode(&s) != nil || decoder.Decode(&struct{}{}) != io.EOF {
			break
		}
		if err := s.Check(); err != nil {
			return response{Error: &cliError{"invalid_arguments", err.Error()}}
		}
		o := rebuild.Apply(s)
		return response{Status: o.Status, Changes: o.Changes, Pending: o.Pending, Conflicts: o.Conflicts, Failures: o.Failures, BlockedBy: o.BlockedBy}
	}
	return response{Error: &cliError{"invalid_arguments", rebuildUsage}}
}
