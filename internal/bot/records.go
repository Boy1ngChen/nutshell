package bot

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"

	"github.com/Boy1ngChen/nutshell/internal/register"
)

// Records is orca.json: one record per moved thing. Apply here writes only
// a bot record's home, restored and archived; package orca writes the rest,
// each right after Orca confirms a creation.
type Records struct {
	file        string
	Bots        []Record           `json:"bots"`
	Chats       []ChatRecord       `json:"chats,omitempty"`
	Items       []ItemRecord       `json:"items,omitempty"`
	Automations []AutomationRecord `json:"automations,omitempty"`
}

// Record is one bot: the home orca apply restored it into, whether its
// memory, skills and tools were restored (after which the files are the
// bot's own), and, once Orca lists the bot, its ids, whether its agent was
// set and whether the closed-items archive was written.
type Record struct {
	Name     string `json:"name"`
	Home     string `json:"home"`
	Restored bool   `json:"restored"`
	OldID    string `json:"old_id,omitempty"`
	NewID    string `json:"new_id,omitempty"`
	AgentSet bool   `json:"agent_set,omitempty"`
	Archived bool   `json:"archived,omitempty"`
}

// ChatRecord is one chat of a bot, old id against new id.
type ChatRecord struct {
	Bot   string `json:"bot"`
	OldID string `json:"old_id"`
	NewID string `json:"new_id"`
}

// ItemRecord is one Item, old against new, with what is still to restore.
type ItemRecord struct {
	Bot           string `json:"bot"`
	OldUID        string `json:"old_uid"`
	OldNumber     int    `json:"old_number"`
	NewUID        string `json:"new_uid"`
	NewNumber     int    `json:"new_number"`
	StateRestored bool   `json:"state_restored"`
	LinksRestored bool   `json:"links_restored"`
}

// AutomationRecord is one automation, old id against new id.
type AutomationRecord struct {
	Bot        string `json:"bot"`
	OldID      string `json:"old_id"`
	NewID      string `json:"new_id"`
	WasEnabled bool   `json:"was_enabled"`
}

// LoadRecords reads orca.json; a missing file is no records.
func LoadRecords() (*Records, error) {
	file, err := register.StateFile("orca.json")
	if err != nil {
		return nil, err
	}
	r := &Records{file: file}
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return r, nil
	}
	if err == nil && json.Unmarshal(data, r) != nil {
		err = errors.New(file + ` is not {"bots": [...]}`)
	}
	return r, err
}

// Save writes orca.json.
func (r *Records) Save() error {
	return register.SaveJSON(r.file, r)
}
