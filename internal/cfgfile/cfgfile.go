package cfgfile

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/Boy1ngChen/nutshell/internal/ensure"
)

// state is where one config file stands in the current command.
type state int

const (
	untouched state = iota
	saved
	refused
)

// record is one config file: its state, and once saved, where its original
// contents went (empty when the file was absent).
type record struct {
	state  state
	backup string
	err    error
}

// records holds one record per config file, keyed by its real path, for the
// current command.
var records = map[string]*record{}

// ErrRefused marks a write skipped because the original could not be saved.
var ErrRefused = errors.New("the original could not be backed up, so nothing is written to it")

// Reset starts a new command: every config file is untouched again.
func Reset() {
	records = map[string]*record{}
}

// Real is the file path names, with every link followed; for a file that
// does not exist yet, its nearest existing folder, links followed, and the
// rest of the path as given, so the name stays the same once it is created.
func Real(path string) (string, error) {
	if r, err := filepath.EvalSymlinks(path); err == nil {
		return r, nil
	}
	if _, err := os.Lstat(path); err == nil {
		return "", fmt.Errorf("%s is a link to a missing file", path)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	rest := filepath.Base(path)
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		if r, err := filepath.EvalSymlinks(dir); err == nil {
			return filepath.Join(r, rest), nil
		}
		if filepath.Dir(dir) == dir {
			return path, nil
		}
		rest = filepath.Join(filepath.Base(dir), rest)
	}
}

// Save makes sure the original of path is kept before anything writes to it,
// cfgfile itself or a native command that edits the same file. The first
// Save copies the contents, following a link, into backups/<date>/, or
// records that the file was absent; a failure refuses the file for the rest
// of the command. Later calls change nothing and return the first outcome.
func Save(path string) error {
	real, err := Real(path)
	if err != nil {
		return err
	}
	r := records[real]
	if r == nil {
		r = &record{}
		records[real] = r
	}
	switch r.state {
	case saved:
		return nil
	case refused:
		return fmt.Errorf("%w: %v", ErrRefused, r.err)
	}
	r.backup, r.err = copyOriginal(path, real)
	if r.err != nil {
		r.state = refused
		return fmt.Errorf("%w: %v", ErrRefused, r.err)
	}
	r.state = saved
	return nil
}

// Backup is where Save put the original of path: empty when the file was
// absent or has not been saved in this command.
func Backup(path string) string {
	real, err := Real(path)
	if r := records[real]; err == nil && r != nil && r.state == saved {
		return r.backup
	}
	return ""
}

func copyOriginal(path, real string) (string, error) {
	data, err := os.ReadFile(real)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	dest, err := ensure.Reserve(path, false)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(dest, data, 0600); err != nil {
		return "", err
	}
	return dest, nil
}

// Write replaces the contents of path after Save. The new contents go to a
// temporary file in the real file's folder, which is renamed over the real
// file, so a linked config stays a link; the file keeps its mode, and a new
// file is private to the user.
func Write(path string, content []byte) error {
	if err := Save(path); err != nil {
		return err
	}
	real, err := Real(path)
	if err != nil {
		return err
	}
	mode := fs.FileMode(0600)
	if info, err := os.Stat(real); err == nil {
		mode = info.Mode().Perm()
	}
	if err := os.MkdirAll(filepath.Dir(real), 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(real), "."+filepath.Base(real)+".nutshell-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(content); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), mode); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), real)
}
