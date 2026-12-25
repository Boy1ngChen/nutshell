package plugin

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Boy1ngChen/nutshell/internal/cfgfile"
	"github.com/Boy1ngChen/nutshell/internal/ensure"
	"github.com/Boy1ngChen/nutshell/internal/register"
)

// Marketplace is where an agent finds a plugin: its name, and the source the
// agent adds it from (owner/repo, a git URL or a path); empty when the agent
// knows it without being told.
type Marketplace struct {
	Name   string `json:"name"`
	Source string `json:"source"`
}

// Entry is one plugin of one agent. For agy it means: link the skills of
// that plugin's newest cached version into Antigravity's skill folder.
type Entry struct {
	Agent       string       `json:"agent"`
	Marketplace *Marketplace `json:"marketplace,omitempty"`
	ID          string       `json:"id"`
	Enabled     *bool        `json:"enabled"`
}

// Section is the plugin part of the manifest.
type Section struct {
	Plugins []Entry `json:"plugins"`
}

// Outcome is apply's report. Status is derived from the lists.
type Outcome struct {
	Status    string     `json:"status"`
	Changes   []Change   `json:"changes"`
	Pending   []string   `json:"pending"`
	Conflicts []Conflict `json:"conflicts"`
	Failures  []Failure  `json:"failures"`
	BlockedBy []string   `json:"blocked_by"`
}

type Change struct {
	Agent       string `json:"agent"`
	ID          string `json:"id,omitempty"`
	Marketplace string `json:"marketplace,omitempty"`
	Action      string `json:"action"`
	Dest        string `json:"dest,omitempty"`
	Target      string `json:"target,omitempty"`
	Backup      string `json:"backup,omitempty"`
}

type Conflict struct {
	Agent  string `json:"agent"`
	ID     string `json:"id"`
	Dest   string `json:"dest"`
	Target string `json:"target"`
	Reason string `json:"reason"`
}

type Failure struct {
	Agent   string `json:"agent"`
	ID      string `json:"id,omitempty"`
	Message string `json:"message"`
}

// programs are the commands each agent's entries run.
var programs = map[string]string{"claude": "claude", "codex": "codex"}

var idPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+@[A-Za-z0-9._-]+$`)

// claudeMarket and claudePlugin are entries of claude plugin marketplace list
// --json and claude plugin list --json (claude 2.1, `--help` of each).
type claudeMarket struct {
	Name, Repo, URL, Path string
}

type claudePlugin struct {
	ID      string `json:"id"`
	Scope   string `json:"scope"`
	Enabled bool   `json:"enabled"`
}

// codexMarkets and codexPlugins are the output of codex plugin marketplace
// list --json and codex plugin list -m <marketplace> --json (codex-cli 0.179,
// `--help` of each).
type codexMarkets struct {
	Marketplaces []struct {
		Name   string `json:"name"`
		Source *struct {
			Source string `json:"source"`
		} `json:"marketplaceSource"`
	} `json:"marketplaces"`
}

type codexPlugins struct {
	Installed []struct {
		PluginID string `json:"pluginId"`
		Enabled  bool   `json:"enabled"`
	} `json:"installed"`
}

// Check reports a section that cannot be applied anywhere: an unknown
// agent, an id that is not name@marketplace, a missing enabled, a marketplace
// that does not match the id or whose source holds credentials, an agy
// entry that is disabled or names a marketplace, or one plugin twice.
func (s Section) Check() error {
	for i, e := range s.Plugins {
		switch {
		case e.Agent != "claude" && e.Agent != "codex" && e.Agent != "agy":
			return errors.New("plugin agent " + e.Agent + " is not claude, codex or agy")
		case !idPattern.MatchString(e.ID):
			return errors.New("plugin id " + e.ID + " is not name@marketplace")
		case e.Enabled == nil:
			return errors.New("plugin " + e.ID + " needs enabled")
		case e.Agent == "agy" && (!*e.Enabled || e.Marketplace != nil):
			return errors.New("agy plugin " + e.ID + " takes enabled true and no marketplace")
		case e.Agent != "agy" && (e.Marketplace == nil || e.Marketplace.Name != market(e.ID)):
			return errors.New("plugin " + e.ID + " needs the marketplace " + market(e.ID))
		case e.Agent != "agy" && register.HasCredentials(e.Marketplace.Source):
			return errors.New("the source of marketplace " + e.Marketplace.Name + " contains credentials or cannot be parsed")
		case slices.IndexFunc(s.Plugins, func(o Entry) bool { return o.Agent == e.Agent && o.ID == e.ID }) != i:
			return errors.New("plugin " + e.ID + " is listed twice for " + e.Agent)
		}
	}
	return nil
}

// Requires lists the programs applying s needs: claude for Claude entries
// and codex for Codex entries.
func Requires(s Section) []string {
	needed := []string{}
	for _, e := range s.Plugins {
		if p, ok := programs[e.Agent]; ok && !slices.Contains(needed, p) {
			needed = append(needed, p)
		}
	}
	slices.Sort(needed)
	return needed
}

func market(id string) string {
	_, m, _ := strings.Cut(id, "@")
	return m
}

// Apply makes each agent match the section, Claude's entries first, then
// Codex's, then Antigravity's, so a plugin installed in this run is in the
// cache Antigravity links from. Claude: claude plugin marketplace add,
// install, enable and disable, always --scope user. Codex: codex plugin
// marketplace add and add; its enabled switch is the plugin's own
// [plugins."<id>"] table in ~/.codex/config.toml, written through cfgfile.
// Before each native command that writes a config file, cfgfile.Save keeps
// its original. A section whose programs are missing is blocked by need
// before anything runs. A dry run only lists, and reports the same.
func Apply(s Section, replace, dryRun bool) (Outcome, error) {
	o := Outcome{Changes: []Change{}, Pending: []string{}, Conflicts: []Conflict{}, Failures: []Failure{}, BlockedBy: []string{}}
	for _, p := range Requires(s) {
		if _, err := exec.LookPath(p); err != nil {
			o.BlockedBy = []string{"need"}
			o.Status = o.status()
			return o, nil
		}
	}
	home, err := ensure.Home()
	if err != nil {
		return Outcome{}, err
	}
	installing := map[string]bool{}
	of := func(agent string) []Entry {
		return slices.DeleteFunc(slices.Clone(s.Plugins), func(e Entry) bool { return e.Agent != agent })
	}
	if entries := of("claude"); len(entries) > 0 {
		o.claude(entries, home, dryRun, installing)
	}
	if entries := of("codex"); len(entries) > 0 {
		o.codex(entries, home, dryRun, installing)
	}
	for _, e := range of("agy") {
		o.agy(e, home, replace, dryRun, installing)
	}
	o.Status = o.status()
	return o, nil
}

// native runs an agent's command in HOME, so no project's settings join
// in, with no input, and returns its output; a failure carries the command
// and the first line it printed on stderr.
func native(name string, args ...string) ([]byte, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir, _ = ensure.Home()
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		why, _, _ := strings.Cut(strings.TrimSpace(stderr.String()), "\n")
		if why == "" {
			why = err.Error()
		}
		return out, fmt.Errorf("%s %s: %s", name, strings.Join(args, " "), why)
	}
	return out, nil
}

// write runs a native command that edits path, after cfgfile.Save.
func (o *Outcome) write(agent, id, path string, args ...string) bool {
	err := cfgfile.Save(path)
	if err == nil {
		_, err = native(agent, args...)
	}
	if err != nil {
		o.Failures = append(o.Failures, Failure{agent, id, err.Error()})
	}
	return err == nil
}

func (o *Outcome) claude(entries []Entry, home string, dryRun bool, installing map[string]bool) {
	settings := home + "/.claude/settings.json"
	var markets []claudeMarket
	var listed []claudePlugin
	if err := list(&markets, "claude", "plugin", "marketplace", "list", "--json"); err != nil {
		o.Failures = append(o.Failures, Failure{"claude", "", err.Error()})
		return
	}
	if err := list(&listed, "claude", "plugin", "list", "--json"); err != nil {
		o.Failures = append(o.Failures, Failure{"claude", "", err.Error()})
		return
	}
	known := map[string]bool{}
	for _, m := range markets {
		known[m.Name] = true
	}
	change := func(id, marketplace, action string) {
		o.Changes = append(o.Changes, Change{Agent: "claude", ID: id, Marketplace: marketplace, Action: action, Backup: cfgfile.Backup(settings)})
	}
	for _, e := range entries {
		if m := e.Marketplace; !known[m.Name] {
			if m.Source == "" {
				o.Failures = append(o.Failures, Failure{"claude", e.ID, "marketplace " + m.Name + " is not added, and the entry gives no source"})
				continue
			}
			if !dryRun && !o.write("claude", e.ID, settings, "plugin", "marketplace", "add", m.Source, "--scope", "user") {
				continue
			}
			known[m.Name] = true
			change("", m.Name, "add-marketplace")
		}
		i := slices.IndexFunc(listed, func(p claudePlugin) bool { return p.ID == e.ID && p.Scope == "user" })
		enabled := true
		if i < 0 {
			installing[e.ID] = true
			if !dryRun && !o.write("claude", e.ID, settings, "plugin", "install", e.ID, "--scope", "user") {
				continue
			}
			change(e.ID, "", "install")
		} else {
			enabled = listed[i].Enabled
		}
		if enabled != *e.Enabled {
			action := map[bool]string{true: "enable", false: "disable"}[*e.Enabled]
			if !dryRun && !o.write("claude", e.ID, settings, "plugin", action, e.ID, "--scope", "user") {
				continue
			}
			change(e.ID, "", action)
		}
	}
}

func (o *Outcome) codex(entries []Entry, home string, dryRun bool, installing map[string]bool) {
	config := home + "/.codex/config.toml"
	var markets codexMarkets
	if err := list(&markets, "codex", "plugin", "marketplace", "list", "--json"); err != nil {
		o.Failures = append(o.Failures, Failure{"codex", "", err.Error()})
		return
	}
	known := map[string]bool{}
	for _, m := range markets.Marketplaces {
		known[m.Name] = true
	}
	added := map[string]bool{}
	installed := map[string]map[string]bool{}
	unlisted := map[string]error{}
	change := func(id, marketplace, action string) {
		o.Changes = append(o.Changes, Change{Agent: "codex", ID: id, Marketplace: marketplace, Action: action, Backup: cfgfile.Backup(config)})
	}
	for _, e := range entries {
		m := e.Marketplace
		if !known[m.Name] {
			if m.Source == "" {
				o.Failures = append(o.Failures, Failure{"codex", e.ID, "marketplace " + m.Name + " is not added, and the entry gives no source"})
				continue
			}
			if !dryRun && !o.write("codex", e.ID, config, "plugin", "marketplace", "add", m.Source) {
				continue
			}
			known[m.Name], added[m.Name] = true, true
			change("", m.Name, "add-marketplace")
		}
		if installed[m.Name] == nil {
			// -m lists this marketplace only; without it codex also asks the
			// remote marketplaces, which can wait without returning. A
			// marketplace a dry run would add lists nothing.
			var plugins codexPlugins
			if !(dryRun && added[m.Name]) {
				unlisted[m.Name] = list(&plugins, "codex", "plugin", "list", "-m", m.Name, "--json")
			}
			installed[m.Name] = map[string]bool{}
			for _, p := range plugins.Installed {
				installed[m.Name][p.PluginID] = p.Enabled
			}
		}
		if err := unlisted[m.Name]; err != nil {
			o.Failures = append(o.Failures, Failure{"codex", e.ID, err.Error()})
			continue
		}
		enabled, ok := installed[m.Name][e.ID]
		if !ok {
			installing[e.ID] = true
			if !dryRun && !o.write("codex", e.ID, config, "plugin", "add", e.ID) {
				continue
			}
			change(e.ID, "", "install")
			enabled = true
		}
		if enabled != *e.Enabled {
			if !dryRun {
				if err := switchCodex(config, e.ID, *e.Enabled); err != nil {
					o.Failures = append(o.Failures, Failure{"codex", e.ID, err.Error()})
					continue
				}
			}
			change(e.ID, "", map[bool]string{true: "enable", false: "disable"}[*e.Enabled])
		}
	}
}

// switchCodex sets enabled in the plugin's own table of Codex's config,
// leaving every other table alone. Codex has no enable or disable command;
// its documentation turns a plugin off with enabled = false in
// [plugins."<id>"] (https://developers.openai.com/codex/plugins).
func switchCodex(config, id string, enabled bool) error {
	content, err := os.ReadFile(config)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	next, err := cfgfile.TOMLSetIn(content, `plugins."`+id+`"`, "enabled", enabled)
	if err != nil {
		return fmt.Errorf("cannot edit %s: %w", config, err)
	}
	return cfgfile.Write(config, next)
}

// list runs a listing command that prints JSON and decodes it into v.
func list(v any, name string, args ...string) error {
	out, err := native(name, args...)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(out, v); err != nil {
		return fmt.Errorf("%s %s printed no JSON this tool can read: %w", name, strings.Join(args, " "), err)
	}
	return nil
}

// caches are where Claude Code and Codex keep installed plugins, as
// <marketplace>/<plugin>/<version>/, relative to HOME; measured from the
// installPath that claude plugin list --json reports and from an installed
// Codex's plugin folder (to verify in Codex's documentation). On equal
// versions the later one wins.
var caches = []string{".claude/plugins/cache", ".codex/plugins/cache"}

// agyFolder is Antigravity's global skill folder
// (https://antigravity.google/docs/skills).
const agyFolder = ".gemini/config/skills"

// newest returns the skills folder of the newest cached version of the
// plugin name from marketplace m, or "".
func newest(home, m, name string) string {
	best, bestVersion := "", ""
	for _, cache := range caches {
		base := home + "/" + cache + "/" + m + "/" + name
		versions, _ := os.ReadDir(base)
		for _, v := range versions {
			skills := base + "/" + v.Name() + "/skills"
			if info, err := os.Stat(skills); err == nil && info.IsDir() && (best == "" || compareVersions(v.Name(), bestVersion) >= 0) {
				best, bestVersion = skills, v.Name()
			}
		}
	}
	return best
}

// compareVersions orders dotted versions part by part, numerically where
// both parts are numbers, as sort -V does for plain versions.
func compareVersions(a, b string) int {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(x) && i < len(y); i++ {
		m, errM := strconv.Atoi(x[i])
		n, errN := strconv.Atoi(y[i])
		if errM == nil && errN == nil && m != n {
			return m - n
		}
		if c := strings.Compare(x[i], y[i]); (errM != nil || errN != nil) && c != 0 {
			return c
		}
	}
	return len(x) - len(y)
}

// agy links each skill (a folder with a SKILL.md) of the plugin's newest
// cached version into Antigravity's skill folder. A link into an older
// cached version of the same plugin is moved on to the newest; anything
// else in place is a conflict, unless replace moves it to a backup first.
// Antigravity is told nothing else: it reads the folder.
func (o *Outcome) agy(e Entry, home string, replace, dryRun bool, installing map[string]bool) {
	name, m, _ := strings.Cut(e.ID, "@")
	skills := newest(home, m, name)
	if skills == "" {
		if dryRun && installing[e.ID] {
			o.Changes = append(o.Changes, Change{Agent: "agy", ID: e.ID, Action: "link", Dest: "~/" + agyFolder + "/"})
			return
		}
		o.Failures = append(o.Failures, Failure{"agy", e.ID, "no cached version of " + e.ID + " under ~/" + caches[0] + " or ~/" + caches[1] +
			"; install it for Claude or Codex first"})
		return
	}
	folders, _ := os.ReadDir(skills)
	for _, f := range folders {
		target := skills + "/" + f.Name()
		if info, err := os.Stat(target + "/SKILL.md"); err != nil || !info.Mode().IsRegular() {
			continue
		}
		link, dest := home+"/"+agyFolder+"/"+f.Name(), "~/"+agyFolder+"/"+f.Name()
		older := false
		if current, err := os.Readlink(link); err == nil {
			for _, cache := range caches {
				older = older || strings.HasPrefix(current, home+"/"+cache+"/"+m+"/"+name+"/")
			}
		}
		r := ensure.Link(link, target, replace || older, dryRun)
		switch {
		case r.Err != nil:
			o.Failures = append(o.Failures, Failure{"agy", e.ID, dest + ": " + r.Err.Error()})
		case r.Conflict != "":
			o.Conflicts = append(o.Conflicts, Conflict{"agy", e.ID, dest, target, r.Conflict + " is in place; use --replace to move it to a backup"})
		case r.Action != "":
			o.Changes = append(o.Changes, Change{Agent: "agy", ID: e.ID, Action: r.Action, Dest: dest, Target: target, Backup: r.Backup})
		}
	}
}

// Export lists the plugins installed at user scope for Claude Code and
// Codex, from each agent's own listing, with their marketplaces, and an agy
// entry for each plugin whose cached skills Antigravity's skill folder links
// to. An agent that is not installed has no entries. A marketplace whose
// source holds credentials stops the export.
func Export() (Section, error) {
	home, err := ensure.Home()
	if err != nil {
		return Section{}, err
	}
	s := Section{Plugins: []Entry{}}
	yes := true
	if _, err := exec.LookPath("claude"); err == nil {
		var markets []claudeMarket
		var listed []claudePlugin
		if err := list(&markets, "claude", "plugin", "marketplace", "list", "--json"); err != nil {
			return Section{}, err
		}
		if err := list(&listed, "claude", "plugin", "list", "--json"); err != nil {
			return Section{}, err
		}
		for _, p := range listed {
			i := slices.IndexFunc(markets, func(m claudeMarket) bool { return m.Name == market(p.ID) })
			if p.Scope != "user" || i < 0 {
				continue
			}
			// claude plugin marketplace list --json gives repo for a GitHub
			// marketplace (measured); url and path for the other kinds are
			// to verify.
			source := cmp.Or(markets[i].Repo, markets[i].URL, markets[i].Path)
			if register.HasCredentials(source) {
				return Section{}, errors.New("the source of Claude marketplace " + markets[i].Name + " contains credentials")
			}
			enabled := p.Enabled
			s.Plugins = append(s.Plugins, Entry{"claude", &Marketplace{markets[i].Name, source}, p.ID, &enabled})
		}
	}
	if _, err := exec.LookPath("codex"); err == nil {
		var markets codexMarkets
		if err := list(&markets, "codex", "plugin", "marketplace", "list", "--json"); err != nil {
			return Section{}, err
		}
		for _, m := range markets.Marketplaces {
			var plugins codexPlugins
			if err := list(&plugins, "codex", "plugin", "list", "-m", m.Name, "--json"); err != nil {
				return Section{}, err
			}
			source := ""
			if m.Source != nil {
				source = m.Source.Source
			}
			if register.HasCredentials(source) {
				return Section{}, errors.New("the source of Codex marketplace " + m.Name + " contains credentials")
			}
			for _, p := range plugins.Installed {
				enabled := p.Enabled
				s.Plugins = append(s.Plugins, Entry{"codex", &Marketplace{m.Name, source}, p.PluginID, &enabled})
			}
		}
	}
	links, _ := os.ReadDir(home + "/" + agyFolder)
	for _, l := range links {
		target, err := os.Readlink(home + "/" + agyFolder + "/" + l.Name())
		if err != nil {
			continue
		}
		for _, cache := range caches {
			rel, err := filepath.Rel(home+"/"+cache, target)
			parts := strings.Split(rel, "/")
			if err != nil || len(parts) != 5 || parts[3] != "skills" || parts[0] == ".." {
				continue
			}
			id := parts[1] + "@" + parts[0]
			if !slices.ContainsFunc(s.Plugins, func(e Entry) bool { return e.Agent == "agy" && e.ID == id }) {
				s.Plugins = append(s.Plugins, Entry{Agent: "agy", ID: id, Enabled: &yes})
			}
		}
	}
	return s, nil
}

func (o Outcome) status() string {
	switch {
	case len(o.Failures) > 0:
		return "failed"
	case len(o.BlockedBy) > 0:
		return "blocked"
	case len(o.Conflicts) > 0:
		return "conflict"
	case len(o.Changes) > 0:
		return "changed"
	}
	return "unchanged"
}
