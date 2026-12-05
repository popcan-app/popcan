package appdata_test

import (
	"archive/tar"
	"bytes"
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/appdata"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/sqlview"
)

const dev, pkg = "dabc", "com.example.notes"

type entry struct {
	name string
	typ  byte
	data []byte
	size int64
}

func archive(t testing.TB, entries ...entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, e := range entries {
		h := &tar.Header{Name: e.name, Typeflag: e.typ, Mode: 0o660, Size: int64(len(e.data)), Format: tar.FormatPAX}
		if e.typ == 0 {
			h.Typeflag = tar.TypeReg
		}
		if e.typ == tar.TypeSymlink {
			h.Linkname = "/etc/passwd"
			h.Size = 0
		}
		if e.typ == tar.TypeDir {
			h.Size = 0
		}
		if e.size > 0 {
			h.Size = e.size
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if len(e.data) > 0 && h.Size > 0 {
			if _, err := tw.Write(e.data[:min(int64(len(e.data)), h.Size)]); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil && entries[len(entries)-1].size == 0 {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func walDB(t *testing.T) (main, wal []byte) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "w.db")
	db, err := sql.Open("sqlite", "file:"+p+"?_pragma=journal_mode(WAL)&_pragma=wal_autocheckpoint(0)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, q := range []string{
		"CREATE TABLE offers (id INTEGER PRIMARY KEY, title TEXT, meta TEXT, banner BLOB)",
		`INSERT INTO offers (title, meta, banner) VALUES ('Double points', '{"tier":"gold"}', x'89504E470D0A1A0A0000000D49484452'), ('Fresh bread', NULL, NULL)`,
		"PRAGMA user_version = 27",
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	main, _ = os.ReadFile(p)
	wal, _ = os.ReadFile(p + "-wal")
	if len(wal) == 0 {
		t.Fatal("no wal")
	}
	return main, wal
}

func newStore(t *testing.T, o appdata.Options) *appdata.Store {
	t.Helper()
	o.Dir = filepath.Join(t.TempDir(), "appdata")
	o.Now = func() time.Time { return time.Unix(1765263600, 0) }
	return appdata.New(o)
}

func notes(t testing.TB) []byte {
	t.Helper()
	b, err := deviceapitest.SQLite("CREATE TABLE notes (id INTEGER PRIMARY KEY, body TEXT)", "INSERT INTO notes (body) VALUES ('a'), ('b')")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestRefreshAndRead(t *testing.T) {
	var audits []string
	s := newStore(t, appdata.Options{Audit: func(_ context.Context, action, target, detail string) {
		audits = append(audits, action+" "+target+" "+detail)
	}})
	ctx := t.Context()
	main, wal := walDB(t)
	tarball := archive(t,
		entry{name: "data/", typ: tar.TypeDir},
		entry{name: "data/databases/greenleaf.db", data: main},
		entry{name: "data/databases/greenleaf.db-wal", data: wal},
		entry{name: "data/databases/greenleaf.db-shm", data: make([]byte, 32768)},
		entry{name: "data/databases/renamed.db", data: []byte("this is not a database at all, only text")},
		entry{name: "data/databases/link.db", typ: tar.TypeSymlink},
		entry{name: "data/shared_prefs/prefs.xml", data: []byte("<map/>")},
		entry{name: "user_de/databases/de.db", data: notes(t)},
	)
	m, err := s.Refresh(ctx, dev, pkg, bytes.NewReader(tarball))
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Databases) != 2 || m.Databases[0].Path != "data/databases/greenleaf.db" || !m.Databases[0].WAL || m.Databases[0].UserVersion != 27 || m.Skipped != 1 || m.CopiedAt != 1765263600 {
		t.Fatalf("%+v", m)
	}
	if len(audits) != 1 || !strings.HasPrefix(audits[0], "appdata.copy dabc/com.example.notes {") || strings.Contains(audits[0], "Double") {
		t.Fatalf("%q", audits)
	}
	tables, err := s.Tables(ctx, dev, pkg, "data/databases/greenleaf.db")
	if err != nil || len(tables) != 1 || tables[0].Name != "offers" || tables[0].Rows != 2 {
		t.Fatalf("WAL changes must be merged: %+v %v", tables, err)
	}
	rows, err := s.Rows(ctx, dev, pkg, "data/databases/greenleaf.db", "offers", 10, 0)
	if err != nil || len(rows.Rows) != 2 || rows.Rows[0][1] != "Double points" {
		t.Fatal(rows, err)
	}
	if b, ok := rows.Rows[0][3].(sqlview.Blob); !ok || b.Blob != 16 || b.Mime != "image/png" || len(b.Head) != 16 {
		t.Fatalf("%+v", rows.Rows[0][3])
	}
	r, err := s.Query(ctx, dev, pkg, "user_de/databases/de.db", "SELECT count(*) AS n FROM notes")
	if err != nil || r.Rows[0][0] != int64(2) {
		t.Fatal(r, err)
	}
	copies, err := s.Copies(dev)
	if err != nil || len(copies) != 1 || copies[0].Package != pkg {
		t.Fatal(copies, err)
	}
	f, d, err := s.Open(dev, pkg, "data/databases/greenleaf.db")
	if err != nil {
		t.Fatal(err)
	}
	head := make([]byte, 16)
	_, _ = io.ReadFull(f, head)
	_ = f.Close()
	if string(head) != "SQLite format 3\x00" || d.Size == 0 {
		t.Fatal("download is not the database")
	}
	if _, err := s.Tables(ctx, dev, pkg, "data/databases/renamed.db"); !errors.Is(err, appdata.ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := s.Tables(ctx, dev, "com.example.other", "data/x.db"); !errors.Is(err, appdata.ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := s.Tables(ctx, "../x", pkg, "data/x.db"); !errors.Is(err, appdata.ErrInvalid) {
		t.Fatal(err)
	}
	if err := s.Forget(dev); err != nil {
		t.Fatal(err)
	}
	if c, _ := s.Copies(dev); len(c) != 0 {
		t.Fatal(c)
	}
}

func TestReadOnlyQueries(t *testing.T) {
	s := newStore(t, appdata.Options{})
	ctx := t.Context()
	big, err := deviceapitest.SQLite(
		"CREATE TABLE t (id INTEGER PRIMARY KEY, v TEXT)",
		"WITH RECURSIVE c(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM c WHERE x < 1500) INSERT INTO t (v) SELECT printf('%.70000c', 'x') FROM c WHERE x <= 70",
		"WITH RECURSIVE c(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM c WHERE x < 1500) INSERT INTO t (v) SELECT 'r' || x FROM c",
		`CREATE TABLE "we""ird]; DROP" (a)`,
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Refresh(ctx, dev, pkg, bytes.NewReader(archive(t, entry{name: "data/databases/t.db", data: big}))); err != nil {
		t.Fatal(err)
	}
	const db = "data/databases/t.db"
	for _, q := range []string{
		"DELETE FROM t",
		"UPDATE t SET v = 'x'",
		"DROP TABLE t",
		"ATTACH DATABASE '/tmp/x.db' AS x",
		"PRAGMA writable_schema = 1",
		"PRAGMA journal_mode = WAL",
		"VACUUM",
		"SELECT load_extension('/tmp/x')",
	} {
		if _, err := s.Query(ctx, dev, pkg, db, q); !errors.Is(err, sqlview.ErrDenied) {
			t.Errorf("%s: %v", q, err)
		}
	}
	r, err := s.Query(ctx, dev, pkg, db, "SELECT * FROM t")
	if err != nil || !r.Truncated || len(r.Rows) >= 1570 {
		t.Fatal("results are not capped", err, len(r.Rows))
	}
	if v, _ := r.Rows[0][1].(string); len(v) > sqlview.MaxCellBytes {
		t.Fatal("cell not cut")
	}
	tables, err := s.Tables(ctx, dev, pkg, db)
	if err != nil || len(tables) != 2 {
		t.Fatal(tables, err)
	}
	if _, err := s.Rows(ctx, dev, pkg, db, `we"ird]; DROP`, 5, 0); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.Query(ctx, dev, pkg, db, "SELECT count(*) FROM t"); n.Rows[0][0] != int64(1570) {
		t.Fatal("copy changed", n)
	}
}

func TestHostileArchives(t *testing.T) {
	ok := notes(t)
	bigWAL := make([]byte, 32+24+512)
	binary.BigEndian.PutUint32(bigWAL, 0x377f0682)
	binary.BigEndian.PutUint32(bigWAL[8:], 512)
	binary.BigEndian.PutUint32(bigWAL[32:], 0x7fffffff)
	truncated := archive(t, entry{name: "data/databases/a.db", data: ok})
	truncated = truncated[:len(truncated)-1024]
	cases := []struct {
		name string
		o    appdata.Options
		tar  []byte
		want error
		dbs  int
	}{
		{"dot dot", appdata.Options{}, archive(t, entry{name: "data/../../etc/a.db", data: ok}), appdata.ErrInvalid, 0},
		{"absolute", appdata.Options{}, archive(t, entry{name: "/data/a.db", data: ok}), appdata.ErrInvalid, 0},
		{"outside the parts", appdata.Options{}, archive(t, entry{name: "external/a.db", data: ok}), appdata.ErrInvalid, 0},
		{"bidi name", appdata.Options{}, archive(t, entry{name: "data/a\u202e.db", data: ok}), appdata.ErrInvalid, 0},
		{"symlink", appdata.Options{}, archive(t, entry{name: "data/a.db", typ: tar.TypeSymlink}), nil, 0},
		{"hard link", appdata.Options{}, archive(t, entry{name: "data/a.db", typ: tar.TypeLink}), nil, 0},
		{"fifo", appdata.Options{}, archive(t, entry{name: "data/a.db", typ: tar.TypeFifo}), nil, 0},
		{"not sqlite", appdata.Options{}, archive(t, entry{name: "data/a.db", data: bytes.Repeat([]byte("x"), 4096)}), nil, 0},
		{"magic but garbage", appdata.Options{}, archive(t, entry{name: "data/a.db", data: append([]byte("SQLite format 3\x00"), bytes.Repeat([]byte{0xff}, 4096)...)}), nil, 0},
		{"huge entry", appdata.Options{MaxFileBytes: 1024}, archive(t, entry{name: "data/a.db", data: ok}), nil, 0},
		{"package cap", appdata.Options{MaxPackageBytes: int64(len(ok)) + 10}, archive(t, entry{name: "data/a.db", data: ok}, entry{name: "data/b.db", data: ok}), nil, 1},
		{"stream cap", appdata.Options{MaxStreamBytes: 2048}, archive(t, entry{name: "data/a.db", data: ok}), appdata.ErrTooLarge, 0},
		{"entries cap", appdata.Options{MaxEntries: 2}, archive(t, entry{name: "data/", typ: tar.TypeDir}, entry{name: "data/x/", typ: tar.TypeDir}, entry{name: "data/y/", typ: tar.TypeDir}), appdata.ErrTooLarge, 0},
		{"databases cap", appdata.Options{MaxDatabases: 1}, archive(t, entry{name: "data/a.db", data: ok}, entry{name: "data/b.db", data: ok}), nil, 1},
		{"no end of archive", appdata.Options{}, truncated, appdata.ErrIncomplete, 0},
		{"cut inside a file", appdata.Options{}, archive(t, entry{name: "data/a.db", data: ok})[:1200], appdata.ErrIncomplete, 0},
		{"header lies about size", appdata.Options{}, archive(t, entry{name: "data/a.db", data: ok, size: 1 << 30})[:4096], appdata.ErrIncomplete, 0},
		{"wal points past the cap", appdata.Options{}, archive(t, entry{name: "data/a.db", data: ok}, entry{name: "data/a.db-wal", data: bigWAL}), nil, 1},
		{"duplicate names", appdata.Options{}, archive(t, entry{name: "data/a.db", data: ok}, entry{name: "data/a.db", data: ok}), nil, 1},
		{"not a tar", appdata.Options{}, []byte("<html>hello</html>"), appdata.ErrIncomplete, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newStore(t, c.o)
			m, err := s.Refresh(t.Context(), dev, pkg, bytes.NewReader(c.tar))
			if !errors.Is(err, c.want) {
				t.Fatalf("got %v want %v", err, c.want)
			}
			if err == nil && len(m.Databases) != c.dbs {
				t.Fatalf("%+v", m)
			}
		})
	}
}

func TestCopyHoldsOnlyItsDatabases(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "appdata")
	s := appdata.New(appdata.Options{Dir: dir})
	_, wal := walDB(t)
	tarball := archive(t, entry{name: "data/a.db", data: notes(t)}, entry{name: "data/orphan.db-wal", data: wal})
	if _, err := s.Refresh(t.Context(), dev, pkg, bytes.NewReader(tarball)); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(dir, dev, pkg))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if strings.Join(names, ",") != "1.db,manifest.json" {
		t.Fatal(names)
	}
}

func TestFailedRefreshKeepsTheLastCopy(t *testing.T) {
	s := newStore(t, appdata.Options{MaxStoreBytes: 64 << 10})
	ctx := t.Context()
	good := archive(t, entry{name: "data/a.db", data: notes(t)})
	if _, err := s.Refresh(ctx, dev, pkg, bytes.NewReader(good)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Refresh(ctx, dev, pkg, bytes.NewReader(archive(t, entry{name: "../x", data: notes(t)}))); !errors.Is(err, appdata.ErrInvalid) {
		t.Fatal(err)
	}
	if _, err := s.Tables(ctx, dev, pkg, "data/a.db"); err != nil {
		t.Fatal("last copy lost", err)
	}
	big, _ := deviceapitest.SQLite("CREATE TABLE t (v)", "WITH RECURSIVE c(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM c WHERE x < 100) INSERT INTO t SELECT randomblob(1000) FROM c")
	if _, err := s.Refresh(ctx, "dother", pkg, bytes.NewReader(archive(t, entry{name: "data/a.db", data: big}))); !errors.Is(err, appdata.ErrTooLarge) {
		t.Fatal("store cap", err)
	}
	if _, err := s.Refresh(ctx, dev, pkg, bytes.NewReader(good)); err != nil {
		t.Fatal("replacing a copy must not count it twice", err)
	}
}

func FuzzRefresh(f *testing.F) {
	db, _ := deviceapitest.SQLite("CREATE TABLE t (a)", "INSERT INTO t VALUES (1)")
	f.Add(archive(f, entry{name: "data/a.db", data: db}))
	f.Add([]byte("SQLite format 3\x00"))
	f.Add(archive(f, entry{name: "data/a.db", typ: tar.TypeSymlink}, entry{name: "user_de/x", data: []byte("x")}))
	f.Fuzz(func(t *testing.T, data []byte) {
		s := appdata.New(appdata.Options{Dir: t.TempDir(), MaxStreamBytes: 1 << 20, MaxFileBytes: 256 << 10})
		m, err := s.Refresh(t.Context(), dev, pkg, bytes.NewReader(data))
		if err != nil {
			return
		}
		for _, d := range m.Databases {
			if _, err := s.Tables(t.Context(), dev, pkg, d.Path); err != nil && !errors.Is(err, sqlview.ErrFailed) && !errors.Is(err, sqlview.ErrTooLarge) {
				t.Fatal(err)
			}
		}
	})
}
