package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// This file edits Claude Code's settings.json as text, a top-level setting
// at a time, so that what prs does not touch stays as the user wrote it,
// in its order and with its spacing.

// member is where one top-level setting is in a settings file's text: its
// key's opening quote at start, and its value from valueStart to end.
type member struct {
	key        string
	start      int
	valueStart int
	end        int
}

// members finds the top-level settings in data, a JSON object.
func members(data []byte) ([]member, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, errors.New("not a JSON object")
	}
	var ms []member
	for dec.More() {
		before := int(dec.InputOffset())
		t, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, ok := t.(string)
		if !ok {
			return nil, errors.New("not a JSON object")
		}
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return nil, err
		}
		end := int(dec.InputOffset())
		ms = append(ms, member{
			key:        key,
			start:      before + bytes.IndexByte(data[before:], '"'),
			valueStart: end - len(value),
			end:        end,
		})
	}
	if _, err := dec.Token(); err != nil && err != io.EOF {
		return nil, err
	}
	return ms, nil
}

// setMember returns data with its top-level setting key set to value, a
// JSON value: in place if it is there, or else first in the object. With
// value nil, the setting is taken out instead. Everything else stays as it
// was.
func setMember(data []byte, key string, value []byte) ([]byte, error) {
	ms, err := members(data)
	if err != nil {
		return nil, err
	}
	i := -1
	for j, m := range ms {
		if m.key == key {
			i = j
		}
	}
	var out bytes.Buffer
	switch {
	case i >= 0 && value != nil:
		out.Write(data[:ms[i].valueStart])
		out.Write(value)
		out.Write(data[ms[i].end:])
	case i >= 0 && i+1 < len(ms):
		// Out from its key to the next one's, which takes its comma.
		out.Write(data[:ms[i].start])
		out.Write(data[ms[i+1].start:])
	case i >= 0 && i > 0:
		// The last one: out from the end of the one before, with the
		// comma between them.
		out.Write(data[:ms[i-1].end])
		out.Write(data[ms[i].end:])
	case i >= 0:
		// The only one.
		open := bytes.IndexByte(data, '{')
		out.Write(data[:open+1])
		out.Write(data[ms[i].end:])
	case value == nil:
		return data, nil
	default:
		open := bytes.IndexByte(data, '{')
		sep := ","
		if len(ms) == 0 {
			sep = ""
		}
		quoted, _ := json.Marshal(key)
		out.Write(data[:open+1])
		out.WriteString("\n  " + string(quoted) + ": " + string(value) + sep)
		out.Write(data[open+1:])
	}
	if !json.Valid(out.Bytes()) {
		return nil, fmt.Errorf("could not change %q without breaking the file", key)
	}
	return out.Bytes(), nil
}

// indented is v as JSON, indented to sit one level into a settings file.
func indented(v any) []byte {
	data, _ := json.MarshalIndent(v, "  ", "  ")
	return data
}
