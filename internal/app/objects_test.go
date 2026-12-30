package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/own"
	"github.com/popcan-app/popcan/internal/objects/s3"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/runtest"
	"github.com/popcan-app/popcan/internal/serverapps/serverappstest"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

const storingFile = `name: notes
services:
  web:
    image: example.org/notes:1
x-popcan:
  version: 1
  web: {service: web, port: 80}
  storage:
    files:
      ask: Pictures
      set:
        web: {AT: $PopcanS3Address, REGION: $PopcanS3Region, KEY: $PopcanS3Key, SECRET: $PopcanS3Secret, BUCKET: $PopcanBucket_files}
`

// boxes is an engine in memory whose storages are versitygw, each with a folder below dir.
type boxes struct {
	*runtest.Fake
	t   *testing.T
	bin string
	dir string

	mu    sync.Mutex
	slots map[string]run.Slot
	ports map[string]string
	ends  map[string]func()
}

func newBoxes(t *testing.T) *boxes {
	t.Helper()
	bin, err := exec.LookPath("versitygw")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("versitygw is not installed")
		}
		t.Skip("versitygw is not installed")
	}
	b := &boxes{Fake: runtest.NewFake(time.Now), t: t, bin: bin, dir: t.TempDir(), slots: map[string]run.Slot{}, ports: map[string]string{}, ends: map[string]func(){}}
	t.Cleanup(func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		for _, end := range b.ends {
			end()
		}
	})
	return b
}

func (*boxes) Flush(context.Context, string, int64) error { return nil }

func (b *boxes) Prepare(ctx context.Context, s run.Slot) error {
	b.mu.Lock()
	b.slots[s.Plan.App] = s
	b.mu.Unlock()
	return b.Fake.Prepare(ctx, s)
}

func (b *boxes) Start(ctx context.Context, app string, placement int64, trial time.Duration) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if spec.PopcansOwn(app) && b.ends[app] == nil {
		root, port := filepath.Join(b.dir, app), freePort(b.t)
		if err := os.MkdirAll(root, 0o700); err != nil {
			return err
		}
		c := exec.CommandContext(context.WithoutCancel(ctx), b.bin, "--quiet", "--port", "127.0.0.1:"+port, "--region", objects.Region, "posix", root)
		c.Env = append(os.Environ(), "ROOT_ACCESS_KEY="+own.AccessKey, "ROOT_SECRET_KEY="+b.slots[app].Secrets[own.SecretRef])
		if err := c.Start(); err != nil {
			return err
		}
		b.ports[app], b.ends[app] = port, sync.OnceFunc(func() { _ = c.Process.Kill(); _ = c.Wait() })
	}
	return b.Fake.Start(ctx, app, placement, trial)
}

func (b *boxes) Stop(ctx context.Context, app string, placement int64) error {
	b.end(app)
	return b.Fake.Stop(ctx, app, placement)
}

func (b *boxes) Remove(ctx context.Context, app string, placement int64, data bool) error {
	b.end(app)
	if data {
		if err := os.RemoveAll(filepath.Join(b.dir, app)); err != nil {
			return err
		}
	}
	return b.Fake.Remove(ctx, app, placement, data)
}

func (b *boxes) end(app string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if end := b.ends[app]; end != nil {
		end()
		delete(b.ends, app)
	}
}

func (b *boxes) Dial(ctx context.Context, app, service string, port int) (net.Conn, error) {
	b.mu.Lock()
	at := b.ports[app]
	b.mu.Unlock()
	if at == "" || service != own.Service || port != own.Port {
		return nil, errors.New("nobody listens there")
	}
	return (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", at))
}

func freePort(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
}

// env is what a service of an app gets.
func (b *boxes) env(app string) map[string]string {
	b.mu.Lock()
	defer b.mu.Unlock()
	s, out := b.slots[app], map[string]string{}
	for _, v := range s.Plan.Services[0].Env {
		out[v.Name] = s.Fill(v.Value)
	}
	return out
}

// storing is a server with a storage of its own and an app that keeps files there. The test is the app: it has nothing but
// its environment and the way to popcan.internal.
type storing struct {
	door  *door
	box   *boxes
	card  objects.StorageCard
	env   map[string]string
	call  func(method, path string, in any, want int, into any)
	until func(what string, is func() bool)
	ended func(j serverapps.ServerJob)
}

func newStoring(t *testing.T, copier serverapps.Copier) *storing {
	t.Helper()
	box := newBoxes(t)
	d := openDoor(t, func(a *App) {
		a.objects.built = true
		a.serverSide.ground = &serverAppGround{
			runtimes: serverappstest.Runtimes{"": box}, digests: &serverappstest.Digests{}, dialer: box, copier: copier,
			disk: func(context.Context, string) (int64, int64) { return 400 << 30, 500 << 30 },
		}
	})
	const panel = "http://localhost:8080"
	owner := d.setUp(panel, nil).Cookies()[0]
	d.turn(t, "true")
	r := &storing{door: d, box: box}
	call := func(method, path string, in any, want int, into any) {
		t.Helper()
		body := ""
		if in != nil {
			raw, err := json.Marshal(in)
			if err != nil {
				t.Fatal(err)
			}
			body = string(raw)
		}
		res := d.ask(method, panel+"/api/v1"+path, body, map[string]string{api.CSRFHeader: "1"}, owner)
		b, _ := io.ReadAll(res.Body)
		if res.StatusCode != want {
			t.Fatalf("%s %s: %d, want %d: %s", method, path, res.StatusCode, want, b)
		}
		if into != nil {
			if err := json.Unmarshal(b, into); err != nil {
				t.Fatal(err)
			}
		}
	}
	until := func(what string, is func() bool) {
		t.Helper()
		for end := time.Now().Add(time.Minute); !is(); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal(what, "did not come")
			}
		}
	}
	ended := func(j serverapps.ServerJob) {
		t.Helper()
		until("the end of the job", func() bool {
			call(http.MethodGet, "/server-jobs/"+j.ID, nil, http.StatusOK, &j)
			return j.Status != serverapps.JobRunning
		})
		if j.Status != serverapps.JobDone {
			t.Fatalf("%+v", j)
		}
	}
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); d.a.objects.run(ctx) }()
	t.Cleanup(func() { stop(); <-done })

	r.call, r.until, r.ended = call, until, ended
	card := &r.card
	call(http.MethodPost, "/storages", objects.StorageAdd{Name: "Home", Usual: true}, http.StatusOK, card)
	until("the storage", func() bool {
		call(http.MethodGet, "/storages/"+card.ID, nil, http.StatusOK, card)
		if card.Making != nil && card.Making.Status == "failed" {
			t.Fatalf("%+v", card.Making)
		}
		return card.State == objects.Works
	})

	var c serverapps.ServerAppCheck
	call(http.MethodPut, "/server-apps/notes/draft", serverapps.ServerAppFiles{Compose: storingFile}, http.StatusOK, &c)
	if c.Plan == nil || c.Storage == nil || len(c.Storage.Asks) != 1 || len(c.Storage.Offers) != 1 || c.Storage.Offers[0].ID != card.ID || c.Storage.Offers[0].Why != "" {
		t.Fatalf("%+v %+v", c, c.Storage)
	}
	var applied serverapps.ServerAppApplied
	call(http.MethodPost, "/server-apps/notes/apply", serverapps.ServerAppApply{Plan: c.Plan.Hash, Yes: true, Storage: map[string]string{"files": card.ID}}, http.StatusOK, &applied)
	ended(*applied.Job)

	r.env = box.env("notes")
	return r
}

func (r *storing) client(app string) objects.Client {
	return s3.New(s3.Options{Address: r.env["AT"], Region: r.env["REGION"], Key: r.env["KEY"], Secret: objects.NewSecret(r.env["SECRET"]), Dial: func(ctx context.Context) (net.Conn, error) {
		ours, theirs := net.Pipe()
		go r.door.a.objects.inward.Take(context.WithoutCancel(ctx), app, spec.WayStorage, theirs)
		return ours, nil
	}})
}

func (r *storing) put(ctx context.Context, app, bucket, key, text string) error {
	_, err := r.client(app).Put(ctx, bucket, key, strings.NewReader(text), int64(len(text)), objects.Object{Type: "image/png"}, objects.Condition{})
	return err
}

// TestTheFilesOfAnAppFromAStorageToItsEnd goes the whole way with versitygw. Only the engine is made up: it starts the
// real program, and the test is the app, which has nothing but its environment and the way to popcan.internal.
func TestTheFilesOfAnAppFromAStorageToItsEnd(t *testing.T) {
	t.Parallel()
	r := newStoring(t, nil)
	d, box, call, ended, card, env := r.door, r.box, r.call, r.ended, r.card, r.env
	const text = "a picture"
	put := func(app, bucket string) error { return r.put(t.Context(), app, bucket, "2026/a b.png", text) }
	if err := put("notes", env["BUCKET"]); err != nil {
		t.Fatal(err)
	}
	if err := put("other", env["BUCKET"]); !errors.Is(err, objects.ErrDenied) {
		t.Fatal("another app writes with the key of this one", err)
	}
	if err := put("notes", "wiki-files"); !errors.Is(err, objects.ErrDenied) {
		t.Fatal("an app writes to a bucket that is not its own", err)
	}
	b, ok := d.a.objects.desk.Bucket(env["BUCKET"])
	if !ok {
		t.Fatal("there is no bucket")
	}
	root := filepath.Join(box.dir, own.App(card.ID))
	file := filepath.Join(root, b.At.Bucket, "2026", "a b.png")
	if is, err := os.ReadFile(file); err != nil || string(is) != text {
		t.Fatal("the file is not where the storage keeps it", string(is), err)
	}
	var list objects.BucketFiles
	call(http.MethodGet, "/buckets/"+env["BUCKET"]+"/files?folder=2026%2F", nil, http.StatusOK, &list)
	if len(list.Files) != 1 || !strings.HasSuffix(list.Files[0].Name, "a b.png") {
		t.Fatalf("the panel does not see the file: %+v", list)
	}
	var is serverapps.ServerAppDetail
	call(http.MethodGet, "/server-apps/notes", nil, http.StatusOK, &is)
	if len(is.Buckets) != 1 || is.Buckets[0].Bucket != env["BUCKET"] || is.Buckets[0].Slot != "files" || is.Buckets[0].Storage != card.ID {
		t.Fatalf("%+v", is.Buckets)
	}
	call(http.MethodDelete, "/storages/"+card.ID, nil, http.StatusConflict, nil)

	var gone serverapps.ServerJob
	call(http.MethodDelete, "/server-apps/notes?data=true", nil, http.StatusOK, &gone)
	ended(gone)
	if _, err := os.Stat(filepath.Dir(filepath.Dir(file))); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the bucket outlives its app", err)
	}
	if err := put("notes", env["BUCKET"]); !errors.Is(err, objects.ErrDenied) {
		t.Fatal("the key outlives its app", err)
	}
	call(http.MethodDelete, "/storages/"+card.ID, nil, http.StatusNoContent, nil)
	if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the storage outlives its end", err)
	}
	if n := d.a.Surfaces.Stash.Count(t.Context()); n != 0 {
		t.Fatalf("%d entries are left in Stash", n)
	}
}

func TestNothingOfTheStoragesIsThereBeforeTheyAreBuilt(t *testing.T) {
	t.Parallel()
	if objects.Built {
		t.Skip("they are built")
	}
	d := openDoor(t)
	if o := &d.a.objects; o.desk != nil || o.inward != nil || d.a.serverSide.engine.inward != nil || o.services() != (objects.Services{}) {
		t.Fatalf("%+v", o)
	}
}
