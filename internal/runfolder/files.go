package runfolder

// Opening the files of a folder, each of which may be plain or zipped.

import (
	"compress/gzip"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// readLines reads one of the files of package record and notes who it says it is.
func readLines[T any](f *Folder, dir, name, part string, read func(string) (T, error), run func(T) record.Run) T {
	path, err := plainOrZipped(filepath.Join(dir, name))
	var content T
	if err == nil {
		content, err = read(path)
	}
	if err != nil {
		f.Fail("%s: %v", name, err)
		return content
	}
	header := run(content)
	if header.Part != part {
		f.Fail("%s: it is of part %s, not of part %s", name, header.Part, part)
	}
	f.ids = append(f.ids, From{name, header.ID})
	f.Commits = append(f.Commits, From{name, header.Commit})
	return content
}

// plainOrZipped finds path or path.gz. With both we could not say which one is the run.
func plainOrZipped(path string) (string, error) {
	var found []string
	for _, p := range []string{path, path + ".gz"} {
		_, err := os.Stat(p)
		if err == nil {
			found = append(found, p)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
	}
	switch len(found) {
	case 0:
		return "", errors.New("the file is missing, plain and as .gz")
	case 2:
		return "", errors.New("the file is there both plain and as .gz")
	}
	return found[0], nil
}

// Open opens path or path.gz as plain text. Closing closes the file.
func Open(path string) (io.ReadCloser, error) {
	path, err := plainOrZipped(path)
	if err != nil {
		return nil, err
	}
	file, err := os.Open(path)
	if err != nil || !strings.HasSuffix(path, ".gz") {
		return file, err
	}
	unzipped, err := gzip.NewReader(file)
	if err != nil {
		return nil, errors.Join(err, file.Close())
	}
	return struct {
		io.Reader
		io.Closer
	}{unzipped, file}, nil
}
