package secret

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"

	"github.com/Boy1ngChen/nutshell/internal/ensure"
)

// Section is the secret part of the manifest: names and places only, never
// a value.
type Section struct {
	Logins  []Login `json:"logins"`
	Keys    []Key   `json:"keys"`
	Skipped []Note  `json:"skipped,omitempty"`
}

// Note is a line of ~/.ssh/config export had to leave out, with why, for
// the agent to ask the user about; apply ignores it.
type Note struct {
	Where  string `json:"where"`
	Reason string `json:"reason"`
}

// Login is one login an agent relies on: gh on a host as an account, or
// codex or claude.
type Login struct {
	Tool    string `json:"tool"`
	Host    string `json:"host,omitempty"`
	Account string `json:"account,omitempty"`
}

// Key is one SSH key by its path (~/... inside HOME), with the places that
// use it. Public is set, to false, only for a key without a .pub beside it;
// Agent marks a public key whose private half an SSH agent or a password
// manager holds.
type Key struct {
	Path   string `json:"path"`
	Public *bool  `json:"public,omitempty"`
	Agent  bool   `json:"agent,omitempty"`
	Hosts  []Host `json:"hosts"`
}

// Host is one alias of ~/.ssh/config and the address it stands for, as
// far as the config sets it.
type Host struct {
	Host         string `json:"host"`
	HostName     string `json:"hostname,omitempty"`
	User         string `json:"user,omitempty"`
	Port         string `json:"port,omitempty"`
	ProxyJump    string `json:"proxyjump,omitempty"`
	ProxyCommand bool   `json:"proxycommand,omitempty"`
}

// Export lists the logins the agents rely on and the SSH keys with the
// places that use them, as described in the package doc. It opens no key.
func Export() (Section, error) {
	home, err := ensure.Home()
	if err != nil {
		return Section{}, err
	}
	s := Section{Logins: []Login{}, Keys: []Key{}}
	for _, a := range ghAccounts() {
		s.Logins = append(s.Logins, a.Login)
	}
	for _, tool := range []string{"codex", "claude"} {
		if _, err := exec.LookPath(tool); err == nil {
			s.Logins = append(s.Logins, Login{Tool: tool})
		}
	}
	keys := map[string]*Key{}
	add := func(path string) *Key {
		if keys[path] == nil {
			keys[path] = &Key{Path: path, Hosts: []Host{}}
			if strings.HasSuffix(path, ".pub") {
				keys[path].Agent = true
			} else if _, err := os.Stat(path + ".pub"); err != nil {
				keys[path].Public = new(bool)
			}
		}
		return keys[path]
	}
	entries, err := os.ReadDir(home + "/.ssh")
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Section{}, err
	}
	for _, e := range entries {
		if name, ok := strings.CutSuffix(e.Name(), ".pub"); ok && isFile(home+"/.ssh/"+name) {
			add(home + "/.ssh/" + name)
		}
	}
	c, err := readConfig(home)
	if err != nil {
		return Section{}, err
	}
	note := func(n Note) {
		if !slices.Contains(s.Skipped, n) {
			s.Skipped = append(s.Skipped, n)
		}
	}
	for _, path := range c.files(home) {
		add(path)
	}
	for _, alias := range c.aliases {
		host, identities, notes := c.resolve(alias, home)
		for _, n := range notes {
			note(n)
		}
		if placeError(host) != "" {
			note(Note{c.where[alias], "Host " + alias + " is not carried: " + placeError(host)})
			continue
		}
		for _, path := range identities {
			if k := add(path); !slices.ContainsFunc(k.Hosts, func(h Host) bool { return h.Host == alias }) {
				k.Hosts = append(k.Hosts, host)
			}
		}
	}
	for _, k := range keys {
		if d, ok := ensure.Dest(k.Path); ok {
			k.Path = d
		}
		if !oneWord(k.Path) {
			note(Note{k.Path, "key " + k.Path + " is not carried: its path has a space or a shell character"})
			continue
		}
		s.Keys = append(s.Keys, *k)
	}
	slices.SortFunc(s.Keys, func(a, b Key) int { return strings.Compare(a.Path, b.Path) })
	return s, nil
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// account is a gh account and whether gh says it is logged in.
type account struct {
	Login
	works bool
}

var ghLine = regexp.MustCompile(`(Logged in|log in) to (\S+) (?:account|as) (\S+)`)

// ghAccounts reads every account line of gh auth status, whatever its
// verdict ("Logged in to", "Failed to log in to", or a timeout), from
// either stream and whatever the exit code.
func ghAccounts() []account {
	if _, err := exec.LookPath("gh"); err != nil {
		return nil
	}
	out, _ := exec.Command("gh", "auth", "status").CombinedOutput()
	var accounts []account
	for _, m := range ghLine.FindAllStringSubmatch(string(out), -1) {
		// One account can appear twice (a GH_TOKEN and the keyring).
		a := account{Login{"gh", m[2], m[3]}, m[1] == "Logged in"}
		if i := slices.IndexFunc(accounts, func(o account) bool { return o.Login == a.Login }); i >= 0 {
			accounts[i].works = accounts[i].works || a.works
		} else {
			accounts = append(accounts, a)
		}
	}
	return accounts
}

// works reports whether codex or claude is logged in: codex login status
// exits 0, claude auth status prints "loggedIn": true.
func works(tool string) bool {
	if tool == "codex" {
		return exec.Command("codex", "login", "status").Run() == nil
	}
	out, _ := exec.Command("claude", "auth", "status").Output()
	var status struct {
		LoggedIn bool `json:"loggedIn"`
	}
	return json.Unmarshal(out, &status) == nil && status.LoggedIn
}
