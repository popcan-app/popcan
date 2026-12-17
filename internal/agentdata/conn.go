package agentdata

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/popcan-app/popcan/internal/sqlview"
	"github.com/popcan-app/popcan/internal/store/db"
)

// MaxReaders is how many statements may read one file at a time.
const MaxReaders = 4

// reader is a connection that cannot change the file.
type reader struct {
	db   *sql.DB
	c    *sql.Conn
	mode atomic.Int32
}

func (r *reader) close() error {
	_ = r.c.Close()
	return r.db.Close()
}

// conn is one open file: the writer, which statements take turns on, and the readers, which never wait for it.
type conn struct {
	path string

	mu   sync.Mutex
	db   *sql.DB
	c    *sql.Conn
	mode atomic.Int32

	idle chan *reader
	made chan struct{}
	dead atomic.Bool

	// used and refs belong to Store.mu.
	used time.Time
	refs int
}

type Store struct {
	dir    string
	now    func() time.Time
	mu     sync.Mutex
	free   *sync.Cond
	open   map[string]*conn
	frozen map[Owner]int

	policies *db.Queries
	changed  atomic.Pointer[func(Owner)]
}

func New(dir string, now func() time.Time) *Store {
	s := &Store{dir: dir, now: now, open: map[string]*conn{}, frozen: map[Owner]int{}}
	s.free = sync.NewCond(&s.mu)
	return s
}

// OnChange is called after every write that changed a file of an owner.
func (s *Store) OnChange(f func(Owner)) { s.changed.Store(&f) }

func (s *Store) told(o Owner, wrote bool, err error) {
	if f := s.changed.Load(); wrote && err == nil && f != nil {
		(*f)(o)
	}
}

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var errs []error
	for k, c := range s.open {
		errs = append(errs, c.close())
		delete(s.open, k)
	}
	return errors.Join(errs...)
}

func (s *Store) path(o Owner, file string) string {
	return filepath.Join(s.dir, o.Kind, o.ID, file+".db")
}

// conn opens a file or answers the one that is open. The caller gives it back with release.
func (s *Store) conn(ctx context.Context, o Owner, file string, create bool) (*conn, error) {
	if !o.Valid() {
		return nil, fmt.Errorf("%w: owner %s", ErrInvalid, truncName(o.String()))
	}
	if !ValidFile(file) {
		return nil, FileError(file)
	}
	key := o.String() + "/" + file
	s.mu.Lock()
	defer s.mu.Unlock()
	for s.frozen[o] > 0 {
		s.free.Wait()
	}
	if c, ok := s.open[key]; ok {
		c.used = s.now()
		c.refs++
		return c, nil
	}
	p := s.path(o, file)
	if err := finishRestore(p); err != nil {
		return nil, ErrFailed
	}
	// Left by a migration that the server stopped in the middle of: SQLite itself takes that one back.
	if err := os.Remove(p + copySuffix); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, ErrFailed
	}
	if _, err := os.Stat(p); err != nil {
		if !create {
			return nil, ErrNotFound
		}
		files, _ := s.files(o)
		if len(files) >= MaxFiles {
			return nil, fmt.Errorf("%w: files", ErrTooLarge)
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			return nil, ErrFailed
		}
	}
	for len(s.open) >= MaxOpen {
		oldest := ""
		for k, c := range s.open {
			if c.refs == 0 && (oldest == "" || c.used.Before(s.open[oldest].used)) {
				oldest = k
			}
		}
		if oldest == "" {
			break
		}
		_ = s.open[oldest].close()
		delete(s.open, oldest)
	}
	c := &conn{path: p, used: s.now(), refs: 1, idle: make(chan *reader, MaxReaders), made: make(chan struct{}, MaxReaders)}
	if err := c.openWriter(ctx); err != nil {
		return nil, err
	}
	s.open[key] = c
	return c, nil
}

func (s *Store) release(c *conn) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c.refs--; c.refs == 0 {
		s.free.Broadcast()
	}
}

// freeze closes an owner's files when nobody uses them and keeps them closed until the answer is called.
func (s *Store) freeze(o Owner) func() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.frozen[o]++
	prefix := o.String() + "/"
	for busy := true; busy; {
		busy = false
		for k, c := range s.open {
			if !strings.HasPrefix(k, prefix) {
				continue
			}
			if c.refs > 0 {
				busy = true
				continue
			}
			_ = c.close()
			delete(s.open, k)
		}
		if busy {
			s.free.Wait()
		}
	}
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.frozen[o]--; s.frozen[o] == 0 {
			delete(s.frozen, o)
		}
		s.free.Broadcast()
	}
}

func dial(ctx context.Context, path, extra string, mode func() Mode) (*sql.DB, *sql.Conn, error) {
	dsn := fmt.Sprintf("file:%s?_defensive=1&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=max_page_count(%d)&_pragma=trusted_schema(0)%s", path, maxPages(path), extra)
	d, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, nil, ErrFailed
	}
	d.SetMaxOpenConns(1)
	c, err := d.Conn(context.WithoutCancel(ctx))
	if err != nil {
		_ = d.Close()
		return nil, nil, ErrFailed
	}
	if err := sqlview.Configure(c, mode); err != nil {
		_ = c.Close()
		_ = d.Close()
		return nil, nil, ErrFailed
	}
	return d, c, nil
}

func (c *conn) openWriter(ctx context.Context) error {
	var err error
	c.db, c.c, err = dial(ctx, c.path, "", func() Mode { return Mode(c.mode.Load()) })
	return err
}

func (c *conn) close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.dead.Store(true)
	defer c.drain()()
	return c.closeWriter()
}

// drain closes the readers when their statements are over and lets no new one open until the answer is called.
func (c *conn) drain() func() {
	for range MaxReaders {
		select {
		case r := <-c.idle:
			if r.c != nil {
				_ = r.close()
			}
		case c.made <- struct{}{}:
		}
	}
	return func() {
		for range MaxReaders {
			<-c.made
		}
	}
}

func (c *conn) closeWriter() error {
	if c.c == nil {
		return nil
	}
	_ = c.c.Close()
	err := c.db.Close()
	c.c, c.db = nil, nil
	return err
}

func (c *conn) withReader(ctx context.Context, f func(r *reader) error) error {
	var r *reader
	select {
	case r = <-c.idle:
	default:
		select {
		case r = <-c.idle:
		case c.made <- struct{}{}:
			r = &reader{}
		case <-ctx.Done():
			return fmt.Errorf("%w: time limit", ErrTooLarge)
		}
	}
	defer func() { c.idle <- r }()
	if c.dead.Load() {
		return ErrFailed
	}
	if r.c == nil {
		var err error
		if r.db, r.c, err = dial(ctx, c.path, "&_pragma=query_only(1)", func() Mode { return Mode(r.mode.Load()) }); err != nil {
			return err
		}
	}
	return f(r)
}

func (c *conn) read(ctx context.Context, q string, args []any) (out Result, err error) {
	rerr := c.withReader(ctx, func(r *reader) error {
		out, err = sqlview.Query(ctx, r.c, q, args, sqlview.Options{})
		return err
	})
	return out, rerr
}

// control runs a statement of Popcan's own on the writer. It needs mu.
func (c *conn) control(ctx context.Context, q string) error {
	m := c.mode.Swap(int32(modeCopy))
	defer c.mode.Store(m)
	_, err := c.c.ExecContext(ctx, q)
	return err
}

func (c *conn) number(ctx context.Context, q string) (int64, error) {
	m := c.mode.Swap(int32(modeCopy))
	defer c.mode.Store(m)
	var n int64
	err := c.c.QueryRowContext(ctx, q).Scan(&n)
	return n, err
}

// write runs f in one transaction of the writer and says whether it changed the file. A change counts up the
// file's data version in the same transaction.
func (c *conn) write(ctx context.Context, mode Mode, f func(ctx context.Context, w *sql.Conn) error) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.writeLocked(ctx, mode, f)
}

func (c *conn) writeLocked(ctx context.Context, mode Mode, f func(ctx context.Context, w *sql.Conn) error) (bool, error) {
	if c.c == nil {
		return false, ErrFailed
	}
	c.mode.Store(int32(mode))
	begin := "BEGIN IMMEDIATE"
	if mode == ModeRead {
		begin = "BEGIN"
	}
	if err := c.control(ctx, begin); err != nil {
		return false, sqlview.MapErr(err)
	}
	fail := func(err error) (bool, error) {
		_ = c.control(context.WithoutCancel(ctx), "ROLLBACK")
		return false, err
	}
	before, err := c.marks(ctx)
	if err != nil {
		return fail(sqlview.MapErr(err))
	}
	if err := f(ctx, c.c); err != nil {
		return fail(err)
	}
	after, err := c.marks(ctx)
	if err != nil {
		return fail(sqlview.MapErr(err))
	}
	if before != after {
		if err := c.countUp(ctx); err != nil {
			return fail(sqlview.MapErr(err))
		}
	}
	if err := c.control(ctx, "COMMIT"); err != nil {
		return fail(sqlview.MapErr(err))
	}
	return before != after, nil
}

func (c *conn) marks(ctx context.Context) (m [2]int64, err error) {
	if m[0], err = c.number(ctx, "SELECT total_changes()"); err == nil {
		m[1], err = c.number(ctx, "PRAGMA schema_version")
	}
	return m, err
}

// countUp moves the data version, which the application_id of the file's header holds. It starts at a random
// number, so a file that is made again never has a version its predecessor had.
func (c *conn) countUp(ctx context.Context) error {
	n, err := c.number(ctx, "PRAGMA application_id")
	if err != nil {
		return err
	}
	if n++; n <= 1 || n > maxVersion {
		n = 1 + rand.Int64N(maxVersion/2)
	}
	return c.control(ctx, fmt.Sprintf("PRAGMA application_id = %d", n))
}

const maxVersion = 1<<31 - 1

// Versions is the data version of every file of an owner. It counts up with each write that changed something.
func (s *Store) Versions(ctx context.Context, o Owner) (map[string]int64, error) {
	if !o.Valid() {
		return nil, ErrInvalid
	}
	files, err := s.files(o)
	if err != nil {
		return nil, err
	}
	out := make(map[string]int64, len(files))
	for _, f := range files {
		n, err := s.version(ctx, o, f.Name)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out[f.Name] = n
	}
	return out, nil
}

func (s *Store) version(ctx context.Context, o Owner, file string) (n int64, err error) {
	c, err := s.conn(ctx, o, file, false)
	if err != nil {
		return 0, err
	}
	defer s.release(c)
	err = c.withReader(ctx, func(r *reader) error {
		r.mode.Store(int32(modeCopy))
		defer r.mode.Store(int32(ModeRead))
		if err := r.c.QueryRowContext(ctx, "PRAGMA application_id").Scan(&n); err != nil {
			return sqlview.MapErr(err)
		}
		return nil
	})
	return n, err
}
