// Layer 2 (tools) keeps rebuild notes with nutshell rebuild, in a temporary
// HOME with a fake crontab. TestRebuildScan: scan lists every candidate of
// every kind by name and place (user units and links to units elsewhere,
// drop-ins, launchd agents, each registered tools source, everything in
// ~/.local/bin with link targets, the crontab, autostart entries), skips
// only alias and .wants links and content sources, never lists a bot's
// tools/ (it moves with the bot), tolerates unreadable files and prints no
// content.
// TestRebuildNoteShape: a note needs the five headings exactly, once each,
// in order, each with text; a title, ### sub-headings and fenced code are
// allowed, any other ## heading is refused; a name that differs from a
// stored one only in case and a flag another subcommand takes are refused;
// storing the same note again is unchanged; unseen covered ids and
// credential-looking lines are reported, not refused. TestRebuildStates:
// notes, skip marks and forget move candidates between noted, skipped and
// missing. TestRebuildApply: export carries notes, skips and missing
// candidates; apply reports one manual pending entry per note and missing
// candidate, writes nothing, and show reads a note from the store or from a
// manifest. TestRebuildWalk: plan lists what is still to write and what to
// rebuild; done clears entries for good. TestRebuildLog: note, skip and
// forget are logged without content, reads are not logged.
// Run go test -run '^TestRebuild'.
package cmd

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

// rebuildFixture lays out candidates of every kind in HOME, each file with
// a marker, registers a tools source and a content source, and puts a fake
// crontab with one job first on PATH.
func rebuildFixture(t *testing.T) {
	t.Helper()
	home := os.Getenv("HOME")
	units := home + "/.config/systemd/user"
	for _, f := range []string{units + "/relay.service", units + "/pipewire.service.d/override.conf", home + "/dotfiles/linked.service",
		home + "/Library/LaunchAgents/com.example.agent.plist", home + "/.orca/bots/helper/tools/relay/relay.py",
		home + "/.orca/bots/helper/tools/backup/backup.py", home + "/.orca/bots/helper/tools/notes.sh", home + "/.local/bin/mytool",
		home + "/.local/lib/pkg/run.js", home + "/.config/autostart/clock.desktop"} {
		writeFile(t, f, "MARKER-"+f)
	}
	os.MkdirAll(units+"/default.target.wants", 0755)
	for name, kind := range map[string]string{"mine": "tools", "notes": "content"} {
		os.MkdirAll(home+"/src/"+name, 0755)
		callJSON(t, 0, "register", name, "--kind", kind, "--path", home+"/src/"+name)
	}
	for link, target := range map[string]string{units + "/relay-alias.service": "relay.service",
		units + "/default.target.wants/relay.service": "../relay.service", units + "/linked.service": home + "/dotfiles/linked.service",
		home + "/.local/bin/installed": "../lib/pkg/run.js"} {
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
	}
	cron := t.TempDir()
	writeFile(t, cron+"/crontab", "#!/bin/sh\nprintf '# a comment\\n\\n* * * * * MARKER-cron\\n'\n")
	os.Chmod(cron+"/crontab", 0755)
	t.Setenv("PATH", cron+":"+os.Getenv("PATH"))
}

// rebuildCandidates is what scan lists for rebuildFixture, all missing.
func rebuildCandidates() []any {
	c := func(id, kind, location string, extra ...string) any {
		m := map[string]any{"id": id, "kind": kind, "location": location, "state": "missing"}
		if len(extra) > 0 {
			m["link_target"] = extra[0]
		}
		return m
	}
	return []any{
		c("systemd-user:linked.service", "systemd-user", "~/.config/systemd/user/linked.service", "~/dotfiles/linked.service"),
		c("systemd-user:relay.service", "systemd-user", "~/.config/systemd/user/relay.service"),
		c("systemd-dropin:pipewire.service/override.conf", "systemd-dropin", "~/.config/systemd/user/pipewire.service.d/override.conf"),
		c("launchd:com.example.agent.plist", "launchd", "~/Library/LaunchAgents/com.example.agent.plist"),
		c("tool-source:mine", "tool-source", "~/src/mine"),
		c("local-bin:installed", "local-bin", "~/.local/bin/installed", "~/.local/lib/pkg/run.js"),
		c("local-bin:mytool", "local-bin", "~/.local/bin/mytool"),
		c("crontab:user", "crontab", "crontab -l"),
		c("autostart:clock.desktop", "autostart", "~/.config/autostart/clock.desktop"),
	}
}

// goodNote is a valid note: a title, the five parts, a sub-heading and a
// fenced block holding a ## line.
const goodNote = "# Relay\n\n## What the user wants\n- \"keep it quiet\" (owner, 2026-12-24)\n\n### Inference\nIt should survive reboots.\n\n" +
	"## Purpose\nForward messages.\n\n## End-to-end behaviour\nA message arrives in the chat.\n\n" +
	"## How to verify\n1. Send one.\n```\n## not a heading\n```\n\n## What a rewrite cannot recover\nnone\n"

// saveNote writes text to a file and stores it under name with covers.
func saveNote(t *testing.T, want int, name, text string, covers ...string) map[string]any {
	t.Helper()
	file := t.TempDir() + "/note.md"
	writeFile(t, file, text)
	args := []string{"rebuild", "note", name, "--file", file}
	for _, c := range covers {
		args = append(args, "--covers", c)
	}
	got, _ := botRun(t, want, "", args...)
	return got
}

func TestRebuildScan(t *testing.T) {
	useTempHome(t)
	rebuildFixture(t)
	home := os.Getenv("HOME")
	for _, f := range []string{home + "/.config/systemd/user/relay.service", home + "/.local/bin/mytool", home + "/.orca/bots/helper/tools/notes.sh"} {
		os.Chmod(f, 0)
		t.Cleanup(func() { os.Chmod(f, 0644) })
	}
	got, text := botRun(t, 0, "", "rebuild", "scan")
	if !reflect.DeepEqual(got["candidates"], rebuildCandidates()) {
		t.Errorf("scan:\n%s", text)
	}
	if strings.Contains(text, "MARKER") || strings.Contains(readFile(os.Getenv("XDG_STATE_HOME")+"/nutshell/log.jsonl"), "MARKER") {
		t.Errorf("content reached the output or the log: %s", text)
	}
	// A crontab with only comments and blank lines, as crontab -e leaves it,
	// has no job, so it is no candidate.
	cron := t.TempDir()
	writeFile(t, cron+"/crontab", "#!/bin/sh\nprintf '# m h dom mon dow command\\n\\n'\n")
	os.Chmod(cron+"/crontab", 0755)
	t.Setenv("PATH", cron+":"+os.Getenv("PATH"))
	if got, _ := botRun(t, 0, "", "rebuild", "scan"); strings.Contains(fmtJSON(got), "crontab:user") {
		t.Errorf("a comments-only crontab is a candidate: %v", got)
	}
	// Without a crontab job there is no crontab candidate.
	useTempHome(t)
	if got, _ := botRun(t, 0, "", "rebuild", "scan"); !reflect.DeepEqual(got["candidates"], []any{}) {
		t.Errorf("empty home: %v", got)
	}
}

func TestRebuildNoteShape(t *testing.T) {
	useTempHome(t)
	rebuildFixture(t)
	refused := func(text, words string) {
		t.Helper()
		got := saveNote(t, 1, "relay", text, "systemd-user:relay.service")
		if e, _ := got["error"].(map[string]any); e["code"] != "invalid_arguments" || !strings.Contains(e["message"].(string), words) {
			t.Errorf("want refusal naming %q, got %v", words, got)
		}
	}
	refused(strings.Replace(goodNote, "## Purpose\nForward messages.\n\n", "", 1), "## Purpose")
	refused(strings.Replace(strings.Replace(goodNote, "## Purpose", "## X", 1), "## How to verify", "## Purpose", 1), "## X")
	refused(strings.Replace(goodNote, "## Purpose\nForward messages.\n", "## Purpose\n\n", 1), "## Purpose")
	refused(strings.Replace(goodNote, "End-to-end behaviour", "End-to-end behavior", 1), "End-to-end behavior")
	refused(goodNote+"\n## Lessons\nmore\n", "## Lessons")
	// A ~~~ line inside a ``` block does not close it.
	if got := saveNote(t, 0, "fenced", strings.Replace(goodNote, "## not a heading", "~~~\n## not a heading either", 1), "systemd-user:relay.service"); got["status"] != "changed" {
		t.Errorf("mixed fences: %v", got)
	}
	refused(strings.Replace(goodNote, "## What the user wants", "## Purpose\nx\n\n## What the user wants", 1), "## Purpose")
	swapped := strings.Replace(strings.Replace(strings.Replace(goodNote, "## Purpose", "## SWAP", 1), "## End-to-end behaviour", "## Purpose", 1),
		"## SWAP", "## End-to-end behaviour", 1)
	refused(swapped, "## End-to-end behaviour is out of order")
	if got := saveNote(t, 1, "bad name!", goodNote); got["error"] == nil {
		t.Errorf("bad name accepted: %v", got)
	}

	got := saveNote(t, 0, "relay", goodNote, "systemd-user:relay.service", "tool-source:mine", "elsewhere:thing")
	if got["status"] != "changed" || !reflect.DeepEqual(got["not_seen"], []any{"elsewhere:thing"}) {
		t.Errorf("valid note: %v", got)
	}
	if got := saveNote(t, 0, "relay", goodNote, "tool-source:mine", "elsewhere:thing", "systemd-user:relay.service"); got["status"] != "unchanged" {
		t.Errorf("same note again: %v", got)
	}
	// With the note stored, a flag another subcommand takes is the only
	// reason left for a refusal.
	for _, args := range [][]string{{"rebuild", "forget", "relay", "--covers", "x"}, {"rebuild", "show", "relay", "--file", "f"},
		{"rebuild", "skip", "x", "--reason", "r", "--covers", "y"}, {"rebuild", "apply", "--covers", "x"}} {
		if got, _ := botRun(t, 1, "{}", args...); got["error"].(map[string]any)["code"] != "invalid_arguments" {
			t.Errorf("%q: %v", args, got)
		}
	}
	if got := saveNote(t, 0, "relay", goodNote, "tool-source:mine"); got["status"] != "changed" {
		t.Errorf("other covers: %v", got)
	}
	// Names that differ only in case would share one file on macOS.
	if got := saveNote(t, 1, "Relay", goodNote, "tool-source:mine"); got["error"] == nil ||
		!strings.Contains(got["error"].(map[string]any)["message"].(string), "relay") {
		t.Errorf("a name differing only in case: %v", got)
	}
	secretNote := strings.Replace(goodNote, "none\n", "- the app secret, set in the CLI\n", 1)
	got = saveNote(t, 0, "relay", secretNote, "tool-source:mine")
	lines := strings.Split(secretNote, "\n")
	want := 0
	for i, l := range lines {
		if strings.Contains(l, "app secret") {
			want = i + 1
		}
	}
	if got["status"] != "changed" || !reflect.DeepEqual(got["may_hold_credentials"], []any{float64(want)}) {
		t.Errorf("credential line: %v", got)
	}
}

// states maps each candidate id to its state in a fresh scan.
func rebuildStates(t *testing.T) map[string]string {
	t.Helper()
	got, _ := botRun(t, 0, "", "rebuild", "scan")
	states := map[string]string{}
	for _, c := range got["candidates"].([]any) {
		c := c.(map[string]any)
		states[c["id"].(string)] = c["state"].(string)
	}
	return states
}

func TestRebuildStates(t *testing.T) {
	useTempHome(t)
	rebuildFixture(t)
	saveNote(t, 0, "relay", goodNote, "systemd-user:relay.service", "tool-source:mine")
	if got, _ := botRun(t, 0, "", "rebuild", "skip", "local-bin:installed", "--reason", "an installer's link"); got["status"] != "changed" {
		t.Errorf("skip: %v", got)
	}
	if got, _ := botRun(t, 0, "", "rebuild", "skip", "local-bin:installed", "--reason", "an installer's link"); got["status"] != "unchanged" {
		t.Errorf("skip again: %v", got)
	}
	s := rebuildStates(t)
	if s["systemd-user:relay.service"] != "noted" || s["tool-source:mine"] != "noted" || s["local-bin:installed"] != "skipped" || s["local-bin:mytool"] != "missing" {
		t.Errorf("states: %v", s)
	}
	scan, _ := botRun(t, 0, "", "rebuild", "scan")
	for _, c := range scan["candidates"].([]any) {
		c := c.(map[string]any)
		if c["id"] == "systemd-user:relay.service" && c["note"] != "relay" || c["id"] == "local-bin:installed" && c["reason"] != "an installer's link" {
			t.Errorf("candidate facts: %v", c)
		}
	}
	botRun(t, 0, "", "rebuild", "forget", "relay")
	botRun(t, 0, "", "rebuild", "forget", "local-bin:installed")
	if got, _ := botRun(t, 0, "", "rebuild", "forget", "relay"); got["status"] != "unchanged" {
		t.Errorf("forget again: %v", got)
	}
	for id, state := range rebuildStates(t) {
		if state != "missing" {
			t.Errorf("%s after forget: %s", id, state)
		}
	}
}

// rebuildSection writes a note, a skip mark and leaves the rest missing,
// and returns the export.
func rebuildSection(t *testing.T) (map[string]any, string) {
	t.Helper()
	saveNote(t, 0, "relay", goodNote, "systemd-user:relay.service", "tool-source:mine")
	botRun(t, 0, "", "rebuild", "skip", "local-bin:installed", "--reason", "an installer's link")
	return botRun(t, 0, "", "rebuild", "export")
}

func TestRebuildApply(t *testing.T) {
	useTempHome(t)
	rebuildFixture(t)
	got, section := rebuildSection(t)
	notes := got["notes"].([]any)
	if len(notes) != 1 || notes[0].(map[string]any)["text"] != goodNote ||
		!reflect.DeepEqual(notes[0].(map[string]any)["covers"], []any{"systemd-user:relay.service", "tool-source:mine"}) ||
		!reflect.DeepEqual(got["skips"], []any{map[string]any{"id": "local-bin:installed", "reason": "an installer's link"}}) {
		t.Errorf("export: %s", section)
	}
	var missing []any
	for _, c := range rebuildCandidates() {
		c := c.(map[string]any)
		if id := c["id"].(string); id != "systemd-user:relay.service" && id != "tool-source:mine" && id != "local-bin:installed" {
			missing = append(missing, map[string]any{"id": id, "location": c["location"]})
		}
	}
	if !reflect.DeepEqual(got["missing"], missing) {
		t.Errorf("missing: %v", got["missing"])
	}

	home := os.Getenv("HOME")
	before := treeHash(t, "", home)
	want := []any{map[string]any{"id": "rebuild:relay", "manual": true, "need": "rebuild relay from its note (nutshell rebuild show relay --manifest <file>), " +
		"confirm it with the note's checks under How to verify, then run nutshell done rebuild:relay --manifest <file>"}}
	for _, m := range missing {
		m := m.(map[string]any)
		want = append(want, map[string]any{"id": "rebuild:missing:" + m["id"].(string), "manual": true,
			"need": "no rebuild note was written for " + m["id"].(string) + " at " + m["location"].(string) + ": on the machine that has it, " +
				"write one (nutshell rebuild note) or mark it skipped (nutshell rebuild skip) and export again; elsewhere, ask the user whether and how it " +
				"should be rebuilt, then run nutshell done rebuild:missing:" + m["id"].(string) + " --manifest <file>"})
	}
	for _, args := range [][]string{{"rebuild", "apply", "--dry-run"}, {"rebuild", "apply"}} {
		got, text := botRun(t, 0, section, args...)
		if got["status"] != "pending" || !reflect.DeepEqual(got["pending"], want) || len(got["changes"].([]any)) != 0 {
			t.Errorf("%q: %s", args, text)
		}
	}
	if treeHash(t, "", home) != before {
		t.Error("apply wrote")
	}
	if got, _ := botRun(t, 0, `{"notes":[]}`, "rebuild", "apply"); got["status"] != "unchanged" {
		t.Errorf("section without skips and missing: %v", got)
	}

	// show reads the store, or a manifest's section on a home with none.
	if got, _ := botRun(t, 0, "", "rebuild", "show", "relay"); got["text"] != goodNote {
		t.Errorf("show: %v", got)
	}
	manifest := t.TempDir() + "/nutshell.json"
	writeManifest(t, manifest, `{"tool":"rebuild","section":`+strings.TrimSpace(section)+`}`)
	useTempHome(t)
	if got, _ := botRun(t, 0, "", "rebuild", "show", "relay", "--manifest", manifest); got["text"] != goodNote {
		t.Errorf("show from manifest: %v", got)
	}
	if got, _ := botRun(t, 1, "", "rebuild", "show", "relay"); got["error"] == nil {
		t.Errorf("show without a note: %v", got)
	}
}

func TestRebuildWalk(t *testing.T) {
	useTempHome(t)
	rebuildFixture(t)
	_, section := rebuildSection(t)
	manifest := t.TempDir() + "/nutshell.json"
	writeManifest(t, manifest, `{"tool":"rebuild","section":`+strings.TrimSpace(section)+`}`)
	ids := func() (string, []string) {
		t.Helper()
		byTool, _ := plan(t, manifest)
		var ids []string
		for _, p := range byTool["rebuild"].Pending {
			ids = append(ids, p.(map[string]any)["id"].(string))
		}
		return byTool["rebuild"].State, ids
	}
	state, all := ids()
	if state != "pending" || len(all) != 7 || all[0] != "rebuild:relay" || !strings.HasPrefix(all[1], "rebuild:missing:") {
		t.Errorf("first plan: %s %v", state, all)
	}
	callJSON(t, 0, "done", "rebuild:relay", "--manifest", manifest)
	for range 2 {
		if got, text := botRun(t, 0, section, "rebuild", "apply"); strings.Contains(text, `"rebuild:relay"`) || len(got["pending"].([]any)) != 6 {
			t.Errorf("apply after done: %s", text)
		}
	}
	for _, id := range all[1:] {
		callJSON(t, 0, "done", id, "--manifest", manifest)
	}
	if state, left := ids(); state != "done" || len(left) != 0 {
		t.Errorf("after all done: %s %v", state, left)
	}

	// On the old machine, a fresh export lists exactly what is still to write.
	saveNote(t, 0, "tools", goodNote, "local-bin:mytool")
	_, section = botRun(t, 0, "", "rebuild", "export")
	var export struct{ Missing []struct{ ID string } }
	json.Unmarshal([]byte(section), &export)
	var left []string
	for _, m := range export.Missing {
		left = append(left, m.ID)
	}
	if strings.Join(left, " ") != "systemd-user:linked.service systemd-dropin:pipewire.service/override.conf launchd:com.example.agent.plist crontab:user autostart:clock.desktop" {
		t.Errorf("still to write: %v", left)
	}
}

func TestRebuildLog(t *testing.T) {
	useTempHome(t)
	rebuildFixture(t)
	saveNote(t, 0, "relay", goodNote, "systemd-user:relay.service")
	botRun(t, 0, "", "rebuild", "skip", "local-bin:installed", "--reason", "MARKER-reason")
	botRun(t, 0, "", "rebuild", "forget", "local-bin:installed")
	_, section := botRun(t, 0, "", "rebuild", "export")
	botRun(t, 0, "", "rebuild", "scan")
	botRun(t, 0, "", "rebuild", "show", "relay")
	botRun(t, 0, section, "rebuild", "apply")
	botRun(t, 0, section, "rebuild", "apply", "--dry-run")
	log := callJSON(t, 0, "log")
	if got := logLines(log, "rebuild"); !reflect.DeepEqual(got, []string{"note … --file … --covers …", "skip … --reason …", "forget …"}) {
		t.Errorf("log: %q", got)
	}
	data := readFile(os.Getenv("XDG_STATE_HOME") + "/nutshell/log.jsonl")
	if strings.Contains(data, "MARKER") || strings.Contains(data, "keep it quiet") {
		t.Errorf("content in the log: %s", data)
	}
}

func fmtJSON(v any) string {
	data, _ := json.Marshal(v)
	return string(data)
}
