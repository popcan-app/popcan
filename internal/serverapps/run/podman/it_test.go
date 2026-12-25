//go:build it && linux

package podman

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/engine"
	"github.com/popcan-app/popcan/internal/serverapps/folders"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/runtest"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// whoami answers HTTP on port 80, busybox has a shell.
var (
	whoami  = spec.Image{Source: "docker.io/traefik/whoami", Digest: "sha256:c4717a8d1f0134a7444e24f881160e033991f23027c6c5a9a3f8fd22e70d1d44"}
	busybox = spec.Image{Source: "docker.io/library/busybox", Digest: "sha256:850f8d5ddea5167d5818f023fbbf809d9dcffc9d3c844e597e26b27b401ab7d5"}
)

type archive struct{ id, file string }

func (a archive) ID(context.Context) (string, error)          { return a.id, nil }
func (a archive) Save(context.Context) (io.ReadCloser, error) { return os.Open(a.file) }

type bench struct {
	*Runtime
	off  atomic.Int64
	said chan Event
}

func itRuntime(t *testing.T) *bench {
	t.Helper()
	image, id, _ := strings.Cut(os.Getenv("POPCAN_IT_APPS_IMAGE"), " ")
	if id == "" {
		t.Skip("scripts/it-apps.sh runs this")
	}
	b := &bench{said: make(chan Event, 100)}
	var err error
	b.Runtime, err = New(Config{
		Dir: t.TempDir(), Image: archive{id, image}, Said: func(e Event) { b.said <- e },
		Now: func() time.Time { return time.Now().Add(time.Duration(b.off.Load())) },
	})
	if err != nil {
		t.Fatal(err)
	}
	b.clean(t)
	t.Cleanup(func() { b.clean(t) })
	b.watch(t)
	return b
}

func (b *bench) watch(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	ended := make(chan struct{})
	go func() { defer close(ended); b.Run(ctx) }()
	t.Cleanup(func() { stop(); <-ended })
}

func (b *bench) clean(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	there, err := b.list(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, app := range []string{"suite", "one", "two"} {
		if err := b.sweep(ctx, app, there); err != nil {
			t.Fatal(err)
		}
		for _, n := range networks(app) {
			_ = b.e.Do(ctx, http.MethodDelete, "/libpod/networks/"+n, url.Values{"force": {"true"}}, nil, nil)
		}
		if _, err := b.folders(ctx, folders.Job{Remove: app}, nil, 0); err != nil {
			t.Fatal(err)
		}
	}
}

func (b *bench) forget(t *testing.T, i spec.Image) {
	t.Helper()
	if err := b.e.Do(context.Background(), http.MethodDelete, "/libpod/images/"+url.PathEscape(i.Source+"@"+i.Digest), url.Values{"force": {"true"}}, nil, nil); err != nil && !errors.Is(err, engine.ErrMissing) {
		t.Fatal(err)
	}
}

func TestITServerAppsSuite(t *testing.T) {
	runtest.Run(t, func(t *testing.T) runtest.Bench {
		b := itRuntime(t)
		b.forget(t, whoami)
		return runtest.Bench{Runtime: b.Runtime, Image: whoami, Wait: 40 * time.Second, Advance: func(d time.Duration) { b.off.Add(int64(d)) }}
	})
}

func (b *bench) shell(app, script string, change func(*spec.Plan)) run.Slot {
	p := runtest.Bench{Image: busybox}.Plan(app, "1")
	p.Services[0].Command = []spec.Text{spec.Plain("sh"), spec.Plain("-c"), spec.Plain(script)}
	p.Network.Exit = spec.Direct
	if change != nil {
		change(&p)
	}
	return run.Slot{Plan: p, Placement: 1}
}

func (b *bench) start(t *testing.T, s run.Slot) error {
	t.Helper()
	for _, x := range s.Plan.Services {
		if err := b.Pull(t.Context(), []spec.Image{x.Image}, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.Prepare(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	return b.Start(t.Context(), s.Plan.App, 1, 0)
}

func (b *bench) until(t *testing.T, app string, what string, ok func(run.AppState) bool) run.AppState {
	t.Helper()
	var last run.AppState
	for end := time.Now().Add(90 * time.Second); time.Now().Before(end); time.Sleep(300 * time.Millisecond) {
		all, err := b.State(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range all {
			if s.App == app {
				if last = s; ok(s) {
					return s
				}
			}
		}
	}
	t.Fatalf("not %s: %+v", what, last)
	return last
}

func (b *bench) words(t *testing.T, app string) string {
	t.Helper()
	lines, err := b.Logs(t.Context(), app, "", time.Time{}, 200)
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	for _, l := range lines {
		out.WriteString(l.Text + "\n")
	}
	return out.String()
}

func (b *bench) saying(t *testing.T, app, last string) string {
	t.Helper()
	b.until(t, app, "done", func(run.AppState) bool { return strings.Contains(b.words(t, app), last) })
	return b.words(t, app)
}

func TestITServerAppsReachNothingAtHome(t *testing.T) {
	b := itRuntime(t)
	l, err := net.Listen("tcp4", "0.0.0.0:18099")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() { _ = http.Serve(l, http.NotFoundHandler()) }()
	ports := []string{"127.0.0.1:18099", "169.254.1.2:18099", "169.254.169.254:80", "192.168.1.1:80"}
	addresses, _ := net.InterfaceAddrs()
	for _, a := range addresses {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLoopback() {
			ports = append(ports, n.IP.String()+":18099")
		}
	}
	if err := b.start(t, b.shell("two", "httpd -p 8080 -h /etc && sleep 1000", nil)); err != nil {
		t.Fatal(err)
	}
	var two struct {
		NetworkSettings struct {
			Networks map[string]struct{ IPAddress string }
		}
	}
	if err := b.e.Do(t.Context(), http.MethodGet, at(named("two", b.record("two").RunsMark, "web"), "json"), nil, nil, &two); err != nil {
		t.Fatal(err)
	}
	for _, n := range two.NetworkSettings.Networks {
		ports = append(ports, n.IPAddress+":8080")
	}
	var script strings.Builder
	script.WriteString("cat /etc/hosts; ip route; ")
	for _, p := range ports {
		host, port, _ := net.SplitHostPort(p)
		fmt.Fprintf(&script, "nc -w 2 %s %s </dev/null && echo open %s || echo closed; ", host, port, p)
	}
	script.WriteString("wget -q -T 10 -O /dev/null http://example.com && echo internet; echo end; sleep 1000")
	if err := b.start(t, b.shell("one", script.String(), nil)); err != nil {
		t.Fatal(err)
	}
	got := b.saying(t, "one", "end\n")
	if strings.Contains(got, "open ") || strings.Count(got, "closed\n") != len(ports) || !strings.Contains(got, "internet\n") || strings.Contains(got, "containers.internal") {
		t.Error(got)
	}
}

func TestITServerAppsMountNoLink(t *testing.T) {
	b := itRuntime(t)
	if err := b.start(t, b.shell("two", "echo secret >/data/secret; sleep 1000", nil)); err != nil {
		t.Fatal(err)
	}
	// A link of the image on the way to the target is none of the app's folders.
	if err := b.start(t, b.shell("one", "echo end; sleep 1000", func(p *spec.Plan) { p.Services[0].Mounts[0].Target = "/lib64/data" })); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(b.Stop(t.Context(), "one", 1), b.Remove(t.Context(), "one", 1, true)); err != nil {
		t.Fatal(err)
	}
	nested := func(script string) run.Slot {
		return b.shell("one", script, func(p *spec.Plan) {
			p.Folders = append(p.Folders, spec.Folder{Kind: spec.Own, Name: "data/sub", From: "web"})
			p.Services[0].Mounts = append(p.Services[0].Mounts, spec.Mount{Kind: spec.FromOwn, Name: "data/sub", Target: "/sub"})
		})
	}
	if err := b.start(t, b.shell("one", "ln -s ../../two/data /data/sub; echo end; sleep 1000", nil)); err != nil {
		t.Fatal(err)
	}
	b.saying(t, "one", "end\n")
	if err := b.Stop(t.Context(), "one", 1); err != nil {
		t.Fatal(err)
	}
	if err := b.Prepare(t.Context(), nested("cat /sub/secret; sleep 1000")); !strings.Contains(fmt.Sprint(err), run.ErrFolder.Error()) {
		t.Fatalf("a folder that is a link: %v", err)
	}
	if err := b.Remove(t.Context(), "one", 1, true); err != nil {
		t.Fatal(err)
	}
	// The link comes after the folders were looked at.
	if err := b.start(t, nested("rmdir /data/sub; ln -s ../../two/data /data/sub; echo end; sleep 1000")); err != nil {
		t.Fatal(err)
	}
	b.saying(t, "one", "end\n")
	if err := b.Stop(t.Context(), "one", 1); err != nil {
		t.Fatal(err)
	}
	if err := b.Start(t.Context(), "one", 1, 0); !strings.Contains(fmt.Sprint(err), run.ErrFolder.Error()) {
		t.Fatalf("a link made later: %v\n%s", err, b.words(t, "one"))
	}
	if strings.Contains(b.words(t, "one"), "secret") {
		t.Error("it read the other app's folder")
	}
}

func TestITServerAppsHaveLimitsAndOrder(t *testing.T) {
	b := itRuntime(t)
	s := b.shell("one", "cat /config; echo $KEY >/data/x; stat -c '%u:%g' /data; id -u; sleep 1000", func(p *spec.Plan) {
		p.Secrets = []spec.Secret{{Name: "KEY", Ref: "stash:one/KEY"}}
		p.Configs = []spec.Config{{Name: "c", Content: spec.Text{{Text: "key="}, {Secret: "stash:one/KEY"}, {Text: "\n"}}}}
		p.Folders[0].User = "nobody"
		x := &p.Services[0]
		x.User = "nobody"
		x.Env = append(x.Env, spec.Var{Name: "KEY", Value: spec.Text{{Secret: "stash:one/KEY"}}})
		x.Mounts = append(x.Mounts, spec.Mount{Kind: spec.FromConfig, Name: "c", Target: "/config"})
		x.Needs = []spec.Need{{Service: "db", Until: spec.Healthy}, {Service: "once", Until: spec.Completed}}
		db, once := p.Services[0], p.Services[0]
		db.Name, db.User, db.Needs, db.Mounts, db.Env = "db", "", nil, nil, nil
		db.Command = []spec.Text{spec.Plain("sh"), spec.Plain("-c"), spec.Plain("sleep 3; touch /ready; sleep 1000")}
		db.Health = &spec.Health{Test: []spec.Text{spec.Plain("CMD"), spec.Plain("test"), spec.Plain("-e"), spec.Plain("/ready")}, Interval: 2 * time.Second, Retries: 20}
		once.Name, once.User, once.Needs, once.Mounts, once.Env, once.Restart.When = "once", "", nil, nil, nil, spec.RestartNever
		once.Command = []spec.Text{spec.Plain("true")}
		p.Services = append(p.Services, db, once)
		p.Order = []string{"db", "once", "web"}
	})
	s.Secrets = map[string]string{"stash:one/KEY": "s3cret-value"}
	if err := b.start(t, s); err != nil {
		t.Fatal(err)
	}
	b.until(t, "one", "healthy", func(s run.AppState) bool { return s.State == run.Healthy })
	if got := b.words(t, "one"); !strings.Contains(got, "key=s3cret-value\n") || !strings.Contains(got, "65534:65534\n65534\n") {
		t.Error(got)
	}
	var c map[string]any
	if err := b.e.Do(t.Context(), http.MethodGet, at(named("one", b.record("one").RunsMark, "web"), "json"), nil, nil, &c); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(fmt.Sprint(c), "s3cret-value") {
		t.Error("the engine shows a secret")
	}
	if most, _ := b.memory(); most > 0 {
		big := b.shell("two", "sleep 1000", func(p *spec.Plan) {
			p.Services[0].Limits.Memory, p.Services[0].Limits.MemoryAndSwap = most, most
		})
		var short run.Short
		if err := b.start(t, big); !asShort(err, &short) || short.Missing != 3*64<<20 {
			t.Errorf("%v %d", err, short.Missing)
		}
	}
	if err := b.Remove(t.Context(), "two", 1, true); err != nil {
		t.Fatal(err)
	}
	// It wants more than its limit, each time it is started.
	if err := b.start(t, b.shell("two", "tail /dev/zero", nil)); err != nil {
		t.Fatal(err)
	}
	got := b.until(t, "two", "given up", func(s run.AppState) bool { return s.State == run.Failing && b.record("two").GaveUp == Crashed })
	if !got.Services[0].Memory || got.Services[0].Exit != 137 {
		t.Errorf("%+v", got)
	}
	codes := map[Code]int{}
	for len(b.said) > 0 {
		codes[(<-b.said).Code]++
	}
	if codes[Memory] != manyEnds || codes[Crashed] != 1 {
		t.Error(codes)
	}
}

func TestITServerAppsHaveAPage(t *testing.T) {
	b := itRuntime(t)
	p := runtest.Bench{Image: whoami}.Plan("one", "1")
	p.Web = &spec.Web{Service: "web", Port: 80, Path: "/"}
	if err := b.start(t, run.Slot{Plan: p, Placement: 1}); err != nil {
		t.Fatal(err)
	}
	b.until(t, "one", "healthy", func(s run.AppState) bool { return s.State == run.Healthy })
	c, err := b.Dial(t.Context(), "one", "web", 80)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if !speaksHTTP(t.Context(), c, "one.example.com", "/") {
		t.Error("no page")
	}
	if _, err := b.Dial(t.Context(), "one", "web", 81); err == nil {
		t.Error("a port that is not the page's")
	}
}

func TestITServerAppsStopAfterACrashOfTheServer(t *testing.T) {
	b := itRuntime(t)
	if err := b.start(t, b.shell("one", "sleep 1000", nil)); err != nil {
		t.Fatal(err)
	}
	if err := b.put("one", func(x *record) { x.Wanted = false }); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(time.Minute); ; time.Sleep(300 * time.Millisecond) {
		there, err := b.list(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if !b.running(there, "one", b.record("one").RunsMark) {
			return
		}
		if time.Now().After(end) {
			t.Fatal("it runs on")
		}
	}
}

func asShort(err error, s *run.Short) bool { return errors.As(err, s) }
