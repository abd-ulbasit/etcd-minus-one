package breaks

import "google.golang.org/protobuf/encoding/protowire"

// eventsField is the number of the events field in etcd's WatchResponse.
const eventsField protowire.Number = 11

// cut returns response without the events marked in drop, counted from 0 in the order they
// appear. It copies every other byte as it is. Encoding the decoded message again could move
// or rewrite fields, and then minus would change more than its flag says.
func cut(response []byte, drop []bool) ([]byte, error) {
	out := make([]byte, 0, len(response))
	event := 0
	for len(response) > 0 {
		number, typ, size := protowire.ConsumeField(response)
		if size < 0 {
			return nil, protowire.ParseError(size)
		}
		isEvent := number == eventsField && typ == protowire.BytesType
		if !isEvent || !drop[event] {
			out = append(out, response[:size]...)
		}
		if isEvent {
			event++
		}
		response = response[size:]
	}
	return out, nil
}
