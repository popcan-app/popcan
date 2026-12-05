package agentdata

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

type Column struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	PK      bool   `json:"pk"`
	NotNull bool   `json:"notNull"`
}

type Index struct {
	Name    string   `json:"name"`
	Columns []string `json:"columns"`
	Unique  bool     `json:"unique"`
}

type Table struct {
	Name    string   `json:"name"`
	Rows    int64    `json:"rows"`
	Columns []Column `json:"columns"`
	Indexes []Index  `json:"indexes"`
}

func quote(id string) string { return `"` + strings.ReplaceAll(id, `"`, `""`) + `"` }

func (s *Store) tableNames(ctx context.Context, o Owner, file string) ([]string, error) {
	r, err := s.Query(ctx, o, file, "SELECT name FROM sqlite_schema WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name LIMIT 200", nil, ModeRead)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(r.Rows))
	for _, row := range r.Rows {
		if n, ok := row[0].(string); ok {
			out = append(out, n)
		}
	}
	return out, nil
}

func asInt(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case float64:
		return int64(x)
	}
	return 0
}

func asString(v any) string {
	s, _ := v.(string)
	return s
}

func (s *Store) Tables(ctx context.Context, o Owner, file string) ([]Table, error) {
	names, err := s.tableNames(ctx, o, file)
	if err != nil {
		return nil, err
	}
	out := make([]Table, 0, len(names))
	for _, n := range names {
		t := Table{Name: n, Columns: []Column{}, Indexes: []Index{}}
		cols, err := s.Query(ctx, o, file, "SELECT name, type, pk, \"notnull\" FROM pragma_table_info(?)", []any{n}, ModeRead)
		if err != nil {
			return nil, err
		}
		for _, c := range cols.Rows {
			t.Columns = append(t.Columns, Column{Name: asString(c[0]), Type: asString(c[1]), PK: asInt(c[2]) > 0, NotNull: asInt(c[3]) > 0})
		}
		idx, err := s.Query(ctx, o, file, "SELECT name, \"unique\" FROM pragma_index_list(?) ORDER BY name", []any{n}, ModeRead)
		if err != nil {
			return nil, err
		}
		for _, i := range idx.Rows {
			ix := Index{Name: asString(i[0]), Unique: asInt(i[1]) > 0, Columns: []string{}}
			ic, err := s.Query(ctx, o, file, "SELECT name FROM pragma_index_info(?) ORDER BY seqno", []any{ix.Name}, ModeRead)
			if err != nil {
				return nil, err
			}
			for _, c := range ic.Rows {
				ix.Columns = append(ix.Columns, asString(c[0]))
			}
			t.Indexes = append(t.Indexes, ix)
		}
		cnt, err := s.Query(ctx, o, file, "SELECT count(*) FROM "+quote(n), nil, ModeRead)
		if err != nil {
			return nil, err
		}
		if len(cnt.Rows) == 1 {
			t.Rows = asInt(cnt.Rows[0][0])
		}
		out = append(out, t)
	}
	return out, nil
}

func (s *Store) Rows(ctx context.Context, o Owner, file, table string, limit, offset int) (Result, error) {
	names, err := s.tableNames(ctx, o, file)
	if err != nil {
		return Result{}, err
	}
	found := false
	for _, n := range names {
		found = found || n == table
	}
	if !found {
		return Result{}, ErrNotFound
	}
	if limit <= 0 || limit > MaxRows {
		limit = 100
	}
	return s.Query(ctx, o, file, fmt.Sprintf("SELECT * FROM %s LIMIT %d OFFSET %d", quote(table), limit, max(0, offset)), nil, ModeRead)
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
	_, err := s.Exec(ctx, o, file, "CREATE TABLE IF NOT EXISTS "+table+" (key TEXT PRIMARY KEY, value TEXT NOT NULL, written_by TEXT NOT NULL, updated_at INTEGER NOT NULL)", nil, ModeWrite)
	return file, table, err
}

type Entry struct {
	Key       string          `json:"key"`
	Value     json.RawMessage `json:"value"`
	WrittenBy string          `json:"writtenBy"`
	UpdatedAt int64           `json:"updatedAt"`
}

func (s *Store) KVSet(ctx context.Context, o Owner, key string, value json.RawMessage, by string) error {
	if key == "" || len(key) > MaxKeyBytes || !json.Valid(value) || len(by) > 100 {
		return ErrInvalid
	}
	if len(value) > MaxValueBytes {
		return ErrTooLarge
	}
	file, table, err := s.ensureKV(ctx, o)
	if err != nil {
		return err
	}
	r, err := s.Query(ctx, o, file, "SELECT coalesce(sum(length(key) + length(value)), 0) FROM "+table+" WHERE key != ?", []any{key}, ModeRead)
	if err != nil {
		return err
	}
	if len(r.Rows) == 1 && asInt(r.Rows[0][0])+int64(len(key)+len(value)) > MaxKVBytes {
		return ErrTooLarge
	}
	_, err = s.Exec(ctx, o, file, "INSERT INTO "+table+" (key, value, written_by, updated_at) VALUES (?, ?, ?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value, written_by = excluded.written_by, updated_at = excluded.updated_at",
		[]any{key, string(value), by, s.now().Unix()}, ModeData)
	return err
}

func (s *Store) KVGet(ctx context.Context, o Owner, key string) (Entry, error) {
	file, table, err := s.ensureKV(ctx, o)
	if err != nil {
		return Entry{}, err
	}
	r, err := s.Query(ctx, o, file, "SELECT key, value, written_by, updated_at FROM "+table+" WHERE key = ?", []any{key}, ModeRead)
	if err != nil {
		return Entry{}, err
	}
	if len(r.Rows) == 0 {
		return Entry{}, ErrNotFound
	}
	return entry(r.Rows[0]), nil
}

func entry(row []any) Entry {
	return Entry{Key: asString(row[0]), Value: json.RawMessage(asString(row[1])), WrittenBy: asString(row[2]), UpdatedAt: asInt(row[3])}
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
	file, table, err := s.ensureKV(ctx, o)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > MaxRows {
		limit = 100
	}
	esc := strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(prefix)
	r, err := s.Query(ctx, o, file, "SELECT key, value, written_by, updated_at FROM "+table+" WHERE key LIKE ? ESCAPE '\\' ORDER BY key LIMIT ?", []any{esc + "%", int64(limit)}, ModeRead)
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(r.Rows))
	for _, row := range r.Rows {
		out = append(out, entry(row))
	}
	return out, nil
}
