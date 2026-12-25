package pack

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Boy1ngChen/nutshell/internal/register"
)

// Entry is one entry of a part read from a package: its path in the part
// ("" for the part itself), a folder, a link to Link, or a file whose
// contents hash to Sum (SHA-256).
type Entry struct {
	Rel  string
	Dir  bool
	Link string
	Mode fs.FileMode
	Sum  [sha256.Size]byte
}

// Loaded is one part of a package: nutshell.json (part "manifest"), a
// source, a bot or the work folder, with its entries in package order.
type Loaded struct {
	Part, Name string
	Entries    []Entry
}

// Placed is a part with the place it goes on this machine, and the reason
// it is a conflict whatever is there, if the caller found one.
type Placed struct {
	Loaded
	Dest, Conflict string
}

type Change struct {
	Part string `json:"part"`
	Name string `json:"name"`
	Path string `json:"path"`
}

type Conflict struct {
	Part   string `json:"part"`
	Name   string `json:"name"`
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

type Outcome struct {
	Changes   []Change
	Conflicts []Conflict
}

// each calls do for every entry of the package, in order.
func each(pkg string, do func(h *tar.Header, r io.Reader) error) error {
	f, err := os.Open(pkg)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("%w: %s is not a gzip file: %v", ErrRefused, pkg, err)
	}
	r := tar.NewReader(gz)
	for {
		h, err := r.Next()
		if err == io.EOF {
			return nil
		} else if err != nil {
			return fmt.Errorf("%w: %s is not a tar file: %v", ErrRefused, pkg, err)
		}
		if err := do(h, r); err != nil {
			return err
		}
	}
}

// locate names the part an entry belongs to and its path in that part;
// skip is set for the top folders and bin/, and part is "" for an entry in
// no part. A source or bot name is one register takes; a work folder name
// is any one folder name, as workdir takes it.
func locate(h *tar.Header) (part, name, rel string, skip bool) {
	steps := strings.Split(strings.TrimSuffix(h.Name, "/"), "/")
	switch {
	case len(steps) == 1 && h.Typeflag == tar.TypeDir:
		return "", "", "", true
	case len(steps) == 2 && steps[1] == "nutshell.json" && h.Typeflag == tar.TypeReg:
		return "manifest", "nutshell.json", "", false
	case len(steps) >= 2 && steps[1] == "bin" && h.Typeflag != tar.TypeSymlink:
		return "", "", "", true
	case len(steps) == 2 && h.Typeflag == tar.TypeDir && slices.Contains([]string{"sources", "bots", "agent-work"}, steps[1]):
		return "", "", "", true
	case len(steps) < 3:
		return "", "", "", false
	}
	for p, dir := range Dirs {
		if dir == steps[1] && (p == "agent-work" || register.ValidName(steps[2])) {
			return p, steps[2], strings.Join(steps[3:], "/"), false
		}
	}
	return "", "", "", false
}

// Read checks a package before anything is written and returns its
// manifest and its parts: only files, folders and links, each under
// nutshell-move/ (so none is absolute) in a part, once, none climbing,
// below a link, or a link out of its part (Inside, the judge pack uses).
// bin/ is checked and skipped. The first part is nutshell.json. Files are
// hashed, not kept, so a large package needs no more memory than a small
// one.
func Read(pkg string) ([]byte, []Loaded, error) {
	refuse := func(name, why string) error { return fmt.Errorf("%w: %s: %s", ErrRefused, name, why) }
	parts := []Loaded{{Part: "manifest", Name: "nutshell.json"}}
	var manifest []byte
	seen := map[string]bool{}
	err := each(pkg, func(h *tar.Header, r io.Reader) error {
		name := strings.TrimSuffix(h.Name, "/")
		steps := strings.Split(name, "/")
		switch {
		case path.Clean(name) != name || slices.Contains(steps, ".."):
			return refuse(h.Name, "a name that is not clean or climbs")
		case steps[0] != Top:
			return refuse(h.Name, "outside "+Top+"/")
		case seen[name]:
			return refuse(h.Name, "a second entry with this name")
		case h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeDir && h.Typeflag != tar.TypeSymlink:
			return refuse(h.Name, fmt.Sprintf("an entry of type %q, not a file, folder or link", h.Typeflag))
		}
		seen[name] = true
		part, partName, rel, skip := locate(h)
		switch {
		case skip:
			return nil
		case part == "":
			return refuse(h.Name, "in no part of the package")
		case rel == "" && (h.Typeflag == tar.TypeSymlink || part != "manifest" && h.Typeflag != tar.TypeDir):
			return refuse(h.Name, "a part that is not a folder")
		}
		e := Entry{Rel: rel, Dir: h.Typeflag == tar.TypeDir, Mode: fs.FileMode(h.Mode).Perm()}
		if h.Typeflag == tar.TypeSymlink {
			e.Link = h.Linkname
		}
		if h.Typeflag == tar.TypeReg {
			sum := sha256.New()
			var w io.Writer = sum
			if part == "manifest" {
				w = io.MultiWriter(sum, (*bytesWriter)(&manifest))
			}
			if _, err := io.Copy(w, r); err != nil {
				return fmt.Errorf("%w: %s: %v", ErrRefused, h.Name, err)
			}
			sum.Sum(e.Sum[:0])
		}
		i := slices.IndexFunc(parts, func(l Loaded) bool { return l.Part == part && l.Name == partName })
		if i < 0 {
			parts, i = append(parts, Loaded{Part: part, Name: partName}), len(parts)
		}
		parts[i].Entries = append(parts[i].Entries, e)
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	if len(parts[0].Entries) == 0 {
		return nil, nil, fmt.Errorf("%w: %s holds no %s/nutshell.json", ErrRefused, pkg, Top)
	}
	for _, l := range parts[1:] {
		links := map[string]string{}
		for _, e := range l.Entries {
			if e.Link != "" {
				links[e.Rel] = e.Link
			}
		}
		where := Top + "/" + Dirs[l.Part] + "/" + l.Name + "/"
		for _, e := range l.Entries {
			for above := path.Dir(e.Rel); above != "." && e.Rel != ""; above = path.Dir(above) {
				if _, ok := links[above]; ok {
					return nil, nil, refuse(where+e.Rel, "below the link "+above)
				}
			}
			if e.Link != "" && !Inside(links, e.Rel) {
				return nil, nil, refuse(where+e.Rel, "a link to "+e.Link+", outside its part")
			}
		}
	}
	return manifest, parts, nil
}

// bytesWriter collects what is written to it.
type bytesWriter []byte

func (b *bytesWriter) Write(p []byte) (int, error) {
	*b = append(*b, p...)
	return len(p), nil
}

// Unpack writes each part of the package at pkg at its place when nothing
// is there, leaves it when exactly its entries are there, and otherwise
// reports a conflict and writes nothing of it. The parts to write are
// streamed from the package a second time; links are made after every file
// and folder. A write that fails removes the places it made, so a failed
// run leaves nothing half written. dryRun reports the same and writes
// nothing.
func Unpack(pkg string, parts []Placed, dryRun bool) (Outcome, error) {
	var o Outcome
	write := map[string]Placed{}
	for _, p := range parts {
		conflict := func(why string) { o.Conflicts = append(o.Conflicts, Conflict{p.Part, p.Name, p.Dest, why}) }
		if p.Conflict != "" {
			conflict(p.Conflict)
			continue
		}
		if _, err := os.Lstat(p.Dest); err == nil {
			if why := differs(p); why != "" {
				conflict(why)
			}
			continue
		} else if !errors.Is(err, fs.ErrNotExist) {
			return Outcome{}, err
		}
		o.Changes = append(o.Changes, Change{p.Part, p.Name, p.Dest})
		write[p.Part+"/"+p.Name] = p
	}
	if dryRun || len(write) == 0 {
		return o, nil
	}
	if err := place(pkg, write); err != nil {
		for _, p := range write {
			os.RemoveAll(p.Dest)
		}
		return Outcome{}, err
	}
	return o, nil
}

// differs says how what is at p.Dest differs from p's entries, "" when it
// holds exactly them.
func differs(p Placed) string {
	want := map[string]Entry{}
	for _, e := range p.Entries {
		want[e.Rel] = e
	}
	var why string
	filepath.WalkDir(p.Dest, func(file string, d fs.DirEntry, err error) error {
		rel := strings.TrimPrefix(strings.TrimPrefix(file, p.Dest), "/")
		e, ok := want[rel]
		delete(want, rel)
		switch {
		case err != nil:
			why = err.Error()
		case !ok:
			why = file + " is not in the package"
		case d.IsDir() != e.Dir || (d.Type()&fs.ModeSymlink != 0) != (e.Link != ""):
			why = file + " is another kind of entry"
		case e.Link != "":
			if link, _ := os.Readlink(file); link != e.Link {
				why = file + " links elsewhere"
			}
		case !e.Dir:
			if sum, err := hash(file); err != nil || sum != e.Sum {
				why = file + " has other contents"
			}
		}
		if why != "" {
			return filepath.SkipAll
		}
		return nil
	})
	for rel := range want {
		if why == "" {
			why = filepath.Join(p.Dest, rel) + " is missing"
		}
	}
	if why != "" {
		why += "; unpack never merges or replaces"
	}
	return why
}

func hash(file string) ([sha256.Size]byte, error) {
	var sum [sha256.Size]byte
	f, err := os.Open(file)
	if err != nil {
		return sum, err
	}
	defer f.Close()
	h := sha256.New()
	_, err = io.Copy(h, f)
	h.Sum(sum[:0])
	return sum, err
}

// place writes the parts in write, keyed part/name, at their places, which
// do not exist: folders and files with their stored mode bits as the
// package streams by, then every part's links, then every folder's mode,
// so a failure comes before any folder is made read-only. Each entry of the
// second read must be one the first read checked, of the same kind and,
// for a file, with the same contents, and every checked entry must come
// again: a package that changed between the reads is an error.
func place(pkg string, write map[string]Placed) error {
	checked := map[string]Entry{}
	for key, p := range write {
		if err := os.MkdirAll(filepath.Dir(p.Dest), 0755); err != nil {
			return err
		}
		for _, e := range p.Entries {
			if e.Link == "" {
				checked[key+"/"+e.Rel] = e
			}
		}
	}
	changed := fmt.Errorf("%s changed while it was unpacked", pkg)
	err := each(pkg, func(h *tar.Header, r io.Reader) error {
		part, name, rel, skip := locate(h)
		p, ok := write[part+"/"+name]
		if skip || !ok || h.Typeflag == tar.TypeSymlink {
			return nil
		}
		e, ok := checked[part+"/"+name+"/"+rel]
		delete(checked, part+"/"+name+"/"+rel)
		if !ok || e.Dir != (h.Typeflag == tar.TypeDir) {
			return changed
		}
		file := filepath.Join(p.Dest, rel)
		if e.Dir {
			return os.MkdirAll(file, 0700)
		}
		if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
			return err
		}
		sum, err := writeFile(file, e.Mode, r)
		if err == nil && sum != e.Sum {
			err = changed
		}
		return err
	})
	if err == nil && len(checked) > 0 {
		err = changed
	}
	if err != nil {
		return err
	}
	for _, p := range write {
		for _, e := range p.Entries {
			if e.Link == "" {
				continue
			}
			file := filepath.Join(p.Dest, e.Rel)
			if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
				return err
			}
			if err := os.Symlink(e.Link, file); err != nil {
				return err
			}
		}
	}
	for _, p := range write {
		for _, e := range slices.Backward(p.Entries) {
			if e.Dir {
				if err := os.Chmod(filepath.Join(p.Dest, e.Rel), e.Mode); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// writeFile writes a new file with mode and returns the hash of what it
// wrote.
func writeFile(file string, mode fs.FileMode, r io.Reader) ([sha256.Size]byte, error) {
	var sum [sha256.Size]byte
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return sum, err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h), r)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Chmod(file, mode)
	}
	h.Sum(sum[:0])
	return sum, err
}
