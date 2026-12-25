package cmd

import (
	"encoding/json"
	"io"
	"io/fs"
	"os"

	"github.com/Boy1ngChen/nutshell/internal/cfgfile"
	"github.com/Boy1ngChen/nutshell/internal/key"
)

// bundledSkills are the skills shipped inside the binary, handed in by Main;
// skill bundled installs them, and tests swap them.
var bundledSkills fs.FS

// Main runs one nutshell command with the bundled skills and returns its
// exit code.
func Main(args []string, skills fs.FS) int {
	// ssh runs nutshell as its askpass program for nutshell key.
	if os.Getenv("NUTSHELL_ASKPASS") == "1" {
		return key.Askpass(args, os.Stdout)
	}
	bundledSkills = skills
	return run(args, os.Stdout)
}

func run(args []string, stdout io.Writer) int {
	cfgfile.Reset()
	result, rest, refused := fromManifest(args)
	if !refused {
		if tool, words, shape, write := builtinWrite(rest); write {
			result = logged(tool, words, shape, func() response { return command(rest) })
		} else {
			result = command(rest)
		}
		if len(rest) > 1 && rest[1] == "apply" {
			result = withoutDone(result)
		}
	}
	if result.raw != nil {
		if _, err := stdout.Write(result.raw); err != nil {
			return 1
		}
		return result.toolExit
	}
	encoder := json.NewEncoder(stdout)
	encoder.SetEscapeHTML(false)
	if encoder.Encode(result) != nil {
		return 1
	}
	return result.exit()
}

// stdin is where apply reads its section; tests replace it.
var stdin io.Reader = os.Stdin

func command(args []string) response {
	if len(args) == 0 {
		return response{Help: help}
	}
	if help, ok := helpFor(args); ok {
		return response{Help: help}
	}
	switch args[0] {
	case "tools":
		return toolsTool(args)
	case "register":
		return registerSource(args)
	case "unregister":
		return unregisterTool(args)
	case "scout":
		return scoutTool(args)
	case "export":
		return exportTool(args)
	case "plan":
		return planTool(args)
	case "done":
		return doneTool(args[1:])
	case "check", "exam":
		return checkTool(args)
	case "rules-agree", "no-ai-material", "skills-in-place", "agent-work-in-place":
		return builtinCheck(args)
	case "tool":
		return toolNew(args[1:])
	case "init":
		return initTool(args[1:])
	case "need":
		return needTool(args[1:])
	case "rules":
		return rulesTool(args[1:])
	case "link":
		return linkTool(args[1:])
	case "skill":
		return skillTool(args[1:])
	case "workdir":
		return workdirTool(args[1:])
	case "setting":
		return settingTool(args[1:])
	case "review":
		return reviewTool(args[1:])
	case "project":
		return projectTool(args[1:])
	case "plugin":
		return pluginTool(args[1:])
	case "orca":
		return orcaTool(args[1:])
	case "rebuild":
		return rebuildTool(args[1:])
	case "repo":
		return repoTool(args[1:])
	case "secret":
		return secretTool(args[1:])
	case "key":
		return keyTool(args[1:])
	case "pack":
		return packTool(args[1:])
	case "unpack":
		return unpackTool(args[1:])
	case "log":
		return logTool(args)
	case "adopt":
		return adoptTool(args)
	case "version":
		return versionTool(args)
	case "help", "--help":
		return helpTool(args)
	default:
		return runTool(args)
	}
}
