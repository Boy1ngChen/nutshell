package card

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

type cacheEntry struct {
	Size  int64
	Mtime int64
	Card  Card
}

func cachePath(path string) string {
	state := os.Getenv("XDG_STATE_HOME")
	if !filepath.IsAbs(state) {
		home := os.Getenv("HOME")
		if !filepath.IsAbs(home) {
			return ""
		}
		state = home + "/.local/state"
	}
	dir, file := filepath.Split(path)
	if !filepath.IsAbs(dir) {
		cwd, err := os.Getwd()
		if err != nil {
			return ""
		}
		dir = cwd + "/" + dir
	}
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return ""
	}
	key := sha256.Sum256([]byte(filepath.Join(dir, file)))
	return fmt.Sprintf("%s/nutshell/cache/%x.json", state, key)
}

func cachedDescribe(path, name string, info os.FileInfo) Card {
	file := cachePath(path)
	if file == "" {
		return describe(path, name)
	}
	var entry cacheEntry
	size, mtime := info.Size(), info.ModTime().UnixNano()
	if data, err := os.ReadFile(file); err == nil && json.Unmarshal(data, &entry) == nil &&
		entry.Size == size && entry.Mtime == mtime && entry.Card.valid(name) {
		return entry.Card
	}
	c := describe(path, name)
	if c.Error == "" {
		cacheEntry{size, mtime, c}.save(file)
	}
	return c
}

func (entry cacheEntry) save(file string) {
	dir, _ := filepath.Split(file)
	if os.MkdirAll(dir, 0700) != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, "card-*")
	if err != nil {
		return
	}
	defer os.Remove(tmp.Name())
	err = json.NewEncoder(tmp).Encode(entry)
	if tmp.Close() == nil && err == nil {
		os.Rename(tmp.Name(), file)
	}
}
