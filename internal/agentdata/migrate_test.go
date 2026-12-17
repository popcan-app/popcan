package agentdata

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

var shop = Owner{Kind: "skill", ID: "shop"}

func newStore(t testing.TB) *Store {
	t.Helper()
	s := New(t.TempDir(), time.Now)
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func one(t *testing.T, s *Store, q string) any {
	t.Helper()
	r, err := s.Query(t.Context(), shop, "main", q, nil, ModeRead)
	if err != nil || len(r.Rows) != 1 {
		t.Fatalf("%s: %v %v", q, r.Rows, err)
	}
	return r.Rows[0][0]
}

func TestReadsDoNotWaitForAWrite(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	if _, err := s.Exec(ctx, shop, "main", "CREATE TABLE t(a)", nil, ModeWrite); err != nil {
		t.Fatal(err)
	}
	c, err := s.conn(ctx, shop, "main", false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.release(c)
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.control(ctx, "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.control(context.WithoutCancel(ctx), "ROLLBACK") }()
	c.mode.Store(int32(ModeWrite))
	if _, err := c.c.ExecContext(ctx, "INSERT INTO t VALUES (1)"); err != nil {
		t.Fatal(err)
	}
	for range 2 * MaxReaders {
		if n := one(t, s, "SELECT count(*) FROM t"); n != int64(0) {
			t.Fatalf("a read saw an open write: %v", n)
		}
	}
	if len(c.made) > MaxReaders {
		t.Fatalf("%d readers", len(c.made))
	}
}

func TestReaderCannotWrite(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	if _, err := s.Exec(ctx, shop, "main", "CREATE TABLE t(a)", nil, ModeWrite); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Query(ctx, shop, "main", "INSERT INTO t VALUES (1) RETURNING a", nil, ModeRead); !errors.Is(err, ErrDenied) {
		t.Fatalf("err = %v", err)
	}
	r, err := s.Query(ctx, shop, "main", "INSERT INTO t VALUES (1) RETURNING a", nil, ModeWrite)
	if err != nil || len(r.Rows) != 1 {
		t.Fatalf("a write that returns rows: %v %v", r, err)
	}
	if n := one(t, s, "SELECT count(*) FROM t"); n != int64(1) {
		t.Fatalf("rows = %v", n)
	}
}

func TestDataVersion(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	var told atomic.Int32
	s.OnChange(func(o Owner) {
		if o == shop {
			told.Add(1)
		}
	})
	exec := func(q string) int64 {
		t.Helper()
		if _, err := s.Exec(ctx, shop, "main", q, nil, ModeWrite); err != nil {
			t.Fatal(err)
		}
		v, err := s.Versions(ctx, shop)
		if err != nil {
			t.Fatal(err)
		}
		return v["main"]
	}
	first := exec("CREATE TABLE IF NOT EXISTS t(a)")
	if first == 0 {
		t.Fatal("no version after the first write")
	}
	if v := exec("CREATE TABLE IF NOT EXISTS t(a)"); v != first {
		t.Fatalf("a statement that changes nothing moved %d to %d", first, v)
	}
	if v := exec("UPDATE t SET a = 1"); v != first {
		t.Fatalf("an update of no row moved %d to %d", first, v)
	}
	if v := exec("INSERT INTO t VALUES (1)"); v != first+1 {
		t.Fatalf("version %d after %d", v, first)
	}
	if _, err := s.Batch(ctx, shop, "main", []Stmt{{SQL: "INSERT INTO t VALUES (1)"}, {SQL: "nonsense"}}, ModeWrite); err == nil {
		t.Fatal("a broken batch passed")
	}
	if v, _ := s.Versions(ctx, shop); v["main"] != first+1 {
		t.Fatal("a batch that was rolled back moved the version")
	}
	if n := told.Load(); n != 2 {
		t.Fatalf("told %d times of 2 changes", n)
	}
	if _, err := s.Exec(ctx, shop, "main", "PRAGMA application_id = 7", nil, ModeWrite); !errors.Is(err, ErrDenied) {
		t.Fatalf("a skill set the version: %v", err)
	}
}

func TestMigrate(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	list := []string{
		"CREATE TABLE orders(id TEXT PRIMARY KEY, note TEXT); CREATE INDEX orders_note ON orders(note)",
		"INSERT INTO orders VALUES ('1', 'two coffees')",
	}
	if m, err := s.Migrate(ctx, shop, "main", list); err != nil || m != (Migrated{To: 2}) {
		t.Fatalf("%+v %v", m, err)
	}
	if m, err := s.Migrate(ctx, shop, "main", list); err != nil || m != (Migrated{From: 2, To: 2}) {
		t.Fatalf("again: %+v %v", m, err)
	}
	before, _ := s.Versions(ctx, shop)
	_, err := s.Migrate(ctx, shop, "main", append(list, "ALTER TABLE orders ADD COLUMN sum REAL; DELETE FROM orders", "UPDATE nothing SET a = 1"))
	if !errors.Is(err, ErrFailed) || !strings.Contains(err.Error(), "migration 4") {
		t.Fatalf("err = %v", err)
	}
	if one(t, s, "SELECT count(*) FROM orders") != int64(1) || one(t, s, "SELECT count(*) FROM pragma_table_info('orders')") != int64(2) {
		t.Fatal("a failed migration left a change behind")
	}
	if after, _ := s.Versions(ctx, shop); after["main"] != before["main"] {
		t.Fatal("a failed migration moved the data version")
	}
	if m, err := s.Migrate(ctx, shop, "main", list[:1]); err != nil || m != (Migrated{From: 2, To: 2}) {
		t.Fatalf("older code over a newer database: %+v %v", m, err)
	}
	if l, _ := filepath.Glob(filepath.Join(s.dir, "skill/shop/*"+copySuffix+"*")); len(l) != 0 {
		t.Fatalf("copies left: %v", l)
	}
}

func TestMigrateRefuses(t *testing.T) {
	s := newStore(t)
	for name, list := range map[string][]string{
		"none":   nil,
		"empty":  {" "},
		"many":   make([]string, MaxMigrations+1),
		"attach": {"ATTACH 'x.db' AS x"},
		"rtree":  {"CREATE VIRTUAL TABLE r USING rtree(id, a, b)"},
		"pragma": {"PRAGMA user_version = 9"},
		"commit": {"CREATE TABLE a(b); COMMIT"},
	} {
		if _, err := s.Migrate(t.Context(), shop, "main", list); !errors.Is(err, ErrInvalid) && !errors.Is(err, ErrDenied) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestRestorePutsTheCopyBack(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	if _, err := s.Exec(ctx, shop, "main", "CREATE TABLE t(a)", nil, ModeWrite); err != nil {
		t.Fatal(err)
	}
	one(t, s, "SELECT count(*) FROM t")
	c, err := s.conn(ctx, shop, "main", false)
	if err != nil {
		t.Fatal(err)
	}
	c.mu.Lock()
	if err := c.copyAside(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := c.writeLocked(ctx, ModeWrite, func(ctx context.Context, w *sql.Conn) error {
		_, err := w.ExecContext(ctx, "INSERT INTO t VALUES (1)")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := c.restore(ctx); err != nil {
		t.Fatal(err)
	}
	c.mu.Unlock()
	s.release(c)
	if n := one(t, s, "SELECT count(*) FROM t"); n != int64(0) {
		t.Fatalf("%v rows after the restore", n)
	}
}

func TestAStoppedRestoreIsFinishedOnOpen(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	if _, err := s.Exec(ctx, shop, "main", "CREATE TABLE t(a)", nil, ModeWrite); err != nil {
		t.Fatal(err)
	}
	c, err := s.conn(ctx, shop, "main", false)
	if err != nil {
		t.Fatal(err)
	}
	c.mu.Lock()
	err = c.copyAside(ctx)
	c.mu.Unlock()
	s.release(c)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Exec(ctx, shop, "main", "INSERT INTO t VALUES (1)", nil, ModeWrite); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	p := s.path(shop, "main")
	if err := os.Rename(p+copySuffix, p+restoreSuffix); err != nil {
		t.Fatal(err)
	}
	again := New(s.dir, time.Now)
	defer again.Close()
	if n := one(t, again, "SELECT count(*) FROM t"); n != int64(0) {
		t.Fatalf("%v rows after the restore", n)
	}
}

func TestAServerStoppedInsideAMigration(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	if _, err := s.Migrate(ctx, shop, "main", []string{"CREATE TABLE t(a)"}); err != nil {
		t.Fatal(err)
	}
	c, err := s.conn(ctx, shop, "main", false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.release(c)
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.copyAside(ctx); err != nil {
		t.Fatal(err)
	}
	if err := c.control(ctx, "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.control(context.WithoutCancel(ctx), "ROLLBACK") }()
	if err := c.control(ctx, "CREATE TABLE half(a); PRAGMA user_version = 2"); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(s.dir)); err != nil {
		t.Fatal(err)
	}
	again := New(dir, time.Now)
	defer again.Close()
	if n := one(t, again, "SELECT count(*) FROM sqlite_schema"); n != int64(1) {
		t.Fatalf("%v tables after the stop", n)
	}
	if _, err := os.Stat(again.path(shop, "main") + copySuffix); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the copy of the stopped migration stays: %v", err)
	}
	if m, err := again.Migrate(ctx, shop, "main", []string{"CREATE TABLE t(a)", "CREATE TABLE half(a)"}); err != nil || m != (Migrated{From: 1, To: 2}) {
		t.Fatalf("%+v %v", m, err)
	}
}

func TestSearch(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	_, err := s.Migrate(ctx, shop, "main", []string{`
CREATE TABLE notes(id INTEGER PRIMARY KEY, body TEXT, extra TEXT);
CREATE VIRTUAL TABLE notes_search USING fts5(body, content='notes', content_rowid='id');
CREATE TRIGGER notes_in AFTER INSERT ON notes BEGIN INSERT INTO notes_search(rowid, body) VALUES (new.id, new.body); END;
INSERT INTO notes VALUES (1, 'flat white and a croissant', '{"tags":["cafe"]}'), (2, 'bus ticket', '{"tags":[]}')`})
	if err != nil {
		t.Fatal(err)
	}
	if got := one(t, s, "SELECT n.id FROM notes_search f JOIN notes n ON n.id = f.rowid WHERE notes_search MATCH 'crois*' ORDER BY bm25(notes_search)"); got != int64(1) {
		t.Fatalf("found %v", got)
	}
	if got := one(t, s, "SELECT j.value FROM notes, json_each(notes.extra, '$.tags') j"); got != "cafe" {
		t.Fatalf("json: %v", got)
	}
	for _, q := range []string{
		"INSERT INTO notes_search_data(id, block) VALUES (5, x'00')",
		"DROP TABLE notes_search_data",
		"CREATE VIRTUAL TABLE v USING fts5vocab(notes_search, 'row')",
		"CREATE VIRTUAL TABLE d USING dbstat",
		"SELECT load_extension('x')",
		"PRAGMA writable_schema = 1",
		"ATTACH 'x' AS y",
	} {
		if _, err := s.Exec(ctx, shop, "main", q, nil, ModeWrite); err == nil {
			t.Errorf("%s ran", q)
		}
	}
	if _, err := s.Exec(ctx, shop, "main", "CREATE VIRTUAL TABLE x USING fts5(a)", nil, ModeData); !errors.Is(err, ErrDenied) {
		t.Errorf("a search table without the right to change the schema: %v", err)
	}
}

func TestKVReadsMakeNothing(t *testing.T) {
	s := newStore(t)
	if _, err := s.KVGet(t.Context(), shop, "a"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if l, err := s.KVList(t.Context(), shop, "", 0); err != nil || len(l) != 0 {
		t.Fatal(l, err)
	}
	if f, _ := s.Files(shop); len(f) != 0 {
		t.Fatalf("a read made %v", f)
	}
}

func TestResetWaitsForStatements(t *testing.T) {
	s := newStore(t)
	ctx := t.Context()
	if _, err := s.Exec(ctx, shop, "main", "CREATE TABLE t(a)", nil, ModeWrite); err != nil {
		t.Fatal(err)
	}
	c, err := s.conn(ctx, shop, "main", false)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- s.Reset(shop) }()
	select {
	case <-done:
		t.Fatal("the files were deleted under a statement")
	case <-time.After(50 * time.Millisecond):
	}
	s.release(c)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if f, _ := s.Files(shop); len(f) != 0 {
		t.Fatalf("left %v", f)
	}
}
