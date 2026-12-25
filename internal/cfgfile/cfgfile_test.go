// Layer 2 (tools) keeps the original of a config file with cfgfile, in a
// temporary HOME: the first Save of a command copies the contents, later
// Saves copy nothing, so a native command that edits the file after the
// Save leaves the backup holding the original; a file and a link to it are
// one record; an absent file is noted absent and created by Write, private
// to the user, while an existing file keeps its mode; a failed copy refuses
// the file for the rest of the command, even once the copy could succeed,
// and Reset starts the next command afresh. A TOML key is set in one table
// only: in place, after a header that has a comment, right after the header
// when the table lacks it, in a new table at the end when the table is
// missing, and never in the same-named top-level key or another table.
// Run go test -run '^TestCfgfile$'.
package cfgfile_test

import (
	"errors"
	"os"
	"testing"
	"time"

	"github.com/Boy1ngChen/nutshell/internal/cfgfile"
)

func TestCfgfile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", home+"/STATE_HOME")
	backups := os.Getenv("XDG_STATE_HOME") + "/nutshell/backups/" + time.Now().Format("2006-01-02")
	file, link := home+"/conf/a.toml", home+"/a.toml"
	if err := os.MkdirAll(home+"/conf", 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("original\n"), 0640); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(file, link); err != nil {
		t.Fatal(err)
	}
	read := func(path string) string {
		data, _ := os.ReadFile(path)
		return string(data)
	}

	// The first Save copies; a native edit after it and a second Save, also
	// through the link, leave one backup holding the original.
	cfgfile.Reset()
	if err := cfgfile.Save(link); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(file, []byte("edited by a native command\n"), 0640)
	if err := cfgfile.Save(file); err != nil {
		t.Fatal(err)
	}
	if err := cfgfile.Write(link, []byte("written\n")); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(backups)
	if read(backups+"/a.toml") != "original\n" || len(entries) != 1 || cfgfile.Backup(file) != backups+"/a.toml" {
		t.Errorf("backups %v, backup %q", entries, read(backups+"/a.toml"))
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 || read(file) != "written\n" {
		t.Errorf("the link: %v %v %q", info, err, read(file))
	}
	if info, _ := os.Stat(file); info.Mode().Perm() != 0640 {
		t.Errorf("mode %v", info.Mode())
	}

	// An absent file is noted absent: no backup, created private by Write.
	if err := cfgfile.Write(home+"/new/b.json", []byte("{}\n")); err != nil || cfgfile.Backup(home+"/new/b.json") != "" {
		t.Errorf("absent file: %v", err)
	}
	if info, err := os.Stat(home + "/new/b.json"); err != nil || info.Mode().Perm() != 0600 {
		t.Errorf("new file: %v %v", info, err)
	}

	// A failed copy refuses the file, also after the blocker is gone; the
	// next command starts afresh.
	cfgfile.Reset()
	os.RemoveAll(os.Getenv("XDG_STATE_HOME") + "/nutshell/backups")
	os.WriteFile(os.Getenv("XDG_STATE_HOME")+"/nutshell/backups", []byte("blocker\n"), 0644)
	if err := cfgfile.Write(file, []byte("x\n")); !errors.Is(err, cfgfile.ErrRefused) || read(file) != "written\n" {
		t.Errorf("refused: %v %q", err, read(file))
	}
	os.Remove(os.Getenv("XDG_STATE_HOME") + "/nutshell/backups")
	if err := cfgfile.Save(link); !errors.Is(err, cfgfile.ErrRefused) {
		t.Errorf("a refused file was saved later: %v", err)
	}
	cfgfile.Reset()
	if err := cfgfile.Write(file, []byte("x\n")); err != nil || read(backups+"/conf/a.toml") != "written\n" {
		t.Errorf("after Reset: %v %q", err, read(backups+"/conf/a.toml"))
	}

	for _, c := range []struct{ content, want string }{
		{"enabled = true\n[t] # mine\nenabled = true # on\n[u]\nenabled = true\n", "enabled = true\n[t] # mine\nenabled = false # on\n[u]\nenabled = true\n"},
		{"enabled = true\n[t]\nx = 1\n[u]\nenabled = true\n", "enabled = true\n[t]\nenabled = false\nx = 1\n[u]\nenabled = true\n"},
		{"enabled = true\n[u]\nenabled = true", "enabled = true\n[u]\nenabled = true\n\n[t]\nenabled = false\n"},
		{"", "[t]\nenabled = false\n"},
	} {
		got, err := cfgfile.TOMLSetIn([]byte(c.content), "t", "enabled", false)
		if err != nil || string(got) != c.want {
			t.Errorf("TOMLSetIn(%q) = %q, %v", c.content, got, err)
		}
		if v, found, err := cfgfile.TOMLGetIn(got, "t", "enabled"); v != false || !found || err != nil {
			t.Errorf("TOMLGetIn(%q) = %v %v %v", got, v, found, err)
		}
	}
}
