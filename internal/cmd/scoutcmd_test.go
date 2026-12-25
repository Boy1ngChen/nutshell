// Layer 2 (tools) surveys the machine read-only with scout: every field is
// reported from fake programs on a temporary PATH, a missing program shows as
// missing, gaps lists exactly what a manifest needs and the machine lacks, a
// sudo that would prompt is "no passwordless sudo" without hanging, only
// $ORCA_CLI_COMMAND identifies Orca IDE, a proxy password never reaches stdout
// or stderr, agy is Antigravity while gemini is no supported agent, and an
// unreachable GitHub comes with why (a timeout, an untrusted certificate).
// Run go test -run '^TestScout$'.
package cmd

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Boy1ngChen/nutshell/internal/scout"
)

func TestScout(t *testing.T) {
	useTempHome(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			time.Sleep(time.Second)
		}
	}))
	defer server.Close()
	url, timeout := scout.GitHubURL, scout.Timeout
	scout.GitHubURL, scout.Timeout = server.URL, 300*time.Millisecond
	t.Cleanup(func() { scout.GitHubURL, scout.Timeout = url, timeout })
	for _, name := range []string{"ORCA_CLI_COMMAND", "HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy",
		"ALL_PROXY", "all_proxy", "NO_PROXY", "no_proxy"} {
		t.Setenv(name, "")
		os.Unsetenv(name)
	}
	bin := func(programs map[string]string) string {
		t.Helper()
		dir := t.TempDir()
		for name, script := range programs {
			if err := os.WriteFile(dir+"/"+name, []byte("#!/bin/sh\n"+script+"\n"), 0700); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	survey := func(args ...string) map[string]any {
		t.Helper()
		return callJSON(t, 0, append([]string{"scout"}, args...)...)["scout"].(map[string]any)
	}
	programs := func(report map[string]any) map[string]map[string]any {
		found := map[string]map[string]any{}
		for _, p := range report["programs"].([]any) {
			found[p.(map[string]any)["name"].(string)] = p.(map[string]any)
		}
		return found
	}

	// Every field, from fakes that answer like the real programs.
	full := bin(map[string]string{
		"git": "echo 'git version 2.47.3'", "gh": "echo 'gh version 2.46.0 (2025-01-01)'; echo more",
		"go": `[ "$1" = version ] && [ "$GOTOOLCHAIN" = local ] && echo 'go version go1.24.4 linux/amd64'`, "claude": "echo '2.1.0 (Claude Code)'",
		"codex": `echo "codex-cli 0.98.0 $HTTPS_PROXY$http_proxy"`, "agy": "echo '1.0.0'", "apt-get": "exit 0",
		"sudo": `[ "$*" = "-n true" ]`, "orca": "echo 'Orca version 48.1, AT-SPI2 version: 2.56.2'",
	})
	ide := bin(map[string]string{"orca-cli": "echo 1.4.316"})
	t.Setenv("PATH", full)
	t.Setenv("ORCA_CLI_COMMAND", ide+"/orca-cli")
	t.Setenv("HTTPS_PROXY", "http://user:MARKER@proxy.example:8080")
	t.Setenv("http_proxy", "MARKER@plain.example:3128")
	// A password with an unescaped '@' still has a clear host; one with '#',
	// '?' or '/', or a token in a path, query or fragment, is ambiguous and
	// shows the name only.
	t.Setenv("https_proxy", "http://u:p@MARKER@at.example:1080")
	t.Setenv("HTTP_PROXY", "http://u:31337/x@slash.example:3129")
	t.Setenv("ALL_PROXY", "u:MARKER?x@query.example:1081")
	t.Setenv("all_proxy", "http://MARKER:1234#rest")
	t.Setenv("NO_PROXY", "localhost")
	stderr := os.Stderr
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = writer
	var out strings.Builder
	exit := run([]string{"scout"}, &out)
	os.Stderr = stderr
	writer.Close()
	errText, _ := io.ReadAll(reader)
	if exit != 0 || strings.Contains(out.String()+string(errText), "MARKER") {
		t.Fatalf("scout exited %d or showed the proxy password: %s %s", exit, out.String(), errText)
	}
	var result struct{ Scout map[string]any }
	if err := json.Unmarshal([]byte(out.String()), &result); err != nil {
		t.Fatal(err)
	}
	report := result.Scout
	if report["os"] != runtime.GOOS || report["arch"] != runtime.GOARCH || report["user"] == "" ||
		report["home"] != os.Getenv("HOME") || report["sudo"] != "passwordless" || report["github_reachable"] != true ||
		report["package_manager"] != "apt-get" || report["free_home_bytes"].(float64) <= 0 {
		t.Errorf("fields: %v", report)
	}
	wantProxies := []any{
		map[string]any{"name": "HTTPS_PROXY", "host": "proxy.example", "port": "8080"},
		map[string]any{"name": "https_proxy", "host": "at.example", "port": "1080"},
		map[string]any{"name": "HTTP_PROXY"},
		map[string]any{"name": "http_proxy", "host": "plain.example", "port": "3128"},
		map[string]any{"name": "ALL_PROXY"},
		map[string]any{"name": "all_proxy"},
		map[string]any{"name": "NO_PROXY"},
	}
	if !reflect.DeepEqual(report["proxies"], wantProxies) {
		t.Errorf("proxies: %v", report["proxies"])
	}
	for name, want := range map[string][2]string{
		"git": {"", "git version 2.47.3"}, "gh": {"", "gh version 2.46.0 (2025-01-01)"},
		"go": {"", "go version go1.24.4 linux/amd64"}, "claude": {"Claude Code", "2.1.0 (Claude Code)"},
		"codex": {"Codex", "codex-cli 0.98.0"}, "agy": {"Antigravity", "1.0.0"},
	} {
		p := programs(report)[name]
		if p["found"] != true || p["path"] != full+"/"+name || p["version"] != want[1] || (want[0] != "" && p["agent"] != want[0]) {
			t.Errorf("%s: %v", name, p)
		}
	}
	wantOrca := map[string]any{
		"ide":     map[string]any{"path": ide + "/orca-cli", "version": "1.4.316"},
		"on_path": map[string]any{"path": full + "/orca", "status": "not Orca IDE (GNOME screen reader)"},
	}
	if !reflect.DeepEqual(report["orca"], wantOrca) {
		t.Errorf("orca: %v", report["orca"])
	}

	// A token in a path, query or fragment is never taken for the host.
	for _, value := range []string{"http://proxy.example:8080/?token=prefix@MARKER", "http://proxy.example:8080/a@MARKER",
		"http://proxy.example:8080#x@MARKER", "//MARKER:1234#https://x@proxy.example:8080",
		"//MARKER:1234/https://x@proxy.example:8080"} {
		t.Setenv("HTTPS_PROXY", value)
		if text := callString(t, "scout"); strings.Contains(text, "MARKER") {
			t.Errorf("%s: %s", value, text)
		}
	}

	// A missing program shows as missing; an orca that is neither is unverified;
	// gemini alone is no supported agent, agy alone is Antigravity.
	t.Setenv("ORCA_CLI_COMMAND", "")
	t.Setenv("PATH", bin(map[string]string{"gemini": "echo 0.1.0", "orca": "echo 1.4.316"}))
	report = survey()
	for name, p := range programs(report) {
		if p["found"] != false || p["version"] != nil {
			t.Errorf("%s should be missing: %v", name, p)
		}
	}
	if len(programs(report)) != 6 || strings.Contains(callString(t, "scout"), "gemini") || report["sudo"] != "missing" ||
		report["package_manager"] != nil {
		t.Errorf("gemini alone: %v", report)
	}
	if orca := report["orca"].(map[string]any); orca["ide"] != nil || orca["on_path"].(map[string]any)["status"] != "unverified" {
		t.Errorf("unverified orca: %v", orca)
	}
	// A version probe that fails, or prints a huge line, publishes no long text.
	t.Setenv("PATH", bin(map[string]string{"git": "echo 'fatal: broken'; exit 1", "gh": `printf '%05000d\n' 1`}))
	found := programs(survey())
	if git := found["git"]; git["found"] != true || git["version"] != nil {
		t.Errorf("failed probe: %v", git)
	}
	if gh, _ := found["gh"]["version"].(string); len(gh) > 200 {
		t.Errorf("long version line kept: %d bytes", len(gh))
	}

	// The orca on PATH may be the very file $ORCA_CLI_COMMAND names.
	same := bin(map[string]string{"orca": "echo 1.4.316"})
	t.Setenv("PATH", same)
	t.Setenv("ORCA_CLI_COMMAND", same+"/orca")
	if orca := survey()["orca"].(map[string]any); orca["ide"] == nil ||
		orca["on_path"].(map[string]any)["status"] != "Orca IDE (the same file as $ORCA_CLI_COMMAND)" {
		t.Errorf("same orca: %v", orca)
	}
	t.Setenv("ORCA_CLI_COMMAND", "")
	t.Setenv("PATH", bin(map[string]string{"agy": "echo 1.0.0"}))
	if p := programs(survey())["agy"]; p["found"] != true || p["agent"] != "Antigravity" {
		t.Errorf("agy alone: %v", p)
	}

	// A sudo that would prompt, or hangs even with -n, is no passwordless sudo.
	for _, script := range []string{
		`[ "$1" = -n ] && { echo 'sudo: a password is required' >&2; exit 1; }; exec /bin/sleep 30`,
		"exec /bin/sleep 30",
	} {
		t.Setenv("PATH", bin(map[string]string{"sudo": script}))
		start := time.Now()
		if got := survey()["sudo"]; got != "no passwordless sudo" || time.Since(start) > 3*time.Second {
			t.Errorf("sudo %q: %v after %v", script, got, time.Since(start))
		}
	}

	// GitHub that does not answer within the timeout is unreachable, and
	// github_problem says why; a certificate this machine does not trust
	// points at the CA certificates; an answer has no problem.
	scout.GitHubURL = server.URL + "/slow"
	if got := survey(); got["github_reachable"] != false || got["github_problem"] != "no answer within the timeout" {
		t.Errorf("slow github: %v %v", got["github_reachable"], got["github_problem"])
	}
	untrusted := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer untrusted.Close()
	scout.GitHubURL = untrusted.URL
	if got := survey(); got["github_reachable"] != false ||
		got["github_problem"] != "the certificate is not trusted here; the CA certificates may be missing (the package ca-certificates)" {
		t.Errorf("untrusted github: %v %v", got["github_reachable"], got["github_problem"])
	}
	scout.GitHubURL = server.URL
	if got := survey(); got["github_reachable"] != true || got["github_problem"] != nil {
		t.Errorf("github that answers: %v %v", got["github_reachable"], got["github_problem"])
	}

	// gaps: the programs the manifest's sections need that are missing; a
	// built-in's requires come from its section.
	manifest := t.TempDir() + "/nutshell.json"
	if err := os.WriteFile(manifest, []byte(`{"nutshell":1,"sections":[
		{"tool":"register","section":{"sources":[{"name":"notes","kind":"content","git":"https://example.invalid/notes.git"}]}},
		{"tool":"setting","section":{"settings":{"git.format.signoff":true},"codex_rules":[]}},
		{"tool":"plugin","section":{"plugins":[{"agent":"codex","marketplace":{"name":"m","source":"o/m"},"id":"p@m","enabled":true},
			{"agent":"claude","marketplace":{"name":"m","source":"o/m"},"id":"p@m","enabled":true}]}}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin(map[string]string{"git": "echo 'git version 2.47.3'"}))
	if gaps := survey("--manifest", manifest)["gaps"]; !reflect.DeepEqual(gaps, []any{"claude", "codex"}) {
		t.Errorf("gaps: %v", gaps)
	}
	if _, found := survey()["gaps"]; found {
		t.Error("gaps without --manifest")
	}
	for _, args := range [][]string{{"scout", "--manifest", t.TempDir() + "/none.json"}, {"scout", "extra"}} {
		if got := callJSON(t, 1, args...); got["error"].(map[string]any)["code"] != "invalid_arguments" {
			t.Errorf("%q: %v", args, got)
		}
	}
}

func callString(t *testing.T, args ...string) string {
	t.Helper()
	var out strings.Builder
	run(args, &out)
	return out.String()
}
