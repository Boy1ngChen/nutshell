package workdir

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/Boy1ngChen/nutshell/internal/adopt"
	"github.com/Boy1ngChen/nutshell/internal/ensure"
	"github.com/Boy1ngChen/nutshell/internal/register"
)

// Folders are the folders an agent-work folder holds.
var Folders = []string{"plans", "handoff", "projects", "reports", "notes", "backups"}

// Section is the workdir part of the manifest: the folder named Name next to
// the registered source SiblingOf, or Path in HOME written ~/..., or nothing.
type Section struct {
	SiblingOf string `json:"sibling_of,omitempty"`
	Name      string `json:"name,omitempty"`
	Path      string `json:"path,omitempty"`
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
	Path   string `json:"path"`
	Action string `json:"action"`
}

type Conflict struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

type Failure struct {
	Message string `json:"message"`
}

// Check reports a section that cannot be applied anywhere: anything but a
// source with one folder name, a clean ~/... path below HOME, or nothing.
func (s Section) Check() error {
	switch {
	case s == Section{}:
	case s.Path == "" && s.SiblingOf != "" && isName(s.Name):
	case s.SiblingOf == "" && s.Name == "" && inHome(s.Path):
	default:
		return errors.New(`a workdir section is {"sibling_of": "<source>", "name": "<folder>"}, {"path": "~/<folder>"} or {}`)
	}
	return nil
}

func isName(name string) bool {
	return name == filepath.Base(name) && filepath.IsLocal(name) && name != "."
}

func inHome(path string) bool {
	rel, ok := strings.CutPrefix(path, "~/")
	return ok && filepath.IsLocal(rel) && rel != "." && "~/"+filepath.Clean(rel) == path
}

// Locate writes path, absolute or ~/..., as a section: next to the first
// registered content source, by name (a tools source does not move), whose
// folder, links followed, shares its parent folder (also when the source's
// own folder is gone), else as ~/... when it lies in HOME.
func Locate(path string) (Section, error) {
	home, err := ensure.Home()
	if err != nil {
		return Section{}, err
	}
	if rel, ok := strings.CutPrefix(path, "~/"); ok {
		path = home + "/" + rel
	}
	if !filepath.IsAbs(path) {
		return Section{}, errors.New("the work folder must be an absolute path or ~/...")
	}
	path = filepath.Clean(path)
	sources, err := register.Load()
	if err != nil {
		return Section{}, err
	}
	parent := ensure.Resolved(filepath.Dir(path))
	for _, s := range sources {
		if s.Kind != "tools" && parentOf(s.Path) == parent {
			return Section{SiblingOf: s.Name, Name: filepath.Base(path)}, nil
		}
	}
	if rel, err := filepath.Rel(home, path); err == nil && inHome("~/"+rel) {
		return Section{Path: "~/" + rel}, nil
	}
	return Section{}, errors.New(path + " is neither in HOME nor next to a registered content source, so a manifest cannot hold it")
}

// Place is where s puts the work folder on this machine: next to the
// source it names, as the register here holds it, or at its ~/... path.
// ok is false when the register does not hold that source yet.
func Place(s Section, home string, sources []register.Source) (string, bool) {
	if s.SiblingOf == "" {
		return home + "/" + strings.TrimPrefix(s.Path, "~/"), true
	}
	for _, src := range sources {
		if src.Name == s.SiblingOf {
			return parentOf(src.Path) + "/" + s.Name, true
		}
	}
	return "", false
}

// parentOf is the folder that holds the source at path, links followed as
// far as the path exists.
func parentOf(path string) string {
	return ensure.Resolved(filepath.Dir(strings.TrimRight(ensure.Resolved(path), "/")))
}

// Export returns the recorded work folder as a section, or an empty section
// when none is recorded.
func Export() (Section, error) {
	w, err := adopt.RecordedWorkdir()
	if err != nil || w == nil {
		return Section{}, err
	}
	return Locate(w.Path)
}

// Apply creates the section's folder and the Folders in it that are
// missing. Anything else in the place of one is a conflict and stays; the
// folder may not lie inside a registered source. A dry run reports the same
// and changes nothing. After a real apply that leaves the folder in place it
// is recorded as the work folder; recording a path other than the recorded
// one is a change of its own, so a complete folder that unpack left
// unrecorded is not reported unchanged. Paths compare after links are
// resolved; the recorded folder's path and sibling are refreshed without a
// change.
func Apply(s Section, dryRun bool) (Outcome, error) {
	o := Outcome{Changes: []Change{}, Pending: []string{}, Conflicts: []Conflict{}, Failures: []Failure{}, BlockedBy: []string{}}
	if s == (Section{}) {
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
	dir, ok := Place(s, home, sources)
	if !ok {
		o.BlockedBy = append(o.BlockedBy, "register")
		o.Status = o.status()
		return o, nil
	}
	if in, ok := ensure.InSource(dir+"/"+Folders[0], sources); ok {
		o.Failures = append(o.Failures, Failure{dir + " lies inside source " + in})
		o.Status = o.status()
		return o, nil
	}
	recorded, err := adopt.RecordedWorkdir()
	if err != nil {
		return Outcome{}, err
	}
	if !o.make(dir, dryRun) {
		o.Status = o.status()
		return o, nil
	}
	for _, f := range Folders {
		o.make(dir+"/"+f, dryRun)
	}
	record := recorded == nil || ensure.Resolved(recorded.Path) != ensure.Resolved(dir)
	if !dryRun {
		if err := adopt.RecordWorkdir(adopt.Workdir{Path: dir, SiblingOf: s.SiblingOf}); err != nil {
			o.Failures = append(o.Failures, Failure{"the folders are in place, but recording the work folder failed: " + err.Error()})
			record = false
		}
	}
	if record {
		o.Changes = append(o.Changes, Change{dir, "record"})
	}
	o.Status = o.status()
	return o, nil
}

// make creates the folder at path when nothing is there and reports whether
// a folder is there afterwards, or would be after a dry run.
func (o *Outcome) make(path string, dryRun bool) bool {
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		return true
	}
	info, err := os.Lstat(path)
	switch {
	case err == nil:
		o.Conflicts = append(o.Conflicts, Conflict{path, ensure.Describe(path, info) + " is in place; move it away, or keep it and drop this section"})
		return false
	case !errors.Is(err, fs.ErrNotExist):
		o.Failures = append(o.Failures, Failure{err.Error()})
		return false
	}
	if !dryRun {
		if err := os.MkdirAll(path, 0755); err != nil {
			o.Failures = append(o.Failures, Failure{err.Error()})
			return false
		}
	}
	o.Changes = append(o.Changes, Change{path, "create"})
	return true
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
