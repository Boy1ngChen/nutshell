package check

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Boy1ngChen/nutshell/internal/card"
)

// Result is what one check run prints.
type Result struct {
	OK         bool      `json:"ok"`
	Applicable bool      `json:"applicable"`
	Findings   []Finding `json:"findings"`
}

type Finding struct {
	What  string `json:"what"`
	Where string `json:"where"`
	Fix   string `json:"fix"`
}

// Report is one run of one check with the arguments it was given.
type Report struct {
	Check string   `json:"check"`
	Args  []string `json:"args"`
	Result
}

// Tool is a check to run: a built-in when Path is empty, else the
// executable at Path.
type Tool struct {
	Card card.Card
	Path string
}

// Timeout bounds one run of an external check.
var Timeout = 30 * time.Second

// builtins are the checks compiled into nutshell, by card name.
var builtins = map[string]func(args []string) Result{
	"rules-agree":         func(args []string) Result { return RulesAgree(List(args[1])) },
	"no-ai-material":      func(args []string) Result { return keptOut(args[1]) },
	"skills-in-place":     func([]string) Result { return SkillsInPlace() },
	"agent-work-in-place": func([]string) Result { return AgentWorkInPlace() },
}

// List splits the comma-joined agents of --agents.
func List(joined string) []string {
	if joined == "" {
		return []string{}
	}
	return strings.Split(joined, ",")
}

// Run calls each check once per way its card declares, a read command whose
// words are none, --repo (once per repository) or --agents (once, the agents
// joined by commas), and returns every run. A check that cannot be called,
// exits non-zero, prints no result or runs past Timeout is reported as a
// failed run with a finding against the check, never left out; so is a tool
// whose card could not be read, since it may be a check.
func Run(tools []Tool, repos, agents []string) []Report {
	reports := []Report{}
	for _, t := range tools {
		if t.Card.Error != "" {
			reports = append(reports, broken(t, []string{}, "could not describe itself ("+t.Card.Error+"), so nutshell cannot tell whether it is a check"))
			continue
		}
		var calls [][]string
		for _, c := range t.Card.Commands {
			switch {
			case c.Effect != "read":
			case len(c.Args) == 0:
				calls = append(calls, []string{})
			case slices.Equal(c.Args, []string{"--repo"}):
				for _, r := range repos {
					calls = append(calls, []string{"--repo", r})
				}
			case slices.Equal(c.Args, []string{"--agents"}):
				calls = append(calls, []string{"--agents", strings.Join(agents, ",")})
			}
		}
		if calls == nil {
			reports = append(reports, broken(t, []string{}, "declares no read command nutshell can call (no words, --repo or --agents)"))
		}
		for _, args := range calls {
			reports = append(reports, run(t, args))
		}
	}
	return reports
}

// OK is the verdict over all runs: each passed or did not apply.
func OK(reports []Report) bool {
	return !slices.ContainsFunc(reports, func(r Report) bool { return r.Applicable && !r.OK })
}

func run(t Tool, args []string) Report {
	if t.Path == "" {
		return Report{t.Card.Name, args, builtins[t.Card.Name](args)}
	}
	ctx, cancel := context.WithTimeout(context.Background(), Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, t.Path, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = sync.OnceValue(func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) })
	cmd.WaitDelay = 100 * time.Millisecond
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, os.Stderr
	err := cmd.Run()
	switch {
	case ctx.Err() != nil:
		return broken(t, args, fmt.Sprintf("did not finish within %s", Timeout))
	case err != nil && cmd.ProcessState != nil && cmd.ProcessState.ExitCode() > 0:
		return broken(t, args, fmt.Sprintf("exited %d", cmd.ProcessState.ExitCode()))
	case err != nil:
		return broken(t, args, "could not run: "+err.Error())
	}
	var printed struct {
		OK         *bool      `json:"ok"`
		Applicable *bool      `json:"applicable"`
		Findings   *[]Finding `json:"findings"`
	}
	decoder := json.NewDecoder(&out)
	if decoder.Decode(&printed) != nil || printed.OK == nil || printed.Applicable == nil || printed.Findings == nil ||
		decoder.Decode(&struct{}{}) != io.EOF {
		return broken(t, args, `printed no {"ok", "applicable", "findings"} object`)
	}
	return Report{t.Card.Name, args, Result{*printed.OK, *printed.Applicable, *printed.Findings}}
}

// broken is a run that says nothing about the machine, only that the check
// itself needs fixing.
func broken(t Tool, args []string, what string) Report {
	return Report{t.Card.Name, args, Result{false, true, []Finding{{
		What: "the check " + t.Card.Name + " " + what, Where: t.Path, Fix: "fix or remove " + t.Path,
	}}}}
}
