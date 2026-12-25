// nutshell gives agents small tools to set up, check and move an agent
// workspace. The commands live in internal/cmd; this file only hands them the
// command line and the skills compiled into the binary.
package main

import (
	"embed"
	"os"

	"github.com/Boy1ngChen/nutshell/internal/cmd"
)

// skills are the skills shipped inside the binary.
//
//go:embed skills
var skills embed.FS

func main() {
	os.Exit(cmd.Main(os.Args[1:], skills))
}
