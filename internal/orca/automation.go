package orca

import (
	"bytes"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Boy1ngChen/nutshell/internal/bot"
)

// trigger is what apply reads of an automation's exported trigger.
type trigger struct {
	Once *struct {
		By int64 `json:"by"`
	} `json:"once"`
	Rrule    string          `json:"rrule"`
	Timezone string          `json:"timezone"`
	On       json.RawMessage `json:"on"`
}

// automations recreates the section's automations on their new bots, all
// disabled, and checks the recorded ones; one apply cannot recreate is a
// manual entry saying why.
func (m *mover) automations() {
	var listed *automationList
	failed := false
	for _, a := range m.s.Automations {
		recorded := slices.ContainsFunc(m.records.Automations, func(k bot.AutomationRecord) bool { return k.OldID == a.ID })
		if id, need, stale := m.manual(a); !recorded && id != "" {
			if stale != "" {
				m.facts.MayBeStale = append(m.facts.MayBeStale, Fact{"orca:automation:" + a.ID, stale})
			}
			m.o.Pending = append(m.o.Pending, bot.Pending{ID: id, Manual: true, Need: need + m.linkNote(a) + ", then run nutshell done " + id + " --manifest <file>"})
			continue
		}
		i := slices.IndexFunc(m.ready, func(r readyBot) bool { return r.name == a.Bot })
		if i < 0 || a.BotFound != "here" {
			continue
		}
		if listed == nil {
			listed = &automationList{}
			if err := ask(m.cli, listed, "automations", "list", "--json"); err != nil {
				m.o.Failures = append(m.o.Failures, bot.Failure{Message: err.Error()})
				failed = true
			} else {
				m.listedAutomations, m.automationsListed = listed.Automations, true
			}
		}
		if !failed {
			m.automation(m.ready[i], a, listed.Automations)
		}
	}
}

// automation recreates one automation of a ready bot.
func (m *mover) automation(r readyBot, a Automation, list []orcaAutomation) {
	id := "orca:automation:" + a.ID
	if k := slices.IndexFunc(m.records.Automations, func(k bot.AutomationRecord) bool { return k.OldID == a.ID }); k >= 0 {
		rec := m.records.Automations[k]
		if !slices.ContainsFunc(list, func(l orcaAutomation) bool { return l.ID == rec.NewID }) {
			m.facts.Gone = append(m.facts.Gone, Fact{id, "recorded as automation " + rec.NewID + ", which Orca no longer lists"})
			return
		}
		m.switchOn(r, rec)
		return
	}
	rec := bot.AutomationRecord{Bot: r.name, OldID: a.ID, WasEnabled: a.Enabled}
	prompt, edits, wait := m.prompt(a)
	if wait != "" {
		m.o.Pending = append(m.o.Pending, bot.Pending{ID: id, Need: "Orca automation " + a.ID + " " + wait})
		return
	}
	same := slices.IndexFunc(list, func(l orcaAutomation) bool {
		return l.Bot.BotID == r.newID && text(l.Name) == text(a.Name) && text(l.Prompt) == prompt &&
			!slices.ContainsFunc(m.records.Automations, func(k bot.AutomationRecord) bool { return k.NewID == l.ID })
	})
	switch {
	case same >= 0 && !m.replace:
		m.o.Conflicts = append(m.o.Conflicts, bot.Conflict{Bot: r.name, Path: id,
			Reason: "Orca already lists automation " + list[same].ID + " of this bot with this name and prompt; --replace takes it as this automation"})
		return
	case same >= 0:
		rec.NewID = list[same].ID
		m.o.Changes = append(m.o.Changes, bot.Change{Bot: r.name, Path: id, Action: "match"})
	default:
		args, wait := m.createArgs(r, a, prompt)
		if closed, ok := strings.CutPrefix(wait, "closed:"); ok {
			id, need := byHand(a, "its chat here, "+closed+", was closed before apply could recreate it")
			m.o.Pending = append(m.o.Pending, bot.Pending{ID: id, Manual: true, Need: need + m.linkNote(a) + ", then run nutshell done " + id + " --manifest <file>"})
			m.unlinked[a.ID] = true
			return
		}
		if wait != "" {
			m.o.Pending = append(m.o.Pending, bot.Pending{ID: id, Need: "Orca automation " + a.ID + " " + wait})
			return
		}
		// A dry run takes a placeholder, never saved, so the item links
		// after it see the automation.
		rec.NewID = "<new id of " + a.ID + ">"
		if !m.dryRun {
			var created struct {
				Automation struct {
					ID string `json:"id"`
				} `json:"automation"`
			}
			if err := ask(m.cli, &created, args...); err != nil {
				m.o.Failures = append(m.o.Failures, bot.Failure{Bot: r.name, Message: err.Error()})
				return
			}
			rec.NewID = created.Automation.ID
		}
		m.listedAutomations = append(m.listedAutomations, orcaAutomation{ID: rec.NewID})
		m.o.Changes = append(m.o.Changes, bot.Change{Bot: r.name, Path: id, Action: "create"})
		m.facts.PromptEdits = append(m.facts.PromptEdits, edits...)
		if k := m.firstItem(r, a); k >= 0 {
			m.linked[m.records.Items[k].NewUID+" automation:"+rec.NewID] = true
		}
	}
	m.records.Automations = append(m.records.Automations, rec)
	m.save(r.name)
	if !m.dryRun || same >= 0 {
		m.switchOn(r, rec)
	}
}

// firstItem is the record of the first open item of the automation's bot
// that links it, which the create links; -1 when there is none.
func (m *mover) firstItem(r readyBot, a Automation) int {
	for _, it := range m.s.Items {
		if it.Bot == r.name && links(it, a.ID) && !m.byHandItem(it) {
			return slices.IndexFunc(m.records.Items, func(k bot.ItemRecord) bool { return k.Bot == it.Bot && k.OldUID == it.UID })
		}
	}
	return -1
}

// createArgs is the automations create for an automation apply can
// recreate, or why it waits: for its chat, or for the item that links it;
// "closed:<id>" when its chat here was closed since apply opened it.
func (m *mover) createArgs(r readyBot, a Automation, prompt string) ([]string, string) {
	var t trigger
	json.Unmarshal(a.Trigger, &t)
	args := []string{"automations", "create", "--name", text(a.Name), "--prompt", prompt, "--bot", r.newID, "--disabled"}
	if t.Rrule != "" {
		args = append(args, "--trigger", strings.TrimPrefix(t.Rrule, "RRULE:"))
		if t.Timezone != "" {
			args = append(args, "--timezone", t.Timezone)
		}
	}
	if t.Once != nil {
		args = append(args, "--once")
		if t.Once.By > 0 {
			args = append(args, "--by", iso(t.Once.By))
		}
	}
	runsIn := text(a.RunsIn)
	if runsIn == "chat" && a.Chat != "" {
		k := slices.IndexFunc(m.records.Chats, func(c bot.ChatRecord) bool { return c.Bot == r.name && c.OldID == a.Chat })
		if k < 0 {
			return nil, "runs in old chat " + a.Chat + ", which has no chat here yet: run nutshell orca apply --manifest <file> again"
		}
		open, listed := m.open[r.name]
		if !listed {
			return nil, "runs in chat " + m.records.Chats[k].NewID + ", which Orca did not list this run: run nutshell orca apply --manifest <file> again"
		}
		if !slices.Contains(open, m.records.Chats[k].NewID) {
			return nil, "closed:" + m.records.Chats[k].NewID
		}
		runsIn = "chat:" + m.records.Chats[k].NewID
	}
	args = append(args, "--runs-in", runsIn, "--results-to", resultsTo(a.ResultsTo))
	var setup struct {
		Agent  string `json:"agent"`
		Launch struct {
			Model   string `json:"model"`
			Options struct {
				Effort string `json:"effort"`
			} `json:"options"`
		} `json:"launch"`
	}
	if runsIn == "new" && json.Unmarshal(a.AgentSetup, &setup) == nil && setup.Agent != "" {
		args = append(args, "--agent", setup.Agent)
		if setup.Launch.Model != "" {
			args = append(args, "--model", setup.Launch.Model)
		}
		if setup.Launch.Options.Effort != "" {
			args = append(args, "--effort", setup.Launch.Options.Effort)
		}
	}
	var precheck struct {
		Command        string `json:"command"`
		TimeoutSeconds int    `json:"timeoutSeconds"`
	}
	if command := text(a.Precheck); command != "" {
		args = append(args, "--precheck", command)
	} else if json.Unmarshal(a.Precheck, &precheck) == nil && precheck.Command != "" {
		args = append(args, "--precheck", precheck.Command)
		if precheck.TimeoutSeconds > 0 {
			args = append(args, "--precheck-timeout", strconv.Itoa(precheck.TimeoutSeconds))
		}
	}
	// Every item that links it is added first. The first of its own bot is
	// linked by the create, an item write, so only from that bot's chat; the
	// others get the link from their bot's chat afterwards.
	item := ""
	for _, it := range m.s.Items {
		if !links(it, a.ID) || m.byHandItem(it) {
			continue
		}
		k := slices.IndexFunc(m.records.Items, func(k bot.ItemRecord) bool { return k.Bot == it.Bot && k.OldUID == it.UID })
		if k < 0 || (it.Bot == r.name && item == "" && m.here() != r.name) {
			return nil, "is linked to item #" + strconv.Itoa(it.Number) + " of " + it.Bot + ", which is added first: run nutshell orca apply --manifest <file> from " + it.Bot + "'s own chat in Orca"
		}
		if it.Bot == r.name && item == "" {
			item = newNum(m.records.Items[k].NewNumber)
			args = append(args, "--item", item)
		}
	}
	return append(args, "--json"), ""
}

// manual is the manual entry for an automation apply does not recreate,
// with its need up to the done step and, for a wait whose deadline passed,
// a note for may_be_stale; empty when apply recreates it.
func (m *mover) manual(a Automation) (id, need, stale string) {
	about := "Orca automation " + a.ID + " " + quoted(a.Name, "(name withheld)") + " of bot " + a.Bot
	byHand := func(why string) (string, string, string) {
		id, need := byHand(a, why)
		return id, need, ""
	}
	switch {
	case a.BotFound == "paired":
		return byHand("its bot " + a.Bot + " is on a paired computer")
	case a.BotFound != "here":
		return byHand("Orca on the old machine did not know its bot " + a.Bot)
	case !slices.ContainsFunc(m.s.Bots, func(b bot.Bot) bool { return b.Name == a.Bot }):
		return byHand("its bot " + a.Bot + " has no home in this section")
	}
	var withheld []string
	for _, f := range []struct {
		name  string
		value json.RawMessage
	}{{"name", a.Name}, {"prompt", a.Prompt}, {"precheck", a.Precheck}, {"agent_setup", a.AgentSetup}, {"trigger", a.Trigger}} {
		if f.value == nil {
			withheld = append(withheld, f.name)
		}
	}
	if len(withheld) > 0 {
		return byHand("Orca withheld its " + strings.Join(withheld, ", ") + " as text that may hold a credential")
	}
	var t trigger
	json.Unmarshal(a.Trigger, &t)
	var on []struct {
		Source string `json:"source"`
	}
	json.Unmarshal(t.On, &on)
	switch {
	case len(on) > 0:
		var events bytes.Buffer
		json.Compact(&events, t.On)
		need = about + " starts on events (on: " + events.String() + "): sign in the bot's connectors here, then recreate it with orca automations create --bot " + a.Bot +
			" --on ... (orca automations show " + a.ID + " on the old machine prints its on: line)"
		if slices.ContainsFunc(on, func(o struct {
			Source string `json:"source"`
		}) bool {
			return o.Source == "webhook"
		}) {
			need += "; point the webhook sender at the new machine"
		}
		return "orca:event-automation:" + a.ID, need, ""
	case t.Once != nil && t.Once.By > 0 && t.Once.By <= time.Now().UnixMilli():
		return "orca:stale-wait:" + a.ID, "Orca wait " + a.ID + " " + quoted(a.Name, "(name withheld)") + " of bot " + a.Bot + " had its deadline " + iso(t.Once.By) +
			" pass before the move: recreate it with a new --by, or leave it", "its deadline " + iso(t.Once.By) + " passed"
	case resultsTo(a.ResultsTo) == "":
		return byHand("its results go to " + string(a.ResultsTo) + ", a place apply does not map")
	case text(a.RunsIn) != "new" && text(a.RunsIn) != "chat":
		return byHand("it runs in " + string(a.RunsIn) + ", a place apply does not map")
	case text(a.RunsIn) == "chat" && a.Chat != "" && !slices.ContainsFunc(m.s.Chats, func(c Chat) bool { return c.Bot == a.Bot && c.ID == a.Chat }):
		return byHand("it runs in chat " + a.Chat + ", which the export did not list")
	case t.Rrule == "" && t.Once == nil:
		return byHand("it has no schedule apply can read")
	}
	return "", "", ""
}

// linkNote names, for an automation's manual entry, each item that linked
// it and the link to make again by hand.
func (m *mover) linkNote(a Automation) string {
	var note string
	for _, it := range m.s.Items {
		if links(it, a.ID) && !m.byHandItem(it) {
			note += "; item #" + strconv.Itoa(it.Number) + " of " + it.Bot + " linked it: once both are here, link them again with orca bot item link " + m.newNumber(it) + " " + m.newRef(a)
		}
	}
	return note
}

// byHand is the manual entry for an automation apply does not recreate,
// with its need up to the done step.
func byHand(a Automation, why string) (string, string) {
	return "orca:automation-by-hand:" + a.ID, "Orca automation " + a.ID + " " + quoted(a.Name, "(name withheld)") + " of bot " + a.Bot +
		" was not moved: " + why + "; read it with orca automations show " + a.ID + " on the old machine, recreate it by hand if it is still wanted"
}

// switchOn lists, on every run until nutshell done, an automation that was
// enabled on the old machine and came back disabled.
func (m *mover) switchOn(r readyBot, rec bot.AutomationRecord) {
	if rec.WasEnabled {
		id := "orca:switch-on:" + rec.NewID
		m.o.Pending = append(m.o.Pending, bot.Pending{ID: id, Manual: true, Need: "Orca automation " + rec.NewID + " of bot " + r.name +
			" came back disabled; it was enabled on the old machine: switch it on with orca automations edit " + rec.NewID +
			" --enabled when its chat, item and connectors are right, then run nutshell done " + id + " --manifest <file>"})
	}
}

// resultsTo is the --results-to value for a stored result place, empty for
// one apply does not map.
func resultsTo(raw json.RawMessage) string {
	if s := text(raw); slices.Contains([]string{"chat", "thread", "owner", "none"}, s) {
		return s
	}
	var place struct {
		Channel     string `json:"channel"`
		LinearIssue string `json:"linearIssue"`
	}
	json.Unmarshal(raw, &place)
	switch {
	case place.Channel != "":
		return "channel:" + place.Channel
	case place.LinearIssue != "":
		return "linear:" + place.LinearIssue
	}
	return ""
}

// addable reports whether apply adds the item: no text of it was withheld.
func addable(it Item) bool {
	return !slices.ContainsFunc([]json.RawMessage{it.Title, it.Description, it.DoneMeans, it.Question, it.Wait, it.Links}, func(v json.RawMessage) bool { return v == nil })
}

// links reports whether the item links the old automation.
func links(it Item, automation string) bool {
	var list []orcaLink
	json.Unmarshal(it.Links, &list)
	return slices.Contains(list, orcaLink{"automation", automation})
}

// iso is a time in milliseconds as --by takes it.
func iso(ms int64) string {
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
}
