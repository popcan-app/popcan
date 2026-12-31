package podman

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/engine"
	"github.com/popcan-app/popcan/internal/serverapps/folders"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// worked is an engine whose work on the folders is done at once. It keeps the last job.
type worked struct {
	mu  sync.Mutex
	job folders.Job
}

func (e *worked) ServeHTTP(w http.ResponseWriter, q *http.Request) {
	switch at := q.URL.Path; {
	case strings.HasSuffix(at, "/version"):
		_, _ = io.WriteString(w, `{"ApiVersion":"1.43","Components":[{"Name":"Podman Engine"}]}`)
	case strings.HasSuffix(at, "/create"):
		var c struct{ Command []string }
		if json.NewDecoder(q.Body).Decode(&c) == nil && len(c.Command) == 3 {
			e.mu.Lock()
			e.job = folders.Job{}
			_ = json.Unmarshal([]byte(c.Command[2]), &e.job)
			e.mu.Unlock()
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"Id":"a"}`)
	case strings.HasSuffix(at, "/attach"):
		c, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			return
		}
		_, _ = io.WriteString(c, "HTTP/1.1 101 UPGRADED\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n")
		_, _ = c.Write(append(binary.BigEndian.AppendUint32([]byte{1, 0, 0, 0}, 2), "{}"...))
		_ = c.Close()
	default:
		_, _ = io.WriteString(w, `{}`)
	}
}

func TestWhatLiesBesideABucketGoesWhileItIsCopied(t *testing.T) {
	t.Parallel()
	r := offline(t, t.TempDir())
	if err := os.WriteFile(r.c.Memory, []byte("memory=1000000000"), 0o600); err != nil {
		t.Fatal(err)
	}
	e := &worked{}
	s := httptest.NewServer(e)
	t.Cleanup(s.Close)
	r.e = engine.New(s.URL)
	at := run.BucketAt{Name: spec.BucketOf("notes-files")}
	ctx, stop := context.WithTimeout(t.Context(), 20*time.Second)
	defer stop()
	drops := func(job string, want folders.Job) {
		t.Helper()
		if err := r.DropBucket(ctx, at, job); err != nil {
			t.Fatal(err)
		}
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.job.Besides != want.Besides || e.job.Spare != want.Spare || e.job.Drop != want.Drop {
			t.Fatalf("%+v", e.job)
		}
	}
	copied, err := r.alone(ctx, at.Name)
	if err != nil {
		t.Fatal(err)
	}
	drops("job", folders.Job{Drop: at.Name + ".job"})
	drops("", folders.Job{Besides: at.Name, Spare: dumps(at.Name)})
	copied()
	drops("", folders.Job{Besides: at.Name})
	if copied, err = r.alone(ctx, at.Name); err != nil {
		t.Fatal("it was not given back:", err)
	}
	copied()
}
