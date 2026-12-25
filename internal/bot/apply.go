package bot

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Boy1ngChen/nutshell/internal/adopt"
	"github.com/Boy1ngChen/nutshell/internal/credfile"
	"github.com/Boy1ngChen/nutshell/internal/ensure"
	"github.com/Boy1ngChen/nutshell/internal/register"
)

// Outcome is apply's report. Status is derived from the lists.
type Outcome struct {
	Status         string         `json:"status"`
	Changes        []Change       `json:"changes"`
	Pending        []Pending      `json:"pending"`
	Conflicts      []Conflict     `json:"conflicts"`
	Failures       []Failure      `json:"failures"`
	BlockedBy      []string       `json:"blocked_by"`
	WithheldFiles  []Withheld     `json:"withheld_files"`
	SkippedEntries []SkippedEntry `json:"skipped_entries"`
}

type Change struct {
	Bot    string `json:"bot"`
	Path   string `json:"path"`
	Action string `json:"action"`
	Backup string `json:"backup,omitempty"`
}

// Pending is the step inside Orca: the agent creates the bot there and marks
// it with nutshell done.
type Pending struct {
	ID     string `json:"id"`
	Need   string `json:"need"`
	Manual bool   `json:"manual"`
}

type Conflict struct {
	Bot    string `json:"bot"`
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

type Failure struct {
	Bot     string `json:"bot,omitempty"`
	Message string `json:"message"`
}

// Withheld is a credential file in the carried folder that was not copied.
type Withheld struct {
	Bot  string `json:"bot"`
	Path string `json:"path"`
}

// SkippedEntry is an entry in the carried folder that is neither a regular
// file nor a folder, so it was not copied.
type SkippedEntry struct {
	Bot    string `json:"bot"`
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// Owns reports whether the place rel, relative to HOME, is a bot's SOUL.md:
// in a folder of ~/.orca/bots, or in a home orca.json records. An orca.json
// that cannot be read claims no home elsewhere; orca apply reports its
// error.
func Owns(rel string) bool {
	parts := strings.Split(rel, "/")
	if len(parts) == 4 && parts[0] == ".orca" && parts[1] == "bots" && parts[3] == "SOUL.md" {
		return true
	}
	records, err := LoadRecords()
	return err == nil && slices.ContainsFunc(records.Bots, func(r Record) bool { return strings.TrimPrefix(r.Home, "~/")+"/SOUL.md" == rel })
}

// Check reports a section that cannot be applied anywhere: a name register
// would refuse, a name listed twice, or a soul without a source and a
// relative path inside it.
func (s Section) Check() error {
	for i, b := range s.Bots {
		switch {
		case !register.ValidName(b.Name):
			return fmt.Errorf("bot %d: the name is not letters, digits, '.', '_' or '-', starting with a letter or digit", i+1)
		case slices.IndexFunc(s.Bots, func(o Bot) bool { return o.Name == b.Name }) != i:
			return errors.New(b.Name + " is listed twice")
		case b.Soul != nil && (b.Soul.Source == "" || b.Soul.Path == "" || filepath.IsAbs(b.Soul.Path) || !filepath.IsLocal(b.Soul.Path)):
			return errors.New(b.Name + ": soul needs a source and a relative path inside it")
		}
	}
	return nil
}

// applier holds what one apply knows about the machine.
type applier struct {
	o               *Outcome
	home, root      string
	sources         []register.Source
	records         *Records
	replace, dryRun bool
	managed         []adopt.Link
}

// Apply restores each bot's home: SOUL.md linked to its source file, and,
// once per machine, memory, skills and tools copied from
// <root>/bots/<name>/. A bot that fails a check writes nothing; the others
// go on. Package orca reports the bot's own Orca entries. A dry run
// reports the same and writes nothing. Nothing here runs Orca or writes
// Orca's files.
func Apply(s Section, replace, dryRun bool) (Outcome, error) {
	o := Outcome{Changes: []Change{}, Pending: []Pending{}, Conflicts: []Conflict{}, Failures: []Failure{}, BlockedBy: []string{},
		WithheldFiles: []Withheld{}, SkippedEntries: []SkippedEntry{}}
	if len(s.Bots) == 0 {
		o.Status = o.Derive()
		return o, nil
	}
	a := applier{o: &o, replace: replace, dryRun: dryRun}
	var err error
	if a.home, err = ensure.Home(); err != nil {
		return Outcome{}, err
	}
	if a.sources, err = register.Load(); err != nil {
		return Outcome{}, err
	}
	if slices.ContainsFunc(s.Bots, func(b Bot) bool { return b.Soul != nil && a.source(b.Soul.Source) < 0 }) {
		o.BlockedBy = append(o.BlockedBy, "register")
		o.Status = o.Derive()
		return o, nil
	}
	if a.root, _, err = register.Root("", false); err != nil {
		return Outcome{}, err
	}
	if a.records, err = LoadRecords(); err != nil {
		return Outcome{}, err
	}
	for _, b := range s.Bots {
		a.apply(b)
	}
	if !dryRun && len(a.managed) > 0 {
		if err := adopt.Record(a.managed); err != nil {
			o.Failures = append(o.Failures, Failure{Message: "the links are in place, but recording them as managed failed: " + err.Error()})
		}
	}
	o.Status = o.Derive()
	return o, nil
}

func (a *applier) source(name string) int {
	return slices.IndexFunc(a.sources, func(r register.Source) bool { return r.Name == name })
}

// apply checks one bot, then links its SOUL.md and copies its carried files.
func (a *applier) apply(b Bot) {
	failures := len(a.o.Failures)
	fail := func(message string) { a.o.Failures = append(a.o.Failures, Failure{b.Name, message}) }
	if dest, ok := ensure.Dest(b.Home); !ok || dest != b.Home {
		fail("home " + b.Home + " is not a clean path inside HOME written ~/...")
		return
	}
	dir := a.home + "/" + strings.TrimPrefix(b.Home, "~/")
	if name, ok := ensure.InSource(dir+"/SOUL.md", a.sources); ok {
		fail("home " + b.Home + " lies inside source " + name)
		return
	}
	// Orca makes the home when the owner creates the bot, in another folder
	// if one of that name is there, so nothing is put in before it did.
	var made struct {
		Name string `json:"name"`
	}
	data, err := os.ReadFile(dir + "/bot.json")
	switch {
	case errors.Is(err, fs.ErrNotExist):
		a.o.Pending = append(a.o.Pending, Pending{"orca:bot:" + b.Name, "create the bot " + b.Name + " in Orca (Bots, +, New bot, Start from scratch) with the purpose " +
			a.purpose(b) + ", then run nutshell orca apply again; Orca makes its home at " + b.Home +
			", or, if a folder of that name is already there, in another folder: then set this bot's home in the manifest to that folder", false})
		return
	case err != nil || json.Unmarshal(data, &made) != nil:
		fail(b.Home + "/bot.json cannot be read as Orca's bot file")
		return
	case made.Name != b.Name:
		fail(b.Home + " is the home of the Orca bot " + made.Name + ", not " + b.Name)
		return
	}
	i := slices.IndexFunc(a.records.Bots, func(r Record) bool { return r.Name == b.Name })
	copying := (b.Memory || b.Skills || b.Tools) && !(i >= 0 && a.records.Bots[i].Home == b.Home && a.records.Bots[i].Restored)
	folder := a.root + "/bots/" + b.Name
	// A carried entry that is a link would be listed, not walked, and the bot
	// marked restored with nothing copied.
	for _, name := range carriedNames {
		info, err := os.Lstat(folder + "/" + name)
		if !copying || !b.wants(name) || err != nil {
			continue
		}
		want, ok := "a folder", info.IsDir()
		if name == "MEMORY.md" {
			want, ok = "a file", info.Mode().IsRegular()
		}
		if !ok {
			fail(folder + "/" + name + " is " + ensure.Describe(folder+"/"+name, info) + ", not " + want + "; unpack the move package first, or copy them there")
			return
		}
	}
	if copying && b.Memory && !exists(folder+"/MEMORY.md") && !exists(folder+"/memory") {
		fail("no carried memory at " + folder + ": expected " + folder + "/MEMORY.md or memory/; unpack the move package first, or copy them there")
		return
	}
	for _, name := range []string{"skills", "tools"} {
		if copying && b.wants(name) && !exists(folder+"/"+name) {
			fail("no carried " + name + " at " + folder + ": expected " + folder + "/" + name + "/; unpack the move package first, or copy them there")
			return
		}
	}
	link, target := dir+"/SOUL.md", ""
	if b.Soul != nil {
		src := a.sources[a.source(b.Soul.Source)]
		target = src.Path + "/" + filepath.Clean(b.Soul.Path)
		info, err := os.Stat(target)
		_, inside := ensure.Inside(src, target)
		switch {
		case src.Kind != "content":
			fail(b.Soul.Source + " is a tools source, not a content source")
		case err != nil || !info.Mode().IsRegular():
			fail("source " + b.Soul.Source + " has no file " + b.Soul.Path)
		case !inside:
			fail(b.Soul.Path + " leads outside source " + b.Soul.Source)
		case ensure.Through(target, link):
			fail("the source file " + b.Soul.Path + " is reached through " + b.Home + "/SOUL.md")
		}
		if len(a.o.Failures) > failures {
			return
		}
	}
	if b.Soul != nil {
		r := ensure.Link(link, target, a.replace, a.dryRun)
		switch {
		case r.Err != nil:
			fail(r.Err.Error())
		case r.Conflict != "":
			a.o.Conflicts = append(a.o.Conflicts, Conflict{b.Name, link, r.Conflict + " is in place; use --replace to move it to a backup"})
		case r.Action != "":
			a.o.Changes = append(a.o.Changes, Change{b.Name, link, r.Action, r.Backup})
		}
		if r.Right() && !a.dryRun {
			a.managed = append(a.managed, adopt.Link{Path: link, Target: target, Source: b.Soul.Source})
			a.keep(b, false)
		}
	}
	if !copying {
		return
	}
	if !a.dryRun {
		a.keep(b, false)
	}
	conflicts, failures := len(a.o.Conflicts), len(a.o.Failures)
	if err := Carried(b, folder, func(rel string, d fs.DirEntry) { a.copy(b.Name, folder, dir, rel, d) }); err != nil {
		fail(err.Error())
	}
	if !a.dryRun && len(a.o.Conflicts) == conflicts && len(a.o.Failures) == failures {
		a.keep(b, true)
	}
}

// purpose is the first line of the bot's soul in its source that is not a
// heading (Orca's SOUL.md starts with "# <name>"), quoted, for the owner to
// give Orca when creating the bot; only a regular file inside its source
// is read, as for the link.
func (a *applier) purpose(b Bot) string {
	if b.Soul == nil {
		return "of your choice (no SOUL.md is carried)"
	}
	src := a.sources[a.source(b.Soul.Source)]
	target := src.Path + "/" + filepath.Clean(b.Soul.Path)
	info, err := os.Stat(target)
	if _, inside := ensure.Inside(src, target); inside && err == nil && info.Mode().IsRegular() {
		data, _ := os.ReadFile(target)
		for _, line := range strings.Split(string(data), "\n") {
			if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
				return `"` + line + `"`
			}
		}
	}
	return "of your choice"
}

// wants reports whether the section asks for the carried entry name.
func (b Bot) wants(name string) bool {
	switch name {
	case "skills":
		return b.Skills
	case "tools":
		return b.Tools
	}
	return b.Memory
}

// copy puts one entry of the carried folder into the home: a missing file is
// copied, the same file left, a different entry a conflict unless replace
// moves it to a backup first.
func (a *applier) copy(bot, carried, dir, rel string, d fs.DirEntry) {
	switch {
	case d.IsDir():
		return
	case !d.Type().IsRegular():
		a.o.SkippedEntries = append(a.o.SkippedEntries, SkippedEntry{bot, rel, "not a regular file or folder"})
		return
	case credfile.Match(rel):
		a.o.WithheldFiles = append(a.o.WithheldFiles, Withheld{bot, rel})
		return
	}
	from, to := carried+"/"+rel, dir+"/"+rel
	data, err := os.ReadFile(from)
	if err != nil {
		a.o.Failures = append(a.o.Failures, Failure{bot, err.Error()})
		return
	}
	info, err := os.Lstat(to)
	c := Change{bot, to, "copy", ""}
	switch {
	case err == nil && info.Mode().IsRegular() && same(to, data):
		return
	case err == nil && !a.replace:
		what := ensure.Describe(to, info)
		if info.Mode().IsRegular() {
			what = "a different file"
		}
		a.o.Conflicts = append(a.o.Conflicts, Conflict{bot, to, what + " is in place; use --replace to move it to a backup"})
		return
	case err == nil:
		c.Action = "replace"
	case !errors.Is(err, fs.ErrNotExist):
		a.o.Failures = append(a.o.Failures, Failure{bot, err.Error()})
		return
	}
	if a.dryRun {
		a.o.Changes = append(a.o.Changes, c)
		return
	}
	if c.Action == "replace" {
		if c.Backup, err = ensure.Backup(to, info.IsDir()); err != nil {
			a.o.Failures = append(a.o.Failures, Failure{bot, "nothing changed for " + to + ", the backup failed: " + err.Error()})
			return
		}
	}
	mode := fs.FileMode(0644)
	if src, _ := d.Info(); src != nil && src.Mode()&0111 != 0 {
		mode = 0755
	}
	err = os.MkdirAll(filepath.Dir(to), 0755)
	if err == nil {
		err = os.WriteFile(to, data, mode)
	}
	if err == nil {
		err = os.Chmod(to, mode)
	}
	if err != nil {
		a.o.Failures = append(a.o.Failures, Failure{bot, err.Error()})
		return
	}
	a.o.Changes = append(a.o.Changes, c)
}

func same(path string, data []byte) bool {
	have, err := os.ReadFile(path)
	return err == nil && bytes.Equal(have, data)
}

// keep records the bot in orca.json; a record for another home starts over
// on what was put into the home (restored, archived) and keeps what Orca
// said, and restored, once set for a home, stays set.
func (a *applier) keep(b Bot, restored bool) {
	i := slices.IndexFunc(a.records.Bots, func(r Record) bool { return r.Name == b.Name })
	switch {
	case i < 0:
		a.records.Bots = append(a.records.Bots, Record{Name: b.Name, Home: b.Home, Restored: restored})
	case a.records.Bots[i].Home != b.Home:
		r := &a.records.Bots[i]
		r.Home, r.Restored, r.Archived = b.Home, restored, false
	default:
		a.records.Bots[i].Restored = a.records.Bots[i].Restored || restored
	}
	if err := a.records.Save(); err != nil {
		a.o.Failures = append(a.o.Failures, Failure{b.Name, "the files are in place, but recording the bot failed: " + err.Error()})
	}
}

// Derive is the status the outcome's lists give.
func (o Outcome) Derive() string {
	switch {
	case len(o.Failures) > 0:
		return "failed"
	case len(o.BlockedBy) > 0:
		return "blocked"
	case len(o.Conflicts) > 0:
		return "conflict"
	case len(o.Pending) > 0:
		return "pending"
	case len(o.Changes) > 0:
		return "changed"
	}
	return "unchanged"
}
