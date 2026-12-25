package rebuild

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Boy1ngChen/nutshell/internal/credfile"
	"github.com/Boy1ngChen/nutshell/internal/ensure"
	"github.com/Boy1ngChen/nutshell/internal/register"
)

// Headings are a note's five parts, in the order a note must have them.
var Headings = []string{"What the user wants", "Purpose", "End-to-end behaviour", "How to verify", "What a rewrite cannot recover"}

// Candidate is something on this machine that may need rebuilding, found by
// its name and place only.
type Candidate struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	Location   string `json:"location"`
	LinkTarget string `json:"link_target,omitempty"`
	State      string `json:"state"`
	Note       string `json:"note,omitempty"`
	Reason     string `json:"reason,omitempty"`
}

// Section is the rebuild part of the manifest.
type Section struct {
	Notes   []Note    `json:"notes"`
	Skips   []Skip    `json:"skips"`
	Missing []Missing `json:"missing"`
}

type Note struct {
	Name   string   `json:"name"`
	Covers []string `json:"covers"`
	Text   string   `json:"text"`
}

// Skip marks a candidate the agent decided not to carry, with why.
type Skip struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

// Missing is a candidate that has neither a note nor a skip mark.
type Missing struct {
	ID       string `json:"id"`
	Location string `json:"location"`
}

// Outcome is apply's report: one manual pending entry per note and per
// missing candidate.
type Outcome struct {
	Status    string    `json:"status"`
	Changes   []any     `json:"changes"`
	Pending   []Pending `json:"pending"`
	Conflicts []any     `json:"conflicts"`
	Failures  []any     `json:"failures"`
	BlockedBy []string  `json:"blocked_by"`
}

type Pending struct {
	ID     string `json:"id"`
	Need   string `json:"need"`
	Manual bool   `json:"manual"`
}

// unitSuffixes are the file name endings of systemd units.
var unitSuffixes = []string{".service", ".socket", ".timer", ".path", ".target", ".mount", ".automount", ".swap", ".slice", ".scope", ".device"}

// Scan lists the candidates with their state: noted when a note covers
// one, skipped when it is marked, else missing.
func Scan() ([]Candidate, error) {
	found, err := candidates()
	if err != nil {
		return nil, err
	}
	idx, err := loadIndex()
	if err != nil {
		return nil, err
	}
	for i, c := range found {
		found[i].State = "missing"
		if n := slices.IndexFunc(idx.Notes, func(n indexNote) bool { return slices.Contains(n.Covers, c.ID) }); n >= 0 {
			found[i].State, found[i].Note = "noted", idx.Notes[n].Name
		} else if s := slices.IndexFunc(idx.Skips, func(s Skip) bool { return s.ID == c.ID }); s >= 0 {
			found[i].State, found[i].Reason = "skipped", idx.Skips[s].Reason
		}
	}
	return found, nil
}

// candidates reads directory listings and link targets, never a file's
// content; the crontab's lines are only counted.
func candidates() ([]Candidate, error) {
	home, err := ensure.Home()
	if err != nil {
		return nil, err
	}
	found := []Candidate{}
	add := func(kind, id, path, target string) {
		found = append(found, Candidate{ID: kind + ":" + id, Kind: kind, Location: tilde(home, path), LinkTarget: target})
	}
	units := home + "/.config/systemd/user"
	entries := list(units)
	for _, e := range entries {
		path := units + "/" + e.Name()
		if !slices.ContainsFunc(unitSuffixes, func(s string) bool { return strings.HasSuffix(e.Name(), s) }) || e.IsDir() {
			continue
		}
		target := ""
		if e.Type()&fs.ModeSymlink != 0 {
			to := linkTarget(path)
			if filepath.Dir(to) == units {
				continue // an alias of a unit in the same folder
			}
			target = tilde(home, to)
		}
		add("systemd-user", e.Name(), path, target)
	}
	for _, e := range entries {
		unit, ok := strings.CutSuffix(e.Name(), ".d")
		if !ok || !e.IsDir() {
			continue
		}
		for _, d := range list(units + "/" + e.Name()) {
			if strings.HasSuffix(d.Name(), ".conf") {
				add("systemd-dropin", unit+"/"+d.Name(), units+"/"+e.Name()+"/"+d.Name(), "")
			}
		}
	}
	for _, e := range list(home + "/Library/LaunchAgents") {
		if strings.HasSuffix(e.Name(), ".plist") {
			add("launchd", e.Name(), home+"/Library/LaunchAgents/"+e.Name(), "")
		}
	}
	sources, err := register.Load()
	if err != nil {
		return nil, err
	}
	for _, s := range sources {
		if s.Kind == "tools" {
			add("tool-source", s.Name, s.Path, "")
		}
	}
	for _, e := range list(home + "/.local/bin") {
		path, target := home+"/.local/bin/"+e.Name(), ""
		if e.Type()&fs.ModeSymlink != 0 {
			target = tilde(home, linkTarget(path))
		}
		add("local-bin", e.Name(), path, target)
	}
	if crontabJobs() {
		found = append(found, Candidate{ID: "crontab:user", Kind: "crontab", Location: "crontab -l"})
	}
	for _, e := range list(home + "/.config/autostart") {
		if strings.HasSuffix(e.Name(), ".desktop") {
			add("autostart", e.Name(), home+"/.config/autostart/"+e.Name(), "")
		}
	}
	return found, nil
}

// list is a folder's entries by name, or none when it cannot be read.
func list(dir string) []os.DirEntry {
	entries, _ := os.ReadDir(dir)
	return entries
}

// linkTarget is where the link at path points, as an absolute path.
func linkTarget(path string) string {
	to, _ := os.Readlink(path)
	if !filepath.IsAbs(to) {
		to = filepath.Join(filepath.Dir(path), to)
	}
	return filepath.Clean(to)
}

// tilde writes path as ~/... when it lies in home.
func tilde(home, path string) string {
	if rel, err := filepath.Rel(home, path); err == nil && filepath.IsLocal(rel) {
		return "~/" + rel
	}
	return path
}

// crontabJobs reports whether the user's crontab has a line that is not a
// comment. The lines are counted here and never kept.
func crontabJobs() bool {
	path, err := exec.LookPath("crontab")
	if err != nil {
		return false
	}
	out, err := exec.Command(path, "-l").Output()
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(out), "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			return true
		}
	}
	return false
}

// index is rebuild.json: each note's covered ids, and the skip marks. The
// notes' text lives next to it, one <name>.md each.
type index struct {
	Notes []indexNote `json:"notes"`
	Skips []Skip      `json:"skips"`
}

type indexNote struct {
	Name   string   `json:"name"`
	Covers []string `json:"covers"`
}

func dir() (string, error) {
	return register.StateFile("rebuild")
}

func loadIndex() (index, error) {
	idx := index{Notes: []indexNote{}, Skips: []Skip{}}
	d, err := dir()
	if err != nil {
		return idx, err
	}
	data, err := os.ReadFile(d + "/rebuild.json")
	if errors.Is(err, fs.ErrNotExist) {
		return idx, nil
	}
	if err == nil && json.Unmarshal(data, &idx) != nil {
		err = errors.New(d + `/rebuild.json is not {"notes": [...], "skips": [...]}`)
	}
	return idx, err
}

func saveIndex(idx index) error {
	d, err := dir()
	if err != nil {
		return err
	}
	slices.SortFunc(idx.Notes, func(a, b indexNote) int { return strings.Compare(a.Name, b.Name) })
	slices.SortFunc(idx.Skips, func(a, b Skip) int { return strings.Compare(a.ID, b.ID) })
	return register.SaveJSON(d+"/rebuild.json", idx)
}

// CheckShape reports a note whose headings are not the five parts, once
// each, in order, each followed by text. Text before the first heading,
// ### sub-headings and fenced code are allowed.
func CheckShape(text string) error {
	var found []string
	hasText := map[int]bool{}
	fence := "" // the marker that opened the current fenced block
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		for _, marker := range []string{"```", "~~~"} {
			switch {
			case fence == "" && strings.HasPrefix(trimmed, marker):
				fence = marker
			case fence == marker && strings.HasPrefix(trimmed, marker):
				fence = ""
			}
		}
		if title, ok := strings.CutPrefix(line, "## "); ok && fence == "" {
			title = strings.TrimSpace(title)
			if !slices.Contains(Headings, title) {
				return fmt.Errorf("## %s is not one of the five headings; put it under the part it concerns, as text or a ### sub-heading", title)
			}
			found = append(found, title)
			continue
		}
		if trimmed != "" && len(found) > 0 {
			hasText[len(found)-1] = true
		}
	}
	order := strings.Join(Headings, ", ")
	for _, h := range Headings {
		switch n := len(slices.DeleteFunc(slices.Clone(found), func(f string) bool { return f != h })); {
		case n == 0:
			return fmt.Errorf("the note has no ## %s; it needs the five headings %s, once each, in that order", h, order)
		case n > 1:
			return fmt.Errorf("## %s appears twice; each heading appears once", h)
		}
	}
	for i, h := range Headings {
		if found[i] != h {
			return fmt.Errorf("## %s is out of order; the headings must be %s, in that order", found[i], order)
		}
		if !hasText[i] {
			return fmt.Errorf("## %s has no text under it; write the part, or none", h)
		}
	}
	return nil
}

// NoteResult is what storing a note reports besides whether it changed.
type NoteResult struct {
	Changed            bool
	NotSeen            []string
	MayHoldCredentials []int
}

// SaveNote stores a valid note under name, covering ids; the same text and
// ids again change nothing. Covered ids scan does not see, and lines with
// credential words, are reported, not refused.
func SaveNote(name string, covers []string, text string) (NoteResult, error) {
	if !register.ValidName(name) {
		return NoteResult{}, fmt.Errorf("%w: a note name is letters, digits, '.', '_' or '-', starting with a letter or digit", register.ErrInvalid)
	}
	if len(covers) == 0 {
		return NoteResult{}, fmt.Errorf("%w: name the candidates the note covers with --covers <id>", register.ErrInvalid)
	}
	if err := CheckShape(text); err != nil {
		return NoteResult{}, fmt.Errorf("%w: %v", register.ErrInvalid, err)
	}
	covers = slices.Compact(slices.Sorted(slices.Values(covers)))
	r := NoteResult{NotSeen: []string{}, MayHoldCredentials: []int{}}
	for i, line := range strings.Split(text, "\n") {
		if credfile.Text(line) {
			r.MayHoldCredentials = append(r.MayHoldCredentials, i+1)
		}
	}
	seen, err := candidates()
	if err != nil {
		return NoteResult{}, err
	}
	for _, id := range covers {
		if !slices.ContainsFunc(seen, func(c Candidate) bool { return c.ID == id }) {
			r.NotSeen = append(r.NotSeen, id)
		}
	}
	idx, err := loadIndex()
	if err != nil {
		return NoteResult{}, err
	}
	d, _ := dir()
	file := d + "/" + name + ".md"
	old, _ := os.ReadFile(file)
	if j := slices.IndexFunc(idx.Notes, func(n indexNote) bool { return n.Name != name && strings.EqualFold(n.Name, name) }); j >= 0 {
		return NoteResult{}, fmt.Errorf("%w: a note called %s exists; names that differ only in case would share one file on macOS", register.ErrInvalid, idx.Notes[j].Name)
	}
	i := slices.IndexFunc(idx.Notes, func(n indexNote) bool { return n.Name == name })
	if i >= 0 && bytes.Equal(old, []byte(text)) && slices.Equal(idx.Notes[i].Covers, covers) {
		return r, nil
	}
	if err := os.MkdirAll(d, 0700); err != nil {
		return NoteResult{}, err
	}
	if err := os.WriteFile(file, []byte(text), 0600); err != nil {
		return NoteResult{}, err
	}
	if i >= 0 {
		idx.Notes[i].Covers = covers
	} else {
		idx.Notes = append(idx.Notes, indexNote{name, covers})
	}
	r.Changed = true
	return r, saveIndex(idx)
}

// MarkSkipped marks a candidate as not to carry, with the reason.
func MarkSkipped(id, reason string) (bool, error) {
	if id == "" || strings.TrimSpace(reason) == "" {
		return false, fmt.Errorf("%w: name the candidate and give a reason", register.ErrInvalid)
	}
	idx, err := loadIndex()
	if err != nil {
		return false, err
	}
	i := slices.IndexFunc(idx.Skips, func(s Skip) bool { return s.ID == id })
	switch {
	case i >= 0 && idx.Skips[i].Reason == reason:
		return false, nil
	case i >= 0:
		idx.Skips[i].Reason = reason
	default:
		idx.Skips = append(idx.Skips, Skip{id, reason})
	}
	return true, saveIndex(idx)
}

// Forget removes the note called key and the skip mark on key, whichever
// exist.
func Forget(key string) (bool, error) {
	idx, err := loadIndex()
	if err != nil {
		return false, err
	}
	notes := slices.DeleteFunc(slices.Clone(idx.Notes), func(n indexNote) bool { return n.Name == key })
	skips := slices.DeleteFunc(slices.Clone(idx.Skips), func(s Skip) bool { return s.ID == key })
	if len(notes) == len(idx.Notes) && len(skips) == len(idx.Skips) {
		return false, nil
	}
	if len(notes) != len(idx.Notes) {
		d, _ := dir()
		if err := os.Remove(d + "/" + key + ".md"); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return false, err
		}
	}
	return true, saveIndex(index{notes, skips})
}

// Show returns a stored note's text.
func Show(name string) (string, error) {
	idx, err := loadIndex()
	if err != nil {
		return "", err
	}
	if !slices.ContainsFunc(idx.Notes, func(n indexNote) bool { return n.Name == name }) {
		return "", fmt.Errorf("%w: no rebuild note called %s here; with --manifest <file>, read it from a manifest", register.ErrInvalid, name)
	}
	d, _ := dir()
	data, err := os.ReadFile(d + "/" + name + ".md")
	return string(data), err
}

// Export is the stored notes and skip marks, and every candidate scan sees
// that neither covers.
func Export() (Section, error) {
	found, err := Scan()
	if err != nil {
		return Section{}, err
	}
	idx, err := loadIndex()
	if err != nil {
		return Section{}, err
	}
	s := Section{Notes: []Note{}, Skips: idx.Skips, Missing: []Missing{}}
	for _, n := range idx.Notes {
		text, err := Show(n.Name)
		if err != nil {
			return Section{}, err
		}
		s.Notes = append(s.Notes, Note{n.Name, n.Covers, text})
	}
	for _, c := range found {
		if c.State == "missing" {
			s.Missing = append(s.Missing, Missing{c.ID, c.Location})
		}
	}
	return s, nil
}

// Check reports a section apply cannot read: a note without a name, or a
// note name or missing id listed twice.
func (s Section) Check() error {
	for i, n := range s.Notes {
		if n.Name == "" || slices.IndexFunc(s.Notes, func(o Note) bool { return o.Name == n.Name }) != i {
			return errors.New("every note needs its own name")
		}
	}
	for i, m := range s.Missing {
		if m.ID == "" || slices.IndexFunc(s.Missing, func(o Missing) bool { return o.ID == m.ID }) != i {
			return errors.New("every missing candidate needs its own id")
		}
	}
	return nil
}

// Apply reports one manual pending entry per note and per missing
// candidate; it runs nothing and writes nothing.
func Apply(s Section) Outcome {
	o := Outcome{Changes: []any{}, Pending: []Pending{}, Conflicts: []any{}, Failures: []any{}, BlockedBy: []string{}}
	for _, n := range s.Notes {
		id := "rebuild:" + n.Name
		o.Pending = append(o.Pending, Pending{id, "rebuild " + n.Name + " from its note (nutshell rebuild show " + n.Name +
			" --manifest <file>), confirm it with the note's checks under How to verify, then run nutshell done " + id + " --manifest <file>", true})
	}
	for _, m := range s.Missing {
		id := "rebuild:missing:" + m.ID
		o.Pending = append(o.Pending, Pending{id, "no rebuild note was written for " + m.ID + " at " + m.Location +
			": on the machine that has it, write one (nutshell rebuild note) or mark it skipped (nutshell rebuild skip) and export again; " +
			"elsewhere, ask the user whether and how it should be rebuilt, then run nutshell done " + id + " --manifest <file>", true})
	}
	o.Status = "unchanged"
	if len(o.Pending) > 0 {
		o.Status = "pending"
	}
	return o
}
