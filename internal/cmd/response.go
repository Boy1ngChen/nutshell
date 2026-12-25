package cmd

import (
	"github.com/Boy1ngChen/nutshell/internal/adopt"
	"github.com/Boy1ngChen/nutshell/internal/bot"
	"github.com/Boy1ngChen/nutshell/internal/card"
	"github.com/Boy1ngChen/nutshell/internal/check"
	"github.com/Boy1ngChen/nutshell/internal/key"
	"github.com/Boy1ngChen/nutshell/internal/orca"
	"github.com/Boy1ngChen/nutshell/internal/pack"
	"github.com/Boy1ngChen/nutshell/internal/plugin"
	"github.com/Boy1ngChen/nutshell/internal/project"
	"github.com/Boy1ngChen/nutshell/internal/rebuild"
	"github.com/Boy1ngChen/nutshell/internal/register"
	"github.com/Boy1ngChen/nutshell/internal/repo"
	"github.com/Boy1ngChen/nutshell/internal/review"
	"github.com/Boy1ngChen/nutshell/internal/runner"
	"github.com/Boy1ngChen/nutshell/internal/scout"
	"github.com/Boy1ngChen/nutshell/internal/secret"
	"github.com/Boy1ngChen/nutshell/internal/setting"
)

type response struct {
	Help             string              `json:"help,omitempty"`
	Version          string              `json:"version,omitempty"`
	Status           string              `json:"status,omitempty"`
	Adopt            *adopt.Result       `json:"adopt,omitempty"`
	Sources          []register.Entry    `json:"sources,omitzero"`
	Programs         []string            `json:"programs,omitzero"`
	Source           string              `json:"source,omitempty"`
	Path             string              `json:"path,omitempty"`
	Agents           []string            `json:"agents,omitzero"`
	Links            any                 `json:"links,omitzero"`
	Skills           any                 `json:"skills,omitzero"`
	Bundled          bool                `json:"bundled,omitempty"`
	Kept             any                 `json:"kept,omitzero"`
	Settings         any                 `json:"settings,omitzero"`
	Plugins          []plugin.Entry      `json:"plugins,omitzero"`
	Bots             []bot.Bot           `json:"bots,omitzero"`
	SkippedBots      []bot.Skip          `json:"skipped_bots,omitzero"`
	OrcaBots         []orca.OrcaBot      `json:"orca_bots,omitzero"`
	Items            []orca.Item         `json:"items,omitzero"`
	ClosedItems      []orca.ClosedItem   `json:"closed_items,omitzero"`
	Automations      []orca.Automation   `json:"automations,omitzero"`
	Chats            []orca.Chat         `json:"chats,omitzero"`
	WithheldText     []orca.Withheld     `json:"withheld_text,omitzero"`
	MayBeStale       []orca.Fact         `json:"may_be_stale,omitzero"`
	Gone             []orca.Fact         `json:"gone,omitzero"`
	PromptEdits      []orca.Fact         `json:"prompt_edits,omitzero"`
	NotAsked         string              `json:"not_asked,omitempty"`
	Candidates       []rebuild.Candidate `json:"candidates,omitzero"`
	Notes            []rebuild.Note      `json:"notes,omitzero"`
	Note             string              `json:"note,omitempty"`
	Skips            []rebuild.Skip      `json:"skips,omitzero"`
	Missing          []rebuild.Missing   `json:"missing,omitzero"`
	NotSeen          []string            `json:"not_seen,omitzero"`
	MayHoldCreds     []int               `json:"may_hold_credentials,omitzero"`
	Text             string              `json:"text,omitempty"`
	Counts           any                 `json:"counts,omitzero"`
	Reviewer         *review.Reviewer    `json:"reviewer,omitempty"`
	Review           string              `json:"review,omitempty"`
	Blocking         *bool               `json:"blocking,omitempty"`
	Project          *project.Report     `json:"project,omitempty"`
	CodexRules       []string            `json:"codex_rules,omitzero"`
	WithheldSettings []string            `json:"withheld_settings,omitzero"`
	WithheldRules    []setting.Withheld  `json:"withheld_rules,omitzero"`
	SiblingOf        string              `json:"sibling_of,omitempty"`
	Name             string              `json:"name,omitempty"`
	Changes          any                 `json:"changes,omitzero"`
	Pending          any                 `json:"pending,omitzero"`
	Conflicts        any                 `json:"conflicts,omitzero"`
	Failures         any                 `json:"failures,omitzero"`
	BlockedBy        []string            `json:"blocked_by,omitzero"`
	WithheldFiles    []bot.Withheld      `json:"withheld_files,omitzero"`
	SkippedEntries   []bot.SkippedEntry  `json:"skipped_entries,omitzero"`
	Tools            []card.Card         `json:"tools,omitzero"`
	Skipped          any                 `json:"skipped,omitzero"`
	Repos            []repo.Repo         `json:"repos,omitzero"`
	SourcesUnpushed  []repo.Source       `json:"sources_unpushed,omitzero"`
	NotScanned       string              `json:"not_scanned,omitempty"`
	Logins           []secret.Login      `json:"logins,omitzero"`
	Keys             []secret.Key        `json:"keys,omitzero"`
	PublicKey        string              `json:"public_key,omitempty"`
	Fingerprint      string              `json:"fingerprint,omitempty"`
	Places           []key.Place         `json:"places,omitzero"`
	Package          string              `json:"package,omitempty"`
	Parts            []pack.Part         `json:"parts,omitzero"`
	Withheld         []pack.Withheld     `json:"withheld,omitzero"`
	RepoFacts        *repoFacts          `json:"repo,omitempty"`
	Manifest         string              `json:"manifest,omitempty"`
	Log              []runner.Entry      `json:"log,omitzero"`
	Scout            *scout.Report       `json:"scout,omitempty"`
	Nutshell         int                 `json:"nutshell,omitempty"`
	Sections         any                 `json:"sections,omitzero"`
	OK               *bool               `json:"ok,omitempty"`
	Applicable       *bool               `json:"applicable,omitempty"`
	Findings         []check.Finding     `json:"findings,omitzero"`
	Checks           []check.Report      `json:"checks,omitzero"`
	Error            *cliError           `json:"error,omitempty"`
	// raw is an external tool's output, printed as is with its exit code.
	raw      []byte
	toolExit int
	// code, when set, is the exit code of a built-in that has its own.
	code int
}

type skippedSource struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	Error string `json:"error"`
}

type cliError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (r response) exit() int {
	switch {
	case r.code != 0:
		return r.code
	case r.Error != nil || r.Status == "failed":
		return 1
	case r.Status == "conflict":
		return 3
	case r.Status == "blocked":
		return 4
	}
	return 0
}

// noArguments is the error of a command that takes no words after its name.
func noArguments() response {
	return response{Error: &cliError{"invalid_arguments", "This command takes no arguments."}}
}
