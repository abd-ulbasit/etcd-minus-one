// Package runfolder reads one run folder: want.json, the files under a/ and b/, plain or zipped,
// the run ID and the commit that each of them carries, and the logs of the API server.
//
// It exists so that what is on disk is read in one place, and package agree only judges what was
// read. If it were wrong, a missing or cut off file could pass for an empty one, the files of two
// runs could be taken for one run, and the verdict built on them would be about nothing.
package runfolder

// One run is one folder:
//
//	want.json  a/minus.jsonl  a/saved/  b/minus.jsonl  b/observation.jsonl
//	b/metrics.jsonl  b/apiserver-1.log  b/apiserver-2.log
//
// Every file under a/ and b/ may be NAME.gz instead. The first line of each log of the API server
// is "run ID", which the lab script writes before it starts the server. No later line is one.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/abd-ulbasit/etcd-minus-one/internal/fired"
	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
	"github.com/abd-ulbasit/etcd-minus-one/internal/rows"
	"github.com/abd-ulbasit/etcd-minus-one/internal/storejudge"
)

// Folder is what a folder holds. A part that could not be read is left empty, and said in Problems.
type Folder struct {
	Dir         string
	RowNumber   int // 0 when want.json does not name a known row
	Variant     fired.Variant
	ID          string
	LogA, LogB  record.Log
	Observation record.Observation
	Metrics     record.Metrics
	Saved       storejudge.Result
	Commits     []From
	Problems    []string
	ids         []From // the run ID each file carries
}

// From is a value and the file it was read from.
type From struct{ File, Value string }

// Fail notes one problem with the folder.
func (f *Folder) Fail(format string, args ...any) {
	f.Problems = append(f.Problems, fmt.Sprintf(format, args...))
}

// Read reads the run folder dir. known are the numbers of the rows that want.json may name.
// It reads everything, also after a failure, so that all reasons are told at once. Only what run A
// saved is left alone when the row is not known, the log of run A tells of another, or files are of
// two runs: judging it prints what etcd's validators found, and it may be of a row whose answers must
// not be shown.
func Read(dir string, known []int) *Folder {
	f := &Folder{Dir: dir}
	f.readWant(filepath.Join(dir, "want.json"), known)
	f.LogA = readLines(f, dir, "a/minus.jsonl", record.PartA, record.ReadLog, func(l record.Log) record.Run { return l.Run })
	f.LogB = readLines(f, dir, "b/minus.jsonl", record.PartB, record.ReadLog, func(l record.Log) record.Run { return l.Run })
	f.Observation = readLines(f, dir, "b/observation.jsonl", record.PartB, record.ReadObservation,
		func(o record.Observation) record.Run { return o.Run })
	f.Metrics = readLines(f, dir, "b/metrics.jsonl", record.PartB, record.ReadMetrics,
		func(m record.Metrics) record.Run { return m.Run })
	if f.RowNumber != 0 && f.isOneRun() && f.ranTheFlagOfTheRow() {
		f.readSaved(filepath.Join(dir, "a", "saved"))
	}
	f.readRest(dir)
	return f
}

// readRest reads the logs of the API server and holds the run ID of every file against want.json.
func (f *Folder) readRest(dir string) {
	for _, name := range []string{"b/apiserver-1.log", "b/apiserver-2.log"} {
		id, err := readServerLog(filepath.Join(dir, name))
		if err != nil {
			f.Fail("%s: %v", name, err)
			continue
		}
		f.ids = append(f.ids, From{name, id})
	}
	for _, id := range f.ids {
		if f.ID != "" && id.Value != f.ID {
			f.Fail("run IDs differ: want.json has %q, %s has %q", f.ID, id.File, id.Value)
		}
	}
}

// isOneRun says that every file read so far has the run ID of want.json. Read refuses the others.
func (f *Folder) isOneRun() bool {
	return !slices.ContainsFunc(f.ids, func(id From) bool { return id.Value != f.ID })
}

// ranTheFlagOfTheRow says that the log of run A was read and does not speak against the row of
// want.json: its flag is the row's, or the run is a clean one and has none. Row 7 has no flag, but
// its break and twin stop etcd, which no clean run does. A folder where it says no is refused by
// whoever checks the flag and the stops.
func (f *Folder) ranTheFlagOfTheRow() bool {
	setting := f.LogA.Run.Setting
	if setting == nil {
		return false
	}
	row, err := rows.ByNumber(f.RowNumber)
	clean := setting.Flag == "" && f.Variant == fired.Clean &&
		f.Observation.Run.ID != "" && len(f.Observation.Outages()) == 0
	return clean || (err == nil && setting.Flag == row.Flag)
}

// RowOf is the RowNumber that Read would give, read from want.json alone.
func RowOf(dir string, rows []int) int {
	f := &Folder{}
	f.readWant(filepath.Join(dir, "want.json"), rows)
	return f.RowNumber
}

// readWant reads want.json. A field that is not one of row, variant, run and extra is refused.
func (f *Folder) readWant(path string, known []int, extra ...string) {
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
		f.Fail("want.json: %v", err)
		return
	}
	saidRow := 0
	for i, name := range names {
		// encoding/json lets the last one win, so a script could say two things.
		if slices.Contains(names[:i], name) {
			f.Fail("want.json: field %q twice", name)
		}
		if name != "row" && name != "variant" && name != "run" && !slices.Contains(extra, name) {
			f.Fail("want.json: unknown field %q", name)
		}
		// encoding/json also takes "Row" for "row".
		if strings.EqualFold(name, "row") {
			saidRow++
		}
	}
	switch {
	case !slices.Contains(known, want.Row):
		f.Fail("want.json: unknown row %d", want.Row)
	case saidRow == 1: // said twice, there is no telling which row the folder is of
		f.RowNumber = want.Row
	}
	if !slices.Contains([]fired.Variant{fired.Break, fired.Twin, fired.Clean}, want.Variant) {
		f.Fail("want.json: unknown variant %q", want.Variant)
	}
	if want.Run == "" {
		f.Fail("want.json: no run ID")
	}
	f.Variant, f.ID = want.Variant, want.Run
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
