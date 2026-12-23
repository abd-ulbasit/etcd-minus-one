package record

import (
	"encoding/json"
	"fmt"
)

// The values of the fields of observation.jsonl.
const (
	OpCreate = "create"
	OpUpdate = "update"
	OpDelete = "delete"

	HowGet  = "get"
	HowList = "list"

	TypeOpen     = "OPEN"
	TypeAdded    = "ADDED"
	TypeModified = "MODIFIED"
	TypeDeleted  = "DELETED"
	TypeBookmark = "BOOKMARK"
	TypeError    = "ERROR"
	TypeClosed   = "CLOSED"
)

// Observation is observation.jsonl.
type Observation struct {
	Run   Run
	Lines []ObservationLine // in the order of the file
}

// ObservationLine is a Write, an Answer, a Watch or a Restart.
type ObservationLine interface {
	Line
	inObservation()
}

// Writes returns the write lines in the order of the file.
func (o Observation) Writes() []Write {
	var writes []Write
	for _, line := range o.Lines {
		if w, ok := line.(Write); ok {
			writes = append(writes, w)
		}
	}
	return writes
}

// Answers returns the answer lines in the order of the file.
func (o Observation) Answers() []Answer {
	var answers []Answer
	for _, line := range o.Lines {
		if a, ok := line.(Answer); ok {
			answers = append(answers, a)
		}
	}
	return answers
}

// Watches returns the watch lines in the order of the file.
func (o Observation) Watches() []Watch {
	var watches []Watch
	for _, line := range o.Lines {
		if w, ok := line.(Watch); ok {
			watches = append(watches, w)
		}
	}
	return watches
}

// Write is one change the client asked for.
type Write struct {
	Start   int64  `json:"start"`
	End     int64  `json:"end"`
	Op      string `json:"op"`
	Name    string `json:"name"`
	OK      bool   `json:"ok"`
	Version string `json:"version"` // "" when the API returned none
	Error   string `json:"error"`
}

// Answer is what one get or list showed.
type Answer struct {
	Start   int64   `json:"start"`
	End     int64   `json:"end"`
	Round   int     `json:"round"`
	How     string  `json:"how"`
	Name    string  `json:"name,omitempty"` // for a get only
	OK      bool    `json:"ok"`
	Objects Objects `json:"objects"`
	Error   string  `json:"error"`
}

// Object is one object as an answer showed it.
type Object struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// Objects is written as [] when there are none.
type Objects []Object

func (o Objects) MarshalJSON() ([]byte, error) {
	if o == nil {
		return []byte("[]"), nil
	}
	return json.Marshal([]Object(o))
}

// Watch is one thing that happened on a watch of the client.
type Watch struct {
	T       int64  `json:"t"`
	Watch   int    `json:"watch"` // 1, then 2 after the restart
	Type    string `json:"type"`
	Name    string `json:"name"`
	Version string `json:"version"`
	// Objects is the list an OPEN began from. It must be set for OPEN, if only to Objects{},
	// and nil for every other type.
	Objects Objects `json:"objects,omitzero"`
}

// Restart says when the API server was restarted and when it answered again.
type Restart struct {
	Start int64 `json:"start"`
	Ready int64 `json:"ready"`
}

func (Write) kind() string   { return "write" }
func (Answer) kind() string  { return "answer" }
func (Watch) kind() string   { return "watch" }
func (Restart) kind() string { return "restart" }

func (Write) inObservation()   {}
func (Answer) inObservation()  {}
func (Watch) inObservation()   {}
func (Restart) inObservation() {}

func (w *Write) UnmarshalJSON(data []byte) error {
	type plain Write
	_, err := strict(data, (*plain)(w), []string{"start", "end", "op", "name", "ok", "version", "error"})
	return err
}

func (a *Answer) UnmarshalJSON(data []byte) error {
	type plain Answer
	required := []string{"start", "end", "round", "how", "ok", "objects", "error"}
	_, err := strict(data, (*plain)(a), required, "name")
	return err
}

func (o *Object) UnmarshalJSON(data []byte) error {
	type plain Object
	_, err := strict(data, (*plain)(o), []string{"name", "version"})
	return err
}

func (w *Watch) UnmarshalJSON(data []byte) error {
	type plain Watch
	_, err := strict(data, (*plain)(w), []string{"t", "watch", "type", "name", "version"}, "objects")
	return err
}

func (r *Restart) UnmarshalJSON(data []byte) error {
	type plain Restart
	_, err := strict(data, (*plain)(r), []string{"start", "ready"})
	return err
}

func (w Write) check() error {
	return first(
		timeSet("start", w.Start), timeSet("end", w.End),
		oneOf("op", w.Op, OpCreate, OpUpdate, OpDelete),
		notEmpty("name", w.Name),
		utf8Text("version", w.Version))
}

func (a Answer) check() error {
	if a.Round < 0 {
		return fmt.Errorf("round %d is below 0", a.Round)
	}
	if (a.How == HowGet) != (a.Name != "") {
		return fmt.Errorf("a get has a name and a list has none: how %q, name %q", a.How, a.Name)
	}
	return first(
		timeSet("start", a.Start), timeSet("end", a.End),
		oneOf("how", a.How, HowGet, HowList),
		utf8Text("name", a.Name),
		a.Objects.check())
}

func (o Objects) check() error {
	for _, object := range o {
		if err := first(notEmpty("name", object.Name), notEmpty("version", object.Version)); err != nil {
			return fmt.Errorf("in an object: %w", err)
		}
	}
	return nil
}

func (w Watch) check() error {
	if (w.Type == TypeOpen) != (w.Objects != nil) {
		return fmt.Errorf("an OPEN has objects and no other type does: type %q", w.Type)
	}
	switch w.Type {
	case TypeAdded, TypeModified, TypeDeleted:
		if err := notEmpty("name", w.Name); err != nil {
			return err
		}
	}
	// Each of these names a state of the data. Without its version the line has a hole.
	switch w.Type {
	case TypeOpen, TypeAdded, TypeModified, TypeDeleted, TypeBookmark:
		if err := notEmpty("version", w.Version); err != nil {
			return err
		}
	}
	if w.Watch != 1 && w.Watch != 2 {
		return fmt.Errorf("watch %d is not 1 or 2", w.Watch)
	}
	return first(
		timeSet("t", w.T),
		oneOf("type", w.Type, TypeOpen, TypeAdded, TypeModified, TypeDeleted, TypeBookmark, TypeError, TypeClosed),
		utf8Text("name", w.Name),
		utf8Text("version", w.Version),
		w.Objects.check())
}

func (r Restart) check() error {
	return first(timeSet("start", r.Start), timeSet("ready", r.Ready))
}
