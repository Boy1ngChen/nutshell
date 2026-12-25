// The root package embeds the bundled skills and links the two READMEs.
// TestEmbeddedSkills: the binary carries exactly the repository's skills/,
// byte for byte. TestMainSkills: main's skills reach the commands, so skill
// bundled --dry-run finds them. TestReadmeLinks: each README links to the
// other. Run go test -run '^Test(EmbeddedSkills|MainSkills|ReadmeLinks)$'
// in this folder.
package main

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/Boy1ngChen/nutshell/internal/cmd"
)

func TestEmbeddedSkills(t *testing.T) {
	var names []string
	entries, err := fs.ReadDir(skills, "skills")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		names = append(names, e.Name())
		embedded, err := fs.ReadFile(skills, "skills/"+e.Name()+"/SKILL.md")
		if err != nil {
			t.Fatal(err)
		}
		if disk, err := os.ReadFile("skills/" + e.Name() + "/SKILL.md"); err != nil || string(disk) != string(embedded) {
			t.Errorf("%s: the embedded SKILL.md differs from skills/ (%v)", e.Name(), err)
		}
	}
	if !reflect.DeepEqual(names, []string{"nutshell", "nutshell-make-tool"}) {
		t.Errorf("bundled skills: %v", names)
	}
	// The command tests read skills/ from disk, so a file there that the
	// embed skips (go:embed leaves out names starting with . or _) would
	// make them differ from the binary.
	var disk []string
	onDisk, err := os.ReadDir("skills")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range onDisk {
		disk = append(disk, e.Name())
	}
	if !reflect.DeepEqual(disk, names) {
		t.Errorf("skills/ holds %v, the binary embeds %v", disk, names)
	}
}

func TestMainSkills(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, dir := range []string{"CONFIG_HOME", "DATA_HOME", "STATE_HOME", "CACHE_HOME"} {
		t.Setenv("XDG_"+dir, filepath.Join(home, dir))
	}
	if exit := cmd.Main([]string{"skill", "bundled", "--dry-run"}, skills); exit != 0 {
		t.Errorf("skill bundled --dry-run with the embedded skills exited %d", exit)
	}
}

// Run go test -run TestReadmeLinks to check navigation between the two READMEs.
func TestReadmeLinks(t *testing.T) {
	for file, link := range map[string]string{
		"README.md":       `<a href="README.zh-CN.md">`,
		"README.zh-CN.md": `<a href="README.md">`,
	} {
		content, err := os.ReadFile(file)
		if err != nil {
			t.Error(err)
		} else if !bytes.Contains(content, []byte(link)) {
			t.Errorf("%s is missing %s", file, link)
		}
	}
}
