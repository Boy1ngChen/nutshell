// Layer 2 (tools) inventories Orca bot homes with orca export, in a
// temporary HOME with fake orca commands that record every call.
// TestBotExport: a home laid out like a real one exports exactly the section
// written here: SOUL.md as a link into a registered source, memory, skills
// and tools to carry without Python caches, the credential files withheld
// by name, and every other
// entry, Claude Code's auto memory for the home included, left behind with a
// reason; no file content reaches the output or the log, nothing is written
// outside nutshell's state, and Orca is never run. TestBotExportEdges: a
// plain SOUL.md or one linked outside every source is left behind, not
// guessed; no ~/.orca/bots exports no bots; a folder whose name register
// would refuse is skipped with a reason; a tools/ that is a link is left
// behind. Run go test -run '^TestBotExport'.
package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// botCredentials are files the credential rule withholds, planted in the
// fixture's memory, each holding a marker of its own.
var botCredentials = []string{".env", ".env.local", ".netrc", ".ssh/config", "auth.json", "cert.p12", "cert.pfx",
	"credentials.json", "id_ed25519", "server.pem", "tls.key", "vault.kdbx"}

// botFixture lays out a bot home at dir like the homes Orca makes: Orca's
// files, the skills links, webhook records, the bot's skills, tools (with a
// credential file) and memory with an executable script, a link and the
// planted credential files, Python caches in tools and memory, and
// SOUL.md, a link to soul or, with soul empty, a plain file. Every file
// holds a marker that must never be printed or logged.
func botFixture(t *testing.T, dir, soul string) {
	t.Helper()
	files := map[string]string{
		"AGENTS.md": "MARKER-agents", "CLAUDE.md": "@AGENTS.md MARKER-claude", "bot.json": `{"id":"MARKER-id"}`,
		"webhook-calls/call_1.untrusted.json": "MARKER-webhook", "skills/alpha/SKILL.md": "MARKER-skill-alpha",
		"skills/beta/SKILL.md": "MARKER-skill-beta", "skills/beta/notes/usage.md": "MARKER-skill-usage",
		"tools/relay/relay.py": "MARKER-relay", "MEMORY.md": "MARKER-memory-index\n",
		"memory/journal/2026-12-24.md": "MARKER-journal", "memory/notes.md": "MARKER-notes",
		"memory/id_mapping.md": "MARKER-idmap", "tools/relay/.env": "MARKER-tools-env",
		"tools/relay/__pycache__/relay.cpython-313.pyc": "MARKER-pyc", "memory/tools/__pycache__/run.cpython-313.pyc": "MARKER-pyc",
		"tools/relay/__pycache__/.env": "MARKER-pyc-env",
	}
	for _, name := range botCredentials {
		files["memory/creds/"+name] = "MARKER-secret-" + name
	}
	for name, text := range files {
		writeFile(t, dir+"/"+name, text)
	}
	writeFile(t, dir+"/memory/tools/run.sh", "#!/bin/sh\necho MARKER-script\n")
	for _, script := range []string{"memory/tools/run.sh", "tools/relay/relay.py"} {
		if err := os.Chmod(dir+"/"+script, 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("journal/2026-12-24.md", dir+"/memory/latest.md"); err != nil {
		t.Fatal(err)
	}
	for _, link := range []string{".agents/skills", ".claude/skills"} {
		os.MkdirAll(dir+"/"+strings.Split(link, "/")[0], 0755)
		if err := os.Symlink("../skills", dir+"/"+link); err != nil {
			t.Fatal(err)
		}
	}
	if soul == "" {
		writeFile(t, dir+"/SOUL.md", "MARKER-soul-plain\n")
	} else if err := os.Symlink(soul, dir+"/SOUL.md"); err != nil {
		t.Fatal(err)
	}
}

// botSoulSource registers a content source botsoul holding the soul of
// helper and returns the soul's path.
func botSoulSource(t *testing.T) string {
	t.Helper()
	src := t.TempDir()
	writeFile(t, src+"/bots/helper/SOUL.md", "MARKER-soul\n")
	callJSON(t, 0, "register", "botsoul", "--kind", "content", "--path", src)
	return src + "/bots/helper/SOUL.md"
}

// fakeOrca puts a fake orca first on PATH, which appends its arguments to
// the file returned, and leaves ORCA_CLI_COMMAND empty, so the bot homes
// are moved with Orca not asked (orcacmd_test.go covers Orca's part).
func fakeOrca(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	calls := dir + "/orca.calls"
	if err := os.WriteFile(dir+"/orca", []byte("#!/bin/sh\necho \"orca $*\" >> "+calls+"\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("ORCA_CLI_COMMAND", "")
	t.Cleanup(func() {
		if data, _ := os.ReadFile(calls); len(data) > 0 {
			t.Errorf("nutshell ran Orca: %s", data)
		}
	})
	return calls
}

// orcaNotAsked is the export's note when ORCA_CLI_COMMAND is empty.
const orcaNotAsked = "$ORCA_CLI_COMMAND is not set, so Orca was not asked; run the export from an Orca terminal to carry Orca's items and automations"

// claudeProject is the folder Claude Code keeps for a working folder: its
// absolute path with every character but letters and digits turned into -.
func claudeProject(dir string) string {
	return regexp.MustCompile(`[^A-Za-z0-9]`).ReplaceAllString(dir, "-")
}

// botRun runs nutshell with stdin and returns the parsed output and the
// raw text, failing when the exit code is not want.
func botRun(t *testing.T, want int, stdinText string, args ...string) (map[string]any, string) {
	t.Helper()
	stdin = strings.NewReader(stdinText)
	defer func() { stdin = os.Stdin }()
	var out bytes.Buffer
	if exit := run(args, &out); exit != want {
		t.Fatalf("%q exited %d, want %d: %s", args, exit, want, out.String())
	}
	var got map[string]any
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("%q printed %s: %v", args, out.String(), err)
	}
	return got, out.String()
}

func TestBotExport(t *testing.T) {
	useTempHome(t)
	fakeOrca(t)
	home, state := os.Getenv("HOME"), os.Getenv("XDG_STATE_HOME")
	soul := botSoulSource(t)
	botFixture(t, home+"/.orca/bots/helper", soul)
	writeFile(t, home+"/.orca/bots/notabot/readme.txt", "MARKER-notabot")
	writeFile(t, home+"/.orca/bots/README", "MARKER-readme")
	project := "~/.claude/projects/" + claudeProject(home+"/.orca/bots/helper") + "/memory"
	writeFile(t, home+strings.TrimPrefix(project, "~")+"/MEMORY.md", "MARKER-claude-memory")

	before := treeHash(t, state, home)
	got, text := botRun(t, 0, "", "orca", "export")
	if treeHash(t, state, home) != before {
		t.Error("export wrote outside nutshell's state")
	}
	var withheld []any
	for _, name := range botCredentials {
		withheld = append(withheld, "memory/creds/"+name)
	}
	withheld = append(withheld, "memory/id_mapping.md", "tools/relay/.env")
	orca := func(path string) any { return map[string]any{"path": path, "reason": "Orca writes it"} }
	want := map[string]any{
		"bots": []any{map[string]any{
			"name": "helper", "home": "~/.orca/bots/helper",
			"soul":   map[string]any{"source": "botsoul", "path": "bots/helper/SOUL.md"},
			"memory": true, "skills": true, "tools": true,
			"withheld_files": withheld,
			"left_behind": []any{orca(".agents"), orca(".claude"), orca("AGENTS.md"), orca("CLAUDE.md"), orca("bot.json"),
				orca("webhook-calls"),
				map[string]any{"path": project, "reason": "Claude Code auto memory, not carried"}},
		}},
		"skipped_bots": []any{}, "orca_bots": []any{}, "items": []any{}, "closed_items": []any{}, "automations": []any{}, "chats": []any{},
		"withheld_text": []any{}, "not_asked": orcaNotAsked,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("export:\n got %v\nwant %v", got, want)
	}
	log := readFile(state + "/nutshell/log.jsonl")
	if strings.Contains(text, "MARKER") || strings.Contains(log, "MARKER") {
		t.Errorf("file content reached the output or the log: %s %s", text, log)
	}
}

func TestBotExportEdges(t *testing.T) {
	useTempHome(t)
	fakeOrca(t)
	home := os.Getenv("HOME")
	bots := home + "/.orca/bots"

	// No ~/.orca/bots: no bots, not an error.
	if got, _ := botRun(t, 0, "", "orca", "export"); !reflect.DeepEqual(got, map[string]any{"bots": []any{}, "skipped_bots": []any{},
		"orca_bots": []any{}, "items": []any{}, "closed_items": []any{}, "automations": []any{}, "chats": []any{},
		"withheld_text": []any{}, "not_asked": orcaNotAsked}) {
		t.Errorf("no bots folder: %v", got)
	}

	// A plain SOUL.md, and one linked to a file in no registered source, are
	// left behind; a folder register would refuse by name is skipped.
	botSoulSource(t)
	botFixture(t, bots+"/plain", "")
	stray := t.TempDir() + "/SOUL.md"
	writeFile(t, stray, "MARKER-stray")
	botFixture(t, bots+"/stray", stray)
	writeFile(t, bots+"/-odd/MEMORY.md", "MARKER-odd")
	got, text := botRun(t, 0, "", "orca", "export")
	list := got["bots"].([]any)
	if len(list) != 2 {
		t.Fatalf("bots: %v", got)
	}
	for _, b := range list {
		b := b.(map[string]any)
		left := b["left_behind"].([]any)
		if _, ok := b["soul"]; ok || !reflect.DeepEqual(left[4], map[string]any{"path": "SOUL.md", "reason": "not a link into a registered content source"}) {
			t.Errorf("%s: %v", b["name"], b)
		}
	}
	if want := []any{map[string]any{"path": "~/.orca/bots/-odd", "reason": "the folder name is not a bot name: letters, digits, '.', '_' or '-', starting with a letter or digit"}}; !reflect.DeepEqual(got["skipped_bots"], want) {
		t.Errorf("skipped_bots: %v", got["skipped_bots"])
	}
	if strings.Contains(text, "MARKER") {
		t.Errorf("file content reached the output: %s", text)
	}

	// An unreadable ~/.orca/bots is nutshell's state problem, not Orca's.
	os.Chmod(bots, 0)
	if got, _ := botRun(t, 1, "", "orca", "export"); got["error"].(map[string]any)["code"] != "state_error" {
		t.Errorf("unreadable bots folder: %v", got)
	}
	os.Chmod(bots, 0755)

	// A tools/ that is a link to a folder is not the bot's to carry: it is
	// left behind and tools is false.
	os.RemoveAll(bots + "/plain/tools")
	os.Symlink(t.TempDir(), bots+"/plain/tools")
	got, _ = botRun(t, 0, "", "orca", "export")
	plain := got["bots"].([]any)[0].(map[string]any)
	if plain["tools"] != false || !strings.Contains(mustJSON(plain["left_behind"]), `{"path":"tools","reason":"not carried by orca"}`) {
		t.Errorf("linked tools: %v", plain)
	}
}
