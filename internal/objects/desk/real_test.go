package desk

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/own"
	"github.com/popcan-app/popcan/internal/objects/s3"
	"github.com/popcan-app/popcan/internal/objects/try"
)

const realSecret = "a-secret/of+a=storage"

// newReal is a rig whose storages are asked for real.
func newReal(t *testing.T) *rig {
	t.Helper()
	if _, err := s3.New(s3.Options{Address: "http://127.0.0.1:1"}).Buckets(t.Context()); errors.Is(err, objects.ErrNotBuilt) {
		t.Skip("there is no client yet")
	}
	r := newRig(t)
	r.change = func(o *Options) {
		o.Allow = func(netip.Addr) bool { return true }
		o.Client = func(s objects.Storage, dial func(context.Context) (net.Conn, error)) objects.Client {
			at := s.Address
			if s.Kind == objects.Own {
				at = own.Address
			}
			return s3.New(s3.Options{Address: at, Region: s.Region, Key: s.AccessKey, Secret: s.Secret, Dial: dial, Log: o.Log})
		}
	}
	r.again()
	return r
}

func freePort(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
}

// gateway runs versitygw. With a size its folder is a disk of that size, for it alone.
func gateway(t *testing.T, port, root, size string) (at string, end func()) {
	t.Helper()
	bin, err := exec.LookPath("versitygw")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("versitygw is not installed")
		}
		t.Skip("versitygw is not installed")
	}
	args := []string{bin, "--quiet", "--port", "127.0.0.1:" + port, "--region", objects.Region, "posix", root}
	if size != "" {
		if runtime.GOOS != "linux" || exec.CommandContext(t.Context(), "unshare", "-Urm", "mount", "-t", "tmpfs", "tmpfs", root).Run() != nil {
			t.Skip("a small disk cannot be made here")
		}
		args = append([]string{"unshare", "-Urm", "sh", "-c", `mount -t tmpfs -o "size=$1" tmpfs "$2" && shift 2 && exec "$@"`, "sh", size, root}, args...)
	}
	c := exec.CommandContext(context.WithoutCancel(t.Context()), args[0], args[1:]...)
	c.Env = append(os.Environ(), "ROOT_ACCESS_KEY="+own.AccessKey, "ROOT_SECRET_KEY="+realSecret)
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	gone := make(chan struct{})
	go func() { defer close(gone); _ = c.Wait() }()
	end = func() { _ = c.Process.Kill(); <-gone }
	t.Cleanup(end)
	var d net.Dialer
	for range 600 {
		if conn, err := d.DialContext(t.Context(), "tcp", "127.0.0.1:"+port); err == nil {
			_ = conn.Close()
			return "http://127.0.0.1:" + port, end
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("versitygw did not start")
	return "", nil
}

func (r *rig) asks(at string) objects.StorageAsk {
	return objects.StorageAsk{Kind: objects.Outside, Address: at, Region: objects.Region, Key: own.AccessKey, Secret: realSecret}
}

func TestARealStorageFromItsTestToItsEnd(t *testing.T) {
	t.Parallel()
	r, port, root := newReal(t), freePort(t), t.TempDir()
	at, end := gateway(t, port, root, "")
	got := r.try(r.asks(at))
	if got.Status != passed || got.Code != "" || len(got.Left) != 0 {
		t.Fatalf("%+v\n%s", got, r.log)
	}
	t.Logf("%+v", got.Results)
	for _, x := range got.Results {
		if x.Answer != try.Yes {
			t.Errorf("%s: %s", x.What, x.Answer)
		}
	}
	left, err := os.ReadDir(root)
	r.must(err)
	for _, f := range left {
		if !strings.HasPrefix(f.Name(), ".") {
			t.Error("the test left", f.Name())
		}
	}
	wrong := r.asks(at)
	wrong.Secret = "another"
	if got := r.try(wrong); got.Code != "unknown-key" {
		t.Errorf("%+v", got)
	}
	wrong = r.asks(at)
	wrong.Key = "nobody"
	if got := r.try(wrong); got.Code != "unknown-key" {
		t.Errorf("%+v", got)
	}
	card, err := r.Add(t.Context(), objects.StorageAdd{Try: got.ID, Name: "Shelf", Usual: true})
	r.must(err)
	r.once()
	b, err := r.Make(t.Context(), objects.Bucket{Name: "notes-files", App: "notes", Slot: "files", At: objects.Side{Storage: card.ID}})
	r.must(err)
	c, err := r.Client(t.Context(), card.ID)
	r.must(err)
	write(t, c, b.At.Bucket, "a/b c+ü.txt", "hello")
	if text, err := os.ReadFile(filepath.Join(root, b.At.Bucket, "a", "b c+ü.txt")); err != nil || string(text) != "hello" {
		t.Fatal(string(text), err)
	}
	r.once()
	if err := r.RemoveStorage(t.Context(), card.ID); !errors.Is(err, objects.ErrInUse) {
		t.Fatal(err)
	}
	end()
	r.later(2 * outsideEvery)
	r.once()
	if card, err = r.Card(t.Context(), card.ID); err != nil || card.State == objects.Works {
		t.Fatal("a storage that is gone is shown as one that works", card.State, err)
	}
	if err := r.Remove(t.Context(), b.Name, true); err == nil {
		t.Fatal("a bucket nobody could reach was removed")
	}
	gateway(t, port, root, "")
	r.later(2 * outsideEvery)
	r.once()
	if card, err = r.Card(t.Context(), card.ID); err != nil || card.State != objects.Works {
		t.Fatal("a storage that came back is not seen", card.State, err)
	}
	r.must(r.Remove(t.Context(), b.Name, true))
	if _, err := os.Stat(filepath.Join(root, b.At.Bucket)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the bucket is still there", err)
	}
	r.must(r.RemoveStorage(t.Context(), card.ID))
}

func TestARealStorageThatIsFull(t *testing.T) {
	t.Parallel()
	r, root := newReal(t), t.TempDir()
	at, _ := gateway(t, freePort(t), root, "24m")
	c := s3.New(s3.Options{Address: at, Region: objects.Region, Key: own.AccessKey, Secret: objects.NewSecret(realSecret), Dial: func(ctx context.Context) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "tcp", strings.TrimPrefix(at, "http://"))
	}})
	r.must(c.MakeBucket(t.Context(), "filled"))
	write(t, c, "filled", "kept", "still here")
	const size = 5 << 20
	var err error
	n := 0
	for ; err == nil && n < 10; n++ {
		_, err = c.Put(t.Context(), "filled", "f"+strconv.Itoa(n), strings.NewReader(strings.Repeat("x", size)), size, objects.Object{}, objects.Condition{})
	}
	t.Logf("write %d: %v", n, err)
	if err == nil {
		t.Fatal("a full disk took everything")
	}
	if _, err := c.Head(t.Context(), "filled", "f"+strconv.Itoa(n-1)); !errors.Is(err, objects.ErrNotFound) {
		t.Fatal("half a file is there", err)
	}
	f, _, err := c.Get(t.Context(), "filled", "kept", objects.Range{})
	r.must(err)
	text, err := io.ReadAll(f)
	if err := errors.Join(err, f.Close()); err != nil || string(text) != "still here" {
		t.Fatal(string(text), err)
	}
	got := r.try(r.asks(at))
	t.Logf("%+v", got)
	if got.Status != failed || got.Code != "disk" {
		t.Fatalf("%+v", got)
	}
	if left, err := c.Buckets(t.Context()); err != nil || len(left) != 1 {
		t.Fatal("the test left a bucket", left, err)
	}
}

type endless struct{}

func (endless) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'x'
	}
	return len(p), nil
}

func TestAnAddressThatIsNoStorage(t *testing.T) {
	t.Parallel()
	list := `<?xml version="1.0"?><ListAllMyBucketsResult><Buckets><Bucket><Name>`
	for name, say := range map[string]http.HandlerFunc{
		"a page": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, "<!doctype html><html><body>Welcome</body></html>")
		},
		"nothing":        func(http.ResponseWriter, *http.Request) {},
		"a sign-in":      func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/login", http.StatusFound) },
		"half an answer": func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, list) },
		"an endless list": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, list)
			_, _ = io.Copy(w, endless{})
		},
		"JSON":             func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{"ok":true}`) },
		"faults":           func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) },
		"always slow down": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) },
		"no place":         func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) },
		"yes to everything": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("ETag", `"a"`)
			_, _ = io.WriteString(w, list+"mine</Name></Bucket></Buckets></ListAllMyBucketsResult>")
		},
		"a line that is lost": func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, s := newReal(t), httptest.NewServer(say)
			defer s.Close()
			got := r.try(r.asks(s.URL))
			t.Logf("%s %s", got.Status, got.Code)
			if got.Status != failed || got.Code != "address" && got.Code != "unreachable" && got.Code != "other" {
				t.Fatalf("%+v", got)
			}
			if strings.Contains(r.log.String(), realSecret) {
				t.Fatal("the secret is in the log")
			}
		})
	}
}

func TestAStorageThatHangsHoldsNobody(t *testing.T) {
	t.Parallel()
	r := newReal(t)
	begun, free := make(chan struct{}, 10), make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, q *http.Request) {
		begun <- struct{}{}
		select {
		case <-free:
		case <-q.Context().Done():
		}
	}))
	defer s.Close()
	defer close(free)
	got, err := r.Try(t.Context(), r.asks(s.URL))
	r.must(err)
	<-begun
	if _, err := r.Page(t.Context()); err != nil {
		t.Fatal(err)
	}
	at := time.Now()
	if got, err = r.StopTry(t.Context(), got.ID); err != nil || got.Status != stopped || time.Since(at) > 10*time.Second {
		t.Fatalf("%+v %v after %s", got, err, time.Since(at))
	}
}

// slow is a line of about 2 MB a second with 20 ms on its way.
type slow struct{ net.Conn }

func (s slow) Read(p []byte) (int, error) {
	time.Sleep(20 * time.Millisecond)
	return s.Conn.Read(p[:min(len(p), 40<<10)])
}

func (s slow) Write(p []byte) (int, error) {
	n := 0
	for n < len(p) {
		time.Sleep(20 * time.Millisecond)
		m, err := s.Conn.Write(p[n:min(len(p), n+(40<<10))])
		if n += m; err != nil {
			return n, err
		}
	}
	return n, nil
}

func TestARealStorageAtTheEndOfASlowLine(t *testing.T) {
	t.Parallel()
	r := newReal(t)
	real := r.change
	r.change = func(o *Options) {
		real(o)
		make := o.Client
		o.Client = func(s objects.Storage, dial func(context.Context) (net.Conn, error)) objects.Client {
			return make(s, func(ctx context.Context) (net.Conn, error) {
				c, err := dial(ctx)
				if err != nil {
					return nil, err
				}
				return slow{c}, nil
			})
		}
	}
	r.again()
	at, _ := gateway(t, freePort(t), t.TempDir(), "")
	begun := time.Now()
	got := r.try(r.asks(at))
	t.Logf("%s after %s", got.Status, time.Since(begun))
	if got.Status != passed || got.Can.Parts != objects.Yes || got.Can.RefusesHalf != objects.Yes {
		t.Fatalf("%+v", got)
	}
}
