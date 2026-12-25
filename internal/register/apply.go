package register

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Section is the register's part of the manifest: no paths, so it is valid on
// a machine with another user name and checkout location.
type Section struct {
	Sources []Entry `json:"sources"`
}

type Entry struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	Git  string `json:"git,omitempty"`
}

// Outcome is apply's report. Status is derived from the lists by status().
type Outcome struct {
	Status    string     `json:"status"`
	Changes   []Change   `json:"changes"`
	Pending   []Pending  `json:"pending"`
	Conflicts []Conflict `json:"conflicts"`
	Failures  []Failure  `json:"failures"`
	BlockedBy []string   `json:"blocked_by"`
}

type Change struct {
	Source string `json:"source,omitempty"`
	Action string `json:"action"`
	Path   string `json:"path"`
}

// Pending is work only someone else can do. register checks it again itself on
// the next apply, so it is never marked with nutshell done.
type Pending struct {
	ID    string `json:"id"`
	Need  string `json:"need"`
	Check string `json:"check"`
}

type Conflict struct {
	Source string `json:"source"`
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

type Failure struct {
	Source  string `json:"source"`
	Message string `json:"message"`
}

// Export writes the register's section. A tools source is left out: the
// user's own tools are rebuilt from rebuild notes, not carried. A git URL
// that is a path on this machine is left out, so that source comes with the
// move package instead. A stored URL with credentials (register.json edited
// by hand; register refuses such URLs) stops the export.
func Export() (Section, error) {
	sources, err := Load()
	section := Section{Sources: []Entry{}}
	for _, s := range sources {
		if s.Kind == "tools" {
			continue
		}
		if HasCredentials(s.Git) {
			return Section{}, errors.New("the git URL of " + s.Name + " contains credentials; unregister it and register it again without them")
		}
		if isLocal(s.Git) {
			s.Git = ""
		}
		section.Sources = append(section.Sources, Entry{s.Name, s.Kind, s.Git})
	}
	return section, err
}

// isLocal reports a git URL that names a path on this machine. Like git, a
// string without "://" is scp-like (host:path) only when ':' comes before '/'.
func isLocal(raw string) bool {
	if strings.HasPrefix(raw, "file://") {
		return true
	}
	if strings.Contains(raw, "://") {
		return false
	}
	colon, slash := strings.Index(raw, ":"), strings.Index(raw, "/")
	return colon < 0 || (slash >= 0 && slash < colon)
}

// Root is the folder that holds sources on this machine, and whether a given
// root is not the recorded one. A given root is recorded for later runs when
// record is set; without one, the recorded root, else ~/src.
func Root(given string, record bool) (string, bool, error) {
	file, err := StateFile("root.json")
	if err != nil {
		return "", false, err
	}
	var saved struct {
		Root string `json:"root"`
	}
	data, err := os.ReadFile(file)
	if err == nil && (json.Unmarshal(data, &saved) != nil || !filepath.IsAbs(saved.Root)) {
		saved.Root, err = "", errors.New(file+" does not hold an absolute root")
	}
	if given != "" {
		recorded := saved.Root
		if saved.Root, err = absolute(given); err != nil {
			return "", false, err
		}
		for len(saved.Root) > 1 && strings.HasSuffix(saved.Root, "/") {
			saved.Root = strings.TrimSuffix(saved.Root, "/")
		}
		if record {
			err = SaveJSON(file, saved)
		}
		return saved.Root, saved.Root != recorded, err
	}
	switch home := os.Getenv("HOME"); {
	case err == nil:
		return saved.Root, false, nil
	case !errors.Is(err, os.ErrNotExist):
		return "", false, err
	case filepath.IsAbs(home):
		return home + "/src", false, nil
	}
	return "", false, errors.New("HOME is not an absolute path")
}

// Requires lists the programs applying s needs: git when a source has a git
// URL.
func Requires(s Section) []string {
	if slices.ContainsFunc(s.Sources, func(e Entry) bool { return e.Git != "" }) {
		return []string{"git"}
	}
	return []string{}
}

// Apply brings every source of the section to root/<name> and registers it,
// after a change naming root when newRoot is set; a source already registered
// with the same kind and git URL at a folder that exists counts as there,
// wherever that folder is. Only a register that cannot be read or written
// stops it. A dry run checks access the same way and reports the same, but
// clones and registers nothing.
func Apply(section Section, root string, newRoot, dryRun bool) (Outcome, error) {
	o := Outcome{Changes: []Change{}, Pending: []Pending{}, Conflicts: []Conflict{}, Failures: []Failure{}, BlockedBy: []string{}}
	if newRoot {
		o.Changes = append(o.Changes, Change{Action: "root", Path: root})
	}
	for _, e := range section.Sources {
		if err := o.apply(Source{e.Name, e.Kind, e.Git, root + "/" + e.Name}, dryRun); err != nil {
			return Outcome{}, err
		}
	}
	o.Status = o.status()
	return o, nil
}

func (o *Outcome) apply(s Source, dryRun bool) error {
	if err := s.check(); err != nil {
		o.Failures = append(o.Failures, Failure{s.Name, err.Error()})
		return nil
	}
	sources, err := Load()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(sources, func(old Source) bool { return old.Name == s.Name })
	old := Source{}
	if i >= 0 {
		old = sources[i]
	}
	if s.Git == "" && isLocal(old.Git) {
		old.Git = "" // export leaves a local git URL out
	}
	if info, err := os.Stat(old.Path); i >= 0 && s.Git == old.Git && old.Kind == s.Kind && err == nil && info.IsDir() {
		return nil // registered where it is: init's setup, or a checkout adopt found
	}
	if i >= 0 && old != s {
		o.Conflicts = append(o.Conflicts, Conflict{s.Name, s.Path, "the name is registered with other values, at " + sources[i].Path})
		return nil
	}
	info, err := os.Stat(s.Path)
	action := "register"
	switch {
	case err == nil && !info.IsDir():
		o.Conflicts = append(o.Conflicts, Conflict{s.Name, s.Path, "something that is not a folder is in the way"})
		return nil
	case err == nil && i >= 0:
		return nil
	case err == nil:
	case !errors.Is(err, fs.ErrNotExist):
		o.Failures = append(o.Failures, Failure{s.Name, err.Error()})
		return nil
	case s.Git == "":
		o.Failures = append(o.Failures, Failure{s.Name, "no git URL and nothing at " + s.Path + "; unpack the move package first"})
		return nil
	default:
		need, message := GitFails("ls-remote", "--", s.Git)
		if need != "" {
			o.Pending = append(o.Pending, Pending{"register:" + need + ":" + s.Name, Needs[need] + Host(s.Git), "register apply checks access again"})
			return nil
		}
		if message == "" && !dryRun {
			message = Clone(s.Git, s.Path, nil, nil)
		}
		if message != "" {
			o.Failures = append(o.Failures, Failure{s.Name, message})
			return nil
		}
		action = "clone"
	}
	o.Changes = append(o.Changes, Change{s.Name, action, s.Path})
	if dryRun {
		return nil
	}
	_, err = Add(s)
	return err
}

// Clone clones url into a hidden folder next to dest, with args added to
// git clone, runs then (when given) in that folder, and renames it to dest
// only when the clone, the checkout and then all succeeded. It returns why
// it failed.
func Clone(url, dest string, args []string, then func(dir string) string) string {
	dir, name := filepath.Split(dest)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err.Error()
	}
	tmp, err := os.MkdirTemp(dir, "."+name+"-")
	if err != nil {
		return err.Error()
	}
	defer os.RemoveAll(tmp)
	clone := append(append([]string{"clone", "--quiet"}, args...), "--", url, tmp)
	if _, message := GitFails(clone...); message != "" {
		return message
	}
	if then != nil {
		if message := then(tmp); message != "" {
			return message
		}
	}
	if err := os.Rename(tmp, dest); err != nil {
		return err.Error()
	}
	return ""
}

func (o *Outcome) status() string {
	switch {
	case len(o.Failures) > 0:
		return "failed"
	case len(o.Conflicts) > 0:
		return "conflict"
	case len(o.Pending) > 0:
		return "pending"
	case len(o.Changes) > 0:
		return "changed"
	}
	return "unchanged"
}
