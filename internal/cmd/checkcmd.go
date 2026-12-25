package cmd

import (
	"encoding/json"
	"flag"
	"io"
	"slices"

	"github.com/Boy1ngChen/nutshell/internal/card"
	"github.com/Boy1ngChen/nutshell/internal/check"
	"github.com/Boy1ngChen/nutshell/internal/manifest"
	"github.com/Boy1ngChen/nutshell/internal/register"
	"github.com/Boy1ngChen/nutshell/internal/rules"
)

const checkHelp = `Run nutshell check [--manifest <file>] [--repo <path> ...] to run every check: the built-in rules-agree,
no-ai-material, skills-in-place and agent-work-in-place, which together prove the standard's files, and each kind:
check tool of a registered tools source (a name already taken is left to the first). no-ai-material applies only when
the setting project.keep_ai_files_out is true (off until you run nutshell setting set project.keep_ai_files_out
true). Each gets only what its card declares: no words once, --repo once per repository (the current directory when
none is given), --agents once with the agents of the manifest's rules section, or without --manifest the agents whose
rule file is a managed link (rules linked it or adopt took it over). It prints {"ok", "checks": [{"check", "args",
"ok", "applicable", "findings": [{"what", "where", "fix"}]}]}. ok is false when a run that applies did not pass or a
tools source could not be read (listed under skipped). A check that exits non-zero, prints no such object or runs
longer than 30 seconds, and a tool whose card could not be read, is a failed run with a finding against it. Exit 1
with no error object means a check did not pass, not that the command failed.`

const examHelp = `Run nutshell exam --manifest <file> [--repo <path> ...] after a move, to see whether this machine holds what the
manifest carried: it runs check with that manifest and plan, and prints {"ok", "checks", "sections"} as check and plan
print them. ok is true only when check passes and every section is done; setting, plugin and need sections are listed
with their state but do not decide ok, because you set those by the user's preference and they may differ from the old
machine on purpose. On the machine you work on every day, run nutshell check instead. Exit 1 with no error object means
the exam did not pass, not that the command failed.`

const builtinCheckHelp = `Run nutshell rules-agree --agents claude,codex,agy to check that the rule file of every listed agent is a link
leading to the same file; with no agents it does not apply. Run nutshell no-ai-material --repo <path> to check that
the repository holding <path> (the current directory when not given) tracks no CLAUDE.md, AGENTS.override.md,
GEMINI.md or .claude/, whatever project.keep_ai_files_out says; outside a repository it does not apply.
Run nutshell skills-in-place to check that every managed skill link is in place and leads to a SKILL.md, and that the
bundled skills are linked into every agent's skill folder as nutshell skill bundled leaves them (a skill of the
user's own under a bundled skill's name is left to the user). Run nutshell agent-work-in-place to check that an
agent-work folder is recorded and holds plans, handoff, projects, reports, notes and backups. Each prints {"ok",
"applicable", "findings": [{"what", "where", "fix"}]} and exits 0 also when it finds something.`

// checkTool runs check, or exam when args[0] is exam: every check with
// the repositories given and the agents of the manifest's rules section, or
// without a manifest the agents whose rule files nutshell manages, and for
// exam also the plan of that manifest. Not passing exits 1 with the
// result printed as usual.
func checkTool(args []string) response {
	usage := "Usage: nutshell check [--manifest <file>] [--repo <path> ...]"
	if args[0] == "exam" {
		usage = "Usage: nutshell exam --manifest <file> [--repo <path> ...]"
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	path := flags.String("manifest", "", "")
	var repos []string
	flags.Func("repo", "", func(r string) error { repos = append(repos, r); return nil })
	if flags.Parse(args[1:]) != nil || flags.NArg() != 0 {
		return response{Error: &cliError{"invalid_arguments", usage}}
	}
	if len(repos) == 0 {
		repos = []string{"."}
	}
	var w *manifest.Walk
	agents := []string{}
	if *path == "" && args[0] == "check" {
		var err error
		if agents, err = rules.Linked(); err != nil {
			return response{Error: &cliError{"state_error", err.Error()}}
		}
	} else {
		var failure *response
		if w, failure = walk(*path); failure != nil {
			return *failure
		}
		at := slices.IndexFunc(w.Manifest.Sections, func(s manifest.Section) bool { return s.Tool == "rules" })
		if at >= 0 {
			var s rules.Section
			if err := json.Unmarshal(w.Manifest.Sections[at].Section, &s); err != nil {
				return response{Error: &cliError{"invalid_arguments", "the rules section: " + err.Error()}}
			}
			agents = s.Agents
		}
	}
	tools, skipped, err := checks()
	if err != nil {
		return response{Error: &cliError{"state_error", err.Error()}}
	}
	check.BundledSkills = bundledSkills
	reports := check.Run(tools, repos, agents)
	ok := check.OK(reports) && len(skipped) == 0
	r := response{Checks: reports}
	if len(skipped) > 0 {
		r.Skipped = skipped
	}
	if args[0] == "exam" {
		sections := w.Plan()
		// Settings, plugins and programs are set by the user's preference and
		// may differ from the old machine on purpose; exam lists them only.
		ok = ok && !slices.ContainsFunc(sections, func(e manifest.Entry) bool {
			return e.State != "done" && !slices.Contains([]string{"setting", "plugin", "need"}, e.Tool)
		})
		r.Sections = sections
	}
	r.OK = &ok
	if !ok {
		r.code = 1
	}
	return r
}

// checks lists every check: the built-in ones, then each registered tools
// source's in order, leaving out a name already taken. A tool whose card
// could not be read is kept, since it may be a check. A source that cannot be
// read is skipped and listed.
func checks() ([]check.Tool, []skippedSource, error) {
	sources, err := register.Load()
	if err != nil {
		return nil, nil, err
	}
	var tools []check.Tool
	taken := func(name string) bool {
		return slices.ContainsFunc(tools, func(t check.Tool) bool { return t.Card.Name == name })
	}
	for _, c := range card.Builtins() {
		if c.Kind == "check" {
			tools = append(tools, check.Tool{Card: c})
		}
	}
	var skipped []skippedSource
	for _, s := range sources {
		if s.Kind != "tools" {
			continue
		}
		cards, err := card.Scan(s.Path)
		if err != nil {
			skipped = append(skipped, skippedSource{s.Name, s.Path, err.Error()})
		}
		for _, c := range cards {
			if (c.Kind == "check" || c.Error != "") && !taken(c.Name) {
				tools = append(tools, check.Tool{Card: c, Path: s.Path + "/nutshell-" + c.Name})
			}
		}
	}
	return tools, skipped, nil
}

// builtinCheck runs one built-in check on its own.
func builtinCheck(args []string) response {
	var r check.Result
	switch args[0] {
	case "skills-in-place", "agent-work-in-place":
		if len(args) != 1 {
			return response{Error: &cliError{"invalid_arguments", "Usage: nutshell " + args[0]}}
		}
		check.BundledSkills = bundledSkills
		r = check.AgentWorkInPlace()
		if args[0] == "skills-in-place" {
			r = check.SkillsInPlace()
		}
	default:
		flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
		flags.SetOutput(io.Discard)
		name, value, usage := "agents", "", "Usage: nutshell rules-agree --agents <agent,...>"
		if args[0] == "no-ai-material" {
			name, value, usage = "repo", ".", "Usage: nutshell no-ai-material --repo <path>"
		}
		flags.StringVar(&value, name, value, "")
		if flags.Parse(args[1:]) != nil || flags.NArg() != 0 {
			return response{Error: &cliError{"invalid_arguments", usage}}
		}
		r = check.NoAIMaterial(value)
		if args[0] == "rules-agree" {
			r = check.RulesAgree(check.List(value))
		}
	}
	return response{OK: &r.OK, Applicable: &r.Applicable, Findings: r.Findings}
}
