// Layer 1 (contract) reuses cards until the path, size or modification time
// changes. Run go test -run '^TestCardCache$'.
package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Boy1ngChen/nutshell/internal/card"
)

func TestCardCache(t *testing.T) {
	useTempHome(t)
	home := os.Getenv("HOME")
	write := func(dir, summary string, stamp time.Time) {
		t.Helper()
		path := filepath.Join(dir, "nutshell-x")
		script := fmt.Sprintf(`#!/bin/sh
test "$1" = describe || exit 1
printf x >> "$HOME/calls"
echo '{"name":"x","summary":"%s","kind":"tool","level":1,"commands":[],"needs":[],"requires":[]}'
`, summary)
		if err := os.WriteFile(path, []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	check := func(dir, summary, calls string) {
		t.Helper()
		var out bytes.Buffer
		var result struct{ Tools []struct{ Summary string } }
		if run([]string{"tools", "--dir", dir}, &out) != 0 || json.Unmarshal(out.Bytes(), &result) != nil ||
			len(result.Tools) != len(card.Builtins())+1 || result.Tools[len(card.Builtins())].Summary != summary { // after the built-in cards
			t.Fatalf("want %q, got %s", summary, out.String())
		}
		if got, err := os.ReadFile(filepath.Join(home, "calls")); err != nil || string(got) != calls {
			t.Fatalf("describe calls: want %q, got %q (%v)", calls, got, err)
		}
	}

	dir, other := t.TempDir(), t.TempDir()
	stamp := time.Unix(1700000000, 0)
	write(dir, "one", stamp)
	check(dir, "one", "x")
	check(dir, "one", "x")
	write(dir, "longer", stamp)
	check(dir, "longer", "xx")
	stamp = stamp.Add(time.Second)
	write(dir, "edited", stamp)
	check(dir, "edited", "xxx")
	write(other, "second", stamp)
	check(other, "second", "xxxx")
	check(dir, "edited", "xxxx")

	link := filepath.Join(dir, "link")
	child := filepath.Join(other, "child")
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(child, link); err != nil {
		t.Fatal(err)
	}
	t.Chdir(link)
	check("..", "second", "xxxx")

	state := os.Getenv("XDG_STATE_HOME")
	t.Setenv("XDG_STATE_HOME", "")
	check(dir, "edited", "xxxxx")
	check(dir, "edited", "xxxxx")
	t.Setenv("XDG_STATE_HOME", link+"/../state")
	check(dir, "edited", "xxxxxx")
	for _, state := range []string{state, filepath.Join(home, ".local/state"), filepath.Join(other, "state")} {
		files, err := os.ReadDir(filepath.Join(state, "nutshell", "cache"))
		if err != nil || len(files) == 0 {
			t.Errorf("no cards under %s: %v", state, err)
		}
	}
}
