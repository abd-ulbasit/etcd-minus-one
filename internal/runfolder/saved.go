package runfolder

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/abd-ulbasit/etcd-minus-one/internal/storejudge"
)

// readSaved runs etcd's validators again on what run A saved. storejudge reads plain files only,
// so a copy with every .gz unpacked is judged.
func (f *Folder) readSaved(dir string) {
	plain, err := os.MkdirTemp("", "verdict-saved-")
	if err != nil {
		f.Fail("a/saved: %v", err)
		return
	}
	defer os.RemoveAll(plain)
	if err := unpack(dir, plain); err != nil {
		f.Fail("a/saved: %v", err)
		return
	}
	saved, err := storejudge.Load(plain)
	// Of another run: only its ID is kept, for Read to refuse.
	if err == nil && saved.ID == f.ID {
		f.Saved, err = storejudge.JudgeSaved(plain)
	}
	if err != nil {
		// The copy is gone when this is read. The folder of the run is what can be looked at.
		f.Fail("a/saved: %s", strings.ReplaceAll(err.Error(), plain, dir))
		return
	}
	f.ids = append(f.ids, From{"a/saved", saved.ID})
	f.Commits = append(f.Commits, From{"a/saved", saved.Commit})
}

// unpack copies the files of from into to, without their .gz.
func unpack(from, to string) error {
	return filepath.WalkDir(from, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		name, err := filepath.Rel(from, strings.TrimSuffix(path, ".gz"))
		if err != nil {
			return err
		}
		// This also refuses a file that is there twice.
		in, err := Open(filepath.Join(from, name))
		if err != nil {
			return err
		}
		defer in.Close()
		data, err := io.ReadAll(in)
		if err != nil {
			return err
		}
		out := filepath.Join(to, name)
		if err := os.MkdirAll(filepath.Dir(out), 0o700); err != nil {
			return err
		}
		return os.WriteFile(out, data, 0o600)
	})
}
