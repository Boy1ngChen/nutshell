package skill

import (
	"bytes"
	"io/fs"
	"os"
	"slices"

	"github.com/Boy1ngChen/nutshell/internal/adopt"
	"github.com/Boy1ngChen/nutshell/internal/ensure"
	"github.com/Boy1ngChen/nutshell/internal/register"
)

// BundledSource is the source recorded for the links to the bundled skills;
// no registered source can have this name.
const BundledSource = "(nutshell)"

// Bundle is the report of Bundled: Kept lists the places where something
// of the user's own already has a bundled skill's name.
type Bundle struct {
	Status   string    `json:"status"`
	Changes  []Change  `json:"changes"`
	Kept     []Kept    `json:"kept"`
	Failures []Failure `json:"failures"`
}

type Kept struct {
	Skill  string `json:"skill"`
	Dest   string `json:"dest"`
	Reason string `json:"reason"`
}

// Bundled writes each skill in fsys (skills/<name>/SKILL.md) to nutshell's
// data folder when its content differs, and links it into every agent's
// skill folder. A link it recorded that still points at an older data
// folder is moved to the current one; anything else in a place is the
// user's own and stays. A dry run reports the same and changes nothing.
func Bundled(fsys fs.FS, dryRun bool) (Bundle, error) {
	b := Bundle{Changes: []Change{}, Kept: []Kept{}, Failures: []Failure{}}
	home, err := ensure.Home()
	if err != nil {
		return Bundle{}, err
	}
	data, err := register.DataFile("skills")
	if err != nil {
		return Bundle{}, err
	}
	sources, err := register.Load()
	if err != nil {
		return Bundle{}, err
	}
	links, err := adopt.Links()
	if err != nil {
		return Bundle{}, err
	}
	entries, err := fs.ReadDir(fsys, "skills")
	if err != nil {
		return Bundle{}, err
	}
	var managed []adopt.Link
	for _, entry := range entries {
		name, folder := entry.Name(), data+"/"+entry.Name()
		content, err := fs.ReadFile(fsys, "skills/"+name+"/SKILL.md")
		if err != nil {
			return Bundle{}, err
		}
		if in, ok := ensure.InSource(folder+"/SKILL.md", sources); ok {
			b.Failures = append(b.Failures, Failure{name, folder + " lies inside source " + in})
			continue
		}
		if linked(folder) || linked(folder+"/SKILL.md") {
			if !isSkill(folder) {
				b.Failures = append(b.Failures, Failure{name, "a link is in place of nutshell's copy in " + folder + ", and it leads to no SKILL.md"})
				continue
			}
			b.Kept = append(b.Kept, Kept{name, folder, "a link is in place of nutshell's copy; left alone"})
		} else if old, err := os.ReadFile(folder + "/SKILL.md"); err != nil || !bytes.Equal(old, content) {
			if !dryRun {
				if err := write(folder, content); err != nil {
					b.Failures = append(b.Failures, Failure{name, err.Error()})
					continue
				}
			}
			b.Changes = append(b.Changes, Change{name, folder, "write", "", ""})
		}
		for _, f := range folders {
			link, dest := home+"/"+f+"/"+name, "~/"+f+"/"+name
			if in, ok := ensure.InSource(link, sources); ok {
				b.Failures = append(b.Failures, Failure{name, dest + " lies inside source " + in})
				continue
			}
			info, err := os.Lstat(link)
			current, _ := os.Readlink(link)
			stale := slices.ContainsFunc(links, func(l adopt.Link) bool {
				return l.Path == link && l.Source == BundledSource && l.Target == current && current != folder
			})
			if err == nil && current != folder && !stale {
				b.Kept = append(b.Kept, Kept{name, dest, ensure.Describe(link, info) + " is in place and is not nutshell's; left alone"})
				continue
			}
			r := ensure.Link(link, folder, stale, dryRun)
			switch {
			case r.Err != nil:
				b.Failures = append(b.Failures, Failure{name, dest + ": " + r.Err.Error()})
				continue
			case stale:
				b.Changes = append(b.Changes, Change{name, dest, "relink", folder, r.Backup})
			case r.Action != "":
				b.Changes = append(b.Changes, Change{name, dest, r.Action, folder, ""})
			}
			managed = append(managed, adopt.Link{Path: link, Target: folder, Source: BundledSource})
		}
	}
	if !dryRun && len(managed) > 0 {
		if err := adopt.Record(managed); err != nil {
			b.Failures = append(b.Failures, Failure{Message: "the links are in place, but recording them as managed failed: " + err.Error()})
		}
	}
	switch {
	case len(b.Failures) > 0:
		b.Status = "failed"
	case len(b.Changes) > 0:
		b.Status = "changed"
	default:
		b.Status = "unchanged"
	}
	return b, nil
}

// linked reports whether path is a link.
func linked(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode()&fs.ModeSymlink != 0
}

func write(folder string, content []byte) error {
	if err := os.MkdirAll(folder, 0755); err != nil {
		return err
	}
	return os.WriteFile(folder+"/SKILL.md", content, 0644)
}
