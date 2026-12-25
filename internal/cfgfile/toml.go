package cfgfile

import (
	"bytes"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// TOML is edited line by line because the standard library has no TOML
// parser and a full one would drop comments on rewrite. A key is read and
// written at the top level (the lines before the first table header) or in
// one table (the lines after its header, up to the next header). A key line
// may be indented and its key quoted; its value must be a string, an integer
// or a boolean on that one line, optionally followed by a comment.
// Everything else in the file, comments included, is kept byte for byte.
// Other values may span lines; their lines are skipped. Limits: a key whose
// own value spans lines or is an array, inline table, float or date cannot
// be read or written; a dotted key (a.b = 1) is not recognised as a; a table
// is found only by a header written as [table], spacing as given, not one
// defined by a dotted key or an inline table.

// TOMLGet returns the value of the top-level key in content: a string, an
// int64 or a bool.
func TOMLGet(content []byte, key string) (value any, found bool, err error) {
	return TOMLGetIn(content, "", key)
}

// TOMLGetIn returns the value of key in the table whose header is
// [table], or at the top level when table is empty.
func TOMLGetIn(content []byte, table, key string) (value any, found bool, err error) {
	line, start, _, _, err := tomlFind(content, table, key)
	if err != nil || line < 0 {
		return nil, false, err
	}
	value, _, err = tomlValue(tomlLines(content)[line][start:])
	return value, err == nil, err
}

// TOMLSet returns content with the top-level key set to value, a string, an
// int64 or a bool. A key that is there keeps its line, spelling and comment;
// a new key is written as the first line.
func TOMLSet(content []byte, key string, value any) ([]byte, error) {
	return TOMLSetIn(content, "", key, value)
}

// TOMLSetIn is TOMLSet for key in the table whose header is [table]: a new
// key is written right after the header, and a missing table is added at
// the end of the file.
func TOMLSetIn(content []byte, table, key string, value any) ([]byte, error) {
	encoded, err := tomlEncode(value)
	if err != nil {
		return nil, err
	}
	line, start, end, header, err := tomlFind(content, table, key)
	if err != nil {
		return nil, err
	}
	lines := tomlLines(content)
	switch {
	case line >= 0:
		lines[line] = lines[line][:start] + encoded + lines[line][end:]
	case table == "":
		return append([]byte(key+" = "+encoded+"\n"), content...), nil
	case header >= 0:
		if !strings.HasSuffix(lines[header], "\n") {
			lines[header] += "\n"
		}
		lines[header] += key + " = " + encoded + "\n"
	default:
		text := string(content)
		if text != "" && !strings.HasSuffix(text, "\n") {
			text += "\n"
		}
		if text != "" {
			text += "\n"
		}
		return []byte(text + "[" + table + "]\n" + key + " = " + encoded + "\n"), nil
	}
	return []byte(strings.Join(lines, "")), nil
}

// tomlLines splits content into lines that keep their line endings.
func tomlLines(content []byte) []string {
	return strings.SplitAfter(string(content), "\n")
}

// tomlFind returns the line of key in table (the top level when table is
// empty) and where its value starts and ends in that line, or line -1, and
// the line of the table's header, or -1. Lines inside a multi-line string or
// a multi-line array or inline table belong to the value above them and are
// skipped, so text in them is never taken for a key or a table header.
func tomlFind(content []byte, table, key string) (line, start, end, header int, err error) {
	if !utf8.Valid(content) {
		return -1, 0, 0, -1, errors.New("not UTF-8")
	}
	var open tomlOpen
	current, header := "", -1
	for i, l := range tomlLines(content) {
		if open.delim != "" || open.depth > 0 {
			open.scan(l)
			continue
		}
		trimmed := strings.TrimLeft(l, " \t")
		if strings.HasPrefix(trimmed, "[") {
			if current = tomlHeader(trimmed); table != "" && current == "["+table+"]" {
				header = i
			}
			continue
		}
		if current != "" && current != "["+table+"]" || current == "" && table != "" {
			open.scan(l)
			continue
		}
		for _, spelling := range []string{key, `"` + key + `"`, "'" + key + "'"} {
			rest, ok := strings.CutPrefix(trimmed, spelling)
			if !ok {
				continue
			}
			rest = strings.TrimLeft(rest, " \t")
			if !strings.HasPrefix(rest, "=") {
				continue
			}
			valueAt := len(l) - len(strings.TrimLeft(rest[1:], " \t"))
			_, n, err := tomlValue(l[valueAt:])
			if err != nil {
				return -1, 0, 0, header, fmt.Errorf("%s: %w", key, err)
			}
			return i, valueAt, valueAt + n, header, nil
		}
		open.scan(l)
	}
	return -1, 0, 0, header, nil
}

// tomlHeader is a table header line without its comment and the space
// around it.
func tomlHeader(line string) string {
	var quote byte
	for i := 0; i < len(line); i++ {
		switch c := line[i]; {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '#':
			return strings.TrimSpace(line[:i])
		}
	}
	return strings.TrimSpace(line)
}

// tomlOpen is what is still open at the end of a line: a multi-line string
// with its delimiter, and how deep inside arrays and inline tables.
type tomlOpen struct {
	delim string
	depth int
}

// scan moves o past line, skipping strings and comments.
func (o *tomlOpen) scan(line string) {
	for i := 0; i < len(line); i++ {
		if o.delim != "" {
			if strings.HasPrefix(line[i:], o.delim) {
				// Up to two quotes before the closing three belong to the
				// string: """say "hi"""" ends after the last four.
				n := len(o.delim)
				for n < 5 && i+n < len(line) && line[i+n] == o.delim[0] {
					n++
				}
				i += n - 1
				o.delim = ""
			} else if o.delim == `"""` && line[i] == '\\' {
				i++
			}
			continue
		}
		switch c := line[i]; {
		case strings.HasPrefix(line[i:], `"""`), strings.HasPrefix(line[i:], "'''"):
			o.delim = line[i : i+3]
			i += 2
		case c == '"' || c == '\'':
			for i++; i < len(line) && line[i] != c && line[i] != '\n'; i++ {
				if c == '"' && line[i] == '\\' {
					i++
				}
			}
		case c == '#':
			return
		case c == '[' || c == '{':
			o.depth++
		case c == ']' || c == '}':
			o.depth--
		}
	}
}

// tomlValue reads the value at the start of s and returns it and its length;
// only spaces and a comment may follow it on the line.
func tomlValue(s string) (any, int, error) {
	var value any
	var n int
	switch {
	case strings.HasPrefix(s, `"""`), strings.HasPrefix(s, "'''"):
		return nil, 0, errors.New("a multi-line string cannot be edited")
	case strings.HasPrefix(s, `"`):
		i := 1
		for i < len(s) && s[i] != '"' && s[i] != '\n' {
			if s[i] == '\\' {
				i++
			}
			i++
		}
		if i >= len(s) || s[i] != '"' {
			return nil, 0, errors.New("an unterminated string")
		}
		text, err := strconv.Unquote(s[:i+1])
		if err != nil {
			return nil, 0, errors.New("a string with an unknown escape")
		}
		value, n = text, i+1
	case strings.HasPrefix(s, "'"):
		i := strings.IndexAny(s[1:], "'\n")
		if i < 0 || s[1+i] != '\'' {
			return nil, 0, errors.New("an unterminated string")
		}
		value, n = s[1:1+i], i+2
	default:
		n = strings.IndexAny(s, " \t\r\n#")
		if n < 0 {
			n = len(s)
		}
		token := s[:n]
		if token == "true" || token == "false" {
			value = token == "true"
		} else if i, err := strconv.ParseInt(token, 0, 64); err == nil {
			value = i
		} else {
			return nil, 0, fmt.Errorf("%q is not a string, an integer or a boolean", token)
		}
	}
	rest := strings.TrimLeft(s[n:], " \t")
	if rest != "" && rest[0] != '#' && rest[0] != '\n' && !strings.HasPrefix(rest, "\r\n") {
		return nil, 0, errors.New("something follows the value on its line")
	}
	return value, n, nil
}

func tomlEncode(value any) (string, error) {
	switch v := value.(type) {
	case bool:
		return strconv.FormatBool(v), nil
	case int64:
		return strconv.FormatInt(v, 10), nil
	case string:
		var b bytes.Buffer
		b.WriteByte('"')
		for _, r := range v {
			switch {
			case r == '"' || r == '\\':
				b.WriteByte('\\')
				b.WriteRune(r)
			case r == '\n':
				b.WriteString(`\n`)
			case r == '\t':
				b.WriteString(`\t`)
			case r < 0x20 || r == 0x7f:
				fmt.Fprintf(&b, `\u%04X`, r)
			default:
				b.WriteRune(r)
			}
		}
		b.WriteByte('"')
		return b.String(), nil
	}
	return "", fmt.Errorf("%v is not a string, an integer or a boolean", value)
}
