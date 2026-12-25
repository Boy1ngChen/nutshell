package orca

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Boy1ngChen/nutshell/internal/bot"
	"github.com/Boy1ngChen/nutshell/internal/ensure"
)

var (
	itemNumber = regexp.MustCompile(`#(\d+)`)
	afterRepo  = regexp.MustCompile(`[\w.-]+/[\w.-]+$`)
	afterWord  = regexp.MustCompile(`(?i)\b(pr|issue)\s*$`)
	worker     = regexp.MustCompile(`\bctx_[A-Za-z0-9_]+`)
	anyHome    = regexp.MustCompile(`(?:~|/[^\s'"]*?)/\.orca/bots/[\w.-]+`)
)

// prompt is an automation's prompt for this machine: each bot home's path
// on the old machine by its path here, and each old open item number by its
// new one, except after a repo name or the words PR and issue. Every
// replacement, and every number or worker id that stays, is a fact; wait
// says which item is added first when a number has no new one yet.
func (m *mover) prompt(a Automation) (prompt string, edits []Fact, wait string) {
	id := "orca:automation:" + a.ID
	prompt = text(a.Prompt)
	prompt, edits = m.homes(prompt, id)
	var out strings.Builder
	last := 0
	for _, at := range itemNumber.FindAllStringSubmatchIndex(prompt, -1) {
		before, number := prompt[:at[0]], prompt[at[2]:at[3]]
		if afterRepo.MatchString(before) || afterWord.MatchString(before) {
			continue
		}
		n, _ := strconv.Atoi(number)
		i := slices.IndexFunc(m.s.Items, func(it Item) bool { return it.Number == n })
		switch {
		case i >= 0 && m.byHandItem(m.s.Items[i]):
			edits = append(edits, Fact{id, "#" + number + " names item " + m.s.Items[i].UID + ", which is added by hand (orca:item-by-hand:" + m.s.Items[i].UID +
				"): edit the number once it is added"})
		case i >= 0:
			it := m.s.Items[i]
			k := slices.IndexFunc(m.records.Items, func(k bot.ItemRecord) bool { return k.Bot == it.Bot && k.OldUID == it.UID })
			if k < 0 {
				return "", nil, "names item #" + number + " of " + it.Bot + ", which is added first: run nutshell orca apply --manifest <file> from " + it.Bot + "'s own chat in Orca"
			}
			now := newNum(m.records.Items[k].NewNumber)
			out.WriteString(prompt[last:at[2]] + now)
			last = at[3]
			edits = append(edits, Fact{id, "#" + number + " became #" + now + " (item " + it.UID + ")"})
		case slices.ContainsFunc(m.s.ClosedItems, func(c ClosedItem) bool { return c.Number == n }):
			edits = append(edits, Fact{id, "#" + number + " names a closed item of the old machine, which is not moved"})
		}
	}
	prompt = out.String() + prompt[last:]
	for _, w := range slices.Compact(worker.FindAllString(prompt, -1)) {
		edits = append(edits, Fact{id, w + " names a worker of the old machine"})
	}
	return prompt, edits, ""
}

// homes rewrites each bot home's path on the old machine, written ~/ or
// absolute, as its path here in the same form; the character after the
// path is kept whole. Every rewrite is a fact, and so is a bot home path
// left that is no home here, such as a folder Orca named otherwise.
func (m *mover) homes(text, id string) (string, []Fact) {
	home, _ := ensure.Home()
	var edits []Fact
	for _, b := range m.s.Bots {
		rel := strings.TrimPrefix(b.Home, "~/")
		path := regexp.MustCompile(`((?:~|/[^\s'"]*?)/\.orca/bots/` + regexp.QuoteMeta(b.Name) + `)([^\w.-]|$)`)
		text = path.ReplaceAllStringFunc(text, func(match string) string {
			parts := path.FindStringSubmatch(match)
			now := home + "/" + rel
			if strings.HasPrefix(parts[1], "~") {
				now = "~/" + rel
			}
			if now != parts[1] {
				edits = append(edits, Fact{id, parts[1] + " became " + now})
			}
			return now + parts[2]
		})
	}
	for _, path := range slices.Compact(anyHome.FindAllString(text, -1)) {
		if !slices.ContainsFunc(m.s.Bots, func(b bot.Bot) bool { return path == b.Home || path == home+"/"+strings.TrimPrefix(b.Home, "~/") }) {
			edits = append(edits, Fact{id, path + " names a bot home apply did not map"})
		}
	}
	return text, edits
}

// byHandItem reports whether an open item is the owner's to add: text of
// it was withheld, or its bot has no home in the section.
func (m *mover) byHandItem(it Item) bool {
	return !addable(it) || !slices.ContainsFunc(m.s.Bots, func(b bot.Bot) bool { return b.Name == it.Bot })
}

// links gives each recorded item of the bot whose chat apply runs in the
// links its old item had to automations apply recreated, once each.
func (m *mover) links() {
	for k := range m.records.Items {
		rec := &m.records.Items[k]
		i := slices.IndexFunc(m.s.Items, func(it Item) bool { return it.Bot == rec.Bot && it.UID == rec.OldUID })
		if rec.LinksRestored || i < 0 || !slices.ContainsFunc(m.ready, func(r readyBot) bool { return r.name == rec.Bot }) || m.here() != rec.Bot {
			continue
		}
		left := false
		for _, a := range m.s.Automations {
			if id, _, _ := m.manual(a); id != "" || m.unlinked[a.ID] || !links(m.s.Items[i], a.ID) {
				continue
			}
			j := slices.IndexFunc(m.records.Automations, func(r bot.AutomationRecord) bool { return r.OldID == a.ID })
			if j < 0 {
				left = true
				continue
			}
			if m.automationsListed && !slices.ContainsFunc(m.listedAutomations, func(l orcaAutomation) bool { return l.ID == m.records.Automations[j].NewID }) {
				continue
			}
			ref := "automation:" + m.records.Automations[j].NewID
			if m.linked[rec.NewUID+" "+ref] {
				continue
			}
			if !m.dryRun {
				var linked struct{}
				if err := ask(m.cli, &linked, "bot", "item", "link", strconv.Itoa(rec.NewNumber), ref, "--json"); err != nil {
					m.o.Failures = append(m.o.Failures, bot.Failure{Bot: rec.Bot, Message: err.Error()})
					left = true
					continue
				}
				m.linked[rec.NewUID+" "+ref] = true
			}
			m.o.Changes = append(m.o.Changes, bot.Change{Bot: rec.Bot, Path: "orca:item:" + rec.OldUID, Action: "linked"})
		}
		if !left && !m.dryRun {
			rec.LinksRestored = true
			m.save(rec.Bot)
		}
	}
}

// newNumber and newRef name, for a manual entry, the item and automation
// of a link to make by hand: the new ones once apply recorded them.
func (m *mover) newNumber(it Item) string {
	if k := slices.IndexFunc(m.records.Items, func(k bot.ItemRecord) bool { return k.Bot == it.Bot && k.OldUID == it.UID }); k >= 0 && m.records.Items[k].NewNumber > 0 {
		return strconv.Itoa(m.records.Items[k].NewNumber)
	}
	return "<new number of #" + strconv.Itoa(it.Number) + ">"
}

// newNum is an item's new number, or a placeholder on a dry run.
func newNum(n int) string {
	if n <= 0 {
		return "<new number>"
	}
	return strconv.Itoa(n)
}

func (m *mover) newRef(a Automation) string {
	if j := slices.IndexFunc(m.records.Automations, func(r bot.AutomationRecord) bool { return r.OldID == a.ID }); j >= 0 {
		return "automation:" + m.records.Automations[j].NewID
	}
	return "automation:<new id of " + a.ID + ">"
}
