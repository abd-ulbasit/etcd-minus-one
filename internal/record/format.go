package record

import (
	"encoding/json"
	"fmt"
)

// Format2 is what the run line of a file of format 2 says. A file of format 1 says nothing,
// and Run.Format is then 0. That way it is written again as it was read.
const Format2 = 2

// inFormat2 is the rule of a field that format 2 added: it is there in format 2 and never in format 1.
func inFormat2(v2 bool, field string, there bool) error {
	switch {
	case v2 && !there:
		return fmt.Errorf("format 2 needs %s", field)
	case !v2 && there:
		return fmt.Errorf("%s: only format 2 has it", field)
	}
	return nil
}

// oneOfIn is oneOf for a field to which format 2 added values.
func oneOfIn(v2 bool, field, value string, old []string, added ...string) error {
	if v2 {
		old = append(old, added...)
	}
	return oneOf(field, value, old...)
}

// Number is a number that may be absent although 0 is a value of it. It is not a pointer,
// so that two events can still be compared with ==.
type Number struct {
	Set bool
	N   int64
}

// IsZero lets omitzero leave the field out. N counts for nothing while Set is false.
func (n Number) IsZero() bool { return !n.Set }

func (n Number) MarshalJSON() ([]byte, error) { return json.Marshal(n.N) }

func (n *Number) UnmarshalJSON(data []byte) error {
	n.Set = true
	return json.Unmarshal(data, &n.N)
}

// refuseEmpty refuses a field that is there with the value that means "absent" here. Without this
// `"page":0` would be read like no page at all, in either format, and be lost when written again.
func refuseEmpty(found map[string]json.RawMessage, names ...string) error {
	for _, name := range names {
		raw, there := found[name]
		if !there {
			continue
		}
		// The value and not the text is compared: -0 is 0 too.
		var value any
		if err := json.Unmarshal(raw, &value); err != nil {
			return fmt.Errorf("reading %s %s: %w", name, raw, err)
		}
		switch value {
		case "":
			return fmt.Errorf("%s is empty", name)
		case float64(0):
			return fmt.Errorf("%s %s: leave the field out instead", name, raw)
		}
	}
	return nil
}
