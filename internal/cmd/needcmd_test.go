// Layer 2 (tools) installs missing programs with need, against fake apt-get,
// brew, dnf, sudo and curl on a PATH that holds nothing else: an installed
// program is unchanged and runs nothing; a missing one runs the right command
// for the detected package manager or the vendor's installer fetched over
// HTTPS, git-lfs included; sudo that needs a password gives pending with the
// command; a failing or hanging install gives failed; a program installed
// in ~/.local/bin while that folder is off PATH is pending with the folder
// and is not installed again; a second apply is unchanged.
// Run go test -run '^TestNeed$'.
package cmd

import (
	"encoding/json"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Boy1ngChen/nutshell/internal/need"
)

func TestNeed(t *testing.T) {
	useTempHome(t)
	calls := os.Getenv("HOME") + "/calls"
	timeout, root, aptDir := need.Timeout, need.Root, need.AptDir
	t.Cleanup(func() { need.Timeout, need.Root, need.AptDir = timeout, root, aptDir })
	need.Root = func() bool { return false }
	apt := t.TempDir()
	need.AptDir = apt
	keyring, list := apt+"/keyrings/githubcli-archive-keyring.gpg", apt+"/sources.list.d/github-cli.list"
	// fakes returns a PATH of only the given fakes, a few real shell tools, and
	// sudo when it is given; every fake logs its arguments to calls.
	fakes := func(programs map[string]string) string {
		t.Helper()
		dir := t.TempDir()
		for _, real := range []string{"sh", "bash", "env", "true", "sleep", "chmod", "cat", "mv", "mkdir"} {
			path, err := lookReal(real)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(path, dir+"/"+real); err != nil {
				t.Fatal(err)
			}
		}
		for name, script := range programs {
			body := "#!/bin/sh\necho \"" + name + " $*\" >> " + calls + "\n" + strings.ReplaceAll(script, "BIN", dir) + "\n"
			if err := os.WriteFile(dir+"/"+name, []byte(body), 0700); err != nil {
				t.Fatal(err)
			}
		}
		t.Setenv("PATH", dir)
		os.Remove(calls)
		return dir
	}
	logged := func() []string {
		data, _ := os.ReadFile(calls)
		return strings.Split(strings.TrimSpace(string(data)), "\n")
	}
	ensure := func(code int, programs ...string) map[string]any {
		t.Helper()
		return callJSON(t, code, append([]string{"need", "ensure"}, programs...)...)
	}
	const sudo = `[ "$1" = -n ] && shift; exec "$@"`
	// apt-get installs a program as an empty script, or as BIN/<name>.next.
	const aptGet = `[ "$1" = install ] && { echo "DEBIAN_FRONTEND=$DEBIAN_FRONTEND" >> CALLS; printf '#!/bin/sh\n' > BIN/$3; ` +
		`[ -e BIN/$3.next ] && mv BIN/$3.next BIN/$3; chmod +x BIN/$3; }; exit 0`
	aptGetLogged := strings.ReplaceAll(aptGet, "CALLS", calls)

	// An installed program is unchanged, and nothing runs, not even sudo; the
	// outcome has every list of the apply contract.
	fakes(map[string]string{"git": "", "apt-get": "", "sudo": sudo})
	if got := ensure(0, "git"); !reflect.DeepEqual(got, map[string]any{"status": "unchanged", "changes": []any{}, "pending": []any{},
		"conflicts": []any{}, "failures": []any{}, "blocked_by": []any{}}) || logged()[0] != "" {
		t.Errorf("installed git: %v, calls %q", got, logged())
	}

	// apt-get with passwordless sudo: update, then a noninteractive install; a
	// second ensure is unchanged and runs nothing.
	fakes(map[string]string{"apt-get": aptGetLogged, "sudo": sudo})
	got := ensure(0, "git", "git")
	want := []string{"sudo -n true", "sudo -n apt-get update", "apt-get update",
		"sudo -n env DEBIAN_FRONTEND=noninteractive apt-get install -y git", "apt-get install -y git", "DEBIAN_FRONTEND=noninteractive"}
	if got["status"] != "changed" || !reflect.DeepEqual(logged(), want) {
		t.Errorf("apt-get git: %v, calls %q", got, logged())
	}
	wantChange := []any{map[string]any{"program": "git", "action": "install",
		"command": "sudo apt-get update && sudo env DEBIAN_FRONTEND=noninteractive apt-get install -y git"}}
	if !reflect.DeepEqual(got["changes"], wantChange) {
		t.Errorf("changes: %v", got["changes"])
	}
	os.Remove(calls)
	if got := ensure(0, "git"); got["status"] != "unchanged" || logged()[0] != "" {
		t.Errorf("second ensure: %v, calls %q", got, logged())
	}

	// As root, nothing goes through sudo.
	need.Root = func() bool { return true }
	fakes(map[string]string{"apt-get": aptGetLogged})
	if got := ensure(0, "git"); got["status"] != "changed" || !reflect.DeepEqual(logged(), []string{"apt-get update",
		"apt-get install -y git", "DEBIAN_FRONTEND=noninteractive"}) || got["changes"].([]any)[0].(map[string]any)["command"] !=
		"apt-get update && env DEBIAN_FRONTEND=noninteractive apt-get install -y git" {
		t.Errorf("root git: %v, calls %q", got, logged())
	}
	need.Root = func() bool { return false }

	// brew needs no sudo; dnf installs with sudo -n.
	fakes(map[string]string{"brew": `printf '#!/bin/sh\n' > BIN/$2; chmod +x BIN/$2`, "sudo": sudo})
	if got := ensure(0, "gh"); got["status"] != "changed" || !reflect.DeepEqual(logged(), []string{"brew install gh"}) {
		t.Errorf("brew gh: %v, calls %q", got, logged())
	}
	fakes(map[string]string{"dnf": `printf '#!/bin/sh\n' > BIN/$3; chmod +x BIN/$3`, "sudo": sudo})
	if got := ensure(0, "git"); got["status"] != "changed" ||
		!reflect.DeepEqual(logged(), []string{"sudo -n true", "sudo -n dnf install -y git", "dnf install -y git"}) {
		t.Errorf("dnf git: %v, calls %q", got, logged())
	}

	// git-lfs, which the git lfs settings require, comes from each package
	// manager.
	for _, c := range []struct{ manager, script, command string }{
		{"apt-get", aptGetLogged, "sudo apt-get update && sudo env DEBIAN_FRONTEND=noninteractive apt-get install -y git-lfs"},
		{"brew", `printf '#!/bin/sh\n' > BIN/$2; chmod +x BIN/$2`, "brew install git-lfs"},
		{"dnf", `printf '#!/bin/sh\n' > BIN/$3; chmod +x BIN/$3`, "sudo dnf install -y git-lfs"},
	} {
		fakes(map[string]string{c.manager: c.script, "sudo": sudo})
		got := ensure(0, "git-lfs")
		if changes, _ := got["changes"].([]any); got["status"] != "changed" || len(changes) != 1 || changes[0].(map[string]any)["command"] != c.command {
			t.Errorf("%s git-lfs: %v", c.manager, got)
		}
	}

	// sudo that needs a password, or no sudo at all, gives pending with the
	// command to run, and nothing is installed.
	for _, c := range []struct {
		programs      map[string]string
		need, command string
	}{
		{map[string]string{"apt-get": aptGetLogged, "sudo": `[ "$1" = -n ] && { echo 'sudo: a password is required' >&2; exit 1; }; exec "$@"`},
			"installing git needs sudo with a password",
			`cd "$(mktemp -d)" && sudo apt-get update && sudo env DEBIAN_FRONTEND=noninteractive apt-get install -y git`},
		{map[string]string{"apt-get": aptGetLogged}, "installing git needs root, and sudo is not installed; run the command as root",
			`cd "$(mktemp -d)" && apt-get update && env DEBIAN_FRONTEND=noninteractive apt-get install -y git`},
	} {
		bin := fakes(c.programs)
		got := ensure(0, "git")
		wantPending := []any{map[string]any{"id": "need:install:git", "need": c.need, "command": c.command, "check": "need finds it on PATH"}}
		if got["status"] != "pending" || !reflect.DeepEqual(got["pending"], wantPending) || strings.Contains(strings.Join(logged(), "\n"), "apt-get") {
			t.Errorf("no usable sudo: %v, calls %q", got, logged())
		}
		if _, err := os.Stat(bin + "/git"); err == nil {
			t.Error("git was installed")
		}
	}

	// A program nutshell has no method for is pending without a command.
	fakes(map[string]string{"brew": ""})
	if got := ensure(0, "rsync", "rsync"); got["status"] != "pending" || len(got["pending"].([]any)) != 1 ||
		got["pending"].([]any)[0].(map[string]any)["command"] != nil {
		t.Errorf("unknown program: %v", got)
	}

	// A failing install, an install that leaves nothing on PATH, and a hanging
	// one are failed.
	// The installer's output may hold a proxy password, so none of it is shown.
	fakes(map[string]string{"brew": "echo 'Error: http://user:MARKER@proxy.example failed' >&2; echo MARKER; exit 1"})
	if got := callString(t, "need", "ensure", "git"); !strings.Contains(got, `"status":"failed"`) ||
		!strings.Contains(got, "exit status 1") || strings.Contains(got, "MARKER") {
		t.Errorf("failing brew: %s", got)
	}
	fakes(map[string]string{"brew": "exit 0"})
	if got := ensure(1, "git"); got["status"] != "failed" ||
		got["failures"].([]any)[0].(map[string]any)["message"] != "the install finished, but git is not on PATH" {
		t.Errorf("nothing on PATH: %v", got)
	}
	need.Timeout = 300 * time.Millisecond
	fakes(map[string]string{"brew": "exec sleep 30"})
	start := time.Now()
	if got := ensure(1, "git"); got["status"] != "failed" || time.Since(start) > 5*time.Second ||
		got["failures"].([]any)[0].(map[string]any)["message"] != "the install command ran past 300ms and was stopped" {
		t.Errorf("hanging brew: %v after %v", got, time.Since(start))
	}
	need.Timeout = timeout

	// Bad program names are refused without being repeated.
	for _, args := range [][]string{{"need", "ensure"}, {"need", "ensure", "../git"}, {"need", "ensure", "-x"}, {"need"},
		{"need", "ensure", "git", "https://user:MARKER@example.com/x"}} {
		if got := callJSON(t, 1, args...); got["error"].(map[string]any)["code"] != "invalid_arguments" ||
			strings.Contains(got["error"].(map[string]any)["message"].(string), "MARKER") {
			t.Errorf("%q: %v", args, got)
		}
	}

	// The agents come from their vendors' installers, fetched only over HTTPS
	// from the table's URL and run with the vendor's shell, without sudo.
	for program, wantURL := range map[string]string{"claude": "https://claude.ai/install.sh bash",
		"codex": "https://chatgpt.com/codex/install.sh sh", "agy": "https://antigravity.google/cli/install.sh bash"} {
		url, shell, _ := strings.Cut(wantURL, " ")
		bin := fakes(map[string]string{"sudo": sudo, "apt-get": "",
			"curl": `printf 'echo "installer $0" >> ` + calls + `; printf "#!/bin/sh\\n" > BIN/` + program + `; chmod +x BIN/` + program + `\n' > "$8"`})
		got := ensure(0, program)
		want := []string{"curl -q -fsSL --proto =https --proto-redir =https -o install.sh " + url, "installer install.sh"}
		if got["status"] != "changed" || !reflect.DeepEqual(logged(), want) {
			t.Errorf("%s: %v, calls %q", program, got, logged())
		}
		if !strings.HasSuffix(got["changes"].([]any)[0].(map[string]any)["command"].(string), "&& "+shell+" install.sh") {
			t.Errorf("%s shell: %v", program, got["changes"])
		}
		if _, err := os.Stat(bin + "/" + program); err != nil {
			t.Error(err)
		}
	}

	// An installer that puts the program in ~/.local/bin, as the vendors' do,
	// while that folder is not on PATH: pending with the folder and how to
	// add it, not a failure; the next run finds it there and installs
	// nothing again, a dry run too.
	localBin := os.Getenv("HOME") + "/.local/bin"
	fakes(map[string]string{"sudo": sudo, "apt-get": "",
		"curl": `printf 'mkdir -p ` + localBin + `; printf "#!/bin/sh\\n" > ` + localBin + `/codex; chmod +x ` + localBin + `/codex\n' > "$8"`})
	offPath := []any{map[string]any{"id": "need:path:codex", "need": "codex is installed in " + localBin +
		", which is not on PATH; add that folder to PATH (the installer may have added it to a shell profile, which a new terminal reads), then run this again",
		"command": `export PATH="` + localBin + `:$PATH"`, "check": "need finds it on PATH"}}
	if got := ensure(0, "codex"); got["status"] != "pending" || !reflect.DeepEqual(got["pending"], offPath) || len(got["failures"].([]any)) != 0 ||
		len(got["changes"].([]any)) != 1 || got["changes"].([]any)[0].(map[string]any)["action"] != "install" {
		t.Errorf("codex in ~/.local/bin: %v", got)
	}
	os.Remove(calls)
	if got := ensure(0, "codex"); got["status"] != "pending" || !reflect.DeepEqual(got["pending"], offPath) || logged()[0] != "" {
		t.Errorf("codex in ~/.local/bin again: %v, calls %q", got, logged())
	}
	stdin = strings.NewReader(`{"programs":["codex"]}`)
	if got := callJSON(t, 0, "need", "apply", "--dry-run"); got["status"] != "pending" || !reflect.DeepEqual(got["pending"], offPath) {
		t.Errorf("dry run of codex in ~/.local/bin: %v", got)
	}
	stdin = os.Stdin
	os.RemoveAll(localBin)

	// A program with a package manager method is installed by it, even with
	// a copy in ~/.local/bin off PATH.
	writeFile(t, localBin+"/git", "#!/bin/sh\n")
	os.Chmod(localBin+"/git", 0755)
	fakes(map[string]string{"apt-get": aptGetLogged, "sudo": sudo})
	if got := ensure(0, "git"); got["status"] != "changed" || len(got["pending"].([]any)) != 0 {
		t.Errorf("git with a copy in ~/.local/bin: %v", got)
	}
	os.RemoveAll(localBin)

	// curl is installed before the installers that are fetched with it, in
	// whatever order the programs are listed.
	bin := fakes(map[string]string{"apt-get": aptGetLogged, "sudo": sudo})
	if err := os.WriteFile(bin+"/curl.next", []byte("#!/bin/sh\necho \"curl $*\" >> "+calls+"\nprintf '#!/bin/sh\\nprintf \"#!/bin/sh\\\\n\" > "+
		bin+"/claude; chmod +x "+bin+"/claude\\n' > \"$8\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if got := ensure(0, "claude", "curl"); got["status"] != "changed" || len(got["changes"].([]any)) != 2 {
		t.Errorf("claude before curl: %v, calls %q", got, logged())
	}

	// When curl itself is pending, an installer that needs it is pending too,
	// and never runs.
	fakes(map[string]string{"apt-get": aptGetLogged, "sudo": `[ "$1" = -n ] && exit 1; exec "$@"`})
	got = ensure(0, "claude", "curl")
	if pending := got["pending"].([]any); got["status"] != "pending" || len(pending) != 2 ||
		pending[1].(map[string]any)["need"] != "installing claude needs curl, which is not installed" ||
		slices.ContainsFunc(logged(), func(call string) bool { return strings.HasPrefix(call, "apt-get") }) {
		t.Errorf("claude while curl is pending: %v, calls %q", got, logged())
	}

	// gh with apt-get follows GitHub's steps: keyring over HTTPS, source list
	// for this architecture, then the package.
	ghFakes := map[string]string{"apt-get": aptGetLogged, "sudo": sudo, "dpkg": "echo amd64", "curl": `printf key > "$8"`}
	fakes(ghFakes)
	if got := ensure(0, "gh"); got["status"] != "changed" {
		t.Errorf("apt-get gh: %v", got)
	}
	// dpkg and the list's writer run side by side in a pipe, so those calls are
	// compared as a set. The files hold the keyring and GitHub's source line.
	want = []string{
		"sudo -n true",
		"curl -q -fsSL --proto =https --proto-redir =https -o githubcli-archive-keyring.gpg https://cli.github.com/packages/githubcli-archive-keyring.gpg",
		"sudo -n mkdir -p -m 755 " + apt + "/keyrings", `sudo -n sh -c umask 022 && set -C && cat > "$1" sh ` + keyring,
		"sudo -n mkdir -p -m 755 " + apt + "/sources.list.d",
		`sudo -n sh -c umask 022 && set -C && cat > "$1" sh ` + list, "dpkg --print-architecture",
		"sudo -n apt-get update", "apt-get update",
		"sudo -n env DEBIAN_FRONTEND=noninteractive apt-get install -y gh", "apt-get install -y gh", "DEBIAN_FRONTEND=noninteractive",
	}
	if got := logged(); len(got) != len(want) || !reflect.DeepEqual(got[:5], want[:5]) || !reflect.DeepEqual(got[7:], want[7:]) ||
		!reflect.DeepEqual(slices.Sorted(slices.Values(got[5:7])), slices.Sorted(slices.Values(want[5:7]))) {
		t.Errorf("gh calls: %q", got)
	}
	if info, err := os.Stat(keyring); err != nil || info.Mode().Perm() != 0644 {
		t.Errorf("keyring mode: %v %v", info, err)
	}
	if data, _ := os.ReadFile(keyring); string(data) != "key" {
		t.Errorf("keyring: %q", data)
	}
	if data, _ := os.ReadFile(list); string(data) != "deb [arch=amd64 signed-by="+keyring+"] https://cli.github.com/packages stable main\n" {
		t.Errorf("source list: %q", data)
	}
	os.RemoveAll(apt + "/keyrings")
	os.RemoveAll(apt + "/sources.list.d")
	// A keyring that appears after need looked is not overwritten either.
	raced := maps.Clone(ghFakes)
	raced["curl"] = `printf key > "$8"; mkdir -p ` + apt + `/keyrings; printf theirs > ` + keyring
	fakes(raced)
	if got := ensure(1, "gh"); got["status"] != "failed" {
		t.Errorf("keyring raced in: %v", got)
	}
	if data, _ := os.ReadFile(keyring); string(data) != "theirs" {
		t.Errorf("raced keyring overwritten: %q", data)
	}
	if _, err := os.Stat(list); err == nil {
		t.Error("source list added next to a raced keyring")
	}
	os.RemoveAll(apt + "/keyrings")
	// With both files in place only the package is installed; with one of
	// them, or one that cannot be inspected, it is a conflict and nothing runs.
	if err := os.MkdirAll(apt+"/keyrings", 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyring, []byte("theirs"), 0644); err != nil {
		t.Fatal(err)
	}
	fakes(ghFakes)
	got = ensure(3, "gh")
	if conflicts := got["conflicts"].([]any); got["status"] != "conflict" || len(conflicts) != 1 ||
		conflicts[0].(map[string]any)["path"] != keyring || logged()[0] != "" {
		t.Errorf("keyring without list: %v, calls %q", got, logged())
	}
	if os.Geteuid() != 0 {
		os.Chmod(apt+"/keyrings", 0)
		fakes(ghFakes)
		if got := ensure(3, "gh"); got["status"] != "conflict" || logged()[0] != "" {
			t.Errorf("keyring folder unreadable: %v, calls %q", got, logged())
		}
		os.Chmod(apt+"/keyrings", 0755)
	}
	if err := os.MkdirAll(apt+"/sources.list.d", 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(list, []byte("theirs"), 0644); err != nil {
		t.Fatal(err)
	}
	fakes(ghFakes)
	if got := ensure(0, "gh"); got["status"] != "changed" || !reflect.DeepEqual(logged(), []string{"sudo -n true", "sudo -n apt-get update",
		"apt-get update", "sudo -n env DEBIAN_FRONTEND=noninteractive apt-get install -y gh", "apt-get install -y gh",
		"DEBIAN_FRONTEND=noninteractive"}) {
		t.Errorf("gh over existing apt files: %v, calls %q", got, logged())
	}
	for _, file := range []string{keyring, list} {
		if data, _ := os.ReadFile(file); string(data) != "theirs" {
			t.Errorf("%s changed: %q", file, data)
		}
	}
	os.RemoveAll(apt + "/keyrings")
	os.RemoveAll(apt + "/sources.list.d")

	// Without sudo and without curl, gh's pending entry names both.
	fakes(map[string]string{"apt-get": aptGetLogged})
	if got := ensure(0, "gh"); got["status"] != "pending" || got["pending"].([]any)[0].(map[string]any)["need"] !=
		"installing gh needs root, and sudo is not installed; it also needs curl, which is not installed; run the command as root" {
		t.Errorf("gh without sudo and curl: %v", got)
	}

	// apply installs the section's programs; a dry run runs nothing; a second
	// apply is unchanged. Only real applies and ensure are logged.
	fakes(map[string]string{"brew": `printf '#!/bin/sh\n' > BIN/$2; chmod +x BIN/$2`})
	apply := func(code int, section string, args ...string) map[string]any {
		t.Helper()
		stdin = strings.NewReader(section)
		defer func() { stdin = os.Stdin }()
		return callJSON(t, code, append([]string{"need", "apply"}, args...)...)
	}
	if got := apply(0, `{"programs":["git","gh"]}`, "--dry-run"); got["status"] != "changed" || len(got["changes"].([]any)) != 2 || logged()[0] != "" {
		t.Errorf("dry run: %v, calls %q", got, logged())
	}
	if got := apply(0, `{"programs":["git","gh"]}`); got["status"] != "changed" || len(logged()) != 2 {
		t.Errorf("apply: %v, calls %q", got, logged())
	}
	if got := apply(0, `{"programs":["git","gh"]}`); got["status"] != "unchanged" || len(logged()) != 2 {
		t.Errorf("second apply: %v, calls %q", got, logged())
	}
	if got := apply(0, `{"programs":["go"]}`, "--dry-run=true"); got["status"] != "changed" || len(logged()) != 2 {
		t.Errorf("dry run spelled --dry-run=true: %v, calls %q", got, logged())
	}
	data, err := os.ReadFile(os.Getenv("XDG_STATE_HOME") + "/nutshell/log.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	var commands []string
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var e struct {
			Tool, Command string
			Args          []string
		}
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatal(err)
		}
		commands = append(commands, strings.Join(append([]string{e.Tool, e.Command}, e.Args...), " "))
	}
	if n := len(commands); n < 3 || commands[0] != "need ensure …" || commands[1] != "need ensure … …" ||
		commands[n-2] != "need apply" || commands[n-1] != "need apply" || slices.Contains(commands, "need apply --dry-run") {
		t.Errorf("need log lines: %q", commands)
	}
	for _, tc := range []struct {
		args  []string
		write bool
	}{
		{[]string{"need", "apply"}, true},
		{[]string{"need", "apply", "--dry-run"}, false},
		{[]string{"need", "apply", "-dry-run"}, false},
		{[]string{"need", "apply", "--dry-run=true"}, false},
		{[]string{"need", "apply", "--dry-run", "--dry-run=false"}, true},
	} {
		if _, _, _, write := builtinWrite(tc.args); write != tc.write {
			t.Errorf("%q logged %v, want %v", tc.args, write, tc.write)
		}
	}

	// A dry run counts on the curl it would install.
	fakes(map[string]string{"apt-get": aptGetLogged, "sudo": sudo})
	if got := apply(0, `{"programs":["claude","curl"]}`, "--dry-run"); got["status"] != "changed" || len(got["changes"].([]any)) != 2 {
		t.Errorf("dry run of claude and curl: %v", got)
	}

	// The same holds in a dry run.
	fakes(map[string]string{"apt-get": aptGetLogged, "sudo": `[ "$1" = -n ] && exit 1; exec "$@"`})
	if got := apply(0, `{"programs":["claude","curl"]}`, "--dry-run"); got["status"] != "pending" || len(got["pending"].([]any)) != 2 {
		t.Errorf("dry run of claude while curl is pending: %v", got)
	}

	// export lists the table's programs found here; bad input is refused.
	fakes(map[string]string{"git": "", "claude": "", "jq": ""})
	if got := callJSON(t, 0, "need", "export"); !reflect.DeepEqual(got["programs"], []any{"claude", "git"}) {
		t.Errorf("export: %v", got)
	}
	if got := callJSON(t, 1, "need", "apply", "--force"); got["error"].(map[string]any)["code"] != "invalid_arguments" {
		t.Errorf("apply --force: %v", got)
	}
	for _, section := range []string{`{}`, `{"programs":["git"],"x":1}`, `{"programs":["git"]}{}`, `{"programs":["a b"]}`} {
		if got := apply(1, section); got["error"].(map[string]any)["code"] != "invalid_arguments" {
			t.Errorf("section %s: %v", section, got)
		}
	}
}

func lookReal(name string) (string, error) {
	for _, dir := range []string{"/bin", "/usr/bin"} {
		if info, err := os.Stat(dir + "/" + name); err == nil && !info.IsDir() {
			return dir + "/" + name, nil
		}
	}
	return "", os.ErrNotExist
}
