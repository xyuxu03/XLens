package storage

import (
	"context"
	"database/sql"
	"strings"
	"time"
)

// DictionaryEntry is one word/password line of a fixed dictionary. Kind is
// "entry" for wordlists (subdomain brute, web directory fuzz) and
// "username"/"password" for the credential dictionary halves.
type DictionaryEntry struct {
	ID        int64
	Name      string
	Kind      string
	Value     string
	CreatedAt time.Time
}

// DictionaryState is the per-dictionary seed bookkeeping. Modified marks
// operator content: a seeded dictionary whose entries were touched after boot
// is never re-seeded, and Reset is the explicit way back to the seeds.
type DictionaryState struct {
	Name      string
	Modified  bool
	UpdatedAt time.Time
}

// appendDictionaryChunk bounds one multi-row INSERT: 3 parameters per row
// keeps the statement well below PostgreSQL's 65535-parameter limit.
const appendDictionaryChunk = 5000

// DictionaryRepo persists the fixed dictionaries' entries and seed state.
// It is deliberately generic: the fixed catalog (which names exist and what
// they mean) lives in the rules service, not here.
type DictionaryRepo struct {
	db *sql.DB
}

func NewDictionaryRepo(db *sql.DB) *DictionaryRepo { return &DictionaryRepo{db: db} }

// CountDictionaryEntries counts all entries of one dictionary (every kind).
func (r *DictionaryRepo) CountDictionaryEntries(ctx context.Context, name string) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM dictionary_entry WHERE name = $1`, name).Scan(&n)
	return n, err
}

// CountDictionaryCredentials counts the username and password halves of a
// credential dictionary separately (console card numbers).
func (r *DictionaryRepo) CountDictionaryCredentials(ctx context.Context, name string) (usernames, passwords int, err error) {
	err = r.db.QueryRowContext(ctx, `
SELECT
  COUNT(*) FILTER (WHERE kind = 'username'),
  COUNT(*) FILTER (WHERE kind = 'password')
FROM dictionary_entry WHERE name = $1`, name).Scan(&usernames, &passwords)
	return usernames, passwords, err
}

// ListDictionaryEntries pages one dictionary's entries with a case-insensitive
// substring search over the value (empty kind = every kind of the name).
// Insertion order (id ASC) is stable and matches the seed/import order.
func (r *DictionaryRepo) ListDictionaryEntries(ctx context.Context, name, kind, search string, offset, limit int) ([]*DictionaryEntry, int, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}
	if offset < 0 {
		offset = 0
	}
	where := []string{"name = $1"}
	args := []any{name}
	if kind != "" {
		args = append(args, kind)
		where = append(where, "kind = $"+itoa(len(args)))
	}
	if search != "" {
		args = append(args, "%"+search+"%")
		where = append(where, "value ILIKE $"+itoa(len(args)))
	}
	cond := " WHERE " + strings.Join(where, " AND ")
	var total int
	if err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM dictionary_entry`+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, limit, offset)
	rows, err := r.db.QueryContext(ctx, `
SELECT id, name, kind, value, created_at FROM dictionary_entry`+cond+
		` ORDER BY id ASC LIMIT $`+itoa(len(args)-1)+` OFFSET $`+itoa(len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	items, err := collect(rows, scanDictionaryEntry)
	if err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func scanDictionaryEntry(row *sql.Rows) (*DictionaryEntry, error) {
	var e DictionaryEntry
	var createdRaw []byte
	if err := row.Scan(&e.ID, &e.Name, &e.Kind, &e.Value, &createdRaw); err != nil {
		return nil, err
	}
	e.CreatedAt = parseTime(createdRaw)
	return &e, nil
}

// DictionaryValues returns every value of one dictionary kind in insertion
// order — the scanner wordlist/credential read path (cacheable upstream).
func (r *DictionaryRepo) DictionaryValues(ctx context.Context, name, kind string) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, `
SELECT value FROM dictionary_entry WHERE name = $1 AND kind = $2 ORDER BY id ASC`, name, kind)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// AppendDictionaryEntries inserts values with (name, kind, value) dedup:
// existing entries are skipped, only new rows count as added. Values are sent
// in chunked multi-row INSERT ... ON CONFLICT DO NOTHING statements; the
// caller deduplicates its batch, so skipped = conflicts against stored rows.
// The whole append is one transaction: a mid-way failure stores nothing.
func (r *DictionaryRepo) AppendDictionaryEntries(ctx context.Context, name, kind string, values []string) (added, skipped int, err error) {
	if len(values) == 0 {
		return 0, 0, nil
	}
	err = withTx(ctx, r.db, func(tx *sql.Tx) error {
		for start := 0; start < len(values); start += appendDictionaryChunk {
			end := start + appendDictionaryChunk
			if end > len(values) {
				end = len(values)
			}
			chunk := values[start:end]
			var b strings.Builder
			args := make([]any, 0, len(chunk)*3+2)
			b.WriteString(`INSERT INTO dictionary_entry (name, kind, value) VALUES `)
			for i, v := range chunk {
				if i > 0 {
					b.WriteString(", ")
				}
				// $1 name, $2 kind are shared; each row contributes one value.
				b.WriteString("($1, $2, $" + itoa(i+3) + ")")
				args = append(args, v)
			}
			args = append([]any{name, kind}, args...)
			b.WriteString(` ON CONFLICT (name, kind, value) DO NOTHING`)
			res, err := tx.ExecContext(ctx, b.String(), args...)
			if err != nil {
				return err
			}
			n, err := res.RowsAffected()
			if err != nil {
				return err
			}
			added += int(n)
		}
		return nil
	})
	if err != nil {
		return 0, 0, err
	}
	skipped = len(values) - added
	return added, skipped, nil
}

// DeleteDictionaryEntries removes the given ids of one dictionary (the name
// gate keeps a foreign dictionary id from ever being deleted through this
// call). Missing ids are not an error; the return value is the deleted count.
func (r *DictionaryRepo) DeleteDictionaryEntries(ctx context.Context, name string, ids []int64) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	var b strings.Builder
	args := make([]any, 0, len(ids)+1)
	args = append(args, name)
	b.WriteString(`DELETE FROM dictionary_entry WHERE name = $1 AND id IN (`)
	for i, id := range ids {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString("$" + itoa(i+2))
		args = append(args, id)
	}
	b.WriteString(")")
	res, err := r.db.ExecContext(ctx, b.String(), args...)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	return int(n), nil
}

// DeleteDictionary removes every entry of one dictionary (both credential
// halves included) — the Reset precondition.
func (r *DictionaryRepo) DeleteDictionary(ctx context.Context, name string) (int, error) {
	res, err := r.db.ExecContext(ctx, `DELETE FROM dictionary_entry WHERE name = $1`, name)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	return int(n), nil
}

// HasDictionaryState reports whether the seed bookkeeping row exists.
func (r *DictionaryRepo) HasDictionaryState(ctx context.Context, name string) (bool, error) {
	var exists bool
	err := r.db.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM dictionary_state WHERE name = $1)`, name).Scan(&exists)
	return exists, err
}

// DictionaryState reads the seed bookkeeping row; a missing row maps to the
// zero state (unmodified) rather than an error.
func (r *DictionaryRepo) DictionaryState(ctx context.Context, name string) (*DictionaryState, error) {
	var s DictionaryState
	var updatedRaw []byte
	err := r.db.QueryRowContext(ctx, `
SELECT name, modified, updated_at FROM dictionary_state WHERE name = $1`, name).
		Scan(&s.Name, &s.Modified, &updatedRaw)
	if isNoRows(err) {
		return &DictionaryState{Name: name}, nil
	}
	if err != nil {
		return nil, err
	}
	s.UpdatedAt = parseTime(updatedRaw)
	return &s, nil
}

// SetDictionaryState upserts the seed bookkeeping row.
func (r *DictionaryRepo) SetDictionaryState(ctx context.Context, name string, modified bool) error {
	_, err := r.db.ExecContext(ctx, `
INSERT INTO dictionary_state (name, modified, updated_at)
VALUES ($1, $2, $3)
ON CONFLICT (name) DO UPDATE SET
    modified = excluded.modified,
    updated_at = excluded.updated_at`,
		name, modified, formatTime(time.Now()))
	return err
}
