// Layer 2 (tools) restores Orca bot homes with orca apply, in temporary
// HOMEs (machine A, then machine B) with fake orca commands that fail the
// test if nutshell ever runs them; on B the home is first made as Orca
// makes it when the owner creates the bot (bot.json, AGENTS.md, CLAUDE.md).
// TestBotRoundTrip: the section exported on A, with A's memory, skills and
// tools copied by the test into the carried folder and A made unreadable,
// restores on B a SOUL.md link into botsoul and every carried file
// byte-identical with its executable bit, withholds the credential files,
// leaves Orca's files as they are, writes nothing outside the home and
// nutshell's state, records the link and the bot, and exports the same bot
// again; the dry run before it reports the same and writes nothing, and no
// file content reaches the log. TestBotNoSoul: a bot whose SOUL.md is in no
// source restores its memory, skills and tools without a SOUL.md.
// TestBotBeforeOrca: until Orca made the home (its bot.json names the bot)
// apply writes nothing there and keeps a tool-checked entry with the
// purpose to give Orca; a bot.json of another bot, or one Orca did not
// write, fails the bot; without ORCA_CLI_COMMAND a restored home leaves one
// tool-checked entry saying Orca was not asked. TestBotWalk: plan shows the
// section pending on the bot's entry, which done refuses, then to-do once
// Orca made the home, then, with Orca listing the bot, pending on its
// settings entry until done marks it; apply, through the manifest or
// directly, is then unchanged;
// the bot's own edits after the restore are never compared or rolled back,
// even with --replace. TestBotRecordsKept: restoring a home keeps every
// other record of orca.json and the bot record's Orca fields; a changed
// home resets only restored and archived. TestBotSoulOwner: link never
// lists, exports or adds a bot's SOUL.md, recorded or not.
// TestBotConflicts: Orca's own SOUL.md and MEMORY.md in the home are
// conflicts and stay; --replace backs them up first; Orca's other files
// stay as they are either way. TestBotRefusals: an unregistered soul source
// blocks the section; a missing, misplaced or linked carried folder and a
// bad home fail and write nothing for that bot while other bots go on;
// each dry run reports what the real apply does. Run go test -run '^TestBot'.
package cmd

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Boy1ngChen/nutshell/internal/credfile"
)

// orcaFiles are what Orca writes into the home of the bot named when it
// creates the bot, besides its own SOUL.md and MEMORY.md.
func orcaFiles(bot string) map[string]string {
	return map[string]string{"bot.json": `{"id":"bot-b","name":"` + bot + `","agent":"claude","avatar":"mascot:H1","members":[]}`,
		"AGENTS.md": "# " + bot + "\nOrca writes this file.\n", "CLAUDE.md": "@AGENTS.md\n"}
}

// orcaMade writes into home what Orca writes when the owner creates the bot
// named by the home's folder there; nutshell must leave these files as they
// are.
func orcaMade(t *testing.T, home string) {
	t.Helper()
	for name, content := range orcaFiles(filepath.Base(home)) {
		writeFile(t, home+"/"+name, content)
	}
}

// noOrca is the one pending entry of an apply without ORCA_CLI_COMMAND
// once Orca made a home.
var noOrca = []any{map[string]any{"id": "orca:unreachable", "manual": false,
	"need": "run nutshell orca apply from an Orca terminal while Orca runs, so it can check the bots in Orca: $ORCA_CLI_COMMAND is not set"}}

// orcaUntouched fails the test when Orca's files in home changed.
func orcaUntouched(t *testing.T, home string) {
	t.Helper()
	for name, content := range orcaFiles(filepath.Base(home)) {
		if readFile(home+"/"+name) != content {
			t.Errorf("%s changed", name)
		}
	}
}

// botMove moves the bot helper by hand: machine A gets the fixture, with
// SOUL.md linked into botsoul or, unless linked, a plain file; its section
// is exported; the test copies MEMORY.md, memory/, skills/ and tools/ into
// <root>/bots/helper and makes A's home unreadable; machine B starts with
// botsoul registered at the same place, <root> recorded, and the home Orca
// made when the owner created the bot (orcaMade). It returns the
// section, the carried folder, the soul file and B's bot home.
func botMove(t *testing.T, linked bool) (section, carried, soul, home string) {
	t.Helper()
	useTempHome(t)
	soul = botSoulSource(t)
	homeA := os.Getenv("HOME") + "/.orca/bots/helper"
	if linked {
		botFixture(t, homeA, soul)
	} else {
		botFixture(t, homeA, "")
	}
	_, section = botRun(t, 0, "", "orca", "export")
	root := t.TempDir()
	carried = root + "/bots/helper"
	copyTree(t, homeA, carried, "MEMORY.md", "memory", "skills", "tools")
	if err := os.Chmod(homeA, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(homeA, 0755) })
	useTempHome(t)
	callJSON(t, 0, "register", "botsoul", "--kind", "content", "--path", strings.TrimSuffix(soul, "/bots/helper/SOUL.md"))
	botRun(t, 0, `{"sources":[]}`, "register", "apply", "--root", root)
	home = os.Getenv("HOME") + "/.orca/bots/helper"
	orcaMade(t, home)
	return section, carried, soul, home
}

// copyTree copies names from one folder to another as cp -a would: folders,
// files with their modes, and links as links.
func copyTree(t *testing.T, from, to string, names ...string) {
	t.Helper()
	for _, name := range names {
		err := filepath.WalkDir(from+"/"+name, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(from, path)
			dest := to + "/" + rel
			info, _ := d.Info()
			if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
				return err
			}
			switch {
			case d.IsDir():
				return os.MkdirAll(dest, 0755)
			case d.Type()&fs.ModeSymlink != 0:
				target, _ := os.Readlink(path)
				return os.Symlink(target, dest)
			}
			data, _ := os.ReadFile(path)
			if err := os.WriteFile(dest, data, 0600); err != nil {
				return err
			}
			return os.Chmod(dest, info.Mode().Perm())
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// sameCarried checks that every regular file in the carried folder is in the
// home byte for byte with the same executable bit, except the credential
// files, which must be absent.
func sameCarried(t *testing.T, carried, home string) {
	t.Helper()
	filepath.WalkDir(carried, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		rel, _ := filepath.Rel(carried, path)
		got, err := os.Lstat(home + "/" + rel)
		if strings.Contains(rel, "__pycache__/") {
			if err == nil {
				t.Errorf("Python cache %s was copied", rel)
			}
			return nil
		}
		if credfile.Match(rel) {
			if err == nil {
				t.Errorf("credential file %s was copied", rel)
			}
			return nil
		}
		want, _ := d.Info()
		if err != nil || !got.Mode().IsRegular() || readFile(home+"/"+rel) != readFile(path) || got.Mode()&0111 != want.Mode()&0111 {
			t.Errorf("%s differs: %v", rel, err)
		}
		return nil
	})
}

func TestBotRoundTrip(t *testing.T) {
	fakeOrca(t)
	section, carried, soul, home := botMove(t, true)
	homeB, state := os.Getenv("HOME"), os.Getenv("XDG_STATE_HOME")+"/nutshell"

	before := treeHash(t, "", homeB)
	dry, _ := botRun(t, 0, section, "orca", "apply", "--dry-run")
	if treeHash(t, "", homeB) != before {
		t.Error("the dry run wrote")
	}
	got, text := botRun(t, 0, section, "orca", "apply")
	for _, key := range []string{"status", "changes", "conflicts", "failures", "pending", "withheld_files", "skipped_entries"} {
		if !reflect.DeepEqual(dry[key], got[key]) {
			t.Errorf("dry run %s: %v, apply %v", key, dry[key], got[key])
		}
	}
	if got["status"] != "pending" || !reflect.DeepEqual(got["pending"], noOrca) {
		t.Errorf("apply: %s", text)
	}
	if target, _ := os.Readlink(home + "/SOUL.md"); target != soul {
		t.Errorf("SOUL.md links to %q", target)
	}
	sameCarried(t, carried, home)
	var withheld []any
	for _, name := range botCredentials {
		withheld = append(withheld, map[string]any{"bot": "helper", "path": "memory/creds/" + name})
	}
	withheld = append(withheld, map[string]any{"bot": "helper", "path": "memory/id_mapping.md"},
		map[string]any{"bot": "helper", "path": "tools/relay/.env"})
	skipped := []any{map[string]any{"bot": "helper", "path": "memory/latest.md", "reason": "not a regular file or folder"}}
	if !reflect.DeepEqual(got["withheld_files"], withheld) || !reflect.DeepEqual(got["skipped_entries"], skipped) {
		t.Errorf("withheld %v, skipped %v", got["withheld_files"], got["skipped_entries"])
	}
	changes := got["changes"].([]any)
	if first := changes[0].(map[string]any); first["path"] != home+"/SOUL.md" || first["action"] != "link" || first["bot"] != "helper" {
		t.Errorf("first change: %v", first)
	}
	for _, c := range changes[1:] {
		if c := c.(map[string]any); c["action"] != "copy" || !strings.HasPrefix(c["path"].(string), home+"/") {
			t.Errorf("change: %v", c)
		}
	}
	// Orca's files as Orca wrote them, nothing else of Orca's, and nothing
	// outside the home and the state.
	orcaUntouched(t, home)
	for _, name := range []string{".agents", ".claude", "webhook-calls"} {
		if _, err := os.Lstat(home + "/" + name); err == nil {
			t.Errorf("%s was written", name)
		}
	}
	filepath.WalkDir(homeB, func(path string, d fs.DirEntry, err error) error {
		switch {
		case path == homeB || path == homeB+"/.orca" || path == homeB+"/.orca/bots":
		case strings.HasPrefix(path, home), strings.HasPrefix(path, homeB+"/STATE_HOME"):
		default:
			t.Errorf("written outside the home: %s", path)
		}
		return nil
	})
	if managed := readFile(state + "/managed.json"); !strings.Contains(managed, `"path": "`+home+`/SOUL.md"`) {
		t.Errorf("managed.json: %s", managed)
	}
	if bots := readFile(state + "/orca.json"); !strings.Contains(bots, `"name": "helper"`) || !strings.Contains(bots, `"home": "~/.orca/bots/helper"`) ||
		!strings.Contains(bots, `"restored": true`) {
		t.Errorf("orca.json: %s", bots)
	}
	// B exports the same bot.
	exported, _ := botRun(t, 0, "", "orca", "export")
	b := exported["bots"].([]any)[0].(map[string]any)
	var a map[string]any
	if err := json.Unmarshal([]byte(section), &a); err != nil {
		t.Fatal(err)
	}
	aBot := a["bots"].([]any)[0].(map[string]any)
	for _, key := range []string{"name", "home", "soul", "memory", "skills", "tools"} {
		if !reflect.DeepEqual(aBot[key], b[key]) {
			t.Errorf("B exports %s %v, A exported %v", key, b[key], aBot[key])
		}
	}
	// The log names the paths and holds no file content.
	log := readFile(state + "/log.jsonl")
	if !strings.Contains(log, home+"/SOUL.md") || !strings.Contains(log, home+"/memory/notes.md") || strings.Contains(log, "MARKER") {
		t.Errorf("log: %s", log)
	}
	if strings.Contains(text, "MARKER") {
		t.Errorf("file content in the outcome: %s", text)
	}
	// A second apply changes nothing.
	if again, _ := botRun(t, 0, section, "orca", "apply"); again["status"] != "pending" || len(again["changes"].([]any)) != 0 {
		t.Errorf("second apply: %v", again)
	}
}

func TestBotNoSoul(t *testing.T) {
	fakeOrca(t)
	section, carried, _, home := botMove(t, false)
	if strings.Contains(section, `"soul"`) {
		t.Fatalf("a plain SOUL.md was exported: %s", section)
	}
	got, text := botRun(t, 0, section, "orca", "apply")
	if got["status"] != "pending" || !reflect.DeepEqual(got["pending"], noOrca) {
		t.Errorf("apply: %s", text)
	}
	if _, err := os.Lstat(home + "/SOUL.md"); err == nil {
		t.Error("SOUL.md was written")
	}
	sameCarried(t, carried, home)
	if bots := readFile(os.Getenv("XDG_STATE_HOME") + "/nutshell/orca.json"); !strings.Contains(bots, `"restored": true`) {
		t.Errorf("orca.json: %s", bots)
	}
}

func TestBotWalk(t *testing.T) {
	fakeOrca(t)
	section, carried, _, home := botMove(t, true)
	state := os.Getenv("XDG_STATE_HOME") + "/nutshell"
	manifest := t.TempDir() + "/nutshell.json"
	writeManifest(t, manifest, `{"tool":"register","section":{"sources":[{"name":"botsoul","kind":"content"}]}}`,
		`{"tool":"orca","section":`+section+`}`)
	pendingIDs := func(p planned) []any {
		var ids []any
		for _, e := range p.Pending {
			ids = append(ids, e.(map[string]any)["id"])
		}
		return ids
	}
	// Before the owner creates the bot, its entry is checked by the tool:
	// done refuses it, and nothing would change.
	os.Remove(home + "/bot.json")
	byTool, _ := plan(t, manifest)
	if p := byTool["orca"]; p.State != "pending" || len(p.WouldChange) != 0 || !reflect.DeepEqual(pendingIDs(p), []any{"orca:bot:helper"}) {
		t.Errorf("before the bot: %+v", p)
	}
	if got := callJSON(t, 1, "done", "orca:bot:helper", "--manifest", manifest); got["error"].(map[string]any)["code"] != "invalid_arguments" {
		t.Errorf("done before the bot: %v", got)
	}
	orcaMade(t, home)
	f := newOrcaFake(t)
	f.answer("bot list --json", orcaListed("bot-b", "claude"))
	byTool, _ = plan(t, manifest)
	if p := byTool["orca"]; p.State != "to-do" || len(p.WouldChange) == 0 || !reflect.DeepEqual(pendingIDs(p), []any{"orca:bot-settings:helper"}) {
		t.Errorf("before apply: %+v", p)
	}
	if got, text := botRun(t, 0, "", "orca", "apply", "--manifest", manifest); got["status"] != "pending" {
		t.Errorf("apply: %s", text)
	}
	if got := callJSON(t, 0, "done", "orca:bot-settings:helper", "--manifest", manifest); got["status"] != "changed" {
		t.Errorf("done: %v", got)
	}
	unchanged := func(when string, args ...string) {
		t.Helper()
		in := ""
		if !strings.Contains(strings.Join(args, " "), "--manifest") {
			in = section
		}
		if got, text := botRun(t, 0, in, append([]string{"orca", "apply"}, args...)...); got["status"] != "unchanged" ||
			len(got["changes"].([]any)) != 0 || len(got["pending"].([]any)) != 0 {
			t.Errorf("%s, apply %q: %s", when, args, text)
		}
	}
	if got := states(t, manifest); got != "register:done orca:done" {
		t.Errorf("after apply: %s", got)
	}
	unchanged("after apply", "--manifest", manifest)
	unchanged("after apply")
	unchanged("after apply, again")

	// The bot edits its memory and the carried folder goes: still done, and
	// nothing is compared or rolled back, not even with --replace.
	writeFile(t, home+"/MEMORY.md", "edited by the bot\n")
	writeFile(t, home+"/memory/new.md", "a new note\n")
	writeFile(t, home+"/skills/alpha/SKILL.md", "edited skill\n")
	if err := os.RemoveAll(carried); err != nil {
		t.Fatal(err)
	}
	if got := states(t, manifest); got != "register:done orca:done" {
		t.Errorf("after the bot's edits: %s", got)
	}
	unchanged("after the bot's edits")
	unchanged("after the bot's edits", "--replace")
	if readFile(home+"/MEMORY.md") != "edited by the bot\n" || readFile(home+"/skills/alpha/SKILL.md") != "edited skill\n" {
		t.Error("the bot's edits were rolled back")
	}
	if _, err := os.Stat(state + "/backups"); err == nil {
		t.Error("a backup was made")
	}

	// link leaves the bot's SOUL.md to bot.
	if got := callJSON(t, 0, "link", "list"); len(got["links"].([]any)) != 0 {
		t.Errorf("link list: %v", got)
	}
	if got := callJSON(t, 0, "link", "export"); len(got["links"].([]any)) != 0 {
		t.Errorf("link export: %v", got)
	}
}

func TestBotBeforeOrca(t *testing.T) {
	fakeOrca(t)
	section, _, soul, home := botMove(t, true)
	state := os.Getenv("XDG_STATE_HOME") + "/nutshell"
	os.RemoveAll(home)
	want := []any{map[string]any{"id": "orca:bot:helper", "manual": false, "need": "create the bot helper in Orca (Bots, +, New bot, Start from scratch) " +
		`with the purpose "MARKER-soul", then run nutshell orca apply again; Orca makes its home at ~/.orca/bots/helper, ` +
		"or, if a folder of that name is already there, in another folder: then set this bot's home in the manifest to that folder"}}
	for _, args := range [][]string{{"--dry-run"}, {}} {
		got, text := botRun(t, 0, section, append([]string{"orca", "apply"}, args...)...)
		if got["status"] != "pending" || len(got["changes"].([]any)) != 0 || !reflect.DeepEqual(got["pending"], want) {
			t.Errorf("before the bot %q: %s", args, text)
		}
		if _, err := os.Lstat(home); err == nil {
			t.Errorf("before the bot %q: the home was made", args)
		}
	}
	if strings.Contains(readFile(state+"/orca.json"), "helper") {
		t.Error("recorded before the bot")
	}
	// The purpose is read only from a soul file inside its source.
	source := strings.TrimSuffix(soul, "/bots/helper/SOUL.md")
	writeFile(t, filepath.Dir(source)+"/outside.md", "MARKER-outside\n")
	os.Symlink(filepath.Dir(source)+"/outside.md", source+"/bots/helper/link.md")
	outside := strings.Replace(section, `"bots/helper/SOUL.md"`, `"bots/helper/link.md"`, 1)
	if got, text := botRun(t, 0, outside, "orca", "apply", "--dry-run"); strings.Contains(text, "MARKER-outside") ||
		!strings.Contains(got["pending"].([]any)[0].(map[string]any)["need"].(string), "with the purpose of your choice,") {
		t.Errorf("soul outside its source: %s", text)
	}
	// A home Orca made for another bot, or a bot.json Orca did not write.
	for content, message := range map[string]string{`{"id":"x","name":"someone"}`: "~/.orca/bots/helper is the home of the Orca bot someone, not helper",
		"not json": "~/.orca/bots/helper/bot.json cannot be read as Orca's bot file"} {
		writeFile(t, home+"/bot.json", content)
		got, text := botRun(t, 1, section, "orca", "apply")
		if f := got["failures"].([]any); len(f) != 1 || f[0].(map[string]any)["message"] != message {
			t.Errorf("bot.json %s: %s", content, text)
		}
		if entries, _ := os.ReadDir(home); len(entries) != 1 {
			t.Errorf("bot.json %s: something was written", content)
		}
	}
	os.Remove(home + "/bot.json")
	orcaMade(t, home)
	if got, text := botRun(t, 0, section, "orca", "apply"); len(got["changes"].([]any)) == 0 || !reflect.DeepEqual(got["pending"], noOrca) {
		t.Errorf("after the bot: %s", text)
	}
	orcaUntouched(t, home)
}

func TestBotRecordsKept(t *testing.T) {
	fakeOrca(t)
	section, _, _, _ := botMove(t, true)
	file := os.Getenv("XDG_STATE_HOME") + "/nutshell/orca.json"
	others := `"chats":[{"bot":"helper","old_id":"c-old","new_id":"c-new"}],` +
		`"items":[{"bot":"helper","old_uid":"u-old","old_number":12,"new_uid":"u-new","new_number":3,"state_restored":true,"links_restored":false}],` +
		`"automations":[{"bot":"helper","old_id":"a-old","new_id":"a-new","was_enabled":true}]`
	writeFile(t, file, `{"bots":[{"name":"helper","home":"~/elsewhere/helper","restored":true,"old_id":"b-old","new_id":"b-new","agent_set":true,"archived":true}],`+others+`}`)
	var want map[string]any
	json.Unmarshal([]byte(`{"bots":[{"name":"helper","home":"~/.orca/bots/helper","restored":true,"old_id":"b-old","new_id":"b-new","agent_set":true}],`+others+`}`), &want)
	for run := 1; run <= 2; run++ {
		botRun(t, 0, section, "orca", "apply")
		var got map[string]any
		if err := json.Unmarshal([]byte(readFile(file)), &got); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("run %d: orca.json %s", run, readFile(file))
		}
	}
}

func TestBotSoulOwner(t *testing.T) {
	useTempHome(t)
	fakeOrca(t)
	home, state := os.Getenv("HOME"), os.Getenv("XDG_STATE_HOME")+"/nutshell"
	soul := botSoulSource(t)
	add := func(dest string) {
		t.Helper()
		got := callJSON(t, 1, "link", "add", dest, "--source", "botsoul", "--path", "bots/helper/SOUL.md")
		if e := got["error"].(map[string]any); e["code"] != "invalid_arguments" || !strings.Contains(e["message"].(string), "belongs to the orca tool") {
			t.Errorf("link add %s: %v", dest, got)
		}
	}
	// With no orca.json, the place Orca uses is orca's by its path.
	add("~/.orca/bots/helper/SOUL.md")
	// The link is in place and recorded in nutshell's state, as orca apply
	// records it: link does not list or export it; orca carries it.
	os.MkdirAll(home+"/.orca/bots/helper", 0755)
	if err := os.Symlink(soul, home+"/.orca/bots/helper/SOUL.md"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, state+"/managed.json", `{"links":[{"path":"`+home+`/.orca/bots/helper/SOUL.md","target":"`+soul+`","source":"botsoul"}]}`)
	if got := callJSON(t, 0, "link", "list"); len(got["links"].([]any)) != 0 {
		t.Errorf("link list: %v", got)
	}
	if got := callJSON(t, 0, "link", "export"); len(got["links"].([]any)) != 0 {
		t.Errorf("link export: %v", got)
	}
	if got, _ := botRun(t, 0, "", "orca", "export"); !reflect.DeepEqual(got["bots"].([]any)[0].(map[string]any)["soul"],
		map[string]any{"source": "botsoul", "path": "bots/helper/SOUL.md"}) {
		t.Errorf("bot export: %v", got)
	}
	// A home elsewhere is orca's once orca.json records it.
	writeFile(t, state+"/orca.json", `{"bots":[{"name":"helper","home":"~/elsewhere/helper","restored":true}]}`)
	add("~/elsewhere/helper/SOUL.md")
}

func TestBotConflicts(t *testing.T) {
	fakeOrca(t)
	section, carried, soul, home := botMove(t, true)
	state := os.Getenv("XDG_STATE_HOME") + "/nutshell"
	// Orca's own SOUL.md and MEMORY.md, written when the owner created the bot.
	writeFile(t, home+"/MEMORY.md", "the home's own\n")
	writeFile(t, home+"/SOUL.md", "a plain soul\n")
	got, text := botRun(t, 3, section, "orca", "apply")
	conflicts := got["conflicts"].([]any)
	if got["status"] != "conflict" || len(conflicts) != 2 ||
		conflicts[0].(map[string]any)["path"] != home+"/SOUL.md" || conflicts[1].(map[string]any)["path"] != home+"/MEMORY.md" {
		t.Errorf("conflicts: %s", text)
	}
	if readFile(home+"/MEMORY.md") != "the home's own\n" || readFile(home+"/SOUL.md") != "a plain soul\n" {
		t.Error("a conflicting file was changed")
	}
	if strings.Contains(readFile(state+"/orca.json"), `"restored": true`) {
		t.Error("restored with a conflict left")
	}
	orcaUntouched(t, home)
	got, text = botRun(t, 0, section, "orca", "apply", "--replace")
	if got["status"] != "pending" || len(got["changes"].([]any)) != 2 {
		t.Errorf("--replace: %s", text)
	}
	orcaUntouched(t, home)
	backups := state + "/backups/" + time.Now().Format("2006-01-02") + "/.orca/bots/helper"
	if readFile(backups+"/MEMORY.md") != "the home's own\n" || readFile(backups+"/SOUL.md") != "a plain soul\n" {
		t.Error("the backups do not hold the old files")
	}
	if target, _ := os.Readlink(home + "/SOUL.md"); target != soul || readFile(home+"/MEMORY.md") != readFile(carried+"/MEMORY.md") {
		t.Error("--replace did not put the carried files in place")
	}
	if !strings.Contains(readFile(state+"/orca.json"), `"restored": true`) {
		t.Error("not restored after --replace")
	}
}

func TestBotRefusals(t *testing.T) {
	fakeOrca(t)
	section, carried, _, _ := botMove(t, true)
	homeB, state := os.Getenv("HOME"), os.Getenv("XDG_STATE_HOME")+"/nutshell"
	root := filepath.Dir(filepath.Dir(carried))
	// same runs the dry run, which must write nothing, then the real apply,
	// which must report the same, and returns the real outcome.
	same := func(want int, in string) map[string]any {
		t.Helper()
		before := treeHash(t, "", homeB)
		dry, _ := botRun(t, want, in, "orca", "apply", "--dry-run")
		if treeHash(t, "", homeB) != before {
			t.Error("the dry run wrote")
		}
		got, _ := botRun(t, want, in, "orca", "apply")
		for _, key := range []string{"status", "changes", "conflicts", "failures", "blocked_by"} {
			if !reflect.DeepEqual(dry[key], got[key]) {
				t.Errorf("dry run %s: %v, apply %v", key, dry[key], got[key])
			}
		}
		return got
	}
	nothingFor := func(when, bot string) {
		t.Helper()
		if entries, _ := os.ReadDir(homeB + "/.orca/bots/" + bot); len(entries) != len(orcaFiles(bot)) {
			t.Errorf("%s: something was written for %s", when, bot)
		}
		if strings.Contains(readFile(state+"/orca.json"), `"`+bot+`"`) {
			t.Errorf("%s: %s was recorded", when, bot)
		}
	}
	failure := func(got map[string]any) string {
		return got["failures"].([]any)[0].(map[string]any)["message"].(string)
	}
	noMemory := "no carried memory at " + carried + ": expected " + carried + "/MEMORY.md or memory/; unpack the move package first, or copy them there"

	// The carried folder missing, or holding the files one level too deep.
	hidden := root + "/hidden"
	if err := os.Rename(carried, hidden); err != nil {
		t.Fatal(err)
	}
	if got := same(1, section); got["status"] != "failed" || failure(got) != noMemory {
		t.Errorf("no carried folder: %v", got)
	}
	nothingFor("no carried folder", "helper")
	os.MkdirAll(carried, 0755)
	if err := os.Rename(hidden, carried+"/helper"); err != nil {
		t.Fatal(err)
	}
	if got := same(1, section); failure(got) != noMemory {
		t.Errorf("nested carried folder: %v", got)
	}
	nothingFor("nested carried folder", "helper")
	// Memory there but skills missing.
	copyTree(t, carried+"/helper", carried, "MEMORY.md", "memory")
	if got := same(1, section); failure(got) != "no carried skills at "+carried+": expected "+carried+"/skills/; unpack the move package first, or copy them there" {
		t.Errorf("no carried skills: %v", got)
	}
	nothingFor("no carried skills", "helper")
	// skills/ there only as a link (ln -s instead of a copy): a walk would
	// not enter it, so it must fail before anything is marked restored.
	if err := os.Symlink(carried+"/helper/skills", carried+"/skills"); err != nil {
		t.Fatal(err)
	}
	if got := same(1, section); failure(got) != carried+"/skills is a link to "+carried+"/helper/skills, not a folder; unpack the move package first, or copy them there" {
		t.Errorf("linked carried skills: %v", got)
	}
	nothingFor("linked carried skills", "helper")
	// Skills there but tools missing.
	os.Remove(carried + "/skills")
	copyTree(t, carried+"/helper", carried, "skills")
	if got := same(1, section); failure(got) != "no carried tools at "+carried+": expected "+carried+"/tools/; unpack the move package first, or copy them there" {
		t.Errorf("no carried tools: %v", got)
	}
	nothingFor("no carried tools", "helper")
	if err := os.Symlink(carried+"/helper/tools", carried+"/tools"); err != nil {
		t.Fatal(err)
	}
	if got := same(1, section); failure(got) != carried+"/tools is a link to "+carried+"/helper/tools, not a folder; unpack the move package first, or copy them there" {
		t.Errorf("linked carried tools: %v", got)
	}
	nothingFor("linked carried tools", "helper")

	// Bad homes fail; another bot in the same section goes on.
	inSource := homeB + "/inside"
	os.MkdirAll(inSource, 0755)
	callJSON(t, 0, "register", "insrc", "--kind", "content", "--path", inSource)
	orcaMade(t, homeB+"/.orca/bots/other")
	for home, message := range map[string]string{
		"/tmp/x":            "home /tmp/x is not a clean path inside HOME written ~/...",
		"~/../x":            "home ~/../x is not a clean path inside HOME written ~/...",
		"~/inside/helper":   "home ~/inside/helper lies inside source insrc",
		"~/.orca/bots/x/..": "home ~/.orca/bots/x/.. is not a clean path inside HOME written ~/...",
	} {
		in := `{"bots":[{"name":"helper","home":"` + home + `","memory":false,"skills":false},` +
			`{"name":"other","home":"~/.orca/bots/other","soul":{"source":"botsoul","path":"bots/helper/SOUL.md"},"memory":false,"skills":false}]}`
		got := same(1, in)
		if f := got["failures"].([]any); len(f) != 1 || failure(got) != message || f[0].(map[string]any)["bot"] != "helper" {
			t.Errorf("home %s: %v", home, got)
		}
		if _, err := os.Readlink(homeB + "/.orca/bots/other/SOUL.md"); err != nil {
			t.Errorf("home %s: the other bot was not linked", home)
		}
		if _, err := os.Lstat(inSource + "/helper"); err == nil {
			t.Errorf("home %s: written inside a source", home)
		}
	}

	// An unregistered soul source blocks the whole section.
	callJSON(t, 0, "unregister", "botsoul")
	before := treeHash(t, state, homeB)
	if got := same(4, section); got["status"] != "blocked" || !reflect.DeepEqual(got["blocked_by"], []any{"register"}) {
		t.Errorf("blocked: %v", got)
	}
	if treeHash(t, state, homeB) != before {
		t.Error("a blocked apply wrote")
	}
}
