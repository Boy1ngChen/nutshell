// Layer 1 (contract) keeps the register of named sources: register and
// unregister are safe to repeat, git URLs with credentials are refused before
// anything is written, and tools scans only the registered tools sources,
// reporting one it cannot read without failing.
// Run go test -run '^TestRegister'.
package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// linkedDir returns parent and link, where link points at parent/child, so
// link/.. is parent for the kernel but the folder holding link for a lexical
// cleaner such as filepath.Clean.
func linkedDir(t *testing.T) (parent, link string) {
	t.Helper()
	parent, link = t.TempDir(), filepath.Join(t.TempDir(), "link")
	if err := os.Mkdir(filepath.Join(parent, "child"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(parent, "child"), link); err != nil {
		t.Fatal(err)
	}
	return parent, link
}

func TestRegister(t *testing.T) {
	useTempHome(t)
	status := func(args ...string) any { return callJSON(t, 0, args...)["status"] }
	errorCode := func(args ...string) any { return callJSON(t, 1, args...)["error"].(map[string]any)["code"] }
	file := filepath.Join(os.Getenv("XDG_STATE_HOME"), "nutshell", "register.json")
	registered := func() string {
		data, _ := os.ReadFile(file)
		return string(data)
	}
	dir := t.TempDir()

	if got := status("register", "mine", "--kind", "tools", "--path", dir); got != "changed" {
		t.Errorf("first register: %v", got)
	}
	if got := status("register", "mine", "--kind", "tools", "--path", dir); got != "unchanged" {
		t.Errorf("second register: %v", got)
	}
	if got := errorCode("register", "mine", "--kind", "tools", "--path", t.TempDir()); got != "conflict" {
		t.Errorf("same name, other path: %v", got)
	}
	if !strings.Contains(registered(), dir) {
		t.Errorf("register.json: %s", registered())
	}
	if got := status("unregister", "mine"); got != "changed" {
		t.Errorf("unregister: %v", got)
	}
	if got := status("unregister", "mine"); got != "unchanged" || strings.Contains(registered(), dir) {
		t.Errorf("second unregister: %v, register.json: %s", got, registered())
	}

	for _, url := range []string{
		"https://user:SECRET@github.com/o/r.git",
		"https://SECRET@github.com/o/r.git",
		"https://github.com/o/r.git?access_token=SECRET",
		"user:SECRET@github.com:o/r.git",
		"https::https://user:SECRET@github.com/o/r.git",
		"git@github.com:o/r.git?token=SECRET",
	} {
		var out bytes.Buffer
		if run([]string{"register", "leak", "--kind", "tools", "--git", url, "--path", dir}, &out) != 1 ||
			strings.Contains(out.String(), "SECRET") || !strings.Contains(out.String(), "credentials_in_url") {
			t.Errorf("%s: %s", url, out.String())
		}
	}
	for _, url := range []string{"git@github.com:o/r.git", "ssh://git@github.com/o/r.git", "https://github.com/o/r.git"} {
		status("register", "ok", "--kind", "content", "--git", url, "--path", dir)
		status("unregister", "ok")
	}
	if strings.Contains(registered(), "SECRET") {
		t.Errorf("register.json: %s", registered())
	}

	parent, link := linkedDir(t)
	t.Setenv("XDG_STATE_HOME", link+"/../state")
	status("register", "mine", "--kind", "tools", "--path", dir)
	if _, err := os.Stat(filepath.Join(parent, "state", "nutshell", "register.json")); err != nil {
		t.Errorf("state behind a link: %v", err)
	}

	for _, args := range [][]string{
		{"register"},
		{"register", "x", "--kind", "other", "--path", dir},
		{"register", "x", "--kind", "tools"},
		{"register", "../x", "--kind", "tools", "--path", dir},
		{"register", "x", "--kind", "tools", "--path", dir + "\xff"},
		{"register", "x", "--kind", "tools", "--path", dir, "extra"},
		{"unregister"},
	} {
		if got := errorCode(args...); got != "invalid_arguments" {
			t.Errorf("%q: %v", args, got)
		}
	}
	odd := filepath.Join(t.TempDir(), "odd\xff")
	if err := os.Mkdir(odd, 0700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(odd)
	if got := errorCode("register", "x", "--kind", "tools", "--path", "."); got != "invalid_arguments" {
		t.Errorf("relative path in a non-UTF-8 folder: %v", got)
	}
}

func TestRegisteredTools(t *testing.T) {
	useTempHome(t)
	toolNames := func() []string {
		t.Helper()
		var names []string
		tools, _ := callJSON(t, 0, "tools")["tools"].([]any)
		for _, tool := range tools {
			names = append(names, tool.(map[string]any)["name"].(string))
		}
		return names
	}
	parent, link := linkedDir(t)
	text := t.TempDir()
	for _, file := range []string{filepath.Join(parent, "plain"), filepath.Join(text, "content")} {
		if err := os.WriteFile(file, []byte("#!/bin/sh\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}

	if got := toolNames(); !reflect.DeepEqual(got, []string{"scout", "need", "register", "rules", "link", "skill", "workdir", "setting", "plugin", "orca", "rebuild", "repo", "secret", "key", "pack", "unpack", "review", "project", "rules-agree", "no-ai-material", "skills-in-place", "agent-work-in-place", "tool", "init"}) {
		t.Fatalf("empty register lists %v", got)
	}
	callJSON(t, 0, "register", "mine", "--kind", "tools", "--path", link+"/..")
	callJSON(t, 0, "register", "text", "--kind", "content", "--path", text)
	if got := toolNames(); !reflect.DeepEqual(got, []string{"scout", "need", "register", "rules", "link", "skill", "workdir", "setting", "plugin", "orca", "rebuild", "repo", "secret", "key", "pack", "unpack", "review", "project", "rules-agree", "no-ai-material", "skills-in-place", "agent-work-in-place", "tool", "init", "plain"}) {
		t.Errorf("after register, tools lists %v", got)
	}

	gone := filepath.Join(t.TempDir(), "gone")
	callJSON(t, 0, "register", "lost", "--kind", "tools", "--git", "git@github.com:o/r.git", "--path", gone)
	got := callJSON(t, 0, "tools")
	skipped, _ := got["skipped"].([]any)
	if len(skipped) != 1 || skipped[0].(map[string]any)["name"] != "lost" {
		t.Errorf("missing path not reported: %v", got)
	}

	callJSON(t, 0, "unregister", "mine")
	if got := toolNames(); !reflect.DeepEqual(got, []string{"scout", "need", "register", "rules", "link", "skill", "workdir", "setting", "plugin", "orca", "rebuild", "repo", "secret", "key", "pack", "unpack", "review", "project", "rules-agree", "no-ai-material", "skills-in-place", "agent-work-in-place", "tool", "init"}) {
		t.Errorf("after unregister, tools lists %v", got)
	}
}
