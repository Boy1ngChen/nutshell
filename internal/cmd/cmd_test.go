package cmd

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// Run go test -run TestCLI to check the output contract, exit codes and agent instructions.
func TestCLI(t *testing.T) {
	useTempHome(t)
	call := func(wantExit int, args ...string) map[string]any {
		t.Helper()
		var out bytes.Buffer
		if exit := run(args, &out); exit != wantExit {
			t.Errorf("%q exited %d, want %d", args, exit, wantExit)
		}
		var got map[string]any
		if err := json.Unmarshal(out.Bytes(), &got); err != nil {
			t.Fatalf("%q returned invalid JSON: %v", args, err)
		}
		if len(got) != 1 {
			t.Fatalf("%q should return one field, got %v", args, got)
		}
		return got
	}

	if version, _ := call(0, "version")["version"].(string); version == "" {
		t.Error("missing version")
	}
	help, _ := call(0, "--help")["help"].(string)
	if call(0)["help"] != help || call(0, "help")["help"] != help {
		t.Error("no arguments, help and --help should give the same instructions")
	}
	walk := help
	for _, step := range []string{"nutshell plan", "nutshell <tool> apply", "nutshell plan"} {
		var found bool
		_, walk, found = strings.Cut(walk, step)
		if !found {
			t.Fatalf("missing or out-of-order step %q in help", step)
		}
	}
	for _, rule := range []string{
		"JSON", "stdout", "never prompts", "one password dialog per machine", "safe to re-run",
		"pending", "nutshell done <id>", "conflict", "--replace", "backup",
		"nutshell log", "nutshell-<name>",
	} {
		if !strings.Contains(help, rule) {
			t.Errorf("help is missing %q", rule)
		}
	}

	for _, tc := range []struct {
		args []string
		code string
	}{
		{[]string{"unknown"}, "unknown_command"},
		{[]string{"version", "extra"}, "invalid_arguments"},
		{[]string{"help", "extra"}, "invalid_arguments"},
		{[]string{"--help", "extra"}, "invalid_arguments"},
	} {
		got, _ := call(1, tc.args...)["error"].(map[string]any)
		message, _ := got["message"].(string)
		if len(got) != 2 || got["code"] != tc.code || message == "" {
			t.Errorf("%q returned %+v, want %s with a message", tc.args, got, tc.code)
		}
	}
}
