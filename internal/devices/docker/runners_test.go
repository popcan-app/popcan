package docker

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/popcan-app/popcan/internal/devices"
)

const runnerImage = "example.com/skills@sha256:" + "cdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcd"

type runnerEngine struct {
	mu       sync.Mutex
	calls    []call
	missing  bool
	noPull   bool
	noStart  bool
	noAttach bool
	names    []string
}

func (f *runnerEngine) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	path := strings.TrimPrefix(r.URL.Path, apiVersion)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call{r.Method, path, r.URL.RawQuery, string(body)})
	switch {
	case r.URL.Path == "/version":
		_, _ = w.Write([]byte(`{"MinAPIVersion":"1.24"}`))
	case strings.HasPrefix(path, "/images/") && r.Method == http.MethodGet:
		if f.missing {
			fail(w, 404, "no such image")
			return
		}
		_, _ = w.Write([]byte(`{"Id":"i"}`))
	case path == "/images/create":
		if f.noPull {
			_, _ = w.Write([]byte(`{"error":"manifest unknown"}` + "\n"))
		}
	case path == "/containers/create":
		f.names = append(f.names, r.URL.Query().Get("name"))
		writeJSON(w, 201, map[string]string{"Id": "c"})
	case strings.HasSuffix(path, "/attach"):
		if f.noAttach {
			fail(w, 500, "no")
			return
		}
		conn, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		_, _ = rw.WriteString("HTTP/1.1 101 UPGRADED\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n")
		_ = rw.Flush()
		go echoFrames(conn)
	case strings.HasSuffix(path, "/start") && f.noStart:
		fail(w, 500, "no such runtime")
	case path == "/containers/json":
		list := []map[string]any{{"Id": "old", "Names": []string{"/popcan-runner-old"}}, {"Id": "going", "Names": []string{"/popcan-runner-going"}}}
		for _, n := range f.names {
			list = append(list, map[string]any{"Id": "id-" + n, "Names": []string{"/" + n}})
		}
		writeJSON(w, 200, list)
	case r.Method == http.MethodDelete && path == "/containers/going":
		fail(w, 409, "removal of container going is already in progress")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func echoFrames(conn net.Conn) {
	defer conn.Close()
	b := make([]byte, 64<<10)
	for {
		n, err := conn.Read(b)
		if err != nil {
			return
		}
		if _, err := conn.Write(slices.Concat(frame(2, "noise"), frame(1, string(b[:n])))); err != nil {
			return
		}
	}
}

func (f *runnerEngine) find(method, prefix string) []call {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []call
	for _, c := range f.calls {
		if c.method == method && strings.HasPrefix(c.path, prefix) {
			out = append(out, c)
		}
	}
	return out
}

func runnersOn(t *testing.T, f *runnerEngine, image string) *Runners {
	t.Helper()
	hs := httptest.NewServer(f)
	t.Cleanup(hs.Close)
	return NewRunners("one", func(context.Context) Config { return Config{Socket: hs.URL, Image: image} })
}

func TestRunnerContainerIsHardened(t *testing.T) {
	f := &runnerEngine{missing: true}
	r := runnersOn(t, f, runnerImage)
	ctx, cancel := context.WithCancel(t.Context())
	conn, err := r.Dial(ctx)
	cancel()
	if err != nil {
		t.Fatal(err)
	}
	if pulls := f.find(http.MethodPost, "/images/create"); len(pulls) != 1 {
		t.Fatal(pulls)
	}
	var cc containerConfig
	if err := json.Unmarshal([]byte(f.find(http.MethodPost, "/containers/create")[0].body), &cc); err != nil {
		t.Fatal(err)
	}
	hc := cc.HostConfig
	if cc.Image != runnerImage || cc.User != "65532:65532" || len(cc.Env) != 0 || len(cc.Cmd) != 0 || !cc.OpenStdin || !cc.StdinOnce || cc.Labels[labelRunner] != "one" || cc.Labels[labelDevice] != "" || cc.Labels[labelAgent] != "" {
		t.Fatalf("%+v", cc)
	}
	if hc.NetworkMode != "none" || !hc.ReadonlyRootfs || !slices.Equal(hc.CapDrop, []string{"ALL"}) || len(hc.CapAdd) != 0 || !slices.Equal(hc.SecurityOpt, []string{"no-new-privileges"}) ||
		len(hc.Mounts) != 0 || len(hc.Devices) != 0 || len(hc.DeviceCgroupRules) != 0 || hc.Memory == 0 || hc.MemorySwap != hc.Memory || hc.PidsLimit == 0 || hc.NanoCpus == 0 ||
		!hc.AutoRemove || hc.Init || hc.LogConfig.Type != "none" || hc.RestartPolicy.Name != "no" || len(hc.Tmpfs) != 1 || !strings.Contains(hc.Tmpfs["/tmp"], "noexec") {
		t.Fatalf("%+v", hc)
	}

	sent := bytes.Repeat([]byte("0123456789"), 20000)
	go func() { _, _ = conn.Write(sent) }()
	got := make([]byte, len(sent))
	if _, err := io.ReadFull(conn, got); err != nil || !bytes.Equal(got, sent) {
		t.Fatalf("the stream after the dial's context ended: %v", err)
	}
	for range 2 {
		_ = conn.Close()
	}
	if gone := f.find(http.MethodDelete, "/containers/popcan-runner-"); len(gone) != 1 || !strings.Contains(gone[0].query, "force=1") {
		t.Fatal("the container stays", gone)
	}
	if _, err := conn.Read(got); err == nil {
		t.Fatal("the stream goes on after its end")
	}
}

func TestRunnerStartsThatFail(t *testing.T) {
	for name, c := range map[string]struct {
		f     *runnerEngine
		image string
		want  string
		made  int
	}{
		"bad name": {&runnerEngine{}, "../x?y", "not a valid image name", 0},
		"no image": {&runnerEngine{missing: true, noPull: true}, runnerImage, "cannot be downloaded", 0},
		"attach":   {&runnerEngine{noAttach: true}, runnerImage, "did not start", 1},
		"start":    {&runnerEngine{noStart: true}, runnerImage, "did not start", 1},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := runnersOn(t, c.f, c.image).Dial(t.Context())
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatal(err)
			}
			if made, gone := c.f.find(http.MethodPost, "/containers/create"), c.f.find(http.MethodDelete, "/containers/"); len(made) != c.made || len(gone) != c.made {
				t.Fatal(made, gone)
			}
		})
	}
	r := NewRunners("one", func(context.Context) Config { return Config{Socket: "/nonexistent/docker.sock", Image: runnerImage} })
	if _, err := r.Dial(t.Context()); err == nil || !strings.Contains(err.Error(), "Podman does not answer") {
		t.Fatal(err)
	}
	if err := r.Sweep(t.Context()); err != devices.ErrUnavailable { //nolint:errorlint // the sentinel itself
		t.Fatal(err)
	}
}

func TestRunnerSweepSparesItsOwn(t *testing.T) {
	f := &runnerEngine{}
	r := runnersOn(t, f, runnerImage)
	conn, err := r.Dial(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	if q := f.find(http.MethodGet, "/containers/json"); len(q) != 1 || !strings.Contains(q[0].query, url.QueryEscape(`"app.popcan.runner=one"`)) || !strings.Contains(q[0].query, "all=1") {
		t.Fatal(q)
	}
	if gone := f.find(http.MethodDelete, "/"); len(gone) != 2 || gone[0].path != "/containers/old" {
		t.Fatal(gone)
	}
	_ = conn.Close()
	if err := r.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	if gone := f.find(http.MethodDelete, "/containers/id-popcan-runner-"); len(gone) != 1 {
		t.Fatal(gone)
	}
}

func TestAnEngineThatStopsIsNotBlamedOnTheImage(t *testing.T) {
	hs := httptest.NewServer(&runnerEngine{})
	defer hs.Close()
	r := NewRunners("one", func(context.Context) Config { return Config{Socket: hs.URL, Image: runnerImage} })
	conn, err := r.Dial(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
	hs.Close()
	if _, err := r.Dial(t.Context()); err == nil || !strings.Contains(err.Error(), "Podman does not answer") {
		t.Fatal(err)
	}
}

func TestPullAsksForOneTag(t *testing.T) {
	for image, want := range map[string]string{
		"ghcr.io/popcan-app/agents": "ghcr.io/popcan-app/agents:latest", "example.com:5000/skills": "example.com:5000/skills:latest",
		"example.com/skills:2": "example.com/skills:2", runnerImage: runnerImage,
	} {
		f := &runnerEngine{missing: true}
		conn, err := runnersOn(t, f, image).Dial(t.Context())
		if err != nil {
			t.Fatal(image, err)
		}
		_ = conn.Close()
		pulls := f.find(http.MethodPost, "/images/create")
		if q, err := url.ParseQuery(pulls[0].query); err != nil || len(pulls) != 1 || q.Get("fromImage") != want {
			t.Errorf("%s: %+v", image, pulls)
		}
	}
}
