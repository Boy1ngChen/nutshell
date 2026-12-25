package cmd

import (
	"bytes"
	"encoding/json"
	"flag"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Boy1ngChen/nutshell/internal/manifest"
	"github.com/Boy1ngChen/nutshell/internal/need"
)

// fromManifest turns <tool> apply --manifest <file> into the tool's own
// apply, with the tool's section on stdin and the need section widened to
// every program the manifest requires. A section that something blocks is
// refused before the tool runs, as plan would show it.
func fromManifest(args []string) (refusal response, rest []string, refused bool) {
	i := slices.IndexFunc(args, func(a string) bool { return a == "--manifest" || strings.HasPrefix(a, "--manifest=") })
	if _, help := helpFor(args); help || len(args) < 2 || args[1] != "apply" || i < 0 {
		return response{}, args, false
	}
	path, given := strings.CutPrefix(args[i], "--manifest=")
	rest = slices.Delete(slices.Clone(args), i, i+1)
	if !given && i+1 < len(args) {
		path, given = args[i+1], true
		rest = slices.Delete(rest, i, i+1)
	}
	if !given {
		return response{Error: &cliError{"invalid_arguments", "Usage: nutshell <tool> apply --manifest <file>"}}, nil, true
	}
	w, failure := walk(path)
	if failure != nil {
		return *failure, nil, true
	}
	at := slices.IndexFunc(w.Manifest.Sections, func(s manifest.Section) bool { return s.Tool == args[0] })
	if at < 0 {
		return response{Error: &cliError{"invalid_arguments", "The manifest has no " + args[0] + " section."}}, nil, true
	}
	if by := w.Blockers(at); len(by) > 0 {
		return response{Status: "blocked", Changes: []any{}, Pending: []any{}, Conflicts: []any{}, Failures: []any{}, BlockedBy: by}, nil, true
	}
	section, err := sectionFor(w, w.Manifest.Sections[at])
	if err != nil {
		return response{Error: &cliError{"invalid_arguments", err.Error()}}, nil, true
	}
	stdin = bytes.NewReader(section)
	return response{}, rest, false
}

// sectionFor is what a tool reads on stdin for s: the section as written,
// except need's, which names every program the manifest requires.
func sectionFor(w *manifest.Walk, s manifest.Section) ([]byte, error) {
	if s.Tool != "need" {
		return s.Section, nil
	}
	programs, err := manifest.Programs(w.Manifest)
	if err != nil {
		return nil, err
	}
	return json.Marshal(need.Section{Programs: programs})
}

// walk loads the manifest at path for plan, done and apply --manifest.
func walk(path string) (*manifest.Walk, *response) {
	if path == "" {
		return nil, &response{Error: &cliError{"no_manifest", "Name the manifest with --manifest <file>; to check this machine as it is, run nutshell check (exam is for after a move)."}}
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, &response{Error: &cliError{"invalid_arguments", err.Error()}}
	}
	m, err := manifest.Load(abs)
	if err != nil {
		return nil, &response{Error: &cliError{"invalid_arguments", err.Error()}}
	}
	done, err := manifest.Done()
	if err != nil {
		return nil, &response{Error: &cliError{"state_error", err.Error()}}
	}
	w := &manifest.Walk{Manifest: m, Path: abs, Done: done}
	w.DryRun = func(s manifest.Section) manifest.Outcome {
		section, err := sectionFor(w, s)
		if err != nil {
			return manifest.Outcome{Error: &manifest.Error{Code: "invalid_arguments", Message: err.Error()}}
		}
		saved := stdin
		defer func() { stdin = saved }()
		stdin = bytes.NewReader(section)
		data, _ := json.Marshal(command([]string{s.Tool, "apply", "--dry-run"}))
		var o manifest.Outcome
		if json.Unmarshal(data, &o) != nil {
			o = manifest.Outcome{Error: &manifest.Error{Code: "invalid_tool_output", Message: s.Tool + " printed no outcome"}}
		}
		return o
	}
	return w, nil
}

// withoutDone drops the pending entries marked done from a built-in tool's
// apply outcome (rebuild and orca report manual entries). An external
// tool's output passes as it is: done records only manifest entries.
func withoutDone(r response) response {
	done, err := manifest.Done()
	if err != nil || len(done) == 0 || r.raw != nil || r.Error != nil {
		return r
	}
	data, _ := json.Marshal(struct {
		Status  string `json:"status"`
		Changes any    `json:"changes"`
		Pending any    `json:"pending"`
	}{r.Status, r.Changes, r.Pending})
	var o manifest.Outcome
	if json.Unmarshal(data, &o) != nil {
		return r
	}
	w := manifest.Walk{Done: done}
	if kept := w.Filter(o); len(kept.Pending) != len(o.Pending) {
		r.Status, r.Pending = kept.Status, kept.Pending
	}
	return r
}

// manifestFlag reads the one --manifest <file> of plan and done.
func manifestFlag(args []string) (string, bool) {
	flags := flag.NewFlagSet("manifest", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	path := flags.String("manifest", "", "")
	return *path, flags.Parse(args) == nil && flags.NArg() == 0
}
