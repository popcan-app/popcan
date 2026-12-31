package move

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"

	"github.com/popcan-app/popcan/internal/objects"
)

// schema has a row for each name. The columns of a are the side the bucket was moved from, those of b the one it was moved
// to: fingerprint and date as they were when both sides were last the same, an empty fingerprint where there is no file.
// after and last are times: until then a write to the side it is copied to, or of the app, may still happen. open and loose
// are of the first copy alone: a write to b that runs, and until when one without an answer may arrive. It is 0 when b_tag
// says what the move wrote there last.
const schema = `
CREATE TABLE IF NOT EXISTS facts (name TEXT PRIMARY KEY, value INTEGER NOT NULL) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS names (
  name TEXT PRIMARY KEY,
  size INTEGER NOT NULL DEFAULT 0,
  a_tag TEXT NOT NULL DEFAULT '', a_at INTEGER NOT NULL DEFAULT 0,
  b_tag TEXT NOT NULL DEFAULT '', b_at INTEGER NOT NULL DEFAULT 0,
  todo INTEGER NOT NULL DEFAULT 0,
  copied INTEGER NOT NULL DEFAULT 0,
  after INTEGER NOT NULL DEFAULT 0,
  last INTEGER NOT NULL DEFAULT 0,
  open INTEGER NOT NULL DEFAULT 0, loose INTEGER NOT NULL DEFAULT 0,
  l_round INTEGER NOT NULL DEFAULT 0, l_tag TEXT NOT NULL DEFAULT '', l_size INTEGER NOT NULL DEFAULT 0, l_at INTEGER NOT NULL DEFAULT 0,
  m_round INTEGER NOT NULL DEFAULT 0, m_tag TEXT NOT NULL DEFAULT '',
  kind INTEGER NOT NULL DEFAULT 0, now_size INTEGER NOT NULL DEFAULT 0
) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS uploads (name TEXT NOT NULL, id TEXT NOT NULL, PRIMARY KEY (name, id)) STRICT, WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS names_todo ON names (name, size) WHERE todo = 1;
CREATE INDEX IF NOT EXISTS names_last ON names (last) WHERE last > 0;
CREATE INDEX IF NOT EXISTS names_after ON names (after) WHERE after > 0;`

const (
	factWhole  = "whole"
	factClean  = "clean"
	factListed = "listed"
	factRound  = "round"
	factTurned = "turned"
	// factFirst is in the list a move began with, not in one that took its place.
	factFirst = "first"
)

var errTable = errors.New("objects: the list of a move cannot be read or written")

// row is a name as both sides last were the same. src is the side it is copied from.
type row struct {
	name   string
	size   int64
	srcTag string
	srcAt  int64
	dstTag string
	copied bool
}

type running struct {
	n     int
	since time.Time
}

// table is the list of a move and the Journal of its bucket. A name that changes while it is copied stays on the list.
type table struct {
	path   string
	settle time.Duration
	now    func() time.Time
	log    *slog.Logger

	mu       sync.Mutex
	db       *sql.DB
	writes   map[string]*running
	claims   map[string]bool
	broken   bool
	whole    bool
	fromTime time.Time
	losses   int
	shut     bool
	fresh    bool
	// strangers are names whose first write was refused, so that the next one asks before it sends.
	strangers map[string]bool
}

var _ objects.Journal = (*table)(nil)

func removeTable(path string) error {
	var err error
	for _, end := range []string{"", "-wal", "-shm"} {
		if e := os.Remove(path + end); e != nil && !errors.Is(e, os.ErrNotExist) {
			err = errors.Join(err, e)
		}
	}
	return err
}

// openTable never fails: a list that cannot be opened is broken and mended later, so that the app goes on. A fresh one is of
// a move that begins now, so nothing can be missing in it.
func openTable(ctx context.Context, path string, fresh bool, settle time.Duration, now func() time.Time, log *slog.Logger) *table {
	t := &table{path: path, settle: settle, now: now, log: log, writes: map[string]*running{}, claims: map[string]bool{}, fresh: fresh}
	if err := t.mend(ctx); err != nil {
		log.Error("the list of a move was not opened", "err", err)
	}
	return t
}

// mend opens the list, or makes an empty one where it cannot be read. It is whole only after a clean end.
func (t *table) mend(ctx context.Context) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.shut || t.db != nil && !t.broken {
		return nil
	}
	if t.db != nil {
		_ = t.db.Close()
		t.db = nil
	}
	err := t.open(ctx)
	if err != nil && !errors.Is(err, os.ErrPermission) && ctx.Err() == nil && unreadable(err) {
		t.log.Error("the list of a move cannot be read, so it begins anew", "err", err)
		if err = removeTable(t.path); err == nil {
			err = t.open(ctx)
		}
	}
	if err != nil {
		t.broken, t.whole = true, false
		return errors.Join(errTable, err)
	}
	t.broken = false
	return nil
}

func unreadable(err error) bool {
	return strings.Contains(err.Error(), "malformed") || strings.Contains(err.Error(), "not a database")
}

// open wants mu held. That the list is in use is on the disk before the first write of the app.
func (t *table) open(ctx context.Context) error {
	if err := os.MkdirAll(filepath.Dir(t.path), 0o700); err != nil {
		return err
	}
	dsn := "file:" + (&url.URL{Path: t.path}).EscapedPath() + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)&_txlock=immediate"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return err
	}
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(4)
	fail := func(err error) error { return errors.Join(err, db.Close()) }
	if _, err := db.ExecContext(ctx, schema); err != nil {
		return fail(err)
	}
	whole, clean, was, now := int64(0), int64(0), int64(0), boot()
	for name, into := range map[string]*int64{factWhole: &whole, factClean: &clean, factBoot: &was} {
		if err := db.QueryRowContext(ctx, "SELECT coalesce((SELECT value FROM facts WHERE name = ?), 0)", name).Scan(into); err != nil {
			return fail(err)
		}
	}
	t.whole = !t.broken && (whole == 1 && clean == 1 || t.fresh)
	t.fresh = false
	t.fromTime = t.now()
	if clean == 0 && was != 0 && was != now {
		if err := put(ctx, db, factCut, 1); err != nil {
			return fail(err)
		}
	}
	if err := errors.Join(put(ctx, db, factBoot, now), put(ctx, db, factClean, 0)); err != nil {
		return fail(err)
	}
	whole = 0
	if t.whole {
		whole = 1
	}
	if err := put(ctx, db, factWhole, whole); err != nil {
		return fail(err)
	}
	for name := range t.writes {
		if _, err := db.ExecContext(ctx, markSQL, name); err != nil {
			return fail(err)
		}
	}
	if err := flush(ctx, db); err != nil {
		return fail(err)
	}
	// Dates of a wrong clock would hold a name back for ever.
	if _, err := db.ExecContext(ctx, "UPDATE names SET after = min(after, ?1), last = min(last, ?1) WHERE after > ?1 OR last > ?1", t.now().Add(t.settle).Unix()); err != nil {
		return fail(err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE names SET loose = CASE WHEN open = 1 THEN ?1 ELSE min(loose, ?1) END, open = 0 WHERE open = 1 OR loose > ?1", t.now().Add(t.settle).Unix()); err != nil {
		return fail(err)
	}
	t.db = db
	return nil
}

func put(ctx context.Context, db *sql.DB, fact string, value int64) error {
	_, err := db.ExecContext(ctx, "INSERT INTO facts (name, value) VALUES (?, ?) ON CONFLICT (name) DO UPDATE SET value = excluded.value", fact, value)
	return err
}

func flush(ctx context.Context, db *sql.DB) error {
	var busy, all, done int
	return db.QueryRowContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &all, &done)
}

// close ends the list. Writes that still run may happen later, so their names are copied once more then.
func (t *table) close(clean bool) error {
	ctx := context.Background()
	t.mu.Lock()
	defer t.mu.Unlock()
	t.shut = true
	if t.db == nil {
		return nil
	}
	var err error
	if clean && !t.broken {
		for name := range t.writes {
			_, e := t.db.ExecContext(ctx, "UPDATE names SET todo = 1, last = ? WHERE name = ?", t.now().Add(t.settle).Unix(), name)
			err = errors.Join(err, e)
		}
		if err == nil {
			err = flush(ctx, t.db)
		}
		if err == nil {
			err = put(ctx, t.db, factClean, 1)
		}
	}
	err = errors.Join(err, t.db.Close())
	t.db = nil
	return err
}

// lose wants mu held. Whatever is missing now is only found by a compare.
func (t *table) lose(err error) {
	t.whole = false
	t.losses++
	if !t.broken {
		t.broken = true
		t.log.Error("a change was not written into the list of a move", "err", err)
	}
}

const markSQL = "INSERT INTO names (name, todo) VALUES (?, 1) ON CONFLICT (name) DO UPDATE SET todo = 1"

func (t *table) Begin(name string) {
	if strings.HasPrefix(name, objects.Mark) {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	w := t.writes[name]
	if w == nil {
		w = &running{since: t.now()}
		t.writes[name] = w
	}
	w.n++
	if _, there := t.claims[name]; there {
		t.claims[name] = true
	}
	if t.db == nil || t.shut {
		t.lose(errTable)
		return
	}
	if _, err := t.db.ExecContext(context.Background(), markSQL, name); err != nil {
		t.lose(err)
	}
}

func (t *table) End(name string, clear bool) {
	if strings.HasPrefix(name, objects.Mark) {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if w := t.writes[name]; w != nil {
		if w.n--; w.n <= 0 {
			delete(t.writes, name)
		}
	}
	if _, there := t.claims[name]; there {
		t.claims[name] = true
	}
	if clear {
		return
	}
	if t.db == nil || t.shut {
		t.lose(errTable)
		return
	}
	if _, err := t.db.ExecContext(context.Background(), "INSERT INTO names (name, todo, last) VALUES (?1, 1, ?2) ON CONFLICT (name) DO UPDATE SET todo = 1, last = ?2", name, t.now().Add(t.settle).Unix()); err != nil {
		t.lose(err)
	}
}

// oldest is when the oldest write that runs began.
func (t *table) oldest() (time.Time, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	var at time.Time
	for _, w := range t.writes {
		if at.IsZero() || w.since.Before(at) {
			at = w.since
		}
	}
	return at, !at.IsZero()
}

func (t *table) do(ctx context.Context, query string, args ...any) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.db == nil {
		return errTable
	}
	if _, err := t.db.ExecContext(ctx, query, args...); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		t.lose(err)
		return errors.Join(errTable, err)
	}
	return nil
}

func (t *table) reader() (*sql.DB, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.db == nil || t.broken {
		return nil, errTable
	}
	return t.db, nil
}

func (t *table) number(ctx context.Context, query string, args ...any) (int64, error) {
	db, err := t.reader()
	if err != nil {
		return 0, err
	}
	var n int64
	if err := db.QueryRowContext(ctx, query, args...).Scan(&n); err != nil {
		return 0, failed(ctx, err)
	}
	return n, nil
}

func failed(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return errors.Join(errTable, err)
}

func (t *table) fact(ctx context.Context, name string) (int64, error) {
	return t.number(ctx, "SELECT coalesce((SELECT value FROM facts WHERE name = ?), 0)", name)
}

func (t *table) setFact(ctx context.Context, name string, value int64) error {
	return t.do(ctx, "INSERT INTO facts (name, value) VALUES (?, ?) ON CONFLICT (name) DO UPDATE SET value = excluded.value", name, value)
}

type amounts struct{ files, bytes, todo, todoBytes, again, waits int64 }

func (t *table) amounts(ctx context.Context) (amounts, error) {
	var a amounts
	db, err := t.reader()
	if err != nil {
		return a, err
	}
	if err := db.QueryRowContext(ctx, "SELECT count(*), coalesce(sum(size), 0) FROM names").Scan(&a.files, &a.bytes); err != nil {
		return a, failed(ctx, err)
	}
	return a, t.open2(ctx, db, &a)
}

// open2 counts what is on the list, which is quick however many names there are.
func (*table) open2(ctx context.Context, db *sql.DB, a *amounts) error {
	err := db.QueryRowContext(ctx, "SELECT count(*), coalesce(sum(size), 0), coalesce(sum(copied), 0) FROM names WHERE todo = 1").Scan(&a.todo, &a.todoBytes, &a.again)
	if err == nil {
		err = db.QueryRowContext(ctx, "SELECT count(*) FROM names WHERE after > 0").Scan(&a.waits)
	}
	if err != nil {
		return failed(ctx, err)
	}
	return nil
}

func (t *table) left(ctx context.Context) (amounts, error) {
	var a amounts
	db, err := t.reader()
	if err != nil {
		return a, err
	}
	return a, t.open2(ctx, db, &a)
}

// ways are the columns of the side it is copied from and to.
func ways(back bool) (src, dst string) {
	if back {
		return "b", "a"
	}
	return "a", "b"
}

func (t *table) read(ctx context.Context, back bool, where string, args ...any) ([]row, error) {
	db, err := t.reader()
	if err != nil {
		return nil, err
	}
	src, dst := ways(back)
	rows, err := db.QueryContext(ctx, "SELECT name, size, "+src+"_tag, "+src+"_at, "+dst+"_tag, copied FROM names WHERE "+where, args...)
	if err != nil {
		return nil, failed(ctx, err)
	}
	defer func() { _ = rows.Close() }()
	out := []row{}
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.name, &r.size, &r.srcTag, &r.srcAt, &r.dstTag, &r.copied); err != nil {
			return nil, failed(ctx, err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, failed(ctx, err)
	}
	return out, nil
}

// take claims names of the list behind after for copying. A name with a write that runs, or whose last copy may still
// arrive, waits. final also takes those of which the app does not know whether they were written.
func (t *table) take(ctx context.Context, back bool, after string, most int, final bool) (got []row, next string, err error) {
	where := "todo = 1 AND name > ?1 ORDER BY name LIMIT ?2"
	if final {
		where = "(todo = 1 OR last > 0) AND name > ?1 ORDER BY name LIMIT ?2"
	}
	all, err := t.read(ctx, back, where, after, most)
	if err != nil || len(all) == 0 {
		return nil, "", err
	}
	late, err := t.late(ctx, after, all[len(all)-1].name)
	if err != nil {
		return nil, "", err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, r := range all {
		_, there := t.claims[r.name]
		if there || t.writes[r.name] != nil || late[r.name] {
			continue
		}
		t.claims[r.name] = false
		got = append(got, r)
	}
	return got, all[len(all)-1].name, nil
}

func (t *table) late(ctx context.Context, after, to string) (map[string]bool, error) {
	rows, err := t.read(ctx, false, "after > ?1 AND name > ?2 AND name <= ?3", t.now().Unix(), after, to)
	out := map[string]bool{}
	for _, r := range rows {
		out[r.name] = true
	}
	return out, err
}

func (t *table) drop(name string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.claims, name)
}

// doubt keeps a name on the list until a write nobody answered can no longer arrive at the side it is copied to.
func (t *table) doubt(name string) error {
	defer t.drop(name)
	return t.do(context.Background(), "UPDATE names SET todo = 1, after = ? WHERE name = ?", t.now().Add(t.settle).Unix(), name)
}

// done writes down that both sides are the same, and strikes the name off unless it changed meanwhile.
func (t *table) done(back bool, r row) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	changed := t.claims[r.name]
	delete(t.claims, r.name)
	if t.db == nil {
		return errTable
	}
	src, dst := ways(back)
	todo := 0
	if changed {
		todo = 1
	}
	query := "UPDATE names SET size = ?, " + src + "_tag = ?, " + src + "_at = ?, " + dst + "_tag = ?, " + dst + "_at = 0, copied = 1, after = 0, open = 0, loose = CASE WHEN loose > ? THEN loose ELSE 0 END, todo = ? WHERE name = ?"
	now := t.now().Unix()
	args := []any{r.size, r.srcTag, r.srcAt, r.dstTag, now, todo, r.name}
	if r.srcTag == "" && !changed {
		query, args = "DELETE FROM names WHERE name = ? AND last = 0 AND loose <= ?", []any{r.name, now}
	}
	ctx := context.Background()
	res, err := t.db.ExecContext(ctx, query, args...)
	if err == nil && r.srcTag == "" && !changed {
		if n, e := res.RowsAffected(); e == nil && n == 0 {
			_, err = t.db.ExecContext(ctx, "UPDATE names SET size = 0, a_tag = '', a_at = 0, b_tag = '', b_at = 0, copied = 1, after = 0, todo = 0 WHERE name = ?", r.name)
		}
	}
	if err != nil {
		t.lose(err)
		return errors.Join(errTable, err)
	}
	return nil
}

// settled puts names back on the list whose write without an answer had time enough to happen.
func (t *table) settled(ctx context.Context) error {
	return t.do(ctx, "UPDATE names SET todo = 1, last = 0 WHERE last > 0 AND last <= ?", t.now().Unix())
}

// turned is called once after the switch: what may still be written to the side that was left is written over by the way back.
func (t *table) turned(ctx context.Context) error {
	if n, err := t.fact(ctx, factTurned); err != nil || n != 0 {
		return err
	}
	return t.many(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE names SET todo = 1, last = 0 WHERE last > 0")
		if err == nil {
			_, err = tx.ExecContext(ctx, "INSERT INTO facts (name, value) VALUES (?, 1) ON CONFLICT (name) DO UPDATE SET value = 1", factTurned)
		}
		return err
	})
}

func (t *table) many(ctx context.Context, do func(tx *sql.Tx) error) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.db == nil {
		return errTable
	}
	tx, err := t.db.BeginTx(ctx, nil)
	if err == nil {
		if err = do(tx); err == nil {
			err = tx.Commit()
		} else {
			_ = tx.Rollback()
		}
	}
	if err != nil && ctx.Err() == nil {
		t.lose(err)
		return errors.Join(errTable, err)
	}
	return err
}

func each(ctx context.Context, tx *sql.Tx, query string, all []objects.Object, args func(o objects.Object) []any) error {
	st, err := tx.PrepareContext(ctx, query)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()
	for _, o := range all {
		if strings.HasPrefix(o.Key, objects.Mark) {
			continue
		}
		if _, err := st.ExecContext(ctx, args(o)...); err != nil {
			return err
		}
	}
	return nil
}

// found adds names of the first list.
func (t *table) found(ctx context.Context, all []objects.Object) error {
	return t.many(ctx, func(tx *sql.Tx) error {
		return each(ctx, tx, "INSERT INTO names (name, size, todo) VALUES (?, ?, 1) ON CONFLICT (name) DO UPDATE SET size = CASE WHEN copied = 0 THEN excluded.size ELSE size END", all,
			func(o objects.Object) []any { return []any{o.Key, o.Size} })
	})
}

func unix(at time.Time) int64 {
	if at.IsZero() {
		return 0
	}
	return at.Unix()
}

// seen notes what a list of a compare says, of the side it is copied from or to.
func (t *table) seen(ctx context.Context, round int64, from bool, all []objects.Object) error {
	return t.many(ctx, func(tx *sql.Tx) error {
		if from {
			return each(ctx, tx, `INSERT INTO names (name, size, todo, l_round, l_tag, l_size, l_at) VALUES (?1, ?2, 1, ?3, ?4, ?2, ?5)
				ON CONFLICT (name) DO UPDATE SET l_round = ?3, l_tag = ?4, l_size = ?2, l_at = ?5`, all,
				func(o objects.Object) []any { return []any{o.Key, o.Size, round, o.ETag, unix(o.Changed)} })
		}
		return each(ctx, tx, "INSERT INTO names (name, todo, m_round, m_tag) VALUES (?1, 1, ?2, ?3) ON CONFLICT (name) DO UPDATE SET m_round = ?2, m_tag = ?3", all,
			func(o objects.Object) []any { return []any{o.Key, round, o.ETag} })
	})
}

// strange are names behind after whose lists do not say what the table says. Without to only one side was listed.
func (t *table) strange(ctx context.Context, back bool, round int64, to bool, after string, most int) ([]row, error) {
	src, dst := ways(back)
	r := strconv.FormatInt(round, 10)
	there := "l_round = " + r + " AND l_tag = " + src + "_tag AND l_size = size AND (" + src + "_at = 0 OR l_at = " + src + "_at)"
	gone := "l_round <> " + r
	if to {
		there += " AND m_round = " + r + " AND m_tag = " + dst + "_tag"
		gone += " AND m_round <> " + r
	}
	return t.read(ctx, back, "todo = 0 AND name > ?1 AND NOT (CASE WHEN "+src+"_tag <> '' THEN "+there+" ELSE "+gone+" END) ORDER BY name LIMIT ?2", after, most)
}

func (t *table) again(ctx context.Context, name string) error { return t.do(ctx, markSQL, name) }

// trust says that a compare which began then, with this many losses before, was whole.
func (t *table) trust(ctx context.Context, began time.Time, losses int) error {
	t.mu.Lock()
	ok := !t.broken && t.losses == losses && (t.whole || began.Sub(t.fromTime) >= t.settle)
	t.mu.Unlock()
	if !ok {
		return nil
	}
	if err := t.setFact(ctx, factWhole, 1); err != nil {
		return err
	}
	if err := t.do(ctx, "UPDATE names SET loose = 0 WHERE loose > 0 AND loose <= ? AND todo = 0 AND b_tag <> ''", began.Unix()); err != nil {
		return err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.whole = t.losses == losses
	return nil
}

func (t *table) state() (whole bool, from time.Time, losses int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.whole && !t.broken, t.fromTime, t.losses
}
