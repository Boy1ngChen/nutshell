package card

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

type Card struct {
	Name     string    `json:"name"`
	Level    int       `json:"level"`
	Summary  string    `json:"summary,omitempty"`
	Kind     string    `json:"kind,omitempty"`
	Commands []Command `json:"commands,omitzero"`
	Needs    []string  `json:"needs,omitzero"`
	Requires []string  `json:"requires,omitzero"`
	Error    string    `json:"error,omitempty"`
}

type Command struct {
	Args       []string `json:"args"`
	Effect     string   `json:"effect"`
	Idempotent *bool    `json:"idempotent"`
}

func (c Card) valid(name string) bool {
	if c.Name != name || c.Summary == "" || c.Error != "" || (c.Level != 1 && c.Level != 2) {
		return false
	}
	if (c.Kind != "tool" && c.Kind != "check") || c.Commands == nil || c.Needs == nil || c.Requires == nil {
		return false
	}
	if slices.Contains(c.Needs, "") || slices.Contains(c.Requires, "") {
		return false
	}
	for _, cmd := range c.Commands {
		if cmd.Args == nil || cmd.Idempotent == nil || (cmd.Effect != "read" && cmd.Effect != "write" && cmd.Effect != "delete") {
			return false
		}
	}
	return true
}

var yes = true

// builtins are the cards of the tools compiled into nutshell.
var builtins = []Card{
	{Name: "scout", Level: 1, Summary: "Survey this machine read-only: OS, user, sudo, proxies, network, disk, package manager, programs",
		Kind: "tool", Commands: []Command{{Args: []string{}, Effect: "read", Idempotent: &yes}}, Needs: []string{}, Requires: []string{}},
	{Name: "need", Level: 2, Summary: "Install missing programs with the package manager or the vendor's installer; pending when sudo needs a password",
		Kind: "tool", Commands: []Command{{Args: []string{"ensure"}, Effect: "write", Idempotent: &yes},
			{Args: []string{"export"}, Effect: "read", Idempotent: &yes}, {Args: []string{"apply"}, Effect: "write", Idempotent: &yes},
			{Args: []string{"apply", "--dry-run"}, Effect: "read", Idempotent: &yes}}, Needs: []string{}, Requires: []string{}},
	{Name: "register", Level: 2, Summary: "Record named sources of tools and content, and clone the content sources on a new machine",
		Kind: "tool", Commands: []Command{{Args: []string{}, Effect: "write", Idempotent: &yes},
			{Args: []string{"export"}, Effect: "read", Idempotent: &yes}, {Args: []string{"apply"}, Effect: "write", Idempotent: &yes},
			{Args: []string{"apply", "--dry-run"}, Effect: "read", Idempotent: &yes}}, Needs: []string{}, Requires: []string{}},
	{Name: "rules", Level: 2, Summary: "Link the rule files of claude, codex and agy to one file in a registered content source",
		Kind: "tool", Commands: []Command{{Args: []string{"link"}, Effect: "write", Idempotent: &yes},
			{Args: []string{"export"}, Effect: "read", Idempotent: &yes}, {Args: []string{"apply"}, Effect: "write", Idempotent: &yes},
			{Args: []string{"apply", "--dry-run"}, Effect: "read", Idempotent: &yes}}, Needs: []string{"register"}, Requires: []string{}},
	{Name: "link", Level: 2, Summary: "Link places in HOME to files or folders in a registered content source",
		Kind: "tool", Commands: []Command{{Args: []string{"add"}, Effect: "write", Idempotent: &yes},
			{Args: []string{"list"}, Effect: "read", Idempotent: &yes}, {Args: []string{"export"}, Effect: "read", Idempotent: &yes},
			{Args: []string{"apply"}, Effect: "write", Idempotent: &yes},
			{Args: []string{"apply", "--dry-run"}, Effect: "read", Idempotent: &yes}}, Needs: []string{"register"}, Requires: []string{}},
	{Name: "skill", Level: 2, Summary: "Link skill folders in a registered content source into the agents' skill folders",
		Kind: "tool", Commands: []Command{{Args: []string{"add"}, Effect: "write", Idempotent: &yes},
			{Args: []string{"remove"}, Effect: "delete", Idempotent: &yes},
			{Args: []string{"list"}, Effect: "read", Idempotent: &yes}, {Args: []string{"export"}, Effect: "read", Idempotent: &yes},
			{Args: []string{"apply"}, Effect: "write", Idempotent: &yes},
			{Args: []string{"apply", "--dry-run"}, Effect: "read", Idempotent: &yes},
			{Args: []string{"bundled"}, Effect: "write", Idempotent: &yes},
			{Args: []string{"bundled", "--dry-run"}, Effect: "read", Idempotent: &yes}}, Needs: []string{"register"}, Requires: []string{}},
	{Name: "workdir", Level: 2, Summary: "Create the agent-work folder with its plans, handoff, projects, reports, notes and backups",
		Kind: "tool", Commands: []Command{{Args: []string{"init"}, Effect: "write", Idempotent: &yes},
			{Args: []string{"export"}, Effect: "read", Idempotent: &yes}, {Args: []string{"apply"}, Effect: "write", Idempotent: &yes},
			{Args: []string{"apply", "--dry-run"}, Effect: "read", Idempotent: &yes}}, Needs: []string{"register"}, Requires: []string{}},
	{Name: "setting", Level: 2, Summary: "Read and set allowlisted Codex, Claude and git settings and Codex's approval rules, backing up each file first",
		Kind: "tool", Commands: []Command{{Args: []string{"get"}, Effect: "read", Idempotent: &yes},
			{Args: []string{"set"}, Effect: "write", Idempotent: &yes}, {Args: []string{"export"}, Effect: "read", Idempotent: &yes},
			{Args: []string{"apply"}, Effect: "write", Idempotent: &yes},
			{Args: []string{"apply", "--dry-run"}, Effect: "read", Idempotent: &yes}}, Needs: []string{}, Requires: []string{}},
	{Name: "plugin", Level: 2, Summary: "Add marketplaces, install plugins and set them enabled or disabled for Claude Code and Codex, and link cached plugin skills for Antigravity",
		Kind: "tool", Commands: []Command{{Args: []string{"export"}, Effect: "read", Idempotent: &yes},
			{Args: []string{"apply"}, Effect: "write", Idempotent: &yes},
			{Args: []string{"apply", "--dry-run"}, Effect: "read", Idempotent: &yes}}, Needs: []string{}, Requires: []string{}},
	{Name: "orca", Level: 2, Summary: "Move Orca bots: carry each bot home as files (SOUL.md linked, memory, skills and tools copied once), then rebuild its chats, items and automations (switched off) in Orca from the bot's own chat",
		Kind: "tool", Commands: []Command{{Args: []string{"export"}, Effect: "read", Idempotent: &yes},
			{Args: []string{"apply"}, Effect: "write", Idempotent: &yes},
			{Args: []string{"apply", "--dry-run"}, Effect: "read", Idempotent: &yes}}, Needs: []string{"register"}, Requires: []string{}},
	{Name: "rebuild", Level: 2, Summary: "List what a user made that may need rebuilding, keep rebuild notes, and turn each into a manual pending entry on the new machine",
		Kind: "tool", Commands: []Command{{Args: []string{"scan"}, Effect: "read", Idempotent: &yes},
			{Args: []string{"note"}, Effect: "write", Idempotent: &yes}, {Args: []string{"skip"}, Effect: "write", Idempotent: &yes},
			{Args: []string{"forget"}, Effect: "delete", Idempotent: &yes}, {Args: []string{"show"}, Effect: "read", Idempotent: &yes},
			{Args: []string{"export"}, Effect: "read", Idempotent: &yes}, {Args: []string{"apply"}, Effect: "read", Idempotent: &yes},
			{Args: []string{"apply", "--dry-run"}, Effect: "read", Idempotent: &yes}}, Needs: []string{}, Requires: []string{}},
	{Name: "repo", Level: 2, Summary: "List the user's git repositories with their unpushed work, and clone each back at the same place with the same checkout",
		Kind: "tool", Commands: []Command{{Args: []string{"export"}, Effect: "read", Idempotent: &yes},
			{Args: []string{"apply"}, Effect: "write", Idempotent: &yes},
			{Args: []string{"apply", "--dry-run"}, Effect: "read", Idempotent: &yes}}, Needs: []string{}, Requires: []string{}},
	{Name: "secret", Level: 2, Summary: "List the logins and SSH keys to make again on a new machine, by name only, and report each until it works",
		Kind: "tool", Commands: []Command{{Args: []string{"export"}, Effect: "read", Idempotent: &yes},
			{Args: []string{"apply"}, Effect: "read", Idempotent: &yes},
			{Args: []string{"apply", "--dry-run"}, Effect: "read", Idempotent: &yes}}, Needs: []string{}, Requires: []string{}},
	{Name: "key", Level: 1, Summary: "Make a new SSH key and register it at its places, checking each with a login only that key can make",
		Kind: "tool", Commands: []Command{{Args: []string{"new"}, Effect: "write"}, {Args: []string{"new", "--dry-run"}, Effect: "read", Idempotent: &yes},
			{Args: []string{"authorize"}, Effect: "write", Idempotent: &yes}, {Args: []string{"authorize", "--dry-run"}, Effect: "read", Idempotent: &yes}},
		Needs: []string{}, Requires: []string{}},
	{Name: "pack", Level: 1, Summary: "Write the move package: the manifest, the nutshell builds, and the sources, bot homes and work folder the manifest only lists",
		Kind: "tool", Commands: []Command{{Args: []string{}, Effect: "write"}}, Needs: []string{}, Requires: []string{}},
	{Name: "unpack", Level: 1, Summary: "Put the parts of a move package where the manifest inside it expects them on the new machine",
		Kind: "tool", Commands: []Command{{Args: []string{}, Effect: "write", Idempotent: &yes}, {Args: []string{"--dry-run"}, Effect: "read", Idempotent: &yes}},
		Needs: []string{}, Requires: []string{}},
	{Name: "review", Level: 1, Summary: "Have a separate, read-only reviewer CLI (review.order: codex, claude, tried in turn) review a plan, a diff or one Orca round and report P0 to P3 counts",
		Kind: "tool", Commands: []Command{{Args: []string{"plan"}, Effect: "read", Idempotent: &yes},
			{Args: []string{"diff"}, Effect: "read", Idempotent: &yes},
			{Args: []string{"round"}, Effect: "write", Idempotent: &yes}}, Needs: []string{}, Requires: []string{}},
	{Name: "project", Level: 1, Summary: "Bring a repository inside the borders: notes folders in agent-work, and AI material kept out of git when project.keep_ai_files_out is on",
		Kind: "tool", Commands: []Command{{Args: []string{"adopt"}, Effect: "write", Idempotent: &yes},
			{Args: []string{"adopt", "--dry-run"}, Effect: "read", Idempotent: &yes}}, Needs: []string{"workdir"}, Requires: []string{"git"}},
	{Name: "rules-agree", Level: 1, Summary: "Check that the rule file of every agent the rules section lists links to the same file",
		Kind: "check", Commands: []Command{{Args: []string{"--agents"}, Effect: "read", Idempotent: &yes}}, Needs: []string{}, Requires: []string{}},
	{Name: "no-ai-material", Level: 1, Summary: "Check that a repository tracks no CLAUDE.md, AGENTS.override.md, GEMINI.md or .claude/ (in check and exam only when project.keep_ai_files_out is on)",
		Kind: "check", Commands: []Command{{Args: []string{"--repo"}, Effect: "read", Idempotent: &yes}}, Needs: []string{}, Requires: []string{"git"}},
	{Name: "skills-in-place", Level: 1, Summary: "Check that every managed skill link and the bundled skills are in place in the agents' skill folders",
		Kind: "check", Commands: []Command{{Args: []string{}, Effect: "read", Idempotent: &yes}}, Needs: []string{}, Requires: []string{}},
	{Name: "agent-work-in-place", Level: 1, Summary: "Check that the agent-work folder is recorded and holds plans, handoff, projects, reports, notes and backups",
		Kind: "check", Commands: []Command{{Args: []string{}, Effect: "read", Idempotent: &yes}}, Needs: []string{}, Requires: []string{}},
	{Name: "tool", Level: 1, Summary: "Write a new nutshell-<name> tool or check from a template into a registered tools source",
		Kind: "tool", Commands: []Command{{Args: []string{"new"}, Effect: "write", Idempotent: &yes}}, Needs: []string{}, Requires: []string{}},
	{Name: "init", Level: 1, Summary: "Start a setup folder with starter rules and a starter manifest on a machine with no move package",
		Kind: "tool", Commands: []Command{{Args: []string{}, Effect: "write", Idempotent: &yes}}, Needs: []string{}, Requires: []string{}},
}

func Builtins() []Card {
	return slices.Clone(builtins)
}

func Scan(dir string) ([]Card, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var cards []Card
	for _, entry := range entries {
		path := dir + "/" + entry.Name()
		info, ok := executable(path)
		if !ok {
			continue
		}
		name, ok := strings.CutPrefix(entry.Name(), "nutshell-")
		if !ok || name == "" {
			cards = append(cards, Card{Name: entry.Name()})
			continue
		}
		cards = append(cards, cachedDescribe(path, name, info))
	}
	return cards, nil
}

// Find returns the card of dir/nutshell-<name> and its path when that file is
// an executable, running describe only on a cache miss.
// The directory must list that exact name: on a case-insensitive file system
// the path would also open NUTSHELL-<name>, which never opted in.
func Find(dir, name string) (Card, string, bool) {
	file := "nutshell-" + name
	info, ok := executable(dir + "/" + file)
	if name == "" || strings.Contains(name, "/") || !ok {
		return Card{}, "", false
	}
	entries, _ := os.ReadDir(dir)
	if !slices.ContainsFunc(entries, func(e os.DirEntry) bool { return e.Name() == file }) {
		return Card{}, "", false
	}
	return cachedDescribe(dir+"/"+file, name, info), dir + "/" + file, true
}

func executable(path string) (os.FileInfo, bool) {
	info, err := os.Stat(path)
	return info, err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0111 != 0
}

const maxCardSize = 1 << 20

type cardOutput []byte

func (out *cardOutput) Write(p []byte) (int, error) {
	keep := min(len(p), maxCardSize+1-len(*out))
	*out = append(*out, p[:keep]...)
	return len(p), nil
}

func describe(path, name string) Card {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "describe")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = sync.OnceValue(func() error {
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	})
	cmd.WaitDelay = 100 * time.Millisecond
	var data cardOutput
	cmd.Stdout = &data
	err := cmd.Run()
	if err != nil && cmd.Process != nil {
		cmd.Cancel()
	}
	if len(data) > maxCardSize {
		return Card{Name: name, Level: 1, Error: "describe output too large"}
	}
	if ctx.Err() != nil || err == exec.ErrWaitDelay {
		return Card{Name: name, Level: 1, Error: "describe timeout"}
	}
	if err != nil {
		return Card{Name: name, Level: 1, Error: err.Error()}
	}
	var c Card
	if json.Unmarshal(data, &c) != nil || !c.valid(name) {
		return Card{Name: name, Level: 1, Error: "invalid describe card"}
	}
	return c
}
