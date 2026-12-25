package project

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Boy1ngChen/nutshell/internal/adopt"
	"github.com/Boy1ngChen/nutshell/internal/register"
	"github.com/Boy1ngChen/nutshell/internal/setting"
)

// Patterns are the AI material kept out of every repository once the user
// turns on project.keep_ai_files_out; they go into the repository's exclude
// file, never .gitignore.
var Patterns = []string{"CLAUDE.md", "AGENTS.override.md", "GEMINI.md", ".claude/"}

// keep is the setting that turns on keeping the Patterns out of git; it is
// off until the user sets it to true.
const keep = "project.keep_ai_files_out"

// KeepAIFilesOut reports whether the user set project.keep_ai_files_out to
// true.
func KeepAIFilesOut() (bool, error) {
	raw, found, err := setting.Get(keep)
	if err != nil || !found {
		return false, err
	}
	var on bool
	if err := json.Unmarshal(raw, &on); err != nil {
		return false, fmt.Errorf("%s is not true or false; set it with nutshell setting set %s <true|false>", keep, keep)
	}
	return on, nil
}

// ErrInvalid is the error for a path that is not inside a git repository.
var ErrInvalid = errors.New("not a git repository")

// Outcome is adopt's report. Status is derived from the lists.
type Outcome struct {
	Status    string    `json:"status"`
	Changes   []Change  `json:"changes"`
	Pending   []string  `json:"pending"`
	Failures  []Failure `json:"failures"`
	BlockedBy []string  `json:"blocked_by"`
	Project   *Report   `json:"project,omitempty"`
}

// Report says what the agent needs before working in the repository:
// whose it is, whether it has architecture.md, and which notes existed
// before this run.
type Report struct {
	Owner        string `json:"owner,omitempty"`
	Repo         string `json:"repo,omitempty"`
	Architecture bool   `json:"architecture"`
	Exclude      string `json:"exclude"`
	Notes        []Note `json:"notes,omitempty"`
}

type Note struct {
	Path    string `json:"path"`
	Existed bool   `json:"existed"`
}

type Change struct {
	Action string `json:"action"`
	Path   string `json:"path"`
	Line   string `json:"line,omitempty"`
}

type Failure struct {
	Message string `json:"message"`
}

var name = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// Adopt brings the repository at path inside nutshell's borders: the owner
// and repository folders with one-line notes are created under the recorded
// agent-work, taking owner and name from origin; an existing folder whose
// name differs only in case is used; when KeepAIFilesOut, the AI material
// patterns are added to its exclude file. Nothing that exists is changed.
// Without a recorded agent-work folder that exists nothing is written.
func Adopt(path string, dryRun bool) (Outcome, error) {
	o := Outcome{Changes: []Change{}, Pending: []string{}, Failures: []Failure{}, BlockedBy: []string{}}
	top, err := git(path, "rev-parse", "--show-toplevel")
	if err != nil {
		return o, fmt.Errorf("%w: %s", ErrInvalid, path)
	}
	w, err := adopt.RecordedWorkdir()
	if err != nil {
		return o, err
	}
	if w == nil {
		o.BlockedBy = append(o.BlockedBy, "workdir")
		o.Status = o.status()
		return o, nil
	}
	if info, err := os.Stat(w.Path); err != nil || !info.IsDir() {
		o.BlockedBy = append(o.BlockedBy, "workdir")
		o.Status = o.status()
		return o, nil
	}
	exclude, err := git(path, "rev-parse", "--path-format=absolute", "--git-path", "info/exclude")
	if err != nil {
		return o, err
	}
	r := &Report{Exclude: exclude}
	o.Project = r
	if info, err := os.Stat(top + "/architecture.md"); err == nil && info.Mode().IsRegular() {
		r.Architecture = true
	}
	if on, err := KeepAIFilesOut(); err != nil {
		o.Failures = append(o.Failures, Failure{err.Error()})
	} else if on {
		o.exclude(exclude, dryRun)
	}

	// The URL as stored, not as git remote get-url gives it after a global
	// url.<base>.insteadOf rewrite (git-remote(1)), which may add a token.
	origin, err := git(path, "config", "--get", "remote.origin.url")
	if err != nil {
		o.Pending = append(o.Pending, top+" has no origin remote, so its owner and name are unknown; add origin, then run nutshell project adopt again")
		o.Status = o.status()
		return o, nil
	}
	owner, repo, problem := ownerAndName(origin)
	if problem != "" {
		o.Failures = append(o.Failures, Failure{"the origin of " + top + " " + problem})
		o.Status = o.status()
		return o, nil
	}
	r.Owner, r.Repo = owner, repo
	ownerDir := folder(w.Path+"/projects", owner)
	o.note(ownerDir+"/notes.md", "# "+owner+"\n", dryRun)
	o.note(folder(ownerDir, repo)+"/notes.md", "# "+owner+"/"+repo+"\n", dryRun)
	o.Status = o.status()
	return o, nil
}

// ownerAndName reads the last two path parts of an origin URL, or why it
// cannot: credentials in it, a local path, or parts that are not names.
func ownerAndName(origin string) (owner, repo, problem string) {
	if register.HasCredentials(origin) {
		return "", "", "contains credentials; set it again without them (git can use a credential helper or an SSH key)"
	}
	var path string
	if strings.Contains(origin, "://") {
		u, err := url.Parse(origin)
		if err != nil || u.Scheme == "file" {
			return "", "", "is not a remote URL, so it names no owner"
		}
		path = u.Path
	} else if host, p, found := strings.Cut(origin, ":"); found && !strings.Contains(host, "/") {
		path = p
	} else {
		return "", "", "is a local path, so it names no owner"
	}
	parts := strings.Split(strings.TrimSuffix(strings.Trim(path, "/"), ".git"), "/")
	if len(parts) < 2 {
		return "", "", "has no owner/name path"
	}
	owner, repo = parts[len(parts)-2], parts[len(parts)-1]
	for _, n := range []string{owner, repo} {
		if !name.MatchString(n) || n == "." || n == ".." {
			return "", "", "ends in a part that is not a plain name"
		}
	}
	return owner, repo, ""
}

// folder is dir/name, or the folder in dir whose name differs from name only
// in case, since a clone URL may spell a name in another case than the
// folder.
func folder(dir, name string) string {
	if info, err := os.Stat(dir + "/" + name); err == nil && info.IsDir() {
		return dir + "/" + name
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.IsDir() && strings.EqualFold(e.Name(), name) {
			return dir + "/" + e.Name()
		}
	}
	return dir + "/" + name
}

// exclude appends each pattern that is not yet a line of the exclude file;
// like git, it ignores trailing spaces but not leading ones
// (https://git-scm.com/docs/gitignore).
func (o *Outcome) exclude(path string, dryRun bool) {
	content, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		o.Failures = append(o.Failures, Failure{err.Error()})
		return
	}
	have := map[string]bool{}
	for _, line := range strings.Split(string(content), "\n") {
		have[strings.TrimRight(line, " ")] = true
	}
	next := content
	var added []Change
	for _, p := range Patterns {
		if have[p] {
			continue
		}
		if len(next) > 0 && !bytes.HasSuffix(next, []byte("\n")) {
			next = append(next, '\n')
		}
		next = append(next, p+"\n"...)
		added = append(added, Change{"add", path, p})
	}
	if len(added) == 0 {
		return
	}
	if !dryRun {
		mode := os.FileMode(0644)
		if info, err := os.Stat(path); err == nil {
			mode = info.Mode().Perm()
		}
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			o.Failures = append(o.Failures, Failure{err.Error()})
			return
		}
		if err := os.WriteFile(path, next, mode); err != nil {
			o.Failures = append(o.Failures, Failure{err.Error()})
			return
		}
	}
	o.Changes = append(o.Changes, added...)
}

// note creates a notes file with its title line when nothing is at path.
func (o *Outcome) note(path, title string, dryRun bool) {
	_, err := os.Lstat(path)
	o.Project.Notes = append(o.Project.Notes, Note{path, err == nil})
	if err == nil {
		return
	}
	if !errors.Is(err, os.ErrNotExist) {
		o.Failures = append(o.Failures, Failure{err.Error()})
		return
	}
	if !dryRun {
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			o.Failures = append(o.Failures, Failure{err.Error()})
			return
		}
		if err := os.WriteFile(path, []byte(title), 0644); err != nil {
			o.Failures = append(o.Failures, Failure{err.Error()})
			return
		}
	}
	o.Changes = append(o.Changes, Change{Action: "create", Path: path})
}

func git(dir string, args ...string) (string, error) {
	out, err := register.GitCommand(append([]string{"-C", dir}, args...)...).Output()
	return strings.TrimSpace(string(out)), err
}

func (o Outcome) status() string {
	switch {
	case len(o.Failures) > 0:
		return "failed"
	case len(o.BlockedBy) > 0:
		return "blocked"
	case len(o.Pending) > 0:
		return "pending"
	case len(o.Changes) > 0:
		return "changed"
	}
	return "unchanged"
}
