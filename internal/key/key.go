package key

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"

	"github.com/Boy1ngChen/nutshell/internal/ensure"
	"github.com/Boy1ngChen/nutshell/internal/secret"
)

// Result is what key new and key authorize report: the public key and its
// fingerprint, one entry per place, and what is left for the user.
type Result struct {
	Status      string    `json:"status"`
	PublicKey   string    `json:"public_key,omitempty"`
	Fingerprint string    `json:"fingerprint,omitempty"`
	Places      []Place   `json:"places"`
	Pending     []Pending `json:"pending"`
	Conflicts   []string  `json:"conflicts"`
}

// Place is one place's outcome: unchanged, changed or pending. A dry run
// reports the outcome the real run would, with how in Would.
type Place struct {
	Host    string `json:"host"`
	Outcome string `json:"outcome"`
	Account string `json:"account,omitempty"`
	Would   string `json:"would,omitempty"`
}

// Pending is work only the user can do. key has no manifest section, so
// these are reports; the manifest's own entries come from secret apply.
type Pending struct {
	ID   string `json:"id"`
	Need string `json:"need"`
}

// Options are the flags of key new and key authorize.
type Options struct{ DryRun, Terminal bool }

// script appends the public key on stdin to authorized_keys unless that
// exact line is there, first ending a last line that lacks its newline. It
// has no single quote, so it fits in sh -c '...' under any login shell.
const script = `umask 077; mkdir -p ~/.ssh; key=$(cat); f=~/.ssh/authorized_keys; grep -qxF "$key" "$f" 2>/dev/null && exit 0; ` +
	`if [ -s "$f" ] && [ -n "$(tail -c1 "$f")" ]; then echo >> "$f"; fi; printf "%s\n" "$key" >> "$f"`

// New makes the key at path, refusing one that exists, and registers it
// at each host as Authorize does.
func New(path string, hosts []string, o Options) (Result, error) {
	abs, err := absolute(path)
	if err != nil {
		return Result{}, err
	}
	if err := clientMissing(); err != nil {
		return Result{}, err
	}
	if exists(abs) || exists(abs+".pub") {
		return Result{Status: "conflict", Places: []Place{}, Pending: []Pending{},
			Conflicts: []string{path + " exists and is never replaced; to register it, run nutshell key authorize " + path + " --at " + strings.Join(hosts, " --at ")}}, nil
	}
	if !o.DryRun {
		if err := os.MkdirAll(filepath.Dir(abs), 0700); err != nil {
			return Result{}, err
		}
		if out, err := exec.Command("ssh-keygen", "-t", "ed25519", "-N", "", "-q", "-C", filepath.Base(abs), "-f", abs).CombinedOutput(); err != nil {
			return Result{}, errors.New("ssh-keygen: " + lastLine(out))
		}
	}
	return places(path, abs, hosts, o)
}

// Authorize registers the existing key at path at each host.
func Authorize(path string, hosts []string, o Options) (Result, error) {
	abs, err := absolute(path)
	if err != nil {
		return Result{}, err
	}
	if err := clientMissing(); err != nil {
		return Result{}, err
	}
	if !exists(abs) || !exists(abs+".pub") {
		return Result{}, errors.New(path + " and " + path + ".pub must exist; make a new key with nutshell key new")
	}
	return places(path, abs, hosts, o)
}

// clientMissing names ssh-keygen or ssh when it is not on PATH, with the
// package that brings it, since every step of key runs one of them.
func clientMissing() error {
	for _, program := range []string{"ssh-keygen", "ssh"} {
		if _, err := exec.LookPath(program); err != nil {
			return errors.New(program + " is not installed: install the OpenSSH client (the package openssh-client with apt-get or apk, " +
				"openssh-clients with dnf), then run this again")
		}
	}
	return nil
}

func places(path, abs string, hosts []string, o Options) (Result, error) {
	r := Result{Places: []Place{}, Pending: []Pending{}, Conflicts: []string{}}
	if exists(abs + ".pub") {
		public, err := os.ReadFile(abs + ".pub")
		if err != nil {
			return Result{}, err
		}
		r.PublicKey = strings.TrimSpace(string(public))
		out, _ := exec.Command("ssh-keygen", "-lf", abs+".pub").Output()
		r.Fingerprint = strings.TrimSpace(string(out))
	}
	home, err := ensure.Home()
	if err != nil {
		return Result{}, err
	}
	for _, h := range hosts {
		p, pending := place(path, abs, home, h, o)
		r.Places = append(r.Places, p)
		r.Pending = append(r.Pending, pending...)
	}
	r.Status = "unchanged"
	for _, p := range r.Places {
		switch {
		case p.Outcome == "pending" || r.Status == "pending":
			r.Status = "pending"
		case p.Outcome == "changed":
			r.Status = "changed"
		}
	}
	return r, nil
}

// target is what ssh -G says of a host.
type target struct {
	hostname, user, port, jump string
	identities                 []string
}

func (t target) github() bool { return t.hostname == "github.com" || t.hostname == "ssh.github.com" }

// unprovable says why a login without a prompt cannot prove that abs alone
// logs in at host: ssh would also offer another existing key there, or one
// nutshell cannot expand, or abs needs a passphrase. locked is the last.
func (t target) unprovable(abs, home, host string) (reason string, locked bool) {
	var others []string
	for _, id := range t.identities {
		expanded, ok := secret.Expand(id, home, secret.Host{Host: host, HostName: t.hostname, User: t.user, Port: t.port})
		path := tilde(home, filepath.Clean(expanded))
		switch {
		case !ok && !slices.Contains(others, id):
			others = append(others, id)
		case ok && filepath.Clean(expanded) != abs && isFile(expanded) && !slices.Contains(others, path):
			others = append(others, path)
		}
	}
	if len(others) > 0 {
		return "ssh would also offer " + strings.Join(others, ", "), false
	}
	if isFile(abs) && exec.Command("ssh-keygen", "-y", "-P", "", "-f", abs).Run() != nil {
		return tilde(home, abs) + " needs a passphrase, or is no key ssh can read without one, so a login without a prompt cannot use it", true
	}
	return "", false
}

// Check reports whether the key at abs logs in at host with nothing but
// itself, as key authorize checks it, or else why no such login can prove
// it; then it does not log in at all.
func Check(abs, host string) (bool, string) {
	home, err := ensure.Home()
	if err != nil {
		return false, ""
	}
	t, err := resolve(abs, host)
	if err != nil {
		return false, ""
	}
	if reason, _ := t.unprovable(abs, home, host); reason != "" {
		return false, reason
	}
	_, ok := check(abs, host, t)
	return ok, ""
}

// place checks one host with a login only the key can make, registers the
// key when that fails for want of it, and checks again.
func place(path, abs, home, host string, o Options) (Place, []Pending) {
	p := Place{Host: host, Outcome: "pending"}
	pend := func(id, need string) (Place, []Pending) { return p, []Pending{{id, need}} }
	authorizeID := "key:authorize:" + path + ":" + host
	t, err := resolve(abs, host)
	if err != nil {
		return pend(authorizeID, "cannot read the ssh config for "+host+": "+err.Error())
	}
	reason, locked := t.unprovable(abs, home, host)
	unproven := func() (Place, []Pending) {
		return pend("key:unproven:"+path+":"+host, "the check cannot prove it: "+reason+"; confirm by hand that "+path+
			" logs in at "+host+", then run nutshell done secret:authorize:"+path+":"+host+" --manifest <file>")
	}

	answer, ok := check(abs, host, t)
	methods := ""
	switch {
	case ok && reason == "":
		p.Outcome, p.Account = "unchanged", answer
		return p, nil
	case ok && o.DryRun:
		return unproven()
	case ok:
		methods = "password"
	default:
		if t.jump != "" {
			if p, pending, stop := jumpFirst(path, host, t, p); stop {
				return p, pending
			}
		}
		switch denied := deniedMethods.FindStringSubmatch(answer); {
		case strings.Contains(answer, "REMOTE HOST IDENTIFICATION HAS CHANGED"):
			return pend("key:host-key:"+host, "the host key of "+host+" has changed since it was recorded: find out why before trusting it")
		case strings.Contains(answer, "Host key verification failed") || strings.Contains(answer, "host key is known"):
			need := "accept the host key for " + host + " after checking its fingerprint"
			if t.github() {
				need += "; GitHub publishes its host keys (gh api meta)"
			}
			return pend("key:host-key:"+host, need)
		case denied == nil:
			return pend(authorizeID, "cannot reach "+host+": "+lastLine([]byte(answer)))
		case t.github():
		case strings.Contains(denied[1], "password"):
			methods = "password"
		case strings.Contains(denied[1], "keyboard-interactive"):
			methods = "keyboard-interactive"
		default:
			return pend(authorizeID, host+" accepts keys only: add "+path+".pub where its keys are managed (for a forge, its web settings)")
		}
	}

	terminalHint := "For the user to run in their own terminal on this machine, never by the agent: nutshell key authorize " + path + " --at " + host +
		" --terminal (if nobody saw a password dialog, or it was the wrong password)"
	if !t.github() && !o.Terminal && !Ready() {
		return pend(authorizeID, "no password dialog can be shown here. "+terminalHint)
	}
	if o.DryRun {
		p.Outcome, p.Would = "changed", "append over ssh, asking one password"
		if t.github() {
			p.Would = "register through gh"
		}
		return p, nil
	}
	var said string
	if t.github() {
		account, scoped := ghAccount()
		if !scoped {
			return pend("key:gh-scope", "run gh auth refresh -h github.com -s admin:public_key")
		}
		p.Account = account
		out, err := exec.Command("gh", "ssh-key", "add", abs+".pub", "--title", filepath.Base(abs)+"@"+hostname()).CombinedOutput()
		if err != nil && !strings.Contains(string(out), "already") {
			return pend(authorizeID, "gh ssh-key add: "+lastLine(out))
		}
	} else {
		said = password(abs, host, methods, o.Terminal)
	}
	answer, ok = check(abs, host, t)
	switch {
	case ok && reason != "", !ok && locked:
		return unproven()
	case ok:
		p.Outcome = "changed"
		if answer != "" {
			p.Account = answer
		}
		return p, nil
	}
	need := lastLine([]byte(answer))
	if said != "" {
		need = said
	}
	if !t.github() && !o.Terminal {
		need = strings.TrimSuffix(need, ".") + ". " + terminalHint
	}
	return pend(authorizeID, need)
}

// plain keeps the user's config from adding a command or forwards to a
// login nutshell makes.
var plain = []string{"-o", "RemoteCommand=none", "-o", "ClearAllForwardings=yes", "-o", "PermitLocalCommand=no"}

var deniedMethods = regexp.MustCompile(`Permission denied \(([^)]*)\)`)
var githubHi = regexp.MustCompile(`Hi ([^!]+)! You've successfully authenticated`)

// resolve runs ssh -G, which reads the config and connects nowhere.
func resolve(abs, host string) (target, error) {
	out, err := exec.Command("ssh", "-G", "-i", abs, host).Output()
	if err != nil {
		return target{}, errors.New(lastLine(out))
	}
	var t target
	for _, line := range strings.Split(string(out), "\n") {
		key, value, _ := strings.Cut(line, " ")
		switch key {
		case "hostname":
			t.hostname = value
		case "user":
			t.user = value
		case "port":
			t.port = value
		case "proxyjump":
			t.jump = value
		case "identityfile":
			t.identities = append(t.identities, value)
		}
	}
	return t, nil
}

// check logs in to host with nothing but the key: no agent, no other
// identity ssh adds on its own, no prompt. ssh exits 255 when ssh itself
// fails, so any other exit is a login, a forge without a shell included.
// It returns whether it logged in and, for GitHub, the account, or else
// what ssh said.
func check(abs, host string, t target) (string, bool) {
	args := append([]string{"-i", abs, "-o", "IdentitiesOnly=yes", "-o", "IdentityAgent=none", "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes",
		"-o", "UpdateHostKeys=no", "-o", "ControlMaster=no", "-o", "ControlPath=none", "-o", "ConnectTimeout=10"}, plain...)
	if t.github() {
		args = append(append([]string{"-T", "-l", "git"}, args...), host)
	} else {
		args = append(args, host, "true")
	}
	stderr, code := quiet(args)
	if code != 255 {
		if m := githubHi.FindStringSubmatch(stderr); m != nil {
			return m[1], true
		}
		return "", true
	}
	return stderr, false
}

// jumpFirst checks the first jump host before the target's answer is read:
// a jump that is not settled is the place's pending entry.
func jumpFirst(path, host string, t target, p Place) (Place, []Pending, bool) {
	hop, _, _ := strings.Cut(t.jump, ",")
	stderr, code := quiet(append(append([]string{"-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes", "-o", "UpdateHostKeys=no", "-o", "ControlMaster=no",
		"-o", "ControlPath=none", "-o", "ConnectTimeout=10"}, plain...), "ssh://"+hop, "true"))
	line := lastLine([]byte(stderr))
	switch {
	case code != 255:
		return p, nil, false
	case strings.Contains(stderr, "REMOTE HOST IDENTIFICATION HAS CHANGED"):
		return p, []Pending{{"key:host-key:" + hop, "the host key of the jump host " + hop + " has changed since it was recorded: find out why before trusting it"}}, true
	case strings.Contains(stderr, "Host key verification failed") || strings.Contains(stderr, "host key is known"):
		return p, []Pending{{"key:host-key:" + hop, "accept the host key for " + host + "'s jump host " + hop + " after checking its fingerprint"}}, true
	case deniedMethods.MatchString(stderr):
		return p, []Pending{{"key:authorize:" + path + ":" + host, "authorize at the jump host " + hop + " first: nutshell key authorize " + path + " --at " + hop}}, true
	}
	return p, []Pending{{"key:authorize:" + path + ":" + host, "cannot reach the jump host " + hop + ": " + line}}, true
}

// quiet runs ssh in a session of its own with nothing to read, no askpass
// and no display, so it can never ask anyone anything; a jump host's own
// ssh, which gets none of the -o options, inherits that too.
func quiet(args []string) (string, int) {
	cmd := exec.Command("ssh", args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	for _, kv := range withoutAskpass() {
		if name, _, _ := strings.Cut(kv, "="); name != "DISPLAY" && name != "WAYLAND_DISPLAY" {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "SSH_ASKPASS_REQUIRE=never")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() >= 0 {
		return stderr.String(), exit.ExitCode()
	} else if errors.As(err, &exit) {
		return stderr.String(), 255 // killed by a signal: no login
	} else if err != nil {
		return err.Error(), 255
	}
	return stderr.String(), 0
}

// password appends the public key at host with one password: on the
// user's terminal with --terminal, else through nutshell's own dialog, in
// a session of its own. It returns ssh's last line.
func password(abs, host, method string, terminal bool) string {
	public, _ := os.ReadFile(abs + ".pub")
	cmd := exec.Command("ssh", "-o", "StrictHostKeyChecking=yes", "-o", "PubkeyAuthentication=no", "-o", "IdentityAgent=none",
		"-o", "PreferredAuthentications="+method, "-o", "NumberOfPasswordPrompts=1", "-o", "ControlMaster=no", "-o", "ControlPath=none",
		"-o", "ConnectTimeout=10", "-o", "RemoteCommand=none", "-o", "ClearAllForwardings=yes", "-o", "PermitLocalCommand=no",
		host, "exec sh -c '"+script+"'")
	cmd.Stdin = bytes.NewReader(public)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if terminal {
		cmd.Env = withoutAskpass()
	} else {
		self, err := os.Executable()
		if err != nil {
			return err.Error()
		}
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		cmd.Env = append(withoutAskpass(), "SSH_ASKPASS="+self, "SSH_ASKPASS_REQUIRE=force", "NUTSHELL_ASKPASS=1")
	}
	if cmd.Run() == nil {
		return ""
	}
	return lastLine(stderr.Bytes())
}

// ghAccount reads gh auth status for github.com: the active account and
// whether its token may add SSH keys.
func ghAccount() (string, bool) {
	out, _ := exec.Command("gh", "auth", "status", "-h", "github.com").CombinedOutput()
	type acct struct {
		name           string
		active, scoped bool
	}
	var accounts []acct
	for _, line := range strings.Split(string(out), "\n") {
		if m := ghLoggedIn.FindStringSubmatch(line); m != nil {
			accounts = append(accounts, acct{name: m[1]})
		} else if n := len(accounts); n > 0 && strings.Contains(line, "Active account: true") {
			accounts[n-1].active = true
		} else if n > 0 && strings.Contains(line, "Token scopes:") &&
			(strings.Contains(line, "'admin:public_key'") || strings.Contains(line, "'write:public_key'")) {
			accounts[n-1].scoped = true
		}
	}
	for _, a := range accounts {
		if a.active || len(accounts) == 1 {
			return a.name, a.scoped
		}
	}
	return "", false
}

var ghLoggedIn = regexp.MustCompile(`Logged in to github\.com (?:account|as) (\S+)`)

func withoutAskpass() []string {
	var env []string
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); name != "SSH_ASKPASS" && name != "SSH_ASKPASS_REQUIRE" && name != "NUTSHELL_ASKPASS" {
			env = append(env, kv)
		}
	}
	return env
}

func absolute(path string) (string, error) {
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		home, err := ensure.Home()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, rest), nil
	}
	return path, nil
}

func tilde(home, path string) string {
	if rest, ok := strings.CutPrefix(path, home+"/"); ok {
		return "~/" + rest
	}
	return path
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func hostname() string {
	name, _ := os.Hostname()
	return name
}

func lastLine(out []byte) string {
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}
