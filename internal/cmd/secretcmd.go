package cmd

import (
	"encoding/json"
	"flag"
	"io"

	"github.com/Boy1ngChen/nutshell/internal/key"
	"github.com/Boy1ngChen/nutshell/internal/secret"
)

const secretHelp = `Run nutshell secret export to print the secret section {"logins": [{"tool", "host", "account"}], "keys": [{"path",
"public", "agent", "hosts": [{"host", "hostname", "user", "port", "proxyjump", "proxycommand"}]}], "skipped": [{"where",
"reason"}]}: names and places only, never a value. logins are what the agents rely on: every account gh auth status
names, whether it works right now or not, and codex and claude when installed. keys are the SSH keys by path, never
opened: each key pair in ~/.ssh and every file ~/.ssh/config names as an IdentityFile; "public": false marks one
without a .pub, which can only be got again from its issuer, and "agent": true a .pub alone, a key an SSH agent or
password manager holds. hosts are the places that use a key, read from ~/.ssh/config and its Include files the way
ssh does (every block that applies to an alias, first value wins, ssh's default keys when a host names none; a Match
block on anything but host names is skipped, never run). skipped names what export could not carry, with its file and
line: ask the user about each. ~/.ssh does not travel, so these places are how the new machine knows where to
authorize a new key, and the agent writes each Host entry it needs back into ~/.ssh/config there. A key used without a
config entry has no hosts: ask the user where it logs in and add those hosts to the secret section of the manifest.
Run nutshell secret apply [--dry-run] with the section on stdin; it writes nothing and reports: each login that does
not work here ("secret:login:gh:<host>:<account>", "secret:login:codex", "secret:login:claude"), with the command that
logs in, until it works; each key whose file is missing ("secret:key:<path>": make a new one with nutshell key new,
never copying the old one, or get it again from its issuer) until the file exists; and for each place of a key
"secret:authorize:<path>:<host>", until a login there with nothing but that key works (ssh with the key alone, no
agent, no prompt; nutshell key new or key authorize registers it). Three cases stay manual, for nutshell done <id>
--manifest <file> once the user confirms: a place where ssh would also offer another key (or one nutshell cannot
expand), so a login proves nothing; a key with a passphrase, which a login without a prompt cannot use; and a key an
SSH agent holds. With keys in the section, apply (and so plan) opens one ssh connection per key
place, up to ten seconds each when a place cannot be reached; without ssh the places stay pending. A section with
logins waits for need to install their CLIs. The agents' own CLIs, asked whether they are logged in, may touch their
own files.`

const secretUsage = "Usage: nutshell secret export, or nutshell secret apply [--dry-run] with the secret section as JSON on stdin"

func secretTool(args []string) response {
	if len(args) == 1 && args[0] == "export" {
		s, err := secret.Export()
		if err != nil {
			return response{Error: &cliError{"state_error", err.Error()}}
		}
		r := response{Logins: s.Logins, Keys: s.Keys}
		if len(s.Skipped) > 0 {
			r.Skipped = s.Skipped
		}
		return r
	}
	flags := flag.NewFlagSet("secret", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.Bool("dry-run", false, "")
	var s secret.Section
	decoder := json.NewDecoder(stdin)
	decoder.DisallowUnknownFields()
	if len(args) == 0 || args[0] != "apply" || flags.Parse(args[1:]) != nil || flags.NArg() != 0 || decoder.Decode(&s) != nil ||
		s.Logins == nil || s.Keys == nil || decoder.Decode(&struct{}{}) != io.EOF {
		return response{Error: &cliError{"invalid_arguments", secretUsage}}
	}
	if err := s.Check(); err != nil {
		return response{Error: &cliError{"invalid_arguments", err.Error()}}
	}
	o, err := secret.Apply(s, key.Check)
	if err != nil {
		return response{Error: &cliError{"state_error", err.Error()}}
	}
	return response{Status: o.Status, Changes: o.Changes, Pending: o.Pending, Conflicts: o.Conflicts, Failures: o.Failures,
		BlockedBy: o.BlockedBy}
}
