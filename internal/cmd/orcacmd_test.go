// Layer 2 (tools) snapshots Orca's bots, items, automations and chats with
// orca export, and checks what orca apply lists without Orca's steps, in a
// temporary HOME with a fake Orca CLI named by ORCA_CLI_COMMAND and a second
// fake orca on PATH that must never run. TestOrcaExport: this computer's
// bots with their Orca ids, every open item of theirs across pages and
// once each with its number and links, the closed ones as archive entries,
// every automation with the facts the agent judges by (enabled, one-shot,
// where its bot is, its chat), and the chats automations run in, marked
// unique only when no other chat of the bot, closed ones included, shares
// the title; sorted by bot name; only the four read commands run, in
// order, and nothing is written. TestOrcaExport also lists a home Orca
// does not list yet among the bots.
// TestOrcaExportNoOrca: without ORCA_CLI_COMMAND Orca is not asked, the
// section says why, the homes are still exported, and nothing runs.
// TestOrcaExportFails: a missing or broken Orca, an error answer, a
// non-JSON answer, a timeout or an answer for another bot fails the
// export, and the whole export, instead of an empty snapshot.
// TestOrcaWithheld: a field that may hold a credential (a chat title, a
// closed item's title and an item's links included), also after a JSON
// escape such as a newline, is left out and listed, and its text reaches no
// output. TestOrcaApply: with no bot home in the section, each item and
// automation is a manual entry saying it is added by hand, nothing runs
// and nothing is written outside nutshell's state, with or without Orca;
// only a real apply is logged as a write; an item of a bot Orca has not
// made yet waits for the bot's own entry; a blocked home blocks the
// section with no Orca entry.
// TestOrcaWalk: with Orca listing the bot, done clears the manual entries
// one by one, the bot's settings entry included, and a repeated apply
// never shows a done one again; a manifest with a section of the old bot
// tool is refused. The bot homes are tested in orcacmd_bot_export_test.go
// and orcacmd_bot_apply_test.go, the Orca steps of apply in
// orcacmd_apply_test.go. Run go test -run '^TestOrca'.
package cmd

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Boy1ngChen/nutshell/internal/orca"
)

// fakeOrcaCLI writes a fake Orca CLI into a new folder, names it in
// ORCA_CLI_COMMAND and puts a fake orca first on PATH. The CLI answers each
// command from the file named after it (bots, items-1, items-2, automations,
// chats)
// and misbehaves as the file mode says. It returns the folder; calls holds
// every argument list the CLI got, path-calls those of the PATH fake.
func fakeOrcaCLI(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	script := `#!/bin/sh
D=` + dir + `
echo "$*" >> $D/calls
mode=$(cat $D/mode 2>/dev/null)
case "$mode" in
exit1) echo oops >&2; exit 1 ;;
nojson) echo 'not json'; exit 0 ;;
sleep) sleep 5; exit 0 ;;
notok) echo '{"id":"x","ok":false,"error":{"code":"runtime_unreachable","message":"Orca is not running"}}'; exit 1 ;;
esac
case "$*" in
"bot list --json") cat $D/bots ;;
"bot item list --bot helper --all --limit 100 --json") cat $D/items-1 ;;
"bot item list --bot helper --all --limit 100 --cursor c2 --json") cat $D/items-2 ;;
"bot chats --bot helper --all --json") cat $D/chats ;;
"automations list --json") cat $D/automations ;;
*) echo '{"id":"x","ok":false,"error":{"code":"unexpected","message":"unexpected command"}}'; exit 2 ;;
esac
`
	writeFile(t, dir+"/orca-ide", script)
	os.Chmod(dir+"/orca-ide", 0755)
	writeFile(t, dir+"/path/orca", "#!/bin/sh\necho \"$*\" >> "+dir+"/path-calls\n")
	os.Chmod(dir+"/path/orca", 0755)
	t.Setenv("PATH", dir+"/path:"+os.Getenv("PATH"))
	t.Setenv("ORCA_CLI_COMMAND", dir+"/orca-ide")
	return dir
}

// orcaAnswer wraps result in Orca's answer envelope.
func orcaAnswer(result string) string {
	return `{"id":"r1","ok":true,"result":` + result + `,"_meta":{"runtimeId":"rt"}}`
}

// orcaFixture writes the fake's answers: one local bot helper and a paired
// computer's bot other; helper's open items in two pages, item u-1 on both;
// automations: a disabled rrule one with agentSetup, a one-shot, an event
// one, one for other's bot and one for a bot neither list knows.
func orcaFixture(t *testing.T, dir string) {
	t.Helper()
	writeFile(t, dir+"/bots", orcaAnswer(`{"bots":[{"id":"bot-helper","name":"helper","agent":"claude","paused":false,"linked":[],
		"specialty":"","chats":{"count":1,"home":true}}],"unreachable":[],"clients":[{"name":"laptop","onClient":"c1","bots":[{"id":"bot-other","name":"other"}]}]}`))
	numbers := map[string]string{"u-1": "11", "u-2": "12", "u-3": "13", "u-4": "14", "u-5": "9"}
	item := func(uid, status, rest string) string {
		return `{"uid":"` + uid + `","number":` + numbers[uid] + `,"owner":{"botId":"bot-helper","name":"helper"},"assignee":{"kind":"bot","botId":"bot-helper","name":"helper"},` +
			`"status":"` + status + `","chat":{"id":"chat-1","kind":"home","title":"Home"},"madeBy":null,"closeNote":null,"links":[{"kind":"dispatch","ref":"ctx_1"}],` +
			`"version":3,"lastEventId":"e9","othersLastEventId":null,"snoozedUntil":null,"lastActivityAt":1,"createdAt":1,"updatedAt":2,` + rest + `}`
	}
	writeFile(t, dir+"/items-1", orcaAnswer(`{"botId":"bot-helper","botName":"helper","nextCursor":"c2","counts":{"planned":1},"items":[`+
		item("u-3", "planned", `"title":"t3","description":"d3","doneMeans":"m3","question":null,"wait":null,"closedAt":null`)+","+
		item("u-1", "needs_you", `"title":"t1","description":"d1","doneMeans":"m1","question":{"decisions":[{"question":"Pick one?","replies":[{"label":"a","recommended":true},{"label":"b","recommended":false}]}],"eventId":"e1","gist":"g1","text":"q1"},"wait":null,"closedAt":null`)+`]}`))
	writeFile(t, dir+"/items-2", orcaAnswer(`{"botId":"bot-helper","botName":"helper","counts":{"planned":1},"items":[`+
		item("u-1", "needs_you", `"title":"t1","description":"d1","doneMeans":"m1","question":{"decisions":[{"question":"Pick one?","replies":[{"label":"a","recommended":true},{"label":"b","recommended":false}]}],"eventId":"e1","gist":"g1","text":"q1"},"wait":null,"closedAt":null`)+","+
		item("u-2", "waiting", `"title":"t2","description":"d2","doneMeans":"m2","question":null,"wait":{"at":1798156800000,"text":"w2"},"closedAt":null`)+","+
		item("u-4", "in_progress", `"title":"t4","description":"","doneMeans":"m4","question":null,"wait":null,"closedAt":null`)+","+
		item("u-5", "done", `"title":"t5","description":"d5","doneMeans":"m5","question":null,"wait":null,"closedAt":1766000000000`)+`]}`))
	auto := func(id, bot, rest string) string {
		return `{"id":"` + id + `","name":"n` + id + `","prompt":"p` + id + `","precheck":null,"agentId":"claude","runContext":null,"sourceContext":null,` +
			`"projectId":"proj","executionTargetType":"local","executionTargetId":"host","schedulerOwner":"local_host_service","workspaceMode":"existing",` +
			`"workspaceId":"ws","baseBranch":null,"reuseSession":false,"nextRunAt":null,"missedRunPolicy":"run_once_within_grace","missedRunGraceMinutes":720,` +
			`"createdAt":1,"updatedAt":2,"launchSetup":{},` + `"bot":{"botId":"` + bot + `","chat":{"sessionId":"chat-1"},"runsIn":"chat","resultsTo":"chat"},` + rest + `}`
	}
	writeFile(t, dir+"/automations", orcaAnswer(`{"orphanCount":0,"items":[],"automations":[`+
		strings.Replace(auto("a-2", "bot-helper", `"once":{"by":1798588800000},"rrule":null,"dtstart":null,"timezone":"Asia/Shanghai","enabled":true`),
			`"chat":{"sessionId":"chat-1"}`, `"chat":{"sessionId":"chat-2"}`, 1)+","+
		strings.Replace(auto("a-1", "bot-helper", `"rrule":"FREQ=DAILY","dtstart":"2026-12-01T09:00:00","timezone":"America/New_York","enabled":false`),
			`"chat":{"sessionId":"chat-1"},"runsIn":"chat","resultsTo":"chat"}`, `"runsIn":"new","resultsTo":"owner","agentSetup":{"agent":"codex","launch":{"model":"m","options":{}}}}`, 1)+","+
		auto("a-3", "bot-helper", `"once":null,"rrule":null,"dtstart":null,"timezone":"Asia/Shanghai","enabled":true,"on":[{"event":"call","id":"wh-1","source":"webhook"}],"lastRunAt":5`)+","+
		auto("a-4", "bot-other", `"once":null,"rrule":"FREQ=WEEKLY","dtstart":null,"timezone":"Asia/Shanghai","enabled":true`)+","+
		auto("a-5", "bot-gone", `"once":null,"rrule":"FREQ=WEEKLY","dtstart":null,"timezone":"Asia/Shanghai","enabled":true`)+`]}`))
	writeFile(t, dir+"/chats", orcaAnswer(`{"bot":"helper","chats":[{"id":"chat-1","title":"inbox","home":false,"closed":false,"self":false,"lastActivityAt":1},`+
		`{"id":"chat-2","title":"Home","home":true,"closed":false,"self":false,"lastActivityAt":1},{"id":"chat-3","title":"inbox","home":false,"closed":true,"self":false,"lastActivityAt":1}]}`))
}

// orcaWant is the section orcaFixture exports.
const orcaWant = `{"orca_bots":[{"name":"helper","old_id":"bot-helper","agent":"claude","paused":false}],
"items":[
 {"uid":"u-1","number":11,"bot":"helper","status":"needs_you","title":"t1","description":"d1","done_means":"m1",
  "question":{"text":"q1","decisions":[{"question":"Pick one?","replies":[{"label":"a","recommended":true},{"label":"b","recommended":false}]}]},"wait":null,
  "links":[{"kind":"dispatch","ref":"ctx_1"}]},
 {"uid":"u-2","number":12,"bot":"helper","status":"waiting","title":"t2","description":"d2","done_means":"m2","question":null,"wait":{"at":1798156800000,"text":"w2"},
  "links":[{"kind":"dispatch","ref":"ctx_1"}]},
 {"uid":"u-3","number":13,"bot":"helper","status":"planned","title":"t3","description":"d3","done_means":"m3","question":null,"wait":null,
  "links":[{"kind":"dispatch","ref":"ctx_1"}]},
 {"uid":"u-4","number":14,"bot":"helper","status":"in_progress","title":"t4","description":"","done_means":"m4","question":null,"wait":null,
  "links":[{"kind":"dispatch","ref":"ctx_1"}]}],
"closed_items":[{"bot":"helper","number":9,"title":"t5","status":"done","closed_at":1766000000000}],
"automations":[
 {"id":"a-5","bot":"bot-gone","bot_found":"none","name":"na-5","enabled":true,"one_shot":false,"agent":"claude","chat":"chat-1","prompt":"pa-5","precheck":null,
  "runs_in":"chat","results_to":"chat","agent_setup":null,
  "trigger":{"once":null,"rrule":"FREQ=WEEKLY","dtstart":null,"timezone":"Asia/Shanghai","on":null}},
 {"id":"a-1","bot":"helper","bot_found":"here","name":"na-1","enabled":false,"one_shot":false,"agent":"claude","chat":"","prompt":"pa-1","precheck":null,
  "runs_in":"new","results_to":"owner","agent_setup":{"agent":"codex","launch":{"model":"m","options":{}}},
  "trigger":{"once":null,"rrule":"FREQ=DAILY","dtstart":"2026-12-01T09:00:00","timezone":"America/New_York","on":null}},
 {"id":"a-2","bot":"helper","bot_found":"here","name":"na-2","enabled":true,"one_shot":true,"agent":"claude","chat":"chat-2","prompt":"pa-2","precheck":null,
  "runs_in":"chat","results_to":"chat","agent_setup":null,
  "trigger":{"once":{"by":1798588800000},"rrule":null,"dtstart":null,"timezone":"Asia/Shanghai","on":null}},
 {"id":"a-3","bot":"helper","bot_found":"here","name":"na-3","enabled":true,"one_shot":false,"agent":"claude","chat":"chat-1","prompt":"pa-3","precheck":null,
  "runs_in":"chat","results_to":"chat","agent_setup":null,
  "trigger":{"once":null,"rrule":null,"dtstart":null,"timezone":"Asia/Shanghai","on":[{"event":"call","id":"wh-1","source":"webhook"}]}},
 {"id":"a-4","bot":"other","bot_found":"paired","name":"na-4","enabled":true,"one_shot":false,"agent":"claude","chat":"chat-1","prompt":"pa-4","precheck":null,
  "runs_in":"chat","results_to":"chat","agent_setup":null,
  "trigger":{"once":null,"rrule":"FREQ=WEEKLY","dtstart":null,"timezone":"Asia/Shanghai","on":null}}],
"chats":[{"bot":"helper","id":"chat-1","title":"inbox","home":false,"unique":false},{"bot":"helper","id":"chat-2","title":"Home","home":true,"unique":true}],
"withheld_text":[]}`

func jsonEqual(t *testing.T, got map[string]any, want string) bool {
	t.Helper()
	var w map[string]any
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatal(err)
	}
	return reflect.DeepEqual(got, w)
}

func TestOrcaExport(t *testing.T) {
	useTempHome(t)
	dir := fakeOrcaCLI(t)
	orcaFixture(t, dir)
	home := os.Getenv("HOME")
	// A restored home whose bot Orca does not list yet changes nothing.
	writeFile(t, home+"/.orca/bots/later/SOUL.md", "later")
	before := treeHash(t, "", home)
	got, text := botRun(t, 0, "", "orca", "export")
	later := `{"bots":[{"name":"later","home":"~/.orca/bots/later","memory":false,"skills":false,"tools":false,` +
		`"left_behind":[{"path":"SOUL.md","reason":"not a link into a registered content source"}]}],"skipped_bots":[],`
	if !jsonEqual(t, got, later+orcaWant[1:]) {
		t.Errorf("export:\n%s", text)
	}
	if treeHash(t, "", home) != before {
		t.Error("export wrote")
	}
	want := "bot list --json\nbot item list --bot helper --all --limit 100 --json\nbot item list --bot helper --all --limit 100 --cursor c2 --json\nautomations list --json\n" +
		"bot chats --bot helper --all --json\n"
	if calls := readFile(dir + "/calls"); calls != want {
		t.Errorf("Orca calls:\n%s", calls)
	}
	if calls := readFile(dir + "/path-calls"); calls != "" {
		t.Errorf("the orca on PATH ran: %s", calls)
	}
}

func TestOrcaExportNoOrca(t *testing.T) {
	useTempHome(t)
	dir := fakeOrcaCLI(t)
	t.Setenv("ORCA_CLI_COMMAND", "")
	got, text := botRun(t, 0, "", "orca", "export")
	if !jsonEqual(t, got, `{"bots":[],"skipped_bots":[],"orca_bots":[],"items":[],"closed_items":[],"automations":[],"chats":[],"withheld_text":[],"not_asked":"$ORCA_CLI_COMMAND is not set, so Orca was not asked; run the export from an Orca terminal to carry Orca's items and automations"}`) {
		t.Errorf("no Orca: %s", text)
	}
	if readFile(dir+"/calls")+readFile(dir+"/path-calls") != "" {
		t.Error("something ran")
	}
	// The whole export carries the same section.
	walkPath(t, "claude", "codex") // the whole export asks the agents' CLIs: fakes
	fakeHome(t)
	whole, _ := botRun(t, 0, "", "export")
	for _, s := range whole["sections"].([]any) {
		if s := s.(map[string]any); s["tool"] == "orca" && !reflect.DeepEqual(s["section"], got) {
			t.Errorf("whole export: %v", s)
		}
	}
}

func TestOrcaExportFails(t *testing.T) {
	useTempHome(t)
	dir := fakeOrcaCLI(t)
	orcaFixture(t, dir)
	saved := orca.Timeout
	orca.Timeout = 300 * time.Millisecond
	t.Cleanup(func() { orca.Timeout = saved })
	fails := func(when, words string) {
		t.Helper()
		got, text := botRun(t, 1, "", "orca", "export")
		e, _ := got["error"].(map[string]any)
		if len(got) != 1 || e["code"] != "orca_failed" || !strings.Contains(e["message"].(string), words) ||
			!strings.HasSuffix(e["message"].(string), "; to export without Orca's items and automations, run it with ORCA_CLI_COMMAND unset") {
			t.Errorf("%s: %s", when, text)
		}
	}
	for mode, words := range map[string]string{"exit1": "orca bot list --json: exit status 1: oops", "nojson": "orca bot list --json printed no answer",
		"sleep": "orca bot list --json: no answer within", "notok": "orca bot list --json: runtime_unreachable: Orca is not running"} {
		writeFile(t, dir+"/mode", mode)
		start := time.Now()
		fails(mode, words)
		if time.Since(start) > 2*time.Second {
			t.Errorf("%s: export waited for the CLI", mode)
		}
	}
	// The whole export fails with it, naming orca.
	walkPath(t, "claude", "codex") // the whole export asks the agents' CLIs: fakes
	fakeHome(t)
	whole, text := botRun(t, 1, "", "export")
	if e, _ := whole["error"].(map[string]any); e["code"] != "export_failed" || !strings.HasPrefix(e["message"].(string), "orca: ") {
		t.Errorf("whole export: %s", text)
	}
	os.Remove(dir + "/mode")
	// An item list answering for another bot of the same name.
	writeFile(t, dir+"/items-1", strings.Replace(readFile(dir+"/items-1"), `"botId":"bot-helper"`, `"botId":"bot-other"`, 1))
	fails("another bot", "bot-other")
	t.Setenv("ORCA_CLI_COMMAND", dir+"/missing")
	fails("a missing CLI", "bot list")
	writeFile(t, dir+"/plain", "#!/bin/sh\n")
	t.Setenv("ORCA_CLI_COMMAND", dir+"/plain")
	fails("a CLI that is not executable", "bot list")
}

func TestOrcaWithheld(t *testing.T) {
	useTempHome(t)
	dir := fakeOrcaCLI(t)
	orcaFixture(t, dir)
	secret := "token=MARKER"
	items := readFile(dir + "/items-2")
	for _, r := range [][2]string{{`"title":"t2"`, `"title":"` + secret + `"`}, {`"doneMeans":"m4"`, `"doneMeans":"` + secret + `"`},
		{`"description":"","doneMeans"`, `"description":"-u admin:MARKER","doneMeans"`},
		{`"description":"d2"`, `"description":"curl -u \"admin:MARKER\" x"`}, {`"title":"t5"`, `"title":"` + secret + `"`},
		{`"wait":{"at":1798156800000,"text":"w2"}`, `"wait":{"at":1798156800000,"text":"` + secret + `"}`}} {
		items = strings.Replace(items, r[0], r[1], 1)
	}
	// u-1 is on both pages; the first one read counts.
	writeFile(t, dir+"/items-2", items)
	first := strings.Replace(readFile(dir+"/items-1"), `"description":"d3"`, `"description":"`+secret+`"`, 1)
	first = strings.Replace(first, `"text":"q1"`, `"text":"`+secret+`"`, 1)
	first = strings.Replace(first, `"ref":"ctx_1"`, `"ref":"https://example.com/?`+secret+`"`, 1)
	writeFile(t, dir+"/items-1", first)
	autos := readFile(dir + "/automations")
	for _, r := range [][2]string{{`"name":"na-1"`, `"name":"` + secret + `"`}, {`"prompt":"pa-2"`, `"prompt":"` + secret + `"`},
		{`"prompt":"pa-5"`, `"prompt":"run this:\n-u admin:MARKER x"`},
		{`"once":{"by":1798588800000}`, `"once":{"by":1798588800000,"args":["curl","-u","admin:MARKER"]}`},
		{`"precheck":null,"agentId":"claude","runContext":null,"sourceContext":null,"projectId":"proj","executionTargetType":"local","executionTargetId":"host","schedulerOwner":"local_host_service","workspaceMode":"existing","workspaceId":"ws","baseBranch":null,"reuseSession":false,"nextRunAt":null,"missedRunPolicy":"run_once_within_grace","missedRunGraceMinutes":720,"createdAt":1,"updatedAt":2,"launchSetup":{},"bot":{"botId":"bot-other"`,
			`"precheck":"curl -u me:MARKER x","agentId":"claude","runContext":null,"sourceContext":null,"projectId":"proj","executionTargetType":"local","executionTargetId":"host","schedulerOwner":"local_host_service","workspaceMode":"existing","workspaceId":"ws","baseBranch":null,"reuseSession":false,"nextRunAt":null,"missedRunPolicy":"run_once_within_grace","missedRunGraceMinutes":720,"createdAt":1,"updatedAt":2,"launchSetup":{},"bot":{"botId":"bot-other"`},
		{`"source":"webhook"`, `"source":"webhook","where":"` + secret + `"`},
		{`"precheck":null,"agentId":"claude","runContext":null,"sourceContext":null,"projectId":"proj","executionTargetType":"local","executionTargetId":"host","schedulerOwner":"local_host_service","workspaceMode":"existing","workspaceId":"ws","baseBranch":null,"reuseSession":false,"nextRunAt":null,"missedRunPolicy":"run_once_within_grace","missedRunGraceMinutes":720,"createdAt":1,"updatedAt":2,"launchSetup":{},"bot":{"botId":"bot-helper","chat":{"sessionId":"chat-1"},"runsIn":"chat","resultsTo":"chat"},"once":null`,
			`"precheck":"curl --user='admin:MARKER' x","agentId":"claude","runContext":null,"sourceContext":null,"projectId":"proj","executionTargetType":"local","executionTargetId":"host","schedulerOwner":"local_host_service","workspaceMode":"existing","workspaceId":"ws","baseBranch":null,"reuseSession":false,"nextRunAt":null,"missedRunPolicy":"run_once_within_grace","missedRunGraceMinutes":720,"createdAt":1,"updatedAt":2,"launchSetup":{},"bot":{"botId":"bot-helper","chat":{"sessionId":"chat-1"},"runsIn":"chat","resultsTo":"chat"},"once":null`},
		{`"options":{}`, `"options":{"header":"Authorization: MARKER"}`}} {
		if !strings.Contains(autos, r[0]) {
			t.Fatalf("fixture lacks %s", r[0])
		}
		autos = strings.Replace(autos, r[0], r[1], 1)
	}
	writeFile(t, dir+"/automations", autos)
	writeFile(t, dir+"/chats", strings.Replace(readFile(dir+"/chats"), `"title":"Home"`, `"title":"`+secret+`"`, 1))
	got, text := botRun(t, 0, "", "orca", "export")
	want := []any{}
	for _, w := range [][2]string{{"automation:a-1", "agent_setup"}, {"automation:a-1", "name"}, {"automation:a-2", "prompt"}, {"automation:a-2", "trigger"},
		{"automation:a-3", "precheck"}, {"automation:a-3", "trigger"}, {"automation:a-4", "precheck"}, {"automation:a-5", "prompt"}, {"chat:chat-2", "title"}, {"item:u-1", "question"}, {"item:u-2", "description"}, {"item:u-2", "title"},
		{"item:u-2", "wait"}, {"item:u-3", "description"}, {"item:u-3", "links"}, {"item:u-4", "description"}, {"item:u-4", "done_means"}, {"item:u-5", "title"}} {
		want = append(want, map[string]any{"id": "orca:" + w[0], "field": w[1]})
	}
	if !reflect.DeepEqual(got["withheld_text"], want) || strings.Contains(text, "MARKER") {
		t.Errorf("withheld: %s", text)
	}
	item := got["items"].([]any)[1].(map[string]any)
	if _, ok := item["title"]; ok {
		t.Errorf("a withheld field is still there: %v", item)
	}
	if _, ok := item["done_means"]; !ok {
		t.Errorf("a clean field is gone: %v", item)
	}
	applied, text := botRun(t, 0, text, "orca", "apply")
	if p := applied["pending"].([]any); !strings.Contains(p[1].(map[string]any)["need"].(string), "Orca item #12 of bot helper was not moved") ||
		!strings.Contains(mustJSON(p), "Orca automation a-1 (name withheld) of bot helper") || strings.Contains(text, "MARKER") {
		t.Errorf("apply: %s", text)
	}
	if strings.Contains(readFile(os.Getenv("XDG_STATE_HOME")+"/nutshell/log.jsonl"), "MARKER") {
		t.Error("a withheld text reached the log")
	}
}

// orcaPending is what apply reports for orcaWant.
func orcaPending() []any {
	entry := func(id, need string) any {
		return map[string]any{"id": id, "manual": true, "need": need + ", then run nutshell done " + id + " --manifest <file>"}
	}
	return []any{
		entry("orca:item-by-hand:u-1", "Orca item #11 of bot helper was not moved: its bot helper has no home in this section; read it with orca bot item show 11 on the old machine, add it by hand from helper's chat if it is still wanted"),
		entry("orca:item-by-hand:u-2", "Orca item #12 of bot helper was not moved: its bot helper has no home in this section; read it with orca bot item show 12 on the old machine, add it by hand from helper's chat if it is still wanted"),
		entry("orca:item-by-hand:u-3", "Orca item #13 of bot helper was not moved: its bot helper has no home in this section; read it with orca bot item show 13 on the old machine, add it by hand from helper's chat if it is still wanted"),
		entry("orca:item-by-hand:u-4", "Orca item #14 of bot helper was not moved: its bot helper has no home in this section; read it with orca bot item show 14 on the old machine, add it by hand from helper's chat if it is still wanted"),
		entry("orca:automation-by-hand:a-5", `Orca automation a-5 "na-5" of bot bot-gone was not moved: Orca on the old machine did not know its bot bot-gone; read it with orca automations show a-5 on the old machine, recreate it by hand if it is still wanted`),
		entry("orca:automation-by-hand:a-1", `Orca automation a-1 "na-1" of bot helper was not moved: its bot helper has no home in this section; read it with orca automations show a-1 on the old machine, recreate it by hand if it is still wanted`),
		entry("orca:automation-by-hand:a-2", `Orca automation a-2 "na-2" of bot helper was not moved: its bot helper has no home in this section; read it with orca automations show a-2 on the old machine, recreate it by hand if it is still wanted`),
		entry("orca:automation-by-hand:a-3", `Orca automation a-3 "na-3" of bot helper was not moved: its bot helper has no home in this section; read it with orca automations show a-3 on the old machine, recreate it by hand if it is still wanted`),
		entry("orca:automation-by-hand:a-4", `Orca automation a-4 "na-4" of bot other was not moved: its bot other is on a paired computer; read it with orca automations show a-4 on the old machine, recreate it by hand if it is still wanted`),
	}
}

func TestOrcaApply(t *testing.T) {
	useTempHome(t)
	dir := fakeOrcaCLI(t)
	home, state := os.Getenv("HOME"), os.Getenv("XDG_STATE_HOME")
	for _, cli := range []string{dir + "/orca-ide", ""} {
		t.Setenv("ORCA_CLI_COMMAND", cli)
		before := treeHash(t, state, home)
		for _, args := range [][]string{{"orca", "apply", "--dry-run"}, {"orca", "apply"}} {
			got, text := botRun(t, 0, orcaWant, args...)
			if got["status"] != "pending" || !reflect.DeepEqual(got["pending"], orcaPending()) || len(got["changes"].([]any)) != 0 ||
				len(got["conflicts"].([]any)) != 0 || len(got["failures"].([]any)) != 0 || len(got["blocked_by"].([]any)) != 0 {
				t.Errorf("%q with ORCA_CLI_COMMAND %q: %s", args, cli, text)
			}
		}
		if treeHash(t, state, home) != before {
			t.Errorf("apply wrote, ORCA_CLI_COMMAND %q", cli)
		}
	}
	// A real apply with a bot home and Orca reachable runs no Orca command.
	t.Setenv("ORCA_CLI_COMMAND", dir+"/orca-ide")
	both := `{"bots":[{"name":"helper","home":"~/.orca/bots/helper","memory":false,"skills":false,"tools":false}],` +
		`"items":[{"uid":"u","bot":"helper","status":"planned","title":"t"}]}`
	botRun(t, 0, both, "orca", "apply")
	if readFile(dir+"/calls")+readFile(dir+"/path-calls") != "" {
		t.Error("apply ran Orca")
	}
	if got, _ := botRun(t, 0, `{"items":[],"automations":[]}`, "orca", "apply"); got["status"] != "unchanged" {
		t.Errorf("empty section: %v", got)
	}
	// An agent that dropped every automation by deleting the key.
	if got, _ := botRun(t, 0, `{"items":[{"uid":"u","bot":"b","status":"planned","title":"t"}]}`, "orca", "apply"); got["status"] != "pending" || len(got["pending"].([]any)) != 1 {
		t.Errorf("no automations key: %v", got)
	}
	botRun(t, 1, `{"items":[{"uid":"u","bot":"b","status":"planned"},{"uid":"u","bot":"b","status":"planned"}],"automations":[]}`, "orca", "apply")

	// A bot home and an item in one section: the item waits for the bot,
	// so only the bot's entry is listed. A soul in a source not registered blocks the section, and no
	// Orca entry is listed.
	got, text := botRun(t, 0, both, "orca", "apply", "--dry-run")
	var ids []any
	for _, p := range got["pending"].([]any) {
		ids = append(ids, p.(map[string]any)["id"])
	}
	if got["status"] != "pending" || !reflect.DeepEqual(ids, []any{"orca:bot:helper"}) {
		t.Errorf("a bot and an item: %s", text)
	}
	// A real apply is logged as a write; a dry run is not.
	for _, tc := range []struct {
		args  []string
		write bool
	}{
		{[]string{"orca", "apply"}, true},
		{[]string{"orca", "apply", "--replace"}, true},
		{[]string{"orca", "apply", "--dry-run"}, false},
		{[]string{"orca", "apply", "-dry-run"}, false},
		{[]string{"orca", "apply", "--dry-run=true"}, false},
		{[]string{"orca", "export"}, false},
	} {
		if _, _, _, write := builtinWrite(tc.args); write != tc.write {
			t.Errorf("%q logged %v, want %v", tc.args, write, tc.write)
		}
	}
	blocked := strings.Replace(both, `"tools":false`, `"tools":false,"soul":{"source":"nowhere","path":"SOUL.md"}`, 1)
	if got, text := botRun(t, 4, blocked, "orca", "apply", "--dry-run"); got["status"] != "blocked" || len(got["pending"].([]any)) != 0 ||
		!reflect.DeepEqual(got["blocked_by"], []any{"register"}) {
		t.Errorf("blocked home: %s", text)
	}
}

func TestOrcaWalk(t *testing.T) {
	useTempHome(t)
	manifest := t.TempDir() + "/nutshell.json"
	var section map[string]any
	json.Unmarshal([]byte(orcaWant), &section)
	section["bots"] = []any{map[string]any{"name": "helper", "home": "~/.orca/bots/helper", "memory": false, "skills": false, "tools": false}}
	// Items, chats and recreated automations are tested in
	// orcacmd_apply_test.go; the walk keeps the manual entries.
	section["items"], section["closed_items"], section["chats"] = []any{}, []any{}, []any{}
	var manual []any
	for _, a := range section["automations"].([]any) {
		if id := a.(map[string]any)["id"]; id != "a-1" && id != "a-2" {
			manual = append(manual, a)
		}
	}
	section["automations"] = manual
	compact := mustJSON(section)
	writeManifest(t, manifest, `{"tool":"register","section":{"sources":[]}}`, `{"tool":"orca","section":`+compact+`}`)
	ids := func() (string, []any) {
		t.Helper()
		byTool, _ := plan(t, manifest)
		var ids []any
		for _, p := range byTool["orca"].Pending {
			ids = append(ids, p.(map[string]any)["id"])
		}
		return byTool["orca"].State, ids
	}
	// The owner created the bot, so Orca made its home; the automations it
	// cannot recreate are listed, each done on its own.
	orcaMade(t, os.Getenv("HOME")+"/.orca/bots/helper")
	newOrcaFake(t).answer("bot list --json", orcaListed("bot-b", "claude"))
	all := []any{"orca:bot-settings:helper"}
	all = append(all, "orca:automation-by-hand:a-5", "orca:event-automation:a-3", "orca:automation-by-hand:a-4")
	if state, got := ids(); state != "pending" || !reflect.DeepEqual(got, all) {
		t.Errorf("first plan: %s %v", state, got)
	}
	if got := callJSON(t, 1, "done", "orca:automation-by-hand:a-9", "--manifest", manifest); got["error"].(map[string]any)["code"] != "invalid_arguments" {
		t.Errorf("misspelled done: %v", got)
	}
	callJSON(t, 0, "done", "orca:automation-by-hand:a-5", "--manifest", manifest)
	for _, args := range [][]string{{"orca", "apply", "--manifest", manifest}, {"orca", "apply"}, {"orca", "apply"}} {
		got, text := botRun(t, 0, compact, args...)
		if strings.Contains(text, "orca:automation-by-hand:a-5") || len(got["pending"].([]any)) != len(all)-1 {
			t.Errorf("%q after one done: %s", args, text)
		}
	}
	rest := append([]any{all[0]}, all[2:]...)
	if state, got := ids(); state != "pending" || !reflect.DeepEqual(got, rest) {
		t.Errorf("after one done: %s %v", state, got)
	}
	for _, id := range rest {
		callJSON(t, 0, "done", id.(string), "--manifest", manifest)
	}
	if state, got := ids(); state != "done" || len(got) != 0 {
		t.Errorf("after all done: %s %v", state, got)
	}
	if got, text := botRun(t, 0, compact, "orca", "apply"); got["status"] != "unchanged" || len(got["pending"].([]any)) != 0 {
		t.Errorf("apply after all done: %s", text)
	}

	// The bot tool is part of orca now: a manifest with a bot section is
	// refused like any section of a tool nutshell does not have.
	writeManifest(t, manifest, `{"tool":"bot","section":{"bots":[]}}`)
	if got := callJSON(t, 1, "plan", "--manifest", manifest); !strings.Contains(mustJSON(got), "bot is not a nutshell tool") {
		t.Errorf("bot section: %v", got)
	}
}
