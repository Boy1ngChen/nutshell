package pack

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"debug/buildinfo"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"

	"github.com/Boy1ngChen/nutshell/internal/credfile"
	"github.com/Boy1ngChen/nutshell/internal/register"
)

// Top is the one folder every entry of a package lies under.
const Top = "nutshell-move"

// ErrRefused marks a pack that would carry what must not travel or cannot
// land: the error names each reason.
var ErrRefused = errors.New("not packed")

// Folder is one carried folder: its part (source, bot or agent-work), its
// name, the folder on this machine and, for a bot, the walk of what it
// carries (nil carries the whole folder). Place is where it lands under the
// root on the new machine, "" when it lands elsewhere.
type Folder struct {
	Part, Name, Dir, Place string
	Walk                   func(dir string, do func(rel string, d fs.DirEntry)) error
}

// Part is one carried part and how many files and links it holds.
type Part struct {
	Part  string `json:"part"`
	Name  string `json:"name"`
	Files int    `json:"files"`
}

// Withheld is an entry left out of the package, by its path in the package
// below nutshell-move/.
type Withheld struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

type Result struct {
	Parts    []Part
	Withheld []Withheld
}

// Dirs are the package folders of the parts.
var Dirs = map[string]string{"source": "sources", "bot": "bots", "agent-work": "agent-work"}

// entry is one entry of a carried folder: its path relative to the folder,
// its file, and its link target.
type entry struct {
	rel, file, link string
	info            fs.FileInfo
}

// Pack writes the package at out: the manifest, the running nutshell and
// each build, and the folders. It refuses an out that exists or lies in a
// folder, two folders on one place, a build that is not this nutshell's or
// whose platform is carried already, and a credential file or a git URL
// with credentials in a source; in a bot home or the work folder such a
// file is left out and listed, as is a link out of its folder and an entry
// that is not a file, folder or link.
func Pack(out string, manifest []byte, folders []Folder, builds []string) (Result, error) {
	var r Result
	var refused []string
	out, err := filepath.Abs(out)
	if err != nil {
		return Result{}, err
	}
	if _, err := os.Lstat(out); err == nil {
		refused = append(refused, out+" exists")
	}
	places := []string{"nutshell.json"}
	for _, f := range folders {
		for _, p := range places {
			if f.Place != "" && (f.Place == p || strings.HasPrefix(f.Place, p+"/") || strings.HasPrefix(p, f.Place+"/")) {
				refused = append(refused, fmt.Sprintf("%s %s would land on %s, taken by another part", f.Part, f.Name, p))
			}
		}
		if f.Place != "" {
			places = append(places, f.Place)
		}
	}
	bins, err := binaries(builds)
	if err != nil {
		refused = append(refused, err.Error())
	}
	outDir, _ := filepath.EvalSymlinks(filepath.Dir(out))
	carried := make([][]entry, len(folders))
	for i, f := range folders {
		dir, err := filepath.EvalSymlinks(f.Dir)
		if info, statErr := os.Stat(dir); err != nil || statErr != nil || !info.IsDir() {
			refused = append(refused, fmt.Sprintf("%s %s: %s is not a folder", f.Part, f.Name, f.Dir))
			continue
		}
		if outDir == dir || strings.HasPrefix(outDir, dir+"/") {
			refused = append(refused, out+" lies in "+f.Dir+", which is carried")
		}
		entries, withheld, credentials, err := walk(f, dir)
		if err != nil {
			return Result{}, err
		}
		carried[i] = entries
		for _, w := range withheld {
			w.Path = Dirs[f.Part] + "/" + f.Name + "/" + w.Path
			r.Withheld = append(r.Withheld, w)
		}
		if f.Part == "source" && len(credentials) > 0 {
			refused = append(refused, fmt.Sprintf("source %s holds credential files, and a source travels whole: %s", f.Name, strings.Join(credentials, ", ")))
		}
	}
	if len(refused) > 0 {
		return Result{}, fmt.Errorf("%w: %s", ErrRefused, strings.Join(refused, "; "))
	}
	file, err := os.OpenFile(out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return Result{}, err
	}
	err = write(file, manifest, bins, folders, carried, &r)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(out)
		return Result{}, err
	}
	return r, nil
}

// walk lists what folder f, at its real folder dir, carries, what it leaves
// out, and which of what it leaves out are credentials.
func walk(f Folder, dir string) (entries []entry, withheld []Withheld, credentials []string, err error) {
	links := map[string]string{}
	do := func(rel string, d fs.DirEntry) {
		info, err := d.Info()
		if err != nil {
			withheld = append(withheld, Withheld{rel, "cannot be read: " + err.Error()})
			return
		}
		e := entry{rel: rel, file: dir + "/" + rel, info: info}
		switch mode := info.Mode(); {
		case mode.IsDir():
		case mode&fs.ModeSymlink != 0:
			if e.link, err = os.Readlink(e.file); err != nil {
				withheld = append(withheld, Withheld{rel, "cannot be read: " + err.Error()})
				return
			}
			links[rel] = e.link
		case !mode.IsRegular():
			withheld = append(withheld, Withheld{rel, "not a file, folder or link"})
			return
		case credfile.Match(rel):
			withheld, credentials = append(withheld, Withheld{rel, "a credential file"}), append(credentials, rel)
			return
		case path.Base(rel) == "config" && slices.Contains(strings.Split(path.Dir(rel), "/"), ".git") && credentialURL(e.file):
			withheld, credentials = append(withheld, Withheld{rel, "a git config with credentials in a URL"}), append(credentials, rel)
			return
		}
		entries = append(entries, e)
	}
	if f.Walk != nil {
		err = f.Walk(dir, do)
	} else {
		err = filepath.WalkDir(dir, func(file string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if file != dir {
				do(strings.TrimPrefix(file, dir+"/"), d)
			}
			return nil
		})
	}
	return slices.DeleteFunc(entries, func(e entry) bool {
		if e.link != "" && !Inside(links, e.rel) {
			withheld = append(withheld, Withheld{e.rel, "a link to " + e.link + ", outside the folder"})
			return true
		}
		return false
	}), withheld, credentials, err
}

// credentialURL reports whether a git config file (a repository's, or a
// submodule's under .git/modules) holds a URL with credentials
// (register.HasCredentials): a url or pushurl value, or the quoted name of
// a section such as [url "https://user:token@host/"]. A file it cannot read
// counts.
func credentialURL(file string) bool {
	f, err := os.Open(file)
	if err != nil {
		return true
	}
	defer f.Close()
	lines := bufio.NewScanner(f)
	for lines.Scan() {
		line := strings.TrimSpace(lines.Text())
		if _, name, ok := strings.Cut(line, `"`); strings.HasPrefix(line, "[") && ok && register.HasCredentials(strings.TrimSuffix(name, `"]`)) {
			return true
		}
		key, value, ok := strings.Cut(line, "=")
		key = strings.ToLower(strings.TrimSpace(key))
		if ok && (key == "url" || key == "pushurl") && register.HasCredentials(strings.Trim(strings.TrimSpace(value), `"`)) {
			return true
		}
	}
	return lines.Err() != nil
}

// binary is one nutshell build and the name it travels under.
type binary struct{ file, name string }

// binaries names the running nutshell and each build by platform. A build
// must be a Go program of the running nutshell's own module, for a platform
// not carried yet.
func binaries(builds []string) ([]binary, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	own, ok := debug.ReadBuildInfo()
	if !ok || own.Main.Path == "" {
		return nil, errors.New("the running nutshell has no module in its build information")
	}
	bins := []binary{{self, "nutshell-" + runtime.GOOS + "-" + runtime.GOARCH}}
	var refused []string
	for _, b := range builds {
		info, err := buildinfo.ReadFile(b)
		if err != nil {
			refused = append(refused, b+" is not a Go program with build information")
			continue
		}
		if info.Main.Path != own.Main.Path {
			refused = append(refused, b+" is another program ("+info.Path+"), not nutshell")
			continue
		}
		var goos, goarch string
		for _, s := range info.Settings {
			switch s.Key {
			case "GOOS":
				goos = s.Value
			case "GOARCH":
				goarch = s.Value
			}
		}
		name := "nutshell-" + goos + "-" + goarch
		if goos == "" || goarch == "" {
			refused = append(refused, b+" does not name its platform in its build information")
		} else if slices.ContainsFunc(bins, func(o binary) bool { return o.name == name }) {
			refused = append(refused, b+" is a second build for "+goos+"/"+goarch)
		} else {
			bins = append(bins, binary{b, name})
		}
	}
	if len(refused) > 0 {
		return nil, errors.New(strings.Join(refused, "; "))
	}
	return bins, nil
}

// write streams the package: the manifest, the builds, then each folder's
// entries, and fills r.Parts.
func write(file *os.File, manifest []byte, bins []binary, folders []Folder, carried [][]entry, r *Result) error {
	gz := gzip.NewWriter(file)
	t := tar.NewWriter(gz)
	dirs := map[string]bool{}
	dir := func(name string) error {
		if dirs[name] {
			return nil
		}
		dirs[name] = true
		return t.WriteHeader(&tar.Header{Name: name + "/", Typeflag: tar.TypeDir, Mode: 0755})
	}
	put := func(name string, mode fs.FileMode, data []byte) error {
		if err := t.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: int64(mode.Perm()), Size: int64(len(data))}); err != nil {
			return err
		}
		_, err := t.Write(data)
		return err
	}
	if err := dir(Top); err != nil {
		return err
	}
	if err := put(Top+"/nutshell.json", 0644, manifest); err != nil {
		return err
	}
	if err := dir(Top + "/bin"); err != nil {
		return err
	}
	for _, b := range bins {
		data, err := os.ReadFile(b.file)
		if err != nil {
			return err
		}
		if err := put(Top+"/bin/"+b.name, 0755, data); err != nil {
			return err
		}
		r.Parts = append(r.Parts, Part{"build", b.name, 1})
	}
	for i, f := range folders {
		root := Top + "/" + Dirs[f.Part] + "/" + f.Name
		if err := dir(Top + "/" + Dirs[f.Part]); err != nil {
			return err
		}
		if err := dir(root); err != nil {
			return err
		}
		part := Part{f.Part, f.Name, 0}
		for _, e := range carried[i] {
			var err error
			switch name := root + "/" + e.rel; {
			case e.info.IsDir():
				err = t.WriteHeader(&tar.Header{Name: name + "/", Typeflag: tar.TypeDir, Mode: int64(e.info.Mode().Perm())})
			case e.link != "":
				err = t.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeSymlink, Linkname: e.link, Mode: 0777})
				part.Files++
			default:
				var data []byte
				if data, err = os.ReadFile(e.file); err == nil {
					err = put(name, e.info.Mode(), data)
				}
				part.Files++
			}
			if err != nil {
				return err
			}
		}
		r.Parts = append(r.Parts, part)
	}
	if err := t.Close(); err != nil {
		return err
	}
	return gz.Close()
}
