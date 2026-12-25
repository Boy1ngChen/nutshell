package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Boy1ngChen/nutshell/internal/key"
)

// repoRoot is the repository's root folder, absolute because tests change
// their working folder.
var repoRoot string

// TestMain lets the test binary serve as ssh's askpass program, as the
// nutshell binary does for nutshell key. Tests have no embed, so they read
// the bundled skills from the repository's skills/, under the same names.
func TestMain(m *testing.M) {
	if os.Getenv("NUTSHELL_ASKPASS") == "1" {
		os.Exit(key.Askpass(os.Args[1:], os.Stdout))
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	repoRoot = root
	bundledSkills = os.DirFS(repoRoot)
	os.Exit(m.Run())
}

func useTempHome(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, dir := range []string{"CONFIG_HOME", "DATA_HOME", "STATE_HOME", "CACHE_HOME", "RUNTIME_DIR"} {
		t.Setenv("XDG_"+dir, filepath.Join(home, dir))
	}
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); strings.HasPrefix(name, "GIT_") {
			t.Setenv(name, "")
			os.Unsetenv(name)
		}
	}
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, ".gitconfig"))
	// No test reaches a real server: git refuses https, so a fixture URL
	// such as https://github.com/o/x.git fails at once unless the test
	// maps it to a local repository; file, ssh (a fake on PATH) and http
	// (a local test server) stay allowed.
	system := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(system, []byte("[protocol]\n\tallow = never\n[protocol \"file\"]\n\tallow = always\n"+
		"[protocol \"ssh\"]\n\tallow = always\n[protocol \"http\"]\n\tallow = always\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_SYSTEM", system)
	// A test started from an Orca terminal inherits the real Orca CLI; no
	// test may reach it, so a test that wants Orca sets a fake.
	t.Setenv("ORCA_CLI_COMMAND", "")
	os.Unsetenv("ORCA_CLI_COMMAND")
	// crontab finds the crontab by user id, not by HOME; a fake that has
	// none keeps tests off the developer's real one.
	fake := t.TempDir()
	if err := os.WriteFile(fake+"/crontab", []byte("#!/bin/sh\necho \"no crontab for $USER\" >&2\nexit 1\n"), 0755); err != nil {
		t.Fatal(err)
	}
	// Nor a real host: ssh fails as it does when it cannot connect.
	if err := os.WriteFile(fake+"/ssh", []byte("#!/bin/sh\necho \"ssh: connect to host: Connection refused\" >&2\nexit 255\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fake+":"+os.Getenv("PATH"))
}

func callJSON(t *testing.T, wantExit int, args ...string) map[string]any {
	t.Helper()
	var out bytes.Buffer
	if exit := run(args, &out); exit != wantExit {
		t.Fatalf("%q exited %d, want %d: %s", args, exit, wantExit, out.String())
	}
	var got map[string]any
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("%q returned invalid JSON: %v", args, err)
	}
	return got
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0644); err != nil {
		t.Fatal(err)
	}
}

func readFile(path string) string {
	data, _ := os.ReadFile(path)
	return string(data)
}

func gitRun(t *testing.T, args ...string) {
	t.Helper()
	if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
		t.Fatalf("git %q: %v %s", args, err, out)
	}
}

func must(data []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return data
}

func mustJSON(v any) string {
	text, _ := json.Marshal(v)
	return string(text)
}
