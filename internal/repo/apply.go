package repo

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Boy1ngChen/nutshell/internal/ensure"
	"github.com/Boy1ngChen/nutshell/internal/register"
)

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
	Action string `json:"action"`
	Path   string `json:"path"`
}

// Pending is work only someone else can do. Apply checks access and the
// remote again itself; only repo:not-scanned is manual, for nutshell done.
type Pending struct {
	ID     string `json:"id"`
	Need   string `json:"need"`
	Check  string `json:"check,omitempty"`
	Manual bool   `json:"manual,omitempty"`
}

type Conflict struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

type Failure struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

// commitID is a full commit hash, SHA-1 or SHA-256.
var commitID = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

// Requires lists the programs applying s needs: git when it lists a
// repository.
func Requires(s Section) []string {
	if len(s.Repos) > 0 {
		return []string{"git"}
	}
	return []string{}
}

// Check refuses an entry apply cannot place or clone: a root that is
// neither ~/... nor absolute, a path that leaves its root, a missing or
// local origin, credentials in the origin (never echoed), and a checkout
// that is not exactly one of a branch name and a full commit hash (so no
// value reaches git as an option).
func (s Section) Check() error {
	for _, r := range s.Repos {
		where := r.Root + "/" + r.Path
		_, inHome := ensure.Dest(r.Root)
		switch {
		case !inHome && (!filepath.IsAbs(r.Root) || filepath.Clean(r.Root) != r.Root):
			return errors.New(where + ": the root must be ~/... or an absolute path")
		case !filepath.IsLocal(r.Path):
			return errors.New(where + ": the path must stay inside its root")
		case register.HasCredentials(r.Origin):
			return errors.New(where + ": the origin holds credentials; set it without them")
		case r.Origin == "", local(r.Origin):
			return errors.New(where + ": the origin must be a remote URL")
		case (r.Branch == "") == (r.Commit == ""):
			return errors.New(where + ": give exactly one of branch and commit")
		case r.Commit != "" && !commitID.MatchString(r.Commit):
			return errors.New(where + ": the commit must be a full hash")
		case strings.HasPrefix(r.Branch, "-") || strings.ContainsAny(r.Branch, " \t\n~^:?*[\\"):
			return errors.New(where + ": the branch is not a branch name")
		}
	}
	return nil
}

// Apply clones every repository of the section that is not at its place,
// as described in the package doc. A dry run checks access and the branch
// the same way and reports the same, but clones nothing; a missing commit
// shows only at the real apply, inside the clone.
func Apply(s Section, dryRun bool) (Outcome, error) {
	o := Outcome{Changes: []Change{}, Pending: []Pending{}, Conflicts: []Conflict{}, Failures: []Failure{}, BlockedBy: []string{}}
	home, err := ensure.Home()
	if err != nil {
		return Outcome{}, err
	}
	if s.NotScanned != "" {
		o.Pending = append(o.Pending, Pending{ID: "repo:not-scanned", Manual: true, Need: "the old machine exported no repositories " +
			"(no --scan); export again with nutshell export --scan <dir>..., or run nutshell done repo:not-scanned --manifest <file> " +
			"if none should move"})
	}
	for _, r := range s.Repos {
		root := r.Root
		if rest, ok := strings.CutPrefix(root, "~/"); ok {
			root = home + "/" + rest
		}
		o.apply(r, filepath.Join(root, r.Path), dryRun)
	}
	o.Status = o.status()
	return o, nil
}

func (o *Outcome) apply(r Repo, dest string, dryRun bool) {
	id := r.Root + "/" + r.Path
	unresolved := func(need string) {
		o.Pending = append(o.Pending, Pending{ID: "repo:unresolved:" + id, Need: need, Check: "repo apply checks the remote again"})
	}
	_, err := os.Lstat(dest)
	switch {
	case err == nil && (isRepo(dest) || isGitFile(dest)):
		// Exactly the same origin: the user's checkout from now on, never
		// compared; the same repository written another way is a conflict.
		if origin, _ := git(dest, "config", "--get", "remote.origin.url"); origin != r.Origin {
			o.Conflicts = append(o.Conflicts, Conflict{id, "another repository is there, with another origin"})
		}
		return
	case err == nil:
		o.Conflicts = append(o.Conflicts, Conflict{id, "something that is not a repository is there"})
		return
	case !errors.Is(err, fs.ErrNotExist):
		o.Failures = append(o.Failures, Failure{id, err.Error()})
		return
	}
	need, message := register.GitFails("ls-remote", "--", r.Origin)
	if need != "" {
		o.Pending = append(o.Pending, Pending{ID: "repo:" + need + ":" + id, Need: register.Needs[need] + register.Host(r.Origin),
			Check: "repo apply checks access again"})
		return
	}
	var args []string
	if message == "" && r.Branch != "" {
		var heads []byte
		if heads, err = register.GitCommand("ls-remote", "--heads", "--", r.Origin, "refs/heads/"+r.Branch).Output(); err != nil {
			message = "git ls-remote: " + gitError(err)
		} else if strings.TrimSpace(string(heads)) == "" {
			unresolved("branch " + r.Branch + " is not on " + r.Origin)
			return
		}
		args = []string{"--branch", r.Branch}
	}
	if message != "" {
		o.Failures = append(o.Failures, Failure{id, message})
		return
	}
	if !dryRun {
		var then func(dir string) string
		missing := false
		if r.Commit != "" {
			then = func(dir string) string {
				if _, m := register.GitFails("-C", dir, "cat-file", "-e", r.Commit+"^{commit}"); m != "" {
					if _, m := register.GitFails("-C", dir, "fetch", "--quiet", "origin", r.Commit); m != "" {
						missing = true
						return m
					}
				}
				_, m := register.GitFails("-C", dir, "checkout", "--quiet", "--detach", r.Commit)
				return m
			}
		}
		if message := register.Clone(r.Origin, dest, args, then); missing {
			unresolved(r.Commit + " is not on " + r.Origin)
			return
		} else if message != "" {
			o.Failures = append(o.Failures, Failure{id, message})
			return
		}
	}
	o.Changes = append(o.Changes, Change{"clone", id})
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
