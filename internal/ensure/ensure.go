package ensure

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/Boy1ngChen/nutshell/internal/register"
)

// Result is what Link did to one link, or would do in a dry run.
type Result struct {
	Action   string // "link" or "replace" when the link changed, empty when it was right
	Backup   string
	Conflict string // what is in place, when it was left alone
	Err      error
}

// Right reports whether the link points at its target after a real run.
func (r Result) Right() bool {
	return r.Err == nil && r.Conflict == ""
}

// Link makes link point at target. A link already pointing there is left
// alone; anything else in place is a conflict, unless replace moves it to a
// backup first. A dry run reports the same and changes nothing.
func Link(link, target string, replace, dryRun bool) Result {
	info, err := os.Lstat(link)
	if err == nil && info.Mode()&fs.ModeSymlink != 0 {
		if current, _ := os.Readlink(link); current == target {
			return Result{}
		}
	}
	r := Result{Action: "link"}
	switch {
	case err == nil && !replace:
		return Result{Conflict: Describe(link, info)}
	case err == nil:
		r.Action = "replace"
	case !errors.Is(err, fs.ErrNotExist):
		return Result{Err: err}
	}
	if dryRun {
		return r
	}
	if r.Action == "replace" {
		if r.Backup, err = Backup(link, info.IsDir()); err != nil {
			return Result{Err: errors.New("nothing changed, the backup failed: " + err.Error())}
		}
	}
	if err := os.MkdirAll(filepath.Dir(link), 0755); err != nil {
		return Result{Err: err}
	}
	if err := os.Symlink(target, link); err != nil {
		return Result{Err: err}
	}
	return r
}

// Describe names what is at path: a link and its target, a folder or a file.
func Describe(path string, info fs.FileInfo) string {
	switch {
	case info.Mode()&fs.ModeSymlink != 0:
		target, _ := os.Readlink(path)
		return "a link to " + target
	case info.IsDir():
		return "a folder"
	}
	return "a file"
}

// Backup moves path, itself and not what a link points at, into the backup
// name Reserve claims for it; os.Rename refuses to replace any folder, so the
// rename replaces that claim.
func Backup(path string, folder bool) (string, error) {
	dest, err := Reserve(path, folder)
	if err != nil {
		return "", err
	}
	if err := syscall.Rename(path, dest); err != nil {
		os.Remove(dest)
		return "", &os.LinkError{Op: "rename", Old: path, New: dest, Err: err}
	}
	return dest, nil
}

// Reserve claims the backup name for path: backups/<date>/ under its path in
// HOME. A name already taken gets .1, .2, ...; the name is claimed with an
// empty file or folder, so a backup made meanwhile is never overwritten.
func Reserve(path string, folder bool) (string, error) {
	dir, err := register.StateFile("backups/" + time.Now().Format("2006-01-02"))
	if err != nil {
		return "", err
	}
	name := dir + "/" + strings.TrimPrefix(path, os.Getenv("HOME")+"/")
	parent, _ := filepath.Split(name)
	if err := os.MkdirAll(parent, 0700); err != nil {
		return "", err
	}
	dest := name
	for i := 1; ; i++ {
		if err = claim(dest, folder); !errors.Is(err, fs.ErrExist) {
			break
		}
		dest = fmt.Sprintf("%s.%d", name, i)
	}
	return dest, err
}

func claim(path string, folder bool) error {
	if folder {
		return os.Mkdir(path, 0700)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	return f.Close()
}

// Inside returns target's path in a content source that really holds it,
// by the name it was reached through when that name leads to the same file.
func Inside(s register.Source, target string) (string, bool) {
	dir, err := filepath.EvalSymlinks(s.Path)
	if err != nil || s.Kind != "content" {
		return "", false
	}
	file, err := filepath.EvalSymlinks(target)
	if err != nil || !Within(dir, file) {
		return "", false
	}
	if rel, err := filepath.Rel(s.Path, target); err == nil && filepath.IsLocal(rel) && Resolved(s.Path+"/"+rel) == file {
		return rel, true
	}
	rel, _ := filepath.Rel(dir, file)
	return rel, true
}

// Through reports whether target is reached through link: resolving target
// one element at a time, following each link as the kernel does, steps on
// link itself (its folder resolved, so a link stays the link).
func Through(target, link string) bool {
	dir, name := filepath.Split(link)
	entry := filepath.Join(Resolved(dir), name)
	dir, rest := "/", strings.Split(target, "/")
	for hops := 0; len(rest) > 0; {
		name := rest[0]
		rest = rest[1:]
		switch name {
		case "", ".":
			continue
		case "..":
			dir = filepath.Dir(dir)
			continue
		}
		next := filepath.Join(dir, name)
		if next == entry {
			return true
		}
		target, err := os.Readlink(next)
		if err != nil {
			dir = next
			continue
		}
		if hops++; hops > 255 {
			return true
		}
		if filepath.IsAbs(target) {
			dir = "/"
		}
		rest = append(strings.Split(target, "/"), rest...)
	}
	return false
}

// Within reports whether path is dir or lies inside it, by name.
func Within(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && filepath.IsLocal(rel)
}

// InSource returns the registered source that holds the folder link would
// be written in, following links in the part of that folder that exists.
func InSource(link string, sources []register.Source) (string, bool) {
	dir, _ := filepath.Split(link)
	real, rest := filepath.Clean(dir), ""
	for {
		if r, err := filepath.EvalSymlinks(real); err == nil {
			real = filepath.Join(r, rest)
			break
		}
		if real == filepath.Dir(real) {
			break
		}
		real, rest = filepath.Dir(real), filepath.Join(filepath.Base(real), rest)
	}
	for _, s := range sources {
		if Within(Resolved(s.Path), real) {
			return s.Name, true
		}
	}
	return "", false
}

// Holds returns the registered source that lies at link or inside it, so
// replacing link would move that source away. It compares the folders
// themselves, not their names, which may differ in case only on macOS.
func Holds(link string, sources []register.Source) (string, bool) {
	here, err := os.Lstat(link)
	if err != nil {
		return "", false
	}
	for _, s := range sources {
		for dir := Resolved(s.Path); ; dir = filepath.Dir(dir) {
			if info, err := os.Stat(dir); err == nil && os.SameFile(here, info) {
				return s.Name, true
			}
			if dir == filepath.Dir(dir) {
				break
			}
		}
	}
	return "", false
}

// Dest writes path, absolute or ~/..., as ~/... when it lies inside HOME.
func Dest(path string) (string, bool) {
	rel, ok := strings.CutPrefix(path, "~/")
	if !ok {
		var err error
		if rel, err = filepath.Rel(os.Getenv("HOME"), path); err != nil || !filepath.IsAbs(path) {
			return "", false
		}
	}
	if !filepath.IsLocal(rel) {
		return "", false
	}
	return "~/" + filepath.Clean(rel), true
}

// Home is HOME, which must be an absolute path to a folder.
func Home() (string, error) {
	home := os.Getenv("HOME")
	if info, err := os.Stat(home); !filepath.IsAbs(home) || err != nil || !info.IsDir() {
		return "", errors.New("HOME is not an absolute path to a folder")
	}
	return home, nil
}

// Resolved is path with every link in it followed, or path itself when that
// fails.
func Resolved(path string) string {
	if r, err := filepath.EvalSymlinks(path); err == nil {
		return r
	}
	return path
}
