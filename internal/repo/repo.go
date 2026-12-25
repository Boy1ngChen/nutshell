package repo

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/Boy1ngChen/nutshell/internal/ensure"
	"github.com/Boy1ngChen/nutshell/internal/register"
)

// NotScanned is the section's note when export was given no folder.
const NotScanned = "no folder was scanned, so no repository is listed; export again with --scan <dir> (repeatable), " +
	"naming the folders that hold the user's repositories"

// ErrInvalid marks a scan folder export cannot read.
var ErrInvalid = errors.New("invalid scan folder")

// Section is the repo part of the manifest. Skipped and SourcesUnpushed are
// for the agent to read before packing; apply ignores them.
type Section struct {
	Repos           []Repo   `json:"repos"`
	Skipped         []Skip   `json:"skipped,omitempty"`
	SourcesUnpushed []Source `json:"sources_unpushed,omitempty"`
	NotScanned      string   `json:"not_scanned,omitempty"`
}

// Repo is one repository: where it is (a scan folder as given and the
// path under it), its origin as written in its config, and its checkout,
// a branch or a detached commit with the tag that points at it.
type Repo struct {
	Root     string   `json:"root"`
	Path     string   `json:"path"`
	Origin   string   `json:"origin"`
	Branch   string   `json:"branch,omitempty"`
	Commit   string   `json:"commit,omitempty"`
	Tag      string   `json:"tag,omitempty"`
	Unpushed []string `json:"unpushed,omitempty"`
}

type Skip struct {
	Path     string   `json:"path"`
	Reason   string   `json:"reason"`
	Unpushed []string `json:"unpushed,omitempty"`
}

// Source is a registered source whose checkout holds unpushed work.
type Source struct {
	Name     string   `json:"name"`
	Path     string   `json:"path"`
	Unpushed []string `json:"unpushed"`
}

// Export walks each scan folder for git repositories, as described in the
// package doc, and lists the registered sources with unpushed work. It
// writes nothing; it asks each remote for its current heads.
func Export(scans []string) (Section, error) {
	s := Section{Repos: []Repo{}, Skipped: []Skip{}, SourcesUnpushed: []Source{}}
	home, err := ensure.Home()
	if err != nil {
		return Section{}, err
	}
	sources, err := register.Load()
	if err != nil {
		return Section{}, err
	}
	w := walker{s: &s, home: home, registered: map[string]bool{}, listed: map[string]bool{}, seen: map[string]bool{}, commons: map[string]string{}}
	for _, src := range sources {
		w.registered[ensure.Resolved(src.Path)] = true
		// Only a source whose own facts are listed takes its worktrees;
		// one inside another repository does not.
		if isRepo(src.Path) {
			w.common(src.Path)
			if facts := unpushed(src.Path, home, false); len(facts) > 0 {
				s.SourcesUnpushed = append(s.SourcesUnpushed, Source{src.Name, tilde(home, src.Path), facts})
			}
		}
	}
	if len(scans) == 0 {
		s.NotScanned = NotScanned
		return s, nil
	}
	for _, given := range scans {
		dir := given
		if rest, ok := strings.CutPrefix(given, "~/"); ok {
			dir = home + "/" + rest
		} else if given == "~" {
			dir = home
		}
		dir, err := filepath.Abs(dir)
		if err != nil {
			return Section{}, fmt.Errorf("%w: %s: %v", ErrInvalid, given, err)
		}
		// A root inside HOME is ~/..., so another user name on the new
		// machine needs no edit, however the shell expanded it here.
		root := dir
		if d, ok := ensure.Dest(dir); ok {
			root = d
		}
		real, err := filepath.EvalSymlinks(dir)
		if err == nil {
			var info fs.FileInfo
			if info, err = os.Stat(real); err == nil && !info.IsDir() {
				err = errors.New("not a folder")
			}
		}
		if err != nil {
			return Section{}, fmt.Errorf("%w: %s: %v", ErrInvalid, given, err)
		}
		// A scan folder that is itself a repository is listed under the
		// folder that holds it, except HOME, whose folders are the user's;
		// one inside a repository's tree (HOME under git included) is
		// walked, and that repository is named after the walk unless
		// something lists it.
		if (isRepo(real) || isGitFile(real)) && real != ensure.Resolved(home) {
			parent := filepath.Dir(real)
			if rest, ok := strings.CutPrefix(parent+"/", ensure.Resolved(home)+"/"); ok {
				parent = home + "/" + rest // HOME may be reached through a link
			}
			if d, ok := ensure.Dest(parent); ok {
				parent = d
			}
			w.visit(parent, filepath.Dir(real), "", filepath.Base(real), fs.ModeDir)
			continue
		}
		if top, err := git(real, "rev-parse", "--show-toplevel"); err == nil && top != "" {
			w.holders = append(w.holders, holder{top, given})
		}
		w.walk(root, real, "")
	}
	for _, h := range w.holders {
		top := ensure.Resolved(h.top)
		skipped := slices.ContainsFunc(s.Skipped, func(k Skip) bool { return k.Path == tilde(home, h.top) })
		if w.listed[top] || w.registered[top] || w.seen["holder:"+top] || skipped {
			continue
		}
		w.seen["holder:"+top] = true
		reason := "a repository holding the scan folder " + h.given + "; it is not listed: scan the folder that holds it to carry it"
		if top == ensure.Resolved(home) {
			reason = "HOME is itself a repository, which no scan lists; push it, or carry it yourself"
		}
		s.Skipped = append(s.Skipped, Skip{Path: tilde(home, h.top), Reason: reason})
	}
	// A linked worktree's work is listed with its repository; when that
	// repository is not listed, the worktree's own work is listed here.
	// A worktree belongs to the repository with the same git folder, since
	// a --separate-git-dir repository's git folder does not say where the
	// repository is.
	for _, t := range w.worktrees {
		skip := Skip{Path: tilde(home, t.dir)}
		switch main, listed := w.commons[t.common]; {
		case listed:
			skip.Reason = "a linked worktree of " + main + "; its work is listed with that repository"
		case t.bare:
			skip.Reason = "a linked worktree of the bare repository " + t.common + ", which no scan can list; carry its work yourself"
			skip.Unpushed = unpushed(t.dir, home, true)
		default:
			skip.Reason = "a linked worktree of " + t.main + ", which is not listed; scan its folder to carry it"
			skip.Unpushed = unpushed(t.dir, home, true)
		}
		s.Skipped = append(s.Skipped, skip)
	}
	slices.SortFunc(s.Repos, func(a, b Repo) int { return strings.Compare(a.Root+"\x00"+a.Path, b.Root+"\x00"+b.Path) })
	slices.SortFunc(s.Skipped, func(a, b Skip) int { return strings.Compare(a.Path, b.Path) })
	return s, nil
}

// walker holds what one export has seen: the registered sources, the
// repositories listed and the linked worktrees met, by resolved path, and
// the git folder of each repository listed or registered.
type walker struct {
	s                        *Section
	home                     string
	registered, listed, seen map[string]bool
	commons                  map[string]string
	worktrees                []worktree
	holders                  []holder
}

// common records the git folder of the repository at dir.
func (w *walker) common(dir string) {
	if common, err := git(dir, "rev-parse", "--path-format=absolute", "--git-common-dir"); err == nil {
		w.commons[ensure.Resolved(common)] = dir
	}
}

// worktree is a linked worktree met in the walk: its git folder, the main
// worktree git names for it, and whether that repository is bare.
type worktree struct {
	dir, common, main string
	bare              bool
}

// holder is a repository whose tree holds the scan folder given.
type holder struct{ top, given string }

// walk lists the repositories in dir, the folder rel under root.
func (w *walker) walk(root, dir, rel string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		w.s.Skipped = append(w.s.Skipped, Skip{Path: tilde(w.home, dir), Reason: "cannot be read: " + errText(err)})
		return
	}
	for _, e := range entries {
		w.visit(root, dir, rel, e.Name(), e.Type())
	}
}

// visit looks at the entry name of dir, the folder rel under root, whose
// type is typ. Every path is looked at once, however the scan folders
// overlap.
func (w *walker) visit(root, dir, rel, name string, typ fs.FileMode) {
	path, sub := dir+"/"+name, filepath.Join(rel, name)
	if w.seen[path] {
		return
	}
	w.seen[path] = true
	common, main, bare, linked := mainOf(path)
	switch {
	case typ&fs.ModeSymlink != 0:
		if target, err := filepath.EvalSymlinks(path); err == nil && (isRepo(target) || isGitFile(target)) {
			w.s.Skipped = append(w.s.Skipped, Skip{Path: tilde(w.home, path), Reason: "a link to " + target + "; scan " + target + " to carry it"})
		}
	case !typ.IsDir():
	case linked:
		w.worktrees = append(w.worktrees, worktree{path, common, main, bare})
	case isRepo(path) || isGitFile(path):
		if !w.registered[path] {
			w.add(root, sub, path)
		}
	case strings.HasPrefix(name, "."):
	default:
		w.walk(root, path, sub)
	}
}

// add lists the repository at dir, or skips it with the reason.
func (w *walker) add(root, rel, dir string) {
	skip := func(reason string) { w.s.Skipped = append(w.s.Skipped, Skip{Path: tilde(w.home, dir), Reason: reason}) }
	origin, _ := git(dir, "config", "--get", "remote.origin.url")
	switch {
	case origin == "", local(origin):
		skip("a local-only repository: push it to a remote first, or carry it yourself")
		return
	case register.HasCredentials(origin):
		skip("its origin URL holds credentials; set an URL without them (a credential helper or an SSH key logs in)")
		return
	}
	r := Repo{Root: root, Path: rel, Origin: origin, Unpushed: unpushed(dir, w.home, false)}
	if branch, err := git(dir, "symbolic-ref", "--quiet", "--short", "HEAD"); err == nil {
		r.Branch = branch
	} else {
		r.Commit, _ = git(dir, "rev-parse", "HEAD")
		r.Tag, _ = git(dir, "describe", "--tags", "--exact-match", "HEAD")
	}
	w.s.Repos = append(w.s.Repos, r)
	w.listed[dir] = true
	w.common(dir)
}

// mainOf reports whether dir, holding a .git file, is a linked worktree,
// its git folder, the first entry git worktree list prints (the main
// worktree, or the repository itself when it is bare) and whether that
// is bare. A .git file whose git folder is its own (git clone
// --separate-git-dir) is a repository, not a worktree.
func mainOf(dir string) (common, main string, bare, linked bool) {
	if !isGitFile(dir) {
		return "", "", false, false
	}
	out, err := git(dir, "rev-parse", "--path-format=absolute", "--git-dir", "--git-common-dir")
	own, common, _ := strings.Cut(out, "\n")
	if err != nil || own == common {
		return "", "", false, false
	}
	list, _ := git(dir, "worktree", "list", "--porcelain")
	first, _, _ := strings.Cut(list, "\n\n")
	main, _ = strings.CutPrefix(strings.SplitN(first, "\n", 2)[0], "worktree ")
	return ensure.Resolved(common), main, strings.Contains("\n"+first+"\n", "\nbare\n"), true
}

// unpushed lists the work in dir that no record can recreate: uncommitted
// changes, stashes, branches without an upstream, the commits of each
// branch (or of a detached HEAD) that no current remote head reaches, and
// each linked worktree with uncommitted changes or a detached commit of
// its own, wherever it is. own keeps to what is a linked worktree's own:
// its changes and its checked-out branch or commit. A git read that fails
// is a fact too, never silence.
func unpushed(dir, home string, own bool) []string {
	var facts []string
	read := func(what string, args ...string) string {
		out, err := git(dir, args...)
		if err != nil {
			facts = append(facts, "could not read "+what+": "+gitError(err))
		}
		return out
	}
	if read("the status", "status", "--porcelain") != "" {
		facts = append(facts, "uncommitted changes")
	}
	if !own {
		if stashes := read("the stashes", "stash", "list"); stashes != "" {
			facts = append(facts, plural(strings.Count(stashes, "\n")+1, "stash", "stashes"))
		}
	}
	heads, unknown := remoteHeads(dir)
	if unknown != "" {
		facts = append(facts, unknown)
	}
	// onNoRemote counts the commits of rev that no remote head reaches;
	// with the remote state unknown it counts nothing.
	onNoRemote := func(what, rev string) int {
		if unknown != "" {
			return 0
		}
		n, _ := strconv.Atoi(read(what, append(append([]string{"rev-list", "--count", rev, "--not"}, heads...), "--")...))
		return n
	}
	refs := "refs/heads"
	head, err := git(dir, "symbolic-ref", "--quiet", "HEAD")
	detached := err != nil
	if own {
		refs = head
	}
	if refs != "" {
		for _, line := range strings.Split(read("the branches", "for-each-ref", "--format=%(refname:lstrip=2)\t%(upstream)", refs), "\n") {
			// The output is trimmed, so the last line may have lost its
			// tab and an empty upstream with it.
			branch, upstream, _ := strings.Cut(line, "\t")
			if branch == "" {
				continue
			}
			if upstream == "" {
				facts = append(facts, "branch "+branch+" has no upstream")
			}
			if n := onNoRemote("branch "+branch, "refs/heads/"+branch); n > 0 {
				facts = append(facts, "branch "+branch+" has "+plural(n, "commit", "commits")+" on no remote branch")
			}
		}
	}
	if detached && onNoRemote("the checked-out commit", "HEAD") > 0 {
		facts = append(facts, "the checked-out commit is on no remote branch")
	}
	if own {
		return facts
	}
	var trees []string
	// Blocks of "worktree <path>", "HEAD <hash>", then "branch <ref>" or
	// "detached", and "prunable" for a folder that is gone; the first
	// block is the repository's own.
	for i, block := range strings.Split(read("the worktrees", "worktree", "list", "--porcelain"), "\n\n") {
		fields := map[string]string{}
		for _, line := range strings.Split(block, "\n") {
			key, value, _ := strings.Cut(line, " ")
			fields[key] = value
		}
		tree, found := fields["worktree"]
		if _, gone := fields["prunable"]; i == 0 || !found || gone {
			continue
		}
		if status, err := git(tree, "status", "--porcelain"); err != nil {
			trees = append(trees, "worktree "+tilde(home, tree)+": could not read the status: "+gitError(err))
		} else if status != "" {
			trees = append(trees, "worktree "+tilde(home, tree)+" has uncommitted changes")
		}
		if _, ok := fields["detached"]; ok && onNoRemote("worktree "+tilde(home, tree), fields["HEAD"]) > 0 {
			trees = append(trees, "worktree "+tilde(home, tree)+": the checked-out commit is on no remote branch")
		}
	}
	slices.Sort(trees)
	return append(facts, trees...)
}

// remoteHeads asks every remote of dir for its current branch heads, so a
// branch deleted or rewritten there no longer counts as pushed. When a
// remote cannot be asked, or one of its heads is not here to compare
// against, it returns the fact that says so in place of the heads. A
// remote that does not answer gives up after about ten seconds.
func remoteHeads(dir string) (heads []string, unknown string) {
	remotes, err := git(dir, "remote")
	if err != nil {
		return nil, "remote state unknown: could not list the remotes: " + gitError(err)
	}
	for _, remote := range strings.Fields(remotes) {
		if url, _ := git(dir, "remote", "get-url", "--", remote); register.HasCredentials(url) {
			return nil, "remote state unknown: " + remote + ": its URL holds credentials, so it is not asked"
		}
		cmd := register.GitCommand("--no-optional-locks", "-C", dir, "-c", "http.lowSpeedLimit=1000", "-c", "http.lowSpeedTime=10",
			"ls-remote", "--heads", "--", remote)
		cmd.Env = append(cmd.Env, "GIT_SSH_COMMAND=ssh -o BatchMode=yes -o ConnectTimeout=10")
		out, err := cmd.Output()
		if err != nil {
			return nil, "remote state unknown: " + remote + ": " + gitError(err)
		}
		for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			hash, ref, ok := strings.Cut(line, "\t")
			if !ok {
				continue
			}
			if _, err := git(dir, "cat-file", "-e", hash+"^{commit}"); err != nil {
				return nil, "remote state unknown: " + remote + ": its " + strings.TrimPrefix(ref, "refs/heads/") +
					" is not fetched here; fetch " + remote + " to compare"
			}
			heads = append(heads, hash)
		}
	}
	return heads, ""
}

// gitError is the last line git printed on stderr, or the error itself.
func gitError(err error) string {
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if lines := strings.Split(strings.TrimSpace(string(exit.Stderr)), "\n"); lines[len(lines)-1] != "" {
			return lines[len(lines)-1]
		}
	}
	return err.Error()
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

// git runs git in dir and returns what it printed, trimmed. No optional
// locks: git status then leaves .git/index alone.
func git(dir string, args ...string) (string, error) {
	out, err := register.GitCommand(append([]string{"--no-optional-locks", "-C", dir}, args...)...).Output()
	return strings.TrimSpace(string(out)), err
}

func isRepo(dir string) bool {
	info, err := os.Lstat(dir + "/.git")
	return err == nil && info.IsDir()
}

func isGitFile(dir string) bool {
	info, err := os.Lstat(dir + "/.git")
	return err == nil && info.Mode().IsRegular()
}

// local reports a URL that is a path on this machine.
func local(url string) bool {
	return strings.HasPrefix(url, "/") || strings.HasPrefix(url, "./") || strings.HasPrefix(url, "../") ||
		strings.HasPrefix(url, "file:") || strings.HasPrefix(url, "~")
}

func tilde(home, path string) string {
	if rest, ok := strings.CutPrefix(path, home+"/"); ok {
		return "~/" + rest
	}
	return path
}

func errText(err error) string {
	if errors.Is(err, fs.ErrPermission) {
		return "permission denied"
	}
	return err.Error()
}
