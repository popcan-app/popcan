package podman

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/engine"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/runtest"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// execs is an engine with one container, whose programs are a function that prints to two streams.
type execs struct {
	t    *testing.T
	name string
	does func(args []string, in io.Reader, out, said io.Writer) int

	mu    sync.Mutex
	asked []string
	args  []string
	code  int
	runs  bool
}

type frame struct {
	to   io.Writer
	kind byte
}

func (f frame) Write(b []byte) (int, error) {
	head := [8]byte{f.kind}
	binary.BigEndian.PutUint32(head[4:], uint32(len(b))) //nolint:gosec // a test
	if _, err := f.to.Write(append(head[:], b...)); err != nil {
		return 0, err
	}
	return len(b), nil
}

func (e *execs) ServeHTTP(w http.ResponseWriter, q *http.Request) {
	e.mu.Lock()
	defer e.mu.Unlock()
	body, _ := io.ReadAll(q.Body)
	switch at := q.URL.Path; {
	case strings.HasSuffix(at, "/version"):
		_, _ = io.WriteString(w, `{"ApiVersion":"1.43","Components":[{"Name":"Podman Engine"}]}`)
	case strings.HasSuffix(at, "/libpod/containers/json"):
		_ = json.NewEncoder(w).Encode([]map[string]any{{"Names": []string{e.name}, "State": "running", "Labels": map[string]string{labelRole: roleService}}})
	case strings.HasSuffix(at, "/containers/"+e.name+"/exec"):
		e.asked = append(e.asked, string(body))
		var c struct{ Cmd []string }
		if err := json.Unmarshal(body, &c); err != nil {
			e.t.Error(err)
		}
		e.args = c.Cmd
		_, _ = io.WriteString(w, `{"Id":"x1"}`)
	case strings.HasSuffix(at, "/exec/x1/start"):
		if q.Header.Get("Upgrade") != "tcp" || string(body) != `{"Detach":false,"Tty":false}` {
			e.t.Errorf("%v %s", q.Header, body)
		}
		c, rw, err := http.NewResponseController(w).Hijack()
		if err != nil {
			e.t.Error(err)
			return
		}
		_, _ = io.WriteString(c, "HTTP/1.1 101 UPGRADED\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n")
		e.runs = true
		args := e.args
		go func() {
			code := e.does(args, rw, frame{c, 1}, frame{c, 2})
			e.mu.Lock()
			e.code, e.runs = code, false
			e.mu.Unlock()
			_ = c.Close()
		}()
	case strings.HasSuffix(at, "/exec/x1/json"):
		_ = json.NewEncoder(w).Encode(map[string]any{"Running": e.runs, "ExitCode": e.code})
	default:
		e.t.Error(at)
	}
}

func (e *execs) asks() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.asked
}

func doing(t *testing.T, log io.Writer, does func(args []string, in io.Reader, out, said io.Writer) int) (*Runtime, *execs) {
	t.Helper()
	r := offline(t, t.TempDir())
	r.log = slog.New(slog.NewTextHandler(log, nil))
	p := runtest.Bench{Image: spec.Image{Source: "docker.io/example/web", Digest: "sha256:" + strings.Repeat("0", 64)}}.Plan("demo", "1")
	hash, err := spec.Hash(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(r.f.putPlan(p, hash, nil), os.WriteFile(r.c.Memory, []byte("memory=1000000000"), 0o600), r.put("demo", func(x *record) {
		*x = record{Placement: 1, Next: hash, NextMark: "m", Runs: hash, RunsMark: "m", Wanted: true}
	})); err != nil {
		t.Fatal(err)
	}
	e := &execs{t: t, name: named("demo", "m", "web"), does: does}
	s := httptest.NewServer(e)
	t.Cleanup(s.Close)
	r.e = engine.New(s.URL)
	return r, e
}

func TestAProgramGetsItsTextAndSaysHowItEnded(t *testing.T) {
	t.Parallel()
	var log bytes.Buffer
	r, e := doing(t, &log, func(_ []string, in io.Reader, out, said io.Writer) int {
		b, _ := io.ReadAll(in)
		_, _ = said.Write([]byte("a warning\n"))
		_, _ = out.Write(append([]byte("read "), b...))
		_, _ = out.Write([]byte("\xff"))
		return 3
	})
	got, err := r.Do(t.Context(), "demo", 1, run.Command{Service: "web", User: "www-data", Args: []string{"php", "occ"}, Input: "only-for-the-program\n"})
	if want := (run.Result{Exit: 3, Out: "a warning\nread only-for-the-program\n"}); err != nil || got != want {
		t.Fatalf("%+v %v", got, err)
	}
	if asked := e.asks(); len(asked) != 1 || strings.Contains(asked[0], "only-for") || !strings.Contains(asked[0], `"User":"www-data"`) {
		t.Error("the engine keeps what it is asked:", asked)
	}
	if strings.Contains(log.String(), "only-for") {
		t.Error(log.String())
	}
	_, err = r.Do(t.Context(), "demo", 2, run.Command{Service: "web", Args: []string{"true"}})
	if !errors.Is(err, run.ErrNotFound) {
		t.Error(err)
	}
}

func TestAProgramThatPrintsTooMuchIsReadToItsEnd(t *testing.T) {
	t.Parallel()
	r, _ := doing(t, io.Discard, func(_ []string, _ io.Reader, out, _ io.Writer) int {
		for range 40 {
			if _, err := out.Write(bytes.Repeat([]byte("x"), 32<<10)); err != nil {
				return 1
			}
		}
		return 0
	})
	got, err := r.Do(t.Context(), "demo", 1, run.Command{Service: "web", Args: []string{"yes"}})
	if err != nil || got.Exit != 0 || len(got.Out) != run.MaxCommandOut || !got.More || got.Check() != nil {
		t.Fatalf("%d %d %v %v", got.Exit, len(got.Out), got.More, err)
	}
}

func TestTheNextProgramWaitsForOneThatIsLate(t *testing.T) {
	t.Parallel()
	goOn := make(chan struct{})
	var log bytes.Buffer
	r, e := doing(t, &log, func(args []string, _ io.Reader, _, _ io.Writer) int {
		if args[0] == "slow" {
			<-goOn
		}
		return 0
	})
	r.patience = 200 * time.Millisecond
	slow, quick := run.Command{Service: "web", Args: []string{"slow"}, Input: "only-for-the-program"}, run.Command{Service: "web", Args: []string{"quick"}}
	for _, c := range []run.Command{slow, quick} {
		if _, err := r.Do(t.Context(), "demo", 1, c); !errors.Is(err, run.ErrLate) {
			t.Fatal(c.Args, err)
		}
	}
	gone, leave := context.WithCancel(t.Context())
	leave()
	if _, err := r.Do(gone, "demo", 1, quick); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if n := len(e.asks()); n != 1 {
		t.Fatalf("%d programs at once", n)
	}
	r.patience = 10 * time.Second
	close(goOn)
	if got, err := r.Do(t.Context(), "demo", 1, quick); err != nil || got.Exit != 0 {
		t.Fatal(got, err)
	}
	if !strings.Contains(log.String(), "too long") || strings.Contains(log.String(), "only-for") {
		t.Error(log.String())
	}
}
