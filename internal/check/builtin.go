package check

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Boy1ngChen/nutshell/internal/adopt"
	"github.com/Boy1ngChen/nutshell/internal/ensure"
	"github.com/Boy1ngChen/nutshell/internal/project"
	"github.com/Boy1ngChen/nutshell/internal/register"
	"github.com/Boy1ngChen/nutshell/internal/rules"
	"github.com/Boy1ngChen/nutshell/internal/skill"
	"github.com/Boy1ngChen/nutshell/internal/workdir"
)

// RulesAgree passes when the rule file of every listed agent is a link that
// leads to the same file. With no agents listed it does not apply.
func RulesAgree(agents []string) Result {
	r := Result{OK: true, Applicable: len(agents) > 0, Findings: []Finding{}}
	home, err := ensure.Home()
	if !r.Applicable {
		return r
	}
	if err != nil {
		return Result{false, true, []Finding{{err.Error(), "HOME", "set HOME to your home folder"}}}
	}
	fix := "run nutshell rules apply --manifest <file> (add --replace to move a file of your own to a backup)"
	first, firstAgent := "", ""
	for _, agent := range agents {
		rel, known := rules.Path(agent)
		where := "~/" + rel
		if !known {
			r.Findings = append(r.Findings, Finding{agent + " is not an agent nutshell knows (claude, codex, agy)", agent,
				"remove it from the rules section"})
			continue
		}
		info, err := os.Lstat(home + "/" + rel)
		if err != nil || info.Mode()&os.ModeSymlink == 0 {
			r.Findings = append(r.Findings, Finding{where + " is not a link", where, fix})
			continue
		}
		target, err := filepath.EvalSymlinks(home + "/" + rel)
		switch {
		case err != nil:
			r.Findings = append(r.Findings, Finding{where + " is a link to nothing", where, fix})
		case first == "":
			first, firstAgent = target, agent
		case target != first:
			r.Findings = append(r.Findings, Finding{where + " leads to " + target + ", while " + firstAgent + "'s leads to " + first, where, fix})
		}
	}
	r.OK = len(r.Findings) == 0
	return r
}

// NoAIMaterial passes when the repository at repo tracks none of the AI
// material in project.Patterns. Outside a repository it does not apply. Its
// fix ends with project adopt, which keeps the material out only when
// project.keep_ai_files_out is on, so while it is not the fix turns it on
// first.
func NoAIMaterial(repo string) Result {
	r := Result{OK: true, Applicable: false, Findings: []Finding{}}
	top, err := register.GitCommand("-C", repo, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return r
	}
	r.Applicable = true
	root := strings.TrimSpace(string(top))
	out, err := register.GitCommand("-C", root, "ls-files", "-z").Output()
	if err != nil {
		r.OK = false
		r.Findings = append(r.Findings, Finding{"git ls-files failed: " + err.Error(), root, "check the repository with git status"})
		return r
	}
	var found []string
	for _, path := range strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00") {
		if material := aiMaterial(path); material != "" && !slices.Contains(found, material) {
			found = append(found, material)
		}
	}
	adopt := "nutshell project adopt " + root
	if on, _ := project.KeepAIFilesOut(); !on {
		adopt = "nutshell setting set project.keep_ai_files_out true and " + adopt
	}
	for _, path := range found {
		r.Findings = append(r.Findings, Finding{path + " is tracked by git", root + "/" + path,
			"run git -C " + root + " rm -r --cached -- " + path + ", then " + adopt + " to keep it out"})
	}
	r.OK = len(r.Findings) == 0
	return r
}

// keptOut is no-ai-material as check and exam run it: it applies only when
// the user turned on project.keep_ai_files_out.
func keptOut(repo string) Result {
	on, err := project.KeepAIFilesOut()
	switch {
	case err != nil:
		state, _ := register.StateFile("settings.json")
		return Result{false, true, []Finding{{err.Error(), state,
			"repair or remove " + state + ", then run nutshell setting set project.keep_ai_files_out <true|false>"}}}
	case !on:
		return Result{OK: true, Applicable: false, Findings: []Finding{}}
	}
	return NoAIMaterial(repo)
}

// aiMaterial returns the part of a tracked path that is AI material: the
// file itself for a rule file, the folder for anything inside .claude/.
func aiMaterial(path string) string {
	parts := strings.Split(path, "/")
	for i, part := range parts {
		switch {
		case i < len(parts)-1 && slices.Contains(project.Patterns, part+"/"):
			return strings.Join(parts[:i+1], "/") + "/"
		case i == len(parts)-1 && slices.Contains(project.Patterns, part):
			return path
		}
	}
	return ""
}

// BundledSkills holds the skills shipped in the binary (skills/<name>/), set
// by the main command.
var BundledSkills fs.FS

// SkillsInPlace passes when every managed skill link is in place and leads
// to a skill folder, and the bundled skills are linked into every agent's
// skill folder as nutshell skill bundled leaves them. A place where the
// user's own skill has a bundled skill's name is the user's choice, as for
// skill bundled itself.
func SkillsInPlace() Result {
	r := Result{OK: true, Applicable: true, Findings: []Finding{}}
	home, err := ensure.Home()
	if err != nil {
		return Result{false, true, []Finding{{err.Error(), "HOME", "set HOME to your home folder"}}}
	}
	listed, err := skill.List()
	if err != nil {
		return Result{false, true, []Finding{{err.Error(), "nutshell's state", "repair or remove the state file it names"}}}
	}
	sources, err := register.Load()
	if err != nil {
		return Result{false, true, []Finding{{err.Error(), "nutshell's state", "repair or remove the state file it names"}}}
	}
	for _, l := range listed {
		link := "the link to the skill " + l.Skill + " from " + l.Source
		path, ok := skill.PathIn(l, sources)
		if !ok {
			path = "<its folder in " + l.Source + ">"
		}
		add := "nutshell skill add --source " + l.Source + " --path " + path
		switch _, err := os.Stat(home + "/" + strings.TrimPrefix(l.Dest, "~/") + "/SKILL.md"); {
		case l.State == "missing":
			r.Findings = append(r.Findings, Finding{link + " is missing", l.Dest,
				"run " + add + " to link it again, or nutshell skill remove " + l.Skill + " to take the skill away everywhere"})
		case l.State != "linked":
			r.Findings = append(r.Findings, Finding{"something else is in place of " + link, l.Dest,
				"run " + add + " --replace to link it again (what is there moves to a backup), or move what is there away and run " + add})
		case err != nil:
			r.Findings = append(r.Findings, Finding{link + " leads to no SKILL.md", l.Dest,
				"delete " + l.Dest + ", then run nutshell skill remove " + l.Skill + " to forget it"})
		}
	}
	b, err := skill.Bundled(BundledSkills, true)
	if err != nil {
		return Result{false, true, append(r.Findings, Finding{err.Error(), "nutshell's state", "repair or remove the state file it names"})}
	}
	for _, c := range b.Changes {
		what := c.Dest + " is not linked to the bundled skill " + c.Skill
		if c.Action == "write" {
			what = "nutshell's copy of the bundled skill " + c.Skill + " is missing or out of date"
		}
		r.Findings = append(r.Findings, Finding{what, c.Dest, "run nutshell skill bundled"})
	}
	for _, f := range b.Failures {
		r.Findings = append(r.Findings, Finding{f.Message, "the bundled skill " + f.Skill,
			"clear what the message names: move the thing in that place away, or keep a registered source from holding that place"})
	}
	r.OK = len(r.Findings) == 0
	return r
}

// AgentWorkInPlace passes when an agent-work folder is recorded and it holds
// every fixed folder.
func AgentWorkInPlace() Result {
	w, err := adopt.RecordedWorkdir()
	switch {
	case err != nil:
		return Result{false, true, []Finding{{err.Error(), "nutshell's state", "repair or remove the state file it names"}}}
	case w == nil:
		return Result{false, true, []Finding{{"no agent-work folder is recorded", "nutshell's state", "run nutshell workdir init <path>"}}}
	}
	r := Result{OK: true, Applicable: true, Findings: []Finding{}}
	for _, f := range workdir.Folders {
		if info, err := os.Stat(w.Path + "/" + f); err != nil || !info.IsDir() {
			r.Findings = append(r.Findings, Finding{w.Path + "/" + f + " is not a folder", w.Path + "/" + f, "run nutshell workdir init " + w.Path})
		}
	}
	r.OK = len(r.Findings) == 0
	return r
}
