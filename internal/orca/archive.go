package orca

import (
	"cmp"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Boy1ngChen/nutshell/internal/bot"
	"github.com/Boy1ngChen/nutshell/internal/ensure"
)

// archive writes, once per home, the closed items of each bot whose home
// Orca made into <home>/memory/orca-closed-items-<old bot id>.md, one line
// each; after that the file is the bot's own. The old id keeps apart the
// archive an earlier move wrote, which comes with the carried memory. It
// needs no Orca.
func (m *mover) archive() {
	home, err := ensure.Home()
	if err != nil {
		m.o.Failures = append(m.o.Failures, bot.Failure{Message: err.Error()})
		return
	}
	for _, b := range m.s.Bots {
		var lines []string
		for _, c := range m.s.ClosedItems {
			if c.Bot == b.Name {
				lines = append(lines, "#"+strconv.Itoa(c.Number)+" "+cmp.Or(text(c.Title), "(title withheld)")+
					" ("+c.Status+", closed "+time.UnixMilli(c.ClosedAt).Format(time.DateOnly)+")\n")
			}
		}
		if _, ok := made(b); !ok || len(lines) == 0 || m.record(b).Archived ||
			slices.ContainsFunc(m.o.Failures, func(f bot.Failure) bool { return f.Bot == b.Name }) {
			continue
		}
		name := "orca-closed-items.md"
		if i := slices.IndexFunc(m.s.OrcaBots, func(o OrcaBot) bool { return o.Name == b.Name }); i >= 0 && m.s.OrcaBots[i].OldID != "" {
			name = "orca-closed-items-" + m.s.OrcaBots[i].OldID + ".md"
		}
		m.write(b, home+"/"+strings.TrimPrefix(b.Home, "~/")+"/memory/"+name, strings.Join(lines, ""))
	}
}

// write puts the archive in place: a missing file is written, the same file
// left, a different one a conflict unless replace backs it up first.
func (m *mover) write(b bot.Bot, path, archive string) {
	fail := func(message string) { m.o.Failures = append(m.o.Failures, bot.Failure{Bot: b.Name, Message: message}) }
	c := bot.Change{Bot: b.Name, Path: path, Action: "create"}
	have, err := os.ReadFile(path)
	switch {
	case err == nil && string(have) == archive:
		c.Action = ""
	case err == nil && !m.replace:
		m.o.Conflicts = append(m.o.Conflicts, bot.Conflict{Bot: b.Name, Path: path, Reason: "a different file is in place; use --replace to move it to a backup"})
		return
	case err == nil:
		c.Action = "replace"
	case !errors.Is(err, fs.ErrNotExist):
		fail(err.Error())
		return
	}
	if m.dryRun {
		if c.Action != "" {
			m.o.Changes = append(m.o.Changes, c)
		}
		return
	}
	if c.Action == "replace" {
		if c.Backup, err = ensure.Backup(path, false); err != nil {
			fail("nothing changed for " + path + ", the backup failed: " + err.Error())
			return
		}
	}
	if c.Action != "" {
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			fail(err.Error())
			return
		}
		if err := os.WriteFile(path, []byte(archive), 0644); err != nil {
			fail(err.Error())
			return
		}
		m.o.Changes = append(m.o.Changes, c)
	}
	m.record(b).Archived = true
	m.save(b.Name)
}
