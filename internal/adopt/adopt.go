package adopt

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Boy1ngChen/nutshell/internal/register"
)

// Link is one link nutshell manages: where it is and what it points at.
type Link struct {
	Path   string `json:"path"`
	Target string `json:"target"`
	Source string `json:"source"`
}

// Workdir is the agent-work folder, and the source it sits next to when it
// does.
type Workdir struct {
	Path      string `json:"path"`
	SiblingOf string `json:"sibling_of,omitempty"`
}

type Skip struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

type Result struct {
	Sources []register.Source `json:"sources"`
	Links   []Link            `json:"links"`
	Workdir *Workdir          `json:"workdir,omitempty"`
	Skipped []Skip            `json:"skipped"`
	// Changes are what this run wrote, printed beside the result.
	Changes []Change `json:"-"`
}

// Change is one thing a run wrote into nutshell's state: a source
// registered, a link or the agent-work folder recorded.
type Change struct {
	Action string `json:"action"`
	Source string `json:"source,omitempty"`
	Path   string `json:"path,omitempty"`
}

// managed is the content of managed.json, nutshell's record of what it owns.
type managed struct {
	Links   []Link   `json:"links"`
	Workdir *Workdir `json:"workdir,omitempty"`
}

var roots = []string{".agents", ".claude", ".codex", ".config", ".gemini"}

// pluginDirs hold checkouts the agents manage themselves (plugin caches and
// marketplaces). Links into them belong to the plugin tool, not to adopt.
var pluginDirs = []string{".claude/plugins", ".codex/plugins"}

// Run finds every link under the known agent folders. A link into a git
// checkout registers the checkout and is recorded as managed; any other link,
// and any folder that cannot be read, is skipped with a reason. Failing to
// read or write nutshell's state stops the run.
func Run() (Result, error) {
	home := os.Getenv("HOME")
	if info, err := os.Stat(home); !filepath.IsAbs(home) || err != nil || !info.IsDir() {
		return Result{}, errors.New("HOME is not an absolute path to a folder")
	}
	var plugins []string
	for _, dir := range pluginDirs {
		if real, err := filepath.EvalSymlinks(home + "/" + dir); err == nil {
			plugins = append(plugins, real+"/")
		}
	}
	a := adopter{plugins, Result{Sources: []register.Source{}, Links: []Link{}, Skipped: []Skip{}, Changes: []Change{}},
		map[string]checkout{}}
	for _, root := range roots {
		err := filepath.WalkDir(home+"/"+root, func(link string, d fs.DirEntry, err error) error {
			if errors.Is(err, fs.ErrNotExist) && link == home+"/"+root {
				return nil
			}
			if err == nil && d.Type()&fs.ModeSymlink == 0 {
				return nil
			}
			if err == nil {
				var fatal error
				if err, fatal = a.add(link); fatal != nil {
					return fatal
				}
			}
			if err != nil {
				a.r.Skipped = append(a.r.Skipped, Skip{link, err.Error()})
			}
			return nil
		})
		if err != nil {
			return Result{}, err
		}
	}
	r := a.r
	slices.SortFunc(r.Sources, func(a, b register.Source) int { return strings.Compare(a.Name, b.Name) })
	for _, s := range r.Sources {
		if a.checkouts[s.Path].added {
			r.Changes = append(r.Changes, Change{Action: "register", Source: s.Name, Path: s.Path})
		}
	}
	for _, s := range r.Sources {
		if info, err := os.Stat(filepath.Dir(s.Path) + "/agent-work"); err == nil && info.IsDir() {
			r.Workdir = &Workdir{filepath.Dir(s.Path) + "/agent-work", s.Name}
			break
		}
	}
	links, workdir, err := record(r)
	if err != nil {
		return Result{}, err
	}
	for _, l := range links {
		r.Changes = append(r.Changes, Change{Action: "record", Source: l.Source, Path: l.Path})
	}
	if workdir {
		r.Changes = append(r.Changes, Change{Action: "record", Path: r.Workdir.Path})
	}
	return r, nil
}

type adopter struct {
	plugins   []string // resolved plugin folders, each ending in "/"
	r         Result
	checkouts map[string]checkout
}

type checkout struct {
	source register.Source
	added  bool // registered by this run
	err    error
}

// add adopts one link, or returns why it is skipped. A register that cannot
// be read or written comes back as fatal.
func (a *adopter) add(link string) (skip, fatal error) {
	target, err := os.Readlink(link)
	if err != nil {
		return err, nil
	}
	if !utf8.ValidString(link) || !utf8.ValidString(target) {
		return errors.New("path is not UTF-8"), nil
	}
	top, err := checkoutOf(link)
	if err != nil {
		return err, nil
	}
	if slices.ContainsFunc(a.plugins, func(dir string) bool { return strings.HasPrefix(top+"/", dir) }) {
		return errors.New("checkout in an agent's plugin folder"), nil
	}
	c, seen := a.checkouts[top]
	if !seen {
		c.source, c.added, c.err = adoptCheckout(top)
		a.checkouts[top] = c
		if c.err == nil {
			a.r.Sources = append(a.r.Sources, c.source)
		}
	}
	switch {
	case errors.Is(c.err, register.ErrCredentials), errors.Is(c.err, register.ErrConflict), errors.Is(c.err, register.ErrInvalid):
		return c.err, nil
	case c.err != nil:
		return nil, c.err
	}
	a.r.Links = append(a.r.Links, Link{link, target, c.source.Name})
	return nil, nil
}

// checkoutOf returns the top folder of the git checkout that link points into.
func checkoutOf(link string) (string, error) {
	target, err := filepath.EvalSymlinks(link)
	if err != nil {
		return "", errors.New("broken link")
	}
	if info, err := os.Stat(target); err == nil && !info.IsDir() {
		target = filepath.Dir(target)
	}
	top, err := git(target, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", errors.New("not in a git checkout")
	}
	return top, nil
}

// adoptCheckout registers top as a content source named after the repository
// git fetches from (the first origin URL), or after its folder without origin,
// and reports whether the register changed.
func adoptCheckout(top string) (register.Source, bool, error) {
	out, err := git(top, "config", "--get-all", "remote.origin.url")
	var exit *exec.ExitError
	if err != nil && !(errors.As(err, &exit) && exit.ExitCode() == 1) {
		return register.Source{}, false, fmt.Errorf("%s: read origin: %w", top, err)
	}
	origin, _, _ := strings.Cut(out, "\n")
	name := filepath.Base(top)
	if origin != "" {
		name = strings.TrimSuffix(path.Base(strings.ReplaceAll(origin, ":", "/")), ".git")
	}
	s := register.Source{Name: name, Kind: "content", Git: origin, Path: top}
	added, err := register.Add(s)
	return s, added, err
}

// Record adds links another tool made to managed.json.
func Record(links []Link) error {
	_, _, err := record(Result{Links: links})
	return err
}

// Forget drops the links at paths from managed.json.
func Forget(paths []string) error {
	file, m, err := load()
	if err != nil {
		return err
	}
	m.Links = slices.DeleteFunc(m.Links, func(l Link) bool { return slices.Contains(paths, l.Path) })
	return register.SaveJSON(file, m)
}

// RecordWorkdir records w as the agent-work folder in managed.json.
func RecordWorkdir(w Workdir) error {
	_, _, err := record(Result{Workdir: &w})
	return err
}

// RecordedWorkdir returns the agent-work folder in managed.json, or nil.
func RecordedWorkdir() (*Workdir, error) {
	_, m, err := load()
	return m.Workdir, err
}

// Links returns the links in managed.json, sorted by path.
func Links() ([]Link, error) {
	_, m, err := load()
	return m.Links, err
}

func load() (string, managed, error) {
	var m managed
	file, err := register.StateFile("managed.json")
	if err != nil {
		return "", m, err
	}
	if data, err := os.ReadFile(file); err == nil {
		if err := json.Unmarshal(data, &m); err != nil {
			return "", m, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", m, err
	}
	return file, m, nil
}

// record merges the adopted links and agent-work folder into managed.json,
// and returns the links that were not recorded so, sorted by path, and
// whether the agent-work folder was not.
func record(r Result) ([]Link, bool, error) {
	file, m, err := load()
	if err != nil {
		return nil, false, err
	}
	var changed []Link
	for _, l := range r.Links {
		if !slices.Contains(m.Links, l) {
			changed = append(changed, l)
		}
		m.Links = slices.DeleteFunc(m.Links, func(old Link) bool { return old.Path == l.Path })
		m.Links = append(m.Links, l)
	}
	slices.SortFunc(m.Links, func(a, b Link) int { return strings.Compare(a.Path, b.Path) })
	slices.SortFunc(changed, func(a, b Link) int { return strings.Compare(a.Path, b.Path) })
	workdir := r.Workdir != nil && (m.Workdir == nil || *m.Workdir != *r.Workdir)
	if r.Workdir != nil {
		m.Workdir = r.Workdir
	}
	return changed, workdir, register.SaveJSON(file, m)
}

func git(dir string, args ...string) (string, error) {
	out, err := register.GitCommand(append([]string{"-C", dir}, args...)...).Output()
	return strings.TrimSpace(string(out)), err
}
