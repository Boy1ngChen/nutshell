package key

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// limit is how long a password dialog waits for the user.
var limit = 90 * time.Second

// Askpass is nutshell run by ssh as its askpass program: it shows a
// password dialog with ssh's prompt and prints only the answer. A
// cancelled or timed-out dialog, or none at all, exits 1.
func Askpass(args []string, out io.Writer) int {
	prompt := "Password:"
	if len(args) > 0 {
		prompt = args[0]
	}
	name, words, env, ok := dialog(prompt)
	if !ok {
		return 1
	}
	// zenity and osascript stop themselves at the limit; kdialog has no
	// timeout, so the context stops it a little later.
	ctx, cancel := context.WithTimeout(context.Background(), limit+limit/10)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, words...)
	cmd.Env, cmd.WaitDelay = env, time.Second
	answer, err := cmd.Output()
	if err != nil {
		return 1
	}
	fmt.Fprintln(out, strings.TrimSuffix(string(answer), "\n"))
	return 0
}

// Ready reports whether a password dialog can be shown here: a dialog
// program on PATH, and a display for it (osascript needs none).
func Ready() bool {
	_, _, _, ok := dialog("")
	return ok
}

// dialog picks the first dialog program on PATH and its arguments, and the
// environment to run it in. On a desktop that is not macOS, when the
// command has no display of its own (an agent's shell often has none), the
// display of the user's session comes from systemctl --user.
func dialog(prompt string) (string, []string, []string, bool) {
	seconds := fmt.Sprint(int(limit.Seconds()))
	if _, err := exec.LookPath("osascript"); err == nil {
		return "osascript", []string{"-e", "on run argv",
			"-e", `set r to display dialog (item 1 of argv) default answer "" with hidden answer with title "nutshell" giving up after ` + seconds,
			"-e", "if gave up of r then error number -128", "-e", "return text returned of r", "-e", "end run", prompt}, os.Environ(), true
	}
	env := os.Environ()
	if runtime.GOOS != "darwin" && os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		out, _ := exec.Command("systemctl", "--user", "show-environment").Output()
		for _, line := range strings.Split(string(out), "\n") {
			name, _, _ := strings.Cut(line, "=")
			switch name {
			case "DISPLAY", "WAYLAND_DISPLAY", "XAUTHORITY", "XDG_RUNTIME_DIR", "DBUS_SESSION_BUS_ADDRESS":
				env = append(env, line)
			}
		}
	}
	if !hasDisplay(env) {
		return "", nil, nil, false
	}
	if _, err := exec.LookPath("zenity"); err == nil {
		text := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(prompt)
		return "zenity", []string{"--entry", "--hide-text", "--title", "nutshell", "--text", text, "--timeout", seconds}, env, true
	}
	if _, err := exec.LookPath("kdialog"); err == nil {
		return "kdialog", []string{"--title", "nutshell", "--password", prompt}, env, true
	}
	return "", nil, nil, false
}

func hasDisplay(env []string) bool {
	for _, kv := range env {
		if name, value, _ := strings.Cut(kv, "="); (name == "DISPLAY" || name == "WAYLAND_DISPLAY") && value != "" {
			return true
		}
	}
	return false
}
