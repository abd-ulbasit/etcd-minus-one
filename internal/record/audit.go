package record

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
	"unicode/utf8"
)

// audit.jsonl is the API server's own log, in Kubernetes's format. So it has no run line and no
// end line, and fields that no judge takes are ignored. A file cut between two lines cannot be
// seen here: whoever judges it has to check that it goes on to the end of the run.

// The stages of a request that a judge takes. A watch has a line when its answer starts and
// another when it ends, so without the stage one watch would count as two. Not every line of the
// first kind is a watch: a login that was refused has that line alone.
const (
	StageResponseStarted  = "ResponseStarted"
	StageResponseComplete = "ResponseComplete"
	StagePanic            = "Panic"

	// A line of this stage has no answer yet, not even a code.
	stageRequestReceived = "RequestReceived"
)

// AuditEvent is what a judge takes from one line of the audit log.
type AuditEvent struct {
	Stage string
	Verb  string
	// User is "" only with code 401: nobody was recognised, and Kubernetes logs an empty user.
	User        string
	Resource    string // from objectRef, as are the three below
	Namespace   string // "" when the event names none, as the next two
	Name        string
	Subresource string
	URI         string
	Start       int64 // when the request was received
	End         int64 // when this stage of it was logged
	Code        int64
	// Message is that of the status, "" when it has none. A code alone can mislead: the API
	// server makes up code 200 with "Connection closed early" when a handler ended without writing,
	// so nobody was answered. A judge has to look.
	Message string
	// Answer is nil when the event has no answer, also when the audit policy did not record it.
	Answer *AuditAnswer
}

// AuditAnswer is what a judge takes from the answer. A field that the answer lacks is "" or 0,
// which no real version, UID or time is.
type AuditAnswer struct {
	// Name is that of the object. objectRef has none for a create with a name that Kubernetes makes up.
	Name    string
	Version string
	UID     string
	Deleted int64 // the deletion time
}

// ReadAudit reads audit.jsonl, and unzips a path that ends in ".gz".
func ReadAudit(path string) ([]AuditEvent, error) {
	input, err := open(path)
	if err != nil {
		return nil, err
	}
	defer input.Close()
	return readAudit(input, path)
}

// readAudit returns no events at all with an error, as read does. The name is only for errors.
func readAudit(r io.Reader, name string) ([]AuditEvent, error) {
	var events []AuditEvent
	input := bufio.NewReader(r)
	for number := 1; ; number++ {
		data, err := input.ReadBytes('\n')
		switch {
		case err == io.EOF && len(data) == 0 && number > 1:
			return events, nil
		case err == io.EOF && len(data) == 0:
			err = errors.New("no event")
		case err == io.EOF:
			err = errors.New("the line is cut off: no newline")
		}
		var event AuditEvent
		if err == nil {
			event, err = parseAudit(data)
		}
		if err != nil {
			return nil, fmt.Errorf("%s:%d: %w", name, number, err)
		}
		events = append(events, event)
	}
}

func parseAudit(data []byte) (AuditEvent, error) {
	var e AuditEvent
	if !utf8.Valid(data) {
		return e, errors.New("not UTF-8")
	}
	if loneSurrogate(data) {
		return e, errors.New(`a \u escape for half a surrogate pair`)
	}
	top, err := fields(bytes.TrimSpace(data))
	if err != nil {
		return e, err
	}
	// The stage comes first: a line of the first stage lacks other fields too, and the error has to
	// name what is wrong.
	if err := e.takeStage(top); err != nil {
		return e, err
	}
	var received, logged string
	err = first(
		need(top, "verb", &e.Verb), need(top, "requestURI", &e.URI),
		// A time that is not there reads as "", which is no time and is refused below.
		take(top, "requestReceivedTimestamp", &received), take(top, "stageTimestamp", &logged),
		e.takeCode(top["responseStatus"]), e.takeObject(top["objectRef"]), e.takeAnswer(top["responseObject"]))
	if err != nil {
		return e, err
	}
	// After the code, which says whether there has to be a user.
	if err := e.takeUser(top["user"]); err != nil {
		return e, err
	}
	if e.Start, err = auditTime("requestReceivedTimestamp", received); err != nil {
		return e, err
	}
	e.End, err = auditTime("stageTimestamp", logged)
	return e, err
}

func (e *AuditEvent) takeStage(top map[string]json.RawMessage) error {
	if err := need(top, "stage", &e.Stage); err != nil {
		return err
	}
	if e.Stage == stageRequestReceived {
		return fmt.Errorf("stage %q: the audit policy has to leave this stage out, see omitStages", e.Stage)
	}
	return oneOf("stage", e.Stage, StageResponseStarted, StageResponseComplete, StagePanic)
}

// need reads a text that must be there and say something.
func need(found map[string]json.RawMessage, name string, into *string) error {
	if err := take(found, name, into); err != nil {
		return err
	}
	return notEmpty(name, *into)
}

// take reads a field if it is there. Its name must match exactly.
func take(found map[string]json.RawMessage, name string, into any) error {
	raw, there := found[name]
	if !there {
		return nil
	}
	if err := json.Unmarshal(raw, into); err != nil {
		return fmt.Errorf("field %q: %w", name, err)
	}
	return nil
}

// part splits the object in a field that must be there.
func part(name string, raw json.RawMessage) (map[string]json.RawMessage, error) {
	if raw == nil {
		return nil, fmt.Errorf("missing field %q", name)
	}
	found, err := fields(raw)
	if err != nil {
		return nil, fmt.Errorf("in %s: %w", name, err)
	}
	return found, nil
}

func (e *AuditEvent) takeUser(raw json.RawMessage) error {
	user, err := part("user", raw)
	if err != nil {
		return err
	}
	if err := take(user, "username", &e.User); err != nil {
		return err
	}
	if e.Code == http.StatusUnauthorized {
		return nil
	}
	return notEmpty("username", e.User)
}

func (e *AuditEvent) takeObject(raw json.RawMessage) error {
	ref, err := part("objectRef", raw)
	if err != nil {
		return err
	}
	return first(need(ref, "resource", &e.Resource), take(ref, "namespace", &e.Namespace),
		take(ref, "name", &e.Name), take(ref, "subresource", &e.Subresource))
}

func (e *AuditEvent) takeCode(raw json.RawMessage) error {
	status, err := part("responseStatus", raw)
	if err != nil {
		return err
	}
	if err := take(status, "code", &e.Code); err != nil {
		return err
	}
	return first(take(status, "message", &e.Message), atLeast("code", e.Code, 100))
}

func (e *AuditEvent) takeAnswer(raw json.RawMessage) error {
	if raw == nil {
		return nil
	}
	answer, err := part("responseObject", raw)
	if err != nil {
		return err
	}
	e.Answer = &AuditAnswer{}
	if answer["metadata"] == nil {
		return nil
	}
	metadata, err := part("metadata", answer["metadata"])
	if err != nil {
		return err
	}
	var deleted string
	err = first(take(metadata, "name", &e.Answer.Name),
		take(metadata, "resourceVersion", &e.Answer.Version), take(metadata, "uid", &e.Answer.UID),
		take(metadata, "deletionTimestamp", &deleted))
	if err != nil || deleted == "" {
		return err
	}
	e.Answer.Deleted, err = auditTime("deletionTimestamp", deleted)
	return err
}

// auditTime turns a time as Kubernetes writes it into microseconds.
func auditTime(name, value string) (int64, error) {
	t, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return 0, fmt.Errorf("field %q: %w", name, err)
	}
	return t.UnixMicro(), timeSet(name, t.UnixMicro())
}
