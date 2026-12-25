package need

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

// method installs one program with one package manager, or on any machine
// when manager is empty. A script runs with sh -c in a fresh temporary folder;
// $SUDO is empty for root and "sudo -n" for anyone else, so a script that uses
// it needs passwordless sudo or root. A script with creates runs only when
// none of those files exists (APTDIR stands for AptDir); when all exist, reuse
// runs instead.
type method struct {
	manager string
	script  string
	creates []string
	reuse   string
}

// fetch downloads url to file with the curl on PATH, only over HTTPS
// (redirects included); -q comes first so no curlrc can add another URL.
func fetch(url, file string) string {
	return "curl -q -fsSL --proto '=https' --proto-redir '=https' -o " + file + " " + url
}

// download fetches an installer from url and runs it with shell.
func download(url, shell string) string {
	return fetch(url, "install.sh") + " && " + shell + " install.sh"
}

// create writes stdin to a new file as root, readable by all (APT reads
// keyrings as its own user); noclobber makes the shell refuse a file that
// exists by then, so nothing in place is overwritten.
func create(file string) string {
	return `$SUDO sh -c 'umask 022 && set -C && cat > "$1"' sh ` + file
}

func apt(pkg string) string {
	return "$SUDO apt-get update && $SUDO env DEBIAN_FRONTEND=noninteractive apt-get install -y " + pkg
}

// methods are tried in order; the first for the detected package manager, or
// for any machine, is used. apt replaces apt in the vendors' commands with
// apt-get, which keeps a stable interface for scripts.
var methods = map[string][]method{
	// https://git-scm.com/download/linux and https://git-scm.com/download/mac
	"git": {{manager: "apt-get", script: apt("git")}, {manager: "brew", script: "brew install git"}, {manager: "dnf", script: "$SUDO dnf install -y git"}},
	// to verify against https://github.com/git-lfs/git-lfs#installing: these are
	// Debian's and Fedora's own git-lfs packages and Homebrew's formula.
	"git-lfs": {{manager: "apt-get", script: apt("git-lfs")}, {manager: "brew", script: "brew install git-lfs"}, {manager: "dnf", script: "$SUDO dnf install -y git-lfs"}},
	"curl":    {{manager: "apt-get", script: apt("curl")}, {manager: "brew", script: "brew install curl"}, {manager: "dnf", script: "$SUDO dnf install -y curl"}},
	// https://github.com/cli/cli/blob/trunk/docs/install_linux.md (Debian), with
	// curl in place of wget, and both files created only if still absent.
	// https://github.com/cli/cli/blob/trunk/docs/install_macos.md
	"gh": {{manager: "apt-get", creates: []string{ghKeyring, ghList}, reuse: apt("gh"),
		script: fetch("https://cli.github.com/packages/githubcli-archive-keyring.gpg", "githubcli-archive-keyring.gpg") +
			" && $SUDO mkdir -p -m 755 APTDIR/keyrings && " + create(ghKeyring) + " < githubcli-archive-keyring.gpg" +
			" && $SUDO mkdir -p -m 755 APTDIR/sources.list.d" +
			` && echo "deb [arch=$(dpkg --print-architecture) signed-by=` + ghKeyring +
			`] https://cli.github.com/packages stable main" | ` + create(ghList) + " && " + apt("gh")},
		{manager: "brew", script: "brew install gh"}},
	// to verify: https://go.dev/doc/install installs a tarball into /usr/local/go;
	// these are the distributions' own packages (Debian golang-go, Fedora golang).
	"go": {{manager: "apt-get", script: apt("golang-go")}, {manager: "brew", script: "brew install go"}, {manager: "dnf", script: "$SUDO dnf install -y golang"}},
	// https://code.claude.com/docs/en/setup (native install, macOS and Linux)
	"claude": {{script: download("https://claude.ai/install.sh", "bash")}},
	// https://github.com/openai/codex/blob/main/README.md (Mac or Linux)
	"codex": {{script: download("https://chatgpt.com/codex/install.sh", "sh")}},
	// https://antigravity.google/docs/getting-started (CLI, macOS and Linux)
	"agy": {{script: download("https://antigravity.google/cli/install.sh", "bash")}},
}

const (
	ghKeyring = "APTDIR/keyrings/githubcli-archive-keyring.gpg"
	ghList    = "APTDIR/sources.list.d/github-cli.list"
)

var validName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]*$`)

var (
	// Timeout bounds one install script.
	Timeout = 15 * time.Minute
	// Root reports whether need runs as root, where scripts need no sudo.
	Root = func() bool { return os.Geteuid() == 0 }
	// AptDir is APT's configuration folder.
	AptDir = "/etc/apt"
)

// Section is need's part of the manifest: only the programs asked for by
// name. The programs other sections require are added by the manifest layer
// before the section reaches apply.
type Section struct {
	Programs []string `json:"programs"`
}

// Export lists the programs in the install table that are on PATH here.
func Export() Section {
	s := Section{Programs: []string{}}
	for program := range methods {
		if _, err := exec.LookPath(program); err == nil {
			s.Programs = append(s.Programs, program)
		}
	}
	slices.Sort(s.Programs)
	return s
}

// Outcome is the report of ensure and apply. Status is derived from the lists.
type Outcome struct {
	Status    string     `json:"status"`
	Changes   []Change   `json:"changes"`
	Pending   []Pending  `json:"pending"`
	Conflicts []Conflict `json:"conflicts"`
	Failures  []Failure  `json:"failures"`
	BlockedBy []string   `json:"blocked_by"`
}

type Change struct {
	Program string `json:"program"`
	Action  string `json:"action"`
	Command string `json:"command"`
}

// Pending is an install only someone else can do. need finds the program on
// PATH itself on the next run, so it is never marked with nutshell done.
type Pending struct {
	ID      string `json:"id"`
	Need    string `json:"need"`
	Command string `json:"command,omitempty"`
	Check   string `json:"check"`
}

// Conflict is a file in the way of an install, left as it is.
type Conflict struct {
	Program string `json:"program"`
	Path    string `json:"path"`
	Reason  string `json:"reason"`
}

type Failure struct {
	Program string `json:"program"`
	Message string `json:"message"`
}

// Ensure installs each program that is not on PATH. With dryRun it reports
// what it would install and runs nothing.
func Ensure(programs []string, dryRun bool) (Outcome, error) {
	for i, p := range programs {
		if !validName.MatchString(p) {
			return Outcome{}, fmt.Errorf("program %d is not a program name (letters, digits, '.', '_', '+', '-')", i+1)
		}
	}
	o := Outcome{Changes: []Change{}, Pending: []Pending{}, Conflicts: []Conflict{}, Failures: []Failure{}, BlockedBy: []string{}}
	privileged := sync.OnceValues(privilege)
	seen := map[string]bool{}
	// curl first: the vendors' installers are fetched with it.
	if slices.Contains(programs, "curl") {
		programs = append([]string{"curl"}, programs...)
	}
	for _, p := range programs {
		if _, err := exec.LookPath(p); err == nil || seen[p] {
			continue
		}
		seen[p] = true
		if dir := offPath(p); dir != "" {
			o.Pending = append(o.Pending, offPathPending(p, dir))
			continue
		}
		m, ok := pick(p)
		if ok && len(m.creates) > 0 {
			if m.script, ok = o.uncreated(p, m); !ok {
				continue
			}
		}
		if !ok {
			o.Pending = append(o.Pending, Pending{"need:install:" + p, "nutshell knows no way to install " + p +
				" on this machine; install it yourself", "", "need finds it on PATH"})
			continue
		}
		sudo, missing := "", ""
		if strings.Contains(m.script, "$SUDO") {
			sudo, missing = privileged()
		}
		shown := strings.ReplaceAll(m.script, "$SUDO ", "")
		if sudo != "" || missing == "password" {
			shown = strings.ReplaceAll(m.script, "$SUDO", "sudo")
		}
		var why []string
		switch missing {
		case "password":
			why = append(why, "sudo with a password")
		case "sudo":
			why = append(why, "root, and sudo is not installed")
		}
		if strings.Contains(m.script, "curl ") && !onPath("curl") && !(dryRun && slices.ContainsFunc(o.Changes, func(c Change) bool { return c.Program == "curl" })) {
			why = append(why, "curl, which is not installed")
		}
		if len(why) > 0 {
			need := "installing " + p + " needs " + strings.Join(why, "; it also needs ")
			if missing == "sudo" {
				need += "; run the command as root"
			}
			o.Pending = append(o.Pending, Pending{"need:install:" + p, need, `cd "$(mktemp -d)" && ` + shown, "need finds it on PATH"})
			continue
		}
		if !dryRun {
			if message := install(m.script, sudo); message != "" {
				o.Failures = append(o.Failures, Failure{p, message})
				continue
			}
			if _, err := exec.LookPath(p); err != nil {
				if dir := offPath(p); dir != "" {
					o.Changes = append(o.Changes, Change{p, "install", shown})
					o.Pending = append(o.Pending, offPathPending(p, dir))
				} else {
					o.Failures = append(o.Failures, Failure{p, "the install finished, but " + p + " is not on PATH"})
				}
				continue
			}
		}
		o.Changes = append(o.Changes, Change{p, "install", shown})
	}
	o.Status = o.status()
	return o, nil
}

// uncreated returns m's script when none of the files it creates exists and
// its reuse when all exist; otherwise it records a conflict.
func (o *Outcome) uncreated(program string, m method) (string, bool) {
	var present, absent []string
	for _, file := range m.creates {
		file = strings.ReplaceAll(file, "APTDIR", AptDir)
		_, err := os.Lstat(file)
		switch {
		case err == nil:
			present = append(present, file)
		case errors.Is(err, fs.ErrNotExist):
			absent = append(absent, file)
		default:
			o.Conflicts = append(o.Conflicts, Conflict{program, file, "it cannot be inspected: " + err.Error()})
			return "", false
		}
	}
	switch {
	case len(absent) == 0:
		return m.reuse, true
	case len(present) == 0:
		return strings.ReplaceAll(m.script, "APTDIR", AptDir), true
	}
	o.Conflicts = append(o.Conflicts, Conflict{program, present[0], "it is in place without " + strings.Join(absent, " and ") +
		"; nutshell leaves it alone: remove it, or add the rest yourself"})
	return "", false
}

// offPath returns ~/.local/bin, where the vendors' installers put claude,
// codex and agy, when program is one of those, is an executable there and
// is not on PATH; otherwise "". A program a package manager installs is
// left to it.
func offPath(program string) string {
	home := os.Getenv("HOME")
	if ms := methods[program]; home == "" || len(ms) == 0 || ms[0].manager != "" {
		return ""
	}
	dir := home + "/.local/bin"
	if info, err := os.Stat(dir + "/" + program); err != nil || info.IsDir() || info.Mode()&0111 == 0 {
		return ""
	}
	return dir
}

func offPathPending(program, dir string) Pending {
	return Pending{"need:path:" + program, program + " is installed in " + dir + ", which is not on PATH; add that folder to PATH " +
		"(the installer may have added it to a shell profile, which a new terminal reads), then run this again",
		`export PATH="` + dir + `:$PATH"`, "need finds it on PATH"}
}

func onPath(program string) bool {
	_, err := exec.LookPath(program)
	return err == nil
}

// Manager is the package manager on PATH, the first of apt-get, brew and dnf.
func Manager() string {
	for _, m := range []string{"apt-get", "brew", "dnf"} {
		if _, err := exec.LookPath(m); err == nil {
			return m
		}
	}
	return ""
}

func pick(program string) (method, bool) {
	manager := Manager()
	for _, m := range methods[program] {
		if m.manager == "" || m.manager == manager {
			return m, true
		}
	}
	return method{}, false
}

// privilege returns what $SUDO is, nothing for root and "sudo -n" when sudo
// works without a password, or what is missing: "password" or "sudo".
func privilege() (string, string) {
	if Root() {
		return "", ""
	}
	if _, err := exec.LookPath("sudo"); err != nil {
		return "", "sudo"
	}
	if run("sudo -n true", "", 10*time.Second) != "" {
		return "", "password"
	}
	return "sudo -n", ""
}

func install(script, sudo string) string {
	dir, err := os.MkdirTemp("", "nutshell-need-")
	if err != nil {
		return err.Error()
	}
	defer os.RemoveAll(dir)
	return run(script, dir, Timeout, "SUDO="+sudo)
}

// run runs script with sh -c, without stdin and with its output dropped (it
// may hold a proxy password or a signed URL), and returns "" on success or
// how it ended.
func run(script, dir string, timeout time.Duration, env ...string) string {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", script)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = sync.OnceValue(func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) })
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "the install command ran past " + timeout.String() + " and was stopped"
		}
		return "the install command failed (" + err.Error() + "); run it yourself to see its output"
	}
	return ""
}

func (o Outcome) status() string {
	switch {
	case len(o.Failures) > 0:
		return "failed"
	case len(o.Conflicts) > 0:
		return "conflict"
	case len(o.Pending) > 0:
		return "pending"
	case len(o.Changes) > 0:
		return "changed"
	}
	return "unchanged"
}
