package manifest

import (
	"encoding/json"
	"errors"
	"os"
	"slices"

	"github.com/Boy1ngChen/nutshell/internal/register"
)

type doneFile struct {
	Done []string `json:"done"`
}

// Done reads the ids of manual pending entries the agent marked done.
func Done() ([]string, error) {
	file, err := register.StateFile("done.json")
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return []string{}, nil
	}
	var d doneFile
	if err == nil && json.Unmarshal(data, &d) != nil {
		err = errors.New(file + " is not {\"done\": [...]}")
	}
	return d.Done, err
}

// MarkDone records id as done and reports whether it was new.
func MarkDone(id string) (bool, error) {
	done, err := Done()
	if err != nil || slices.Contains(done, id) {
		return false, err
	}
	file, err := register.StateFile("done.json")
	if err != nil {
		return false, err
	}
	return true, register.SaveJSON(file, doneFile{append(done, id)})
}
