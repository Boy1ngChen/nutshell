// Layer 1 (contract) lists ordinary executables without running them, reads
// opted-in cards and isolates failed or slow tools. Run go test -run '^TestTools$'.
package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestTools(t *testing.T) {
	useTempHome(t)
	dir := t.TempDir()
	write := func(name, script string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	const card = `{"name":"x","level":1,"summary":"Inspect","kind":"check",
		"commands":[{"args":["show"],"effect":"read","idempotent":true}],
		"needs":[],"requires":["git"]}`
	printCard := func(name string) string {
		return "echo '" + strings.Replace(card, `"x"`, `"`+name+`"`, 1) + "'"
	}
	write("plain", `echo "$1" > "$HOME/marker"`)
	write("nutshell-", `touch "$HOME/marker"`)
	write("nutshell-bad", "echo '{'")
	write("nutshell-background", `(sleep 0.5; touch "$HOME/child") &`)
	write("nutshell-childfail", `(sleep 0.5; touch "$HOME/orphan") & exit 7`)
	write("nutshell-fail", printCard("fail")+"; exit 7")
	write("nutshell-huge", "printf '%1048577s' ' '; "+printCard("huge"))
	write("nutshell-late", `sleep 0.95; (sleep 0.5; touch "$HOME/late") & exit 7`)
	write("nutshell-missing", `echo '{"name":"missing","level":1}'`)
	write("nutshell-needs", strings.Replace(printCard("needs"), "[]", "[null]", 1))
	write("nutshell-requires", strings.Replace(printCard("requires"), `"git"`, "null", 1))
	write("nutshell-effect", strings.Replace(printCard("effect"), "read", "unknown", 1))
	write("nutshell-slow", "sleep 10; exit 0")
	write("nutshell-x", `test "$*" = describe && `+printCard("x"))

	link := filepath.Join(t.TempDir(), "link")
	if err := os.Mkdir(filepath.Join(dir, "child"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "child"), link); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	start := time.Now()
	if run([]string{"tools", "--dir", link + "/.."}, &out) != 0 {
		t.Fatal(out.String())
	}
	if time.Since(start) >= 5*time.Second {
		t.Error("tools waited for the hanging script")
	}
	for _, marker := range []string{"marker", "child", "orphan", "late"} {
		if _, err := os.Stat(filepath.Join(os.Getenv("HOME"), marker)); !os.IsNotExist(err) {
			t.Errorf("expected no %s, got %v", marker, err)
		}
	}
	var result struct{ Tools []map[string]any }
	if err := json.Unmarshal(out.Bytes(), &result); err != nil || len(result.Tools) != 38 {
		t.Fatalf("unexpected tools: %s (%v)", out.String(), err)
	}
	byName := make(map[string]map[string]any)
	for _, tool := range result.Tools {
		byName[tool["name"].(string)] = tool
	}
	for _, name := range []string{"plain", "nutshell-"} {
		if tool := byName[name]; tool["level"] != float64(0) || len(tool) != 2 {
			t.Errorf("unexpected level 0 entry for %s: %v", name, tool)
		}
	}
	var want map[string]any
	if err := json.Unmarshal([]byte(card), &want); err != nil || !reflect.DeepEqual(byName["x"], want) {
		t.Errorf("unexpected card: %v (%v)", byName["x"], err)
	}
	for name, want := range map[string]string{
		"bad": "invalid", "missing": "invalid", "effect": "invalid", "fail": "exit status 7",
		"background": "timeout", "slow": "timeout", "late": "timeout", "huge": "too large",
		"childfail": "exit status 7", "needs": "invalid", "requires": "invalid",
	} {
		message, _ := byName[name]["error"].(string)
		if !strings.Contains(message, want) {
			t.Errorf("%s: want %q, got %v", name, want, byName[name])
		}
	}
}
