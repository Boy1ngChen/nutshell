// Layer 2 (tools): unpack puts a move package's parts where the manifest
// inside it expects them on the new machine. Each test packs in a
// temporary HOME A (packFixture) and unpacks into a fresh HOME B, with
// fake Orca and a local mirror for the git source. TestUnpack: a dry run
// reports every part and writes nothing; the real run restores every
// carried file byte for byte with its mode at R/<name>, R/bots/<name>, the
// work folder's place and R/nutshell.json, never bin/, and records R as
// the root; a second run is unchanged; then the walk on B registers the
// source at R/<name>, records the unpacked work folder with its notes,
// copies the bots' files into their homes (still executable), and plan
// shows those sections done; unpacking after the walk changed the work
// folder is a conflict for that part only. TestUnpackPlaces: with the
// source registered elsewhere on B, the source is a conflict, the register
// file stays as it was, and the work folder goes next to the registered
// source; a destination with other contents is a conflict and stays
// byte-identical while the other parts are written; a work folder at a
// ~/... path, named as workdir allows but register would not, lands there;
// a write that fails part-way removes every place it made. TestUnpackRefuses: a crafted package with an
// absolute name, a climb, an entry outside nutshell-move/ or in no part, a
// source the manifest does not list, a link out of its part, two links
// that climb out together, an entry below a link, a hard link, a device
// or a duplicate entry is refused and writes nothing but its log line.
// Run go test -run '^TestUnpack'.
package cmd

import (
	"archive/tar"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// packOnA packs packFixture's HOME A, after edit may change the manifest,
// and returns the package and its entries.
func packOnA(t *testing.T, edit func(manifest string)) (string, map[string]packEntry) {
	t.Helper()
	useTempHome(t)
	manifest := packFixture(t)
	if edit != nil {
		edit(manifest)
	}
	pkg := t.TempDir() + "/move.tar.gz"
	botRun(t, 0, "", "pack", "--manifest", manifest, "--out", pkg)
	return pkg, readPackage(t, pkg)
}

// moveToB starts machine B: a fresh HOME, fake Orca, and the git source's
// URL mapped to a local repository.
func moveToB(t *testing.T) (home, root string) {
	t.Helper()
	useTempHome(t)
	fakeOrca(t)
	fixtures := repoFixture(t)
	bareRepo(t, fixtures, "setup", map[string]string{"README": "setup\n"})
	home = os.Getenv("HOME")
	return home, home + "/move"
}

// sameAsPackage checks every entry of the package below prefix against
// the folder dest on B: contents, mode bits and link targets.
func sameAsPackage(t *testing.T, entries map[string]packEntry, prefix, dest string) {
	t.Helper()
	n := 0
	for name, e := range entries {
		rel, ok := strings.CutPrefix(name, prefix)
		if !ok || e.typ == tar.TypeDir {
			continue
		}
		n++
		file := dest + "/" + rel
		info, err := os.Lstat(file)
		switch {
		case err != nil:
			t.Errorf("%s: %v", file, err)
		case e.typ == tar.TypeSymlink:
			if link, _ := os.Readlink(file); link != e.link {
				t.Errorf("%s links to %q, want %q", file, link, e.link)
			}
		case readFile(file) != e.content || int64(info.Mode().Perm()) != e.mode:
			t.Errorf("%s: mode %v, want %o", file, info.Mode(), e.mode)
		}
	}
	if n == 0 {
		t.Errorf("no entries below %s", prefix)
	}
}

func TestUnpack(t *testing.T) {
	pkg, entries := packOnA(t, nil)
	home, root := moveToB(t)
	state := os.Getenv("XDG_STATE_HOME") + "/nutshell"
	before := treeHash(t, "", home)
	got, text := botRun(t, 0, "", "unpack", pkg, "--root", root, "--dry-run")
	if got["status"] != "changed" || len(got["changes"].([]any)) != 5 || got["manifest"] != root+"/nutshell.json" || treeHash(t, "", home) != before {
		t.Errorf("dry run: %s", text)
	}

	got, text = botRun(t, 0, "", "unpack", pkg, "--root", root)
	if got["status"] != "changed" || !strings.Contains(text, `{"part":"agent-work","name":"agent-work","path":"`+root+`/agent-work"}`) {
		t.Errorf("unpack: %s", text)
	}
	if readFile(root+"/nutshell.json") != entries["nutshell-move/nutshell.json"].content {
		t.Error("nutshell.json differs")
	}
	sameAsPackage(t, entries, "nutshell-move/sources/local/", root+"/local")
	sameAsPackage(t, entries, "nutshell-move/bots/", root+"/bots")
	sameAsPackage(t, entries, "nutshell-move/agent-work/agent-work/", root+"/agent-work")
	if _, err := os.Lstat(root + "/bin"); err == nil {
		t.Error("bin/ was unpacked")
	}
	if r := readFile(state + "/root.json"); !strings.Contains(r, root) {
		t.Errorf("root.json: %s", r)
	}
	if log := readFile(state + "/log.jsonl"); !strings.Contains(log, `"tool":"unpack"`) || strings.Contains(log, "my notes") {
		t.Errorf("log: %s", log)
	}
	if got, text := botRun(t, 0, "", "unpack", pkg, "--root", root); got["status"] != "unchanged" {
		t.Errorf("second unpack: %s", text)
	}

	// The walk on B finds each part where its section looks.
	manifest := root + "/nutshell.json"
	botRun(t, 0, "", "register", "apply", "--manifest", manifest)
	if sources := readFile(state + "/register.json"); !strings.Contains(sources, `"path": "`+root+`/local"`) {
		t.Errorf("register: %s", sources)
	}
	botRun(t, 0, "", "workdir", "apply", "--manifest", manifest)
	if readFile(root+"/agent-work/notes.md") != "my notes\n" || !strings.Contains(readFile(state+"/managed.json"), `"path": "`+root+`/agent-work"`) {
		t.Errorf("workdir: %s", readFile(state+"/managed.json"))
	}
	for _, b := range []string{"helper", "plain"} {
		orcaMade(t, home+"/.orca/bots/"+b)
	}
	newOrcaFake(t).answer("bot list --json", `{"bots":[{"id":"bot-b","name":"helper"},{"id":"bot-b","name":"plain"}],"clients":[]}`)
	botRun(t, 0, "", "orca", "apply", "--manifest", manifest)
	for _, b := range []string{"helper", "plain"} {
		callJSON(t, 0, "done", "orca:bot-settings:"+b, "--manifest", manifest)
	}
	if info, err := os.Stat(home + "/.orca/bots/helper/tools/run.sh"); err != nil || info.Mode()&0111 == 0 {
		t.Errorf("the bot's tool: %v %v", info, err)
	}
	if s := states(t, manifest); !strings.Contains(s, "register:done") || !strings.Contains(s, "workdir:done") || !strings.Contains(s, "orca:done") {
		t.Errorf("plan on B: %s", s)
	}
	got, text = botRun(t, 3, "", "unpack", pkg, "--root", root)
	if conflicts := got["conflicts"].([]any); len(conflicts) != 1 || conflicts[0].(map[string]any)["part"] != "agent-work" {
		t.Errorf("unpack after the walk: %s", text)
	}
}

func TestUnpackPlaces(t *testing.T) {
	pkg, entries := packOnA(t, nil)
	home, root := moveToB(t)
	writeFile(t, home+"/elsewhere/local/mine.md", "mine\n")
	callJSON(t, 0, "register", "local", "--kind", "content", "--path", home+"/elsewhere/local")
	register := readFile(os.Getenv("XDG_STATE_HOME") + "/nutshell/register.json")
	writeFile(t, root+"/bots/helper/MEMORY.md", "other memory\n")
	got, text := botRun(t, 3, "", "unpack", pkg, "--root", root)
	conflicts := mustJSON(got["conflicts"])
	if !strings.Contains(conflicts, `"name":"local"`) || !strings.Contains(conflicts, `"name":"helper"`) || len(got["conflicts"].([]any)) != 2 {
		t.Errorf("conflicts: %s", text)
	}
	if readFile(os.Getenv("XDG_STATE_HOME")+"/nutshell/register.json") != register {
		t.Error("the register changed")
	}
	if readFile(root+"/bots/helper/MEMORY.md") != "other memory\n" {
		t.Error("the conflicting file changed")
	}
	for _, missing := range []string{root + "/local", root + "/bots/helper/memory"} {
		if _, err := os.Lstat(missing); err == nil {
			t.Errorf("%s was written for a part in conflict", missing)
		}
	}
	sameAsPackage(t, entries, "nutshell-move/bots/plain/", root+"/bots/plain")
	sameAsPackage(t, entries, "nutshell-move/agent-work/agent-work/", home+"/elsewhere/agent-work")

	// A work folder at a ~/... path lands at that path on B.
	pkg, entries = packOnA(t, func(manifest string) {
		os.Rename(os.Getenv("HOME")+"/real-work", os.Getenv("HOME")+"/.real work") // a name workdir takes, register would not
		s := readFile(manifest)
		writeFile(t, manifest, strings.Replace(s, `{"sibling_of":"local","name":"agent-work"}`, `{"path":"~/.real work"}`, 1))
	})
	home, root = moveToB(t)
	botRun(t, 0, "", "unpack", pkg, "--root", root)
	sameAsPackage(t, entries, "nutshell-move/agent-work/.real work/", home+"/.real work")

	// A write that fails after other parts were written (the work folder's
	// parent cannot be written) removes every place it made.
	pkg, _ = packOnA(t, func(manifest string) {
		os.MkdirAll(os.Getenv("HOME")+"/locked", 0755)
		os.Rename(os.Getenv("HOME")+"/real-work", os.Getenv("HOME")+"/locked/real-work")
		s := readFile(manifest)
		writeFile(t, manifest, strings.Replace(s, `{"sibling_of":"local","name":"agent-work"}`, `{"path":"~/locked/real-work"}`, 1))
	})
	home, root = moveToB(t)
	os.Mkdir(home+"/locked", 0555)
	defer os.Chmod(home+"/locked", 0755)
	if got, text := botRun(t, 1, "", "unpack", pkg, "--root", root); got["error"].(map[string]any)["code"] != "state_error" {
		t.Errorf("a failed write: %s", text)
	}
	for _, gone := range []string{root + "/nutshell.json", root + "/local", root + "/bots/helper", home + "/locked/real-work"} {
		if _, err := os.Lstat(gone); err == nil {
			t.Errorf("%s stayed after the failed write", gone)
		}
	}
}

// craft writes a package of the given entries, each a header and, for a
// file, its contents.
type crafted struct {
	h    tar.Header
	data string
}

func craft(t *testing.T, file string, entries ...crafted) {
	t.Helper()
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	w := tar.NewWriter(gz)
	for _, e := range entries {
		e.h.Size = int64(len(e.data))
		if e.h.Mode == 0 {
			e.h.Mode = 0644
		}
		if err := w.WriteHeader(&e.h); err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(e.data))
	}
	w.Close()
	gz.Close()
	f.Close()
}

func TestUnpackRefuses(t *testing.T) {
	home, root := moveToB(t)
	dir := t.TempDir()
	file := func(name, data string) crafted {
		return crafted{tar.Header{Name: name, Typeflag: tar.TypeReg}, data}
	}
	link := func(name, target string) crafted {
		return crafted{tar.Header{Name: name, Typeflag: tar.TypeSymlink, Linkname: target}, ""}
	}
	base := []crafted{file("nutshell-move/nutshell.json", `{"nutshell":1,"sections":[{"tool":"register","section":{"sources":[{"name":"local","kind":"content"}]}}]}`),
		file("nutshell-move/sources/local/ok.md", "ok\n")}
	log := os.Getenv("XDG_STATE_HOME") + "/nutshell/log.jsonl" // a refused write is logged too
	os.MkdirAll(filepath.Dir(log), 0700)
	before := treeHash(t, log, home)
	for why, bad := range map[string][]crafted{
		"absolute":     {file("/nutshell-move/sources/local/x", "x")},
		"climb":        {file("nutshell-move/sources/local/../../../x", "x")},
		"outside":      {file("other/x", "x")},
		"in no part":   {file("nutshell-move/extra/x", "x")},
		"unlisted":     {file("nutshell-move/sources/stranger/x", "x")},
		"link out":     {link("nutshell-move/sources/local/l", "../../x")},
		"chain":        {link("nutshell-move/sources/local/here", "."), link("nutshell-move/sources/local/via", "here/../x")},
		"below a link": {link("nutshell-move/sources/local/here", "."), file("nutshell-move/sources/local/here/x", "x")},
		"hard link":    {{tar.Header{Name: "nutshell-move/sources/local/h", Typeflag: tar.TypeLink, Linkname: "nutshell-move/sources/local/ok.md"}, ""}},
		"device":       {{tar.Header{Name: "nutshell-move/sources/local/d", Typeflag: tar.TypeChar, Devmajor: 1, Devminor: 3}, ""}},
		"duplicate":    {file("nutshell-move/sources/local/ok.md", "again\n")},
	} {
		pkg := filepath.Join(dir, strings.ReplaceAll(why, " ", "-")+".tar.gz")
		craft(t, pkg, append(append([]crafted{}, base...), bad...)...)
		got, text := botRun(t, 1, "", "unpack", pkg, "--root", root)
		if e, _ := got["error"].(map[string]any); e == nil || e["code"] != "refused" {
			t.Errorf("%s: %s", why, text)
		}
		if treeHash(t, log, home) != before {
			t.Fatalf("%s: unpack wrote to B", why)
		}
	}
	pkg := dir + "/good.tar.gz"
	craft(t, pkg, base...)
	if got, text := botRun(t, 0, "", "unpack", pkg, "--root", root); got["status"] != "changed" || readFile(root+"/local/ok.md") != "ok\n" {
		t.Errorf("the base package: %s", text)
	}
}
