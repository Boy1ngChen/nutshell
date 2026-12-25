package cmd

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Boy1ngChen/nutshell/internal/ensure"
	"github.com/Boy1ngChen/nutshell/internal/manifest"
	"github.com/Boy1ngChen/nutshell/internal/pack"
	"github.com/Boy1ngChen/nutshell/internal/register"
	"github.com/Boy1ngChen/nutshell/internal/workdir"
)

const unpackHelp = `Run nutshell unpack <package> --root <R> [--dry-run] on the new machine to put a move package's parts where the
manifest inside it expects them: R/nutshell.json, each source at R/<name> (where register apply finds a source
without a git URL), each bot at R/bots/<name> (where orca apply reads it), and the work folder where workdir apply
will put it (next to the source it names, registered here or else at R/<source>, or at the ~/... path it gives). bin/
is not unpacked: take nutshell out first with tar -xzf <package> nutshell-move/bin and run the build for this
machine. Each part is all or nothing: written when its place does not exist, unchanged when exactly its files are
there, otherwise a conflict naming the difference, never merged or replaced; a source the register here holds at
another path is a conflict too, and the register never changes. A write that fails removes the places it made. After
the walk has changed a part (workdir apply adds its folders, the agent writes a note), unpacking again reports that
part as a conflict, which is expected. A package with anything but files, folders and links, a name that is absolute,
climbs, or lies outside nutshell-move/ or in no part, a source its manifest does not list, or a link out of its part
is refused with error code refused and nothing written. A real run records R as the root, as register apply --root
does. It prints {"status", "changes": [{"part", "name", "path"}], "conflicts": [{"part", "name", "path", "reason"}],
"manifest": "R/nutshell.json"}; --dry-run reports the same and writes nothing.`

const unpackUsage = "Usage: nutshell unpack <package> --root <R> [--dry-run]"

// unpackArgs reads unpack: the package, then --root and --dry-run.
func unpackArgs(args []string) (pkg, root string, dryRun, ok bool) {
	flags := flag.NewFlagSet("unpack", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	given, dry := flags.String("root", "", ""), flags.Bool("dry-run", false, "")
	if len(args) == 0 || strings.HasPrefix(args[0], "-") || flags.Parse(args[1:]) != nil || flags.NArg() != 0 || *given == "" {
		return "", "", false, false
	}
	return args[0], *given, *dry, true
}

func unpackDryRun(args []string) bool {
	_, _, dryRun, ok := unpackArgs(args)
	return ok && dryRun
}

// unpackTool puts each part of a move package where the manifest inside it
// expects it: R/nutshell.json, R/<source>, R/bots/<bot>, and the work folder
// where workdir apply will look for it on this machine.
func unpackTool(args []string) response {
	pkg, given, dryRun, ok := unpackArgs(args)
	if !ok {
		return response{Error: &cliError{"invalid_arguments", unpackUsage}}
	}
	root, _, err := register.Root(given, false)
	if err != nil {
		return response{Error: &cliError{"invalid_arguments", err.Error()}}
	}
	data, parts, err := pack.Read(pkg)
	var placed []pack.Placed
	if err == nil {
		placed, err = unpackPlaces(data, parts, root)
	}
	var o pack.Outcome
	if err == nil {
		o, err = pack.Unpack(pkg, placed, dryRun)
	}
	if err == nil && !dryRun {
		_, _, err = register.Root(root, true)
	}
	if errors.Is(err, pack.ErrRefused) {
		return response{Error: &cliError{"refused", err.Error()}}
	} else if err != nil {
		return response{Error: &cliError{"state_error", err.Error()}}
	}
	r := response{Status: "unchanged", Changes: o.Changes, Conflicts: o.Conflicts, Manifest: root + "/nutshell.json"}
	if len(o.Conflicts) > 0 {
		r.Status = "conflict"
	} else if len(o.Changes) > 0 {
		r.Status = "changed"
	}
	return r
}

// unpackPlaces finds each part's place from the manifest in the package. A
// manifest that is not one, a source it does not list without a git URL,
// or a work folder it does not name refuses the package; a source the
// register here holds at another place is a conflict.
func unpackPlaces(data []byte, parts []pack.Loaded, root string) ([]pack.Placed, error) {
	var m manifest.Manifest
	var reg register.Section
	var work workdir.Section
	err := json.Unmarshal(data, &m)
	for _, s := range m.Sections {
		switch {
		case err != nil:
		case s.Tool == "register":
			err = json.Unmarshal(s.Section, &reg)
		case s.Tool == "workdir":
			if err = json.Unmarshal(s.Section, &work); err == nil {
				err = work.Check()
			}
		}
	}
	if err != nil {
		return nil, fmt.Errorf("%w: its nutshell.json is not a manifest: %v", pack.ErrRefused, err)
	}
	home, err := ensure.Home()
	if err != nil {
		return nil, err
	}
	sources, err := register.Load()
	if err != nil {
		return nil, err
	}
	placed := []pack.Placed{{Loaded: parts[0], Dest: root + "/nutshell.json"}}
	for _, l := range parts[1:] {
		p := pack.Placed{Loaded: l}
		switch l.Part {
		case "source":
			if !slices.ContainsFunc(reg.Sources, func(e register.Entry) bool { return e.Name == l.Name && e.Git == "" }) {
				return nil, fmt.Errorf("%w: sources/%s is not a source without a git URL in its manifest", pack.ErrRefused, l.Name)
			}
			p.Dest = root + "/" + l.Name
			if i := slices.IndexFunc(sources, func(s register.Source) bool { return s.Name == l.Name }); i >= 0 && sources[i].Path != p.Dest {
				p.Conflict = "source " + l.Name + " is registered at " + sources[i].Path + " on this machine; unpack never changes the register"
			}
		case "bot":
			p.Dest = root + "/bots/" + l.Name
		case "agent-work":
			dir, ok := workdir.Place(work, home, sources)
			if !ok {
				dir = root + "/" + work.Name
			}
			if work == (workdir.Section{}) || filepath.Base(dir) != l.Name {
				return nil, fmt.Errorf("%w: agent-work/%s is not the work folder its manifest names", pack.ErrRefused, l.Name)
			}
			p.Dest = dir
		}
		placed = append(placed, p)
	}
	return placed, nil
}
