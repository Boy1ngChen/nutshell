package orca

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Boy1ngChen/nutshell/internal/bot"
	"github.com/Boy1ngChen/nutshell/internal/credfile"
	"github.com/Boy1ngChen/nutshell/internal/register"
)

// Timeout bounds each Orca command.
var Timeout = 60 * time.Second

// NotAsked is the section's note when $ORCA_CLI_COMMAND is not set.
const NotAsked = "$ORCA_CLI_COMMAND is not set, so Orca was not asked; run the export from an Orca terminal to carry Orca's items and automations"

// ErrHomes marks a failure to read the bot homes, as opposed to a failure
// of Orca.
var ErrHomes = errors.New("reading the bot homes failed")

// Section is the orca part of the manifest: the bot homes (package bot),
// then a snapshot of this computer's bots in Orca, their open and closed
// items, every automation, and the chats automations run in. A free-text
// field that may hold a credential is absent from its entry and named in
// WithheldText. Every key may be missing.
type Section struct {
	bot.Section
	OrcaBots     []OrcaBot    `json:"orca_bots"`
	Items        []Item       `json:"items"`
	ClosedItems  []ClosedItem `json:"closed_items"`
	Automations  []Automation `json:"automations"`
	Chats        []Chat       `json:"chats"`
	WithheldText []Withheld   `json:"withheld_text,omitempty"`
	NotAsked     string       `json:"not_asked,omitempty"`
}

// OrcaBot is one of this computer's bots as Orca lists it on the old
// machine.
type OrcaBot struct {
	Name   string `json:"name"`
	OldID  string `json:"old_id"`
	Agent  string `json:"agent"`
	Paused bool   `json:"paused"`
}

// Item is one open item. Its free-text fields and its links ([{kind, ref}])
// are JSON as Orca printed them, nil when withheld.
type Item struct {
	UID         string          `json:"uid"`
	Number      int             `json:"number"`
	Bot         string          `json:"bot"`
	Status      string          `json:"status"`
	Title       json.RawMessage `json:"title,omitempty"`
	Description json.RawMessage `json:"description,omitempty"`
	DoneMeans   json.RawMessage `json:"done_means,omitempty"`
	Question    json.RawMessage `json:"question,omitempty"`
	Wait        json.RawMessage `json:"wait,omitempty"`
	Links       json.RawMessage `json:"links,omitempty"`
}

// ClosedItem is a done or canceled item, kept as archive text only.
type ClosedItem struct {
	Bot      string          `json:"bot"`
	Number   int             `json:"number"`
	Title    json.RawMessage `json:"title,omitempty"`
	Status   string          `json:"status"`
	ClosedAt int64           `json:"closed_at"`
}

// Chat is a chat an automation runs in. Unique says no other chat of the
// bot, closed ones included, has the same title.
type Chat struct {
	Bot    string          `json:"bot"`
	ID     string          `json:"id"`
	Title  json.RawMessage `json:"title,omitempty"`
	Home   bool            `json:"home"`
	Unique bool            `json:"unique"`
}

// Automation is one automation with the facts the agent judges it by:
// whether it is enabled, whether it is a one-shot wait, and where its bot
// was found: "here" (this computer), "paired" (a paired computer) or
// "none" (in neither list; Bot then holds the bot id Orca printed).
type Automation struct {
	ID         string          `json:"id"`
	Bot        string          `json:"bot"`
	BotFound   string          `json:"bot_found"`
	Name       json.RawMessage `json:"name,omitempty"`
	Enabled    bool            `json:"enabled"`
	OneShot    bool            `json:"one_shot"`
	Agent      string          `json:"agent"`
	Chat       string          `json:"chat"`
	Prompt     json.RawMessage `json:"prompt,omitempty"`
	Precheck   json.RawMessage `json:"precheck,omitempty"`
	RunsIn     json.RawMessage `json:"runs_in"`
	ResultsTo  json.RawMessage `json:"results_to"`
	AgentSetup json.RawMessage `json:"agent_setup,omitempty"`
	Trigger    json.RawMessage `json:"trigger,omitempty"`
}

type Withheld struct {
	ID    string `json:"id"`
	Field string `json:"field"`
}

// What Orca prints, as far as export reads it.
type (
	botList struct {
		Bots    []orcaBot    `json:"bots"`
		Clients []orcaClient `json:"clients"`
	}
	orcaClient struct {
		Bots []orcaBot `json:"bots"`
	}
	orcaBot struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Agent  string `json:"agent"`
		Paused bool   `json:"paused"`
	}
	itemPage struct {
		BotID      string     `json:"botId"`
		Items      []orcaItem `json:"items"`
		NextCursor string     `json:"nextCursor"`
	}
	orcaItem struct {
		UID         string                     `json:"uid"`
		Number      int                        `json:"number"`
		Status      string                     `json:"status"`
		ClosedAt    int64                      `json:"closedAt"`
		Links       []orcaLink                 `json:"links"`
		Title       json.RawMessage            `json:"title"`
		Description json.RawMessage            `json:"description"`
		DoneMeans   json.RawMessage            `json:"doneMeans"`
		Question    map[string]json.RawMessage `json:"question"`
		Wait        map[string]json.RawMessage `json:"wait"`
	}
	orcaLink struct {
		Kind string `json:"kind"`
		Ref  string `json:"ref"`
	}
	chatList struct {
		Chats []chatEntry `json:"chats"`
	}
	chatEntry struct {
		ID    string          `json:"id"`
		Title json.RawMessage `json:"title"`
		Home  bool            `json:"home"`
	}
	automationList struct {
		Automations []orcaAutomation `json:"automations"`
	}
	orcaAutomation struct {
		ID       string          `json:"id"`
		Name     json.RawMessage `json:"name"`
		Prompt   json.RawMessage `json:"prompt"`
		Precheck json.RawMessage `json:"precheck"`
		AgentID  string          `json:"agentId"`
		Enabled  bool            `json:"enabled"`
		Bot      struct {
			BotID string `json:"botId"`
			Chat  *struct {
				SessionID string `json:"sessionId"`
			} `json:"chat"`
			RunsIn     json.RawMessage `json:"runsIn"`
			ResultsTo  json.RawMessage `json:"resultsTo"`
			AgentSetup json.RawMessage `json:"agentSetup"`
		} `json:"bot"`
		Once     json.RawMessage `json:"once"`
		Rrule    json.RawMessage `json:"rrule"`
		Dtstart  json.RawMessage `json:"dtstart"`
		Timezone json.RawMessage `json:"timezone"`
		On       json.RawMessage `json:"on"`
	}
)

// Export reads the bot homes, then asks Orca, through $ORCA_CLI_COMMAND
// only, for this computer's bots, each bot's items (closed ones included)
// page by page, every automation, and the chats of each bot that an
// automation runs in. It runs nothing else, and fails rather than returning
// a partial snapshot.
func Export() (Section, error) {
	homes, err := bot.Export()
	if err != nil {
		return Section{}, fmt.Errorf("%w: %w", ErrHomes, err)
	}
	s := Section{Section: homes, OrcaBots: []OrcaBot{}, Items: []Item{}, ClosedItems: []ClosedItem{}, Automations: []Automation{}, Chats: []Chat{},
		WithheldText: []Withheld{}}
	cli := os.Getenv("ORCA_CLI_COMMAND")
	if cli == "" {
		s.NotAsked = NotAsked
		return s, nil
	}
	var bots botList
	if err := ask(cli, &bots, "bot", "list", "--json"); err != nil {
		return Section{}, err
	}
	seen := map[string]bool{}
	for _, b := range bots.Bots {
		s.OrcaBots = append(s.OrcaBots, OrcaBot{b.Name, b.ID, b.Agent, b.Paused})
		for cursor := ""; ; {
			args := []string{"bot", "item", "list", "--bot", b.Name, "--all", "--limit", "100"}
			if cursor != "" {
				args = append(args, "--cursor", cursor)
			}
			var page itemPage
			if err := ask(cli, &page, append(args, "--json")...); err != nil {
				return Section{}, err
			}
			if page.BotID != b.ID {
				return Section{}, fmt.Errorf("orca %s answered for bot id %s, not %s: a paired computer probably has a bot of the same name; unpair it or rename one bot for the export",
					strings.Join(args, " "), page.BotID, b.ID)
			}
			for _, it := range page.Items {
				switch {
				case seen[it.UID]:
				case it.Status == "done" || it.Status == "canceled":
					s.ClosedItems = append(s.ClosedItems, ClosedItem{b.Name, it.Number,
						s.check("orca:item:"+it.UID, "title", it.Title), it.Status, it.ClosedAt})
				default:
					s.Items = append(s.Items, s.item(b.Name, it))
				}
				seen[it.UID] = true
			}
			if cursor = page.NextCursor; cursor == "" {
				break
			}
		}
	}
	var autos automationList
	if err := ask(cli, &autos, "automations", "list", "--json"); err != nil {
		return Section{}, err
	}
	for _, a := range autos.Automations {
		s.Automations = append(s.Automations, s.automation(a, bots))
	}
	if err := s.chats(cli, bots.Bots); err != nil {
		return Section{}, err
	}
	slices.SortFunc(s.Items, func(a, b Item) int { return strings.Compare(a.Bot+"\x00"+a.UID, b.Bot+"\x00"+b.UID) })
	slices.SortFunc(s.ClosedItems, func(a, b ClosedItem) int {
		return cmp.Or(strings.Compare(a.Bot, b.Bot), cmp.Compare(a.Number, b.Number))
	})
	slices.SortFunc(s.Automations, func(a, b Automation) int { return strings.Compare(a.Bot+"\x00"+a.ID, b.Bot+"\x00"+b.ID) })
	slices.SortFunc(s.WithheldText, func(a, b Withheld) int { return strings.Compare(a.ID+"\x00"+a.Field, b.ID+"\x00"+b.Field) })
	return s, nil
}

func (s *Section) item(bot string, it orcaItem) Item {
	id := "orca:item:" + it.UID
	links, _ := json.Marshal(append([]orcaLink{}, it.Links...))
	return Item{UID: it.UID, Number: it.Number, Bot: bot, Status: it.Status,
		Title:       s.check(id, "title", it.Title),
		Description: s.check(id, "description", it.Description),
		DoneMeans:   s.check(id, "done_means", it.DoneMeans),
		Question:    s.check(id, "question", pick(it.Question, "text", "decisions")),
		Wait:        s.check(id, "wait", pick(it.Wait, "at", "text")),
		Links:       s.check(id, "links", links)}
}

// chats lists, for each bot an automation of this computer runs in a chat
// of, every chat of that bot with closed ones, and keeps the chats named.
func (s *Section) chats(cli string, bots []orcaBot) error {
	for _, b := range bots {
		named := map[string]bool{}
		for _, a := range s.Automations {
			if a.Bot == b.Name && a.BotFound == "here" && a.Chat != "" {
				named[a.Chat] = true
			}
		}
		if len(named) == 0 {
			continue
		}
		var list chatList
		if err := ask(cli, &list, "bot", "chats", "--bot", b.Name, "--all", "--json"); err != nil {
			return err
		}
		titles := map[string]int{}
		for _, c := range list.Chats {
			titles[string(c.Title)]++
		}
		for _, c := range list.Chats {
			if named[c.ID] {
				s.Chats = append(s.Chats, Chat{b.Name, c.ID, s.check("orca:chat:"+c.ID, "title", c.Title), c.Home, titles[string(c.Title)] == 1})
			}
		}
	}
	return nil
}

func (s *Section) automation(a orcaAutomation, bots botList) Automation {
	id := "orca:automation:" + a.ID
	name, found := a.Bot.BotID, "none"
	if i := slices.IndexFunc(bots.Bots, func(b orcaBot) bool { return b.ID == a.Bot.BotID }); i >= 0 {
		name, found = bots.Bots[i].Name, "here"
	} else {
		for _, c := range bots.Clients {
			if i := slices.IndexFunc(c.Bots, func(b orcaBot) bool { return b.ID == a.Bot.BotID }); i >= 0 {
				name, found = c.Bots[i].Name, "paired"
			}
		}
	}
	trigger, _ := json.Marshal(struct {
		Once     json.RawMessage `json:"once"`
		Rrule    json.RawMessage `json:"rrule"`
		Dtstart  json.RawMessage `json:"dtstart"`
		Timezone json.RawMessage `json:"timezone"`
		On       json.RawMessage `json:"on"`
	}{a.Once, a.Rrule, a.Dtstart, a.Timezone, a.On})
	var chat string
	if a.Bot.Chat != nil {
		chat = a.Bot.Chat.SessionID
	}
	return Automation{ID: a.ID, Bot: name, BotFound: found, Enabled: a.Enabled, Agent: a.AgentID, Chat: chat,
		OneShot:    len(a.Once) > 0 && string(a.Once) != "null",
		Name:       s.check(id, "name", a.Name),
		Prompt:     s.check(id, "prompt", a.Prompt),
		Precheck:   s.check(id, "precheck", a.Precheck),
		RunsIn:     null(a.Bot.RunsIn),
		ResultsTo:  null(a.Bot.ResultsTo),
		AgentSetup: s.check(id, "agent_setup", a.Bot.AgentSetup),
		Trigger:    s.check(id, "trigger", trigger)}
}

// check returns the field as Orca printed it (null when absent), or nil and
// a withheld entry when any text in it may hold a credential. The pattern
// runs on the JSON as printed, where quotes and commas mark where a list
// element starts, and on each decoded string, key or value, where a JSON
// escape such as \n can no longer hide what follows it.
func (s *Section) check(id, field string, raw json.RawMessage) json.RawMessage {
	raw = null(raw)
	var value any
	if json.Unmarshal(raw, &value) != nil || credfile.Text(string(raw)) || slices.ContainsFunc(texts(value), credfile.Text) {
		s.WithheldText = append(s.WithheldText, Withheld{id, field})
		return nil
	}
	return raw
}

// texts lists every string in a decoded JSON value, object keys included.
func texts(value any) []string {
	switch v := value.(type) {
	case string:
		return []string{v}
	case []any:
		var all []string
		for _, e := range v {
			all = append(all, texts(e)...)
		}
		return all
	case map[string]any:
		var all []string
		for k, e := range v {
			all = append(append(all, k), texts(e)...)
		}
		return all
	}
	return nil
}

func null(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return json.RawMessage("null")
	}
	return raw
}

// pick keeps only keys of an object Orca printed; null stays null.
func pick(object map[string]json.RawMessage, keys ...string) json.RawMessage {
	if object == nil {
		return nil
	}
	kept := map[string]json.RawMessage{}
	for _, k := range keys {
		kept[k] = null(object[k])
	}
	data, _ := json.Marshal(kept)
	return data
}

// ask runs one Orca command with no stdin and decodes the result of its
// answer {"ok", "result"} or {"ok": false, "error"} into v. An error names
// the command with each long argument, such as a prompt, cut short.
func ask(cli string, v any, args ...string) error {
	var short []string
	for _, a := range args {
		if r := []rune(a); len(r) > 40 {
			a = string(r[:40]) + "…"
		}
		short = append(short, a)
	}
	words := "orca " + strings.Join(short, " ")
	path, err := exec.LookPath(cli)
	if err != nil {
		return fmt.Errorf("%s: %w", words, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = sync.OnceValue(func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) })
	cmd.WaitDelay = 100 * time.Millisecond
	out, runErr := cmd.Output()
	if ctx.Err() != nil {
		return fmt.Errorf("%s: no answer within %s", words, Timeout)
	}
	var answer struct {
		OK     bool            `json:"ok"`
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	decoder := json.NewDecoder(bytes.NewReader(out))
	parsed := decoder.Decode(&answer) == nil && decoder.Decode(&struct{}{}) == io.EOF
	switch {
	case parsed && !answer.OK && answer.Error != nil:
		return fmt.Errorf("%s: %s: %s", words, answer.Error.Code, answer.Error.Message)
	case runErr != nil:
		var exit *exec.ExitError
		if errors.As(runErr, &exit) {
			if line, _, _ := strings.Cut(strings.TrimSpace(string(exit.Stderr)), "\n"); line != "" {
				return fmt.Errorf("%s: %w: %s", words, runErr, line)
			}
		}
		return fmt.Errorf("%s: %w", words, runErr)
	case !parsed || !answer.OK:
		return errors.New(words + " printed no answer nutshell can read")
	}
	if err := json.Unmarshal(answer.Result, v); err != nil {
		return fmt.Errorf("%s: unexpected result: %w", words, err)
	}
	return nil
}

// Check reports a section apply cannot read: a bot home bot refuses, an
// entry without an id, or an id listed twice.
func (s Section) Check() error {
	if err := s.Section.Check(); err != nil {
		return err
	}
	ids := map[string]bool{}
	for _, it := range s.Items {
		if it.UID == "" || ids["item:"+it.UID] {
			return errors.New("every item needs its own uid")
		}
		ids["item:"+it.UID] = true
	}
	for _, a := range s.Automations {
		if a.ID == "" || ids["automation:"+a.ID] {
			return errors.New("every automation needs its own id")
		}
		ids["automation:"+a.ID] = true
	}
	return nil
}

// Apply restores the bot homes (package bot) and writes each bot's
// closed-items archive, then, through $ORCA_CLI_COMMAND, checks each bot in
// Orca and sets its agent, finds or opens the chats its automations ran in,
// restores its open items from its own chat and recreates its automations,
// all disabled. What apply cannot move is a manual pending entry. A section whose homes are blocked lists no Orca
// entry. A dry run only reads.
func Apply(s Section, replace, dryRun bool) (Outcome, error) {
	if !dryRun {
		unlock, err := lock()
		if err != nil {
			return Outcome{}, err
		}
		defer unlock()
	}
	homes, err := bot.Apply(s.Section, replace, dryRun)
	if err != nil || homes.Status == "blocked" {
		return Outcome{Outcome: homes}, err
	}
	o := Outcome{Outcome: homes}
	records, err := bot.LoadRecords()
	if err != nil {
		return Outcome{}, err
	}
	m := mover{s: s, o: &o.Outcome, facts: &o, dryRun: dryRun, replace: replace, cli: os.Getenv("ORCA_CLI_COMMAND"), records: records,
		linked: map[string]bool{}, open: map[string][]string{}, unlinked: map[string]bool{}}
	m.archive()
	m.bots()
	for _, r := range m.ready {
		m.chats(r)
	}
	m.items()
	m.automations()
	m.links()
	o.Status = o.Derive()
	return o, nil
}

// lock holds orca.lock in nutshell's state folder until unlock is called,
// so applies run from two bots' chats at once take turns over orca.json
// and Orca instead of each creating what the other just created.
func lock() (func(), error) {
	file, err := register.StateFile("orca.lock")
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(file, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil
}

// Outcome is apply's report: the homes' and the Orca steps' lists, and
// facts that do not keep the section from done.
type Outcome struct {
	bot.Outcome
	MayBeStale  []Fact `json:"may_be_stale,omitempty"`
	Gone        []Fact `json:"gone,omitempty"`
	PromptEdits []Fact `json:"prompt_edits,omitempty"`
}

// Fact names a thing by id with a note that holds no free text of Orca's.
type Fact struct {
	ID   string `json:"id"`
	Note string `json:"note"`
}

// quoted is a text field in quotes, or withheld when it is absent.
func quoted(raw json.RawMessage, withheld string) string {
	var text string
	if raw == nil || json.Unmarshal(raw, &text) != nil {
		return withheld
	}
	return `"` + text + `"`
}
