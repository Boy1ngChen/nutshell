// Layer 2 (tools): nutshell as ssh's askpass program shows a password
// dialog and prints only the answer. TestAskpass, with fake dialog
// programs on PATH in a temporary folder: the first program found is used
// (osascript, zenity, kdialog); zenity gets the prompt with its markup
// escaped and, when DISPLAY and WAYLAND_DISPLAY are unset, the display of
// the user's session from systemctl --user show-environment; a cancelled
// or timed-out dialog (osascript's gave-up error) exits 1 with no answer;
// kdialog, which has no timeout, is stopped at the limit; without a
// dialog program or a display, Ready is false.
// Run go test ./internal/key -run '^TestAskpass$'.
package key

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func fakeDialogs(t *testing.T, scripts map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range scripts {
		if err := os.WriteFile(dir+"/"+name, []byte("#!/bin/sh\n"+body), 0755); err != nil {
			t.Fatal(err)
		}
	}
	// Only the fakes and sleep: a real dialog program must not be found.
	sleep, err := exec.LookPath("sleep")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(sleep, dir+"/sleep"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	for _, name := range []string{"DISPLAY", "WAYLAND_DISPLAY"} {
		t.Setenv(name, "")
		os.Unsetenv(name)
	}
	return dir
}

func TestAskpass(t *testing.T) {
	log := t.TempDir() + "/log"
	t.Setenv("LOG", log)
	fakeDialogs(t, map[string]string{
		"zenity":    `printf '%s\n' "DISPLAY=$DISPLAY WAYLAND=$WAYLAND_DISPLAY $*" >> "$LOG"; echo "s3cret word"`,
		"systemctl": `echo "PATH=/nowhere"; echo "DISPLAY=:7"; echo "WAYLAND_DISPLAY=wl-7"; echo "OTHER=x"`,
	})
	if !Ready() {
		t.Error("zenity with a session display: not ready")
	}
	var out bytes.Buffer
	if code := Askpass([]string{"me@box's password: <a&b>"}, &out); code != 0 || out.String() != "s3cret word\n" {
		t.Errorf("answer: %d %q", code, out.String())
	}
	got, _ := os.ReadFile(log)
	if want := "DISPLAY=:7 WAYLAND=wl-7 --entry --hide-text --title nutshell --text me@box's password: &lt;a&amp;b&gt; --timeout 90\n"; string(got) != want {
		t.Errorf("zenity got\n%s\nwant\n%s", got, want)
	}

	// A cancelled dialog: exit 1, nothing printed.
	fakeDialogs(t, map[string]string{"zenity": "exit 1", "systemctl": `echo "DISPLAY=:7"`})
	out.Reset()
	if code := Askpass([]string{"pw"}, &out); code != 1 || out.Len() != 0 {
		t.Errorf("cancel: %d %q", code, out.String())
	}

	// No display anywhere: not ready, and the askpass gives up.
	fakeDialogs(t, map[string]string{"zenity": "echo no", "systemctl": "exit 1"})
	if Ready() {
		t.Error("ready without a display")
	}
	if code := Askpass([]string{"pw"}, &out); code != 1 {
		t.Errorf("no display: %d", code)
	}

	// No dialog program at all.
	fakeDialogs(t, map[string]string{"systemctl": `echo "DISPLAY=:7"`})
	if Ready() {
		t.Error("ready without a dialog program")
	}

	// osascript comes first and needs no display; its script turns a
	// dialog that gave up into an error, so the timeout exits 1.
	fakeDialogs(t, map[string]string{"osascript": `printf '%s\n' "$@" > "$LOG"; exit 1`, "zenity": "echo wrong"})
	if !Ready() {
		t.Error("osascript: not ready")
	}
	out.Reset()
	if code := Askpass([]string{"pw:"}, &out); code != 1 || out.Len() != 0 {
		t.Errorf("osascript gave up: %d %q", code, out.String())
	}
	if got, _ := os.ReadFile(log); !strings.Contains(string(got), "if gave up of r then error number -128") || !strings.HasSuffix(string(got), "\npw:\n") {
		t.Errorf("osascript arguments: %s", got)
	}

	// kdialog has no timeout: nutshell stops it.
	defer func(saved time.Duration) { limit = saved }(limit)
	limit = 200 * time.Millisecond
	fakeDialogs(t, map[string]string{"kdialog": "sleep 5; echo late", "systemctl": `echo "DISPLAY=:7"`})
	start := time.Now()
	if code := Askpass([]string{"pw"}, &out); code != 1 || time.Since(start) > 3*time.Second {
		t.Errorf("kdialog: %d after %v", code, time.Since(start))
	}
}
