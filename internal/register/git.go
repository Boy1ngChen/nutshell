package register

import (
	"bytes"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strings"
)

// Needs says what someone must do when git stopped where it would have asked.
var Needs = map[string]string{"host-key": "accept the host key for ", "login": "log in to "}

// GitFails runs git and returns git's last error line, empty on success, and
// the key in Needs when git stopped where it would have asked.
func GitFails(args ...string) (need, message string) {
	var stderr bytes.Buffer
	cmd := GitCommand(args...)
	cmd.Stderr = &stderr
	if cmd.Run() == nil {
		return "", ""
	}
	out := stderr.String()
	lines := strings.Split(strings.TrimSpace(out), "\n")
	name := args[0]
	if name == "-C" && len(args) > 2 {
		name = args[2]
	}
	message = "git " + name + ": " + lines[len(lines)-1]
	switch {
	case strings.Contains(out, "Host key verification failed"):
		need = "host-key"
	case strings.Contains(out, "terminal prompts disabled"), strings.Contains(out, "Authentication failed"),
		strings.Contains(out, "Permission denied"), strings.Contains(out, "returned error: 403"):
		need = "login"
	}
	return need, message
}

// Host is the host name of a git URL, written as a URL or scp-like.
func Host(raw string) string {
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		return u.Hostname()
	}
	if _, rest, found := strings.Cut(raw, "@"); found {
		raw = rest
	}
	h, _, _ := strings.Cut(raw, ":")
	return h
}

// GitCommand prepares git so it can never prompt: terminal prompts off, no
// askpass program, ssh in batch mode (an unknown host key fails instead of
// asking), and none of the inherited GIT_* variables that redirect a repository
// (only config file locations are kept). LC_ALL=C keeps git's messages in
// English so GitFails can read them.
func GitCommand(args ...string) *exec.Cmd {
	cmd := exec.Command("git", append([]string{"-c", "core.askPass="}, args...)...)
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if name != "SSH_ASKPASS" && (!strings.HasPrefix(name, "GIT_") ||
			slices.Contains([]string{"GIT_CONFIG_GLOBAL", "GIT_CONFIG_SYSTEM", "GIT_CONFIG_NOSYSTEM"}, name)) {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_TERMINAL_PROMPT=0", "GIT_SSH_COMMAND=ssh -o BatchMode=yes", "LC_ALL=C")
	return cmd
}
