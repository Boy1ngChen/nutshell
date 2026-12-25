package cfgfile

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
)

// JSON is edited in place: the value of one top-level key is replaced byte
// range for byte range, or the key is added after the last one, so every
// other byte of the file, key order and layout included, stays as it was.

// JSONGet returns the value of the top-level key of the object in content.
func JSONGet(content []byte, key string) (json.RawMessage, bool, error) {
	members, _, _, err := jsonMembers(content)
	if err != nil {
		return nil, false, err
	}
	for _, m := range members {
		if m.key == key {
			return json.RawMessage(content[m.start:m.end]), true, nil
		}
	}
	return nil, false, nil
}

// JSONSet returns content with the top-level key set to value, indented like
// the member before it. Empty content becomes an object holding only the key.
func JSONSet(content []byte, key string, value json.RawMessage) ([]byte, error) {
	if len(bytes.TrimSpace(content)) == 0 {
		content = []byte("{}\n")
	}
	members, open, closing, err := jsonMembers(content)
	if err != nil {
		return nil, err
	}
	indent := "  "
	if len(members) > 0 {
		indent = lineIndent(content, members[len(members)-1].start)
	}
	var encoded bytes.Buffer
	if indent == "" {
		err = json.Compact(&encoded, value)
	} else {
		err = json.Indent(&encoded, value, indent, indent)
	}
	if err != nil {
		return nil, err
	}
	for _, m := range members {
		if m.key == key {
			return splice(content, m.start, m.end, encoded.String()), nil
		}
	}
	name, _ := json.Marshal(key)
	if len(members) == 0 {
		return splice(content, open, closing, "\n"+indent+string(name)+": "+encoded.String()+"\n"), nil
	}
	newline := "\n"
	if indent == "" {
		newline = ""
	}
	last := members[len(members)-1].end
	return splice(content, last, last, ","+newline+indent+string(name)+": "+encoded.String()), nil
}

type member struct {
	key        string
	start, end int
}

// jsonMembers returns the top-level members of the object in content with
// the byte range of each value, the offset just after "{" and the offset of
// the closing "}".
func jsonMembers(content []byte) ([]member, int, int, error) {
	dec := json.NewDecoder(bytes.NewReader(content))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, 0, 0, errors.New("not a JSON object")
	}
	open := int(dec.InputOffset())
	var members []member
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, 0, 0, err
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, 0, 0, err
		}
		end := int(dec.InputOffset())
		members = append(members, member{t.(string), end - len(raw), end})
	}
	if t, err := dec.Token(); err != nil || t != json.Delim('}') {
		return nil, 0, 0, errors.New("not a JSON object")
	}
	closing := int(dec.InputOffset()) - 1
	if _, err := dec.Token(); err != io.EOF {
		return nil, 0, 0, errors.New("something follows the JSON object")
	}
	return members, open, closing, nil
}

// lineIndent is the blank space that opens the line holding offset.
func lineIndent(content []byte, offset int) string {
	line := content[bytes.LastIndexByte(content[:offset], '\n')+1 : offset]
	return string(line[:len(line)-len(strings.TrimLeft(string(line), " \t"))])
}

func splice(content []byte, start, end int, text string) []byte {
	return append(append(append([]byte{}, content[:start]...), text...), content[end:]...)
}
