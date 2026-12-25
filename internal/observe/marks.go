package observe

// Each create and update adds its own mark to the object, so that an answer shows which writes it
// includes. A mark is a field of the data. Nothing else of the data is written to a file.

import (
	"encoding/json"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strconv"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

var markForm = regexp.MustCompile(`^w[1-9][0-9]*$`)

// nextMark counts the writes of one object: w1 is its create. Only the steps of the run write,
// one at a time, so the map needs no lock.
func (c *Client) nextMark(name string) string {
	c.marks[name]++
	return "w" + strconv.Itoa(c.marks[name])
}

// createBody is a new ConfigMap that holds one mark.
func createBody(name, mark string) []byte {
	return []byte(`{"apiVersion":"v1","kind":"ConfigMap","metadata":{"name":` + strconv.Quote(name) +
		`},"data":{` + strconv.Quote(mark) + `:""}}`)
}

// updateBody is a merge patch: it adds one mark and leaves those of earlier writes. A replace
// would remove them, and then a lost write could not be told from a replaced one.
func updateBody(mark string) []byte {
	return []byte(`{"data":{` + strconv.Quote(mark) + `:""}}`)
}

// marksOf gives the marks of an object, sorted. Other objects of the namespace have data of their
// own, which is not looked at: they get no marks, which format 2 writes as [].
func marksOf(o object) ([]string, error) {
	if o.Metadata.Name != Keep && o.Metadata.Name != Ghost {
		return []string{}, nil
	}
	marks := append([]string{}, slices.Sorted(maps.Keys(o.Data))...)
	// The field is not named in the error: errors go into the file, and data does not.
	if slices.ContainsFunc(marks, func(m string) bool { return !markForm.MatchString(m) }) {
		return nil, errors.New(o.Metadata.Name + " has a field in its data that is no mark")
	}
	return marks, nil
}

// checkEvent refuses a change to one of our objects with data that is not ours. The line of an
// event has no marks, so nothing else would show it.
func checkEvent(raw []byte) error {
	var event struct {
		Object object `json:"object"`
	}
	if err := json.Unmarshal(raw, &event); err != nil {
		return err
	}
	_, err := marksOf(event.Object)
	return err
}

// appendObject adds what an answer showed of one object.
func appendObject(objects record.Objects, o object) (record.Objects, error) {
	if o.Metadata.Name == "" || o.Metadata.ResourceVersion == "" {
		return nil, errors.New("an object in the answer has no name or no version")
	}
	marks, err := marksOf(o)
	if err != nil {
		return nil, err
	}
	return append(objects, record.Object{Name: o.Metadata.Name, Version: o.Metadata.ResourceVersion, Marks: marks}), nil
}
