package scout

import (
	"context"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/user"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Boy1ngChen/nutshell/internal/manifest"
	"github.com/Boy1ngChen/nutshell/internal/need"
)

type Report struct {
	OS             string    `json:"os"`
	Arch           string    `json:"arch"`
	User           string    `json:"user"`
	Home           string    `json:"home"`
	Sudo           string    `json:"sudo"`
	Proxies        []Proxy   `json:"proxies"`
	GitHub         bool      `json:"github_reachable"`
	GitHubProblem  string    `json:"github_problem,omitempty"`
	FreeHomeBytes  *uint64   `json:"free_home_bytes"`
	PackageManager *string   `json:"package_manager"`
	Programs       []Program `json:"programs"`
	Orca           Orca      `json:"orca"`
	Gaps           []string  `json:"gaps,omitzero"`
}

// Proxy names a proxy variable that is set, with only its host and port.
type Proxy struct {
	Name string `json:"name"`
	Host string `json:"host,omitempty"`
	Port string `json:"port,omitempty"`
}

type Program struct {
	Name    string `json:"name"`
	Agent   string `json:"agent,omitempty"`
	Found   bool   `json:"found"`
	Path    string `json:"path,omitempty"`
	Version string `json:"version,omitempty"`
}

// Orca reports Orca IDE only from $ORCA_CLI_COMMAND. An `orca` on PATH
// answering --version cannot tell the two apart: measured on a Linux
// machine, Orca IDE answers only "1.4.316", which names nothing, while the
// GNOME screen reader answers "Orca version 48.1, AT-SPI2 version: 2.56.2".
// So an orca on PATH is never taken for the IDE.
type Orca struct {
	IDE    *Executable `json:"ide"`
	OnPath *OrcaOnPath `json:"on_path,omitempty"`
}

type Executable struct {
	Path    string `json:"path"`
	Version string `json:"version,omitempty"`
}

type OrcaOnPath struct {
	Path   string `json:"path"`
	Status string `json:"status"`
}

// programs are the known programs, with the agent each one is; gemini (the
// Gemini CLI) is not a supported agent, so it is not looked for.
var programs = []struct{ name, agent, version string }{
	{"git", "", "--version"}, {"gh", "", "--version"}, {"go", "", "version"},
	{"claude", "Claude Code", "--version"}, {"codex", "Codex", "--version"}, {"agy", "Antigravity", "--version"},
}

var validScheme = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*$`)

var (
	GitHubURL = "https://github.com"
	// Timeout bounds every program scout runs and the GitHub request.
	Timeout = 5 * time.Second
)

// Survey reports the machine. It changes nothing and never prompts: programs
// run without stdin and are cut off after Timeout.
func Survey() Report {
	r := Report{OS: runtime.GOOS, Arch: runtime.GOARCH, Home: os.Getenv("HOME"), Proxies: proxies(), Programs: []Program{}}
	if u, err := user.Current(); err == nil {
		r.User = u.Username
	}
	r.Sudo = "missing"
	if _, err := exec.LookPath("sudo"); err == nil {
		r.Sudo = "no passwordless sudo"
		if _, err := output("sudo", "-n", "true"); err == nil {
			r.Sudo = "passwordless"
		}
	}
	r.GitHubProblem = reachable(GitHubURL)
	r.GitHub = r.GitHubProblem == ""
	var fs syscall.Statfs_t
	if syscall.Statfs(r.Home, &fs) == nil {
		free := uint64(fs.Bavail) * uint64(fs.Bsize)
		r.FreeHomeBytes = &free
	}
	if manager := need.Manager(); manager != "" {
		r.PackageManager = &manager
	}
	for _, p := range programs {
		program := Program{Name: p.name, Agent: p.agent}
		if path, err := exec.LookPath(p.name); err == nil {
			program.Found, program.Path = true, path
			if version, err := output(path, p.version); err == nil {
				program.Version = version
			}
		}
		r.Programs = append(r.Programs, program)
	}
	r.Orca = orca()
	return r
}

func proxies() []Proxy {
	found := []Proxy{}
	for _, name := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy", "NO_PROXY", "no_proxy"} {
		value, set := os.LookupEnv(name)
		if !set || value == "" {
			continue
		}
		p := Proxy{Name: name}
		if !strings.EqualFold(name, "no_proxy") {
			p.Host, p.Port = hostPort(value)
		}
		found = append(found, p)
	}
	return found
}

// hostPort returns only the host and port of a proxy URL, and nothing when
// the URL is ambiguous: any '#' or '?', an '@' after the first '/', or a
// scheme that is not one may be part of a password or token. net/url splits the user and password off at
// the last '@' of the authority.
func hostPort(value string) (string, string) {
	scheme, rest, found := strings.Cut(value, "://")
	if !found {
		scheme, rest = "http", value
	}
	authority, path, _ := strings.Cut(rest, "/")
	if strings.ContainsAny(value, "#?") || strings.Contains(path, "@") || !validScheme.MatchString(scheme) {
		return "", ""
	}
	u, err := url.Parse(scheme + "://" + authority)
	if err != nil {
		return "", ""
	}
	return u.Hostname(), u.Port()
}

// reachable asks address for an answer and returns why none came, or ""
// when one did. The reason is a fixed phrase, never the error's text, which
// may carry a proxy URL.
func reachable(address string) string {
	client := &http.Client{Timeout: Timeout, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := client.Head(address)
	if err == nil {
		resp.Body.Close()
		return ""
	}
	return problem(err)
}

// problem names the cause of a failed request in a fixed phrase.
func problem(err error) string {
	var op *net.OpError
	var unknown x509.UnknownAuthorityError
	var roots x509.SystemRootsError
	var dns *net.DNSError
	var timeout net.Error
	switch {
	case errors.As(err, &unknown) || errors.As(err, &roots):
		return "the certificate is not trusted here; the CA certificates may be missing (the package ca-certificates)"
	case errors.As(err, &op) && op.Op == "proxyconnect":
		return "the proxy did not answer; check the proxy variables"
	case errors.As(err, &dns):
		return "the name does not resolve"
	case errors.As(err, &timeout) && timeout.Timeout():
		return "no answer within the timeout"
	}
	return "the connection failed"
}

func orca() Orca {
	var o Orca
	if command := os.Getenv("ORCA_CLI_COMMAND"); command != "" {
		if path, err := exec.LookPath(command); err == nil {
			o.IDE = &Executable{Path: path}
			if version, err := output(path, "--version"); err == nil {
				o.IDE.Version = version
			}
		}
	}
	if path, err := exec.LookPath("orca"); err == nil {
		status := "unverified"
		if version, err := output(path, "--version"); err == nil && strings.HasPrefix(version, "Orca version") {
			status = "not Orca IDE (GNOME screen reader)"
		}
		if o.IDE != nil && sameFile(path, o.IDE.Path) {
			status = "Orca IDE (the same file as $ORCA_CLI_COMMAND)"
		}
		o.OnPath = &OrcaOnPath{path, status}
	}
	return o
}

func sameFile(a, b string) bool {
	infoA, errA := os.Stat(a)
	infoB, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(infoA, infoB)
}

// output runs a program without stdin and returns the first line it printed
// on stdout (at most 200 bytes), or an error when it fails or runs past
// Timeout. Its stderr is dropped. GOTOOLCHAIN=local keeps `go version` from
// switching to, or downloading, the toolchain a nearby go.mod asks for, and
// proxy variables are left out so a probe cannot echo a proxy password.
func output(name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = sync.OnceValue(func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) })
	cmd.WaitDelay = 100 * time.Millisecond
	cmd.Env = []string{"GOTOOLCHAIN=local"}
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); !strings.HasSuffix(strings.ToLower(name), "_proxy") && name != "GOTOOLCHAIN" {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	var out limited
	cmd.Stdout = &out
	err := cmd.Run()
	if err != nil && cmd.Process != nil {
		cmd.Cancel()
	}
	line, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	return strings.TrimSpace(line), err
}

// limited keeps the first 200 bytes written and drops the rest.
type limited []byte

func (l *limited) Write(p []byte) (int, error) {
	*l = append(*l, p[:min(len(p), 200-len(*l))]...)
	return len(p), nil
}

// Gaps lists the programs the manifest's sections require that are not on
// PATH, sorted, as plan counts them (manifest.Deps).
func Gaps(path string) ([]string, error) {
	m, err := manifest.Load(path)
	if err != nil {
		return nil, err
	}
	gaps := []string{}
	for _, s := range m.Sections {
		_, requires := manifest.Deps(s)
		for _, program := range requires {
			if _, err := exec.LookPath(program); err != nil && !slices.Contains(gaps, program) {
				gaps = append(gaps, program)
			}
		}
	}
	slices.Sort(gaps)
	return gaps, nil
}
