package agentdata

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/popcan-app/popcan/internal/sqlview"
)

type (
	Column = sqlview.Column
	Index  = sqlview.Index
	Table  = sqlview.Table

	RowFilter  = sqlview.RowFilter
	RowOrder   = sqlview.RowOrder
	PageQuery  = sqlview.PageQuery
	PageResult = sqlview.PageResult
)

func (s *Store) querier(o Owner, file string) sqlview.Querier {
	return func(ctx context.Context, q string, args []any) (Result, error) {
		return s.Query(ctx, o, file, q, args, ModeRead)
	}
}

func (s *Store) Tables(ctx context.Context, o Owner, file string) ([]Table, error) {
	return sqlview.Tables(ctx, s.querier(o, file))
}

func (s *Store) Rows(ctx context.Context, o Owner, file, table string, limit, offset int) (Result, error) {
	return sqlview.Rows(ctx, s.querier(o, file), table, limit, offset)
}

const (
	MaxKeyBytes   = 200
	MaxValueBytes = 64 << 10
	MaxKVBytes    = 256 << 10
)

func kvPlace(o Owner) (file, table string) {
	if o.Kind == "agent" {
		return "memory", "memory"
	}
	return "kv", "kv"
}

func (s *Store) ensureKV(ctx context.Context, o Owner) (string, string, error) {
	file, table := kvPlace(o)
	_, err := s.exec(ctx, o, file, "CREATE TABLE IF NOT EXISTS "+table+" (key TEXT PRIMARY KEY, value TEXT NOT NULL, written_by TEXT NOT NULL, updated_at INTEGER NOT NULL)", nil, ModeWrite)
	return file, table, err
}

// kvRead reads the keys and makes no file or table for it: before the first write there are no keys.
func (s *Store) kvRead(ctx context.Context, o Owner, file, q string, args []any) (Result, error) {
	r, err := s.Query(ctx, o, file, q, args, ModeRead)
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrFailed) && strings.Contains(err.Error(), "no such table") {
		return Result{}, nil
	}
	return r, err
}

type Entry struct {
	Key       string          `json:"key"`
	Value     json.RawMessage `json:"value"`
	WrittenBy string          `json:"writtenBy"`
	UpdatedAt int64           `json:"updatedAt"`
}

// OutsideWriter marks who wrote an entry when somebody from outside had a say in it.
const OutsideWriter = "outside:"

var errOutside = fmt.Errorf("%w: this entry was written without anyone from outside having a say, and this chat acts on a message or a call from outside: it cannot change or delete it; use another key", ErrDenied)

// Untrusted says whether somebody from outside had a say in the entry.
func (e Entry) Untrusted() bool { return strings.HasPrefix(e.WrittenBy, OutsideWriter) }

// KVSet stores a value under a key. A writer from outside (OutsideWriter) replaces only entries of writers from outside.
func (s *Store) KVSet(ctx context.Context, o Owner, key string, value json.RawMessage, by string) error {
	switch {
	case key == "" || len(key) > MaxKeyBytes:
		return fmt.Errorf("%w: key must be 1-%d bytes, got %d", ErrInvalid, MaxKeyBytes, len(key))
	case !json.Valid(value):
		return fmt.Errorf("%w: the value is not JSON", ErrInvalid)
	case len(by) > 100:
		return ErrInvalid
	}
	if len(value) > MaxValueBytes {
		return fmt.Errorf("%w: the value is %d bytes as JSON, at most %d", ErrTooLarge, len(value), MaxValueBytes)
	}
	file, table, err := s.ensureKV(ctx, o)
	if err != nil {
		return err
	}
	r, err := s.Query(ctx, o, file, "SELECT coalesce(sum(length(key) + length(value)), 0) FROM "+table+" WHERE key != ?", []any{key}, ModeRead)
	if err != nil {
		return err
	}
	if len(r.Rows) == 1 && sqlview.AsInt(r.Rows[0][0])+int64(len(key)+len(value)) > MaxKVBytes {
		return fmt.Errorf("%w: kv would hold more than %d bytes; delete keys first", ErrTooLarge, MaxKVBytes)
	}
	res, err := s.Exec(ctx, o, file, "INSERT INTO "+table+" (key, value, written_by, updated_at) VALUES (?, ?, ?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value, written_by = excluded.written_by, updated_at = excluded.updated_at WHERE substr(excluded.written_by, 1, length(?5)) != ?5 OR substr(written_by, 1, length(?5)) = ?5",
		[]any{key, string(value), by, s.now().Unix(), OutsideWriter}, ModeData)
	if err == nil && res.RowsAffected == 0 {
		return errOutside
	}
	return err
}

func (s *Store) KVGet(ctx context.Context, o Owner, key string) (Entry, error) {
	file, table := kvPlace(o)
	r, err := s.kvRead(ctx, o, file, "SELECT key, value, written_by, updated_at FROM "+table+" WHERE key = ?", []any{key})
	if err != nil {
		return Entry{}, err
	}
	if len(r.Rows) == 0 {
		return Entry{}, ErrNotFound
	}
	return entry(r.Rows[0]), nil
}

func entry(row []any) Entry {
	return Entry{Key: sqlview.AsString(row[0]), Value: json.RawMessage(sqlview.AsString(row[1])), WrittenBy: sqlview.AsString(row[2]), UpdatedAt: sqlview.AsInt(row[3])}
}

// KVDeleteOutside is KVDelete for a writer from outside: it takes away only what such a writer left.
func (s *Store) KVDeleteOutside(ctx context.Context, o Owner, key string) error {
	file, table, err := s.ensureKV(ctx, o)
	if err != nil {
		return err
	}
	res, err := s.Exec(ctx, o, file, "DELETE FROM "+table+" WHERE key = ?1 AND substr(written_by, 1, length(?2)) = ?2", []any{key, OutsideWriter}, ModeData)
	if err != nil || res.RowsAffected > 0 {
		return err
	}
	if _, err := s.KVGet(ctx, o, key); err == nil {
		return errOutside
	} else if !errors.Is(err, ErrNotFound) {
		return err
	}
	return nil
}

func (s *Store) KVDelete(ctx context.Context, o Owner, key string) error {
	file, table, err := s.ensureKV(ctx, o)
	if err != nil {
		return err
	}
	_, err = s.Exec(ctx, o, file, "DELETE FROM "+table+" WHERE key = ?", []any{key}, ModeData)
	return err
}

func (s *Store) KVList(ctx context.Context, o Owner, prefix string, limit int) ([]Entry, error) {
	file, table := kvPlace(o)
	if limit <= 0 || limit > MaxRows {
		limit = 100
	}
	esc := strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(prefix)
	r, err := s.kvRead(ctx, o, file, "SELECT key, value, written_by, updated_at FROM "+table+" WHERE key LIKE ? ESCAPE '\\' ORDER BY key LIMIT ?", []any{esc + "%", int64(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(r.Rows))
	for _, row := range r.Rows {
		out = append(out, entry(row))
	}
	return out, nil
}

// Page is a page of one table, asked for by names that are looked up in the schema.
func (s *Store) Page(ctx context.Context, o Owner, file string, p PageQuery) (PageResult, error) {
	return sqlview.Page(ctx, s.querier(o, file), p)
}
