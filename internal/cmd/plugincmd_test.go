// Layer 2 (tools) adds marketplaces, installs plugins and sets their enabled
// state with plugin, against stateful fake claude and codex on a temporary
// PATH, in a temporary HOME: a missing marketplace is added and a missing
// plugin installed, disabled becomes enabled, enabled becomes disabled, a
// disabled plugin stays disabled, an unrelated disabled Codex plugin and a
// project's .claude/settings.json stay byte for byte, each config file is
// backed up before the first native command or edit that changes it and a
// refused backup runs nothing, a failing command is failed, a Codex
// marketplace that cannot be listed fails its entries and installs none,
// every command runs in HOME, and a second apply is unchanged; Antigravity
// gets links to the newest cached version's skills and a missing cache is
// reported; a Claude-only section requires only claude and a Codex-only one
// only codex; export lists what is there.
// Run go test -run '^TestPlugin$'.
package cmd

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Boy1ngChen/nutshell/internal/plugin"
)

// fakeClaude and fakeCodex keep their state in $HOME/fake: marketplaces as
// "name source" lines, plugins as "id enabled scope" (claude) or "id"
// (codex, which reads enabled from its config.toml as the real one does).
// An added marketplace takes its name from fake/names ("source name"), as
// the real ones take it from the marketplace's manifest, else from the
// source. Every call and its directory are logged; a call listed in fake/fail
// fails. Like the real
// ones, the writing commands edit the user's config file, claude's only with
// --scope user (else the project's).
const fakeClaude = `F=$HOME/fake
echo "claude $*" >> $F/calls; pwd >> $F/dirs
if grep -qxF "claude $*" $F/fail; then echo "fake claude failed: $*" >&2; exit 1; fi
settings=$PWD/.claude/settings.json scope=project
case " $* " in *" --scope user "*) settings=$HOME/.claude/settings.json scope=user ;; esac
mark() { mkdir -p "$(dirname "$settings")"; echo "$*" >> "$settings"; }
case "$*" in
"plugin marketplace list --json")
  awk 'BEGIN { printf "[" } { printf "%s{\"name\":\"%s\",\"source\":\"github\",\"repo\":\"%s\"}", (NR > 1 ? "," : ""), $1, $2 } END { print "]" }' $F/claude.markets ;;
"plugin list --json")
  awk 'BEGIN { printf "[" } { printf "%s{\"id\":\"%s\",\"scope\":\"%s\",\"enabled\":%s}", (NR > 1 ? "," : ""), $1, $3, $2 } END { print "]" }' $F/claude.plugins ;;
"plugin marketplace add "*)
  n=$(awk -v s="$4" '$1 == s { print $2 }' $F/names); echo "${n:-$(basename "$4" .git)} $4" >> $F/claude.markets; mark "$*" ;;
"plugin install "*)
  echo "$3 true $scope" >> $F/claude.plugins; mark "$*" ;;
"plugin enable "* | "plugin disable "*)
  v=true; [ "$2" = disable ] && v=false
  awk -v id="$3" -v v=$v -v s=$scope '$1 == id && $3 == s { $2 = v } { print }' $F/claude.plugins > $F/t && mv $F/t $F/claude.plugins; mark "$*" ;;
"auth status") echo '{"loggedIn": true}' ;;
*) echo "fake claude: unknown $*" >&2; exit 2 ;;
esac
`

const fakeCodex = `F=$HOME/fake C=$HOME/.codex/config.toml
echo "codex $*" >> $F/calls; pwd >> $F/dirs
if grep -qxF "codex $*" $F/fail; then echo "fake codex failed: $*" >&2; exit 1; fi
enabled() {
  [ -f "$C" ] || { echo true; return; }
  awk -v h="[plugins.\"$1\"]" '{ l = $0; sub(/^[ \t]+/, "", l); sub(/[ \t]+$/, "", l) }
    l == h { inside = 1; next } l ~ /^\[/ { inside = 0 } inside && l ~ /^enabled *= *false/ { off = 1 }
    END { print off ? "false" : "true" }' "$C"
}
case "$*" in
"plugin marketplace list --json")
  awk 'BEGIN { printf "{\"marketplaces\":[" } { printf "%s{\"name\":\"%s\"", (NR > 1 ? "," : ""), $1
    if ($2 != "-") printf ",\"marketplaceSource\":{\"sourceType\":\"git\",\"source\":\"%s\"}", $2; printf "}" } END { print "]}" }' $F/codex.markets ;;
"plugin list -m "*" --json")
  grep -q "^$4 " $F/codex.markets || { echo "fake codex: no marketplace $4" >&2; exit 1; }
  printf '{"installed":['; sep=
  for id in $(awk -v m="$4" '{ split($1, a, "@"); if (a[2] == m) print $1 }' $F/codex.plugins); do
    printf '%s{"pluginId":"%s","enabled":%s}' "$sep" "$id" "$(enabled "$id")"; sep=,
  done
  echo '],"available":[]}' ;;
"plugin marketplace add "*)
  n=$(basename "$4" .git); echo "$n $4" >> $F/codex.markets; mkdir -p $HOME/.codex
  printf '\n[marketplaces.%s]\nsource = "%s"\n' "$n" "$4" >> $C ;;
"plugin add "*)
  echo "$3" >> $F/codex.plugins; mkdir -p $HOME/.codex; printf '\n[plugins."%s"]\nenabled = true\n' "$3" >> $C ;;
"login status") echo "Logged in using ChatGPT" ;;
*) echo "fake codex: unknown $*" >&2; exit 2 ;;
esac
`

func TestPlugin(t *testing.T) {
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(path[:strings.LastIndex(path, "/")], 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	read := func(path string) string {
		data, _ := os.ReadFile(path)
		return string(data)
	}
	// path returns a PATH holding the named fakes and the shell tools they
	// use, and no real claude, codex or agy.
	path := func(fakes ...string) string {
		dir := t.TempDir()
		for _, real := range []string{"sh", "awk", "grep", "mv", "mkdir", "dirname", "basename"} {
			found, err := lookReal(real)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(found, dir+"/"+real); err != nil {
				t.Fatal(err)
			}
		}
		for _, name := range fakes {
			write(dir+"/"+name, "#!/bin/sh\n"+map[string]string{"claude": fakeClaude, "codex": fakeCodex}[name])
			os.Chmod(dir+"/"+name, 0755)
		}
		return dir
	}
	var home string
	// state starts a fresh HOME with the fakes' state files.
	state := func(files map[string]string) {
		useTempHome(t)
		home = os.Getenv("HOME")
		files["names"] = "openai/codex-plugin-cc openai-codex\n"
		for _, name := range []string{"claude.markets", "claude.plugins", "codex.markets", "codex.plugins", "fail", "calls", "dirs", "names"} {
			write(home+"/fake/"+name, files[name])
		}
		t.Setenv("PATH", path("claude", "codex"))
	}
	calls := func() []string {
		text := strings.TrimSpace(read(home + "/fake/calls"))
		write(home+"/fake/calls", "")
		if text == "" {
			return []string{}
		}
		return strings.Split(text, "\n")
	}
	apply := func(code int, section string, args ...string) map[string]any {
		t.Helper()
		stdin = strings.NewReader(section)
		defer func() { stdin = os.Stdin }()
		return callJSON(t, code, append([]string{"plugin", "apply"}, args...)...)
	}
	backups := func() string {
		return os.Getenv("XDG_STATE_HOME") + "/nutshell/backups/" + time.Now().Format("2006-01-02")
	}
	// actions are the changes without their backups, as agent id/marketplace
	// action [dest].
	actions := func(got map[string]any) []string {
		var list []string
		for _, c := range got["changes"].([]any) {
			c := c.(map[string]any)
			text := c["agent"].(string) + " "
			if id, ok := c["id"].(string); ok {
				text += id
			} else {
				text += "marketplace " + c["marketplace"].(string)
			}
			text += " " + c["action"].(string)
			if dest, ok := c["dest"].(string); ok {
				text += " " + dest
			}
			list = append(list, text)
		}
		return list
	}
	const (
		sp     = "superpowers@claude-plugins-official"
		cl     = "clangd-lsp@claude-plugins-official"
		ex     = "explanatory-output-style@claude-plugins-official"
		cco    = `"marketplace":{"name":"claude-plugins-official","source":"anthropics/claude-plugins-official"}`
		codexM = `"marketplace":{"name":"claude-plugins-official","source":"https://example.invalid/claude-plugins-official.git"}`
		curM   = `"marketplace":{"name":"openai-curated","source":""}`
		lists  = "claude plugin marketplace list --json|claude plugin list --json|codex plugin marketplace list --json"
	)
	section := `{"plugins":[
{"agent":"claude",` + cco + `,"id":"` + sp + `","enabled":true},
{"agent":"claude",` + cco + `,"id":"` + cl + `","enabled":true},
{"agent":"claude",` + cco + `,"id":"` + ex + `","enabled":false},
{"agent":"claude",` + cco + `,"id":"old@claude-plugins-official","enabled":false},
{"agent":"claude",` + cco + `,"id":"proj@claude-plugins-official","enabled":true},
{"agent":"claude","marketplace":{"name":"openai-codex","source":"openai/codex-plugin-cc"},"id":"codex@openai-codex","enabled":true},
{"agent":"claude","marketplace":{"name":"openai-codex","source":"openai/codex-plugin-cc"},"id":"review@openai-codex","enabled":true},
{"agent":"codex",` + codexM + `,"id":"` + sp + `","enabled":true},
{"agent":"codex",` + codexM + `,"id":"` + cl + `","enabled":false},
{"agent":"codex",` + curM + `,"id":"tool@openai-curated","enabled":true},
{"agent":"codex",` + curM + `,"id":"kept@openai-curated","enabled":false},
{"agent":"agy","id":"` + sp + `","enabled":true}]}`
	config := "model = \"x\"\n  [plugins.\"tool@openai-curated\"]\n  enabled = false\n  [plugins.\"other@openai-curated\"]\nenabled = false\n" +
		"[plugins.\"kept@openai-curated\"]\nenabled = false\n"
	state(map[string]string{
		"claude.markets": "claude-plugins-official anthropics/claude-plugins-official\n",
		"claude.plugins": sp + " true user\n" + cl + " false user\n" + ex + " true user\nold@claude-plugins-official false user\n" +
			"proj@claude-plugins-official true project\ncc-plugin-agents-md@builtin true user\n",
		"codex.markets": "openai-curated -\n",
		"codex.plugins": "tool@openai-curated\nother@openai-curated\nkept@openai-curated\n",
	})
	// Codex's config is a link into dotfiles; Claude's user settings and a
	// project's settings hold something; Antigravity has a link to an older
	// cached superpowers, and the newest version is in Claude's cache.
	write(home+"/dotfiles/config.toml", config)
	os.MkdirAll(home+"/.codex", 0755)
	os.Symlink(home+"/dotfiles/config.toml", home+"/.codex/config.toml")
	write(home+"/.claude/settings.json", "{\"model\": \"x\"}\n")
	write(home+"/proj/.claude/settings.json", "{\"project\": true}\n")
	old := home + "/.codex/plugins/cache/claude-plugins-official/superpowers/7.0.9/skills"
	newer := home + "/.claude/plugins/cache/claude-plugins-official/superpowers/7.0.10/skills"
	write(old+"/brainstorming/SKILL.md", "old\n")
	write(newer+"/brainstorming/SKILL.md", "new\n")
	write(newer+"/tdd/SKILL.md", "tdd\n")
	os.MkdirAll(newer+"/not-a-skill", 0755)
	os.MkdirAll(home+"/.gemini/config/skills", 0755)
	os.Symlink(old+"/brainstorming", home+"/.gemini/config/skills/brainstorming")
	t.Chdir(home + "/proj")

	want := []string{
		"claude " + cl + " enable", "claude " + ex + " disable", "claude proj@claude-plugins-official install",
		"claude marketplace openai-codex add-marketplace", "claude codex@openai-codex install", "claude review@openai-codex install",
		"codex marketplace claude-plugins-official add-marketplace", "codex " + sp + " install", "codex " + cl + " install",
		"codex " + cl + " disable", "codex tool@openai-curated enable",
		"agy " + sp + " replace ~/.gemini/config/skills/brainstorming", "agy " + sp + " link ~/.gemini/config/skills/tdd",
	}
	// A dry run only lists and reports the same changes.
	got := apply(0, section, "--dry-run")
	if !reflect.DeepEqual(actions(got), want) {
		t.Errorf("dry run: %q", actions(got))
	}
	if c := strings.Join(calls(), "|"); c != lists+"|codex plugin list -m openai-curated --json" {
		t.Errorf("dry run calls: %s", c)
	}
	if read(home+"/dotfiles/config.toml") != config || read(home+"/.claude/settings.json") != "{\"model\": \"x\"}\n" {
		t.Error("the dry run wrote a config file")
	}
	if target, _ := os.Readlink(home + "/.gemini/config/skills/brainstorming"); target != old+"/brainstorming" {
		t.Error("the dry run moved a link")
	}

	// apply makes the changes with each agent's commands at user scope.
	got = apply(0, section)
	if !reflect.DeepEqual(actions(got), want) {
		t.Errorf("apply: %q", actions(got))
	}
	wantCalls := []string{
		"claude plugin marketplace list --json", "claude plugin list --json",
		"claude plugin enable " + cl + " --scope user", "claude plugin disable " + ex + " --scope user",
		"claude plugin install proj@claude-plugins-official --scope user",
		"claude plugin marketplace add openai/codex-plugin-cc --scope user", "claude plugin install codex@openai-codex --scope user",
		"claude plugin install review@openai-codex --scope user",
		"codex plugin marketplace list --json", "codex plugin marketplace add https://example.invalid/claude-plugins-official.git",
		"codex plugin list -m claude-plugins-official --json", "codex plugin add " + sp, "codex plugin add " + cl,
		"codex plugin list -m openai-curated --json",
	}
	if c := calls(); !reflect.DeepEqual(c, wantCalls) {
		t.Errorf("calls: %q", c)
	}
	// Run from a project, every command still runs in HOME.
	if dirs := strings.Fields(read(home + "/fake/dirs")); len(dirs) == 0 || strings.Count(read(home+"/fake/dirs"), home+"\n") != len(dirs) {
		t.Errorf("commands ran in %q, not %s", dirs, home)
	}
	if want := sp + " true user\n" + cl + " true user\n" + ex + " false user\nold@claude-plugins-official false user\n" +
		"proj@claude-plugins-official true project\ncc-plugin-agents-md@builtin true user\nproj@claude-plugins-official true user\n" +
		"codex@openai-codex true user\nreview@openai-codex true user\n"; read(home+"/fake/claude.plugins") != want {
		t.Errorf("claude plugins:\n%s", read(home+"/fake/claude.plugins"))
	}
	// Codex's switches: the wanted plugin's table only, through the link;
	// the unrelated disabled plugin and the kept one stay off.
	wantConfig := strings.Replace(config, "  enabled = false\n  [plugins.\"other", "  enabled = true\n  [plugins.\"other", 1) +
		"\n[marketplaces.claude-plugins-official]\nsource = \"https://example.invalid/claude-plugins-official.git\"\n" +
		"\n[plugins.\"" + sp + "\"]\nenabled = true\n\n[plugins.\"" + cl + "\"]\nenabled = false\n"
	if link, _ := os.Readlink(home + "/.codex/config.toml"); link != home+"/dotfiles/config.toml" || read(home+"/dotfiles/config.toml") != wantConfig {
		t.Errorf("codex config (link %q):\n%s", link, read(home+"/dotfiles/config.toml"))
	}
	// Each file was backed up once, before the first command that wrote it.
	if read(backups()+"/.codex/config.toml") != config || read(backups()+"/.claude/settings.json") != "{\"model\": \"x\"}\n" {
		t.Error("a backup does not hold the original")
	}
	for _, c := range got["changes"].([]any) {
		c := c.(map[string]any)
		if wantBackup := map[string]string{"claude": backups() + "/.claude/settings.json", "codex": backups() + "/.codex/config.toml"}[c["agent"].(string)]; wantBackup != "" && c["backup"] != wantBackup {
			t.Errorf("change without its file's backup: %v", c)
		}
	}
	if read(home+"/proj/.claude/settings.json") != "{\"project\": true}\n" {
		t.Errorf("the project's settings changed: %s", read(home+"/proj/.claude/settings.json"))
	}
	for name, target := range map[string]string{"brainstorming": newer + "/brainstorming", "tdd": newer + "/tdd"} {
		if got, _ := os.Readlink(home + "/.gemini/config/skills/" + name); got != target {
			t.Errorf("agy %s points at %q", name, got)
		}
	}
	if _, err := os.Lstat(home + "/.gemini/config/skills/not-a-skill"); err == nil {
		t.Error("a folder without SKILL.md was linked")
	}
	// A second apply is unchanged and only lists.
	unchanged := map[string]any{"status": "unchanged", "changes": []any{}, "pending": []any{}, "conflicts": []any{}, "failures": []any{},
		"blocked_by": []any{}}
	if got := apply(0, section); !reflect.DeepEqual(got, unchanged) {
		t.Errorf("second apply: %v", got)
	}
	if c := strings.Join(calls(), "|"); c != lists+"|codex plugin list -m claude-plugins-official --json|codex plugin list -m openai-curated --json" {
		t.Errorf("second apply calls: %s", c)
	}

	// Export lists the user-scope plugins with their marketplaces, not the
	// project-only or built-in ones, and the plugin Antigravity links to.
	os.Symlink(home+"/.codex/plugins/cache/claude-plugins-official/clangd-lsp/1.0.0/agents/odd", home+"/.gemini/config/skills/odd")
	exported := callJSON(t, 0, "plugin", "export")
	var wantExport struct {
		Plugins []plugin.Entry `json:"plugins"`
	}
	json.Unmarshal([]byte(`{"plugins":[
{"agent":"claude",`+cco+`,"id":"`+sp+`","enabled":true},
{"agent":"claude",`+cco+`,"id":"`+cl+`","enabled":true},
{"agent":"claude",`+cco+`,"id":"`+ex+`","enabled":false},
{"agent":"claude",`+cco+`,"id":"old@claude-plugins-official","enabled":false},
{"agent":"claude",`+cco+`,"id":"proj@claude-plugins-official","enabled":true},
{"agent":"claude","marketplace":{"name":"openai-codex","source":"openai/codex-plugin-cc"},"id":"codex@openai-codex","enabled":true},
{"agent":"claude","marketplace":{"name":"openai-codex","source":"openai/codex-plugin-cc"},"id":"review@openai-codex","enabled":true},
{"agent":"codex",`+curM+`,"id":"tool@openai-curated","enabled":true},
{"agent":"codex",`+curM+`,"id":"other@openai-curated","enabled":false},
{"agent":"codex",`+curM+`,"id":"kept@openai-curated","enabled":false},
{"agent":"codex",`+codexM+`,"id":"`+sp+`","enabled":true},
{"agent":"codex",`+codexM+`,"id":"`+cl+`","enabled":false},
{"agent":"agy","id":"`+sp+`","enabled":true}]}`), &wantExport)
	calls()
	var gotExport struct {
		Plugins []plugin.Entry `json:"plugins"`
	}
	json.Unmarshal([]byte(mustJSON(exported)), &gotExport)
	if !reflect.DeepEqual(gotExport, wantExport) || len(wantExport.Plugins) != 13 {
		t.Errorf("export:\n%s", mustJSON(exported))
	}
	apply(0, mustJSON(exported))
	if c := calls(); len(c) != 5 {
		t.Errorf("the export does not apply as unchanged: %q", c)
	}
	// A marketplace source with credentials stops the export.
	markets := read(home + "/fake/claude.markets")
	write(home+"/fake/claude.markets", markets+"secret https://u:SECRET-MARKER@example.invalid/s.git\n")
	write(home+"/fake/claude.plugins", read(home+"/fake/claude.plugins")+"x@secret true user\n")
	if got := callJSON(t, 1, "plugin", "export"); strings.Contains(mustJSON(got), "SECRET-MARKER") || got["error"] == nil {
		t.Errorf("export with credentials: %v", got)
	}
	write(home+"/fake/claude.markets", markets)

	// A failing command is failed; the rest still runs.
	write(home+"/fake/fail", "claude plugin install new@claude-plugins-official --scope user\n")
	got = apply(1, `{"plugins":[{"agent":"claude",`+cco+`,"id":"new@claude-plugins-official","enabled":true},
{"agent":"claude",`+cco+`,"id":"`+cl+`","enabled":false}]}`)
	if f := got["failures"].([]any); len(f) != 1 || !strings.Contains(f[0].(map[string]any)["message"].(string), "fake claude failed") ||
		!reflect.DeepEqual(actions(got), []string{"claude " + cl + " disable"}) {
		t.Errorf("failing command: %v", got)
	}
	write(home+"/fake/fail", "")

	// When a Codex marketplace cannot be listed, its entries fail and none
	// is installed.
	calls()
	write(home+"/fake/fail", "codex plugin list -m openai-curated --json\n")
	got = apply(1, `{"plugins":[{"agent":"codex",`+curM+`,"id":"tool@openai-curated","enabled":true},
{"agent":"codex",`+curM+`,"id":"new@openai-curated","enabled":true}]}`)
	if c := strings.Join(calls(), "|"); len(got["failures"].([]any)) != 2 || len(got["changes"].([]any)) != 0 ||
		c != "codex plugin marketplace list --json|codex plugin list -m openai-curated --json" {
		t.Errorf("unlisted marketplace: %v, calls %s", got, c)
	}
	write(home+"/fake/fail", "")

	// When the backup of a config file cannot be made, the native command
	// that would write it does not run.
	state(map[string]string{"claude.markets": "claude-plugins-official anthropics/claude-plugins-official\n", "claude.plugins": cl + " false user\n"})
	write(home+"/.claude/settings.json", "{}\n")
	write(os.Getenv("XDG_STATE_HOME")+"/nutshell/backups", "a file where the backups go\n")
	got = apply(1, `{"plugins":[{"agent":"claude",`+cco+`,"id":"`+cl+`","enabled":true}]}`)
	if c := strings.Join(calls(), "|"); got["status"] != "failed" || strings.Contains(c, "enable") {
		t.Errorf("refused backup: %v, calls %s", got, c)
	}

	// Antigravity: a missing cache is a failure, also after a real install,
	// except in a dry run that installs the plugin first; something else in
	// place is a conflict until --replace; of equal versions, Codex's cache
	// wins.
	state(map[string]string{"claude.markets": "claude-plugins-official anthropics/claude-plugins-official\n"})
	agy := `{"plugins":[{"agent":"agy","id":"` + sp + `","enabled":true}]}`
	if got := apply(1, agy); !strings.Contains(mustJSON(got), "no cached version of "+sp) {
		t.Errorf("missing cache: %v", got)
	}
	got = apply(0, `{"plugins":[{"agent":"claude",`+cco+`,"id":"`+sp+`","enabled":true},{"agent":"agy","id":"`+sp+`","enabled":true}]}`, "--dry-run")
	if !reflect.DeepEqual(actions(got), []string{"claude " + sp + " install", "agy " + sp + " link ~/.gemini/config/skills/"}) {
		t.Errorf("dry run before the cache: %q", actions(got))
	}
	apply(1, `{"plugins":[{"agent":"claude",`+cco+`,"id":"`+sp+`","enabled":true},{"agent":"agy","id":"`+sp+`","enabled":true}]}`)
	write(home+"/.claude/plugins/cache/claude-plugins-official/superpowers/7.0.2/skills/tdd/SKILL.md", "tdd\n")
	write(home+"/.claude/plugins/cache/claude-plugins-official/superpowers/7.0.9/skills/tdd/SKILL.md", "tdd\n")
	write(home+"/.codex/plugins/cache/claude-plugins-official/superpowers/7.0.9/skills/tdd/SKILL.md", "tdd\n")
	write(home+"/.gemini/config/skills/tdd/SKILL.md", "my own\n")
	if got := apply(3, agy); got["status"] != "conflict" || read(home+"/.gemini/config/skills/tdd/SKILL.md") != "my own\n" {
		t.Errorf("conflict: %v", got)
	}
	got = apply(0, agy, "--replace")
	if target, _ := os.Readlink(home + "/.gemini/config/skills/tdd"); got["status"] != "changed" ||
		target != home+"/.codex/plugins/cache/claude-plugins-official/superpowers/7.0.9/skills/tdd" {
		t.Errorf("replace: %v, link %q", got, target)
	}

	// Requirements follow the entries: a Claude-only section needs only
	// claude and applies without codex; a Codex-only one the reverse; and
	// a missing program blocks the section before anything runs.
	for _, c := range []struct {
		section string
		want    []string
	}{{`{"plugins":[{"agent":"claude",` + cco + `,"id":"` + sp + `","enabled":true}]}`, []string{"claude"}},
		{`{"plugins":[{"agent":"codex",` + curM + `,"id":"tool@openai-curated","enabled":true}]}`, []string{"codex"}},
		{section, []string{"claude", "codex"}}, {agy, []string{}}} {
		var s plugin.Section
		json.Unmarshal([]byte(c.section), &s)
		if got := plugin.Requires(s); !reflect.DeepEqual(got, c.want) {
			t.Errorf("requires %v, want %v", got, c.want)
		}
	}
	state(map[string]string{"claude.markets": "claude-plugins-official anthropics/claude-plugins-official\n",
		"codex.markets": "openai-curated -\n", "codex.plugins": "tool@openai-curated\n"})
	t.Setenv("PATH", path("claude"))
	if got := apply(0, `{"plugins":[{"agent":"claude",`+cco+`,"id":"`+sp+`","enabled":true}]}`); got["status"] != "changed" {
		t.Errorf("claude only, no codex: %v", got)
	}
	calls()
	got = apply(4, `{"plugins":[{"agent":"codex",`+curM+`,"id":"tool@openai-curated","enabled":false},{"agent":"claude",`+cco+`,"id":"`+cl+`","enabled":true}]}`)
	if !reflect.DeepEqual(got["blocked_by"], []any{"need"}) || len(calls()) != 0 {
		t.Errorf("no codex: %v", got)
	}
	t.Setenv("PATH", path("codex"))
	if got := apply(0, `{"plugins":[{"agent":"codex",`+curM+`,"id":"tool@openai-curated","enabled":false}]}`); got["status"] != "changed" {
		t.Errorf("codex only, no claude: %v", got)
	}

	// Writes are logged, dry runs not; tools shows the card; bad input is
	// refused.
	var logged []string
	for _, line := range strings.Split(strings.TrimSpace(read(os.Getenv("XDG_STATE_HOME")+"/nutshell/log.jsonl")), "\n") {
		var e struct{ Tool, Command string }
		json.Unmarshal([]byte(line), &e)
		logged = append(logged, e.Tool+" "+e.Command)
	}
	if !reflect.DeepEqual(logged, []string{"plugin apply", "plugin apply", "plugin apply"}) {
		t.Errorf("log: %q", logged)
	}
	var card map[string]any
	for _, c := range callJSON(t, 0, "tools")["tools"].([]any) {
		if c.(map[string]any)["name"] == "plugin" {
			card = c.(map[string]any)
		}
	}
	if card == nil || card["level"] != 2.0 || len(card["commands"].([]any)) != 3 {
		t.Errorf("card: %v", card)
	}
	for _, bad := range []string{`{}`, `{"plugins":[]}{}`, `{"plugins":[],"x":1}`,
		`{"plugins":[{"agent":"gemini","id":"a@b","enabled":true}]}`,
		`{"plugins":[{"agent":"agy","id":"a","enabled":true}]}`,
		`{"plugins":[{"agent":"agy","id":"a@b"}]}`,
		`{"plugins":[{"agent":"agy","id":"a@b","enabled":false}]}`,
		`{"plugins":[{"agent":"agy","marketplace":{"name":"b","source":""},"id":"a@b","enabled":true}]}`,
		`{"plugins":[{"agent":"claude","id":"a@b","enabled":true}]}`,
		`{"plugins":[{"agent":"claude","marketplace":{"name":"c","source":""},"id":"a@b","enabled":true}]}`,
		`{"plugins":[{"agent":"codex","marketplace":{"name":"b","source":"https://u:p@example.invalid/b.git"},"id":"a@b","enabled":true}]}`,
		`{"plugins":[{"agent":"claude","marketplace":{"name":"b","source":""},"id":"a\"]@b","enabled":true}]}`,
		`{"plugins":[{"agent":"agy","id":"a@b","enabled":true},{"agent":"agy","id":"a@b","enabled":true}]}`} {
		if got := apply(1, bad); got["error"].(map[string]any)["code"] != "invalid_arguments" {
			t.Errorf("%s: %v", bad, got)
		}
	}
	for _, args := range [][]string{{"plugin"}, {"plugin", "export", "x"}, {"plugin", "apply", "--force"}, {"plugin", "frob"}} {
		if got := callJSON(t, 1, args...); got["error"].(map[string]any)["code"] != "invalid_arguments" {
			t.Errorf("%q: %v", args, got)
		}
	}
}
