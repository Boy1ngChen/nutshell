package cmd

import (
	"flag"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Boy1ngChen/nutshell/internal/ensure"
	"github.com/Boy1ngChen/nutshell/internal/key"
)

const keyHelp = `Run nutshell key new <path> --at <host>... [--terminal] [--dry-run] to make a new SSH key (ed25519, at a ~/... or
absolute path that does not exist yet; an existing one is a conflict and never replaced) and register it at each host,
an ssh destination as ~/.ssh/config names it (write the secret section's Host entries back first, jump hosts listed
before the places behind them). nutshell key authorize <path> --at <host>... [--terminal] [--dry-run] registers an
existing key, and resumes a run that was cut short. Tell the user first which places the key goes to and that each
machine reached by password asks one password in a dialog. The output carries the public key and its fingerprint,
never the private key, and "places": [{"host", "outcome", "account"}]. Each place is checked first with a login only
this key can make (no agent, no prompt); a GitHub place (hostname github.com or ssh.github.com) is registered with gh
ssh-key add; any other place that offers a password gets the key appended to its ~/.ssh/authorized_keys over one ssh
login, the password asked in a dialog that goes straight to ssh, never through nutshell's output, its log or the
agent; then the check runs again. Pending entries are reports, not manifest entries: "key:host-key:<host>",
"key:gh-scope", "key:authorize:<path>:<host>" (cannot reach, keys only, a jump host first, or the password failed),
"key:unproven:<path>:<host>" (no login without a prompt can prove it: ssh would also offer another key there, or
the key has a passphrase; confirm by hand, then nutshell done the secret:authorize entry it names). --terminal is for the user to run in their own terminal, where ssh asks for the
password itself; never pass it yourself and never take a password in the chat. A password place can take about two
and a half minutes; give the command that long, or run one --at per call. --dry-run checks and reports what the real run
would, "changed" with how in "would", writing and registering nothing. Without ssh-keygen or ssh on PATH both
commands fail before writing anything, naming the program and the OpenSSH client package to install.`

const keyUsage = "Usage: nutshell key new|authorize <path> --at <host>... [--terminal] [--dry-run]"

// keyArgs reads key new and key authorize: the path, one word, ~/... or
// absolute and clean, and at least one --at.
func keyArgs(args []string) (path string, hosts []string, o key.Options, ok bool) {
	flags := flag.NewFlagSet("key", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.Func("at", "", func(h string) error { hosts = append(hosts, h); return nil })
	flags.BoolVar(&o.Terminal, "terminal", false, "")
	flags.BoolVar(&o.DryRun, "dry-run", false, "")
	if len(args) == 0 || flags.Parse(args[1:]) != nil || flags.NArg() != 0 || len(hosts) == 0 {
		return "", nil, o, false
	}
	path = args[0]
	_, inHome := ensure.Dest(path)
	clean := strings.HasPrefix(path, "~/") && inHome || filepath.IsAbs(path) && filepath.Clean(path) == path
	return path, hosts, o, clean && !strings.ContainsAny(path, " \t\n;|&$`'\"<>") &&
		!slices.ContainsFunc(hosts, func(h string) bool { return h == "" || strings.HasPrefix(h, "-") || strings.ContainsAny(h, " \t\n") })
}

func keyDryRun(args []string) bool {
	_, _, o, ok := keyArgs(args)
	return ok && o.DryRun
}

func keyTool(args []string) response {
	if len(args) == 0 || (args[0] != "new" && args[0] != "authorize") {
		return response{Error: &cliError{"invalid_arguments", keyUsage}}
	}
	path, hosts, o, ok := keyArgs(args[1:])
	if !ok {
		return response{Error: &cliError{"invalid_arguments", keyUsage}}
	}
	do := key.Authorize
	if args[0] == "new" {
		do = key.New
	}
	r, err := do(path, hosts, o)
	if err != nil {
		return response{Error: &cliError{"invalid_arguments", err.Error()}}
	}
	return response{Status: r.Status, PublicKey: r.PublicKey, Fingerprint: r.Fingerprint, Places: r.Places, Pending: r.Pending, Conflicts: r.Conflicts}
}
