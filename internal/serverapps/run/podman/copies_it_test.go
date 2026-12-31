//go:build it && linux

package podman

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	backup "github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/engine/restic"
	"github.com/popcan-app/popcan/internal/backup/enginetest"
	"github.com/popcan-app/popcan/internal/machines/copies"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

var (
	postgres = spec.Image{Source: "docker.io/library/postgres", Digest: "sha256:84962f84a57fd2e6333de040999ad81cb6497e10bbf428579955fec06c5db325"}
	mysql    = spec.Image{Source: "docker.io/library/mysql", Digest: "sha256:40cbe63f35f4ebcf8261d4bf3eceabce8a7d0043fef38b36315206a0c91a60ea"}
	mongo    = spec.Image{Source: "docker.io/library/mongo", Digest: "sha256:2e7d41a1f44c2298ee549ab9be485f1e09fc80864b39d55b2a738d7bd8651208"}
	mariadb  = spec.Image{Source: "docker.io/library/mariadb", Digest: "sha256:2b25eed044d8a905fc485627cd479a424b44561ae5f5a39b63cc3e89edbb20d8"}
)

const (
	someKey = "the key of this area alone"
	secret  = "s3cret'$(x) \"value"
)

type vault struct {
	b    *bench
	door *copies.Door
	at   string
}

func (b *bench) vault(t *testing.T) *vault {
	t.Helper()
	v := &vault{b: b, door: copies.NewDoor(func(string) (int64, error) { return 1 << 40, nil }, slog.Default()), at: filepath.Join(t.TempDir(), "app-one")}
	l := copies.NewLocal()
	t.Cleanup(func() { _ = l.Close() })
	go func() { _ = v.door.Serve(l) }()
	b.c.Restic = func(r backup.Runner) backup.Engine { return restic.New(r) }
	b.Through(l.Dial)
	if err := restic.New(enginetest.Local{Program: "/usr/local/bin/restic", Cache: t.TempDir()}).Init(t.Context(), v.area(), nil); err != nil {
		t.Fatal(err)
	}
	return v
}

func (v *vault) area() backup.Area {
	return backup.Area{Name: "it", Key: backup.NewSecret(someKey), Reach: backup.Reach{Folder: v.at}}
}

func (v *vault) open(t *testing.T, write bool, snapshot string) (run.Vault, func()) {
	t.Helper()
	r, err := v.door.Open(copies.Here, v.at, write)
	if err != nil {
		t.Fatal(err)
	}
	return run.Vault{Run: r.ID(), Password: someKey, Tags: []string{"it"}, At: time.Now(), Snapshot: snapshot}, r.Close
}

func (v *vault) save(t *testing.T, app string) string {
	t.Helper()
	x, end := v.open(t, true, "")
	defer end()
	s, err := v.b.Save(t.Context(), app, 1, x, nil)
	if err != nil || s.Unread != 0 || s.Files == 0 {
		t.Fatalf("%+v %v", s, err)
	}
	if err := backup.CheckIDs(s.Snapshot); err != nil {
		t.Fatal(err)
	}
	return s.Snapshot
}

func (v *vault) bring(t *testing.T, app, job, snapshot string) {
	t.Helper()
	x, end := v.open(t, false, snapshot)
	defer end()
	begin := time.Now()
	if err := v.b.Bring(t.Context(), app, 1, job, x, nil); err != nil {
		t.Fatal(err)
	}
	t.Logf("brought in %s", time.Since(begin).Round(time.Millisecond))
}

func (b *bench) ran(t *testing.T, app, service, script string) string {
	t.Helper()
	var out strings.Builder
	if err := b.ask(t.Context(), named(app, b.record(app).RunsMark, service), script, &out); err != nil {
		t.Fatalf("%s: %v %s", script, err, out.String())
	}
	return strings.TrimSpace(out.String())
}

// beginning is when the first process of a service began, which another start of it changes.
func (b *bench) beginning(t *testing.T, app, service string) string {
	t.Helper()
	return b.ran(t, app, service, "cut -d ' ' -f 22 /proc/1/stat")
}

func database(image spec.Image, target string, env ...spec.Var) func(*spec.Plan) {
	return func(p *spec.Plan) {
		p.Secrets = []spec.Secret{{Name: "KEY", Ref: "stash:one/KEY"}}
		p.Folders = append(p.Folders, spec.Folder{Kind: spec.Own, Name: "media", From: "web"}, spec.Folder{Kind: spec.Own, Name: "db", From: "db"})
		p.Copies.Folders = []spec.FolderCopy{{Folder: "media", Take: "skip"}}
		p.Services[0].Mounts = append(p.Services[0].Mounts, spec.Mount{Kind: spec.FromOwn, Name: "media", Target: "/media"})
		p.Services = append(p.Services, spec.Service{
			Name: "db", Image: image, Env: env, Mounts: []spec.Mount{{Kind: spec.FromOwn, Name: "db", Target: target}},
			Limits: spec.Limits{Memory: 512 << 20, MemoryAndSwap: 512 << 20, Processes: 200}, Restart: spec.Restart{When: spec.RestartUnasked},
		})
		p.Order = []string{"db", "web"}
	}
}

// putBack is the way of every database: change it after the copy, bring the copy, go back, go forward.
func putBack(t *testing.T, kind string, change func(*spec.Plan), ask func(b *bench, script string) string) {
	putBackWith(t, kind, secret, change, ask, inSQL)
}

var inSQL = questions{
	"create table t (x varchar(100)); insert into t values ('then'), ('two\nlines \\ ; ü')", "insert into t values ('now')", "select count(*) from t",
}

// questions make two rows, add one and count them.
type questions struct{ two, one, count string }

func putBackWith(t *testing.T, kind, password string, change func(*spec.Plan), ask func(b *bench, script string) string, q questions) {
	b := itRuntime(t)
	v := b.vault(t)
	ctx := t.Context()
	s := b.shell("one", "echo then >/data/x; echo big >/media/x; sleep 1000", change)
	s.Secrets = map[string]string{"stash:one/KEY": password}
	if err := b.start(t, s); err != nil {
		t.Fatal(err)
	}
	ready := func() {
		t.Helper()
		for end := time.Now().Add(2 * time.Minute); ; time.Sleep(time.Second) {
			err := b.ask(ctx, named("one", b.record("one").RunsMark, "db"), kinds[kind].ready, io.Discard)
			if err == nil {
				return
			}
			if time.Now().After(end) {
				t.Fatal(err, b.words(t, "one"))
			}
		}
	}
	ready()
	ask(b, q.two)
	d := spec.Database{Service: "db", Kind: kind}
	begin := time.Now()
	if err := b.Dump(ctx, "one", 1, d); err != nil {
		t.Fatal(err)
	}
	snapshot := v.save(t, "one")
	t.Logf("dumped and saved in %s", time.Since(begin).Round(time.Millisecond))
	ask(b, q.one)
	b.ran(t, "one", "web", "echo now >/data/x; echo later >/media/y")
	v.bring(t, "one", "j1", snapshot)
	if got := ask(b, q.count); got != "3" {
		t.Errorf("the running app was touched: %s", got)
	}
	if err := b.Swap(ctx, "one", 1, "j1", false); !errors.Is(err, run.ErrState) {
		t.Errorf("a swap under a running app: %v", err)
	}
	for _, x := range []struct {
		back        bool
		rows, plain string
	}{{false, "2", "then"}, {true, "3", "now"}, {false, "2", "then"}} {
		if err := b.Stop(ctx, "one", 1); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if err := b.Swap(ctx, "one", 1, "j1", x.back); err != nil {
				t.Fatal(err)
			}
		}
		if x.plain == "now" {
			if text, err := os.ReadFile(filepath.Join(b.c.Folders, "data/one/data/x")); err != nil || string(text) != "now\n" {
				t.Errorf("%q %v", text, err)
			}
		}
		if err := b.Start(ctx, "one", 1, 0); err != nil {
			t.Fatal(err)
		}
		ready()
		if got := ask(b, q.count); got != x.rows {
			t.Errorf("back %v: %s rows", x.back, got)
		}
		if got := b.ran(t, "one", "web", "cat /media/x /media/y"); got != "big\nlater" {
			t.Errorf("back %v: the media are not the app's: %q", x.back, got)
		}
	}
	if err := b.DropBeside(ctx, "one", 1, "j1"); err != nil {
		t.Fatal(err)
	}
	if left, _ := filepath.Glob(filepath.Join(b.c.Folders, "data/one.*")); len(left) != 0 {
		t.Error(left)
	}
}

func TestITServerAppsPutPostgresBack(t *testing.T) {
	key := spec.Text{{Secret: "stash:one/KEY"}}
	putBack(t, "postgres", database(postgres, "/var/lib/postgresql/data", spec.Var{Name: "POSTGRES_USER", Value: spec.Plain("some-app")},
		spec.Var{Name: "POSTGRES_DB", Value: spec.Plain("shop")}, spec.Var{Name: "POSTGRES_PASSWORD", Value: key}), func(b *bench, q string) string {
		return b.ran(t, "one", "db", "psql -X -A -t -q -v ON_ERROR_STOP=1 -U some-app shop <<'Q'\n"+q+"\nQ\n")
	})
}

func TestITServerAppsPutMariaDBBack(t *testing.T) {
	key := spec.Text{{Secret: "stash:one/KEY"}}
	putBack(t, "mariadb", database(mariadb, "/var/lib/mysql", spec.Var{Name: "MARIADB_ROOT_PASSWORD", Value: key}, spec.Var{Name: "MARIADB_DATABASE", Value: spec.Plain("shop")},
		spec.Var{Name: "MARIADB_USER", Value: spec.Plain("app")}, spec.Var{Name: "MARIADB_PASSWORD", Value: key}), func(b *bench, q string) string {
		return b.ran(t, "one", "db", `MYSQL_PWD="$MARIADB_PASSWORD" mariadb -N -B -u app shop <<'Q'`+"\n"+q+"\nQ\n")
	})
}

func TestITServerAppsPutMySQLBack(t *testing.T) {
	key := spec.Text{{Secret: "stash:one/KEY"}}
	// The image writes the password into its first commands as it is, so a quote in it would end them.
	putBackWith(t, "mysql", `s3cret$(x) "value`, database(mysql, "/var/lib/mysql", spec.Var{Name: "MYSQL_ROOT_PASSWORD", Value: key}, spec.Var{Name: "MYSQL_DATABASE", Value: spec.Plain("shop")},
		spec.Var{Name: "MYSQL_USER", Value: spec.Plain("app")}, spec.Var{Name: "MYSQL_PASSWORD", Value: key}), func(b *bench, q string) string {
		return b.ran(t, "one", "db", `MYSQL_PWD="$MYSQL_PASSWORD" mysql -N -B -u app shop <<'Q'`+"\n"+q+"\nQ\n")
	}, inSQL)
}

func TestITServerAppsPutMongoDBBack(t *testing.T) {
	key := spec.Text{{Secret: "stash:one/KEY"}}
	putBackWith(t, "mongo", secret, database(mongo, "/data/db", spec.Var{Name: "MONGO_INITDB_ROOT_USERNAME", Value: spec.Plain("root")},
		spec.Var{Name: "MONGO_INITDB_ROOT_PASSWORD", Value: key}), func(b *bench, q string) string {
		return b.ran(t, "one", "db", `mongosh --quiet -u root -p "$MONGO_INITDB_ROOT_PASSWORD" --authenticationDatabase admin shop --eval "$(cat <<'Q'`+"\n"+q+"\nQ\n)\"")
	}, questions{`db.t.insertMany([{x: "then"}, {x: "two\nlines ü"}]).insertedIds.length`, `db.t.insertOne({x: "now"}).acknowledged`, "db.t.countDocuments()"})
}

func TestITServerAppsPutSQLiteBack(t *testing.T) {
	b := itRuntime(t)
	v := b.vault(t)
	ctx := t.Context()
	if err := b.start(t, b.shell("one", "chown 1000:1000 /data; sleep 1000", nil)); err != nil {
		t.Fatal(err)
	}
	d := spec.Database{Service: "web", Kind: "sqlite"}
	if err := b.Dump(ctx, "one", 1, d); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("no database: %v", err)
	}
	lost, over := v.open(t, true, "")
	lost.Dumped = true
	if _, err := b.Save(ctx, "one", 1, lost, nil); !errors.Is(err, run.ErrState) {
		t.Errorf("an app that runs was saved without the dumps it should have: %v", err)
	}
	over()
	b.ran(t, "one", "web", "touch /data/app.db && chown 1000:1000 /data/app.db && chmod 640 /data/app.db && ln -s /etc/passwd /data/link.db")
	at := filepath.Join(b.c.Folders, "data/one/data/app.db")
	db, err := sql.Open("sqlite", at)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)
	must := func(q string) {
		t.Helper()
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	must("PRAGMA journal_mode=WAL")
	must("PRAGMA wal_autocheckpoint=0")
	must("CREATE TABLE t (x)")
	must("INSERT INTO t VALUES (1), (2)")
	if err := b.Dump(ctx, "one", 1, d); err != nil {
		t.Fatal(err)
	}
	snapshot := v.save(t, "one")
	must("INSERT INTO t VALUES (3)")
	v.bring(t, "one", "j1", snapshot)
	if err := errors.Join(db.Close(), b.Stop(ctx, "one", 1), b.Swap(ctx, "one", 1, "j1", false), b.Start(ctx, "one", 1, 0)); err != nil {
		t.Fatal(err)
	}
	if got := b.ran(t, "one", "web", "stat -c '%u:%g %a' /data/app.db /data; ls /data"); got != "1000:1000 640\n1000:1000 755\napp.db\nlink.db" {
		t.Error(got)
	}
	if db, err = sql.Open("sqlite", "file:"+at+"?mode=ro"); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.QueryRow("SELECT count(*) FROM t").Scan(&n); err != nil || n != 2 {
		t.Error(n, err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	// A cold copy has the files as they lie, and a run that is cut leaves nothing in the way.
	if err := b.Stop(ctx, "one", 1); err != nil {
		t.Fatal(err)
	}
	cold := v.save(t, "one")
	x, end := v.open(t, false, cold)
	x.Size = 1 << 60
	if err := b.Bring(ctx, "one", 1, "j2", x, nil); !errors.Is(err, run.ErrDisk) {
		t.Errorf("a copy larger than the disk: %v", err)
	}
	x.Size = 0
	defer end()
	cut, stop := context.WithCancel(ctx)
	stop()
	if err := b.Bring(cut, "one", 1, "j2", x, nil); err == nil {
		t.Error("it came although it was stopped")
	}
	v.bring(t, "one", "j2", cold)
	if err := errors.Join(b.Swap(ctx, "one", 1, "j2", false), b.Swap(ctx, "one", 1, "j2", true), b.DropBeside(ctx, "one", 1, "j2"), b.DropBeside(ctx, "one", 1, "j1")); err != nil {
		t.Fatal(err)
	}
}

func TestITServerAppsCopyNothingOfAPartThatIsOff(t *testing.T) {
	b := itRuntime(t)
	v := b.vault(t)
	ctx := t.Context()
	skip := []spec.FolderCopy{{Folder: "media", Take: "skip"}, {Folder: "never", Take: "skip"}}
	on := b.shell("one", "echo small >/data/x; echo model >/media/y; sleep 1000", func(p *spec.Plan) {
		p.Folders, p.Copies.Folders = append(p.Folders, spec.Folder{Kind: spec.Own, Name: "media", From: "web"}), skip
		p.Services[0].Mounts = append(p.Services[0].Mounts, spec.Mount{Kind: spec.FromOwn, Name: "media", Target: "/media"})
	})
	if err := b.start(t, on); err != nil {
		t.Fatal(err)
	}
	media := filepath.Join(b.c.Folders, "data/one/media/y")
	b.until(t, "one", "written", func(run.AppState) bool { _, err := os.Stat(media); return err == nil })
	if err := b.Stop(ctx, "one", 1); err != nil {
		t.Fatal(err)
	}
	if err := b.start(t, b.shell("one", "sleep 1000", func(p *spec.Plan) { p.Copies.Folders = skip })); err != nil {
		t.Fatal(err)
	}
	v.bring(t, "one", "j1", v.save(t, "one"))
	if got, _ := filepath.Glob(filepath.Join(b.c.Folders, "data/one.j1/app/*/*")); len(got) != 1 || !strings.HasSuffix(got[0], "/data/x") {
		t.Error(got)
	}
	if _, err := os.Stat(filepath.Join(b.c.Folders, "data/one/never")); !os.IsNotExist(err) {
		t.Error("the copy made a folder", err)
	}
	if err := errors.Join(b.Stop(ctx, "one", 1), b.Swap(ctx, "one", 1, "j1", false)); err != nil {
		t.Fatal(err)
	}
	if text, err := os.ReadFile(media); err != nil || string(text) != "model\n" {
		t.Errorf("what the part had is gone: %q %v", text, err)
	}
	if err := b.DropBeside(ctx, "one", 1, "j1"); err != nil {
		t.Fatal(err)
	}
}

func TestITNightVeryManyFilesOfAServerAppComeBack(t *testing.T) {
	const files = 300_000
	b := itRuntime(t)
	v := b.vault(t)
	ctx := t.Context()
	if err := b.start(t, b.shell("one", "sleep 1000", nil)); err != nil {
		t.Fatal(err)
	}
	for i := range files {
		at := filepath.Join(b.c.Folders, "data/one/data", strconv.Itoa(i/1000), strconv.Itoa(i))
		if i%1000 == 0 {
			if err := errors.Join(os.Mkdir(filepath.Dir(at), 0o755), os.Chown(filepath.Dir(at), DefaultOwner, DefaultOwner)); err != nil {
				t.Fatal(err)
			}
		}
		if err := errors.Join(os.WriteFile(at, []byte(strings.Repeat(strconv.Itoa(i)+" ", 600)), 0o644), os.Chown(at, DefaultOwner, DefaultOwner)); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.Stop(ctx, "one", 1); err != nil {
		t.Fatal(err)
	}
	v.bring(t, "one", "j1", v.save(t, "one"))
	if err := errors.Join(b.Swap(ctx, "one", 1, "j1", false), b.Start(ctx, "one", 1, 0)); err != nil {
		t.Fatal(err)
	}
	if got := b.ran(t, "one", "web", "find /data -type f | wc -l"); got != strconv.Itoa(files) {
		t.Errorf("%s files", got)
	}
}

func TestITServerAppsPutSharedFoldersBack(t *testing.T) {
	b := itRuntime(t)
	v := b.vault(t)
	ctx, name := t.Context(), spec.SharedOf("")
	job := "sjob_aaaaaaaaaaaaaaaa"
	empty := v.save(t, name)
	if err := b.start(t, b.shell("one", "mkdir -p /m/sub; echo then >/m/x; echo then >/m/sub/y; chown 1234 /m/x; sleep 1000", func(p *spec.Plan) {
		p.Folders = append(p.Folders, spec.Folder{Kind: spec.Shared, Name: "media", From: "web"})
		p.Services[0].Mounts = append(p.Services[0].Mounts, spec.Mount{Kind: spec.FromShared, Name: "media", Target: "/m"})
	})); err != nil {
		t.Fatal(err)
	}
	b.until(t, "one", "its files", func(run.AppState) bool { return b.ran(t, "one", "web", "cat /m/sub/y /m/x 2>/dev/null | wc -l") == "2" })
	then := v.save(t, name)
	if b.ran(t, "one", "web", "echo now >/m/x; rm /m/sub/y; echo own >/m/z; cat /m/x") != "now" {
		t.Fatal("the app does not run on")
	}
	settle := func(snapshot string, s run.Settling) {
		t.Helper()
		v.bring(t, name, job, snapshot)
		if err := errors.Join(b.Settle(ctx, name, job, s), b.DropBeside(ctx, name, 1, job)); err != nil {
			t.Fatal(err)
		}
	}
	look := func(what, want string) {
		t.Helper()
		if got := b.ran(t, "one", "web", "cat /m/x /m/sub/y /m/z; stat -c %u /m/x"); strings.Join(strings.Fields(got), " ") != want {
			t.Errorf("%s: %q", what, got)
		}
	}
	began := b.beginning(t, "one", "web")
	settle(empty, run.Settling{Into: ".", Over: true})
	settle(then, run.Settling{Into: "."})
	look("only what was missing", "now then own 1234")
	settle(then, run.Settling{Into: ".", Over: true})
	look("over it", "then then own 1234")
	settle(then, run.Settling{Into: "media/Restored 1"})
	if got := b.ran(t, "one", "web", "cat '/m/Restored 1/media/sub/y'"); got != "then" {
		t.Error(got)
	}
	if err := b.Settle(ctx, name, job, run.Settling{Into: "."}); !errors.Is(err, run.ErrNotFound) {
		t.Error(err)
	}
	if now := b.beginning(t, "one", "web"); now != began {
		t.Errorf("the app did not run on: %s, then %s", began, now)
	}
}
