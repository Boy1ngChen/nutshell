package starter

import (
	"embed"
	"io/fs"
	"os"
	"path/filepath"
)

//go:embed files
var embedded embed.FS

// Files are the starter files, rooted at the setup folder.
var Files, _ = fs.Sub(embedded, "files")

// Write puts the starter files and an empty skills/ folder into dir, which
// must be empty, and returns every file and folder it created. go:embed
// drops empty folders, so skills/ is made here.
func Write(dir string) ([]string, error) {
	var created []string
	err := fs.WalkDir(Files, ".", func(path string, d fs.DirEntry, err error) error {
		target := filepath.Join(dir, path)
		switch {
		case err != nil || path == ".":
			return err
		case d.IsDir():
			created = append(created, target)
			return os.Mkdir(target, 0755)
		}
		data, err := fs.ReadFile(Files, path)
		if err != nil {
			return err
		}
		if err := os.WriteFile(target, data, 0644); err != nil {
			return err
		}
		created = append(created, target)
		return nil
	})
	if err != nil {
		return created, err
	}
	if err := os.Mkdir(dir+"/skills", 0755); err != nil {
		return created, err
	}
	return append(created, dir+"/skills"), nil
}
