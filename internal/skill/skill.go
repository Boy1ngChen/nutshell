package skill

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Boy1ngChen/nutshell/internal/adopt"
	"github.com/Boy1ngChen/nutshell/internal/ensure"
	"github.com/Boy1ngChen/nutshell/internal/register"
)

// folders are where each agent reads the user's skills, relative to HOME.
// Claude Code: personal skills in ~/.claude/skills/
// (https://code.claude.com/docs/en/skills). Codex: user skills in
// ~/.agents/skills/ (https://developers.openai.com/codex/skills).
// Antigravity: global skills in ~/.gemini/config/skills/
// (https://antigravity.google/docs/skills).
var folders = []string{".claude/skills", ".agents/skills", ".gemini/config/skills"}

// Entry is one skill: a folder in a registered content source. The skill is
// named after the folder.
type Entry struct {
	Source string `json:"source"`
	Path   string `json:"path"`
}

// Section is the skill part of the manifest. Bundled asks for the skills
// shipped inside nutshell as well; export always sets it.
type Section struct {
	Skills  []Entry `json:"skills"`
	Bundled bool    `json:"bundled,omitempty"`
}

// Outcome is the report of apply and remove. Status is derived from the
// lists.
type Outcome struct {
	Status    string     `json:"status"`
	Changes   []Change   `json:"changes"`
	Pending   []string   `json:"pending"`
	Conflicts []Conflict `json:"conflicts"`
	Failures  []Failure  `json:"failures"`
	BlockedBy []string   `json:"blocked_by"`
}

type Change struct {
	Skill  string `json:"skill"`
	Dest   string `json:"dest"`
	Action string `json:"action"`
	Target string `json:"target,omitempty"`
	Backup string `json:"backup,omitempty"`
}

type Conflict struct {
	Skill  string `json:"skill"`
	Dest   string `json:"dest"`
	Target string `json:"target,omitempty"`
	Reason string `json:"reason"`
}

type Failure struct {
	Skill   string `json:"skill"`
	Message string `json:"message"`
}

// Listed is one managed skill link as it stands now: linked, missing, or
// changed when something else is in its place.
type Listed struct {
	Skill  string `json:"skill"`
	Dest   string `json:"dest"`
	Source string `json:"source"`
	Target string `json:"target"`
	State  string `json:"state"`
}

// Owns reports whether rel, a path relative to HOME, is a place where skill
// links a skill.
func Owns(rel string) bool {
	dir, name := filepath.Split(rel)
	return name != "" && slices.Contains(folders, filepath.Clean(dir))
}

// Name is the name of the skill in folder path.
func Name(path string) string {
	return filepath.Base(filepath.Clean(path))
}

// IsName reports whether name can name a skill: one folder name.
func IsName(name string) bool {
	return name == Name(name) && filepath.IsLocal(name) && name != "."
}

// Check reports a section that cannot be applied anywhere: an entry without
// a source and a folder below the source's top, or two skills with one name.
func (s Section) Check() error {
	for i, e := range s.Skills {
		switch {
		case e.Source == "" || !filepath.IsLocal(e.Path) || filepath.Clean(e.Path) == ".":
			return errors.New("skill " + e.Path + " needs a source and a folder below its top")
		case slices.IndexFunc(s.Skills, func(o Entry) bool { return Name(o.Path) == Name(e.Path) }) != i:
			return errors.New("two skills are named " + Name(e.Path))
		}
	}
	return nil
}

// Apply links each skill's folder into every agent's skill folder. Something
// else in place is a conflict and stays, unless replace moves it into a
// backup first. A dry run reports the same and changes nothing. Links that
// are right after a real apply are recorded as managed. A source that is not
// registered blocks the whole section.
func Apply(s Section, replace, dryRun bool) (Outcome, error) {
	o := Outcome{Changes: []Change{}, Pending: []string{}, Conflicts: []Conflict{}, Failures: []Failure{}, BlockedBy: []string{}}
	if len(s.Skills) == 0 {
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
	if slices.ContainsFunc(s.Skills, func(e Entry) bool { return find(e.Source) < 0 }) {
		o.BlockedBy = append(o.BlockedBy, "register")
		o.Status = o.status()
		return o, nil
	}
	var managed []adopt.Link
	for _, e := range s.Skills {
		src, name := sources[find(e.Source)], Name(e.Path)
		target := src.Path + "/" + filepath.Clean(e.Path)
		if src.Kind != "content" {
			o.Failures = append(o.Failures, Failure{name, e.Source + " is a tools source, not a content source"})
			continue
		}
		if _, ok := ensure.Inside(src, target); !ok {
			o.Failures = append(o.Failures, Failure{name, "source " + e.Source + " has no " + e.Path + " inside it"})
			continue
		}
		if !isSkill(target) {
			o.Failures = append(o.Failures, Failure{name, "source " + e.Source + "'s " + e.Path + " has no SKILL.md"})
			continue
		}
		for _, f := range folders {
			link, dest := home+"/"+f+"/"+name, "~/"+f+"/"+name
			if ensure.Through(target, link) {
				o.Failures = append(o.Failures, Failure{name, "source " + e.Source + "'s " + e.Path + " is reached through " + dest})
				continue
			}
			if in, ok := ensure.InSource(link, sources); ok {
				o.Failures = append(o.Failures, Failure{name, dest + " lies inside source " + in})
				continue
			}
			if in, ok := ensure.Holds(link, sources); ok {
				o.Failures = append(o.Failures, Failure{name, "source " + in + " is at " + dest})
				continue
			}
			r := ensure.Link(link, target, replace, dryRun)
			switch {
			case r.Err != nil:
				o.Failures = append(o.Failures, Failure{name, dest + ": " + r.Err.Error()})
			case r.Conflict != "":
				o.Conflicts = append(o.Conflicts, Conflict{name, dest, target, r.Conflict + " is in place; use --replace to move it to a backup"})
			case r.Action != "":
				o.Changes = append(o.Changes, Change{name, dest, r.Action, target, r.Backup})
			}
			if r.Right() {
				managed = append(managed, adopt.Link{Path: link, Target: target, Source: e.Source})
			}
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

// Remove takes down the skill's links that this tool manages: recorded in
// managed.json, still pointing at the recorded target, and that target in
// its registered content source. Every place is judged before any link
// goes. Anything else in a place is a conflict and stays. A recorded link
// that is already gone is forgotten.
func Remove(name string) (Outcome, error) {
	o := Outcome{Changes: []Change{}, Pending: []string{}, Conflicts: []Conflict{}, Failures: []Failure{}, BlockedBy: []string{}}
	home, err := ensure.Home()
	if err != nil {
		return Outcome{}, err
	}
	links, err := adopt.Links()
	if err != nil {
		return Outcome{}, err
	}
	sources, err := register.Load()
	if err != nil {
		return Outcome{}, err
	}
	var gone []string
	var doomed []Change
	for _, f := range folders {
		link, dest := home+"/"+f+"/"+name, "~/"+f+"/"+name
		i := slices.IndexFunc(links, func(l adopt.Link) bool { return l.Path == link })
		info, err := os.Lstat(link)
		switch {
		case errors.Is(err, fs.ErrNotExist) && i < 0:
		case errors.Is(err, fs.ErrNotExist):
			gone = append(gone, link)
			o.Changes = append(o.Changes, Change{name, dest, "forget", links[i].Target, ""})
		case err != nil:
			o.Failures = append(o.Failures, Failure{name, err.Error()})
		case i < 0:
			o.Conflicts = append(o.Conflicts, Conflict{name, dest, "", ensure.Describe(link, info) + " is in place, and skill never added or adopted it"})
		default:
			if reason := managedBy(links[i], sources); reason != "" {
				o.Conflicts = append(o.Conflicts, Conflict{name, dest, "", reason})
			} else if in, ok := ensure.InSource(link, sources); ok {
				o.Failures = append(o.Failures, Failure{name, dest + " lies inside source " + in})
			} else {
				doomed = append(doomed, Change{name, dest, "remove", links[i].Target, ""})
			}
		}
	}
	for _, c := range doomed {
		link := home + "/" + strings.TrimPrefix(c.Dest, "~/")
		if err := os.Remove(link); err != nil && !errors.Is(err, fs.ErrNotExist) {
			o.Failures = append(o.Failures, Failure{name, err.Error()})
			continue
		}
		gone = append(gone, link)
		o.Changes = append(o.Changes, c)
	}
	if len(gone) > 0 {
		if err := adopt.Forget(gone); err != nil {
			o.Failures = append(o.Failures, Failure{name, "the links are gone, but forgetting them failed: " + err.Error()})
		}
	}
	o.Status = o.status()
	return o, nil
}

// managedBy explains why a recorded link is not one skill may remove, or is
// empty when it is.
func managedBy(l adopt.Link, sources []register.Source) string {
	if current, _ := os.Readlink(l.Path); current != l.Target {
		return "it no longer points at " + l.Target + ", where it was recorded"
	}
	j := slices.IndexFunc(sources, func(r register.Source) bool { return r.Name == l.Source })
	if j < 0 {
		return "its source " + l.Source + " is not registered"
	}
	if _, ok := ensure.Inside(sources[j], absolute(l)); !ok {
		return "it does not point into source " + l.Source
	}
	return ""
}

// isSkill reports whether folder holds a SKILL.md.
func isSkill(folder string) bool {
	info, err := os.Stat(folder + "/SKILL.md")
	return err == nil && info.Mode().IsRegular()
}

// absolute is l's target, a relative one counted from the folder l is in.
func absolute(l adopt.Link) string {
	if filepath.IsAbs(l.Target) {
		return l.Target
	}
	dir, _ := filepath.Split(l.Path)
	return ensure.Resolved(dir) + "/" + l.Target
}

// mine returns the managed links in the agents' skill folders, except the
// links to the bundled skills.
func mine() ([]adopt.Link, error) {
	home, err := ensure.Home()
	if err != nil {
		return nil, err
	}
	links, err := adopt.Links()
	if err != nil {
		return nil, err
	}
	var kept []adopt.Link
	for _, l := range links {
		if rel, err := filepath.Rel(home, l.Path); err == nil && Owns(rel) && l.Source != BundledSource {
			kept = append(kept, l)
		}
	}
	return kept, nil
}

// Export returns, once each, the skill folders that managed links still
// point at: a folder of the link's name holding a SKILL.md in a registered
// content source. When one name leads to several folders each is returned,
// and apply refuses the section until one entry per name is left.
func Export() (Section, error) {
	links, err := mine()
	if err != nil {
		return Section{}, err
	}
	sources, err := register.Load()
	if err != nil {
		return Section{}, err
	}
	s := Section{Skills: []Entry{}, Bundled: true}
	for _, l := range links {
		name := filepath.Base(l.Path)
		if current, _ := os.Readlink(l.Path); current != l.Target {
			continue
		}
		j := slices.IndexFunc(sources, func(r register.Source) bool { return r.Name == l.Source })
		if j < 0 {
			continue
		}
		rel, ok := ensure.Inside(sources[j], absolute(l))
		if e := (Entry{l.Source, rel}); ok && Name(rel) == name && isSkill(absolute(l)) && !slices.Contains(s.Skills, e) {
			s.Skills = append(s.Skills, e)
		}
	}
	return s, nil
}

// PathIn returns where l's target lies inside its registered source, the
// path skill add takes, or false when the source or the target is gone.
func PathIn(l Listed, sources []register.Source) (string, bool) {
	home, err := ensure.Home()
	j := slices.IndexFunc(sources, func(r register.Source) bool { return r.Name == l.Source })
	if err != nil || j < 0 {
		return "", false
	}
	return ensure.Inside(sources[j], absolute(adopt.Link{Path: home + "/" + strings.TrimPrefix(l.Dest, "~/"), Target: l.Target}))
}

// List returns every managed skill link with its state.
func List() ([]Listed, error) {
	links, err := mine()
	if err != nil {
		return nil, err
	}
	home, _ := ensure.Home()
	listed := []Listed{}
	for _, l := range links {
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
		rel, _ := filepath.Rel(home, l.Path)
		listed = append(listed, Listed{filepath.Base(l.Path), "~/" + rel, l.Source, l.Target, state})
	}
	return listed, nil
}

// WithBundled adds the report of Bundled to an apply outcome; the places
// kept for the user's own skills do not change the status.
func (o Outcome) WithBundled(b Bundle) Outcome {
	o.Changes = append(o.Changes, b.Changes...)
	o.Failures = append(o.Failures, b.Failures...)
	o.Status = o.status()
	return o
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
