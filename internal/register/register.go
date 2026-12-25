package register

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

type Source struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	Git  string `json:"git,omitempty"`
	Path string `json:"path"`
}

var (
	ErrInvalid     = errors.New("invalid source")
	ErrCredentials = errors.New("the git URL contains credentials or cannot be parsed; register it without them and let git use a credential helper or an SSH key")
	ErrConflict    = errors.New("another source with this name is registered; unregister it first")
)

var validName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// ValidName reports whether name is a valid source name: letters, digits,
// '.', '_' or '-', starting with a letter or digit. bot uses the same rule
// for bot names, which become folder names and pending ids.
func ValidName(name string) bool {
	return validName.MatchString(name)
}

func Load() ([]Source, error) {
	file, err := StateFile("register.json")
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var content struct{ Sources []Source }
	if err := json.Unmarshal(data, &content); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	return content.Sources, nil
}

// Add records s and reports whether the register changed. Registering the
// same source twice changes nothing.
func Add(s Source) (bool, error) {
	if err := s.check(); err != nil {
		return false, err
	}
	path, err := absolute(s.Path)
	if err != nil {
		return false, err
	}
	s.Path = path
	sources, err := Load()
	if err != nil {
		return false, err
	}
	i := slices.IndexFunc(sources, func(old Source) bool { return old.Name == s.Name })
	if i >= 0 && sources[i] == s {
		return false, nil
	}
	if i >= 0 {
		return false, ErrConflict
	}
	sources = append(sources, s)
	slices.SortFunc(sources, func(a, b Source) int { return strings.Compare(a.Name, b.Name) })
	return true, save(sources)
}

func (s Source) check() error {
	if !validName.MatchString(s.Name) || (s.Kind != "tools" && s.Kind != "content") || s.Path == "" || !utf8.ValidString(s.Git) {
		return fmt.Errorf("%w: need a name of letters, digits, '.', '_' or '-', --kind tools or content, and --path", ErrInvalid)
	}
	if HasCredentials(s.Git) {
		return ErrCredentials
	}
	return nil
}

// absolute prefixes a relative path with the working directory, without
// cleaning it, and refuses a result that is not UTF-8.
func absolute(path string) (string, error) {
	if !filepath.IsAbs(path) {
		cwd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		path = cwd + "/" + path
	}
	if !utf8.ValidString(path) {
		return "", fmt.Errorf("%w: the path is not UTF-8", ErrInvalid)
	}
	return path, nil
}

// Remove forgets the source called name and reports whether it was there.
func Remove(name string) (bool, error) {
	sources, err := Load()
	if err != nil {
		return false, err
	}
	kept := slices.DeleteFunc(sources, func(s Source) bool { return s.Name == name })
	if len(kept) == len(sources) {
		return false, nil
	}
	return true, save(kept)
}

// HasCredentials refuses a password or token in the userinfo, any userinfo on
// http(s), any query string ('?' in any form), and a URL it cannot parse or
// that hides another address (git's transport::address form). Like git, it
// treats a string without "://" as scp-like (git@host:path) or a local path.
func HasCredentials(raw string) bool {
	if !strings.Contains(raw, "://") {
		user, _, found := strings.Cut(raw, "@")
		return strings.Contains(raw, "?") || (found && strings.Contains(user, ":"))
	}
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" {
		return true
	}
	_, password := u.User.Password()
	return password || u.RawQuery != "" || (u.User != nil && (u.Scheme == "http" || u.Scheme == "https"))
}

// StateFile is the path of name in nutshell's state folder,
// $XDG_STATE_HOME/nutshell or ~/.local/state/nutshell.
func StateFile(name string) (string, error) {
	return xdgFile("XDG_STATE_HOME", ".local/state", name)
}

// DataFile is the path of name in nutshell's data folder,
// $XDG_DATA_HOME/nutshell or ~/.local/share/nutshell.
func DataFile(name string) (string, error) {
	return xdgFile("XDG_DATA_HOME", ".local/share", name)
}

func xdgFile(variable, fallback, name string) (string, error) {
	home, dir := os.Getenv("HOME"), os.Getenv(variable)
	if !filepath.IsAbs(dir) {
		if !filepath.IsAbs(home) {
			return "", errors.New("neither " + variable + " nor HOME is an absolute path")
		}
		dir = home + "/" + fallback
	}
	// Creating nutshell's folder must never create a missing HOME.
	if info, err := os.Stat(home); filepath.IsAbs(home) && (dir == home || strings.HasPrefix(dir, home+"/")) && (err != nil || !info.IsDir()) {
		return "", errors.New("HOME is not a folder; nutshell does not create it")
	}
	return dir + "/nutshell/" + name, nil
}

func save(sources []Source) error {
	file, err := StateFile("register.json")
	if err != nil {
		return err
	}
	return SaveJSON(file, struct {
		Sources []Source `json:"sources"`
	}{sources})
}

// SaveJSON writes v to file through a temporary file and a rename, so a crash
// never leaves half a file, and leaves the file alone when nothing changed.
func SaveJSON(file string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if old, err := os.ReadFile(file); err == nil && bytes.Equal(old, data) {
		return nil
	}
	dir, name := filepath.Split(file)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, name+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err := errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), file)
}
