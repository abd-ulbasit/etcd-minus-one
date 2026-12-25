package breaks

import (
	"slices"

	"google.golang.org/protobuf/encoding/protowire"
)

// eventsField is the number of the events field in etcd's WatchResponse.
const eventsField protowire.Number = 11

// split returns the fields of message as they are on the wire, and which of them are the field
// with this number and hold bytes, in the order they appear. Encoding the decoded message again
// could move or rewrite fields, and then minus would change more than its flag says. So the flags
// move these pieces around.
func split(message []byte, wanted protowire.Number) (fields [][]byte, found []int, err error) {
	for len(message) > 0 {
		number, typ, size := protowire.ConsumeField(message)
		if size < 0 {
			return nil, nil, protowire.ParseError(size)
		}
		if number == wanted && typ == protowire.BytesType {
			found = append(found, len(fields))
		}
		fields = append(fields, message[:size])
		message = message[size:]
	}
	return fields, found, nil
}

// without returns message without any field of this number, whatever it holds. It copies every
// other byte.
func without(message []byte, number protowire.Number) ([]byte, error) {
	fields, _, err := split(message, number)
	if err != nil {
		return nil, err
	}
	for i, field := range fields {
		if got, _, _ := protowire.ConsumeTag(field); got == number {
			fields[i] = nil
		}
	}
	return slices.Concat(fields...), nil
}

// cut returns response without the events marked in drop, counted from 0. It copies every other
// byte as it is.
func cut(response []byte, drop []bool) ([]byte, error) {
	fields, events, err := split(response, eventsField)
	if err != nil {
		return nil, err
	}
	for event, field := range events {
		if drop[event] {
			fields[field] = nil
		}
	}
	return slices.Concat(fields...), nil
}
