package agree

// One run is one folder:
//
//	want.json  a/minus.jsonl  a/saved/  b/minus.jsonl  b/observation.jsonl
//	b/metrics.jsonl  b/apiserver-1.log  b/apiserver-2.log
//
// Every file under a/ and b/ may be NAME.gz instead. The first line of each log of the API server
// is "run ID", which the lab script writes before it starts the server. No later line is one.

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/storejudge"
)

// files is what a folder holds. A part that could not be read is left empty, and said in problems.
type files struct {
	dir         string
	deletedAt   int64 // when the delete of ghost was asked for
	row         Row
	variant     fired.Variant
	id          string
	logA, logB  record.Log
	observation record.Observation
	metrics     record.Metrics
	saved       storejudge.Result
	flagB       *fired.Report // of run B, nil when package fired refused it or was not asked
	ids         []from        // the run ID each file carries
	commits     []from
	problems    []string
}

// from is a value and the file it was read from.
type from struct{ file, value string }

func (f *files) fail(format string, args ...any) {
	f.problems = append(f.problems, fmt.Sprintf(format, args...))
}

// readFolder reads everything, also after a failure, so that all reasons are told at once.
func readFolder(dir string) *files {
	f := &files{dir: dir}
	f.readWant(filepath.Join(dir, "want.json"))
	f.logA = readLines(f, dir, "a/minus.jsonl", record.PartA, record.ReadLog, func(l record.Log) record.Run { return l.Run })
	f.logB = readLines(f, dir, "b/minus.jsonl", record.PartB, record.ReadLog, func(l record.Log) record.Run { return l.Run })
	f.observation = readLines(f, dir, "b/observation.jsonl", record.PartB, record.ReadObservation,
		func(o record.Observation) record.Run { return o.Run })
	f.metrics = readLines(f, dir, "b/metrics.jsonl", record.PartB, record.ReadMetrics,
		func(m record.Metrics) record.Run { return m.Run })
	f.readSaved(filepath.Join(dir, "a", "saved"))
	for _, name := range []string{"b/apiserver-1.log", "b/apiserver-2.log"} {
		id, err := readServerLog(filepath.Join(dir, name))
		if err != nil {
			f.fail("%s: %v", name, err)
			continue
		}
		f.ids = append(f.ids, from{name, id})
	}
	for _, id := range f.ids {
		if f.id != "" && id.value != f.id {
			f.fail("run IDs differ: want.json has %q, %s has %q", f.id, id.file, id.value)
		}
	}
	return f
}

func (f *files) readWant(path string) {
	var want struct {
		Row     int           `json:"row"`
		Variant fired.Variant `json:"variant"`
		Run     string        `json:"run"`
	}
	var names []string
	data, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(data, &want)
	}
	if err == nil {
		names, err = fieldNames(data)
	}
	if err != nil {
		f.fail("want.json: %v", err)
		return
	}
	for i, name := range names {
		// encoding/json lets the last one win, so a script could say two things.
		if slices.Contains(names[:i], name) {
			f.fail("want.json: field %q twice", name)
		}
		if name != "row" && name != "variant" && name != "run" {
			f.fail("want.json: unknown field %q", name)
		}
	}
	i := slices.IndexFunc(rows, func(r Row) bool { return r.Number == want.Row })
	if i < 0 {
		f.fail("want.json: unknown row %d", want.Row)
	} else {
		f.row = rows[i]
	}
	if !slices.Contains([]fired.Variant{fired.Break, fired.Twin, fired.Clean}, want.Variant) {
		f.fail("want.json: unknown variant %q", want.Variant)
	}
	if want.Run == "" {
		f.fail("want.json: no run ID")
	}
	f.variant, f.id = want.Variant, want.Run
}

// fieldNames lists the fields of a JSON object as they are written, one that is there twice, twice.
// data must be valid JSON.
func fieldNames(data []byte) ([]string, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	if start, err := decoder.Token(); err != nil || start != json.Delim('{') {
		return nil, errors.New("not an object")
	}
	var names []string
	for decoder.More() {
		name, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, err
		}
		names = append(names, fmt.Sprint(name))
	}
	return names, nil
}

// readLines reads one of the files of package record and notes who it says it is.
func readLines[T any](f *files, dir, name, part string, read func(string) (T, error), run func(T) record.Run) T {
	path, err := plainOrZipped(filepath.Join(dir, name))
	var content T
	if err == nil {
		content, err = read(path)
	}
	if err != nil {
		f.fail("%s: %v", name, err)
		return content
	}
	header := run(content)
	if header.Part != part {
		f.fail("%s: it is of part %s, not of part %s", name, header.Part, part)
	}
	f.ids = append(f.ids, from{name, header.ID})
	f.commits = append(f.commits, from{name, header.Commit})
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

// openPlainOrZipped opens path or path.gz as plain text. Closing closes the file.
func openPlainOrZipped(path string) (io.ReadCloser, error) {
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

// maxFirstLine is the most that is held of a log of the API server. Its lines can be very long.
const maxFirstLine = 256

// readServerLog returns the run ID on the first line of a log of the API server. It reads the
// rest too, to find a cut off .gz, and the log of another run behind this one. That other log is
// found only when it starts on a line of its own: after a last line without its end it is not.
func readServerLog(path string) (string, error) {
	log, err := openPlainOrZipped(path)
	if err != nil {
		return "", err
	}
	defer log.Close()
	input := bufio.NewReaderSize(log, maxFirstLine)
	// ReadSlice stops with ErrBufferFull instead of growing to hold a long line.
	line, err := input.ReadSlice('\n')
	switch {
	case err == io.EOF && len(line) == 0:
		return "", errors.New("the file is empty")
	case err != nil && err != io.EOF && !errors.Is(err, bufio.ErrBufferFull):
		return "", err
	}
	// Without its end the line may be too long, or the writing stopped in the middle of the ID.
	text, whole := strings.CutSuffix(string(line), "\n")
	id, found := strings.CutPrefix(text, "run ")
	if !whole || !found || id == "" {
		return "", fmt.Errorf("the first line is not \"run ID\" of at most %d bytes", maxFirstLine)
	}
	return id, refuseLaterRunLine(input)
}

// refuseLaterRunLine reads a log from its second line to its end. A line "run WORD" there is
// the start of another log, so the file would count the signals of two runs for one.
func refuseLaterRunLine(input *bufio.Reader) error {
	number, atStart := 2, true
	for {
		piece, err := input.ReadSlice('\n')
		full := errors.Is(err, bufio.ErrBufferFull)
		if err != nil && err != io.EOF && !full {
			return err
		}
		// A line that does not fit is too long to be an ID line, and so is each piece of it.
		if atStart && !full {
			text := strings.TrimSuffix(string(piece), "\n")
			if word, found := strings.CutPrefix(text, "run "); found && len(strings.Fields(word)) == 1 {
				return fmt.Errorf("line %d is %q, and only the first line may be a \"run ID\" line", number, text)
			}
		}
		if err == io.EOF {
			return nil
		}
		atStart = !full
		if atStart {
			number++
		}
	}
}
