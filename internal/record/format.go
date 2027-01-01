package record

import (
	"encoding/json"
	"fmt"
)

// Format2 is what the run line of every file says. It is 2 because there was an earlier format,
// which lacked fields that the judges need. A file that does not name this one is refused.
const Format2 = 2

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
// `"page":0` would be read like no page at all and be lost when written again.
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
