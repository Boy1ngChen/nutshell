package bot

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"

	"github.com/Boy1ngChen/nutshell/internal/credfile"
	"github.com/Boy1ngChen/nutshell/internal/ensure"
	"github.com/Boy1ngChen/nutshell/internal/register"
)

// botsDir is where Orca keeps its bots' homes, relative to HOME.
const botsDir = ".orca/bots"

// orcaEntries are the entries of a home that Orca writes for each bot.
var orcaEntries = []string{".agents", ".claude", "AGENTS.md", "CLAUDE.md", "bot.json", "webhook-calls"}

// carried are the bot's own entries that travel in the move package, to be
// copied into the home: memory first, then skills, then the bot's programs.
var carriedNames = []string{"MEMORY.md", "memory", "skills", "tools"}

// Section is the bot part of the manifest: one entry per bot home.
type Section struct {
	Bots        []Bot  `json:"bots"`
	SkippedBots []Skip `json:"skipped_bots,omitempty"`
}

// Bot is one bot: its home, written ~/..., the SOUL.md it links to, and
// whether its memory, skills and tools travel. WithheldFiles and LeftBehind are
// for the agent to read; apply ignores them.
type Bot struct {
	Name          string       `json:"name"`
	Home          string       `json:"home"`
	Soul          *Soul        `json:"soul,omitempty"`
	Memory        bool         `json:"memory"`
	Skills        bool         `json:"skills"`
	Tools         bool         `json:"tools"`
	WithheldFiles []string     `json:"withheld_files,omitempty"`
	LeftBehind    []LeftBehind `json:"left_behind,omitempty"`
}

// Soul is the file in a registered content source the home's SOUL.md
// links to.
type Soul struct {
	Source string `json:"source"`
	Path   string `json:"path"`
}

type LeftBehind struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

type Skip struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// Export lists the bot homes in ~/.orca/bots: each folder holding SOUL.md or
// MEMORY.md. It reads names, link targets and file names only, never what a
// file holds.
func Export() (Section, error) {
	s := Section{Bots: []Bot{}, SkippedBots: []Skip{}}
	home, err := ensure.Home()
	if err != nil {
		return Section{}, err
	}
	sources, err := register.Load()
	if err != nil {
		return Section{}, err
	}
	entries, err := os.ReadDir(home + "/" + botsDir)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	} else if err != nil {
		return Section{}, err
	}
	for _, e := range entries {
		dir := home + "/" + botsDir + "/" + e.Name()
		if info, err := os.Stat(dir); err != nil || !info.IsDir() || !exists(dir+"/SOUL.md") && !exists(dir+"/MEMORY.md") {
			continue
		}
		if !register.ValidName(e.Name()) {
			s.SkippedBots = append(s.SkippedBots, Skip{"~/" + botsDir + "/" + e.Name(),
				"the folder name is not a bot name: letters, digits, '.', '_' or '-', starting with a letter or digit"})
			continue
		}
		b, err := inventory(dir, sources)
		if err != nil {
			return Section{}, err
		}
		b.Name, b.Home = e.Name(), "~/"+botsDir+"/"+e.Name()
		s.Bots = append(s.Bots, b)
	}
	return s, nil
}

// inventory reads one home: the soul, what travels, the credential files
// withheld from it, and everything left behind.
func inventory(dir string, sources []register.Source) (Bot, error) {
	b := Bot{WithheldFiles: []string{}, LeftBehind: []LeftBehind{}}
	b.Soul = soulOf(dir+"/SOUL.md", sources)
	b.Memory = exists(dir+"/MEMORY.md") || exists(dir+"/memory")
	b.Skills, b.Tools = isDir(dir+"/skills"), isDir(dir+"/tools")
	for _, name := range carriedNames {
		if !b.wants(name) {
			continue
		}
		err := walkFiles(dir, name, func(rel string, d fs.DirEntry) {
			if d.Type().IsRegular() && credfile.Match(rel) {
				b.WithheldFiles = append(b.WithheldFiles, rel)
			}
		})
		if err != nil {
			return Bot{}, err
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return Bot{}, err
	}
	for _, e := range entries {
		name := e.Name()
		switch {
		case name == "SOUL.md" && b.Soul == nil:
			b.LeftBehind = append(b.LeftBehind, LeftBehind{name, "not a link into a registered content source"})
		case name == "SOUL.md", slices.Contains(carriedNames, name) && b.wants(name): // carried
		case slices.Contains(orcaEntries, name):
			b.LeftBehind = append(b.LeftBehind, LeftBehind{name, "Orca writes it"})
		default:
			b.LeftBehind = append(b.LeftBehind, LeftBehind{name, "not carried by orca"})
		}
	}
	home, _ := ensure.Home()
	if memory := ".claude/projects/" + ClaudeProject(dir) + "/memory"; exists(home + "/" + memory) {
		b.LeftBehind = append(b.LeftBehind, LeftBehind{"~/" + memory, "Claude Code auto memory, not carried"})
	}
	return b, nil
}

// soulOf returns the file in a registered content source that the link at
// path leads to, or nil when path is no such link.
func soulOf(path string, sources []register.Source) *Soul {
	target, err := os.Readlink(path)
	if err != nil {
		return nil
	}
	if !filepath.IsAbs(target) {
		target = ensure.Resolved(filepath.Dir(path)) + "/" + target
	}
	if info, err := os.Stat(target); err != nil || !info.Mode().IsRegular() {
		return nil
	}
	for _, s := range sources {
		if rel, ok := ensure.Inside(s, target); ok {
			return &Soul{s.Name, rel}
		}
	}
	return nil
}

// ClaudeProject is the name of the folder Claude Code keeps under
// ~/.claude/projects for the working folder dir: its absolute path with
// every character other than a letter or digit turned into '-' (inferred
// from Claude Code's folders; used only to name what stays behind).
func ClaudeProject(dir string) string {
	return nonAlnum.ReplaceAllString(dir, "-")
}

var nonAlnum = regexp.MustCompile(`[^A-Za-z0-9]`)

// Carried calls do for every entry of the carried entries under dir that b
// asks for (memory, skills, tools), in the order apply copies them, with
// its path relative to dir; pack carries exactly these.
func Carried(b Bot, dir string, do func(rel string, d fs.DirEntry)) error {
	for _, name := range carriedNames {
		if b.wants(name) {
			if err := walkFiles(dir, name, do); err != nil {
				return err
			}
		}
	}
	return nil
}

// walkFiles calls do for every entry under dir/name, name included, with its
// path relative to dir; folders are entered, links are not followed, and a
// __pycache__ folder (Python's byte-code cache, rebuilt on first run) is
// skipped. A missing dir/name is no entry.
func walkFiles(dir, name string, do func(rel string, d fs.DirEntry)) error {
	if !exists(dir + "/" + name) {
		return nil
	}
	return filepath.WalkDir(dir+"/"+name, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == "__pycache__" {
			return filepath.SkipDir
		}
		rel, _ := filepath.Rel(dir, path)
		do(rel, d)
		return nil
	})
}

// isDir reports whether path is a folder itself, not a link to one.
func isDir(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.IsDir()
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}
