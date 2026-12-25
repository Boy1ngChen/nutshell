package runner

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Boy1ngChen/nutshell/internal/card"
	"github.com/Boy1ngChen/nutshell/internal/register"
)

// Entry is one line of log.jsonl. Args holds only the shape of the arguments.
type Entry struct {
	Time    string          `json:"time"`
	Tool    string          `json:"tool"`
	Command string          `json:"command"`
	Args    []string        `json:"args"`
	Exit    int             `json:"exit"`
	Changes json.RawMessage `json:"changes"`
}

var (
	ErrNoCommand = errors.New("the tool's card declares no such command; run nutshell tools to read it")
	ErrOutput    = errors.New("the tool did not print one JSON object")
	ErrLog       = errors.New("log.jsonl cannot be written")
)

var flagName = regexp.MustCompile(`^--?[a-z][a-z0-9-]*$`)

// Shape keeps flag names and writes every value as "…" (a setting value, a
// path, a URL). The first positional arguments, a flag-shaped argument after
// "--", and one right after a flag-shaped argument given without "=" (it may
// be that flag's value, even when that flag was itself masked) are written as
// "…". Any other argument that looks like a flag name is kept as written.
func Shape(args []string, positional int) []string {
	shape := []string{}
	ended, mayBeValue := false, false
	for i, arg := range args {
		name, _, assigned := strings.Cut(arg, "=")
		shaped := !ended && flagName.MatchString(name)
		flag := i >= positional && !mayBeValue && shaped
		if flag {
			shape = append(shape, name)
		} else {
			shape = append(shape, "…")
		}
		ended = ended || arg == "--"
		mayBeValue = shaped && !assigned
	}
	return shape
}

// Log is log.jsonl, opened before a write runs, so a log that cannot be
// written stops the command instead of losing its line.
type Log struct{ file *os.File }

func OpenLog() (*Log, error) {
	path, err := register.StateFile("log.jsonl")
	if err == nil {
		dir, _ := filepath.Split(path)
		err = os.MkdirAll(dir, 0700)
	}
	var file *os.File
	if err == nil {
		file, err = os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0600)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrLog, err)
	}
	return &Log{file}, nil
}

// Append writes one line for a command: the tool, the command's literal
// words, the Shape of the other arguments, the exit code and the changes the
// outcome reported. It closes the log.
func (l *Log) Append(tool string, words, shape []string, exit int, changes json.RawMessage) error {
	if len(changes) == 0 || string(changes) == "null" {
		changes = json.RawMessage("[]")
	}
	line, err := json.Marshal(Entry{time.Now().UTC().Format(time.RFC3339), tool, strings.Join(words, " "), shape, exit, changes})
	if err == nil {
		_, err = l.file.Write(append(line, '\n'))
	}
	if closeErr := l.file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("%w: %v", ErrLog, err)
	}
	return nil
}

// Recent returns the last n entries, oldest first.
func Recent(n int) ([]Entry, error) {
	path, err := register.StateFile("log.jsonl")
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return []Entry{}, nil
	}
	if err != nil {
		return nil, err
	}
	lines := bytes.Split(bytes.TrimSuffix(data, []byte("\n")), []byte("\n"))
	if len(data) == 0 {
		lines = nil
	}
	entries := []Entry{}
	for _, line := range lines[max(0, len(lines)-n):] {
		var e Entry
		if err := json.Unmarshal(line, &e); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		entries = append(entries, e)
	}
	return entries, nil
}

// Match finds the card command whose words begin args, the longest one, so
// `apply --dry-run` can be a read while `apply` writes.
func Match(c card.Card, args []string) (card.Command, bool) {
	var found card.Command
	ok := false
	for _, cmd := range c.Commands {
		if len(cmd.Args) <= len(args) && slices.Equal(cmd.Args, args[:len(cmd.Args)]) && (!ok || len(cmd.Args) > len(found.Args)) {
			found, ok = cmd, true
		}
	}
	return found, ok
}

// Run calls one declared command of the tool at path with stdin passed on,
// and returns its output (one JSON object) and exit code. A write or delete
// is logged, also when it fails.
func Run(path string, c card.Card, args []string, stdin io.Reader) ([]byte, int, error) {
	cmd, ok := Match(c, args)
	if !ok {
		return nil, 1, ErrNoCommand
	}
	var log *Log
	if cmd.Effect != "read" {
		var err error
		if log, err = OpenLog(); err != nil {
			return nil, 1, err
		}
	}
	var out bytes.Buffer
	tool := exec.Command(path, args...)
	// stderr goes through a pipe too, so a background child that keeps either
	// one open holds the outcome for at most WaitDelay.
	tool.Stdin, tool.Stdout, tool.Stderr = stdin, &out, struct{ io.Writer }{os.Stderr}
	tool.WaitDelay = time.Second
	// A tool that ran is logged, whatever Run reports (an exit code, a child
	// holding a pipe, stderr that could not be copied).
	if err := tool.Run(); err != nil && tool.ProcessState == nil {
		if log != nil {
			log.file.Close()
		}
		return nil, 1, err
	}
	exit := tool.ProcessState.ExitCode()
	if exit < 0 {
		exit = 1
	}
	var outcome map[string]json.RawMessage
	decoder := json.NewDecoder(bytes.NewReader(out.Bytes()))
	valid := utf8.Valid(out.Bytes()) && decoder.Decode(&outcome) == nil && outcome != nil && decoder.Decode(&struct{}{}) == io.EOF
	if !valid {
		outcome = nil
	}
	if log != nil {
		if err := log.Append(c.Name, cmd.Args, Shape(args[len(cmd.Args):], 0), exit, outcome["changes"]); err != nil {
			return nil, 1, err
		}
	}
	if !valid {
		return nil, 1, ErrOutput
	}
	return out.Bytes(), exit, nil
}
