package secret

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Boy1ngChen/nutshell/internal/ensure"
)

// Outcome is apply's report: pending entries only, since apply writes
// nothing. Status is blocked, pending or unchanged.
type Outcome struct {
	Status    string    `json:"status"`
	Changes   []string  `json:"changes"`
	Pending   []Pending `json:"pending"`
	Conflicts []string  `json:"conflicts"`
	Failures  []string  `json:"failures"`
	BlockedBy []string  `json:"blocked_by"`
}

// Pending is work only the user can do. Apply checks a login or a key file
// again itself; only authorizing a key at a place is manual, for nutshell
// done, because nutshell cannot see where a key is authorized.
type Pending struct {
	ID     string `json:"id"`
	Need   string `json:"need"`
	Check  string `json:"check,omitempty"`
	Manual bool   `json:"manual,omitempty"`
}

// Check refuses a section apply cannot name: an unknown tool, a gh login
// without host and account, a key path that is neither ~/... nor
// absolute, a place field that is not one word, and anything listed twice.
func (s Section) Check() error {
	for i, l := range s.Logins {
		switch {
		case l.Tool != "gh" && l.Tool != "codex" && l.Tool != "claude":
			return errors.New("login " + l.Tool + ": the tool must be gh, codex or claude")
		case l.Tool == "gh" && (!oneWord(l.Host) || !oneWord(l.Account)):
			return errors.New("a gh login needs a host and an account, one word each")
		case slices.Contains(s.Logins[:i], l):
			return errors.New("login " + l.Tool + " " + l.Host + " " + l.Account + " is listed twice")
		}
	}
	for i, k := range s.Keys {
		_, inHome := ensure.Dest(k.Path)
		switch {
		case !oneWord(k.Path) || !inHome && (!filepath.IsAbs(k.Path) || filepath.Clean(k.Path) != k.Path):
			return errors.New("key " + k.Path + ": the path must be ~/... or absolute, one word")
		case slices.ContainsFunc(s.Keys[:i], func(o Key) bool { return o.Path == k.Path }):
			return errors.New("key " + k.Path + " is listed twice")
		}
		for j, h := range k.Hosts {
			if e := placeError(h); e != "" {
				return errors.New("key " + k.Path + ": " + e)
			}
			if slices.ContainsFunc(k.Hosts[:j], func(o Host) bool { return o.Host == h.Host }) {
				return errors.New("key " + k.Path + ": host " + h.Host + " is listed twice")
			}
		}
	}
	return nil
}

// placeError says why apply cannot name a place: each field one word, the
// host without a colon (the last colon of an authorize id splits path and
// host).
func placeError(h Host) string {
	for _, field := range []string{h.HostName, h.User, h.Port, h.ProxyJump} {
		if field != "" && !oneWord(field) {
			return "a place field must be one word"
		}
	}
	if !oneWord(h.Host) || strings.Contains(h.Host, ":") {
		return "a place is one word without a colon"
	}
	return ""
}

func oneWord(s string) bool {
	return s != "" && !strings.ContainsAny(s, " \t\n;|&$`'\"<>")
}

// Requires lists the programs applying s needs: the CLI of each login.
func Requires(s Section) []string {
	programs := []string{}
	for _, l := range s.Logins {
		if !slices.Contains(programs, l.Tool) {
			programs = append(programs, l.Tool)
		}
	}
	return programs
}

// Checker logs in at host with nothing but the key at path, or says why no
// login without a prompt can prove it (key.Check).
type Checker func(path, host string) (bool, string)

// Apply reports each login that does not work here and each key to make
// and authorize again, as described in the package doc. It writes nothing;
// without a CLI a login needs, it is blocked by need and checks nothing.
func Apply(s Section, check Checker) (Outcome, error) {
	o := Outcome{Changes: []string{}, Pending: []Pending{}, Conflicts: []string{}, Failures: []string{}, BlockedBy: []string{}}
	for _, p := range Requires(s) {
		if _, err := exec.LookPath(p); err != nil {
			o.Status, o.BlockedBy = "blocked", []string{"need"}
			return o, nil
		}
	}
	home, err := ensure.Home()
	if err != nil {
		return Outcome{}, err
	}
	var gh []Login
	if slices.Contains(Requires(s), "gh") {
		for _, a := range ghAccounts() {
			if a.works {
				gh = append(gh, a.Login)
			}
		}
	}
	for _, l := range s.Logins {
		switch {
		case l.Tool == "gh" && !slices.Contains(gh, l):
			o.Pending = append(o.Pending, Pending{ID: "secret:login:gh:" + l.Host + ":" + l.Account, Need: "log in to " + l.Host +
				" as " + l.Account + ": gh auth login --hostname " + l.Host, Check: "secret apply asks gh auth status again"})
		case l.Tool == "codex" && !works("codex"):
			o.Pending = append(o.Pending, Pending{ID: "secret:login:codex", Need: "log in to Codex: codex login",
				Check: "secret apply asks codex login status again"})
		case l.Tool == "claude" && !works("claude"):
			o.Pending = append(o.Pending, Pending{ID: "secret:login:claude", Need: "log in to Claude Code: claude auth login",
				Check: "secret apply asks claude auth status again"})
		}
	}
	for _, k := range s.Keys {
		file := k.Path
		if rest, ok := strings.CutPrefix(file, "~/"); ok {
			file = home + "/" + rest
		}
		public := k.Public == nil || *k.Public
		_, err := os.Stat(file)
		missing := errors.Is(err, os.ErrNotExist)
		if missing {
			var at []string
			for _, h := range k.Hosts {
				at = append(at, "--at "+h.Host)
			}
			need := "make a new key " + k.Path + " on this machine, never copying the old one: tell the user, then run nutshell key new " + k.Path
			if len(at) > 0 {
				need += " " + strings.Join(at, " ")
			}
			if k.Agent {
				need = "set up the SSH agent or password manager that holds this key, and put its public key at " + k.Path
			} else if !public {
				need = "get " + k.Path + " again from where it was issued; it cannot be made new"
			}
			o.Pending = append(o.Pending, Pending{ID: "secret:key:" + k.Path, Need: need, Check: "secret apply looks for " + k.Path + " again"})
		} else if err != nil {
			return Outcome{}, err
		}
		for _, h := range k.Hosts {
			id := "secret:authorize:" + k.Path + ":" + h.Host
			if k.Agent {
				// IdentityAgent=none cannot use a key an agent holds.
				o.Pending = append(o.Pending, Pending{ID: id, Manual: true,
					Need: "once " + k.Path + " exists, authorize it at " + place(h) + ", then check that ssh logs in there with it"})
				continue
			}
			var reason string
			if !missing {
				var ok bool
				if ok, reason = check(file, h.Host); ok {
					continue
				}
			}
			if reason != "" {
				o.Pending = append(o.Pending, Pending{ID: id, Manual: true, Need: "the check cannot prove it: " + reason +
					"; confirm by hand that " + k.Path + " logs in at " + place(h) + ", then mark it done"})
				continue
			}
			need := "register " + k.Path + " at " + place(h) + " with nutshell key new or nutshell key authorize; secret apply checks that ssh logs in there with it alone"
			if !public {
				need = "once " + k.Path + " exists, it must log in at " + place(h) + "; secret apply checks that ssh logs in there with it alone"
			}
			o.Pending = append(o.Pending, Pending{ID: id, Need: need, Check: "secret apply logs in to " + h.Host + " with only " + k.Path})
		}
	}
	o.Status = "unchanged"
	if len(o.Pending) > 0 {
		o.Status = "pending"
	}
	return o, nil
}

// place names a host for the user: the alias, then (user@hostname:port,
// via jump) when any is set, the alias standing in for a missing hostname,
// and whether a ProxyCommand reaches it.
func place(h Host) string {
	name := h.Host
	if h.HostName != "" || h.User != "" || h.Port != "" || h.ProxyJump != "" {
		address := h.HostName
		if address == "" {
			address = h.Host
		}
		if h.User != "" {
			address = h.User + "@" + address
		}
		if h.Port != "" {
			address += ":" + h.Port
		}
		if h.ProxyJump != "" {
			address += ", via " + h.ProxyJump
		}
		name += " (" + address + ")"
	}
	if h.ProxyCommand {
		name += " through its ProxyCommand"
	}
	return name
}
