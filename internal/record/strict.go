package record

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"unicode/utf16"
	"unicode/utf8"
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

// loneSurrogate looks for a \u escape that is half of a surrogate pair without its other half.
// encoding/json reads it as U+FFFD without an error, so two different keys could become the same.
// A backslash is only valid inside a string, so the whole line can be searched.
func loneSurrogate(data []byte) bool {
	for i := 0; i < len(data); i++ {
		if data[i] != '\\' {
			continue
		}
		r, ok := escapedRune(data[i:])
		if !ok {
			i++ // another escape: skip its letter, which may be a second backslash
			continue
		}
		i += 5
		if !utf16.IsSurrogate(r) {
			continue
		}
		other, _ := escapedRune(data[i+1:])
		if utf16.DecodeRune(r, other) == utf8.RuneError {
			return true
		}
		i += 6
	}
	return false
}

// escapedRune reads the \uXXXX that data starts with.
func escapedRune(data []byte) (rune, bool) {
	if len(data) < 6 || data[0] != '\\' || data[1] != 'u' {
		return 0, false
	}
	value, err := strconv.ParseUint(string(data[2:6]), 16, 16)
	return rune(value), err == nil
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
