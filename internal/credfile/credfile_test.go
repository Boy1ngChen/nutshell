// Layer 2 (tools) tells credential files apart by name with credfile: every
// name on the list matches, at the top of an input and nested inside it, and
// files under any .ssh folder match except public keys and known_hosts; near
// misses (a public key, a Markdown note named like a credential) do not.
// id_mapping.md matches on purpose: the id_* pattern is meant broadly, and a
// matched file is listed, never silently dropped. TestCredfileText: text
// that may carry a credential (an authentication header, a word for a
// secret, a URL with a user part, a user:password option) is told apart from
// ordinary text, the rule setting and orca share.
// Run go test -run '^TestCredfile'.
package credfile_test

import (
	"testing"

	"github.com/Boy1ngChen/nutshell/internal/credfile"
)

func TestCredfile(t *testing.T) {
	matches := []string{
		".ssh/config", ".ssh/id_x", "a/.ssh/config", "a/b/.ssh/authorized_keys",
		"id_ed25519", "id_rsa", "id_mapping.md",
		"server.pem", "tls.key", "cert.p12", "cert.pfx",
		".env", ".env.local", ".env.production",
		"auth.json", "credentials.json", "credentials-gcp.json", ".netrc", "vault.kdbx",
	}
	for _, name := range matches {
		for _, path := range []string{name, "memory/tools/" + name} {
			if !credfile.Match(path) {
				t.Errorf("%s should match", path)
			}
		}
	}
	misses := []string{
		"id_ed25519.pub", ".ssh/known_hosts", ".ssh/x.pub", "a/.ssh/id_rsa.pub",
		"environment.md", "keys.md", "auth.json.md", "credentials.md", "env", "my.env",
		"MEMORY.md", "memory/journal/2026-12-24.md", "netrc.md", "pem", "notes.key.md",
	}
	for _, name := range misses {
		for _, path := range []string{name, "memory/" + name} {
			if credfile.Match(path) {
				t.Errorf("%s should not match", path)
			}
		}
	}
}

func TestCredfileText(t *testing.T) {
	for _, text := range []string{"Authorization: x", "Bearer abc", "token=abc", "my PASSWORD", "passwd", "a secret",
		"api_key", "API-KEY", "cookie", "https://user:pw@example.com/x", "curl -u me:pw https://x", `["--user", "me:pw"]`,
		`curl -u "me:pw" https://x`, `curl --user='me:pw' x`, `{"p":"curl -u \"me:pw\" x"}`} {
		if !credfile.Text(text) {
			t.Errorf("%q should match", text)
		}
	}
	for _, text := range []string{"plain notes", "https://example.com/path", "tok en", "use -u for unified diffs", ""} {
		if credfile.Text(text) {
			t.Errorf("%q should not match", text)
		}
	}
}
