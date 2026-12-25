// Layer 2 (tools) runs orca apply's Orca steps against a fake Orca CLI
// named by ORCA_CLI_COMMAND, which records every call and answers from
// files, in a temporary HOME where Orca made each bot's home (orcaMade).
// TestOrcaBot: a bot Orca lists here with the id of its home's bot.json
// gets its old and new id recorded and its agent set once, with a manual
// entry for model, effort and paused; a dry run only reads; a bot Orca
// lists only on a paired computer, lists with another id, or does not list
// fails; without ORCA_CLI_COMMAND or with Orca not answering, one
// tool-checked entry says why. TestOrcaChats: an old chat whose title is
// unique on both sides is matched; a chat only manual automations ran in
// is not opened; others, same-titled or withheld, each
// get one new chat, opened with a handoff and found as the one chat new in
// the list; a second run opens nothing; a recorded chat Orca no longer
// lists is gone; no new chat, or two, after the handoff fails, and a rerun
// takes the chat titled with the old chat's id; when the step fails, an
// automation in a recorded chat is created, or waits when Orca listed no
// chats, never left to the owner as closed; a dry run
// only reads. TestOrcaItems: run from a bot's chat, apply adds that bot's
// open items (links to PRs, URLs and files only) and sets a waiting one's
// note, once each; another bot's items wait for its own chat; an item with
// withheld text, or of a bot with no home here, is added by hand; an open
// item of the same title is a conflict that --replace records and sets;
// a recorded item Orca no longer lists is gone; a dry run only reads.
// TestOrcaQuestion: a needs-you item gets its question back as the
// comment, with each decision as one ask of one line under 140 characters
// ending in ?, its options, the recommended one and multi. TestOrcaArchive:
// the closed items of a bot whose home Orca made are written once into
// memory/orca-closed-items-<old bot id>.md, beside an earlier move's
// archive, and is then the bot's own; a different file before the first
// write is a conflict that --replace backs up.
// TestOrcaAutomations: every automation comes back disabled, with its
// schedule, chat, result place, agent, precheck and item mapped; one that
// links an item waits until that item is added from its bot's chat; one
// that was enabled is a manual switch-on entry; a past wait, an event
// trigger, a paired bot, withheld text, an unknown result place, a chat
// the export did not list and a chat closed since apply opened it are
// manual entries saying why, also when Orca cannot list automations; gone,
// conflict and --replace as for items; a failing create is named with its
// long arguments cut short.
// TestOrcaPrompts: an automation whose prompt names an open item's old
// number, or that an item links, waits until that item is added; the
// prompt's old numbers and home paths are replaced, except after a repo
// name or the words PR and issue, and every replacement, and every number,
// worker id or other bot home path that stays, is a prompt_edits fact; each item gets its
// automation links back once; an item added by hand or a manual
// automation names the link to make by hand.
// TestOrcaLock: a real apply waits while another holds orca.lock, so two
// bots' chats running apply at once take turns.
// Run go test -run '^TestOrca(Bot|Chats|Items|Question|Archive|Automations|Prompts|Lock)$'.
package cmd

import (
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// orcaFake is a fake Orca CLI in its own folder.
type orcaFake struct {
	t   *testing.T
	dir string
}

// newOrcaFake writes the fake and names it in ORCA_CLI_COMMAND. It answers
// a command from answers/<md5 of its arguments> when there is one, else,
// for a command starting with a prefix next was given, from that prefix's
// answers in turn, else with an error; every argument list goes to calls.
func newOrcaFake(t *testing.T) *orcaFake {
	t.Helper()
	f := &orcaFake{t, t.TempDir()}
	script := `#!/bin/sh
D=` + f.dir + `
printf '%s\n' "$*" >> $D/calls
key=$(printf '%s' "$*" | md5sum | cut -c1-32)
if [ -f $D/answers/$key ]; then cat $D/answers/$key; exit 0; fi
for p in $D/next/*; do
	[ -d "$p" ] || continue
	case "$*" in "$(cat $p/prefix)"*)
		n=$(( $(cat $p/count 2>/dev/null || echo 0) + 1 )); echo $n > $p/count
		cat $p/$n; exit 0 ;;
	esac
done
echo '{"id":"x","ok":false,"error":{"code":"unexpected","message":"unexpected command"}}'; exit 2
`
	writeFile(t, f.dir+"/orca-ide", script)
	os.Chmod(f.dir+"/orca-ide", 0755)
	t.Setenv("ORCA_CLI_COMMAND", f.dir+"/orca-ide")
	return f
}

// answer makes the fake answer the exact argument list with result in
// Orca's envelope.
func (f *orcaFake) answer(args, result string) {
	sum := md5.Sum([]byte(args))
	writeFile(f.t, f.dir+"/answers/"+hex.EncodeToString(sum[:]), orcaAnswer(result))
}

// forget drops the exact answer for args.
func (f *orcaFake) forget(args string) {
	sum := md5.Sum([]byte(args))
	os.Remove(f.dir + "/answers/" + hex.EncodeToString(sum[:]))
}

// next makes the fake answer commands starting with prefix with results,
// one per call, in order.
func (f *orcaFake) next(prefix string, results ...string) {
	dir := f.dir + "/next/" + strings.ReplaceAll(prefix, " ", "_")
	writeFile(f.t, dir+"/prefix", prefix)
	for i, r := range results {
		writeFile(f.t, dir+"/"+strconv.Itoa(i+1), orcaAnswer(r))
	}
}

// calls returns the argument lists the fake got since the last call.
func (f *orcaFake) calls() []string {
	text := readFile(f.dir + "/calls")
	os.Remove(f.dir + "/calls")
	if text == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}

// orcaListed is the answer of bot list with helper here under id.
func orcaListed(id, agent string) string {
	return `{"bots":[{"id":"` + id + `","name":"helper","agent":"` + agent + `","paused":false,"linked":[],"specialty":"","chats":{}}],"unreachable":[],"clients":[]}`
}

// orcaHelper is a section with the bot helper, nothing carried, that ran
// on the old machine as bot-old on codex.
const orcaHelper = `{"bots":[{"name":"helper","home":"~/.orca/bots/helper","memory":false,"skills":false,"tools":false}],` +
	`"orca_bots":[{"name":"helper","old_id":"bot-old","agent":"codex","paused":false}]}`

func TestOrcaBot(t *testing.T) {
	useTempHome(t)
	f := newOrcaFake(t)
	home := os.Getenv("HOME") + "/.orca/bots/helper"
	orcaMade(t, home)
	records := os.Getenv("XDG_STATE_HOME") + "/nutshell/orca.json"
	settings := map[string]any{"id": "orca:bot-settings:helper", "manual": true, "need": "set helper's model, effort and paused as on the old machine " +
		"(the old machine's agent wrote them into ~/.orca/bots/helper/MEMORY.md) with orca bot set --bot helper --model <id> --effort <level>, " +
		"then run nutshell done orca:bot-settings:helper --manifest <file>"}
	agentSet := []any{map[string]any{"bot": "helper", "path": "orca:bot:helper", "action": "agent_set"}}
	f.answer("bot list --json", orcaListed("bot-b", "claude"))
	f.answer("bot set --bot bot-b --agent codex --json", `{"bot":{"id":"bot-b"}}`)

	got, text := botRun(t, 0, orcaHelper, "orca", "apply", "--dry-run")
	if got["status"] != "pending" || !reflect.DeepEqual(got["changes"], agentSet) || !reflect.DeepEqual(got["pending"], []any{settings}) {
		t.Errorf("dry run: %s", text)
	}
	if calls := f.calls(); !reflect.DeepEqual(calls, []string{"bot list --json"}) || readFile(records) != "" {
		t.Errorf("dry run: calls %q, orca.json %s", calls, readFile(records))
	}
	got, text = botRun(t, 0, orcaHelper, "orca", "apply")
	if got["status"] != "pending" || !reflect.DeepEqual(got["changes"], agentSet) || !reflect.DeepEqual(got["pending"], []any{settings}) {
		t.Errorf("apply: %s", text)
	}
	if calls := f.calls(); !reflect.DeepEqual(calls, []string{"bot list --json", "bot set --bot bot-b --agent codex --json"}) {
		t.Errorf("apply calls %q", calls)
	}
	if r := readFile(records); !strings.Contains(r, `"old_id": "bot-old"`) || !strings.Contains(r, `"new_id": "bot-b"`) || !strings.Contains(r, `"agent_set": true`) {
		t.Errorf("orca.json: %s", r)
	}
	// The agent is set once: the owner's later choice stays.
	f.answer("bot list --json", orcaListed("bot-b", "gemini"))
	if got, text := botRun(t, 0, orcaHelper, "orca", "apply"); got["status"] != "pending" || len(got["changes"].([]any)) != 0 {
		t.Errorf("second apply: %s", text)
	}
	if calls := f.calls(); !reflect.DeepEqual(calls, []string{"bot list --json"}) {
		t.Errorf("second apply calls %q", calls)
	}

	// Orca lists the bot elsewhere, with another id, or not at all.
	for result, message := range map[string]string{
		`{"bots":[],"clients":[{"bots":[{"id":"bot-b","name":"helper"}]}]}`: "Orca lists helper only on a paired computer, not on this one",
		orcaListed("bot-x", "claude"):                                       "~/.orca/bots/helper/bot.json says id bot-b, but Orca lists helper with id bot-x",
		`{"bots":[],"clients":[]}`:                                          "Orca does not list helper (id bot-b in ~/.orca/bots/helper/bot.json)",
	} {
		f.answer("bot list --json", result)
		got, text := botRun(t, 1, orcaHelper, "orca", "apply")
		if fl := got["failures"].([]any); len(fl) != 1 || fl[0].(map[string]any)["message"] != message {
			t.Errorf("%s: %s", result, text)
		}
	}

	// Orca cannot be asked: one tool-checked entry says why.
	unreachable := func(when, why string) {
		t.Helper()
		got, text := botRun(t, 0, orcaHelper, "orca", "apply")
		want := []any{map[string]any{"id": "orca:unreachable", "manual": false,
			"need": "run nutshell orca apply from an Orca terminal while Orca runs, so it can check the bots in Orca: " + why}}
		if got["status"] != "pending" || !reflect.DeepEqual(got["pending"], want) {
			t.Errorf("%s: %s", when, text)
		}
	}
	writeFile(t, f.dir+"/orca-ide", "#!/bin/sh\necho '{\"id\":\"x\",\"ok\":false,\"error\":{\"code\":\"runtime_unreachable\",\"message\":\"Orca is not running\"}}'; exit 1\n")
	unreachable("Orca not running", "orca bot list --json: runtime_unreachable: Orca is not running")
	t.Setenv("ORCA_CLI_COMMAND", "")
	unreachable("no CLI", "$ORCA_CLI_COMMAND is not set")
}

// orcaChatAuto is an automation of helper that apply recreates, running in
// the old chat named.
func orcaChatAuto(id, chat, rule string) string {
	return `{"id":"` + id + `","bot":"helper","bot_found":"here","name":"n-` + id + `","enabled":false,"one_shot":false,"agent":"claude","chat":"` + chat +
		`","prompt":"p","precheck":null,"runs_in":"chat","results_to":"chat","agent_setup":null,"trigger":{"once":null,"rrule":"` + rule + `","dtstart":1,"timezone":null,"on":null}}`
}

// orcaChats is the answer of bot chats for bot-b with the chats named, each
// "id:title"; the first is the Home Chat.
func orcaChats(chats ...string) string {
	var list []string
	for i, c := range chats {
		id, title, _ := strings.Cut(c, ":")
		list = append(list, `{"id":"`+id+`","title":"`+title+`","home":`+strconv.FormatBool(i == 0)+`,"closed":false,"self":false,"lastActivityAt":1}`)
	}
	return `{"bot":"helper","chats":[` + strings.Join(list, ",") + `]}`
}

func TestOrcaChats(t *testing.T) {
	useTempHome(t)
	f := newOrcaFake(t)
	orcaMade(t, os.Getenv("HOME")+"/.orca/bots/helper")
	records := os.Getenv("XDG_STATE_HOME") + "/nutshell/orca.json"
	section := strings.Replace(orcaHelper, `"agent":"codex"`, `"agent":"claude"`, 1)
	section = section[:len(section)-1] + `,"chats":[{"bot":"helper","id":"old-inbox","title":"inbox","home":false,"unique":true},` +
		`{"bot":"helper","id":"old-f1","title":"support","home":false,"unique":false},{"bot":"helper","id":"old-f2","title":"support","home":false,"unique":false},` +
		`{"bot":"helper","id":"old-w","home":false,"unique":false},{"bot":"helper","id":"old-e","title":"events","home":false,"unique":true},` +
		// Only an automation apply does not recreate ran in old-e, and none in
		// old-x, so no chat is opened for either.
		`{"bot":"helper","id":"old-x","title":"unused","home":false,"unique":true}],"automations":[` + strings.Join([]string{
		orcaChatAuto("a-i", "old-inbox", "FREQ=DAILY"), orcaChatAuto("a-f1", "old-f1", "FREQ=DAILY"), orcaChatAuto("a-f2", "old-f2", "FREQ=DAILY"),
		orcaChatAuto("a-w", "old-w", "FREQ=DAILY"), strings.Replace(orcaChatAuto("a-e", "old-e", "FREQ=DAILY"), `"on":null`, `"on":[{"source":"slack","event":"message"}]`, 1),
	}, ",") + `]}`
	// The automations are tested in TestOrcaAutomations; here they only make
	// the chats needed.
	f.answer("automations list --json", `{"automations":[]}`)
	creates := func() {
		f.next("automations create", `{"automation":{"id":"A1"}}`, `{"automation":{"id":"A2"}}`, `{"automation":{"id":"A3"}}`, `{"automation":{"id":"A4"}}`)
	}
	creates()
	chatCalls := func() (calls []string) {
		for _, c := range f.calls() {
			if !strings.HasPrefix(c, "automations ") {
				calls = append(calls, c)
			}
		}
		return calls
	}
	chatsOnly := func(list any) (kept []any) {
		for _, e := range list.([]any) {
			path, _ := e.(map[string]any)["path"].(string)
			id, _ := e.(map[string]any)["id"].(string)
			if strings.HasPrefix(path+id, "orca:chat:") {
				kept = append(kept, e)
			}
		}
		return kept
	}
	f.answer("bot list --json", orcaListed("bot-b", "claude"))
	list := "bot chats --bot bot-b --json"
	before := []string{"new-home:Home", "new-inbox:inbox", "old-support:support"}
	f.answer(list, orcaChats(before...))
	changes := func(actions ...string) []any {
		var c []any
		for i, id := range []string{"old-inbox", "old-f1", "old-f2", "old-w"} {
			c = append(c, map[string]any{"bot": "helper", "path": "orca:chat:" + id, "action": actions[i]})
		}
		return c
	}
	got, text := botRun(t, 0, section, "orca", "apply", "--dry-run")
	if !reflect.DeepEqual(chatsOnly(got["changes"]), changes("match", "create", "create", "create")) {
		t.Errorf("dry run: %s", text)
	}
	if calls := chatCalls(); !reflect.DeepEqual(calls, []string{"bot list --json", list}) || strings.Contains(readFile(records), "old-inbox") {
		t.Errorf("dry run: calls %q, orca.json %s", calls, readFile(records))
	}
	f.forget(list)
	f.next(list, orcaChats(before...), orcaChats(append(before, "c1:support")...), orcaChats(append(before, "c1:support", "c2:support")...),
		orcaChats(append(before, "c1:support", "c2:support", "c3:moved chat old-w")...))
	f.next("orchestration send", `{"messageId":"m1"}`, `{"messageId":"m2"}`, `{"messageId":"m3"}`)
	got, text = botRun(t, 0, section, "orca", "apply")
	if !reflect.DeepEqual(chatsOnly(got["changes"]), changes("match", "create", "create", "create")) {
		t.Errorf("apply: %s", text)
	}
	send := func(subject string) string {
		return "orchestration send --to bot:bot-b --chat new --type handoff --subject " + subject +
			" --body nutshell opened this chat on the new machine for automations moved from the old one; nothing to do, no reply needed. --json"
	}
	want := []string{"bot list --json", list, send("support (moved chat old-f1)"), list, send("support (moved chat old-f2)"), list, send("moved chat old-w"), list}
	if calls := chatCalls(); !reflect.DeepEqual(calls, want) {
		t.Errorf("apply calls:\n%s", strings.Join(calls, "\n"))
	}
	var r struct{ Chats []map[string]any }
	json.Unmarshal([]byte(readFile(records)), &r)
	wantRecords := []map[string]any{{"bot": "helper", "old_id": "old-inbox", "new_id": "new-inbox"}, {"bot": "helper", "old_id": "old-f1", "new_id": "c1"},
		{"bot": "helper", "old_id": "old-f2", "new_id": "c2"}, {"bot": "helper", "old_id": "old-w", "new_id": "c3"}}
	if !reflect.DeepEqual(r.Chats, wantRecords) {
		t.Errorf("orca.json: %s", readFile(records))
	}
	// A second run opens nothing; a chat Orca no longer lists is gone.
	f.answer(list, orcaChats(append(before, "c1:support", "c2:support")...))
	got, text = botRun(t, 0, section, "orca", "apply")
	if len(got["changes"].([]any)) != 0 || !reflect.DeepEqual(chatsOnly(got["gone"]), []any{map[string]any{"id": "orca:chat:old-w",
		"note": "recorded as chat c3, which Orca no longer lists open"}}) {
		t.Errorf("second apply: %s", text)
	}
	if calls := chatCalls(); !reflect.DeepEqual(calls, []string{"bot list --json", list}) {
		t.Errorf("second apply calls %q", calls)
	}
	// No new chat, or two, after the handoff.
	for _, after := range [][]string{before, append(before, "x1:a", "x2:b")} {
		os.Remove(records)
		f.forget(list)
		os.RemoveAll(f.dir + "/next")
		f.next(list, orcaChats(before...), orcaChats(after...))
		f.next("orchestration send", `{"messageId":"m1"}`)
		got, text := botRun(t, 1, strings.Replace(section, `"unique":true`, `"unique":false`, 1), "orca", "apply")
		message := "after opening a chat for old chat old-inbox, orca bot chats lists " + strconv.Itoa(len(after)-len(before)) + " new chats, not one"
		if fl := got["failures"].([]any); len(fl) != 1 || fl[0].(map[string]any)["message"] != message {
			t.Errorf("%d new chats: %s", len(after)-len(before), text)
		}
	}
	// A rerun after such a failure takes the chat the handoff opened,
	// found by its title, instead of opening another.
	os.Remove(records)
	f.forget(list)
	os.RemoveAll(f.dir + "/next")
	creates()
	f.calls()
	f.answer(list, orcaChats(append(before, "x1:inbox (moved chat old-inbox)", "x2:support (moved chat old-f1)", "x3:support (moved chat old-f2)", "x4:moved chat old-w")...))
	got, text = botRun(t, 0, strings.Replace(section, `"unique":true`, `"unique":false`, 1), "orca", "apply")
	if c := chatsOnly(got["changes"]); c[0].(map[string]any)["action"] != "match" || !strings.Contains(readFile(records), `"new_id": "x1"`) {
		t.Errorf("rerun after a lost chat: %s", text)
	}
	if calls := f.calls(); slices.ContainsFunc(calls, func(c string) bool { return strings.HasPrefix(c, "orchestration send") }) {
		t.Errorf("rerun after a lost chat sent again: %q", calls)
	}
	// A chats step that stops at a failing send still knows the chats Orca
	// listed open, so an automation in a recorded chat is created, not left
	// to the owner as if its chat were closed.
	drop := func() {
		var all map[string]any
		json.Unmarshal([]byte(readFile(records)), &all)
		var autos []any
		for _, a := range all["automations"].([]any) {
			if a.(map[string]any)["old_id"] != "a-i" {
				autos = append(autos, a)
			}
		}
		all["automations"] = autos
		var chats []any
		for _, c := range all["chats"].([]any) {
			if c.(map[string]any)["old_id"] != "old-f1" {
				chats = append(chats, c)
			}
		}
		all["chats"] = chats
		writeFile(t, records, mustJSON(all))
	}
	drop()
	os.RemoveAll(f.dir + "/next")
	creates()
	f.answer(list, orcaChats(append(before, "x1:inbox (moved chat old-inbox)")...))
	got, text = botRun(t, 1, section, "orca", "apply")
	if strings.Contains(text, "orca:automation-by-hand:a-i") || !slices.ContainsFunc(f.calls(), func(c string) bool { return strings.HasPrefix(c, "automations create --name n-a-i") }) {
		t.Errorf("send fails: %s", text)
	}
	// With no chat list at all, it waits for the next run.
	drop()
	f.forget(list)
	got, text = botRun(t, 1, section, "orca", "apply")
	if strings.Contains(text, "orca:automation-by-hand:a-i") || !strings.Contains(text, "Orca automation a-i runs in chat x1, which Orca did not list this run") {
		t.Errorf("chat list fails: %s", text)
	}
}

func TestOrcaItems(t *testing.T) {
	useTempHome(t)
	f := newOrcaFake(t)
	home := os.Getenv("HOME")
	orcaMade(t, home+"/.orca/bots/helper")
	orcaMade(t, home+"/.orca/bots/mate")
	writeFile(t, home+"/.orca/bots/mate/bot.json", `{"id":"bot-m","name":"mate","agent":"claude","avatar":"mascot:H1","members":[]}`)
	records := os.Getenv("XDG_STATE_HOME") + "/nutshell/orca.json"
	item := func(uid string, n int, bot, status, title, rest string) string {
		return `{"uid":"` + uid + `","number":` + strconv.Itoa(n) + `,"bot":"` + bot + `","status":"` + status + `","title":"` + title +
			`","description":null,"done_means":null,"question":null,"wait":null,"links":[]` + rest + `}`
	}
	section := `{"bots":[{"name":"helper","home":"~/.orca/bots/helper","memory":false,"skills":false,"tools":false},` +
		`{"name":"mate","home":"~/.orca/bots/mate","memory":false,"skills":false,"tools":false}],` +
		`"orca_bots":[{"name":"helper","old_id":"old-h","agent":"claude","paused":false},{"name":"mate","old_id":"old-m","agent":"claude","paused":false}],"items":[` +
		strings.Join([]string{
			item("h1", 11, "helper", "planned", "plan", `,"description":"d","done_means":"dm","links":[{"kind":"pr","ref":"octo/x#5"},{"kind":"url","ref":"https://e.com/a"},`+
				`{"kind":"file","ref":"notes.md"},{"kind":"file","ref":"/home/old/.orca/bots/helper/plan.md"},{"kind":"file","ref":"/srv/x.md"},{"kind":"dispatch","ref":"ctx_1"},{"kind":"automation","ref":"a-1"}]`),
			item("h2", 12, "helper", "waiting", "wait", `,"wait":{"at":1,"text":"CI\non  x"}`),
			strings.Replace(item("h3", 13, "helper", "in_progress", "busy", ""), `"description":null,`, "", 1),
			item("h4", 14, "helper", "planned", "same", ""),
			item("m1", 21, "mate", "planned", "theirs", ""),
			item("z1", 31, "ghost", "planned", "lost", ""),
		}, ",") + `],"automations":[{"id":"a-1","bot":"helper","bot_found":"here","name":"n","enabled":false,"one_shot":false,"agent":"claude","chat":"",` +
		`"prompt":"p","precheck":null,"runs_in":"new","results_to":"chat","agent_setup":null,"trigger":{"once":null,"rrule":"FREQ=DAILY","dtstart":1,"timezone":null,"on":null}}]}`
	f.answer("bot list --json", `{"bots":[{"id":"bot-b","name":"helper","agent":"claude"},{"id":"bot-m","name":"mate","agent":"claude"}],"clients":[]}`)
	f.answer("bot chats --json", `{"bot":"helper","chats":[]}`)
	listH, listM := "bot item list --bot bot-b --all --limit 100 --json", "bot item list --bot bot-m --all --limit 100 --json"
	listed := func(items ...string) string { return `{"botId":"bot-b","items":[` + strings.Join(items, ",") + `]}` }
	n7, n8 := `{"uid":"n7","number":7,"status":"planned","title":"same"}`, `{"uid":"n8","number":8,"status":"done","title":"plan"}`
	n1, n2 := `{"uid":"n1","number":1,"status":"planned","title":"plan"}`, `{"uid":"n2","number":2,"status":"waiting","title":"wait"}`
	f.answer(listH, listed(n7, n8))
	f.answer(listM, `{"botId":"bot-m","items":[]}`)
	addH1 := "bot item add --title plan --description d\n\nOld number #11. --done-means dm --status planned --link pr:octo/x#5 --link https://e.com/a --link file:notes.md --link file:" + home + "/.orca/bots/helper/plan.md --link file:/srv/x.md --json"
	addH2 := "bot item add --title wait --description Old number #12. --status planned --json"
	f.answer(addH1, `{"item":`+n1+`,"created":true}`)
	f.answer(addH2, `{"item":`+n2+`,"created":true}`)
	// a-1 is linked by h1, so it is created once h1 is added.
	createA1 := "automations create --name n --prompt p --bot bot-b --disabled --trigger FREQ=DAILY --runs-in new --results-to chat --item 1 --json"
	f.answer("automations list --json", `{"automations":[]}`)
	f.answer(createA1, `{"automation":{"id":"A1"}}`)
	setH2 := "bot item set 2 --status waiting --note CI on x --json"
	f.answer(setH2, `{"item":`+n2+`}`)
	byHand := func(uid, n, bot, why string) any {
		return map[string]any{"id": "orca:item-by-hand:" + uid, "manual": true, "need": "Orca item #" + n + " of bot " + bot + " was not moved: " + why +
			"; read it with orca bot item show " + n + " on the old machine, add it by hand from " + bot + "'s chat if it is still wanted, then run nutshell done orca:item-by-hand:" + uid + " --manifest <file>"}
	}
	needChat := func(bot string) any {
		return map[string]any{"id": "orca:items:" + bot, "manual": false, "need": "run nutshell orca apply --manifest <file> from " + bot +
			"'s own chat in Orca, so the bot adds its items itself: an item belongs to the bot whose chat adds it"}
	}
	settings := func(bot string) string { return "orca:bot-settings:" + bot }
	pendingIDs := func(got map[string]any) []any {
		var ids []any
		for _, p := range got["pending"].([]any) {
			ids = append(ids, p.(map[string]any)["id"])
		}
		return ids
	}
	change := func(uid, action string) any {
		return map[string]any{"bot": "helper", "path": "orca:item:" + uid, "action": action}
	}
	conflict := []any{map[string]any{"bot": "helper", "path": "orca:item:h4", "reason": "Orca already lists open item #7 with this title; --replace takes it as this item"}}

	got, text := botRun(t, 3, section, "orca", "apply", "--dry-run")
	p := got["pending"].([]any)
	// The dry run reports what the real run does.
	created := []any{change("h1", "create"), change("h2", "create"), change("h2", "set"), map[string]any{"bot": "helper", "path": "orca:automation:a-1", "action": "create"}}
	if got["status"] != "conflict" || !reflect.DeepEqual(got["changes"], created) ||
		!reflect.DeepEqual(got["conflicts"], conflict) || len(p) != 5 || !reflect.DeepEqual(p[2:], []any{
		byHand("h3", "13", "helper", "Orca withheld its description as text that may hold a credential"), needChat("mate"),
		byHand("z1", "31", "ghost", "its bot ghost has no home in this section")}) {
		t.Errorf("dry run: %s", text)
	}
	if calls := f.calls(); !reflect.DeepEqual(calls, []string{"bot list --json", "bot chats --json", listH, listM, "automations list --json"}) || readFile(records) != "" {
		t.Errorf("dry run: calls %q, orca.json %s", calls, readFile(records))
	}
	got, text = botRun(t, 3, section, "orca", "apply")
	// A file link under a bot's old home points at its home here; another
	// absolute path stays and is named.
	if want := []any{map[string]any{"id": "orca:item:h1", "note": "/home/old/.orca/bots/helper became " + home + "/.orca/bots/helper"},
		map[string]any{"id": "orca:item:h1", "note": "file link /srv/x.md is a path of the old machine"}}; !reflect.DeepEqual(got["prompt_edits"], want) {
		t.Errorf("file links: %v", got["prompt_edits"])
	}
	if got["status"] != "conflict" || !reflect.DeepEqual(got["changes"], created) {
		t.Errorf("apply: %s", text)
	}
	// The description holds newlines, so the calls compare as one text.
	if calls, want := strings.Join(f.calls(), "\n"), strings.Join([]string{"bot list --json", "bot chats --json", listH, addH1, addH2, setH2, listM, "automations list --json", createA1}, "\n"); calls != want {
		t.Errorf("apply calls:\n%s", calls)
	}
	var r struct{ Items []map[string]any }
	json.Unmarshal([]byte(readFile(records)), &r)
	rec := func(uid string, n int, newUID string, newN int, state, links bool) map[string]any {
		return map[string]any{"bot": "helper", "old_uid": uid, "old_number": float64(n), "new_uid": newUID, "new_number": float64(newN), "state_restored": state, "links_restored": links}
	}
	if want := []map[string]any{rec("h1", 11, "n1", 1, true, true), rec("h2", 12, "n2", 2, true, true)}; !reflect.DeepEqual(r.Items, want) {
		t.Errorf("orca.json: %s", readFile(records))
	}
	// --replace takes the same-titled item and sets its state; the added
	// items are not added again.
	f.answer(listH, listed(n1, n2, n7, n8))
	f.answer("bot item set 7 --status planned --json", `{"item":`+n7+`}`)
	f.answer("automations list --json", `{"automations":[{"id":"A1","name":"n","prompt":"p","bot":{"botId":"bot-b"}}]}`)
	got, text = botRun(t, 0, section, "orca", "apply", "--replace")
	if got["status"] != "pending" || !reflect.DeepEqual(got["changes"], []any{change("h4", "match"), change("h4", "set")}) {
		t.Errorf("replace: %s", text)
	}
	if calls := f.calls(); !reflect.DeepEqual(calls, []string{"bot list --json", "bot chats --json", listH, "bot item set 7 --status planned --json", listM, "automations list --json"}) {
		t.Errorf("replace calls %q", calls)
	}
	json.Unmarshal([]byte(readFile(records)), &r)
	if len(r.Items) != 3 || !reflect.DeepEqual(r.Items[2], rec("h4", 14, "n7", 7, true, true)) {
		t.Errorf("orca.json after replace: %s", readFile(records))
	}
	// From mate's chat: mate's item is added, a helper item with a link
	// left waits for helper's chat, and an item Orca no longer lists is gone.
	var all map[string]any
	json.Unmarshal([]byte(readFile(records)), &all)
	all["items"].([]any)[0].(map[string]any)["links_restored"] = false
	writeFile(t, records, mustJSON(all))
	f.answer("bot chats --json", `{"bot":"mate","chats":[]}`)
	f.answer(listH, listed(n1, n7))
	addM1 := "bot item add --title theirs --description Old number #21. --status planned --json"
	f.answer(addM1, `{"item":{"uid":"k1","number":3,"status":"planned","title":"theirs"},"created":true}`)
	got, text = botRun(t, 0, section, "orca", "apply")
	if !reflect.DeepEqual(pendingIDs(got), []any{settings("helper"), settings("mate"), "orca:items:helper", "orca:item-by-hand:h3", "orca:item-by-hand:z1"}) ||
		!reflect.DeepEqual(got["changes"], []any{map[string]any{"bot": "mate", "path": "orca:item:m1", "action": "create"}}) ||
		!reflect.DeepEqual(got["gone"], []any{map[string]any{"id": "orca:item:h2", "note": "recorded as item #2, which Orca no longer lists"}}) {
		t.Errorf("from mate's chat: %s", text)
	}
	if calls := f.calls(); !reflect.DeepEqual(calls, []string{"bot list --json", "bot chats --json", listH, listM, addM1, "automations list --json"}) {
		t.Errorf("from mate's chat, calls %q", calls)
	}
}

func TestOrcaQuestion(t *testing.T) {
	useTempHome(t)
	f := newOrcaFake(t)
	orcaMade(t, os.Getenv("HOME")+"/.orca/bots/helper")
	long := strings.Repeat("why ", 40)
	section := orcaHelper[:len(orcaHelper)-1] + `,"items":[` +
		`{"uid":"q1","number":1,"bot":"helper","status":"needs_you","title":"one","description":null,"done_means":null,"wait":null,"links":[],` +
		`"question":{"text":"The reviewer is out.","decisions":[{"question":"Merge\nnow?","replies":[{"label":"Merge","recommended":false},` +
		`{"label":"Wait","detail":"until Monday","recommended":true}]},{"question":"` + long + `","replies":[{"label":"a","recommended":false},{"label":"b","recommended":false}],"multi":true}]}},` +
		`{"uid":"q2","number":2,"bot":"helper","status":"needs_you","title":"two","description":null,"done_means":null,"wait":null,"links":[],"question":{"text":"Look at it.","decisions":null}}]}`
	f.answer("bot list --json", orcaListed("bot-b", "codex"))
	f.answer("bot chats --json", `{"bot":"helper","chats":[]}`)
	f.answer("bot item list --bot bot-b --all --limit 100 --json", `{"botId":"bot-b","items":[]}`)
	f.next("bot item add", `{"item":{"uid":"n1","number":5}}`, `{"item":{"uid":"n2","number":6}}`)
	f.next("bot item set", `{}`, `{}`)
	ask := strings.TrimSpace(long)[:138] + "?"
	botRun(t, 0, section, "orca", "apply")
	var sets []string
	for _, c := range f.calls() {
		if strings.HasPrefix(c, "bot item set") {
			sets = append(sets, c)
		}
	}
	want := []string{"bot item set 5 --status needs-you --comment The reviewer is out. --ask Merge now? --option Merge --option Wait | until Monday --recommended 2 " +
		"--ask " + ask + " --option a --option b --multi --json", "bot item set 6 --status needs-you --comment Look at it. --json"}
	if !reflect.DeepEqual(sets, want) {
		t.Errorf("sets:\n%s\nwant:\n%s", strings.Join(sets, "\n"), strings.Join(want, "\n"))
	}
}

func TestOrcaArchive(t *testing.T) {
	useTempHome(t)
	home := os.Getenv("HOME") + "/.orca/bots/helper"
	orcaMade(t, home)
	file, records := home+"/memory/orca-closed-items-bot-old.md", os.Getenv("XDG_STATE_HOME")+"/nutshell/orca.json"
	// The archive of an earlier move came with the carried memory.
	earlier := home + "/memory/orca-closed-items-bot-first.md"
	writeFile(t, earlier, "#1 first machine\n")
	// Noon UTC is the same date in every time zone people live in.
	section := orcaHelper[:len(orcaHelper)-1] + `,"closed_items":[{"bot":"helper","number":3,"title":"ship it","status":"done","closed_at":1766059200000},` +
		`{"bot":"helper","number":4,"status":"canceled","closed_at":1766145600000},{"bot":"other","number":5,"title":"x","status":"done","closed_at":1}]}`
	archive := "#3 ship it (done, closed 2025-12-18)\n#4 (title withheld) (canceled, closed 2025-12-19)\n"
	written := []any{map[string]any{"bot": "helper", "path": file, "action": "create"}}
	got, text := botRun(t, 0, section, "orca", "apply", "--dry-run")
	if !reflect.DeepEqual(got["changes"], written) || readFile(file) != "" || readFile(records) != "" {
		t.Errorf("dry run: %s", text)
	}
	got, text = botRun(t, 0, section, "orca", "apply")
	if !reflect.DeepEqual(got["changes"], written) || readFile(file) != archive || !strings.Contains(readFile(records), `"archived": true`) || readFile(earlier) != "#1 first machine\n" {
		t.Errorf("apply: %s\n%s", text, readFile(file))
	}
	// The file is the bot's own now.
	writeFile(t, file, "#3 shipped\n")
	if got, text := botRun(t, 0, section, "orca", "apply"); len(got["changes"].([]any)) != 0 || len(got["conflicts"].([]any)) != 0 || readFile(file) != "#3 shipped\n" {
		t.Errorf("after the bot's edit: %s", text)
	}
	// A different file before the first write.
	os.Remove(records)
	got, text = botRun(t, 3, section, "orca", "apply")
	if !reflect.DeepEqual(got["conflicts"], []any{map[string]any{"bot": "helper", "path": file, "reason": "a different file is in place; use --replace to move it to a backup"}}) {
		t.Errorf("conflict: %s", text)
	}
	got, text = botRun(t, 0, section, "orca", "apply", "--replace")
	c := got["changes"].([]any)
	if len(c) != 1 || c[0].(map[string]any)["action"] != "replace" || readFile(file) != archive || readFile(c[0].(map[string]any)["backup"].(string)) != "#3 shipped\n" {
		t.Errorf("replace: %s", text)
	}
}

func TestOrcaAutomations(t *testing.T) {
	useTempHome(t)
	f := newOrcaFake(t)
	orcaMade(t, os.Getenv("HOME")+"/.orca/bots/helper")
	records := os.Getenv("XDG_STATE_HOME") + "/nutshell/orca.json"
	auto := func(id, enabled, runsIn, chat, results, setup, precheck, trigger string) string {
		return `{"id":"` + id + `","bot":"helper","bot_found":"here","name":"n-` + id + `","enabled":` + enabled + `,"one_shot":false,"agent":"claude","chat":"` + chat +
			`","prompt":"p-` + id + `","precheck":` + precheck + `,"runs_in":"` + runsIn + `","results_to":` + results + `,"agent_setup":` + setup + `,"trigger":` + trigger + `}`
	}
	rrule := func(rule, tz string) string {
		return `{"once":null,"rrule":"` + rule + `","dtstart":1,"timezone":` + tz + `,"on":null}`
	}
	once := func(by string) string {
		return `{"once":{"by":` + by + `},"rrule":null,"dtstart":null,"timezone":null,"on":null}`
	}
	section := orcaHelper[:len(orcaHelper)-1] + `,"chats":[{"bot":"helper","id":"c-old","title":"inbox","home":false,"unique":true}],` +
		`"items":[{"uid":"h1","number":13,"bot":"helper","status":"planned","title":"plan","description":null,"done_means":null,"question":null,"wait":null,` +
		`"links":[{"kind":"automation","ref":"a3"}]}],"automations":[` + strings.Join([]string{
		auto("a1", "true", "chat", "c-old", `"chat"`, "null", "null", rrule("FREQ=DAILY;BYHOUR=9;BYMINUTE=0", `"Asia/Shanghai"`)),
		auto("a2", "false", "new", "", `{"channel":"C1"}`, `{"agent":"codex","launch":{"model":"gpt-x","options":{"effort":"high"}}}`,
			`{"command":"test -f x","timeoutSeconds":30}`, rrule("RRULE:FREQ=WEEKLY;BYDAY=MO;BYHOUR=8;BYMINUTE=30", "null")),
		auto("a3", "true", "chat", "", `"owner"`, "null", "null", once("4102444800000")),
		auto("a4", "true", "chat", "", `"chat"`, "null", "null", once("1")),
		auto("a5", "true", "new", "", `"chat"`, "null", "null", `{"once":null,"rrule":null,"dtstart":null,"timezone":null,"on":[ {"event": "call", "id": "wh-1", "source": "webhook"} ]}`),
		strings.Replace(auto("a6", "true", "new", "", `"chat"`, "null", "null", rrule("FREQ=DAILY", "null")), `"bot":"helper","bot_found":"here"`, `"bot":"other","bot_found":"paired"`, 1),
		strings.Replace(auto("a7", "true", "new", "", `"chat"`, "null", "null", rrule("FREQ=DAILY", "null")), `"prompt":"p-a7",`, "", 1),
		auto("a8", "true", "new", "", `{"weird":1}`, "null", "null", rrule("FREQ=DAILY", "null")),
		auto("a9", "true", "chat", "c-unlisted", `"chat"`, "null", "null", rrule("FREQ=DAILY", "null")),
	}, ",") + `]}`
	f.answer("bot list --json", orcaListed("bot-b", "codex"))
	f.answer("bot chats --bot bot-b --json", orcaChats("new-home:Home", "new-inbox:inbox"))
	listI := "bot item list --bot bot-b --all --limit 100 --json"
	f.answer(listI, `{"botId":"bot-b","items":[]}`)
	listed := func(autos ...string) string {
		var list []string
		for _, a := range autos {
			id, rest, _ := strings.Cut(a, ":")
			list = append(list, `{"id":"`+id+`","name":"n-`+rest+`","prompt":"p-`+rest+`","enabled":false,"bot":{"botId":"bot-b","runsIn":"new"}}`)
		}
		return `{"automations":[` + strings.Join(list, ",") + `]}`
	}
	f.answer("automations list --json", listed())
	create := func(id, flags string) string {
		return "automations create --name n-" + id + " --prompt p-" + id + " --bot bot-b --disabled " + flags + " --json"
	}
	c1 := create("a1", "--trigger FREQ=DAILY;BYHOUR=9;BYMINUTE=0 --timezone Asia/Shanghai --runs-in chat:new-inbox --results-to chat")
	c2 := create("a2", "--trigger FREQ=WEEKLY;BYDAY=MO;BYHOUR=8;BYMINUTE=30 --runs-in new --results-to channel:C1 --agent codex --model gpt-x --effort high --precheck test -f x --precheck-timeout 30")
	c3 := create("a3", "--once --by 2100-01-01T00:00:00Z --runs-in chat --results-to owner --item 1")
	f.answer(c1, `{"automation":{"id":"A1","enabled":false}}`)
	f.answer(c2, `{"automation":{"id":"A2","enabled":false}}`)
	f.answer(c3, `{"automation":{"id":"A3","enabled":false}}`)
	head := []string{"bot list --json", "bot chats --bot bot-b --json", "bot chats --json", listI, "automations list --json"}
	ids := func(got map[string]any) (ids []string) {
		for _, p := range got["pending"].([]any) {
			ids = append(ids, p.(map[string]any)["id"].(string))
		}
		return ids
	}
	manual := []string{"orca:stale-wait:a4", "orca:event-automation:a5", "orca:automation-by-hand:a6", "orca:automation-by-hand:a7", "orca:automation-by-hand:a8", "orca:automation-by-hand:a9"}
	changed := func(paths ...string) []any {
		var c []any
		for _, p := range paths {
			path, action, _ := strings.Cut(p, " ")
			c = append(c, map[string]any{"bot": "helper", "path": path, "action": action})
		}
		return c
	}

	// From an Orca terminal: the item and the automation it links wait for
	// the bot's chat; the others are created.
	got, text := botRun(t, 0, section, "orca", "apply", "--dry-run")
	if !reflect.DeepEqual(ids(got), append([]string{"orca:bot-settings:helper", "orca:items:helper", "orca:automation:a3"}, manual...)) ||
		!reflect.DeepEqual(got["changes"], changed("orca:chat:c-old match", "orca:automation:a1 create", "orca:automation:a2 create")) {
		t.Errorf("dry run: %s", text)
	}
	if calls := f.calls(); !reflect.DeepEqual(calls, head) || readFile(records) != "" {
		t.Errorf("dry run: calls %q, orca.json %s", calls, readFile(records))
	}
	got, text = botRun(t, 0, section, "orca", "apply")
	if !reflect.DeepEqual(ids(got), append([]string{"orca:bot-settings:helper", "orca:items:helper", "orca:switch-on:A1", "orca:automation:a3"}, manual...)) {
		t.Errorf("apply: %s", text)
	}
	if calls := f.calls(); !reflect.DeepEqual(calls, append(head, c1, c2)) {
		t.Errorf("apply calls:\n%s", strings.Join(calls, "\n"))
	}
	p := got["pending"].([]any)
	need := func(i int) string { return p[i].(map[string]any)["need"].(string) }
	for i, want := range []string{
		"Orca automation A1 of bot helper came back disabled; it was enabled on the old machine: switch it on with orca automations edit A1 --enabled when its chat, item and connectors are right, then run nutshell done orca:switch-on:A1 --manifest <file>",
		"Orca automation a3 is linked to item #13 of helper, which is added first: run nutshell orca apply --manifest <file> from helper's own chat in Orca",
		`Orca wait a4 "n-a4" of bot helper had its deadline 1970-01-01T00:00:00Z pass before the move: recreate it with a new --by, or leave it, then run nutshell done orca:stale-wait:a4 --manifest <file>`,
		`Orca automation a5 "n-a5" of bot helper starts on events (on: [{"event":"call","id":"wh-1","source":"webhook"}]): sign in the bot's connectors here, ` +
			"then recreate it with orca automations create --bot helper --on ... (orca automations show a5 on the old machine prints its on: line); point the webhook sender at the new machine, then run nutshell done orca:event-automation:a5 --manifest <file>",
		`Orca automation a6 "n-a6" of bot other was not moved: its bot other is on a paired computer; read it with orca automations show a6 on the old machine, recreate it by hand if it is still wanted, then run nutshell done orca:automation-by-hand:a6 --manifest <file>`,
		"Orca automation a7 \"n-a7\" of bot helper was not moved: Orca withheld its prompt as text that may hold a credential; read it with orca automations show a7 on the old machine, recreate it by hand if it is still wanted, then run nutshell done orca:automation-by-hand:a7 --manifest <file>",
		`Orca automation a8 "n-a8" of bot helper was not moved: its results go to {"weird":1}, a place apply does not map; read it with orca automations show a8 on the old machine, recreate it by hand if it is still wanted, then run nutshell done orca:automation-by-hand:a8 --manifest <file>`,
		`Orca automation a9 "n-a9" of bot helper was not moved: it runs in chat c-unlisted, which the export did not list; read it with orca automations show a9 on the old machine, recreate it by hand if it is still wanted, then run nutshell done orca:automation-by-hand:a9 --manifest <file>`,
	} {
		if need(i+2) != want {
			t.Errorf("need %d:\n%s\nwant:\n%s", i+2, need(i+2), want)
		}
	}
	if !reflect.DeepEqual(got["may_be_stale"], []any{map[string]any{"id": "orca:automation:a4", "note": "its deadline 1970-01-01T00:00:00Z passed"}}) {
		t.Errorf("may_be_stale: %v", got["may_be_stale"])
	}
	// From the bot's chat: the item, then the automation linked to it.
	f.answer("bot chats --json", `{"bot":"helper","chats":[]}`)
	f.answer("automations list --json", listed("A1:a1", "A2:a2"))
	addH1 := "bot item add --title plan --description Old number #13. --status planned --json"
	f.answer(addH1, `{"item":{"uid":"n1","number":1}}`)
	got, text = botRun(t, 0, section, "orca", "apply")
	if !reflect.DeepEqual(ids(got), append([]string{"orca:bot-settings:helper", "orca:switch-on:A1", "orca:switch-on:A3"}, manual...)) ||
		!reflect.DeepEqual(got["changes"], changed("orca:item:h1 create", "orca:automation:a3 create")) {
		t.Errorf("from the chat: %s", text)
	}
	if calls := f.calls(); !reflect.DeepEqual(calls, []string{"bot list --json", "bot chats --bot bot-b --json", "bot chats --json", listI, addH1, "automations list --json", c3}) {
		t.Errorf("from the chat, calls:\n%s", strings.Join(calls, "\n"))
	}
	var r struct{ Automations []map[string]any }
	json.Unmarshal([]byte(readFile(records)), &r)
	rec := func(old, new string, enabled bool) map[string]any {
		return map[string]any{"bot": "helper", "old_id": old, "new_id": new, "was_enabled": enabled}
	}
	if want := []map[string]any{rec("a1", "A1", true), rec("a2", "A2", false), rec("a3", "A3", true)}; !reflect.DeepEqual(r.Automations, want) {
		t.Errorf("orca.json: %s", readFile(records))
	}
	// Gone, then a same automation already there: a conflict --replace takes.
	f.answer(listI, `{"botId":"bot-b","items":[{"uid":"n1","number":1,"status":"planned","title":"plan","links":[{"kind":"automation","ref":"A3"}]}]}`)
	f.answer("automations list --json", listed("A1:a1", "A3:a3"))
	got, text = botRun(t, 0, section, "orca", "apply")
	if len(got["changes"].([]any)) != 0 || !reflect.DeepEqual(got["gone"], []any{map[string]any{"id": "orca:automation:a2", "note": "recorded as automation A2, which Orca no longer lists"}}) {
		t.Errorf("gone: %s", text)
	}
	f.calls()
	var all map[string]any
	json.Unmarshal([]byte(readFile(records)), &all)
	autos := all["automations"].([]any)
	all["automations"] = []any{autos[0], autos[2]}
	writeFile(t, records, mustJSON(all))
	f.answer("automations list --json", listed("A1:a1", "A3:a3", "X2:a2"))
	got, text = botRun(t, 3, section, "orca", "apply")
	if !reflect.DeepEqual(got["conflicts"], []any{map[string]any{"bot": "helper", "path": "orca:automation:a2",
		"reason": "Orca already lists automation X2 of this bot with this name and prompt; --replace takes it as this automation"}}) {
		t.Errorf("conflict: %s", text)
	}
	got, text = botRun(t, 0, section, "orca", "apply", "--replace")
	if !reflect.DeepEqual(got["changes"], changed("orca:automation:a2 match")) {
		t.Errorf("replace: %s", text)
	}
	if calls := f.calls(); slices.ContainsFunc(calls, func(c string) bool { return strings.HasPrefix(c, "automations create") }) {
		t.Errorf("replace created: %q", calls)
	}
	// An automation not yet recreated whose chat here Orca closed since
	// apply opened it is left to the owner.
	json.Unmarshal([]byte(readFile(records)), &all)
	all["automations"] = all["automations"].([]any)[1:]
	writeFile(t, records, mustJSON(all))
	f.answer("bot chats --bot bot-b --json", orcaChats("new-home:Home"))
	f.answer("automations list --json", listed("A3:a3", "X2:a2"))
	// h1 links a1 too here, so the entry names the link to make again.
	got, text = botRun(t, 0, strings.Replace(section, `{"kind":"automation","ref":"a3"}`, `{"kind":"automation","ref":"a3"},{"kind":"automation","ref":"a1"}`, 1), "orca", "apply")
	if !strings.Contains(text, "of bot helper was not moved: its chat here, new-inbox, was closed before apply could recreate it; read it with orca automations show a1 "+
		"on the old machine, recreate it by hand if it is still wanted; item #13 of helper linked it: once both are here, link them again with orca bot item link 1 automation:<new id of a1>") ||
		slices.ContainsFunc(f.calls(), func(c string) bool { return strings.HasPrefix(c, "automations create") }) {
		t.Errorf("closed chat: %s", text)
	}
	// Orca failing to list automations still leaves the manual entries.
	f.forget("automations list --json")
	got, text = botRun(t, 1, section, "orca", "apply")
	if fl := got["failures"].([]any); len(fl) != 1 || fl[0].(map[string]any)["message"] != "orca automations list --json: unexpected: unexpected command" ||
		!slices.Contains(ids(got), "orca:automation-by-hand:a9") {
		t.Errorf("list fails: %s", text)
	}
	// A failing create is named with its long arguments cut short.
	f.answer("automations list --json", listed())
	json.Unmarshal([]byte(readFile(records)), &all)
	all["automations"] = []any{}
	writeFile(t, records, mustJSON(all))
	long := strings.Replace(section, `"prompt":"p-a2"`, `"prompt":"`+strings.Repeat("x", 50)+`"`, 1)
	got, text = botRun(t, 1, long, "orca", "apply")
	if !strings.Contains(text, "--prompt "+strings.Repeat("x", 40)+"… --bot bot-b") || strings.Contains(text, strings.Repeat("x", 41)) {
		t.Errorf("failing create: %s", text)
	}
}

func TestOrcaPrompts(t *testing.T) {
	useTempHome(t)
	f := newOrcaFake(t)
	home := os.Getenv("HOME")
	orcaMade(t, home+"/.orca/bots/helper")
	records := os.Getenv("XDG_STATE_HOME") + "/nutshell/orca.json"
	item := func(uid, n, rest string) string {
		return `{"uid":"` + uid + `","number":` + n + `,"bot":"helper","status":"planned","title":"t` + n + `","description":null,"done_means":null,"question":null,"wait":null` + rest + `}`
	}
	auto := func(id, prompt, trigger string) string {
		return `{"id":"` + id + `","bot":"helper","bot_found":"here","name":"n-` + id + `","enabled":false,"one_shot":false,"agent":"claude","chat":"","prompt":` + prompt +
			`,"precheck":null,"runs_in":"new","results_to":"chat","agent_setup":null,"trigger":` + trigger + `}`
	}
	daily := `{"once":null,"rrule":"FREQ=DAILY","dtstart":1,"timezone":null,"on":null}`
	prompt := "Check #12, octo/trial#12, PR #5, issue #12, #13, #14, #99, ctx_abc, /home/old/.orca/bots/helper/notes.md, ~/.orca/bots/helper/x, /srv/.orca/bots/helper-2 → /home/old/.orca/bots/helper…then"
	section := orcaHelper[:len(orcaHelper)-1] + `,"items":[` + strings.Join([]string{
		item("h12", "12", `,"links":[{"kind":"automation","ref":"p2"}]`),
		strings.Replace(item("h13", "13", `,"links":[{"kind":"automation","ref":"p5"}]`), `"description":null,`, "", 1),
		item("h16", "16", `,"links":[{"kind":"automation","ref":"p3"}]`),
		item("h17", "17", `,"links":[{"kind":"automation","ref":"p3"}]`),
	}, ",") + `],"closed_items":[{"bot":"helper","number":14,"title":"old","status":"done","closed_at":1}],"automations":[` + strings.Join([]string{
		auto("p1", mustJSON(prompt), daily),
		auto("p2", `"p"`, `{"once":null,"rrule":null,"dtstart":null,"timezone":null,"on":[{"source":"slack","event":"message"}]}`),
		auto("p3", `"p"`, daily),
		auto("p5", `"p"`, daily),
	}, ",") + `]}`
	f.answer("bot list --json", orcaListed("bot-b", "codex"))
	listI := "bot item list --bot bot-b --all --limit 100 --json"
	f.answer(listI, `{"botId":"bot-b","items":[]}`)
	f.answer("automations list --json", `{"automations":[]}`)
	create := func(id, prompt, flags string) string {
		return "automations create --name n-" + id + " --prompt " + prompt + " --bot bot-b --disabled --trigger FREQ=DAILY --runs-in new --results-to chat" + flags + " --json"
	}
	c5 := create("p5", "p", "")
	f.answer(c5, `{"automation":{"id":"P5"}}`)
	ids := func(got map[string]any) (ids []string) {
		for _, p := range got["pending"].([]any) {
			ids = append(ids, p.(map[string]any)["id"].(string))
		}
		return ids
	}
	need := func(got map[string]any, id string) string {
		for _, p := range got["pending"].([]any) {
			if p.(map[string]any)["id"] == id {
				return p.(map[string]any)["need"].(string)
			}
		}
		return ""
	}

	// From an Orca terminal: p5 is created, since h13 is added by hand;
	// p1 and p3 wait for the items they name or are linked by.
	got, text := botRun(t, 0, section, "orca", "apply")
	if want := []string{"orca:bot-settings:helper", "orca:items:helper", "orca:item-by-hand:h13", "orca:automation:p1", "orca:event-automation:p2", "orca:automation:p3"}; !reflect.DeepEqual(ids(got), want) {
		t.Errorf("from a terminal: %s", text)
	}
	for id, want := range map[string]string{
		"orca:automation:p1":       "Orca automation p1 names item #12 of helper, which is added first: run nutshell orca apply --manifest <file> from helper's own chat in Orca",
		"orca:automation:p3":       "Orca automation p3 is linked to item #16 of helper, which is added first: run nutshell orca apply --manifest <file> from helper's own chat in Orca",
		"orca:item-by-hand:h13":    "; once it is added, link it again with orca bot item link <new number> automation:<new id of p5>, then run nutshell done orca:item-by-hand:h13 --manifest <file>",
		"orca:event-automation:p2": "; item #12 of helper linked it: once both are here, link them again with orca bot item link <new number of #12> automation:<new id of p2>, then run nutshell done",
	} {
		if !strings.Contains(need(got, id), want) {
			t.Errorf("%s:\n%s\nwant it to hold:\n%s", id, need(got, id), want)
		}
	}
	if calls := f.calls(); !reflect.DeepEqual(calls[len(calls)-2:], []string{"automations list --json", c5}) {
		t.Errorf("from a terminal, calls %q", calls)
	}
	// From the bot's chat: the items, then p1 with its prompt for this
	// machine, p3 with the first item that links it, and the second item's
	// link.
	f.answer("bot chats --json", `{"bot":"helper","chats":[]}`)
	f.next("bot item add", `{"item":{"uid":"n12","number":1}}`, `{"item":{"uid":"n16","number":2}}`, `{"item":{"uid":"n17","number":3}}`)
	f.answer("automations list --json", `{"automations":[{"id":"P5","name":"n-p5","prompt":"p","bot":{"botId":"bot-b"}}]}`)
	// The ellipsis after the last path is a three-byte character, kept whole.
	mine := "Check #1, octo/trial#12, PR #5, issue #12, #13, #14, #99, ctx_abc, " + home + "/.orca/bots/helper/notes.md, ~/.orca/bots/helper/x, /srv/.orca/bots/helper-2 → " + home + "/.orca/bots/helper…then"
	c1, c3 := create("p1", mine, ""), create("p3", "p", " --item 2")
	f.answer(c1, `{"automation":{"id":"P1"}}`)
	f.answer(c3, `{"automation":{"id":"P3"}}`)
	link := "bot item link 3 automation:P3 --json"
	f.answer(link, `{"item":{"uid":"n17"}}`)
	got, text = botRun(t, 0, section, "orca", "apply")
	if want := []string{"orca:bot-settings:helper", "orca:item-by-hand:h13", "orca:event-automation:p2"}; !reflect.DeepEqual(ids(got), want) {
		t.Errorf("from the chat: %s", text)
	}
	if calls := f.calls(); !reflect.DeepEqual(calls[len(calls)-4:], []string{"automations list --json", c1, c3, link}) {
		t.Errorf("from the chat, calls:\n%s", strings.Join(calls, "\n"))
	}
	edit := func(note string) any { return map[string]any{"id": "orca:automation:p1", "note": note} }
	if want := []any{edit("/home/old/.orca/bots/helper became " + home + "/.orca/bots/helper"), edit("/home/old/.orca/bots/helper became " + home + "/.orca/bots/helper"),
		edit("/srv/.orca/bots/helper-2 names a bot home apply did not map"), edit("#12 became #1 (item h12)"),
		edit("#13 names item h13, which is added by hand (orca:item-by-hand:h13): edit the number once it is added"),
		edit("#14 names a closed item of the old machine, which is not moved"), edit("ctx_abc names a worker of the old machine")}; !reflect.DeepEqual(got["prompt_edits"], want) {
		t.Errorf("prompt_edits: %v", got["prompt_edits"])
	}
	var r struct{ Items []map[string]any }
	json.Unmarshal([]byte(readFile(records)), &r)
	for _, rec := range r.Items {
		if rec["links_restored"] != true || rec["state_restored"] != true {
			t.Errorf("not finished: %v", rec)
		}
	}
	// Nothing is left to do.
	f.answer(listI, `{"botId":"bot-b","items":[{"uid":"n12","number":1,"status":"planned","title":"t12"},`+
		`{"uid":"n16","number":2,"status":"planned","title":"t16","links":[{"kind":"automation","ref":"P3"}]},{"uid":"n17","number":3,"status":"planned","title":"t17","links":[{"kind":"automation","ref":"P3"}]}]}`)
	f.answer("automations list --json", `{"automations":[{"id":"P5","name":"n-p5","bot":{"botId":"bot-b"}},{"id":"P1","bot":{"botId":"bot-b"}},{"id":"P3","bot":{"botId":"bot-b"}}]}`)
	got, text = botRun(t, 0, section, "orca", "apply")
	if len(got["changes"].([]any)) != 0 || got["prompt_edits"] != nil {
		t.Errorf("last run: %s", text)
	}
	if calls := f.calls(); !reflect.DeepEqual(calls, []string{"bot list --json", "bot chats --json", listI, "automations list --json"}) {
		t.Errorf("last run, calls %q", calls)
	}
	// An item with a link left to an automation Orca no longer lists is
	// not linked to it: the link is the owner's, with the gone fact.
	var all map[string]any
	json.Unmarshal([]byte(readFile(records)), &all)
	all["items"].([]any)[2].(map[string]any)["links_restored"] = false
	writeFile(t, records, mustJSON(all))
	f.answer("automations list --json", `{"automations":[{"id":"P5","name":"n-p5","bot":{"botId":"bot-b"}},{"id":"P1","bot":{"botId":"bot-b"}}]}`)
	got, text = botRun(t, 0, section, "orca", "apply")
	if len(got["changes"].([]any)) != 0 || slices.ContainsFunc(f.calls(), func(c string) bool { return strings.HasPrefix(c, "bot item link") }) {
		t.Errorf("gone automation: %s", text)
	}
	// A dry run reports the same: no link to the gone automation, even
	// when Orca lists the item without it.
	json.Unmarshal([]byte(readFile(records)), &all)
	all["items"].([]any)[2].(map[string]any)["links_restored"] = false
	writeFile(t, records, mustJSON(all))
	f.answer(listI, `{"botId":"bot-b","items":[{"uid":"n12","number":1,"status":"planned","title":"t12"},`+
		`{"uid":"n16","number":2,"status":"planned","title":"t16","links":[{"kind":"automation","ref":"P3"}]},{"uid":"n17","number":3,"status":"planned","title":"t17"}]}`)
	got, text = botRun(t, 0, section, "orca", "apply", "--dry-run")
	if len(got["changes"].([]any)) != 0 {
		t.Errorf("gone automation, dry run: %s", text)
	}
	// With no list, apply cannot tell the automation is gone, so it
	// still links it rather than drop the link unseen.
	f.forget("automations list --json")
	got, text = botRun(t, 1, section, "orca", "apply")
	if !slices.Contains(f.calls(), link) {
		t.Errorf("no list: %s", text)
	}
}

func TestOrcaLock(t *testing.T) {
	useTempHome(t)
	dir := os.Getenv("XDG_STATE_HOME") + "/nutshell"
	os.MkdirAll(dir, 0700)
	held, err := os.OpenFile(dir+"/orca.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil || syscall.Flock(int(held.Fd()), syscall.LOCK_EX) != nil {
		t.Fatal(err)
	}
	done := make(chan bool)
	go func() {
		var out bytes.Buffer
		stdin = strings.NewReader(`{"items":[],"automations":[]}`)
		run([]string{"orca", "apply"}, &out)
		done <- true
	}()
	select {
	case <-done:
		t.Fatal("apply ran while another held the lock")
	case <-time.After(300 * time.Millisecond):
	}
	held.Close()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("apply did not run once the lock was free")
	}
	stdin = os.Stdin
}
