package kuma

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
)

// Bool decodes a boolean the server sends as true/false, 1/0, "1"/"0" or
// null: rows it exports straight from the database carry the database's
// integers.
type Bool bool

// UnmarshalJSON implements json.Unmarshaler.
func (b *Bool) UnmarshalJSON(data []byte) error {
	switch string(bytes.TrimSpace(data)) {
	case "true", "1", `"1"`, `"true"`:
		*b = true
	case "false", "0", `"0"`, `"false"`, "null", `""`:
		*b = false
	default:
		return fmt.Errorf("not a boolean: %s", data)
	}

	return nil
}

// Int decodes a number the server sends as a number, a string or null.
type Int int64

// UnmarshalJSON implements json.Unmarshaler.
func (i *Int) UnmarshalJSON(data []byte) error {
	s := string(bytes.TrimSpace(data))
	if s == "null" || s == `""` {
		*i = 0

		return nil
	}

	if len(s) >= 2 && s[0] == '"' {
		s = s[1 : len(s)-1]
	}

	n, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return fmt.Errorf("not a number: %s", data)
	}

	*i = Int(n)

	return nil
}

func findByID[T any](list []json.RawMessage, id int64) (T, error) {
	var zero T

	for _, raw := range list {
		var head struct {
			ID Int `json:"id"`
		}

		if json.Unmarshal(raw, &head) != nil || int64(head.ID) != id {
			continue
		}

		var out T
		if err := json.Unmarshal(raw, &out); err != nil {
			return zero, err
		}

		return out, nil
	}

	return zero, ErrNotFound
}

func decodeAll[T any](list []json.RawMessage) ([]T, error) {
	out := make([]T, 0, len(list))

	for _, raw := range list {
		var v T
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}

		out = append(out, v)
	}

	return out, nil
}

// optionalID is how the server is told "create" (null) or "change this one".
func optionalID(id int64) any {
	if id == 0 {
		return nil
	}

	return id
}
