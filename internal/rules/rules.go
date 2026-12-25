package rules

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/Boy1ngChen/nutshell/internal/adopt"
	"github.com/Boy1ngChen/nutshell/internal/ensure"
	"github.com/Boy1ngChen/nutshell/internal/register"
)

// agents are the supported agents and where each reads its rules, in HOME.
var agents = []struct{ name, path string }{
	{"claude", ".claude/CLAUDE.md"}, {"codex", ".codex/AGENTS.md"}, {"agy", ".gemini/config/GEMINI.md"},
}

// Paths are the rule files rules manages, relative to HOME.
func Paths() []string {
	var paths []string
	for _, a := range agents {
		paths = append(paths, a.path)
	}
	return paths
}

// Path is where agent reads its rules, relative to HOME.
func Path(agent string) (string, bool) {
	for _, a := range agents {
		if a.name == agent {
			return a.path, true
		}
	}
	return "", false
}

// Linked lists, in the order above, the agents whose rule file is a link
// nutshell manages (rules linked it or adopt took it over).
func Linked() ([]string, error) {
	home, err := ensure.Home()
	if err != nil {
		return nil, err
	}
	links, err := adopt.Links()
	if err != nil {
		return nil, err
	}
	linked := []string{}
	for _, a := range agents {
		if slices.ContainsFunc(links, func(l adopt.Link) bool { return l.Path == home+"/"+a.path }) {
			linked = append(linked, a.name)
		}
	}
	return linked, nil
}

// Section is the rules part of the manifest: every listed agent's rule file
// is a link to path in the registered content source.
type Section struct {
	Source string   `json:"source,omitempty"`
	Path   string   `json:"path,omitempty"`
	Agents []string `json:"agents"`
}

// Outcome is apply's report. Status is derived from the lists.
type Outcome struct {
	Status    string     `json:"status"`
	Changes   []Change   `json:"changes"`
	Pending   []string   `json:"pending"`
	Conflicts []Conflict `json:"conflicts"`
	Failures  []Failure  `json:"failures"`
	BlockedBy []string   `json:"blocked_by"`
}

type Change struct {
	Agent  string `json:"agent"`
	Path   string `json:"path"`
	Action string `json:"action"`
	Target string `json:"target"`
	Backup string `json:"backup,omitempty"`
}

type Conflict struct {
	Agent  string `json:"agent"`
	Path   string `json:"path"`
	Target string `json:"target"`
	Reason string `json:"reason"`
}

type Failure struct {
	Agent   string `json:"agent,omitempty"`
	Message string `json:"message"`
}

// Check reports a section that cannot be applied anywhere: an unknown or
// repeated agent, or a path that is not plainly inside its source.
func (s Section) Check() error {
	for i, a := range s.Agents {
		if !slices.ContainsFunc(agents, func(k struct{ name, path string }) bool { return k.name == a }) {
			return fmt.Errorf("agent %d is not one of claude, codex, agy", i+1)
		}
		if slices.Index(s.Agents, a) != i {
			return errors.New(a + " is listed twice")
		}
	}
	if len(s.Agents) > 0 && (s.Source == "" || s.Path == "" || filepath.IsAbs(s.Path) || !filepath.IsLocal(s.Path)) {
		return errors.New("a section with agents needs a source and a relative path inside it")
	}
	return nil
}

// Export finds the first agent, in the order claude, codex, agy, whose rule
// file links to a file in a registered content source, and returns that file
// for all three agents, so they always share one. With none, the section is
// empty.
func Export() (Section, error) {
	home, err := ensure.Home()
	if err != nil {
		return Section{}, err
	}
	sources, err := register.Load()
	if err != nil {
		return Section{}, err
	}
	for _, a := range agents {
		link := home + "/" + a.path
		target, err := os.Readlink(link)
		if err != nil {
			continue
		}
		if !filepath.IsAbs(target) {
			dir, _ := filepath.Split(link)
			target = ensure.Resolved(dir) + "/" + target
		}
		if info, err := os.Stat(target); err != nil || !info.Mode().IsRegular() {
			continue
		}
		for _, s := range sources {
			if rel, ok := ensure.Inside(s, target); ok {
				return Section{s.Name, rel, []string{"claude", "codex", "agy"}}, nil
			}
		}
	}
	return Section{Agents: []string{}}, nil
}

// Apply links each agent's rule file to the section's file. Something else in
// place is a conflict and stays, unless replace moves it into a backup first.
// A dry run reports the same and changes nothing. Links that are right after
// a real apply are recorded as managed.
func Apply(s Section, replace, dryRun bool) (Outcome, error) {
	o := Outcome{Changes: []Change{}, Pending: []string{}, Conflicts: []Conflict{}, Failures: []Failure{}, BlockedBy: []string{}}
	if len(s.Agents) == 0 {
		o.Status = o.status()
		return o, nil
	}
	home, err := ensure.Home()
	if err != nil {
		return Outcome{}, err
	}
	sources, err := register.Load()
	if err != nil {
		return Outcome{}, err
	}
	i := slices.IndexFunc(sources, func(r register.Source) bool { return r.Name == s.Source })
	switch {
	case i < 0:
		o.BlockedBy = append(o.BlockedBy, "register")
	case sources[i].Kind != "content":
		o.Failures = append(o.Failures, Failure{Message: s.Source + " is a tools source, not a content source"})
	}
	if i < 0 || len(o.Failures) > 0 {
		o.Status = o.status()
		return o, nil
	}
	target := sources[i].Path + "/" + filepath.Clean(s.Path)
	if info, err := os.Stat(target); err != nil || !info.Mode().IsRegular() {
		o.Failures = append(o.Failures, Failure{Message: "source " + s.Source + " has no file " + s.Path})
	} else if _, ok := ensure.Inside(sources[i], target); !ok {
		o.Failures = append(o.Failures, Failure{Message: s.Path + " leads outside source " + s.Source})
	}
	if len(o.Failures) > 0 {
		o.Status = o.status()
		return o, nil
	}
	var managed []adopt.Link
	for _, a := range agents {
		if !slices.Contains(s.Agents, a.name) {
			continue
		}
		link := home + "/" + a.path
		if ensure.Through(target, link) {
			o.Failures = append(o.Failures, Failure{a.name, "the source file " + s.Path + " is reached through the rule file"})
			continue
		}
		if name, ok := ensure.InSource(link, sources); ok {
			o.Failures = append(o.Failures, Failure{a.name, "the rule file lies inside source " + name})
			continue
		}
		r := ensure.Link(link, target, replace, dryRun)
		switch {
		case r.Err != nil:
			o.Failures = append(o.Failures, Failure{a.name, r.Err.Error()})
		case r.Conflict != "":
			o.Conflicts = append(o.Conflicts, Conflict{a.name, link, target, r.Conflict + " is in place; use --replace to move it to a backup"})
		case r.Action != "":
			o.Changes = append(o.Changes, Change{a.name, link, r.Action, target, r.Backup})
		}
		if r.Right() {
			managed = append(managed, adopt.Link{Path: link, Target: target, Source: s.Source})
		}
	}
	if !dryRun && len(managed) > 0 {
		if err := adopt.Record(managed); err != nil {
			o.Failures = append(o.Failures, Failure{Message: "the links are in place, but recording them as managed failed: " + err.Error()})
		}
	}
	o.Status = o.status()
	return o, nil
}

func (o Outcome) status() string {
	switch {
	case len(o.Failures) > 0:
		return "failed"
	case len(o.BlockedBy) > 0:
		return "blocked"
	case len(o.Conflicts) > 0:
		return "conflict"
	case len(o.Changes) > 0:
		return "changed"
	}
	return "unchanged"
}
