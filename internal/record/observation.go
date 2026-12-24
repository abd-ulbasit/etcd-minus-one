package record

import "fmt"

// The values of the fields of observation.jsonl.
const (
	OpCreate = "create"
	OpUpdate = "update"
	OpDelete = "delete"

	HowGet  = "get"
	HowList = "list"
	HowPage = "page" // one page of a list, format 2 only

	// The values of Outage.What.
	WhatCopy       = "copy"
	WhatPutBackOld = "put-back-old"
	WhatPutBackNow = "put-back-now"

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

// ObservationLine is a Write, an Answer, a Watch, a Restart or an Outage.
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

// Outages returns the outage lines in the order of the file.
func (o Observation) Outages() []Outage {
	var outages []Outage
	for _, line := range o.Lines {
		if outage, ok := line.(Outage); ok {
			outages = append(outages, outage)
		}
	}
	return outages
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
	// Mark is what this write adds to the object. Format 2 only, and a delete adds none.
	Mark string `json:"mark,omitempty"`
}

// Watch is one thing that happened on a watch of the client.
type Watch struct {
	T       int64  `json:"t"`
	Watch   int    `json:"watch"` // 1, then 2 after the restart. 3, in format 2, is the second client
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

// Outage is a time in which etcd was stopped. Format 2 only.
type Outage struct {
	What   string `json:"what"`
	Start  int64  `json:"start"`
	Ready  int64  `json:"ready"`
	Failed int    `json:"failed"` // the number of tries that failed
}

func (Outage) kind() string   { return "outage" }
func (Outage) inObservation() {}

func (o *Outage) UnmarshalJSON(data []byte) error {
	type plain Outage
	_, err := strict(data, (*plain)(o), []string{"what", "start", "ready", "failed"})
	return err
}

func (o Outage) check(v2 bool) error {
	return first(
		inFormat2(v2, "an outage line", true),
		oneOf("what", o.What, WhatCopy, WhatPutBackOld, WhatPutBackNow),
		timeSet("start", o.Start), timeSet("ready", o.Ready), atLeast("failed", int64(o.Failed), 0))
}

func (Write) kind() string   { return "write" }
func (Watch) kind() string   { return "watch" }
func (Restart) kind() string { return "restart" }

func (Write) inObservation()   {}
func (Watch) inObservation()   {}
func (Restart) inObservation() {}

func (w *Write) UnmarshalJSON(data []byte) error {
	type plain Write
	found, err := strict(data, (*plain)(w), []string{"start", "end", "op", "name", "ok", "version", "error"}, "mark")
	if err != nil {
		return err
	}
	return refuseEmpty(found, "mark")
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

func (w Write) check(v2 bool) error {
	switch {
	case v2 && w.Op == OpDelete && w.Mark != "":
		return fmt.Errorf("a delete has no mark: %q", w.Mark)
	case w.Op != OpDelete || !v2:
		if err := inFormat2(v2, "a mark", w.Mark != ""); err != nil {
			return err
		}
	}
	return first(
		utf8Text("mark", w.Mark),
		timeSet("start", w.Start), timeSet("end", w.End),
		oneOf("op", w.Op, OpCreate, OpUpdate, OpDelete),
		notEmpty("name", w.Name),
		utf8Text("version", w.Version))
}

func (w Watch) check(v2 bool) error {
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
	if w.Watch < 1 || w.Watch > 3 || (w.Watch == 3 && !v2) {
		return fmt.Errorf("watch %d is not 1 or 2, or 3 in format 2", w.Watch)
	}
	return first(
		timeSet("t", w.T),
		oneOf("type", w.Type, TypeOpen, TypeAdded, TypeModified, TypeDeleted, TypeBookmark, TypeError, TypeClosed),
		utf8Text("name", w.Name),
		utf8Text("version", w.Version),
		w.Objects.check(v2))
}

func (r Restart) check(bool) error {
	return first(timeSet("start", r.Start), timeSet("ready", r.Ready))
}
