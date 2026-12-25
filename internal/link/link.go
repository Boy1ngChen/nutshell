package link

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Boy1ngChen/nutshell/internal/adopt"
	"github.com/Boy1ngChen/nutshell/internal/bot"
	"github.com/Boy1ngChen/nutshell/internal/ensure"
	"github.com/Boy1ngChen/nutshell/internal/register"
	"github.com/Boy1ngChen/nutshell/internal/rules"
	"github.com/Boy1ngChen/nutshell/internal/skill"
)

// Entry is one link: dest in HOME, written ~/..., pointing at path in a
// registered content source.
type Entry struct {
	Dest   string `json:"dest"`
	Source string `json:"source"`
	Path   string `json:"path"`
}

// Section is the link part of the manifest.
type Section struct {
	Links []Entry `json:"links"`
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
	Dest   string `json:"dest"`
	Action string `json:"action"`
	Target string `json:"target"`
	Backup string `json:"backup,omitempty"`
}

type Conflict struct {
	Dest   string `json:"dest"`
	Target string `json:"target"`
	Reason string `json:"reason"`
}

type Failure struct {
	Dest    string `json:"dest"`
	Message string `json:"message"`
}

// Listed is one managed link as it stands now: linked, missing, or changed
// when something else is in its place.
type Listed struct {
	Dest   string `json:"dest"`
	Source string `json:"source"`
	Target string `json:"target"`
	State  string `json:"state"`
}

// Check reports a section that cannot be applied anywhere: a destination
// outside HOME, listed twice or owned by another tool, or an entry without a
// source and a relative path inside it.
func (s Section) Check() error {
	for i, e := range s.Links {
		dest, ok := ensure.Dest(e.Dest)
		switch {
		case !ok || dest != e.Dest:
			return errors.New("dest " + e.Dest + " is not a clean path inside HOME written ~/...")
		case owner(dest) != "":
			return errors.New(dest + " belongs to the " + owner(dest) + " tool")
		case slices.IndexFunc(s.Links, func(o Entry) bool { return o.Dest == e.Dest }) != i:
			return errors.New(dest + " is listed twice")
		case e.Source == "" || e.Path == "" || filepath.IsAbs(e.Path) || !filepath.IsLocal(e.Path):
			return errors.New(dest + " needs a source and a relative path inside it")
		}
	}
	return nil
}

// owner names the other tool that manages dest, if one does.
func owner(dest string) string {
	rel := strings.TrimPrefix(dest, "~/")
	switch {
	case slices.Contains(rules.Paths(), rel):
		return "rules"
	case skill.Owns(rel):
		return "skill"
	case bot.Owns(rel):
		return "orca"
	}
	return ""
}

// Apply makes each entry's link. Something else in place is a conflict and
// stays, unless replace moves it into a backup first. A dry run reports the
// same and changes nothing. Links that are right after a real apply are
// recorded as managed. A source that is not registered blocks the whole
// section.
func Apply(s Section, replace, dryRun bool) (Outcome, error) {
	o := Outcome{Changes: []Change{}, Pending: []string{}, Conflicts: []Conflict{}, Failures: []Failure{}, BlockedBy: []string{}}
	if len(s.Links) == 0 {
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
	find := func(name string) int {
		return slices.IndexFunc(sources, func(r register.Source) bool { return r.Name == name })
	}
	if slices.ContainsFunc(s.Links, func(e Entry) bool { return find(e.Source) < 0 }) {
		o.BlockedBy = append(o.BlockedBy, "register")
		o.Status = o.status()
		return o, nil
	}
	var managed []adopt.Link
	for _, e := range s.Links {
		src := sources[find(e.Source)]
		target := src.Path
		if p := filepath.Clean(e.Path); p != "." {
			target += "/" + p
		}
		link := home + "/" + strings.TrimPrefix(e.Dest, "~/")
		if src.Kind != "content" {
			o.Failures = append(o.Failures, Failure{e.Dest, e.Source + " is a tools source, not a content source"})
			continue
		}
		if _, ok := ensure.Inside(src, target); !ok {
			o.Failures = append(o.Failures, Failure{e.Dest, "source " + e.Source + " has no " + e.Path + " inside it"})
			continue
		}
		if ensure.Through(target, link) {
			o.Failures = append(o.Failures, Failure{e.Dest, "source " + e.Source + "'s " + e.Path + " is reached through " + e.Dest})
			continue
		}
		if name, ok := ensure.InSource(link, sources); ok {
			o.Failures = append(o.Failures, Failure{e.Dest, e.Dest + " lies inside source " + name})
			continue
		}
		if name, ok := ensure.Holds(link, sources); ok {
			o.Failures = append(o.Failures, Failure{e.Dest, "source " + name + " is at " + e.Dest})
			continue
		}
		r := ensure.Link(link, target, replace, dryRun)
		switch {
		case r.Err != nil:
			o.Failures = append(o.Failures, Failure{e.Dest, r.Err.Error()})
		case r.Conflict != "":
			o.Conflicts = append(o.Conflicts, Conflict{e.Dest, target, r.Conflict + " is in place; use --replace to move it to a backup"})
		case r.Action != "":
			o.Changes = append(o.Changes, Change{e.Dest, r.Action, target, r.Backup})
		}
		if r.Right() {
			managed = append(managed, adopt.Link{Path: link, Target: target, Source: e.Source})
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

// mine returns the managed links no other tool owns, the links to the
// bundled skills left out, with each one's place in HOME written ~/...
func mine() ([]adopt.Link, []string, error) {
	if _, err := ensure.Home(); err != nil {
		return nil, nil, err
	}
	links, err := adopt.Links()
	if err != nil {
		return nil, nil, err
	}
	var kept []adopt.Link
	var dests []string
	for _, l := range links {
		if dest, ok := ensure.Dest(l.Path); ok && owner(dest) == "" && l.Source != skill.BundledSource {
			kept, dests = append(kept, l), append(dests, dest)
		}
	}
	return kept, dests, nil
}

// Export returns the managed links that still point at their target inside
// a registered content source.
func Export() (Section, error) {
	links, dests, err := mine()
	if err != nil {
		return Section{}, err
	}
	sources, err := register.Load()
	if err != nil {
		return Section{}, err
	}
	s := Section{Links: []Entry{}}
	for i, l := range links {
		if current, _ := os.Readlink(l.Path); current != l.Target {
			continue
		}
		j := slices.IndexFunc(sources, func(r register.Source) bool { return r.Name == l.Source })
		if j < 0 {
			continue
		}
		target := l.Target
		if !filepath.IsAbs(target) {
			dir, _ := filepath.Split(l.Path)
			target = ensure.Resolved(dir) + "/" + target
		}
		if rel, ok := ensure.Inside(sources[j], target); ok {
			s.Links = append(s.Links, Entry{dests[i], l.Source, rel})
		}
	}
	return s, nil
}

// List returns every managed link no other tool owns, with its state.
func List() ([]Listed, error) {
	links, dests, err := mine()
	if err != nil {
		return nil, err
	}
	listed := []Listed{}
	for i, l := range links {
		state := "linked"
		if current, err := os.Readlink(l.Path); err != nil {
			if _, err := os.Lstat(l.Path); err != nil {
				state = "missing"
			} else {
				state = "changed"
			}
		} else if current != l.Target {
			state = "changed"
		}
		listed = append(listed, Listed{dests[i], l.Source, l.Target, state})
	}
	return listed, nil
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
