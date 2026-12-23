package record

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// encoding/json is too forgiving for a judge: a missing field reads as zero, "T" fills the field "t",
// and of a field given twice the last one wins. So the field names are checked here first,
// and only then are the values decoded.

// fields splits one JSON object into its fields.
func fields(data []byte) (map[string]json.RawMessage, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	if start, err := decoder.Token(); err != nil || start != json.Delim('{') {
		return nil, errors.New("not an object")
	}
	found := map[string]json.RawMessage{}
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		name, ok := token.(string)
		if !ok {
			return nil, fmt.Errorf("unexpected %v", token)
		}
		if _, twice := found[name]; twice {
			return nil, fmt.Errorf("field %q twice", name)
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, fmt.Errorf("unexpected end in field %q: %w", name, err)
		}
		found[name] = value
	}
	if _, err := decoder.Token(); err != nil {
		return nil, fmt.Errorf("unexpected end of the object: %w", err)
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, errors.New("something after the object")
	}
	return found, nil
}

// strict decodes data into the struct into points to. Every required field must be there, no field
// may be null, and there may be no other field than the required and optional ones.
func strict(data []byte, into any, required []string, optional ...string) (map[string]json.RawMessage, error) {
	found, err := fields(data)
	if err != nil {
		return nil, err
	}
	allowed := map[string]bool{}
	for _, name := range required {
		allowed[name] = true
		if value, ok := found[name]; !ok || string(value) == "null" {
			return nil, fmt.Errorf("missing field %q", name)
		}
	}
	for _, name := range optional {
		allowed[name] = true
	}
	for name, value := range found {
		if !allowed[name] {
			return nil, fmt.Errorf("unknown field %q", name)
		}
		if string(value) == "null" {
			return nil, fmt.Errorf("field %q is null", name)
		}
	}
	return found, json.Unmarshal(data, into)
}

// allOrNone is for fields that only make sense together.
func allOrNone(found map[string]json.RawMessage, group []string, message string) error {
	count := 0
	for _, name := range group {
		if _, ok := found[name]; ok {
			count++
		}
	}
	if count != 0 && count != len(group) {
		return errors.New(message)
	}
	return nil
}
