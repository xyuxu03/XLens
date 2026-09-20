package storage

import (
	"encoding/json"
	"strconv"
)

// itoa renders an int for building positional SQL placeholders.
func itoa(n int) string { return strconv.Itoa(n) }

// unmarshalInto decodes JSON into v, ignoring errors (callers keep defaults).
func unmarshalInto(raw []byte, v any) error {
	if len(raw) == 0 {
		return nil
	}
	return json.Unmarshal(raw, v)
}
