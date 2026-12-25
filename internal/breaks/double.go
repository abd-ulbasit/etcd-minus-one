package breaks

import (
	"fmt"
	"slices"
	"time"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// ParseDouble reads the value of -double-change, CREATE:KEY.
func ParseDouble(value string, late time.Duration) (Flag, error) {
	return parseAs(record.FlagDoubleChange, "CREATE", value, late)
}

// double puts the picked change into its message twice.
func (s *Stream) double(now time.Time, response []byte, matched []bool, count int) ([]Out, error) {
	if count == 0 {
		return []Out{s.send(now, response, "")}, nil
	}
	both, err := twice(response, matched)
	if err != nil {
		return nil, fmt.Errorf("doubling %d events of a watch response: %w", count, err)
	}
	return []Out{s.send(now, both, record.DidDoubled)}, nil
}

// twice returns response with a copy of each marked event directly behind it.
func twice(response []byte, marked []bool) ([]byte, error) {
	fields, events, err := split(response, eventsField)
	if err != nil {
		return nil, err
	}
	for event, field := range events {
		if marked[event] {
			fields[field] = slices.Concat(fields[field], fields[field])
		}
	}
	return slices.Concat(fields...), nil
}
