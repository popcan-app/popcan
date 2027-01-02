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
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/engine"
	"github.com/popcan-app/popcan/internal/machines/apptest"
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
	halt func()
	// where has the folders of the apps, seat the disk they get when all tests run on the second one.
	where, seat string
}

func (b *bench) Prepare(ctx context.Context, s run.Slot) error {
	s.Seat = or(s.Seat, b.seat)
	return b.Runtime.Prepare(ctx, s)
}

func itRuntime(t *testing.T, change ...func(*Config)) *bench {
	t.Helper()
	image, id, _ := strings.Cut(os.Getenv("POPCAN_IT_APPS_IMAGE"), " ")
	if id == "" {
		t.Skip("scripts/it-apps.sh runs this")
	}
	b := &bench{said: make(chan Event, 100)}
	c := Config{
		Dir: t.TempDir(), Cgroups: "/sys/fs/cgroup", Image: archive{id, image}, Said: func(e Event) { b.said <- e },
		Now: func() time.Time { return time.Now().Add(time.Duration(b.off.Load())) },
	}
	if os.Getenv("POPCAN_IT_APPS_SEATED") != "" {
		d := secondDisk(t)
		b.where, b.seat, c.Disks = d.folder()+"/apps", d.id, d.see
	}
	for _, f := range change {
		f(&c)
	}
	var err error
	b.Runtime, err = New(c)
	if err != nil {
		t.Fatal(err)
	}
	b.where = or(b.where, b.c.Folders)
	b.clean(t)
	t.Cleanup(func() { b.clean(t) })
	b.watch(t)
	return b
}

func (b *bench) watch(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	ended := make(chan struct{})
	go func() { defer close(ended); b.Run(ctx) }()
	b.halt = func() { stop(); <-ended }
	t.Cleanup(b.halt)
}

func (b *bench) clean(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	there, err := b.list(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, app := range []string{"suite", "one", "two", "ledger", "karakeep"} {
		if err := b.sweep(ctx, app, there); err != nil {
			t.Fatal(err)
		}
		if err := b.part(ctx, app); err != nil {
			t.Fatal(err)
		}
		for _, n := range networks(app) {
			_ = b.e.Do(ctx, http.MethodDelete, "/libpod/networks/"+n, url.Values{"force": {"true"}}, nil, nil)
		}
		for _, g := range b.grounds() {
			if _, err := b.folders(ctx, g, folders.Job{Remove: app}, nil, 0); err != nil {
				t.Fatal(err)
			}
			if err := b.dropCard(g, app); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func (b *bench) forget(t *testing.T, i spec.Image) {
	t.Helper()
	if err := b.e.Do(context.Background(), http.MethodDelete, "/libpod/images/"+url.PathEscape(i.Source+"@"+i.Digest), url.Values{"force": {"true"}}, nil, nil); err != nil && !errors.Is(err, engine.ErrMissing) {
		t.Fatal(err)
	}
}

func withDisk(t *testing.T, as func(*Runtime) run.Runtime) runtest.Bench {
	change, out := []func(*Config){}, runtest.Bench{Image: whoami, Wait: 40 * time.Second}
	if os.Getenv("POPCAN_IT_APPS_DISK") != "" {
		d := secondDisk(t)
		out.Seat, out.Plug, change = d.id, d.plug, append(change, d.config)
	}
	b := itRuntime(t, change...)
	b.forget(t, whoami)
	out.Runtime, out.Advance = as(b.Runtime), func(d time.Duration) { b.off.Add(int64(d)) }
	return out
}

func TestITServerAppsSuite(t *testing.T) {
	runtest.Run(t, func(t *testing.T) runtest.Bench {
		return withDisk(t, func(r *Runtime) run.Runtime { return r })
	})
}

// ran is a runtime whose Run is under way already.
type ran struct{ *Runtime }

func (ran) Run(ctx context.Context) { <-ctx.Done() }

func TestITServerAppsSuiteThroughAHelper(t *testing.T) {
	runtest.Run(t, func(t *testing.T) runtest.Bench {
		return withDisk(t, func(r *Runtime) run.Runtime { return apptest.New(t, ran{r}).Far.Apps() })
	})
}

func (b *bench) shell(app, script string, change func(*spec.Plan)) run.Slot {
	p := runtest.Bench{Image: busybox}.Plan(app, "1")
	p.Services[0].Command = shellWords(script)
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

// asksOutside is true for any answer: the site refuses the machines of some clouds with 403.
const asksOutside = `! wget -q -T 10 -O /dev/null http://example.com 2>&1 | grep -v "server returned error: HTTP/" | grep -q .`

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
	script.WriteString(asksOutside + " && echo internet; echo end; sleep 1000")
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

func TestITServerAppsSayWhenAProcessInsideRanOutOfMemory(t *testing.T) {
	b := itRuntime(t)
	if err := b.start(t, b.shell("one", "sleep 4; tail /dev/zero; echo end; sleep 1000", nil)); err != nil {
		t.Fatal(err)
	}
	b.saying(t, "one", "end\n")
	got := b.until(t, "one", "told", func(s run.AppState) bool { return s.Services[0].Memory && s.State == run.Healthy })
	if e := <-b.said; e.Code != Memory || e.Service != "web" || len(b.said) != 0 || got.Services[0].Exit != 0 {
		t.Errorf("%+v %+v", e, got)
	}
}

func TestITServerAppsStayOnTheirWayWhenTheServerEnds(t *testing.T) {
	b := itRuntime(t)
	s := b.shell("one", "echo end; sleep 1000", func(p *spec.Plan) {
		db := p.Services[0]
		db.Name, db.Mounts = "db", nil
		db.Command = shellWords("sleep 8; touch /ready; sleep 1000")
		db.Health = &spec.Health{Test: []spec.Text{spec.Plain("CMD"), spec.Plain("test"), spec.Plain("-e"), spec.Plain("/ready")}, Interval: 2 * time.Second, Retries: 20}
		p.Services[0].Needs = []spec.Need{{Service: "db", Until: spec.Healthy}}
		p.Services, p.Order = append(p.Services, db), []string{"db", "web"}
	})
	if err := errors.Join(b.Pull(t.Context(), []spec.Image{busybox}, nil), b.Prepare(t.Context(), s)); err != nil {
		t.Fatal(err)
	}
	ctx, end := context.WithTimeout(t.Context(), 4*time.Second)
	defer end()
	began := time.Now()
	if err := b.Start(ctx, "one", 1, 0); err == nil || time.Since(began) > 6*time.Second {
		t.Fatalf("%v after %s", err, time.Since(began))
	}
	if !b.record("one").Wanted {
		t.Fatal("the end of the server took the app back")
	}
	if err := b.Start(t.Context(), "one", 1, 0); err != nil {
		t.Fatal(err)
	}
	b.until(t, "one", "healthy", func(s run.AppState) bool { return s.State == run.Healthy })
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
	if status(t.Context(), c, "one.example.com", "/", nil) != http.StatusOK {
		t.Error("no page")
	}
	if _, err := b.Dial(t.Context(), "one", "web", 81); err == nil {
		t.Error("a port that is not the page's")
	}
	takes := b.pipeMemory(t, "one", "memory.current")
	t.Logf("the pipe takes %d KiB", takes>>10)
	if takes <= 0 || takes > 12<<20 {
		t.Error("a pipe should take a few MB")
	}
}

func TestITServerAppsHaveSeveralPages(t *testing.T) {
	b := itRuntime(t)
	p := runtest.Bench{Image: whoami}.Plan("one", "1")
	p.Web = &spec.Web{Service: "web", Port: 80, Path: "/"}
	more := p.Services[0]
	more.Name, more.Mounts = "more", nil
	p.Services, p.Order = append(p.Services, more), []string{"web", "more"}
	p.First = spec.FirstNone
	p.Pages = []spec.Page{{Service: "more", Port: 80, Title: "More", Host: "inside"}}
	if err := b.start(t, run.Slot{Plan: p, Placement: 1}); err != nil {
		t.Fatal(err)
	}
	b.until(t, "one", "healthy", func(s run.AppState) bool { return s.State == run.Healthy })
	for _, service := range []string{"web", "more"} {
		c, err := b.Dial(t.Context(), "one", service, 80)
		if err != nil {
			t.Fatal(service, err)
		}
		if got := status(t.Context(), c, "one.example.com", "/", nil); got != http.StatusOK {
			t.Error(service, got)
		}
		_ = c.Close()
	}
	if _, err := b.Dial(t.Context(), "one", "more", 81); err == nil {
		t.Error("a port that is no page's")
	}
}

func (b *bench) pipeMemory(t *testing.T, app, file string) int64 {
	t.Helper()
	var i struct{ State struct{ CgroupPath string } }
	if err := b.e.Do(t.Context(), http.MethodGet, at(named(app, b.record(app).RunsMark, "-pipe"), "json"), nil, nil, &i); err != nil {
		t.Fatal(err)
	}
	n, err := os.ReadFile("/sys/fs/cgroup/" + i.State.CgroupPath + "/" + file)
	if err != nil {
		t.Fatal(err)
	}
	v, err := strconv.ParseInt(strings.TrimSpace(string(n)), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestITServerAppsHoldManyBusyConnections(t *testing.T) {
	const asleep = 5 * time.Second
	for name, x := range map[string]struct {
		conns       int
		slow, sends bool
	}{"busy": {32, false, false}, "readers asleep": {256, true, false}, "both sides asleep": {256, true, true}} {
		t.Run(name, func(t *testing.T) {
			b := itRuntime(t)
			// Its page never ends, and it reads nothing.
			endless := `printf '#!/bin/sh\nprintf "HTTP/1.1 200 OK\\r\\n\\r\\n"; exec cat /dev/zero\n' >/page; chmod +x /page; exec nc -lk -p 8080 -e /page`
			if err := b.start(t, b.shell("one", endless, func(p *spec.Plan) {
				p.Web = &spec.Web{Service: "web", Port: 8080}
				p.Services[0].Limits = spec.Limits{Memory: 1 << 30, MemoryAndSwap: 1 << 30, Processes: 1024}
			})); err != nil {
				t.Fatal(err)
			}
			b.until(t, "one", "up", func(s run.AppState) bool { return s.State == run.Healthy })
			var open []net.Conn
			for end := time.Now().Add(time.Minute); len(open) < x.conns; {
				c, err := b.Dial(t.Context(), "one", "web", 8080)
				if err != nil {
					if time.Now().After(end) {
						t.Fatalf("connection %d: %v", len(open)+1, err)
					}
					time.Sleep(100 * time.Millisecond)
					continue
				}
				defer c.Close()
				open = append(open, c)
			}
			var all sync.WaitGroup
			lost := make(chan error, 2*len(open))
			end := time.Now().Add(asleep)
			for _, c := range open {
				if x.sends {
					all.Go(func() {
						_ = c.SetWriteDeadline(end)
						if _, err := io.Copy(c, zeros{}); !errors.Is(err, os.ErrDeadlineExceeded) {
							lost <- fmt.Errorf("sending: %w", err)
						}
					})
				}
				all.Go(func() {
					if x.slow {
						time.Sleep(asleep)
					}
					_ = c.SetReadDeadline(time.Now().Add(time.Minute))
					if _, err := io.CopyN(io.Discard, c, 32<<20); err != nil {
						lost <- fmt.Errorf("reading: %w", err)
					}
				})
			}
			all.Wait()
			if len(lost) > 0 {
				t.Fatalf("%d of %d connections were cut, the first: %v", len(lost), len(open), <-lost)
			}
			t.Logf("the pipe took %d KiB at the most", b.pipeMemory(t, "one", "memory.peak")>>10)
		})
	}
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { clear(p); return len(p), nil }

func TestITServerAppsFindThemselvesUnderLocalhost(t *testing.T) {
	b := itRuntime(t)
	script := "httpd -p 127.0.0.1:8080 -h /etc; grep ::1 /etc/hosts; wget -q -T 5 -O /dev/null http://localhost:8080/hosts && echo found; echo end"
	if err := b.start(t, b.shell("one", script, func(p *spec.Plan) { p.Services[0].Restart.When = spec.RestartNever })); err != nil {
		t.Fatal(err)
	}
	if got := b.saying(t, "one", "end\n"); got != "found\nend\n" {
		t.Errorf("%q", got)
	}
	s := b.until(t, "one", "ended", func(s run.AppState) bool { return s.State == run.Failing })
	if s.Why != run.WhyEnded || s.Services[0].State != run.Stopped || !b.record("one").done("web") {
		t.Errorf("%+v", s)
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

func shellWords(script string) []spec.Text {
	return []spec.Text{spec.Plain("sh"), spec.Plain("-c"), spec.Plain(script)}
}

// as33 is an image that begins as root and goes on as somebody the plan does not name.
func as33(script string) string { return "exec su -s /bin/sh www-data -c '" + script + "'" }

func TestITServerAppsShareAFolder(t *testing.T) {
	b := itRuntime(t)
	share := func(app, user, script string, readOnly bool) run.Slot {
		return b.shell(app, script, func(p *spec.Plan) {
			p.Folders = append(p.Folders, spec.Folder{Kind: spec.Shared, Name: "it/media", From: "web"})
			p.Folders[0].User, p.Services[0].User = user, user
			p.Services[0].Mounts = append(p.Services[0].Mounts, spec.Mount{Kind: spec.FromShared, Name: "it/media", Target: "/media", ReadOnly: readOnly})
		})
	}
	wait := func(file string) string { return "until [ -s " + file + " ]; do sleep 0.2; done; " }
	one := "id -u; echo one >/data/own; mkdir /media/dir; echo 1000 >/media/dir/a; " + wait("/media/b") + "echo 1000 >>/media/b; mv /media/b /media/dir/b; " + wait("/media/dir/c") + "cat /media/dir/a; echo end; sleep 1000"
	two := "id -u; " + wait("/media/dir/a") + "echo 33 >>/media/dir/a; echo 33 >/media/b; " + wait("/media/dir/b") + "cat /media/dir/b; echo 33 >/media/dir/c; echo end; sleep 1000"
	if err := b.start(t, share("one", "1000", one, false)); err != nil {
		t.Fatal(err)
	}
	if err := b.start(t, share("two", "", as33(two), false)); err != nil {
		t.Fatal(err)
	}
	if got := b.saying(t, "two", "end\n"); got != "33\n33\n1000\nend\n" {
		t.Errorf("33 says %q", got)
	}
	if got := b.saying(t, "one", "end\n"); got != "1000\n1000\n33\nend\n" {
		t.Errorf("1000 says %q", got)
	}
	if err := errors.Join(b.Stop(t.Context(), "one", 1), b.Remove(t.Context(), "one", 1, true)); err != nil {
		t.Fatal(err)
	}
	if err := b.start(t, share("suite", "4711", "cat /media/dir/a /media/dir/c; echo x 2>&1 >/media/dir/a; echo x 2>&1 >/media/x; echo end; sleep 1000", true)); err != nil {
		t.Fatal(err)
	}
	if got := b.saying(t, "suite", "end\n"); !strings.HasPrefix(got, "1000\n33\n33\n") || strings.Count(got, "Read-only file system") != 2 {
		t.Errorf("a guest after one is gone: %q", got)
	}
	b.until(t, "two", "running", func(s run.AppState) bool { return s.State == run.Healthy })
}

func TestITServerAppsAreConnected(t *testing.T) {
	b := itRuntime(t)
	serves := func(app string) run.Slot {
		return b.shell(app, "mkdir /www; echo "+app+" >/www/index.html; exec httpd -f -p 8080 -h /www", func(p *spec.Plan) {
			db := p.Services[0]
			db.Name, db.Mounts = "db", nil
			p.Services = append(p.Services, db)
			p.Order = append(p.Order, "db")
		})
	}
	get := func(url string) string { return "wget -q -T 3 -O - " + url + " 2>/dev/null" }
	asks := func(connect bool) run.Slot {
		script := "n=0; until " + get("http://web.two.internal:8080") + "; do n=$((n+1)); [ $n -lt 15 ] || { echo closed; break; }; sleep 1; done; " +
			"nslookup web 2>/dev/null | grep '^Address' | grep -v ':53$' | sort -u | wc -l; " + get("http://db:8080") + " || echo no db; " +
			"for i in 1 2 3 4 5; do " + asksOutside + " && echo internet; done; echo end; sleep 1000"
		return b.shell("one", script, func(p *spec.Plan) {
			if connect {
				p.Connect = []spec.Connection{{From: "web", App: "two", Service: "web"}}
			}
		})
	}
	open := "two\n1\nno db\n" + strings.Repeat("internet\n", 5) + "end\n"
	if err := b.start(t, asks(true)); err != nil {
		t.Fatal(err)
	}
	if err := b.start(t, serves("two")); err != nil {
		t.Fatal(err)
	}
	if got := b.saying(t, "one", "end\n"); got != open {
		t.Errorf("the other came later: %q", got)
	}
	again := func(s run.Slot) string {
		t.Helper()
		if err := errors.Join(b.Stop(t.Context(), "one", 1), b.Remove(t.Context(), "one", 1, false)); err != nil {
			t.Fatal(err)
		}
		if err := b.start(t, s); err != nil {
			t.Fatal(err)
		}
		return b.saying(t, "one", "end\n")
	}
	if got := again(asks(true)); got != open {
		t.Errorf("the other was there: %q", got)
	}
	if err := errors.Join(b.Stop(t.Context(), "two", 1), b.Start(t.Context(), "two", 1, 0)); err != nil {
		t.Fatal(err)
	}
	if got := again(asks(true)); got != open {
		t.Errorf("the other was started again: %q", got)
	}
	if got := again(asks(false)); !strings.HasPrefix(got, "closed\n1\nno db\ninternet\n") {
		t.Errorf("without a connection: %q", got)
	}
	for _, s := range []string{"one", "two"} {
		if err := errors.Join(b.Stop(t.Context(), s, 1), b.Remove(t.Context(), s, 1, true)); err != nil {
			t.Fatal(err)
		}
	}
}

func (b *bench) has(t *testing.T, i spec.Image) bool {
	t.Helper()
	_, err := b.image(t.Context(), i)
	if err != nil && !errors.Is(err, run.ErrMissing) {
		t.Fatal(err)
	}
	return err == nil
}

func TestITServerAppsLeaveNoImages(t *testing.T) {
	b := itRuntime(t)
	pull := func() {
		t.Helper()
		if err := b.Pull(t.Context(), []spec.Image{whoami, busybox}, nil); err != nil {
			t.Fatal(err)
		}
	}
	pull()
	if err := b.start(t, b.shell("one", "echo one >/data/x; sleep 1000", nil)); err != nil {
		t.Fatal(err)
	}
	if err := b.Sweep(t.Context(), []spec.Image{whoami}); err != nil || !b.has(t, whoami) || !b.has(t, busybox) {
		t.Fatalf("%v, or an image went that is needed", err)
	}
	if err := b.Sweep(t.Context(), nil); err != nil || b.has(t, whoami) || !b.has(t, busybox) {
		t.Fatalf("%v, or the wrong image went", err)
	}
	if err := errors.Join(b.Stop(t.Context(), "one", 1), b.Remove(t.Context(), "one", 1, false), b.Sweep(t.Context(), nil)); err != nil || b.has(t, busybox) {
		t.Fatalf("%v, or the image of a removed app stays", err)
	}
	pull()
	s := b.shell("one", "cat /data/x; echo two >/media/y; echo end; sleep 1000", func(p *spec.Plan) {
		p.Folders = append(p.Folders, spec.Folder{Kind: spec.Shared, Name: "it", From: "web"})
		p.Services[0].Mounts = append(p.Services[0].Mounts, spec.Mount{Kind: spec.FromShared, Name: "it", Target: "/media"})
		p.Connect = []spec.Connection{{From: "web", App: "two", Service: "web"}}
		p.Secrets = []spec.Secret{{Name: "KEY", Ref: "stash:one/KEY"}}
		p.Services[0].Env = append(p.Services[0].Env, spec.Var{Name: "KEY", Value: spec.Text{{Secret: "stash:one/KEY"}}})
	})
	s.Secrets = map[string]string{"stash:one/KEY": "s3cret"}
	if err := b.start(t, s); err != nil {
		t.Fatal(err)
	}
	if got := b.saying(t, "one", "end\n"); got != "one\nend\n" {
		t.Fatalf("%q", got)
	}
	for range 2 {
		if err := b.Erase(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	all, err := b.containers(t.Context())
	left, stateErr := b.State(t.Context())
	if err != nil || stateErr != nil || len(all)+len(left) != 0 || b.has(t, busybox) {
		t.Fatalf("%v %v %+v %+v", err, stateErr, all, left)
	}
	for what, path := range map[string]string{"networks": "/libpod/networks/json", "secrets": "/libpod/secrets/json", "images": "/libpod/images/json"} {
		var got []any
		if err := b.e.Do(t.Context(), http.MethodGet, path, nil, nil, &got); err != nil || strings.Contains(fmt.Sprint(got), "popcan-") {
			t.Errorf("%s: %v %+v", what, err, got)
		}
	}
	sizes, err := b.folders(t.Context(), b.main(), folders.Job{Measure: true}, nil, 0)
	if err != nil || len(sizes.Apps)+len(sizes.Shared) != 0 {
		t.Errorf("%v %+v", err, sizes)
	}
	after := b.shell("one", "ls /data; echo end; sleep 1000", nil)
	if b.seat != "" {
		if err := errors.Join(b.Pull(t.Context(), []spec.Image{busybox}, nil), b.Prepare(t.Context(), after)); !errors.Is(err, run.ErrLeft) {
			t.Errorf("a new app of the name on a disk that kept the files of the old one: %v", err)
		}
		return
	}
	if err := b.start(t, after); err != nil {
		t.Fatal(err)
	}
	if got := b.saying(t, "one", "end\n"); got != "end\n" {
		t.Errorf("a new app of the name finds %q", got)
	}
}

func asShort(err error, s *run.Short) bool { return errors.As(err, s) }

func TestITServerAppsEndATrialThatIsStillStarting(t *testing.T) {
	b := itRuntime(t)
	s := b.shell("one", "sleep 1000", func(p *spec.Plan) {
		x := &p.Services[0]
		x.Needs = []spec.Need{{Service: "db", Until: spec.Healthy}}
		db := p.Services[0]
		db.Name, db.Needs, db.Mounts = "db", nil, nil
		db.Health = &spec.Health{Test: []spec.Text{spec.Plain("CMD"), spec.Plain("false")}, Interval: 2 * time.Second, Retries: 1000}
		p.Services = append(p.Services, db)
		p.Order = []string{"db", "web"}
	})
	if err := b.Pull(t.Context(), []spec.Image{s.Plan.Services[0].Image}, nil); err != nil {
		t.Fatal(err)
	}
	if err := b.Prepare(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	if err := b.Start(t.Context(), "one", 1, 10*time.Second); !errors.Is(err, run.ErrNeeds) {
		t.Fatal(err)
	}
	there, err := b.list(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if x := b.record("one"); x.Wanted || leftover(there, "one", x) || time.Since(began) > 40*time.Second {
		t.Fatalf("%+v after %s", x, time.Since(began))
	}
}
