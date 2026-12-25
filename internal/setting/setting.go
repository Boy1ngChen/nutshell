package setting

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"

	"github.com/Boy1ngChen/nutshell/internal/cfgfile"
	"github.com/Boy1ngChen/nutshell/internal/credfile"
	"github.com/Boy1ngChen/nutshell/internal/ensure"
	"github.com/Boy1ngChen/nutshell/internal/register"
)

// kind is the type a setting's value must have.
type kind int

const (
	text kind = iota
	number
	flag
	object
	gitbool
	reviewers
)

// Reviewers are the CLIs the review tool knows how to run read-only.
var Reviewers = []string{"codex", "claude"}

// file names the config file a setting lives in.
type file int

const (
	codexFile file = iota
	claudeFile
	gitFile
	stateFile
)

type key struct {
	file file
	name string
	kind kind
}

// allowlist holds every setting setting reads and writes. Keys that hold
// credentials are never on it. Left out on purpose: enabledPlugins and
// extraKnownMarketplaces (the plugin tool's), hooks and statusLine (they
// belong to one machine; Orca installs its own hooks).
var allowlist = map[string]key{
	"codex.approval_policy":                    {codexFile, "approval_policy", text},
	"codex.sandbox_mode":                       {codexFile, "sandbox_mode", text},
	"codex.project_doc_max_bytes":              {codexFile, "project_doc_max_bytes", number},
	"codex.model":                              {codexFile, "model", text},
	"codex.model_reasoning_effort":             {codexFile, "model_reasoning_effort", text},
	"claude.model":                             {claudeFile, "model", text},
	"claude.effortLevel":                       {claudeFile, "effortLevel", text},
	"claude.modelSettings":                     {claudeFile, "modelSettings", object},
	"claude.skipDangerousModePermissionPrompt": {claudeFile, "skipDangerousModePermissionPrompt", flag},
	"claude.switchModelsOnFlag":                {claudeFile, "switchModelsOnFlag", flag},
	"git.format.signoff":                       {gitFile, "format.signoff", gitbool},
	"git.init.defaultBranch":                   {gitFile, "init.defaultBranch", text},
	"git.filter.lfs.required":                  {gitFile, "filter.lfs.required", gitbool},
	"git.filter.lfs.clean":                     {gitFile, "filter.lfs.clean", text},
	"git.filter.lfs.smudge":                    {gitFile, "filter.lfs.smudge", text},
	"git.filter.lfs.process":                   {gitFile, "filter.lfs.process", text},
	"review.order":                             {stateFile, "review.order", reviewers},
	"review.codex.model":                       {stateFile, "review.codex.model", text},
	"review.codex.effort":                      {stateFile, "review.codex.effort", text},
	"review.codex.round_model":                 {stateFile, "review.codex.round_model", text},
	"review.codex.round_effort":                {stateFile, "review.codex.round_effort", text},
	"review.claude.model":                      {stateFile, "review.claude.model", text},
	"review.claude.effort":                     {stateFile, "review.claude.effort", text},
	"review.claude.round_model":                {stateFile, "review.claude.round_model", text},
	"review.claude.round_effort":               {stateFile, "review.claude.round_effort", text},
	"project.keep_ai_files_out":                {stateFile, "project.keep_ai_files_out", flag},
}

// ErrWithheld is the error of Get for a value that may hold a credential.
var ErrWithheld = errors.New("its value may hold a credential, so it is not shown")

// Lookup returns the allowlisted setting called name.
func Lookup(name string) (key, bool) {
	k, ok := allowlist[name]
	return k, ok
}

// Section is the setting part of the manifest: allowlisted settings and
// their values, and the lines of Codex's approval rules. Export lists the
// settings it leaves out by name and the rules by line, never by content;
// apply ignores both lists.
type Section struct {
	Settings         map[string]json.RawMessage `json:"settings"`
	CodexRules       []string                   `json:"codex_rules"`
	WithheldSettings []string                   `json:"withheld_settings,omitempty"`
	WithheldRules    []Withheld                 `json:"withheld_rules,omitempty"`
}

type Withheld struct {
	Line   int    `json:"line"`
	Reason string `json:"reason"`
}

// Outcome is apply's report. Status is derived from the lists. Changes name
// keys, never values, so the log holds no value.
type Outcome struct {
	Status    string     `json:"status"`
	Changes   []Change   `json:"changes"`
	Pending   []Pending  `json:"pending"`
	Conflicts []Conflict `json:"conflicts"`
	Failures  []Failure  `json:"failures"`
	BlockedBy []string   `json:"blocked_by"`
}

// Pending is a setting the manifest wants set, with the value left to this
// machine (null), that is not set yet. setting checks it again itself on the
// next apply, so it is never marked with nutshell done.
type Pending struct {
	ID    string `json:"id"`
	Need  string `json:"need"`
	Check string `json:"check"`
}

type Change struct {
	Key    string `json:"key"`
	Path   string `json:"path"`
	Action string `json:"action"`
	Backup string `json:"backup,omitempty"`
}

// Conflict is a setting whose value differs from the wanted one. Both
// values are shown unless either may hold a credential.
type Conflict struct {
	Key     string          `json:"key"`
	Path    string          `json:"path"`
	Current json.RawMessage `json:"current,omitempty"`
	Wanted  json.RawMessage `json:"wanted,omitempty"`
	Reason  string          `json:"reason"`
}

type Failure struct {
	Key     string `json:"key"`
	Message string `json:"message"`
}

// Value reads the text of a value given on the command line as the type the
// setting name needs.
func Value(name, text string) (json.RawMessage, error) {
	k, ok := Lookup(name)
	if !ok {
		return nil, notAllowed(name)
	}
	var v any = text
	switch k.kind {
	case number:
		n, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			return nil, errors.New(name + " takes an integer")
		}
		v = n
	case flag:
		b, err := strconv.ParseBool(text)
		if err != nil || (text != "true" && text != "false") {
			return nil, errors.New(name + " takes true or false")
		}
		v = b
	case object:
		return json.RawMessage(text), checkValue(name, k, json.RawMessage(text))
	case reviewers:
		v = strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == ' ' })
	}
	raw, _ := json.Marshal(v)
	return raw, checkValue(name, k, raw)
}

func notAllowed(name string) error {
	return errors.New(name + " is not a setting nutshell manages; run nutshell setting --help for the list")
}

// unset reports the wanted value null: set to anything this machine chooses.
func unset(raw json.RawMessage) bool {
	return string(bytes.TrimSpace(raw)) == "null"
}

// checkValue reports a value that is not of the setting's type.
func checkValue(name string, k key, raw json.RawMessage) error {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return errors.New(name + ": not a JSON value")
	}
	var ok bool
	switch k.kind {
	case text:
		_, ok = v.(string)
	case number:
		f, isNumber := v.(float64)
		ok = isNumber && f == float64(int64(f))
	case flag:
		_, ok = v.(bool)
	case object:
		_, ok = v.(map[string]any)
	case gitbool:
		ok = v == "true" || v == "false"
	case reviewers:
		_, ok = order(raw)
	}
	if !ok {
		return errors.New(name + " takes " + [...]string{"a string", "an integer", "true or false", "a JSON object", `"true" or "false"`,
			"reviewers to try in turn, each once, of " + strings.Join(Reviewers, " and ")}[k.kind])
	}
	return nil
}

// order reads a review order: a non-empty list of known reviewers, each
// once.
func order(raw json.RawMessage) ([]string, bool) {
	var list []string
	if json.Unmarshal(raw, &list) != nil || len(list) == 0 {
		return nil, false
	}
	for i, cli := range list {
		if !slices.Contains(Reviewers, cli) || slices.Contains(list[:i], cli) {
			return nil, false
		}
	}
	return list, true
}

// Check reports a section that cannot be applied anywhere: a setting not on
// the allowlist, a value of the wrong type (null, left to the machine, is
// allowed), or a rule that is not one prefix_rule(...) line or may hold a
// credential.
func (s Section) Check() error {
	for name, raw := range s.Settings {
		k, ok := Lookup(name)
		if !ok {
			return notAllowed(name)
		}
		if err := checkValue(name, k, raw); err != nil && !unset(raw) {
			return err
		}
	}
	for i, r := range s.CodexRules {
		if problem := ruleProblem(r); problem != "" {
			return fmt.Errorf("codex rule %d %s", i+1, problem)
		}
	}
	return nil
}

// Requires lists the programs applying s needs: git when s holds a git
// setting, and git-lfs too when one is a git lfs filter setting, which makes
// checkouts that use LFS fail without it; and the reviewer CLIs review.order
// lists, which review runs.
func Requires(s Section) []string {
	git, lfs := false, false
	for name := range s.Settings {
		k, ok := Lookup(name)
		git = git || ok && k.file == gitFile
		lfs = lfs || ok && strings.HasPrefix(name, "git.filter.lfs.")
	}
	programs := []string{}
	switch {
	case lfs:
		programs = []string{"git", "git-lfs"}
	case git:
		programs = []string{"git"}
	}
	if list, ok := order(s.Settings["review.order"]); ok {
		programs = append(programs, list...)
	}
	return programs
}

// ruleProblem says why rule cannot be exported or applied, or "".
func ruleProblem(rule string) string {
	switch {
	case !oneRule(rule):
		return "is not one prefix_rule(...) line"
	case credfile.Text(rule):
		return "may hold a credential"
	}
	return ""
}

// oneRule reports whether rule is a whole prefix_rule(...) call on one line,
// with nothing after its closing parenthesis.
func oneRule(rule string) bool {
	if !strings.HasPrefix(rule, "prefix_rule(") || strings.ContainsAny(rule, "\r\n") {
		return false
	}
	var open []byte
	var quote byte
	for i := 0; i < len(rule); i++ {
		switch c := rule[i]; {
		case quote != 0:
			if c == '\\' {
				i++
			} else if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '#':
			return false
		case c == '(' || c == '[' || c == '{':
			open = append(open, c)
		case c == ')' || c == ']' || c == '}':
			if open[len(open)-1] != map[byte]byte{')': '(', ']': '[', '}': '{'}[c] {
				return false
			}
			open = open[:len(open)-1]
			if len(open) == 0 && i != len(rule)-1 {
				return false
			}
		}
	}
	return len(open) == 0 && quote == 0
}

// paths are the config files, by file; nutshell's own settings (review.*
// and project.keep_ai_files_out) are kept in nutshell's state.
func paths(home string) (map[file]string, error) {
	state, err := register.StateFile("settings.json")
	return map[file]string{codexFile: home + "/.codex/config.toml", claudeFile: home + "/.claude/settings.json", gitFile: gitConfig(home),
		stateFile: state}, err
}

// rulesPath is Codex's approval rules file.
func rulesPath(home string) string {
	return home + "/.codex/rules/default.rules"
}

// gitConfig is the file git config --global writes: $GIT_CONFIG_GLOBAL when
// set, else ~/.gitconfig, unless only $XDG_CONFIG_HOME/git/config exists
// (https://git-scm.com/docs/git-config#FILES).
func gitConfig(home string) string {
	if p := os.Getenv("GIT_CONFIG_GLOBAL"); p != "" {
		return p
	}
	xdg := os.Getenv("XDG_CONFIG_HOME")
	if xdg == "" {
		xdg = home + "/.config"
	}
	if _, err := os.Stat(home + "/.gitconfig"); err != nil {
		if _, err := os.Stat(xdg + "/git/config"); err == nil {
			return xdg + "/git/config"
		}
	}
	return home + "/.gitconfig"
}

// read returns the contents of the file at path, empty when it is absent.
func read(path string) ([]byte, bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	return data, err == nil, err
}

// current returns the value of k in the content of its file, as JSON.
func current(k key, content []byte) (json.RawMessage, bool, error) {
	switch k.file {
	case codexFile:
		v, found, err := cfgfile.TOMLGet(content, k.name)
		if err != nil || !found {
			return nil, false, err
		}
		raw, err := json.Marshal(v)
		return raw, true, err
	case claudeFile, stateFile:
		if len(bytes.TrimSpace(content)) == 0 {
			return nil, false, nil
		}
		return cfgfile.JSONGet(content, k.name)
	}
	args := []string{"config", "--global", "--includes"}
	if k.kind == gitbool {
		args = append(args, "--type=bool")
	}
	out, err := register.GitCommand(append(args, "--get", k.name)...).Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("git config --get %s: %w", k.name, err)
	}
	raw, err := json.Marshal(strings.TrimSuffix(string(out), "\n"))
	return raw, true, err
}

// edited returns content with k set to raw.
func edited(k key, content []byte, raw json.RawMessage) ([]byte, error) {
	if k.file == claudeFile || k.file == stateFile {
		return cfgfile.JSONSet(content, k.name, raw)
	}
	var v any
	switch k.kind {
	case number:
		var n int64
		if err := json.Unmarshal(raw, &n); err != nil {
			return nil, err
		}
		v = n
	case flag:
		var b bool
		json.Unmarshal(raw, &b)
		v = b
	default:
		var s string
		json.Unmarshal(raw, &s)
		v = s
	}
	return cfgfile.TOMLSet(content, k.name, v)
}

// same reports whether two JSON values are equal.
func same(a, b json.RawMessage) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	cx, _ := json.Marshal(x)
	cy, _ := json.Marshal(y)
	return bytes.Equal(cx, cy)
}

// Get returns the current value of the setting called name, or ErrWithheld
// when that value may hold a credential.
func Get(name string) (json.RawMessage, bool, error) {
	k, ok := Lookup(name)
	if !ok {
		return nil, false, notAllowed(name)
	}
	home, err := ensure.Home()
	if err != nil {
		return nil, false, err
	}
	files, err := paths(home)
	if err != nil {
		return nil, false, err
	}
	content, _, err := read(files[k.file])
	if err != nil {
		return nil, false, err
	}
	raw, found, err := current(k, content)
	if err != nil {
		return nil, false, fmt.Errorf("%s: %w", name, err)
	}
	if credfile.Text(string(raw)) {
		return nil, false, ErrWithheld
	}
	return raw, found, nil
}

// Export returns every allowlisted setting that is set, and the prefix rules
// of Codex's approval rules file, one line each. A setting whose value may
// hold a credential is withheld by name; a rule that is not one
// prefix_rule(...) line or may hold a credential is withheld by line number
// and reason. Neither text is given.
func Export() (Section, error) {
	home, err := ensure.Home()
	if err != nil {
		return Section{}, err
	}
	s := Section{Settings: map[string]json.RawMessage{}, CodexRules: []string{}}
	names := []string{}
	for name := range allowlist {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		raw, found, err := Get(name)
		if errors.Is(err, ErrWithheld) {
			s.WithheldSettings = append(s.WithheldSettings, name)
			continue
		}
		if err != nil {
			return Section{}, err
		}
		if found {
			s.Settings[name] = raw
		}
	}
	rules, _, err := read(rulesPath(home))
	if err != nil {
		return Section{}, err
	}
	for i, line := range strings.Split(string(rules), "\n") {
		if line = strings.TrimSpace(line); !strings.HasPrefix(line, "prefix_rule(") {
			continue
		}
		if problem := ruleProblem(line); problem != "" {
			s.WithheldRules = append(s.WithheldRules, Withheld{i + 1, "rule " + problem})
			continue
		}
		s.CodexRules = append(s.CodexRules, line)
	}
	return s, nil
}

// Apply sets each setting of the section that is not set, through cfgfile:
// in Codex's and Claude's files directly, in git's through git config after
// cfgfile.Save. A setting set to another value is a conflict and stays,
// unless replace is given. A setting wanted as null is never written; it is
// pending until it is set, to any value. Each rule line not yet in Codex's
// rules file is added; lines already there stay, others included. A file
// inside a registered source is never written. A section with git settings
// is blocked by need when git is missing, before anything is written. A dry
// run reports the same and changes nothing.
func Apply(s Section, replace, dryRun bool) (Outcome, error) {
	o := Outcome{Changes: []Change{}, Pending: []Pending{}, Conflicts: []Conflict{}, Failures: []Failure{}, BlockedBy: []string{}}
	if slices.Contains(Requires(s), "git") {
		if _, err := exec.LookPath("git"); err != nil {
			o.BlockedBy = append(o.BlockedBy, "need")
			o.Status = o.status()
			return o, nil
		}
	}
	home, err := ensure.Home()
	if err != nil {
		return Outcome{}, err
	}
	sources, err := register.Load()
	if err != nil {
		return Outcome{}, err
	}
	names := make([]string, 0, len(s.Settings))
	for name := range s.Settings {
		names = append(names, name)
	}
	slices.Sort(names)
	files, err := paths(home)
	if err != nil {
		return Outcome{}, err
	}
	for _, f := range []file{codexFile, claudeFile, gitFile, stateFile} {
		var mine []string
		for _, name := range names {
			if k, _ := Lookup(name); k.file == f {
				mine = append(mine, name)
			}
		}
		if len(mine) > 0 {
			o.applyFile(f, files[f], mine, s.Settings, sources, replace, dryRun)
		}
	}
	if len(s.CodexRules) > 0 {
		o.applyRules(rulesPath(home), s.CodexRules, sources, dryRun)
	}
	o.Status = o.status()
	return o, nil
}

// writeState writes nutshell's own settings file, which needs no backup.
func writeState(path string, content []byte) error {
	return register.SaveJSON(path, json.RawMessage(content))
}

// writable reports why path may not be written, or "".
func writable(path string, sources []register.Source) string {
	real, err := cfgfile.Real(path)
	if err != nil {
		return err.Error()
	}
	if in, ok := ensure.InSource(real, sources); ok {
		return path + " lies inside source " + in
	}
	return ""
}

func (o *Outcome) applyFile(f file, path string, names []string, values map[string]json.RawMessage, sources []register.Source, replace, dryRun bool) {
	if reason := writable(path, sources); reason != "" {
		for _, name := range names {
			o.Failures = append(o.Failures, Failure{name, reason})
		}
		return
	}
	content, exists, err := read(path)
	if err != nil {
		o.Failures = append(o.Failures, Failure{names[0], err.Error()})
		return
	}
	for _, name := range names {
		k, _ := Lookup(name)
		now, found, err := current(k, content)
		if err != nil {
			o.Failures = append(o.Failures, Failure{name, "cannot read it in " + path + ": " + err.Error()})
			continue
		}
		if unset(values[name]) {
			if !found {
				o.Pending = append(o.Pending, Pending{"setting:unset:" + name, "set it with nutshell setting set " + name + " <value>", "setting apply checks again"})
			}
			continue
		}
		if found && same(now, values[name]) {
			continue
		}
		if found && !replace {
			c := Conflict{Key: name, Path: path, Reason: "set to another value, which nutshell did not set; use --replace to change it (the file is backed up first)"}
			if f == stateFile {
				c.Reason = "set to another value; use --replace to change it"
			}
			if !credfile.Text(string(now)) && !credfile.Text(string(values[name])) {
				c.Current, c.Wanted = now, values[name]
			}
			o.Conflicts = append(o.Conflicts, c)
			continue
		}
		action := "set"
		if !exists {
			action = "create"
		}
		if f == gitFile {
			if !dryRun {
				if err := cfgfile.Save(path); err != nil {
					o.Failures = append(o.Failures, Failure{name, err.Error()})
					continue
				}
				var v string
				json.Unmarshal(values[name], &v)
				if out, err := register.GitCommand("config", "--global", k.name, v).CombinedOutput(); err != nil {
					o.Failures = append(o.Failures, Failure{name, "git config failed: " + strings.TrimSpace(string(out))})
					continue
				}
				if after, _, err := current(k, nil); err != nil || !same(after, values[name]) {
					o.Failures = append(o.Failures, Failure{name, "git config wrote it to " + path + ", but git still reads another value; an include later in the file may set it"})
					if now, _, _ := read(path); !bytes.Equal(now, content) {
						o.Changes = append(o.Changes, Change{name, path, action, cfgfile.Backup(path)})
					}
					continue
				}
			}
		} else {
			next, err := edited(k, content, values[name])
			if err != nil {
				o.Failures = append(o.Failures, Failure{name, "cannot edit it in " + path + ": " + err.Error()})
				continue
			}
			if !dryRun {
				write := cfgfile.Write
				if f == stateFile {
					write = writeState
				}
				if err := write(path, next); err != nil {
					o.Failures = append(o.Failures, Failure{name, err.Error()})
					continue
				}
			}
			content = next
		}
		exists = true
		o.Changes = append(o.Changes, Change{name, path, action, cfgfile.Backup(path)})
	}
}

func (o *Outcome) applyRules(path string, rules []string, sources []register.Source, dryRun bool) {
	if reason := writable(path, sources); reason != "" {
		o.Failures = append(o.Failures, Failure{"codex_rules", reason})
		return
	}
	content, exists, err := read(path)
	if err != nil {
		o.Failures = append(o.Failures, Failure{"codex_rules", err.Error()})
		return
	}
	have := map[string]bool{}
	for _, line := range strings.Split(string(content), "\n") {
		have[strings.TrimSpace(line)] = true
	}
	next := content
	var added []Change
	for i, r := range rules {
		if have[r] {
			continue
		}
		have[r] = true
		if len(next) > 0 && !bytes.HasSuffix(next, []byte("\n")) {
			next = append(next, '\n')
		}
		next = append(next, r+"\n"...)
		action := "add"
		if !exists && len(added) == 0 {
			action = "create"
		}
		added = append(added, Change{fmt.Sprintf("codex_rules[%d]", i), path, action, ""})
	}
	if len(added) == 0 {
		return
	}
	if !dryRun {
		if err := cfgfile.Write(path, next); err != nil {
			o.Failures = append(o.Failures, Failure{"codex_rules", err.Error()})
			return
		}
	}
	for _, c := range added {
		c.Backup = cfgfile.Backup(path)
		o.Changes = append(o.Changes, c)
	}
}

func (o Outcome) status() string {
	switch {
	case len(o.Failures) > 0:
		return "failed"
	case len(o.BlockedBy) > 0:
		return "blocked"
	case len(o.Conflicts) > 0:
		return "conflict"
	case len(o.Pending) > 0:
		return "pending"
	case len(o.Changes) > 0:
		return "changed"
	}
	return "unchanged"
}
