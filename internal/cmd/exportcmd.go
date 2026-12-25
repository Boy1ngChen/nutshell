package cmd

import (
	"encoding/json"

	"github.com/Boy1ngChen/nutshell/internal/card"
	"github.com/Boy1ngChen/nutshell/internal/manifest"
)

const exportHelp = `Run nutshell export [--scan <dir>]... to print this machine's manifest, {"nutshell": 1, "sections": [...]}, to save
as nutshell.json. Each section is {"tool", "section"} with what that built-in tool's export prints; the tools in
registered tools sources are not exported (write a rebuild note for each instead). need comes first, register
second, then the others ordered by needs, ties by name. The skill section always asks for the bundled skills
("bundled": true). The need section lists the known programs installed here; to leave one out on the new machine,
remove it from need and remove the entries of a section that need it (such as Codex plugins). --scan names the
folders that hold the user's repositories, passed on to repo export (ask the user which); without it the repo
section says not_scanned. Like plan, export changes nothing: nutshell writes nothing outside its state folder; the
agents' own CLIs, called to list plugins, may refresh their own caches, and repo export asks each repository's
remotes for their heads.`

// export prints the manifest of this machine: every built-in section,
// including the skill section asking for the bundled skills, ordered by
// needs, with the repositories under the scan folders. The user's own
// tools stay out; their rebuild notes carry them.
func export(scans []string) response {
	var sections []manifest.Section
	for _, c := range card.Builtins() {
		if c.Level != 2 {
			continue
		}
		args := []string{c.Name, "export"}
		if c.Name == "repo" {
			for _, dir := range scans {
				args = append(args, "--scan", dir)
			}
		}
		r := command(args)
		if r.Error != nil {
			return response{Error: &cliError{"export_failed", c.Name + ": " + r.Error.Message}}
		}
		data, _ := json.Marshal(r)
		sections = append(sections, manifest.Section{Tool: c.Name, Section: data})
	}
	return response{Nutshell: 1, Sections: manifest.Order(sections)}
}

// exportTool reads the --scan folders and prints this machine's manifest.
func exportTool(args []string) response {
	scans, ok := scanFlags(args[1:])
	if !ok {
		return response{Error: &cliError{"invalid_arguments", "Usage: nutshell export [--scan <dir>]..."}}
	}
	return export(scans)
}
