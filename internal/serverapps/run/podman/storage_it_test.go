//go:build it && linux

package podman

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/desk"
	hidden "github.com/popcan-app/popcan/internal/objects/own"
	"github.com/popcan-app/popcan/internal/objects/s3"
	"github.com/popcan-app/popcan/internal/secrets/memory"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store"
)

type oneEngine struct{ *Runtime }

func (o oneEngine) Apps(context.Context, string) (run.Runtime, error) { return o.Runtime, nil }

// storageParts of 16 MiB are more than both limits of the program.
const storageParts = 96

func TestITServerAppsStorage(t *testing.T) {
	if _, err := s3.New(s3.Options{Address: hidden.Address}).Buckets(t.Context()); errors.Is(err, objects.ErrNotBuilt) {
		t.Skip("there is no client yet")
	}
	b := itRuntime(t)
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "popcan.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	d := desk.New(desk.Options{
		Store: st, Secrets: memory.New(), Runtimes: oneEngine{b.Runtime}, Log: slog.New(slog.NewTextHandler(t.Output(), nil)),
		Client: func(s objects.Storage, dial func(context.Context) (net.Conn, error)) objects.Client {
			return s3.New(s3.Options{Address: hidden.Address, Region: s.Region, Key: s.AccessKey, Secret: s.Secret, Dial: dial})
		},
		Dial: func(ctx context.Context, _, app, service string, port int) (net.Conn, error) {
			return b.Dial(ctx, app, service, port)
		},
	})
	ctx, stop := context.WithCancel(context.Background())
	ended := make(chan struct{})
	go func() { defer close(ended); d.Run(ctx) }()
	defer func() { stop(); <-ended }()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	card, err := d.Add(t.Context(), objects.StorageAdd{Name: "Home", Usual: true})
	must(err)
	works := func() {
		t.Helper()
		for end := time.Now().Add(10 * time.Minute); ; time.Sleep(300 * time.Millisecond) {
			if card, err = d.Card(t.Context(), card.ID); err != nil || card.State == objects.Works {
				must(err)
				return
			}
			if time.Now().After(end) || card.Making != nil && card.Making.Status == "failed" {
				t.Fatalf("%+v %+v", card, card.Making)
			}
		}
	}
	works()
	t.Logf("%+v", card.Can)
	v, err := d.ForApps().Give(t.Context(), "notes", []spec.Storage{{Name: "files", Ask: "Files", Use: true}}, "")
	must(err)
	is, _ := d.Bucket(v.Buckets["files"])
	c, err := d.Client(t.Context(), card.ID)
	must(err)
	_, err = c.Put(t.Context(), is.At.Bucket, "small", strings.NewReader("hello"), 5, objects.Object{}, objects.Condition{})
	must(err)

	app := hidden.App(card.ID)
	name := func() string { return named(app, b.record(app).RunsMark, hidden.Service) }
	limit := func(file string) string {
		t.Helper()
		var i struct{ State struct{ CgroupPath string } }
		must(b.e.Do(t.Context(), http.MethodGet, at(name(), "json"), nil, nil, &i))
		text, err := os.ReadFile("/sys/fs/cgroup/" + i.State.CgroupPath + "/" + file)
		must(err)
		return strings.TrimSpace(string(text))
	}
	if hard, soft := limit("memory.max"), limit("memory.high"); hard != "1073741824" || soft != "536870912" {
		t.Errorf("hard %s, soft %s", hard, soft)
	}

	u, err := c.Upload(t.Context(), is.At.Bucket, "large", objects.Object{})
	must(err)
	part := func(n int) []byte { return bytes.Repeat([]byte{byte(n), byte(n >> 8), 7, 9}, objects.MaxPart/4) }
	parts, errs := make([]objects.Part, storageParts), make([]error, storageParts)
	begun, line, all := time.Now(), make(chan struct{}, 64), sync.WaitGroup{}
	for i := range storageParts {
		all.Go(func() {
			line <- struct{}{}
			defer func() { <-line }()
			data := part(i)
			parts[i], errs[i] = c.PutPart(t.Context(), u, i+1, bytes.NewReader(data), int64(len(data)))
		})
	}
	all.Wait()
	must(errors.Join(errs...))
	sent := time.Since(begun)
	_, err = c.Complete(t.Context(), u, parts, objects.Condition{})
	must(err)
	t.Logf("%d MiB sent in %s, whole after %s, memory at most %s, events %s", storageParts*16, sent, time.Since(begun), limit("memory.peak"), strings.ReplaceAll(limit("memory.events"), "\n", ", "))
	if !strings.Contains(limit("memory.events"), "oom_kill 0") {
		t.Error("the storage ran out of memory")
	}
	whole := sha256.New()
	for i := range storageParts {
		_, _ = whole.Write(part(i))
	}
	same := func() {
		t.Helper()
		c, err := d.Client(t.Context(), card.ID)
		must(err)
		f, o, err := c.Get(t.Context(), is.At.Bucket, "large", objects.Range{})
		must(err)
		got := sha256.New()
		n, err := io.Copy(got, f)
		must(errors.Join(err, f.Close()))
		if n != o.Size || n != storageParts*objects.MaxPart || !bytes.Equal(got.Sum(nil), whole.Sum(nil)) {
			t.Fatal("the large file is another one", n, o.Size)
		}
	}
	same()

	must(b.act(t.Context(), name(), "kill", url.Values{"signal": {"KILL"}}))
	b.until(t, app, "up again after a kill", func(s run.AppState) bool { return s.State == run.Healthy })
	works()
	same()
	must(b.Stop(t.Context(), app, b.record(app).Placement))
	if _, err := d.Try(t.Context(), objects.StorageAsk{ID: card.ID, Kind: objects.Own}); err != nil {
		t.Fatal(err)
	}
	b.until(t, app, "started again by the desk", func(s run.AppState) bool { return s.State == run.Healthy })
	works()
	same()
	must(b.Flush(t.Context(), app, b.record(app).Placement))
	bucketComesBack(t, b, d, is)

	must(d.Remove(t.Context(), is.Name, true))
	must(d.RemoveStorage(t.Context(), card.ID))
	there, err := b.State(t.Context())
	must(err)
	for _, s := range there {
		if s.App == app {
			t.Errorf("%+v", s)
		}
	}
}

// bucketComesBack copies a bucket while files are written, and exchanges its folder below the storage that runs.
func bucketComesBack(t *testing.T, b *bench, d *desk.Desk, is objects.Bucket) {
	t.Helper()
	v, app := b.vault(t), hidden.App(is.At.Storage)
	at := run.BucketAt{Name: spec.BucketOf(is.Name), App: app, Placement: b.record(app).Placement, Folder: hidden.Folder(is.At.Bucket)}
	c, err := d.Client(t.Context(), is.At.Storage)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(err)
	put := func(ctx context.Context, key, text string) error {
		_, err := c.Put(ctx, is.At.Bucket, key, strings.NewReader(text), int64(len(text)), objects.Object{Type: "text/x-note", Meta: map[string]string{"kind": text}}, objects.Condition{})
		return err
	}
	reads := func(text string) {
		t.Helper()
		f, o, err := c.Get(t.Context(), is.At.Bucket, "dir/note", objects.Range{})
		must(err)
		raw, err := io.ReadAll(f)
		must(errors.Join(err, f.Close()))
		if string(raw) != text || o.Type != "text/x-note" || o.Meta["kind"] != text {
			t.Fatalf("%q %+v, want %q", raw, o, text)
		}
	}
	must(put(t.Context(), "dir/note", "then"))
	writes, stop := context.WithCancel(t.Context())
	wrote := make(chan struct{})
	go func() {
		defer close(wrote)
		for writes.Err() == nil {
			_ = put(writes, "busy", "x")
		}
	}()
	to, end := v.open(t, true, "")
	s, err := b.SaveBucket(t.Context(), at, to, nil)
	end()
	stop()
	<-wrote
	must(err)
	t.Logf("%+v", s)
	must(put(t.Context(), "dir/note", "now"))
	must(put(t.Context(), "later", "now"))

	kills := func() string {
		t.Helper()
		raw, err := os.ReadFile("/sys/fs/cgroup/popcan-apps/memory.events")
		must(err)
		_, n, _ := strings.Cut(string(raw), "oom_kill ")
		n, _, _ = strings.Cut(n, "\n")
		return n
	}
	killed := kills()
	from, end := v.open(t, false, s.Snapshot)
	must(b.BringBucket(t.Context(), at, "job", from, nil))
	end()
	reads("now")
	for range 2 {
		must(b.SwapBucket(t.Context(), at, "job", false))
		reads("then")
	}
	if _, err := c.Head(t.Context(), is.At.Bucket, "later"); !errors.Is(err, objects.ErrNotFound) {
		t.Error("a file from after the copy is there", err)
	}
	must(put(t.Context(), "dir/new", "works"))
	for range 2 {
		must(b.SwapBucket(t.Context(), at, "job", true))
		reads("now")
	}
	must(b.SwapBucket(t.Context(), at, "job", false))
	must(b.DropBucket(t.Context(), at, "job"))
	reads("then")

	g, err := b.groundOf(app)
	must(err)
	must(os.RemoveAll(g.data(app) + "/" + at.Folder))
	if _, err := c.List(t.Context(), is.At.Bucket, "", "", "", 1); !errors.Is(err, objects.ErrNotFound) {
		t.Error("the bucket is still there", err)
	}
	from, end = v.open(t, false, s.Snapshot)
	must(b.BringBucket(t.Context(), at, "lost", from, nil))
	end()
	must(b.SwapBucket(t.Context(), at, "lost", false))
	must(b.DropBucket(t.Context(), run.BucketAt{Name: at.Name}, ""))
	if left, err := filepath.Glob(g.data(at.Name) + ".*"); err != nil || len(left) != 0 {
		t.Error("it still lies beside", left, err)
	}
	reads("then")
	if n := kills(); n != killed {
		t.Errorf("the kernel ended %s processes for want of memory, %s before the files came back", n, killed)
	}
}
