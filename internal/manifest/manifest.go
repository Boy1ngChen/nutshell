package manifest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"

	"github.com/Boy1ngChen/nutshell/internal/card"
	"github.com/Boy1ngChen/nutshell/internal/plugin"
	"github.com/Boy1ngChen/nutshell/internal/register"
	"github.com/Boy1ngChen/nutshell/internal/repo"
	"github.com/Boy1ngChen/nutshell/internal/secret"
	"github.com/Boy1ngChen/nutshell/internal/setting"
)

// Manifest is nutshell.json: the sections in the order export suggests.
type Manifest struct {
	Nutshell int       `json:"nutshell"`
	Sections []Section `json:"sections"`
}

// Section is one built-in tool's part.
type Section struct {
	Tool    string          `json:"tool"`
	Section json.RawMessage `json:"section"`
}

// ErrInvalid marks a manifest that cannot be read as one.
var ErrInvalid = errors.New("invalid manifest")

// Load reads the manifest at path: version 1, each tool once, built-in
// tools only. A section of the user's own tool is refused by name: such a
// tool is rebuilt from its rebuild note, not carried.
func Load(path string) (Manifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Manifest{}, err
	}
	var tools struct{ Sections []struct{ Tool string } }
	if json.Unmarshal(data, &tools) == nil {
		for _, s := range tools.Sections {
			_, builtin := Builtin(s.Tool)
			switch {
			case s.Tool == "" || builtin:
			case slices.ContainsFunc(card.Builtins(), func(c card.Card) bool { return c.Name == s.Tool }):
				return Manifest{}, fmt.Errorf("%w: %s is built in but keeps no manifest section", ErrInvalid, s.Tool)
			default:
				return Manifest{}, fmt.Errorf("%w: %s is not a nutshell tool, and a manifest carries only nutshell's own; "+
					"write a rebuild note for %s instead (nutshell rebuild note) and remove its section", ErrInvalid, s.Tool, s.Tool)
			}
		}
	}
	var m Manifest
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&m); err != nil || decoder.Decode(&struct{}{}) != io.EOF {
		return Manifest{}, fmt.Errorf("%w: %s is not one manifest object", ErrInvalid, path)
	}
	if m.Nutshell != 1 || m.Sections == nil {
		return Manifest{}, fmt.Errorf(`%w: %s needs "nutshell": 1 and "sections"`, ErrInvalid, path)
	}
	for i, s := range m.Sections {
		switch {
		case s.Tool == "" || len(s.Section) == 0 || string(s.Section) == "null":
			return Manifest{}, fmt.Errorf("%w: section %d needs a tool and a section", ErrInvalid, i+1)
		case slices.IndexFunc(m.Sections, func(o Section) bool { return o.Tool == s.Tool }) != i:
			return Manifest{}, fmt.Errorf("%w: %s has more than one section", ErrInvalid, s.Tool)
		}
	}
	return m, nil
}

// Builtin returns the card of a built-in tool that has a section.
func Builtin(tool string) (card.Card, bool) {
	for _, c := range card.Builtins() {
		if c.Name == tool && c.Level == 2 {
			return c, true
		}
	}
	return card.Card{}, false
}

// Deps returns what s waits for: the needs on its tool's card and the
// programs the section itself requires.
func Deps(s Section) (needs, requires []string) {
	c, _ := Builtin(s.Tool)
	return c.Needs, builtinRequires(s)
}

// builtinRequires asks the tool which programs this section needs; a
// section the tool cannot read needs none here, and its dry run fails.
func builtinRequires(s Section) []string {
	switch s.Tool {
	case "register":
		var r register.Section
		if json.Unmarshal(s.Section, &r) == nil {
			return register.Requires(r)
		}
	case "setting":
		var r setting.Section
		if json.Unmarshal(s.Section, &r) == nil {
			return setting.Requires(r)
		}
	case "plugin":
		var r plugin.Section
		if json.Unmarshal(s.Section, &r) == nil {
			return plugin.Requires(r)
		}
	case "repo":
		var r repo.Section
		if json.Unmarshal(s.Section, &r) == nil {
			return repo.Requires(r)
		}
	case "secret":
		var r secret.Section
		if json.Unmarshal(s.Section, &r) == nil {
			return secret.Requires(r)
		}
	}
	return []string{}
}

// Programs is what the need section installs: the programs it names and
// every program another section requires, so trimming a section trims them.
func Programs(m Manifest) ([]string, error) {
	programs := []string{}
	for _, s := range m.Sections {
		if s.Tool == "need" {
			var n struct {
				Programs []string `json:"programs"`
			}
			if json.Unmarshal(s.Section, &n) != nil || n.Programs == nil {
				return nil, fmt.Errorf(`%w: the need section is not {"programs": [...]}`, ErrInvalid)
			}
			programs = append(programs, n.Programs...)
			continue
		}
		_, requires := Deps(s)
		programs = append(programs, requires...)
	}
	slices.Sort(programs)
	return slices.Compact(programs), nil
}

// Order sorts sections by needs, a stable topological sort with ties by
// name, need first and register second. Needs that are not in the manifest,
// and needs in a cycle, do not hold a section back.
func Order(sections []Section) []Section {
	rank := func(s Section) string {
		switch s.Tool {
		case "need":
			return "0"
		case "register":
			return "1"
		}
		return "2" + s.Tool
	}
	left := slices.SortedFunc(slices.Values(sections), func(a, b Section) int {
		return bytes.Compare([]byte(rank(a)), []byte(rank(b)))
	})
	var ordered []Section
	for len(left) > 0 {
		next := 0
		for i, s := range left {
			needs, _ := Deps(s)
			if !slices.ContainsFunc(left, func(o Section) bool { return o.Tool != s.Tool && slices.Contains(needs, o.Tool) }) {
				next = i
				break
			}
		}
		ordered = append(ordered, left[next])
		left = slices.Delete(left, next, next+1)
	}
	return ordered
}
