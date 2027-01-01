package kinds

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
)

// The three files that are written about a run on a store: store.json by the lab script, kill.json and
// filler.json by cmd/judge. Each reader takes the text of the file and accepts exactly its fields: a
// file that says more, less or something twice is not understood, and a run must not be judged on a
// guess.

// The ways a store ends, and what kill.json may say was killed.
const (
	Asked  = "asked"  // the script stopped it
	Itself = "itself" // it ended and nobody asked
	Memory = "memory" // it was ended for lack of memory

	KilledStore    = "store"
	KilledDatabase = "database"
)

// StoreFile is store.json.
type StoreFile struct {
	Version string `json:"version"` // the line of kine --version or etcd --version with it
	SHA256  string `json:"sha256"`  // of the program that ran
	Ended   string `json:"ended"`   // Asked, Itself or Memory
}

// KillFile is kill.json. Start and End are nanoseconds since the clients of the run began, the clock
// that etcd's client writes into clients/: only so can a write be said to be before the kill.
type KillFile struct {
	What  string `json:"what"` // KilledStore or KilledDatabase
	Start int64  `json:"start"`
	End   int64  `json:"end"`
	// The start time of the process before and after, as text. Only a difference counts.
	StartedBefore string `json:"started_before"`
	StartedAfter  string `json:"started_after"`
}

// FillerFile is filler.json: the row that was put into the table for the lost create. Start and End
// are on the same clock as those of kill.json.
type FillerFile struct {
	N     int64 `json:"n"` // the number of the row
	Start int64 `json:"start"`
	End   int64 `json:"end"`
}

// ReadStore reads store.json.
func ReadStore(data []byte) (StoreFile, error) {
	var s StoreFile
	if err := decode(data, &s, "version", "sha256", "ended"); err != nil {
		return StoreFile{}, fmt.Errorf("reading store.json: %w", err)
	}
	switch {
	// For etcd this line is all there is to compare. The caller asks NamesVersion about it: this
	// reader does not know which version was asked for.
	case strings.TrimSpace(s.Version) == "" || strings.ContainsAny(s.Version, "\r\n"):
		return StoreFile{}, fmt.Errorf("reading store.json: the version %q is not one line", s.Version)
	// A sha256 is 32 bytes, printed by sha256sum as 64 small hex digits.
	case len(s.SHA256) != 64 || strings.Trim(s.SHA256, "0123456789abcdef") != "":
		return StoreFile{}, fmt.Errorf("reading store.json: %q is not a sha256", s.SHA256)
	case !slices.Contains([]string{Asked, Itself, Memory}, s.Ended):
		return StoreFile{}, fmt.Errorf("reading store.json: ended %q", s.Ended)
	}
	return s, nil
}

// ReadKill reads kill.json, and refuses one that does not show a new process.
func ReadKill(data []byte) (KillFile, error) {
	var k KillFile
	err := decode(data, &k, "what", "start", "end", "started_before", "started_after")
	if err == nil {
		err = checkTimes(k.Start, k.End)
	}
	switch {
	case err != nil:
		return KillFile{}, fmt.Errorf("reading kill.json: %w", err)
	case k.What != KilledStore && k.What != KilledDatabase:
		return KillFile{}, fmt.Errorf("reading kill.json: what %q", k.What)
	case k.StartedBefore == "" || k.StartedAfter == "":
		return KillFile{}, errors.New("reading kill.json: no start time of the process")
	case k.StartedBefore == k.StartedAfter:
		return KillFile{}, fmt.Errorf("reading kill.json: the process that started at %q was not killed",
			k.StartedBefore)
	}
	return k, nil
}

// ReadFiller reads filler.json.
func ReadFiller(data []byte) (FillerFile, error) {
	var f FillerFile
	err := decode(data, &f, "n", "start", "end")
	if err == nil {
		err = checkTimes(f.Start, f.End)
	}
	switch {
	case err != nil:
		return FillerFile{}, fmt.Errorf("reading filler.json: %w", err)
	case f.N < 1: // a row of the table has a number of 1 or more
		return FillerFile{}, fmt.Errorf("reading filler.json: n is %d", f.N)
	}
	return f, nil
}

// checkTimes refuses times that cannot be: both are after the clients began, and the end is after the
// start.
func checkTimes(start, end int64) error {
	if start <= 0 {
		return fmt.Errorf("the start %d is not a time", start)
	}
	if end <= start {
		return fmt.Errorf("the end %d is not after the start %d", end, start)
	}
	return nil
}

// decode decodes one JSON object into the struct into points to. It must have the fields of names,
// each once, none null, and no other. encoding/json alone is too forgiving for a judge: a missing
// field reads as zero, "N" fills the field "n", and of a field given twice the last one wins.
func decode(data []byte, into any, names ...string) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	if start, err := decoder.Token(); err != nil || start != json.Delim('{') {
		return errors.New("not an object")
	}
	var found []string
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return broken("field name", err)
		}
		name := fmt.Sprint(token)
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return broken(fmt.Sprintf("value in field %q", name), err)
		}
		switch {
		case !slices.Contains(names, name):
			return fmt.Errorf("unknown field %q", name)
		case slices.Contains(found, name):
			return fmt.Errorf("field %q twice", name)
		case string(value) == "null":
			return fmt.Errorf("field %q is null", name)
		}
		found = append(found, name)
	}
	if _, err := decoder.Token(); err != nil {
		return broken("end of the object", err)
	}
	if _, err := decoder.Token(); err != io.EOF {
		return errors.New("something after the object")
	}
	for _, name := range names {
		if !slices.Contains(found, name) {
			return fmt.Errorf("missing field %q", name)
		}
	}
	return json.Unmarshal(data, into)
}

// broken says what is wrong with a text that is not JSON. It does not hand on io.EOF: a caller could
// take that for the good end of a file.
func broken(where string, err error) error {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return fmt.Errorf("the file ends in the object, at the %s", where)
	}
	return fmt.Errorf("bad %s: %v", where, err)
}
