package podman

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/engine"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// attached is an engine with one container that says nothing and ends only when it is told to.
type attached struct {
	t    *testing.T
	end  chan struct{}
	gone chan struct{}
	mu   sync.Mutex
	saw  []string
}

func (a *attached) see(what string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.saw = append(a.saw, what)
}

func (a *attached) ServeHTTP(w http.ResponseWriter, q *http.Request) {
	switch at := q.URL.Path; {
	case strings.HasSuffix(at, "/version"):
		_, _ = io.WriteString(w, `{"ApiVersion":"1.43","Components":[{"Name":"Podman Engine"}]}`)
	case strings.HasSuffix(at, "/kill"):
		a.see("killed")
		close(a.end)
	case strings.HasSuffix(at, "/attach"):
		c, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			a.t.Error(err)
			return
		}
		_, _ = io.WriteString(c, "HTTP/1.1 101 UPGRADED\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n")
		go func() {
			defer close(a.gone)
			left := make(chan struct{})
			go func() {
				_, _ = io.Copy(io.Discard, c)
				close(left)
			}()
			select {
			case <-left:
				a.see("left while it ran")
			case <-a.end:
			}
			_ = c.Close()
		}()
	case strings.Contains(at, "/images/"):
		if q.Method == http.MethodGet {
			http.NotFound(w, q)
			return
		}
		a.see(at + " " + q.URL.Query().Encode())
		_, _ = io.WriteString(w, `{"status":"Downloading","progressDetail":{"current":10,"total":100},"id":"a"}`+"\n")
	}
}

func quiet(t *testing.T) (*Runtime, *attached) {
	t.Helper()
	r := offline(t, t.TempDir())
	if err := os.WriteFile(r.c.Memory, []byte("memory=1000000000"), 0o600); err != nil {
		t.Fatal(err)
	}
	a := &attached{t: t, end: make(chan struct{}), gone: make(chan struct{})}
	s := httptest.NewServer(a)
	t.Cleanup(s.Close)
	r.e = engine.New(s.URL)
	return r, a
}

func TestAContainerEndsBeforeItsReaderGoes(t *testing.T) {
	t.Parallel()
	r, a := quiet(t)
	rw, err := r.open(t.Context(), r.copyBox("popcan-folders-a", "image", helperMemory))
	if err != nil {
		t.Fatal(err)
	}
	if err := rw.Close(); err != nil {
		t.Fatal(err)
	}
	<-a.gone
	if !slices.Equal(a.saw, []string{"killed"}) {
		t.Error(a.saw)
	}
}

func TestADownloadWritesNoLineForEachLayer(t *testing.T) {
	t.Parallel()
	r, a := quiet(t)
	var got []devices.Fetched
	i := spec.Image{Source: "docker.io/example/web", Digest: "sha256:0000000000000000000000000000000000000000000000000000000000000000"}
	if err := r.Pull(t.Context(), []spec.Image{i}, func(f devices.Fetched) { got = append(got, f) }); err != nil {
		t.Fatal(err)
	}
	if len(a.saw) != 1 || !strings.HasSuffix(strings.Split(a.saw[0], " ")[0], "/libpod/images/pull") || !strings.Contains(a.saw[0], "compatMode=true") {
		t.Error(a.saw)
	}
	if !slices.Equal(got, []devices.Fetched{{Bytes: 10, Total: 100}}) {
		t.Error("how far it is got lost:", got)
	}
}
