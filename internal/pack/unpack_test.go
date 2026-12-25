// Layer 2 (tools): unpack's second read writes only what its first read
// checked. TestUnpackChanged: a package replaced between Read and Unpack,
// by one with an entry that climbs out of its part, with a file of other
// contents, or with a checked file missing, makes Unpack fail and leaves
// neither the part's place nor the climbing entry's target.
// Run go test ./internal/pack -run '^TestUnpackChanged$'.
package pack

import (
	"archive/tar"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
)

type file struct{ name, data string }

// writePackage writes a package holding files, in order.
func writePackage(t *testing.T, pkg string, files []file) {
	t.Helper()
	f, err := os.Create(pkg)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	w := tar.NewWriter(gz)
	for _, file := range files {
		w.WriteHeader(&tar.Header{Name: file.name, Typeflag: tar.TypeReg, Mode: 0644, Size: int64(len(file.data))})
		w.Write([]byte(file.data))
	}
	w.Close()
	gz.Close()
	f.Close()
}

func TestUnpackChanged(t *testing.T) {
	dir := t.TempDir()
	pkg, dest := dir+"/move.tar.gz", dir+"/root/local"
	manifest, ok := file{Top + "/nutshell.json", "{}"}, file{Top + "/sources/local/ok.md", "ok\n"}
	escaped := filepath.Join(dest, "../../../escaped") // beside dir
	for why, second := range map[string][]file{
		"an entry that climbs": {manifest, ok, {Top + "/sources/local/../../../escaped", "x"}},
		"other contents":       {manifest, {ok.name, "changed\n"}},
		"a missing file":       {manifest},
	} {
		writePackage(t, pkg, []file{manifest, ok})
		_, parts, err := Read(pkg)
		if err != nil {
			t.Fatal(err)
		}
		writePackage(t, pkg, second)
		if _, err := Unpack(pkg, []Placed{{Loaded: parts[1], Dest: dest}}, false); err == nil {
			t.Errorf("%s: no error", why)
		}
		for _, gone := range []string{dest, escaped} {
			if _, err := os.Lstat(gone); err == nil {
				t.Errorf("%s: %s exists", why, gone)
			}
		}
	}
}
