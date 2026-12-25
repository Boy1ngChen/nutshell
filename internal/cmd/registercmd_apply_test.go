// Layer 1 (contract) moves the register between machines: export writes
// names, kinds and git URLs but no paths, and leaves tools sources out (the
// user's own tools are rebuilt from notes, not carried); apply reads that
// output on an empty home, with the old machine's folders unreadable,
// clones git sources into the root, needs the move package for local ones,
// reports a login as pending and anything in the way as a conflict, never
// registers a half-made clone, and changes nothing the second time. A dry
// run reports the same and writes nothing: no clone, no register entry, no
// recorded root, no log line.
// TestRegisterLocal: a source already registered at a folder outside the
// root, with the same kind and git URL (or none on both sides), is unchanged
// whatever the root; a different kind or git URL, a git URL on one side only
// or a missing folder is still a conflict. A --root other than the recorded
// one is a change that names the root, reported the same by a dry run.
// Run go test -run '^TestRegister(Apply|DryRun|Local)$'.
package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
)

func TestRegisterApply(t *testing.T) {
	useTempHome(t)
	fixtures := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %q: %v %s", args, err, out)
		}
	}
	commit := []string{"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "init"}
	// tools.git clones cleanly; filtered.git needs a smudge filter that fails.
	bare, filtered := fixtures+"/tools.git", fixtures+"/filtered.git"
	git("init", "-q", fixtures+"/work")
	git(append([]string{"-C", fixtures + "/work"}, append(commit, "--allow-empty")...)...)
	git("clone", "-q", "--bare", fixtures+"/work", bare)
	git("init", "-q", fixtures+"/smudge")
	if err := os.WriteFile(fixtures+"/smudge/.gitattributes", []byte("* filter=boom\n"), 0600); err != nil {
		t.Fatal(err)
	}
	git("-C", fixtures+"/smudge", "add", ".gitattributes")
	git(append([]string{"-C", fixtures + "/smudge"}, commit...)...)
	git("clone", "-q", "--bare", fixtures+"/smudge", filtered)
	// A server that asks for a login, or refuses one under /forbidden.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/forbidden") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("WWW-Authenticate", `Basic realm="git"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	apply := func(wantExit int, section string, args ...string) map[string]any {
		t.Helper()
		stdin = strings.NewReader(section)
		t.Cleanup(func() { stdin = os.Stdin })
		return callJSON(t, wantExit, append([]string{"register", "apply"}, args...)...)
	}
	registered := func() string {
		data, _ := os.ReadFile(os.Getenv("XDG_STATE_HOME") + "/nutshell/register.json")
		return string(data)
	}

	export := func() string {
		t.Helper()
		var out bytes.Buffer
		if run([]string{"register", "export"}, &out) != 0 {
			t.Fatal(out.String())
		}
		return out.String()
	}

	// The old machine: export names, kinds and git URLs, never paths, no
	// git URL that is a path on this machine, and no tools source. Its
	// folders become unreadable before the new machine applies the export.
	oldMachine := t.TempDir()
	for _, dir := range []string{"/local", "/tools"} {
		if err := os.Mkdir(oldMachine+dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	callJSON(t, 0, "register", "private", "--kind", "content", "--git", server.URL+"/private.git", "--path", oldMachine)
	callJSON(t, 0, "register", "local", "--kind", "content", "--git", bare, "--path", oldMachine+"/local")
	callJSON(t, 0, "register", "tools", "--kind", "tools", "--git", bare, "--path", oldMachine+"/tools")
	exported := export()
	var got, want any
	json.Unmarshal([]byte(exported), &got)
	json.Unmarshal([]byte(`{"sources":[{"name":"local","kind":"content"},
		{"name":"private","kind":"content","git":"`+server.URL+`/private.git"}]}`), &want)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("export: want %v, got %v", want, got)
	}

	// The new machine starts with an empty home and reads export's output as is:
	// the login is pending, the local source needs the move package.
	if err := os.Chmod(oldMachine, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(oldMachine, 0700) })
	useTempHome(t)
	root := t.TempDir() + "/src"
	out := apply(1, exported, "--root", root)
	if out["status"] != "failed" || fmt.Sprint(out["blocked_by"]) != "[]" ||
		!strings.Contains(fmt.Sprint(out["pending"]), "register:login:private") ||
		!strings.Contains(fmt.Sprint(out["pending"]), "log in to 127.0.0.1") ||
		!strings.Contains(fmt.Sprint(out["failures"]), "move package") {
		t.Errorf("round trip: %v", out)
	}
	if _, err := os.Stat(root + "/private"); !os.IsNotExist(err) {
		t.Errorf("cloned without access: %v", err)
	}

	// A git source is cloned and registered; the recorded root is used next
	// time, with or without a trailing slash, and nothing changes.
	section := `{"sources":[{"name":"tools","kind":"tools","git":"` + bare + `"}]}`
	if out := apply(0, section); out["status"] != "changed" || len(out["changes"].([]any)) != 1 {
		t.Errorf("clone: %v", out)
	}
	if _, err := os.Stat(root + "/tools/.git"); err != nil || !strings.Contains(registered(), `"path": "`+root+`/tools"`) {
		t.Errorf("no clone: %v, register.json: %s", err, registered())
	}
	if out := apply(0, section); out["status"] != "unchanged" {
		t.Errorf("second apply: %v", out)
	}
	if out := apply(0, section, "--root", root+"/"); out["status"] != "unchanged" {
		t.Errorf("trailing slash: %v", out)
	}

	// The move package puts a local source at R/<name>.
	if err := os.Mkdir(root+"/notes", 0700); err != nil {
		t.Fatal(err)
	}
	if out := apply(0, `{"sources":[{"name":"notes","kind":"content"}]}`); out["status"] != "changed" ||
		!strings.Contains(registered(), root+"/notes") {
		t.Errorf("local source after unpack: %v", out)
	}
	// Exporting and applying on the same machine changes nothing, even though
	// export leaves out the tools source.
	if out := apply(0, export()); out["status"] != "unchanged" {
		t.Errorf("same-root round trip: %v", out)
	}

	// The same name at another path, or a file at R/<name>, is the agent's call.
	callJSON(t, 0, "register", "other", "--kind", "content", "--path", fixtures)
	if err := os.WriteFile(root+"/file", []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	before := registered()
	out = apply(3, `{"sources":[{"name":"other","kind":"content","git":"`+bare+`"},{"name":"file","kind":"tools","git":"`+bare+`"}]}`)
	if conflicts, _ := out["conflicts"].([]any); out["status"] != "conflict" || len(conflicts) != 2 || registered() != before {
		t.Errorf("conflict: %v, register.json: %s", out, registered())
	}

	// A checkout that fails leaves nothing behind for the next apply to register.
	gitconfig := "[filter \"boom\"]\n\tsmudge = false\n\trequired = true\n"
	if err := os.WriteFile(os.Getenv("GIT_CONFIG_GLOBAL"), []byte(gitconfig), 0600); err != nil {
		t.Fatal(err)
	}
	broken := `{"sources":[{"name":"broken","kind":"content","git":"` + filtered + `"}]}`
	for range 2 {
		if out := apply(1, broken); out["status"] != "failed" || strings.Contains(registered(), "broken") {
			t.Errorf("failed checkout: %v", out)
		}
	}
	if entries, _ := os.ReadDir(root); len(entries) != 3 {
		t.Errorf("leftovers in %s: %v", root, entries)
	}

	out = apply(0, `{"sources":[{"name":"denied","kind":"content","git":"`+server.URL+`/forbidden/r.git"}]}`)
	if !strings.Contains(fmt.Sprint(out["pending"]), "register:login:denied") {
		t.Errorf("403: %v", out)
	}
	out = apply(1, `{"sources":[{"name":"leak","kind":"content","git":"https://u:SECRET@example.com/r.git"}]}`)
	if !strings.Contains(fmt.Sprint(out["failures"]), "credentials") || strings.Contains(fmt.Sprint(out), "SECRET") ||
		strings.Contains(registered(), "SECRET") {
		t.Errorf("credentials: %v", out)
	}

	if strings.Contains(registered(), oldMachine) {
		t.Errorf("a path of the old machine was registered: %s", registered())
	}
	for _, bad := range []string{"{", `{}`, `{"section":{"sources":[]}}`, `{"sources":[]} {"sources":[{"name":"x","kind":"content"}]}`} {
		if out := apply(1, bad); out["error"].(map[string]any)["code"] != "invalid_arguments" {
			t.Errorf("%s: %v", bad, out)
		}
	}
	if err := os.WriteFile(os.Getenv("XDG_STATE_HOME")+"/nutshell/root.json", []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	if out := apply(1, section); out["error"].(map[string]any)["code"] != "state_error" {
		t.Errorf("saved root without a path: %v", out)
	}
	// A register edited by hand to hold a token stops the export.
	edited := `{"sources":[{"name":"old","kind":"content","git":"git@example.com:o/r.git?token=SECRET","path":"/x"}]}`
	if err := os.WriteFile(os.Getenv("XDG_STATE_HOME")+"/nutshell/register.json", []byte(edited), 0600); err != nil {
		t.Fatal(err)
	}
	if out := callJSON(t, 1, "register", "export"); out["error"].(map[string]any)["code"] != "state_error" ||
		strings.Contains(fmt.Sprint(out), "SECRET") {
		t.Errorf("credentials in an edited register: %v", out)
	}
}

func TestRegisterDryRun(t *testing.T) {
	useTempHome(t)
	fixtures := t.TempDir()
	for _, args := range [][]string{{"init", "-q", fixtures + "/work"},
		{"-C", fixtures + "/work", "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "init"},
		{"clone", "-q", "--bare", fixtures + "/work", fixtures + "/tools.git"}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %q: %v %s", args, err, out)
		}
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WWW-Authenticate", `Basic realm="git"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	root := t.TempDir() + "/src"
	if err := os.MkdirAll(root+"/notes", 0700); err != nil {
		t.Fatal(err)
	}
	state := os.Getenv("XDG_STATE_HOME") + "/nutshell"
	section := `{"sources":[{"name":"tools","kind":"tools","git":"` + fixtures + `/tools.git"},{"name":"notes","kind":"content"},
		{"name":"private","kind":"content","git":"` + server.URL + `/private.git"}]}`
	stdin = strings.NewReader(section)
	t.Cleanup(func() { stdin = os.Stdin })
	out := callJSON(t, 0, "register", "apply", "--dry-run", "--root", root)
	want := `[map[action:root path:` + root + `] map[action:clone path:` + root + `/tools source:tools] map[action:register path:` + root + `/notes source:notes]]`
	if out["status"] != "pending" || fmt.Sprint(out["changes"]) != want ||
		!strings.Contains(fmt.Sprint(out["pending"]), "register:login:private") {
		t.Errorf("dry run: %v", out)
	}
	if _, err := os.Stat(root + "/tools"); !os.IsNotExist(err) {
		t.Errorf("a dry run cloned: %v", err)
	}
	if entries, err := os.ReadDir(state); len(entries) != 0 {
		t.Errorf("a dry run wrote state: %v %v", entries, err)
	}
	// The default root is used when none is recorded, and a conflict is
	// reported the same as by a real apply (a local source registered with
	// another kind; with the same kind it would count as there).
	callJSON(t, 0, "register", "notes", "--kind", "tools", "--path", fixtures)
	stdin = strings.NewReader(`{"sources":[{"name":"notes","kind":"content"}]}`)
	out = callJSON(t, 3, "register", "apply", "--dry-run")
	if fmt.Sprint(out["conflicts"]) != `[map[path:`+os.Getenv("HOME")+`/src/notes reason:the name is registered with other values, at `+fixtures+` source:notes]]` {
		t.Errorf("dry-run conflict: %v", out)
	}
	if _, err := os.Stat(state + "/log.jsonl"); err == nil {
		log, _ := os.ReadFile(state + "/log.jsonl")
		if strings.Contains(string(log), `"apply"`) {
			t.Errorf("a dry run was logged: %s", log)
		}
	}
}

func TestRegisterLocal(t *testing.T) {
	useTempHome(t)
	setup := t.TempDir() + "/setup"
	os.MkdirAll(setup, 0755)
	callJSON(t, 0, "register", "setup", "--kind", "content", "--path", setup)
	apply := func(code int, section string, args ...string) map[string]any {
		t.Helper()
		stdin = strings.NewReader(section)
		defer func() { stdin = os.Stdin }()
		return callJSON(t, code, append([]string{"register", "apply"}, args...)...)
	}
	local := `{"sources":[{"name":"setup","kind":"content"}]}`
	for _, args := range [][]string{{}, {"--dry-run"}} {
		if got := apply(0, local, args...); got["status"] != "unchanged" {
			t.Errorf("%q: %v", args, got)
		}
	}
	root := t.TempDir()
	wantRoot := []any{map[string]any{"action": "root", "path": root}}
	for _, args := range [][]string{{"--root", root, "--dry-run"}, {"--root", root}} {
		if got := apply(0, local, args...); got["status"] != "changed" || !reflect.DeepEqual(got["changes"], wantRoot) {
			t.Errorf("%q: %v", args, got)
		}
	}
	if got := apply(0, local, "--root", root); got["status"] != "unchanged" {
		t.Errorf("the recorded root again: %v", got)
	}
	for _, section := range []string{`{"sources":[{"name":"setup","kind":"tools"}]}`,
		`{"sources":[{"name":"setup","kind":"content","git":"https://example.invalid/setup.git"}]}`} {
		if got := apply(3, section); got["status"] != "conflict" {
			t.Errorf("%s: %v", section, got)
		}
	}
	remote := t.TempDir()
	callJSON(t, 0, "register", "remote", "--kind", "content", "--git", "https://example.invalid/remote.git", "--path", remote)
	if got := apply(3, `{"sources":[{"name":"remote","kind":"content"}]}`); got["status"] != "conflict" {
		t.Errorf("registered with a git URL: %v", got)
	}
	// A checkout left in HOME by hand, registered there by adopt.
	same := `{"sources":[{"name":"remote","kind":"content","git":"https://example.invalid/remote.git"}]}`
	for _, args := range [][]string{{}, {"--dry-run"}} {
		if got := apply(0, same, args...); got["status"] != "unchanged" {
			t.Errorf("same git URL, %q: %v", args, got)
		}
	}
	if got := apply(3, `{"sources":[{"name":"remote","kind":"content","git":"https://example.invalid/other.git"}]}`); got["status"] != "conflict" {
		t.Errorf("another git URL: %v", got)
	}
	os.Remove(remote)
	if got := apply(3, same); got["status"] != "conflict" {
		t.Errorf("registered checkout gone: %v", got)
	}
	os.Remove(setup)
	if got := apply(3, local); got["status"] != "conflict" {
		t.Errorf("registered folder gone: %v", got)
	}
}
