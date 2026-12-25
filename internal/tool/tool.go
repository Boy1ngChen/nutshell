package tool

import (
	"errors"
	"os"
	"regexp"
	"strings"
)

// ErrExists is New finding something at the tool's path already.
var ErrExists = errors.New("already exists")

var name = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// ValidName reports whether a tool may be called name: lowercase letters,
// digits and hyphens, starting with a letter.
func ValidName(n string) bool {
	return name.MatchString(n)
}

// templates are the scripts New writes, by kind, with NAME for the name.
var templates = map[string]string{
	"tool": `#!/bin/sh
# nutshell-NAME, a level-1 nutshell tool. Edit the summary and the commands
# on its card, and what each command prints: one JSON object, never a prompt.
case "$1" in
describe)
  printf '%s\n' '{"name":"NAME","level":1,"summary":"Say in one line what NAME does","kind":"tool","commands":[{"args":["show"],"effect":"read","idempotent":true}],"needs":[],"requires":[]}'
  ;;
show)
  printf '%s\n' '{"name":"NAME"}'
  ;;
*)
  printf '%s\n' '{"error":{"code":"invalid_arguments","message":"Usage: nutshell-NAME show"}}'
  exit 1
  ;;
esac
`,
	"check": `#!/bin/sh
# nutshell-NAME, a nutshell check: nutshell check runs it once per repository
# with --repo <path>. Edit the summary on its card and add the test below.
# Exit 0 also when there are findings; a non-zero exit means the check broke.
case "$1" in
describe)
  printf '%s\n' '{"name":"NAME","level":1,"summary":"Say in one line what NAME checks","kind":"check","commands":[{"args":["--repo"],"effect":"read","idempotent":true}],"needs":[],"requires":["git"]}'
  ;;
--repo)
  if ! git -C "$2" rev-parse --show-toplevel >/dev/null 2>&1; then
    printf '%s\n' '{"ok":true,"applicable":false,"findings":[]}'
    exit 0
  fi
  # Look at the repository here. For each problem add a finding
  # {"what": "...", "where": "...", "fix": "..."} and print "ok": false.
  printf '%s\n' '{"ok":true,"applicable":true,"findings":[]}'
  ;;
*)
  printf '%s\n' '{"error":{"code":"invalid_arguments","message":"Usage: nutshell-NAME --repo <path>"}}'
  exit 1
  ;;
esac
`,
}

// Kind reports whether New has a template for kind.
func Kind(kind string) bool {
	_, ok := templates[kind]
	return ok
}

// New writes dir/nutshell-<n> from the template of kind, executable, and
// returns its path. It writes nothing when anything is at that path, a
// dangling link included.
func New(dir, n, kind string) (string, error) {
	path := dir + "/nutshell-" + n
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0755)
	if errors.Is(err, os.ErrExist) {
		return path, ErrExists
	}
	if err != nil {
		return path, err
	}
	_, err = f.WriteString(strings.ReplaceAll(templates[kind], "NAME", n))
	if err == nil {
		err = f.Chmod(0755) // the umask may have taken the execute bits
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return path, err
}
