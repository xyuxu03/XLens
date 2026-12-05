package storage

import (
	"database/sql"
	"encoding/json"
	"time"
)

// nowUTC is the injectable clock source for status updates.
func nowUTC() time.Time { return time.Now().UTC() }

// itoa renders a positive placeholder index without pulling strconv into
// every dynamic SQL builder.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

// rawJSON normalizes an optional raw message to "{}". It returns a string (not
// []byte) so pgx sends it in text format; PostgreSQL parses that text as the
// target JSONB parameter.
func rawJSON(b json.RawMessage) string {
	if len(b) == 0 {
		return "{}"
	}
	return string(b)
}

// unmarshalInto decodes JSON into v, ignoring errors (callers keep defaults).
func unmarshalInto(raw []byte, v any) error {
	if len(raw) == 0 {
		return nil
	}
	return json.Unmarshal(raw, v)
}

// mustJSON marshals v (nil → "{}") as a TEXT parameter.
func mustJSON(v any) string {
	if v == nil {
		return "{}"
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}

// attrs decodes a JSON object column.
func attrs(b []byte) map[string]any {
	if len(b) == 0 {
		return map[string]any{}
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return map[string]any{}
	}
	return m
}

// stringSlice decodes a JSON string-array column.
func stringSlice(raw []byte) []string {
	var out []string
	if err := json.Unmarshal(raw, &out); err != nil {
		return []string{}
	}
	return out
}

// collectOne reads at most one row, mapping the empty result to notFound.
func collectOne[T any](rows *sql.Rows, scan func(*sql.Rows) (T, error), notFound error) (T, error) {
	defer func() { _ = rows.Close() }()
	var zero T
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return zero, err
		}
		return zero, notFound
	}
	return scan(rows)
}

// collect runs the query and decodes each row with scan; rows must scan into
// the target shape (helpers close rows eagerly).
func collect[T any](rows *sql.Rows, scan func(*sql.Rows) (T, error)) ([]T, error) {
	defer func() { _ = rows.Close() }()
	var out []T
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
