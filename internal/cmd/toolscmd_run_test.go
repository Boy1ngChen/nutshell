// Layer 1 (contract) runs one tool command and logs what writes: a read
// command leaves no line, a write leaves exactly one (also when it fails), a
// command the card does not declare never runs, and a secret marker passed as
// a setting value, a --flag value, a positional argument or a URL with a token
// does not reach the log, the register or an export.
// Run go test -run '^TestRunner$'.
package cmd

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestRunner(t *testing.T) {
	useTempHome(t)
	dir := t.TempDir()
	logFile := os.Getenv("XDG_STATE_HOME") + "/nutshell/log.jsonl"
	lines := func() []map[string]any {
		t.Helper()
		data, err := os.ReadFile(logFile)
		if os.IsNotExist(err) {
			return nil
		}
		var entries []map[string]any
		for _, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
			var entry map[string]any
			if err := json.Unmarshal([]byte(line), &entry); err != nil {
				t.Fatalf("log line %q: %v", line, err)
			}
			entries = append(entries, entry)
		}
		return entries
	}
	last := func() map[string]any {
		t.Helper()
		all := lines()
		if len(all) == 0 {
			t.Fatal("the log is empty")
		}
		return all[len(all)-1]
	}
	want := func(entry map[string]any, tool, command string, args []any, exit float64) {
		t.Helper()
		if entry["tool"] != tool || entry["command"] != command || !reflect.DeepEqual(entry["args"], args) ||
			entry["exit"] != exit || entry["time"] == "" {
			t.Errorf("log entry: %v", entry)
		}
	}

	// A fake tool: show reads, set writes (and reports only the key), apply
	// fails with a conflict, broken prints no JSON, latin prints a byte that is
	// not UTF-8, spawn leaves a child holding stdout. Any run leaves a marker.
	const card = `{"name":"fake","level":1,"summary":"Fake","kind":"tool","needs":[],"requires":[],"commands":[
		{"args":["show"],"effect":"read","idempotent":true},{"args":["set"],"effect":"write","idempotent":true},
		{"args":["apply"],"effect":"write","idempotent":true},{"args":["apply","--dry-run"],"effect":"read","idempotent":true},
		{"args":["broken"],"effect":"delete","idempotent":true},{"args":["latin"],"effect":"write","idempotent":true},
		{"args":["spawn"],"effect":"write","idempotent":true}]}`
	script := `#!/bin/sh
case "$1" in
describe) echo '` + card + `'; exit 0 ;;
esac
touch "$HOME/ran"
case "$1" in
show) echo '{"value":"shown"}' ;;
set) [ "$2" = noisy ] && echo diagnostic >&2; printf '{"status":"changed",\n"changes":[\n{"key":"%s"}]}\n' "${2%%=*}" ;;
apply) [ "$2" = --dry-run ] && echo '{"status":"unchanged"}' && exit 0
	echo '{"status":"conflict","changes":[]}'; exit 3 ;;
broken) echo 'not json' ;;
latin) printf '{"changes":["\377"]}\n' ;;
spawn) sleep 5 & echo '{"changes":[]}' ;;
esac
`
	if err := os.WriteFile(dir+"/nutshell-fake", []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	callJSON(t, 0, "register", "mine", "--kind", "tools", "--path", dir)
	want(last(), "register", "", []any{"…", "--kind", "…", "--path", "…"}, 0)
	if changes := last()["changes"]; !reflect.DeepEqual(changes,
		[]any{map[string]any{"source": "mine", "action": "register", "path": dir}}) {
		t.Errorf("register changes: %v", changes)
	}
	count := len(lines())

	// Reads pass the tool's output through and leave no line.
	var out bytes.Buffer
	if run([]string{"fake", "show", "SECRET"}, &out) != 0 || out.String() != "{\"value\":\"shown\"}\n" {
		t.Errorf("show: %q", out.String())
	}
	callJSON(t, 0, "fake", "apply", "--dry-run")
	callJSON(t, 0, "tools")
	callJSON(t, 0, "register", "export")
	if len(lines()) != count {
		t.Errorf("reads were logged: %v", lines())
	}

	// A write leaves exactly one line, with the shape of its arguments only.
	out.Reset()
	if run([]string{"fake", "set", "model=SECRET", "SECRET", "--value", "SECRET", "--token=SECRET"}, &out) != 0 {
		t.Errorf("set: %s", out.String())
	}
	if len(lines()) != count+1 {
		t.Fatalf("want one more line: %v", lines())
	}
	want(last(), "fake", "set", []any{"…", "…", "--value", "…", "--token"}, 0)
	if !reflect.DeepEqual(last()["changes"], []any{map[string]any{"key": "model"}}) {
		t.Errorf("set changes: %v", last())
	}

	// A failing write keeps the tool's exit code and is logged too.
	if got := callJSON(t, 3, "fake", "apply", "--root", "SECRET"); got["status"] != "conflict" {
		t.Errorf("apply: %v", got)
	}
	want(last(), "fake", "apply", []any{"--root", "…"}, 3)
	if got := callJSON(t, 1, "fake", "broken"); got["error"].(map[string]any)["code"] != "invalid_tool_output" {
		t.Errorf("broken: %v", got)
	}
	want(last(), "fake", "broken", []any{}, 0)
	if got := callJSON(t, 1, "fake", "latin"); got["error"].(map[string]any)["code"] != "invalid_tool_output" {
		t.Errorf("latin: %v", got)
	}
	want(last(), "fake", "latin", []any{}, 0)
	// The child holds neither the outcome nor nutshell's own stderr.
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stderr := os.Stderr
	os.Stderr = writer
	start := time.Now()
	callJSON(t, 0, "fake", "spawn")
	os.Stderr = stderr
	writer.Close()
	io.Copy(io.Discard, reader)
	if time.Since(start) > 4*time.Second {
		t.Error("the runner or nutshell's stderr waited for the tool's child")
	}
	want(last(), "fake", "spawn", []any{}, 0)

	// A flag-shaped value after "--" or after a flag without "=" is a value.
	callJSON(t, 0, "fake", "set", "k=v", "--", "--secret-marker")
	want(last(), "fake", "set", []any{"…", "…", "…"}, 0)
	callJSON(t, 0, "fake", "set", "k=v", "--verbose", "--value", "--secret-marker")
	want(last(), "fake", "set", []any{"…", "--verbose", "…", "…"}, 0)
	callJSON(t, 1, "register", "x", "--kind", "--secret-marker", "--path", dir)
	want(last(), "register", "", []any{"…", "--kind", "…", "…", "…"}, 1)
	callJSON(t, 1, "register", "x", "-kind", "--secret-marker", "--path", dir)
	want(last(), "register", "", []any{"…", "-kind", "…", "…", "…"}, 1)
	callJSON(t, 0, "unregister", "--secret-marker")
	want(last(), "unregister", "", []any{"…"}, 0)

	// A write that ran is logged even when its stderr cannot be copied.
	if full, err := os.OpenFile("/dev/full", os.O_WRONLY, 0); err == nil {
		count := len(lines())
		stderr := os.Stderr
		os.Stderr = full
		callJSON(t, 0, "fake", "set", "noisy")
		os.Stderr = stderr
		full.Close()
		if len(lines()) != count+1 {
			t.Errorf("a write whose stderr failed was not logged: %v", last())
		}
	}

	// A command the card does not declare, or an unknown tool, never runs.
	os.Remove(os.Getenv("HOME") + "/ran")
	count = len(lines())
	for _, args := range [][]string{{"fake"}, {"fake", "other"}, {"fake", "describe"}} {
		if got := callJSON(t, 1, args...); got["error"].(map[string]any)["code"] != "invalid_arguments" {
			t.Errorf("%q: %v", args, got)
		}
	}
	if got := callJSON(t, 1, "nope", "set"); got["error"].(map[string]any)["code"] != "unknown_command" {
		t.Errorf("unknown tool: %v", got)
	}
	if _, err := os.Stat(os.Getenv("HOME") + "/ran"); !os.IsNotExist(err) || len(lines()) != count {
		t.Errorf("an undeclared command ran or was logged: %v %v", err, lines())
	}
	// A content source is never searched for tools.
	content := t.TempDir()
	if err := os.WriteFile(content+"/nutshell-other", []byte(strings.ReplaceAll(script, `"fake"`, `"other"`)), 0700); err != nil {
		t.Fatal(err)
	}
	callJSON(t, 0, "register", "notes", "--kind", "content", "--path", content)
	if got := callJSON(t, 1, "other", "show"); got["error"].(map[string]any)["code"] != "unknown_command" {
		t.Errorf("a content source was searched: %v", got)
	}
	if _, err := os.Stat(os.Getenv("HOME") + "/ran"); !os.IsNotExist(err) {
		t.Errorf("a tool in a content source ran: %v", err)
	}

	// register refuses a token in the URL; the attempt is logged by shape.
	callJSON(t, 1, "register", "leak", "--kind", "content", "--git", "https://u:SECRET@example.com/r.git", "--path", dir)
	want(last(), "register", "", []any{"…", "--kind", "…", "--git", "…", "--path", "…"}, 1)
	callJSON(t, 0, "unregister", "mine")
	want(last(), "unregister", "", []any{"…"}, 0)
	if changes := last()["changes"]; !reflect.DeepEqual(changes,
		[]any{map[string]any{"source": "mine", "action": "unregister", "path": dir}}) {
		t.Errorf("unregister changes: %v", changes)
	}
	exported, _ := json.Marshal(callJSON(t, 0, "register", "export"))
	registered, _ := os.ReadFile(os.Getenv("XDG_STATE_HOME") + "/nutshell/register.json")
	logged, _ := os.ReadFile(logFile)
	for name, text := range map[string]string{"log": string(logged), "register": string(registered), "export": string(exported)} {
		if strings.Contains(text, "SECRET") {
			t.Errorf("the secret reached the %s: %s", name, text)
		}
	}

	// nutshell log prints the last entries, oldest first.
	entries := callJSON(t, 0, "log")["log"].([]any)
	if all := lines(); !reflect.DeepEqual(entries, toAny(all[max(0, len(all)-20):])) {
		t.Errorf("log: %v", entries)
	}
	// A damaged line older than the last 20 does not stop nutshell log.
	damaged := "{\n" + strings.Repeat(string(logged), 20/len(lines())+1)
	if err := os.WriteFile(logFile, []byte(damaged), 0600); err != nil {
		t.Fatal(err)
	}
	if entries := callJSON(t, 0, "log")["log"].([]any); len(entries) != 20 {
		t.Errorf("log after a damaged line: %v", entries)
	}

	// Output that cannot be delivered is a failure.
	callJSON(t, 0, "register", "mine", "--kind", "tools", "--path", dir)
	if run([]string{"fake", "show"}, failingWriter{}) != 1 || run([]string{"version"}, failingWriter{}) != 1 {
		t.Error("an undelivered output exited 0")
	}
	os.Remove(os.Getenv("HOME") + "/ran")

	// A log that cannot be written stops a write before it runs.
	os.Remove(logFile)
	if err := os.Mkdir(logFile, 0700); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"fake", "set", "k=v"}, {"unregister", "x"}} {
		if got := callJSON(t, 1, args...); got["error"].(map[string]any)["code"] != "log_error" {
			t.Errorf("%q: %v", args, got)
		}
	}
	if _, err := os.Stat(os.Getenv("HOME") + "/ran"); !os.IsNotExist(err) {
		t.Errorf("the tool ran without a log: %v", err)
	}

	// State outside HOME needs no HOME: unset or missing, reads still work.
	t.Setenv("HOME", "")
	callJSON(t, 0, "register", "export")
	t.Setenv("HOME", t.TempDir()+"/missing")
	callJSON(t, 0, "register", "export")
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, os.ErrClosed }

func toAny(entries []map[string]any) []any {
	all := []any{}
	for _, e := range entries {
		all = append(all, e)
	}
	return all
}
