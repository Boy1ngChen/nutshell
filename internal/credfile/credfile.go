package credfile

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// Match reports whether the file at rel, a path relative to the folder being
// carried, is a credential file by its name: anything under a .ssh folder
// except public keys and known_hosts, a private key named id_*, a key or
// certificate file, an .env file, auth.json, credentials*.json, .netrc or a
// KeePass database.
func Match(rel string) bool {
	dirs := strings.Split(path.Dir(rel), "/")
	name := path.Base(rel)
	switch ext := path.Ext(name); {
	case slices.Contains(dirs, ".ssh"):
		return ext != ".pub" && name != "known_hosts"
	case strings.HasPrefix(name, "id_"):
		return ext != ".pub"
	case slices.Contains([]string{".pem", ".key", ".p12", ".pfx", ".kdbx"}, ext):
		return true
	case name == ".env" || strings.HasPrefix(name, ".env."):
		return true
	case strings.HasPrefix(name, "credentials") && ext == ".json":
		return true
	}
	return name == "auth.json" || name == ".netrc"
}

// Text reports whether text may carry a credential: an authentication header
// or a word for a secret, a URL with a user part, or a user:password argument
// of curl's -u, -U, --user or --proxy-user, joined to the option, after = or
// a space, or as the next quoted element of a list, itself quoted or not
// (also with the quote escaped, as in JSON text). setting withholds such a
// value; orca withholds such a field.
func Text(text string) bool {
	return credential.MatchString(text)
}

var credential = regexp.MustCompile(`(?i)authorization|bearer|token|passw(or)?d|secret|api[-_]?key|cookie|://[^/\s"']*@|` +
	`[^\w-](-u|--user|--proxy-user)(=|\s+|["']\s*,\s*["']|)(\\?["'])?[^\s"',]*:`)
