package secret

import (
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// config is what ~/.ssh/config says about places: its aliases (with the
// line that names each) and its blocks in file order, the files it
// includes read in place.
type config struct {
	aliases []string
	where   map[string]string
	blocks  []block
}

// block is a Host block, a Match block on host names, or the lines before
// the first Host, with its keywords in order and where it starts. skip
// marks a Match block on anything else: it is never evaluated, since an
// exec criterion would run a command. A block read from an Include inside
// another block carries that block's criteria too, as ssh only reads it
// when the enclosing block applies.
type block struct {
	where    string
	criteria []criterion
	skip     bool
	settings []setting
}

// criterion is one pattern list and what it is matched against: the alias
// as typed ("originalhost", and every Host line) or the HostName merged so
// far ("host" in a Match line).
type criterion struct {
	kind     string
	patterns []string
}

type setting struct{ key, value, where string }

// defaults are the identities ssh tries when a host names none.
var defaults = []string{"id_rsa", "id_ecdsa", "id_ecdsa_sk", "id_ed25519", "id_ed25519_sk"}

func readConfig(home string) (config, error) {
	// Lines before the first Host or Match apply to every host.
	c := config{where: map[string]string{}, blocks: []block{{criteria: []criterion{{"originalhost", []string{"*"}}}}}}
	return c, c.read(home, home+"/.ssh/config", 0, 0)
}

// read adds one file's lines; parent is the block the file is read in,
// and the lines after an Include belong to the block it sits in again,
// in a copy of it after the included blocks, so first value still wins.
// An included file that cannot be read is skipped, as ssh skips it.
func (c *config) read(home, file string, depth, parent int) error {
	data, err := os.ReadFile(file)
	if err != nil && (depth > 0 || errors.Is(err, os.ErrNotExist)) {
		return nil
	} else if err != nil {
		return err
	}
	outer := c.blocks[parent]
	current := parent
	for n, line := range strings.Split(string(data), "\n") {
		where := fmt.Sprintf("%s:%d", tilde(home, file), n+1)
		key, words := fields(line)
		if key == "" || strings.HasPrefix(key, "#") || len(words) == 0 {
			continue
		}
		switch key {
		case "host":
			for _, p := range words {
				if !strings.ContainsAny(p, "*?!") && !slices.Contains(c.aliases, p) && !outer.skip && outer.applies(p, "") {
					c.aliases = append(c.aliases, p)
					c.where[p] = where
				}
			}
			c.blocks = append(c.blocks, block{where: where, skip: outer.skip,
				criteria: append(slices.Clone(outer.criteria), criterion{"originalhost", words})})
			current = len(c.blocks) - 1
		case "match":
			b := matchBlock(words)
			b.where, b.skip = where, b.skip || outer.skip
			b.criteria = append(slices.Clone(outer.criteria), b.criteria...)
			c.blocks = append(c.blocks, b)
			current = len(c.blocks) - 1
		case "include":
			if depth >= 16 {
				continue
			}
			for _, pattern := range words {
				if rest, ok := strings.CutPrefix(pattern, "~/"); ok {
					pattern = home + "/" + rest
				} else if !filepath.IsAbs(pattern) {
					pattern = home + "/.ssh/" + pattern
				}
				files, _ := filepath.Glob(pattern)
				for _, f := range files {
					c.read(home, f, depth+1, current)
				}
			}
			// The lines after it come after the included blocks.
			in := c.blocks[current]
			c.blocks = append(c.blocks, block{where: where, criteria: slices.Clone(in.criteria), skip: in.skip})
			current = len(c.blocks) - 1
		default:
			c.blocks[current].settings = append(c.blocks[current].settings, setting{key, words[0], where})
		}
	}
	return nil
}

// fields splits a config line as ssh does: the keyword ends at whitespace
// or one "=", the arguments are words that "..." or '...' may quote, and
// an unquoted word that starts with # ends the line.
func fields(line string) (string, []string) {
	line = strings.TrimLeft(line, " \t")
	end := strings.IndexAny(line, " \t=")
	if end < 0 {
		return strings.ToLower(strings.TrimRight(line, "\r")), nil
	}
	key, rest := strings.ToLower(line[:end]), strings.TrimLeft(line[end+1:], " \t")
	if line[end] != '=' {
		if r, ok := strings.CutPrefix(rest, "="); ok {
			rest = r
		}
	}
	var words []string
	for {
		rest = strings.TrimLeft(rest, " \t\r")
		if rest == "" || rest[0] == '#' {
			return key, words
		}
		var word strings.Builder
		quote := byte(0)
		i := 0
	scan:
		for ; i < len(rest); i++ {
			switch ch := rest[i]; {
			case quote == 0 && (ch == ' ' || ch == '\t' || ch == '\r'):
				break scan
			case ch == '\\' && i+1 < len(rest) && strings.IndexByte(`"'\ `, rest[i+1]) >= 0:
				i++
				word.WriteByte(rest[i])
			case quote == 0 && (ch == '"' || ch == '\''):
				quote = ch
			case ch == quote:
				quote = 0
			default:
				word.WriteByte(ch)
			}
		}
		words, rest = append(words, word.String()), rest[i:]
	}
}

// matchBlock reads Match criteria: only host and originalhost lists are
// taken; anything else marks the block skipped.
func matchBlock(words []string) block {
	var b block
	for i := 0; i < len(words); i += 2 {
		kind := strings.ToLower(words[i])
		if (kind != "host" && kind != "originalhost") || i+1 == len(words) {
			return block{skip: true}
		}
		b.criteria = append(b.criteria, criterion{kind, strings.Split(words[i+1], ",")})
	}
	if len(b.criteria) == 0 {
		return block{skip: true}
	}
	return b
}

// resolve merges every block that applies to alias in file order, first
// value wins as in ssh, and returns the place, the identity files that
// exist, and what it had to leave out.
func (c config) resolve(alias, home string) (Host, []string, []Note) {
	host := Host{Host: alias}
	set := map[string]*string{"hostname": &host.HostName, "user": &host.User, "port": &host.Port}
	proxied := false // ProxyJump and ProxyCommand: whichever comes first wins
	var identities []setting
	var notes []Note
	for _, b := range c.blocks {
		if b.skip {
			if slices.ContainsFunc(b.settings, func(s setting) bool { return s.key == "identityfile" }) {
				notes = append(notes, Note{b.where, "a Match block on more than host names, never evaluated; it names an IdentityFile"})
			}
			continue
		}
		if !b.applies(alias, strings.NewReplacer("%%", "%", "%h", alias).Replace(host.HostName)) {
			continue
		}
		for _, s := range b.settings {
			switch p := set[s.key]; {
			case p != nil && *p == "":
				*p = s.value
			case (s.key == "proxyjump" || s.key == "proxycommand") && !proxied:
				proxied = true
				if s.value != "none" && s.key == "proxyjump" {
					host.ProxyJump = s.value
				}
				host.ProxyCommand = s.key == "proxycommand" && s.value != "none"
			case s.key == "identityfile":
				identities = append(identities, s)
			}
		}
	}
	host.HostName = strings.NewReplacer("%%", "%", "%h", alias).Replace(host.HostName)
	if len(identities) == 0 {
		for _, d := range defaults {
			identities = append(identities, setting{"identityfile", "~/.ssh/" + d, ""})
		}
	}
	var found []string
	for _, id := range identities {
		path, ok := identity(id.value, home, host)
		if !ok {
			notes = append(notes, Note{id.where, "IdentityFile " + id.value + " holds a token nutshell does not expand"})
			continue
		}
		if isFile(path) && !slices.Contains(found, path) {
			found = append(found, path)
		}
	}
	return host, found, notes
}

// files lists the key files every block names whatever host it is for,
// so a key that only a pattern or a skipped Match block names is kept.
func (c config) files(home string) []string {
	var found []string
	for _, b := range c.blocks {
		for _, s := range b.settings {
			if s.key != "identityfile" || strings.Contains(strings.NewReplacer("%%", "", "%d", "").Replace(s.value), "%") {
				continue
			}
			if path, ok := identity(s.value, home, Host{}); ok && isFile(path) && !slices.Contains(found, path) {
				found = append(found, path)
			}
		}
	}
	return found
}

// identity expands an IdentityFile for h and cleans it. A .pub names its
// private key when that exists, else a key an agent holds (export marks
// it).
func identity(value, home string, h Host) (string, bool) {
	path, ok := Expand(value, home, h)
	if !ok {
		return "", false
	}
	path = filepath.Clean(path)
	if private, ok := strings.CutSuffix(path, ".pub"); ok && isFile(private) {
		path = private
	}
	return path, true
}

func (b block) applies(alias, hostname string) bool {
	if hostname == "" {
		hostname = alias
	}
	for _, c := range b.criteria {
		name := alias
		if c.kind == "host" {
			name = hostname
		}
		if !matches(c.patterns, name) {
			return false
		}
	}
	return true
}

// Expand reads an IdentityFile value as ssh does for ~, ${VAR} and the
// tokens %d, %h, %r, %p, %u and %%; it fails on any other token, an unset
// variable, or a path that stays relative.
func Expand(value, home string, h Host) (string, bool) {
	ok := true
	value = os.Expand(strings.ReplaceAll(value, "$$", "\x00"), func(name string) string {
		v, set := os.LookupEnv(name)
		ok = ok && set
		return v
	})
	local := os.Getenv("USER")
	if u, err := user.Current(); err == nil {
		local = u.Username
	}
	hostname, remote, port := h.HostName, h.User, h.Port
	if hostname == "" {
		hostname = h.Host
	}
	if remote == "" {
		remote = local
	}
	if port == "" {
		port = "22"
	}
	value = strings.NewReplacer("%%", "\x01", "%d", home, "%h", hostname, "%r", remote, "%p", port, "%u", local).Replace(value)
	if rest, found := strings.CutPrefix(value, "~/"); found {
		value = home + "/" + rest
	}
	if !ok || strings.ContainsAny(value, "%$\x00") || !filepath.IsAbs(value) {
		return "", false
	}
	return strings.ReplaceAll(value, "\x01", "%"), true
}

// matches applies ssh's pattern list rule: some pattern matches and no
// negated one does; * and ? are wildcards, case does not matter.
func matches(patterns []string, name string) bool {
	matched := false
	for _, p := range patterns {
		negated := strings.HasPrefix(p, "!")
		glob := "^" + strings.NewReplacer(`\*`, ".*", `\?`, ".").Replace(regexp.QuoteMeta(strings.TrimPrefix(p, "!"))) + "$"
		if ok, _ := regexp.MatchString("(?i)"+glob, name); ok {
			if negated {
				return false
			}
			matched = true
		}
	}
	return matched
}

func tilde(home, path string) string {
	if rest, ok := strings.CutPrefix(path, home+"/"); ok {
		return "~/" + rest
	}
	return path
}
