package manifest

import (
	"encoding/json"
	"os/exec"
	"slices"
)

// Outcome is a tool's apply outcome as plan reads it, from any tool.
type Outcome struct {
	Status    string            `json:"status"`
	Changes   []json.RawMessage `json:"changes"`
	Pending   []json.RawMessage `json:"pending"`
	Conflicts []json.RawMessage `json:"conflicts"`
	Failures  []json.RawMessage `json:"failures"`
	BlockedBy []string          `json:"blocked_by"`
	Error     *Error            `json:"error"`
}

type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Entry is one section in plan's report.
type Entry struct {
	Tool        string            `json:"tool"`
	State       string            `json:"state"`
	Command     string            `json:"command"`
	WouldChange []json.RawMessage `json:"would_change"`
	Pending     []json.RawMessage `json:"pending"`
	Conflicts   []json.RawMessage `json:"conflicts"`
	Failures    []json.RawMessage `json:"failures,omitzero"`
	BlockedBy   []string          `json:"blocked_by"`
	Error       *Error            `json:"error,omitempty"`
}

// pendingEntry is what plan reads of a pending entry: its id, and whether
// the agent marks it with nutshell done instead of the tool checking it.
type pendingEntry struct {
	ID     string `json:"id"`
	Manual bool   `json:"manual"`
}

// Walk derives each section's state from its dry run and the done list,
// the one place that does. Dry runs the tool once per section at most.
type Walk struct {
	Manifest Manifest
	// Path is the manifest file named in each section's command.
	Path string
	// Done holds the ids of manual pending entries already marked done.
	Done []string
	// DryRun runs the tool's apply --dry-run with the section on stdin.
	DryRun  func(Section) Outcome
	entries map[int]*Entry
}

// Plan reports every section in manifest order.
func (w *Walk) Plan() []Entry {
	entries := []Entry{}
	for i := range w.Manifest.Sections {
		entries = append(entries, w.entry(i))
	}
	return entries
}

// Blockers lists what keeps section i from applying: each section it needs
// that is not done, need when a program it requires is missing. A section
// is not dry-run while anything blocks it.
func (w *Walk) Blockers(i int) []string {
	s := w.Manifest.Sections[i]
	needs, requires := Deps(s)
	by := []string{}
	add := func(name string) {
		if !slices.Contains(by, name) {
			by = append(by, name)
		}
	}
	for _, n := range needs {
		j := slices.IndexFunc(w.Manifest.Sections, func(o Section) bool { return o.Tool == n })
		if j >= 0 && j != i && w.entry(j).State != "done" {
			add(n)
		}
	}
	for _, p := range requires {
		if _, err := exec.LookPath(p); err != nil {
			add("need")
		}
	}
	return by
}

// entry is section i's state, worked out once. A section met again while
// its own needs are being worked out is in a cycle and counts as not done.
func (w *Walk) entry(i int) Entry {
	if w.entries == nil {
		w.entries = map[int]*Entry{}
	}
	if e, ok := w.entries[i]; ok {
		return *e
	}
	s := w.Manifest.Sections[i]
	e := &Entry{Tool: s.Tool, State: "blocked", Command: "nutshell " + s.Tool + " apply --manifest " + w.Path,
		WouldChange: []json.RawMessage{}, Pending: []json.RawMessage{}, Conflicts: []json.RawMessage{}}
	w.entries[i] = e
	if e.BlockedBy = w.Blockers(i); len(e.BlockedBy) == 0 {
		o := w.Filter(w.DryRun(s))
		e.State, e.WouldChange, e.Pending, e.Conflicts, e.Failures, e.Error = State(o), o.Changes, o.Pending, o.Conflicts, o.Failures, o.Error
		e.BlockedBy = o.BlockedBy
	}
	for _, list := range []*[]json.RawMessage{&e.WouldChange, &e.Pending, &e.Conflicts} {
		if *list == nil {
			*list = []json.RawMessage{}
		}
	}
	if e.BlockedBy == nil {
		e.BlockedBy = []string{}
	}
	return *e
}

// State is a dry run's outcome as a section state. The tool's status says
// failed (or a status no tool has), blocked or conflict; otherwise its
// lists decide, because a tool
// ranks pending above changed while plan ranks work left above it. A tool
// that ran but left drift still has changes, so it stays to-do.
func State(o Outcome) string {
	switch {
	case o.Error != nil || !slices.Contains([]string{"unchanged", "changed", "pending", "conflict", "blocked"}, o.Status):
		return "failed"
	case o.Status == "blocked":
		return "blocked"
	case o.Status == "conflict":
		return "conflict"
	case len(o.Changes) > 0:
		return "to-do"
	case len(o.Pending) > 0:
		return "pending"
	}
	return "done"
}

// Filter drops the manual pending entries marked done, so they are never
// reported again; an entry the tool checks itself stays, whatever its id. A
// status left pending with nothing pending becomes what the rest of the
// outcome says.
func (w *Walk) Filter(o Outcome) Outcome {
	kept := []json.RawMessage{}
	for _, raw := range o.Pending {
		var p pendingEntry
		if json.Unmarshal(raw, &p) != nil || !p.Manual || !slices.Contains(w.Done, p.ID) {
			kept = append(kept, raw)
		}
	}
	o.Pending = kept
	if o.Status == "pending" && len(kept) == 0 {
		o.Status = "unchanged"
		if len(o.Changes) > 0 {
			o.Status = "changed"
		}
	}
	return o
}

// Manual lists the ids of the manual pending entries in o.
func Manual(o Outcome) []string {
	ids := []string{}
	for _, raw := range o.Pending {
		var p pendingEntry
		if json.Unmarshal(raw, &p) == nil && p.Manual && p.ID != "" {
			ids = append(ids, p.ID)
		}
	}
	return ids
}
