package cmd

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Boy1ngChen/nutshell/internal/ensure"
	"github.com/Boy1ngChen/nutshell/internal/register"
	"github.com/Boy1ngChen/nutshell/internal/starter"
)

const initHelp = `Run nutshell init <dir> on a machine with no move package to start a setup folder: it writes into <dir>, which
must be empty or absent, rules/global.md (generic starter rules every agent reads, including where to record what the
user wants), README.md, an empty skills/ and
nutshell.json, the starter manifest, and registers <dir> as the content source setup. The manifest asks for git
(need), setup (register), setup's rules/global.md for claude, codex and agy (rules), review.order as null,
pending until you set it (review then names each CLI's missing model and effort) (setting), the bundled skills (skill) and agent-work next to <dir> (workdir).
Trim it with what nutshell scout shows, such as an agent you will never install, then walk it from nutshell plan
--manifest <dir>/nutshell.json. It prints {"status": "changed", "changes": [...], "path": "<dir>/nutshell.json"}. A
<dir> that is not an empty folder or lies inside a registered source, or any <dir> while a source named setup is
registered already, is refused with error conflict and nothing is written.`

// initTool writes the starter files into an empty or absent folder and
// registers it as the content source setup. Nothing is written when the
// folder is not empty, lies inside a registered source, or setup is
// registered already.
func initTool(args []string) response {
	if len(args) != 1 || args[0] == "" || strings.HasPrefix(args[0], "-") {
		return response{Error: &cliError{"invalid_arguments", "Usage: nutshell init <dir>"}}
	}
	dir, err := filepath.Abs(args[0])
	if err != nil {
		return response{Error: &cliError{"invalid_arguments", err.Error()}}
	}
	sources, err := register.Load()
	if err != nil {
		return response{Error: &cliError{"state_error", err.Error()}}
	}
	if at := slices.IndexFunc(sources, func(s register.Source) bool { return s.Name == "setup" }); at >= 0 {
		return response{Error: &cliError{"conflict", "the source setup is registered already, at " + sources[at].Path + "; init writes nothing"}}
	}
	if in, ok := ensure.InSource(dir+"/nutshell.json", sources); ok {
		return response{Error: &cliError{"conflict", dir + " lies inside the source " + in + "; init writes nothing"}}
	}
	entries, err := os.ReadDir(dir)
	switch {
	case err == nil && len(entries) > 0:
		return response{Error: &cliError{"conflict", dir + " is not empty; init writes only into an empty or absent folder"}}
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return response{Error: &cliError{"conflict", dir + " is not a folder init can write into: " + err.Error()}}
	}
	var created []string
	for missing := dir; ; missing = filepath.Dir(missing) {
		if _, err := os.Stat(missing); err == nil {
			break
		}
		created = slices.Insert(created, 0, missing)
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return response{Error: &cliError{"write_failed", err.Error()}}
	}
	written, err := starter.Write(dir)
	created = append(created, written...)
	changes := []any{}
	for _, path := range created {
		changes = append(changes, map[string]string{"path": path, "action": "create"})
	}
	if err != nil {
		return response{Status: "failed", Changes: changes, Failures: []map[string]string{{"message": err.Error()}}}
	}
	result := status(register.Add(register.Source{Name: "setup", Kind: "content", Path: dir}))
	if result.Error != nil {
		result.Changes = changes
		return result
	}
	changes = append(changes, register.Change{Source: "setup", Action: "register", Path: registered("setup")})
	return response{Status: "changed", Changes: changes, Path: dir + "/nutshell.json"}
}
