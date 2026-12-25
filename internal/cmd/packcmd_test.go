// Layer 2 (tools): pack writes the move package, one tar.gz holding the
// manifest, the nutshell builds and what the manifest only lists. The
// tests run in a temporary HOME with a manifest written by hand: a
// local-only content source, a git source, a work folder next to the
// source (recorded through a link to the real folder) and two bot homes.
// TestPack: the package holds exactly the expected entries under
// nutshell-move/ (a bot's four carried entries, no SOUL.md, no
// __pycache__, no tools for a bot that does not ask for them, the work
// folder's real files with their modes); a marker under each
// credential-file name, and a git config (also a submodule's) with a
// credential URL, in the
// work folder or a bot home is left out and listed, and never reaches the
// package, the manifest or the log; a link out of the work folder is left
// out, one inside kept; --scan carries a repository made after the export
// and reports its unpushed fact, leaving the manifest file as it was; the
// running build is carried by its platform. TestPackRefuses: a credential
// file or a credential URL in a local-only source, a source the register
// does not hold, a bot home outside HOME, two parts on one place, an
// existing --out, a package inside a carried folder (also given relative
// from inside it), and --build
// with a non-Go file, another Go program or a second build of a carried
// platform all refuse the pack and write no package; a build of nutshell
// for another platform, made with the Go tool, is carried under its name.
// Run go test -run '^TestPack(Refuses)?$'.
package cmd

import (
	"archive/tar"
	"compress/gzip"
	"io"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// credentialNames are the credential-file rule's names, one marker each.
var credentialNames = []string{".env", ".env.local", "id_rsa", "secret.pem", "server.key", "cert.p12", "cert.pfx", "auth.json",
	"credentials.json", ".netrc", "vault.kdbx", ".ssh/config"}

// packFixture builds HOME A and returns the manifest path.
func packFixture(t *testing.T) string {
	t.Helper()
	home := os.Getenv("HOME")
	writeFile(t, home+"/src/local/rules.md", "the rules\n")
	os.Symlink("rules.md", home+"/src/local/also.md")
	callJSON(t, 0, "register", "local", "--kind", "content", "--path", home+"/src/local")

	work := home + "/real-work"
	writeFile(t, work+"/notes.md", "my notes\n")
	os.Chmod(work+"/notes.md", 0666) // bits a umask of 022 or 002 would strip
	writeFile(t, work+"/rebuild/tool.md", "a rebuild note\n")
	writeFile(t, work+"/run.sh", "#!/bin/sh\necho run\n")
	os.Chmod(work+"/run.sh", 0755)
	for _, name := range credentialNames {
		writeFile(t, work+"/creds/"+name, "CREDENTIAL-MARKER\n")
	}
	writeFile(t, work+"/.git/config", "[remote \"origin\"]\n\turl = https://me:CREDENTIAL-MARKER@example.invalid/w.git\n")
	writeFile(t, work+"/.git/modules/sub/config", "[remote \"origin\"]\n\turl = https://me:CREDENTIAL-MARKER@example.invalid/s.git\n")
	os.Symlink("notes.md", work+"/inside")
	os.Symlink("/etc/hostname", work+"/outside")
	os.Symlink(work, home+"/src/agent-work")

	bots := home + "/.orca/bots"
	writeFile(t, bots+"/helper/MEMORY.md", "remember\n")
	writeFile(t, bots+"/helper/memory/day.md", "a day\n")
	writeFile(t, bots+"/helper/memory/.env", "CREDENTIAL-MARKER\n")
	writeFile(t, bots+"/helper/skills/s/SKILL.md", "a skill\n")
	writeFile(t, bots+"/helper/tools/run.sh", "#!/bin/sh\n")
	os.Chmod(bots+"/helper/tools/run.sh", 0755)
	writeFile(t, bots+"/helper/tools/__pycache__/x.pyc", "cache\n")
	writeFile(t, bots+"/helper/bot.json", "{}\n")
	os.Symlink(home+"/src/local/rules.md", bots+"/helper/SOUL.md")
	writeFile(t, bots+"/plain/MEMORY.md", "plain memory\n")
	writeFile(t, bots+"/plain/tools/t.sh", "#!/bin/sh\n")

	manifest := home + "/nutshell.json"
	writeManifest(t, manifest, `{"tool":"register","section":{"sources":[{"name":"local","kind":"content"},`+
		`{"name":"setup","kind":"content","git":"https://example.invalid/setup.git"}]}}`,
		`{"tool":"workdir","section":{"sibling_of":"local","name":"agent-work"}}`,
		`{"tool":"orca","section":{"bots":[{"name":"helper","home":"~/.orca/bots/helper","memory":true,"skills":true,"tools":true},`+
			`{"name":"plain","home":"~/.orca/bots/plain","memory":true,"skills":false,"tools":false}],"items":[],"automations":[]}}`,
		`{"tool":"repo","section":{"repos":[]}}`)
	return manifest
}

// packEntry is one entry of a package read back: its type flag, mode,
// link target and content; readPackage maps entry names to them.
type packEntry struct {
	typ     byte
	mode    int64
	link    string
	content string
}

func readPackage(t *testing.T, file string) map[string]packEntry {
	t.Helper()
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	entries := map[string]packEntry{}
	r := tar.NewReader(gz)
	for {
		h, err := r.Next()
		if err == io.EOF {
			return entries
		} else if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(r)
		entries[h.Name] = packEntry{h.Typeflag, h.Mode, h.Linkname, string(data)}
	}
}

func TestPack(t *testing.T) {
	useTempHome(t)
	home := os.Getenv("HOME")
	manifest := packFixture(t)
	before := readFile(manifest)
	repoFixture(t)
	repoGit(t, home, "clone", "-q", "https://example.invalid/alpha.git", home+"/code/alpha")
	writeFile(t, home+"/code/alpha/draft.md", "not committed\n")
	out := t.TempDir() + "/move.tar.gz"

	got, text := botRun(t, 0, "", "pack", "--manifest", manifest, "--out", out, "--scan", "~/code")
	entries := readPackage(t, out)
	var files []string
	for name, e := range entries {
		if e.typ != tar.TypeDir {
			files = append(files, name)
		}
	}
	slices.Sort(files)
	own := "nutshell-move/bin/nutshell-" + runtime.GOOS + "-" + runtime.GOARCH
	want := []string{"nutshell-move/agent-work/agent-work/inside", "nutshell-move/agent-work/agent-work/notes.md",
		"nutshell-move/agent-work/agent-work/rebuild/tool.md", "nutshell-move/agent-work/agent-work/run.sh", own,
		"nutshell-move/bots/helper/MEMORY.md", "nutshell-move/bots/helper/memory/day.md", "nutshell-move/bots/helper/skills/s/SKILL.md",
		"nutshell-move/bots/helper/tools/run.sh", "nutshell-move/bots/plain/MEMORY.md", "nutshell-move/nutshell.json",
		"nutshell-move/sources/local/also.md", "nutshell-move/sources/local/rules.md"}
	slices.Sort(want)
	if !slices.Equal(files, want) {
		t.Errorf("entries:\n got %v\nwant %v", files, want)
	}
	if e := entries["nutshell-move/agent-work/agent-work/run.sh"]; e.mode&0111 == 0 || e.content != "#!/bin/sh\necho run\n" {
		t.Errorf("run.sh: %+v", e)
	}
	if e := entries["nutshell-move/agent-work/agent-work/inside"]; e.typ != tar.TypeSymlink || e.link != "notes.md" {
		t.Errorf("inside: %+v", e)
	}
	for name, e := range entries {
		if strings.Contains(e.content, "CREDENTIAL-MARKER") && name != own {
			t.Errorf("%s carries a credential", name)
		}
	}
	withheld := mustJSON(got["withheld"])
	paths := []string{"agent-work/agent-work/.git/config", "agent-work/agent-work/.git/modules/sub/config", "agent-work/agent-work/outside", "bots/helper/memory/.env"}
	for _, name := range credentialNames {
		paths = append(paths, "agent-work/agent-work/creds/"+name)
	}
	for _, path := range paths {
		if !strings.Contains(withheld, `"path":"`+path+`"`) {
			t.Errorf("withheld lacks %s: %s", path, withheld)
		}
	}
	packed := entries["nutshell-move/nutshell.json"].content
	if !strings.Contains(packed, `"path":"alpha"`) || readFile(manifest) != before {
		t.Errorf("packed manifest: %s", packed)
	}
	if facts := mustJSON(got["repo"]); !strings.Contains(facts, `"path":"alpha"`) || !strings.Contains(facts, `"unpushed":["uncommitted changes"]`) {
		t.Errorf("repo facts: %s", text)
	}
	if parts := mustJSON(got["parts"]); !strings.Contains(parts, `{"files":2,"name":"local","part":"source"}`) ||
		!strings.Contains(parts, `{"files":4,"name":"helper","part":"bot"}`) || !strings.Contains(parts, `"part":"build"`) {
		t.Errorf("parts: %s", parts)
	}
	if log := readFile(os.Getenv("XDG_STATE_HOME") + "/nutshell/log.jsonl"); strings.Contains(log, "MARKER") || !strings.Contains(log, `"tool":"pack"`) {
		t.Errorf("log: %s", log)
	}
}

func TestPackRefuses(t *testing.T) {
	// The Go tool and the developer's build cache, found before HOME moves.
	goTool, _ := exec.LookPath("go")
	var gocache []byte
	if goTool != "" {
		gocache, _ = exec.Command(goTool, "env", "GOCACHE").Output()
	}
	useTempHome(t)
	home := os.Getenv("HOME")
	manifest := packFixture(t)
	dir := t.TempDir()
	refused := func(why, reason string, args ...string) {
		t.Helper()
		out := dir + "/" + strings.ReplaceAll(why, " ", "-") + ".tar.gz"
		got, text := botRun(t, 1, "", append([]string{"pack", "--manifest", manifest, "--out", out}, args...)...)
		if e, _ := got["error"].(map[string]any); e == nil || e["code"] != "refused" || !strings.Contains(e["message"].(string), reason) {
			t.Errorf("%s: %s", why, text)
		}
		if _, err := os.Stat(out); err == nil {
			t.Errorf("%s: a package was written", why)
		}
	}
	writeFile(t, dir+"/not-go", "#!/bin/sh\n")
	refused("non-go build", "is not a Go program", "--build", dir+"/not-go")
	if gofmt, err := exec.LookPath("gofmt"); err == nil {
		refused("another program", "is another program", "--build", gofmt)
	}
	self, _ := os.Executable()
	refused("second build", "a second build for "+runtime.GOOS, "--build", self)

	writeFile(t, dir+"/exists.tar.gz", "")
	if got, _ := botRun(t, 1, "", "pack", "--manifest", manifest, "--out", dir+"/exists.tar.gz"); !strings.Contains(mustJSON(got), "exists.tar.gz exists") ||
		readFile(dir+"/exists.tar.gz") != "" {
		t.Error("an existing --out was not refused")
	}

	inside := home + "/src/agent-work/move.tar.gz" // the work folder, through its link
	if got, _ := botRun(t, 1, "", "pack", "--manifest", manifest, "--out", inside); !strings.Contains(mustJSON(got), "which is carried") {
		t.Errorf("a package inside a carried folder: %v", got)
	} else if _, err := os.Lstat(inside); err == nil {
		t.Error("a package was written inside a carried folder")
	}

	// Another platform's build of nutshell is carried under its name.
	if len(gocache) > 0 {
		goos, goarch := "darwin", "arm64"
		if runtime.GOOS == "darwin" {
			goos, goarch = "linux", "amd64"
		}
		build := dir + "/nutshell-other"
		cmd := exec.Command(goTool, "build", "-o", build, ".")
		cmd.Dir = repoRoot
		cmd.Env = append(os.Environ(), "GOOS="+goos, "GOARCH="+goarch, "CGO_ENABLED=0", "GOCACHE="+strings.TrimSpace(string(gocache)))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go build: %v %s", err, out)
		}
		out := dir + "/with-build.tar.gz"
		botRun(t, 0, "", "pack", "--manifest", manifest, "--out", out, "--build", build)
		if _, ok := readPackage(t, out)["nutshell-move/bin/nutshell-"+goos+"-"+goarch]; !ok {
			t.Errorf("the %s/%s build is not carried", goos, goarch)
		}
	} else {
		t.Log("no Go tool: the other-platform build is not tested")
	}

	// A credential in a local-only source refuses the whole pack.
	writeFile(t, home+"/src/local/id_rsa", "CREDENTIAL-MARKER\n")
	refused("credential in a source", "source local holds credential files, and a source travels whole: id_rsa")
	os.Remove(home + "/src/local/id_rsa")
	writeFile(t, home+"/src/local/.git/config", "[remote \"origin\"]\n\turl = https://me:token@example.invalid/l.git\n")
	refused("credential url in a source", "source local holds credential files, and a source travels whole: .git/config")
	writeFile(t, home+"/src/local/.git/config", "[url \"https://x-access-token:token@example.invalid/\"]\n\tinsteadOf = https://example.invalid/\n")
	refused("credential url in a section name", "source local holds credential files, and a source travels whole: .git/config")
	os.RemoveAll(home + "/src/local/.git")

	// A bot home outside HOME, a source this machine does not hold, and two
	// parts on one place.
	writeManifest(t, manifest, `{"tool":"orca","section":{"bots":[{"name":"far","home":"~/../far","memory":true,"skills":false,"tools":false}],"items":[],"automations":[]}}`)
	refused("bot home outside HOME", "bot far: home ~/../far is not a clean path inside HOME")
	writeManifest(t, manifest, `{"tool":"register","section":{"sources":[{"name":"elsewhere","kind":"content"}]}}`)
	refused("unknown source", "source elsewhere has no git URL and is not registered on this machine")
	writeFile(t, home+"/bots-source/x.md", "x\n")
	callJSON(t, 0, "register", "bots", "--kind", "content", "--path", home+"/bots-source")
	writeManifest(t, manifest, `{"tool":"register","section":{"sources":[{"name":"bots","kind":"content"}]}}`,
		`{"tool":"orca","section":{"bots":[{"name":"helper","home":"~/.orca/bots/helper","memory":true,"skills":false,"tools":false}],"items":[],"automations":[]}}`)
	refused("overlapping parts", "bot helper would land on bots, taken by another part")

	// A relative --out from inside a carried folder (last: it moves the
	// test into that folder).
	writeManifest(t, manifest, `{"tool":"register","section":{"sources":[{"name":"local","kind":"content"}]}}`)
	t.Chdir(home + "/src/local")
	if got, _ := botRun(t, 1, "", "pack", "--manifest", manifest, "--out", "move.tar.gz"); !strings.Contains(mustJSON(got), "which is carried") {
		t.Errorf("a relative package inside a carried folder: %v", got)
	} else if _, err := os.Lstat(home + "/src/local/move.tar.gz"); err == nil {
		t.Error("a package was written inside a source")
	}
}
