package orca

import (
	"cmp"
	"encoding/json"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/Boy1ngChen/nutshell/internal/bot"
	"github.com/Boy1ngChen/nutshell/internal/ensure"
)

// mover holds one apply's view of Orca and of orca.json, for the steps after
// the homes: each bot as Orca lists it, then its chats, items and
// automations.
type mover struct {
	s       Section
	o       *bot.Outcome
	facts   *Outcome
	dryRun  bool
	replace bool
	cli     string
	chatBot string
	asked   bool
	linked  map[string]bool
	open    map[string][]string
	// unlinked holds automations this run left to the owner after all, and
	// listedAutomations what Orca listed, so links skips both those and the
	// recorded automations Orca no longer has; without a list it cannot
	// tell an automation is gone, so it links it.
	unlinked          map[string]bool
	listedAutomations []orcaAutomation
	automationsListed bool
	records           *bot.Records
	listed            botList
	ready             []readyBot
}

// readyBot is a bot of the section that Orca lists here with the id in the
// home Orca made.
type readyBot struct {
	name, home, newID string
}

// botFile is what apply reads of Orca's bot.json.
type botFile struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// made reads <home>/bot.json; ok is false when Orca has not made the home
// for this bot (package bot reports why).
func made(b bot.Bot) (botFile, bool) {
	home, err := ensure.Home()
	if err != nil {
		return botFile{}, false
	}
	var f botFile
	data, err := os.ReadFile(home + "/" + strings.TrimPrefix(b.Home, "~/") + "/bot.json")
	ok := err == nil && json.Unmarshal(data, &f) == nil && f.Name == b.Name
	return f, ok
}

// bots checks each bot whose home Orca made against Orca's bot list,
// records its old and new id, and sets its agent once. When Orca cannot be
// asked, one tool-checked entry says why and no bot is ready.
func (m *mover) bots() {
	var homes []bot.Bot
	for _, b := range m.s.Bots {
		if _, ok := made(b); ok && !slices.ContainsFunc(m.o.Failures, func(f bot.Failure) bool { return f.Bot == b.Name }) {
			homes = append(homes, b)
		}
	}
	if len(homes) == 0 {
		return
	}
	why := "$ORCA_CLI_COMMAND is not set"
	if m.cli != "" {
		err := ask(m.cli, &m.listed, "bot", "list", "--json")
		if err == nil {
			why = ""
		} else {
			why = err.Error()
		}
	}
	if why != "" {
		m.o.Pending = append(m.o.Pending, bot.Pending{ID: "orca:unreachable", Need: "run nutshell orca apply from an Orca terminal while Orca runs, so it can check the bots in Orca: " + why})
		return
	}
	for _, b := range homes {
		m.bot(b)
	}
}

// bot checks one bot whose home Orca made.
func (m *mover) bot(b bot.Bot) {
	fail := func(message string) { m.o.Failures = append(m.o.Failures, bot.Failure{Bot: b.Name, Message: message}) }
	f, _ := made(b)
	i := slices.IndexFunc(m.listed.Bots, func(l orcaBot) bool { return l.Name == b.Name })
	switch {
	case i < 0 && slices.ContainsFunc(m.listed.Clients, func(c orcaClient) bool {
		return slices.ContainsFunc(c.Bots, func(l orcaBot) bool { return l.Name == b.Name })
	}):
		fail("Orca lists " + b.Name + " only on a paired computer, not on this one")
		return
	case i < 0:
		fail("Orca does not list " + b.Name + " (id " + f.ID + " in " + b.Home + "/bot.json)")
		return
	case m.listed.Bots[i].ID != f.ID:
		fail(b.Home + "/bot.json says id " + f.ID + ", but Orca lists " + b.Name + " with id " + m.listed.Bots[i].ID)
		return
	}
	var old OrcaBot
	if j := slices.IndexFunc(m.s.OrcaBots, func(o OrcaBot) bool { return o.Name == b.Name }); j >= 0 {
		old = m.s.OrcaBots[j]
	}
	r := m.record(b)
	r.OldID, r.NewID = old.OldID, f.ID
	if !r.AgentSet && old.Agent != "" {
		if old.Agent != m.listed.Bots[i].Agent {
			if !m.dryRun {
				var set struct{}
				if err := ask(m.cli, &set, "bot", "set", "--bot", f.ID, "--agent", old.Agent, "--json"); err != nil {
					fail(err.Error())
					return
				}
			}
			m.o.Changes = append(m.o.Changes, bot.Change{Bot: b.Name, Path: "orca:bot:" + b.Name, Action: "agent_set"})
		}
		r.AgentSet = true
	}
	m.save(b.Name)
	m.ready = append(m.ready, readyBot{b.Name, b.Home, f.ID})
	m.o.Pending = append(m.o.Pending, bot.Pending{ID: "orca:bot-settings:" + b.Name, Manual: true,
		Need: "set " + b.Name + "'s model, effort and paused as on the old machine (the old machine's agent wrote them into " + b.Home +
			"/MEMORY.md) with orca bot set --bot " + b.Name + " --model <id> --effort <level>, then run nutshell done orca:bot-settings:" + b.Name + " --manifest <file>"})
}

// record is the bot's record in orca.json, added when apply here wrote none
// (a bot with nothing carried).
func (m *mover) record(b bot.Bot) *bot.Record {
	i := slices.IndexFunc(m.records.Bots, func(r bot.Record) bool { return r.Name == b.Name })
	if i < 0 {
		m.records.Bots = append(m.records.Bots, bot.Record{Name: b.Name, Home: b.Home})
		i = len(m.records.Bots) - 1
	}
	return &m.records.Bots[i]
}

// save writes orca.json unless this is a dry run.
func (m *mover) save(name string) {
	if m.dryRun {
		return
	}
	if err := m.records.Save(); err != nil {
		m.o.Failures = append(m.o.Failures, bot.Failure{Bot: name, Message: "recording the move in orca.json failed: " + err.Error()})
	}
}

// chats finds or opens on the new bot each chat an automation of it ran in
// on the old machine, and records old id against new id. Only a chat an
// automation apply recreates names is opened. The chats Orca last listed
// open are kept for the automations, even when a later step fails.
func (m *mover) chats(r readyBot) {
	fail := func(message string) { m.o.Failures = append(m.o.Failures, bot.Failure{Bot: r.name, Message: message}) }
	var old []Chat
	for _, c := range m.s.Chats {
		named := func(a Automation) bool { return a.Bot == r.name && a.Chat == c.ID }
		recreated := func(a Automation) bool { id, _, _ := m.manual(a); return named(a) && id == "" }
		if c.Bot == r.name && slices.ContainsFunc(m.s.Automations, recreated) {
			old = append(old, c)
		}
	}
	if len(old) == 0 {
		return
	}
	var now chatList
	if err := ask(m.cli, &now, "bot", "chats", "--bot", r.newID, "--json"); err != nil {
		fail(err.Error())
		return
	}
	defer func() {
		m.open[r.name] = []string{}
		for _, n := range now.Chats {
			m.open[r.name] = append(m.open[r.name], n.ID)
		}
	}()
	listed := func(id string) bool {
		return slices.ContainsFunc(now.Chats, func(c chatEntry) bool { return c.ID == id })
	}
	claimed := func(id string) bool {
		return slices.ContainsFunc(m.records.Chats, func(c bot.ChatRecord) bool { return c.Bot == r.name && c.NewID == id })
	}
	for _, c := range old {
		if i := slices.IndexFunc(m.records.Chats, func(k bot.ChatRecord) bool { return k.Bot == r.name && k.OldID == c.ID }); i >= 0 {
			if !listed(m.records.Chats[i].NewID) {
				m.facts.Gone = append(m.facts.Gone, Fact{"orca:chat:" + c.ID, "recorded as chat " + m.records.Chats[i].NewID + ", which Orca no longer lists open"})
			}
			continue
		}
		var same []string
		for _, n := range now.Chats {
			if c.Title != nil && string(n.Title) == string(c.Title) && !claimed(n.ID) {
				same = append(same, n.ID)
			}
		}
		// The chat apply opens is titled with the old chat's id, so a rerun
		// after a send whose chat was not found takes it instead of opening
		// another.
		subject := "moved chat " + c.ID
		if title := text(c.Title); title != "" {
			subject = title + " (" + subject + ")"
		}
		opened := slices.IndexFunc(now.Chats, func(n chatEntry) bool { return text(n.Title) == subject && !claimed(n.ID) })
		change := bot.Change{Bot: r.name, Path: "orca:chat:" + c.ID, Action: "create"}
		newID := ""
		switch {
		case c.Unique && len(same) == 1:
			change.Action, newID = "match", same[0]
		case opened >= 0:
			change.Action, newID = "match", now.Chats[opened].ID
		case m.dryRun:
			// A placeholder, never saved, so the steps after it see the chat.
			newID = "<new chat for " + c.ID + ">"
			now.Chats = append(now.Chats, chatEntry{ID: newID})
		default:
			var sent struct{}
			if err := ask(m.cli, &sent, "orchestration", "send", "--to", "bot:"+r.newID, "--chat", "new", "--type", "handoff", "--subject", subject,
				"--body", "nutshell opened this chat on the new machine for automations moved from the old one; nothing to do, no reply needed.", "--json"); err != nil {
				fail(err.Error())
				return
			}
			var after chatList
			if err := ask(m.cli, &after, "bot", "chats", "--bot", r.newID, "--json"); err != nil {
				fail(err.Error())
				return
			}
			var fresh []string
			for _, n := range after.Chats {
				if !listed(n.ID) {
					fresh = append(fresh, n.ID)
				}
			}
			if len(fresh) != 1 {
				fail("after opening a chat for old chat " + c.ID + ", orca bot chats lists " + strconv.Itoa(len(fresh)) + " new chats, not one")
				return
			}
			newID, now = fresh[0], after
		}
		m.o.Changes = append(m.o.Changes, change)
		if newID != "" {
			m.records.Chats = append(m.records.Chats, bot.ChatRecord{Bot: r.name, OldID: c.ID, NewID: newID})
			m.save(r.name)
		}
	}
}

// items restores the section's open items, each on its own bot and only
// from that bot's chat, since an item belongs to the bot whose chat adds
// it, and checks the ones already recorded.
func (m *mover) items() {
	listed := map[string][]orcaItem{}
	for _, it := range m.s.Items {
		i := slices.IndexFunc(m.ready, func(r readyBot) bool { return r.name == it.Bot })
		if i < 0 {
			if !slices.ContainsFunc(m.s.Bots, func(b bot.Bot) bool { return b.Name == it.Bot }) {
				m.byHand(it, "its bot "+it.Bot+" has no home in this section")
			}
			continue
		}
		r := m.ready[i]
		inChat := m.here() == r.name
		list, ok := listed[r.name]
		if !ok {
			var err error
			if list, err = m.listItems(r); err != nil {
				m.o.Failures = append(m.o.Failures, bot.Failure{Bot: r.name, Message: err.Error()})
			}
			listed[r.name] = list
		}
		if list != nil {
			m.item(r, it, list, inChat)
		}
	}
}

// listItems lists every item of a bot as Orca has it here, closed ones
// included, page by page; nil only on an error.
func (m *mover) listItems(r readyBot) ([]orcaItem, error) {
	all := []orcaItem{}
	for cursor := ""; ; {
		args := []string{"bot", "item", "list", "--bot", r.newID, "--all", "--limit", "100"}
		if cursor != "" {
			args = append(args, "--cursor", cursor)
		}
		var page itemPage
		if err := ask(m.cli, &page, append(args, "--json")...); err != nil {
			return nil, err
		}
		for _, it := range page.Items {
			for _, l := range it.Links {
				m.linked[it.UID+" "+l.Kind+":"+l.Ref] = true
			}
		}
		if all = append(all, page.Items...); page.NextCursor == "" {
			return all, nil
		}
		cursor = page.NextCursor
	}
}

// item restores one open item of a ready bot.
func (m *mover) item(r readyBot, it Item, list []orcaItem, inChat bool) {
	id := "orca:item:" + it.UID
	if k := slices.IndexFunc(m.records.Items, func(k bot.ItemRecord) bool { return k.Bot == r.name && k.OldUID == it.UID }); k >= 0 {
		rec := m.records.Items[k]
		if !slices.ContainsFunc(list, func(l orcaItem) bool { return l.UID == rec.NewUID }) {
			m.facts.Gone = append(m.facts.Gone, Fact{id, "recorded as item #" + strconv.Itoa(rec.NewNumber) + ", which Orca no longer lists"})
			return
		}
		m.finish(r, it, k, inChat)
		return
	}
	var withheld []string
	for _, f := range []struct {
		name  string
		value json.RawMessage
	}{{"title", it.Title}, {"description", it.Description}, {"done_means", it.DoneMeans}, {"question", it.Question}, {"wait", it.Wait}, {"links", it.Links}} {
		if f.value == nil {
			withheld = append(withheld, f.name)
		}
	}
	if len(withheld) > 0 {
		m.byHand(it, "Orca withheld its "+strings.Join(withheld, ", ")+" as text that may hold a credential")
		return
	}
	title := text(it.Title)
	same := slices.IndexFunc(list, func(l orcaItem) bool {
		return l.Status != "done" && l.Status != "canceled" && text(l.Title) == title &&
			!slices.ContainsFunc(m.records.Items, func(k bot.ItemRecord) bool { return k.Bot == r.name && k.NewUID == l.UID })
	})
	rec := bot.ItemRecord{Bot: r.name, OldUID: it.UID, OldNumber: it.Number, LinksRestored: !m.linksAutomation(it)}
	switch {
	case same >= 0 && !m.replace:
		m.o.Conflicts = append(m.o.Conflicts, bot.Conflict{Bot: r.name, Path: id,
			Reason: "Orca already lists open item #" + strconv.Itoa(list[same].Number) + " with this title; --replace takes it as this item"})
		return
	case same >= 0:
		rec.NewUID, rec.NewNumber = list[same].UID, list[same].Number
		m.o.Changes = append(m.o.Changes, bot.Change{Bot: r.name, Path: id, Action: "match"})
	case !inChat:
		m.needChat(r)
		return
	case m.dryRun:
		// A placeholder, never saved, so the steps after it see the item.
		m.addArgs(it)
		rec.NewUID = "<new uid of " + it.UID + ">"
		rec.StateRestored = it.Status == "planned" || it.Status == "in_progress"
		m.o.Changes = append(m.o.Changes, bot.Change{Bot: r.name, Path: id, Action: "create"})
	default:
		var added struct {
			Item orcaItem `json:"item"`
		}
		if err := ask(m.cli, &added, m.addArgs(it)...); err != nil {
			m.o.Failures = append(m.o.Failures, bot.Failure{Bot: r.name, Message: err.Error()})
			return
		}
		rec.NewUID, rec.NewNumber = added.Item.UID, added.Item.Number
		rec.StateRestored = it.Status == "planned" || it.Status == "in_progress"
		m.o.Changes = append(m.o.Changes, bot.Change{Bot: r.name, Path: id, Action: "create"})
	}
	m.records.Items = append(m.records.Items, rec)
	m.save(r.name)
	m.finish(r, it, len(m.records.Items)-1, inChat)
}

// addArgs is the item add for an open item: its texts, its old number, and
// its links to PRs, URLs and files (the others are workers of the old
// machine, or automations linked once they exist).
func (m *mover) addArgs(it Item) []string {
	description := "Old number #" + strconv.Itoa(it.Number) + "."
	if d := text(it.Description); d != "" {
		description = d + "\n\n" + description
	}
	args := []string{"bot", "item", "add", "--title", cmp.Or(text(it.Title), "moved item #"+strconv.Itoa(it.Number)), "--description", description}
	if d := text(it.DoneMeans); d != "" {
		args = append(args, "--done-means", d)
	}
	status := "planned"
	if it.Status == "in_progress" {
		status = "in-progress"
	}
	args = append(args, "--status", status)
	var links []orcaLink
	json.Unmarshal(it.Links, &links)
	for _, l := range links {
		switch l.Kind {
		case "pr":
			args = append(args, "--link", l.Kind+":"+l.Ref)
		case "file":
			ref, edits := m.homes(l.Ref, "orca:item:"+it.UID)
			if len(edits) == 0 && strings.HasPrefix(ref, "/") {
				edits = append(edits, Fact{"orca:item:" + it.UID, "file link " + ref + " is a path of the old machine"})
			}
			m.facts.PromptEdits = append(m.facts.PromptEdits, edits...)
			args = append(args, "--link", "file:"+ref)
		case "url":
			args = append(args, "--link", l.Ref)
		}
	}
	return append(args, "--json")
}

// finish sets the state of a recorded item where apply runs in its bot's
// chat; elsewhere an item with something left to restore waits for it.
func (m *mover) finish(r readyBot, it Item, k int, inChat bool) {
	rec := &m.records.Items[k]
	switch {
	case rec.StateRestored && rec.LinksRestored:
		return
	case !inChat:
		m.needChat(r)
		return
	case rec.StateRestored:
		return
	}
	args := []string{"bot", "item", "set", strconv.Itoa(rec.NewNumber), "--status", strings.ReplaceAll(it.Status, "_", "-")}
	if it.Status == "waiting" {
		var wait struct {
			Text string `json:"text"`
		}
		json.Unmarshal(it.Wait, &wait)
		note := []rune(cmp.Or(strings.Join(strings.Fields(wait.Text), " "), "moved from the old machine"))
		args = append(args, "--note", string(note[:min(len(note), 200)]))
	}
	if it.Status == "needs_you" {
		args = append(args, question(it.Question)...)
	}
	change := bot.Change{Bot: r.name, Path: "orca:item:" + it.UID, Action: "set"}
	if !m.dryRun {
		var set struct{}
		if err := ask(m.cli, &set, append(args, "--json")...); err != nil {
			m.o.Failures = append(m.o.Failures, bot.Failure{Bot: r.name, Message: err.Error()})
			return
		}
		rec.StateRestored = true
		m.save(r.name)
	}
	m.o.Changes = append(m.o.Changes, change)
}

// linksAutomation reports whether the item links an automation apply
// recreates, a link added once that exists; a link to one that becomes a
// manual entry is the owner's, named in that entry.
func (m *mover) linksAutomation(it Item) bool {
	return slices.ContainsFunc(m.s.Automations, func(a Automation) bool {
		id, _, _ := m.manual(a)
		return id == "" && links(it, a.ID)
	})
}

// needChat lists, once per bot, that its items wait for its own chat.
func (m *mover) needChat(r readyBot) {
	id := "orca:items:" + r.name
	if !slices.ContainsFunc(m.o.Pending, func(p bot.Pending) bool { return p.ID == id }) {
		m.o.Pending = append(m.o.Pending, bot.Pending{ID: id, Need: "run nutshell orca apply --manifest <file> from " + r.name +
			"'s own chat in Orca, so the bot adds its items itself: an item belongs to the bot whose chat adds it"})
	}
}

// byHand lists an item apply does not add, saying why and which links to
// recreated automations to make again.
func (m *mover) byHand(it Item, why string) {
	n, id := strconv.Itoa(it.Number), "orca:item-by-hand:"+it.UID
	need := "Orca item #" + n + " of bot " + it.Bot + " was not moved: " + why + "; read it with orca bot item show " + n +
		" on the old machine, add it by hand from " + it.Bot + "'s chat if it is still wanted"
	for _, a := range m.s.Automations {
		if id, _, _ := m.manual(a); id == "" && links(it, a.ID) {
			need += "; once it is added, link it again with orca bot item link <new number> " + m.newRef(a)
		}
	}
	m.o.Pending = append(m.o.Pending, bot.Pending{ID: id, Manual: true, Need: need + ", then run nutshell done " + id + " --manifest <file>"})
}

// text is a JSON string's value, empty for null or anything else.
func text(raw json.RawMessage) string {
	var s string
	json.Unmarshal(raw, &s)
	return s
}

// question is the set flags that ask the owner again: the question's text
// as the comment, then each decision as an ask of one line under 140
// characters ending in ?, with its options, the first recommended one and
// multi.
func question(raw json.RawMessage) []string {
	var q struct {
		Text      string `json:"text"`
		Decisions []struct {
			Question string `json:"question"`
			Replies  []struct {
				Label       string `json:"label"`
				Detail      string `json:"detail"`
				Recommended bool   `json:"recommended"`
			} `json:"replies"`
			Multi bool `json:"multi"`
		} `json:"decisions"`
	}
	json.Unmarshal(raw, &q)
	var args []string
	if q.Text != "" {
		args = append(args, "--comment", q.Text)
	}
	for _, d := range q.Decisions {
		line := []rune(strings.TrimSuffix(strings.Join(strings.Fields(d.Question), " "), "?"))
		args = append(args, "--ask", strings.TrimSpace(string(line[:min(len(line), 138)]))+"?")
		recommended := 0
		for i, r := range d.Replies {
			option := r.Label
			if r.Detail != "" {
				option += " | " + r.Detail
			}
			args = append(args, "--option", option)
			if r.Recommended && recommended == 0 {
				recommended = i + 1
			}
		}
		if recommended > 0 {
			args = append(args, "--recommended", strconv.Itoa(recommended))
		}
		if d.Multi {
			args = append(args, "--multi")
		}
	}
	return args
}

// here is the bot whose chat apply runs in, asked once; empty outside a
// bot's chat.
func (m *mover) here() string {
	if !m.asked {
		var here struct {
			Bot string `json:"bot"`
		}
		if ask(m.cli, &here, "bot", "chats", "--json") == nil {
			m.chatBot = here.Bot
		}
		m.asked = true
	}
	return m.chatBot
}
