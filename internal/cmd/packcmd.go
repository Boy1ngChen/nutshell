package cmd

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Boy1ngChen/nutshell/internal/bot"
	"github.com/Boy1ngChen/nutshell/internal/ensure"
	"github.com/Boy1ngChen/nutshell/internal/manifest"
	"github.com/Boy1ngChen/nutshell/internal/orca"
	"github.com/Boy1ngChen/nutshell/internal/pack"
	"github.com/Boy1ngChen/nutshell/internal/register"
	"github.com/Boy1ngChen/nutshell/internal/repo"
	"github.com/Boy1ngChen/nutshell/internal/workdir"
)

const packHelp = `Run nutshell pack --manifest <file> --out <package> [--scan <dir>]... [--build <file>]... with the user's go-ahead to
write the move package, one gzip tar file whose entries all lie under nutshell-move/: nutshell.json (the manifest;
with --scan its repo section is a fresh repo export --scan of those folders, added when it has none; the file itself
is unchanged), bin/nutshell-<os>-<arch> (this nutshell, and each --build: a nutshell build for another platform the
agent made or downloaded, named by its Go build information; another program or a second build for one platform is
refused), sources/<name>/ (each register source without a git URL, from where the register here has it), bots/<name>/
(each bot's MEMORY.md, memory/, skills/ and tools/ its memory, skills and tools flags ask for, as orca apply copies
them; not SOUL.md) and agent-work/<name>/ (the work folder where the workdir section puts it). Credential files by
name and a git config (.git/config, or a submodule's) with credentials in a URL never travel: in a source they refuse
the pack, since a source travels whole; in a bot home or the work folder they are left out and listed under
"withheld", with links that leave their folder and entries that are not files, folders or links. It prints {"status":
"changed", "package", "parts": [{"part", "name", "files"}], "withheld": [{"path", "reason"}]} and with --scan "repo":
{"unpushed", "skipped", "sources_unpushed"}, the facts to settle with the user before the move. An existing package,
a package inside a carried folder, a source this machine has not registered, a bot home that is not a clean ~/...
path, and two parts landing on one place (a source named bots) are refused with error code refused and nothing
written. The package holds the user's notes and memory: never upload it anywhere public.`

const packUsage = "Usage: nutshell pack --manifest <file> --out <package> [--scan <dir>]... [--build <file>]..."

// repoFacts are what a fresh repo export asks the agent to settle before the
// move: the repositories with unpushed work, the skipped folders and the
// registered sources with unpushed work.
type repoFacts struct {
	Unpushed        []repo.Repo   `json:"unpushed"`
	Skipped         []repo.Skip   `json:"skipped"`
	SourcesUnpushed []repo.Source `json:"sources_unpushed"`
}

// packTool writes the move package: the manifest (its repo section fresh
// with --scan), the builds, and the folders the manifest only lists.
func packTool(args []string) response {
	flags := flag.NewFlagSet("pack", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	file, out := flags.String("manifest", "", ""), flags.String("out", "", "")
	var scans, builds []string
	flags.Func("scan", "", func(dir string) error { scans = append(scans, dir); return nil })
	flags.Func("build", "", func(b string) error { builds = append(builds, b); return nil })
	if flags.Parse(args) != nil || flags.NArg() != 0 || *file == "" || *out == "" {
		return response{Error: &cliError{"invalid_arguments", packUsage}}
	}
	m, err := manifest.Load(*file)
	if err != nil {
		return response{Error: &cliError{"invalid_arguments", err.Error()}}
	}
	data, err := os.ReadFile(*file)
	if err != nil {
		return response{Error: &cliError{"state_error", err.Error()}}
	}
	var facts *repoFacts
	var r pack.Result
	if len(scans) > 0 {
		s, err := repo.Export(scans)
		if errors.Is(err, repo.ErrInvalid) {
			return response{Error: &cliError{"invalid_arguments", err.Error()}}
		} else if err != nil {
			return response{Error: &cliError{"state_error", err.Error()}}
		}
		facts = &repoFacts{Unpushed: []repo.Repo{}, Skipped: s.Skipped, SourcesUnpushed: s.SourcesUnpushed}
		for _, r := range s.Repos {
			if len(r.Unpushed) > 0 {
				facts.Unpushed = append(facts.Unpushed, r)
			}
		}
		section, _ := json.Marshal(s)
		fresh := manifest.Section{Tool: "repo", Section: section}
		if i := slices.IndexFunc(m.Sections, func(s manifest.Section) bool { return s.Tool == "repo" }); i >= 0 {
			m.Sections[i] = fresh
		} else {
			m.Sections = append(m.Sections, fresh)
		}
		data, _ = json.Marshal(m)
	}
	folders, err := packFolders(m)
	if err == nil {
		r, err = pack.Pack(*out, data, folders, builds)
	}
	switch {
	case errors.Is(err, manifest.ErrInvalid):
		return response{Error: &cliError{"invalid_arguments", err.Error()}}
	case errors.Is(err, pack.ErrRefused):
		return response{Error: &cliError{"refused", err.Error()}}
	case err != nil:
		return response{Error: &cliError{"state_error", err.Error()}}
	}
	abs, _ := filepath.Abs(*out)
	return response{Status: "changed", Package: abs, Parts: r.Parts, Withheld: r.Withheld, RepoFacts: facts}
}

// packFolders lists the folders the manifest only lists, on this machine:
// each source without a git URL where the register has it, each bot's home,
// and the work folder where workdir apply puts it. A section that is not
// one is manifest.ErrInvalid; a folder this machine cannot name refuses the
// pack.
func packFolders(m manifest.Manifest) ([]pack.Folder, error) {
	home, err := ensure.Home()
	if err != nil {
		return nil, err
	}
	sources, err := register.Load()
	if err != nil {
		return nil, err
	}
	var folders []pack.Folder
	var reg register.Section
	var bots orca.Section
	var work workdir.Section
	for _, s := range m.Sections {
		switch s.Tool {
		case "register":
			err = json.Unmarshal(s.Section, &reg)
		case "orca":
			err = json.Unmarshal(s.Section, &bots)
			if err == nil {
				err = bots.Check()
			}
		case "workdir":
			err = json.Unmarshal(s.Section, &work)
			if err == nil {
				err = work.Check()
			}
		}
		if err != nil {
			return nil, fmt.Errorf("%w: the %s section: %v", manifest.ErrInvalid, s.Tool, err)
		}
	}
	for _, e := range reg.Sources {
		if e.Git != "" {
			continue
		}
		i := slices.IndexFunc(sources, func(s register.Source) bool { return s.Name == e.Name })
		if i < 0 {
			return nil, fmt.Errorf("%w: source %s has no git URL and is not registered on this machine, so pack cannot find it", pack.ErrRefused, e.Name)
		}
		folders = append(folders, pack.Folder{Part: "source", Name: e.Name, Dir: sources[i].Path, Place: e.Name})
	}
	for _, b := range bots.Bots {
		if dest, ok := ensure.Dest(b.Home); !ok || dest != b.Home {
			return nil, fmt.Errorf("%w: bot %s: home %s is not a clean path inside HOME written ~/...", pack.ErrRefused, b.Name, b.Home)
		}
		folders = append(folders, pack.Folder{Part: "bot", Name: b.Name, Dir: home + "/" + strings.TrimPrefix(b.Home, "~/"), Place: "bots/" + b.Name,
			Walk: func(dir string, do func(string, fs.DirEntry)) error { return bot.Carried(b, dir, do) }})
	}
	if work != (workdir.Section{}) {
		dir, ok := workdir.Place(work, home, sources)
		if !ok {
			return nil, fmt.Errorf("%w: the workdir section's folder is next to source %s, which is not registered on this machine", pack.ErrRefused, work.SiblingOf)
		}
		f := pack.Folder{Part: "agent-work", Name: filepath.Base(dir), Dir: dir}
		if work.SiblingOf != "" {
			f.Place = work.Name
		}
		folders = append(folders, f)
	}
	return folders, nil
}
