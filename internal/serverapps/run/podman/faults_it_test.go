//go:build it && linux

package podman

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// picky serves a page that takes localhost with its port alone.
const picky = `cat >/page <<'E'
#!/bin/sh
code="403 Forbidden"
while read -r l; do l="$(printf %s "$l" | tr -d '\r')"; [ -n "$l" ] || break; [ "$l" != "Host: localhost:8080" ] || code="200 OK"; done
printf 'HTTP/1.1 %s\r\nContent-Length: 2\r\nConnection: close\r\n\r\nok' "$code"
E
chmod +x /page; echo "$URL $HOSTNAME_OUTSIDE"; exec nc -lk -p 8080 -e /page`

func TestITServerAppsKnowTheirAddress(t *testing.T) {
	b := itRuntime(t)
	s := b.shell("one", picky, func(p *spec.Plan) {
		p.Web = &spec.Web{Service: "web", Port: 8080}
		x := &p.Services[0]
		x.Env = append(x.Env, spec.Var{Name: "URL", Value: spec.Text{{Address: spec.AddressWhole}}}, spec.Var{Name: "HOSTNAME_OUTSIDE", Value: spec.Text{{Address: spec.AddressHost}}})
	})
	s.Address = "http://192.0.2.1:8101"
	if err := b.start(t, s); err != nil {
		t.Fatal(err)
	}
	if got := b.until(t, "one", "healthy", func(s run.AppState) bool { return s.State == run.Healthy }); got.Host != "localhost:8080" {
		t.Errorf("%+v", got)
	}
	if got := b.words(t, "one"); got != "http://192.0.2.1:8101 192.0.2.1\n" {
		t.Errorf("%q", got)
	}
	s.Address = "https://one.example.org"
	if err := errors.Join(b.Prepare(t.Context(), s), b.Stop(t.Context(), "one", 1), b.Start(t.Context(), "one", 1, 0)); err != nil {
		t.Fatal(err)
	}
	b.until(t, "one", "healthy", func(s run.AppState) bool { return s.State == run.Healthy })
	if got := b.words(t, "one"); got != "https://one.example.org one.example.org\n" {
		t.Errorf("%q", got)
	}
}

func TestITServerAppsGoOnWithoutAServiceAtTheSide(t *testing.T) {
	b := itRuntime(t)
	check := func(words ...string) *spec.Health {
		h := &spec.Health{Interval: 2 * time.Second, Retries: 1}
		for _, w := range words {
			h.Test = append(h.Test, spec.Plain(w))
		}
		return h
	}
	s := b.shell("one", "httpd -f -p 8080 -h /etc", func(p *spec.Plan) {
		p.Web = &spec.Web{Service: "web", Port: 8080}
		side := func(name, script string, h *spec.Health) {
			x := p.Services[0]
			x.Name, x.Mounts, x.Command, x.Health = name, nil, shellWords(script), h
			p.Services, p.Order = append(p.Services, x), append(p.Order, name)
		}
		side("squid", "exit 1", nil)
		side("shell", "sleep 1000", check("CMD-SHELL", "curl -f http://localhost || exit 1"))
		side("words", "sleep 1000", check("CMD", "curl", "-f", "http://localhost"))
		side("ill", "sleep 1000", check("CMD-SHELL", "wget -q -O - http://localhost:9/curl || exit 1"))
	})
	if err := b.start(t, s); err != nil {
		t.Fatal(err)
	}
	got := b.until(t, "one", "up without squid", func(s run.AppState) bool {
		return s.State == run.Healthy && b.record("one").lost("squid") && s.Services[2].State == run.Healthy && s.Services[3].State == run.Healthy
	})
	if x := got.Services; got.Why != "" || x[1].State != run.Failing || x[1].Exit != 1 || x[4].State != run.Failing {
		t.Errorf("%+v", got)
	}
}

func TestITServerAppsComeThroughACrashAtTheStart(t *testing.T) {
	b := itRuntime(t)
	s := b.shell("one", "sleep 1000", func(p *spec.Plan) {
		db := p.Services[0]
		db.Name, db.Command = "db", shellWords("[ -e /data/x ] || { touch /data/x; exit 14; }; touch /ready; sleep 1000")
		db.Health = &spec.Health{Test: []spec.Text{spec.Plain("CMD"), spec.Plain("test"), spec.Plain("-e"), spec.Plain("/ready")}, Interval: 2 * time.Second, Retries: 20}
		p.Services[0].Needs = []spec.Need{{Service: "db", Until: spec.Healthy}}
		p.Services, p.Order = append(p.Services, db), []string{"db", "web"}
	})
	if err := b.start(t, s); err != nil {
		t.Fatal(err)
	}
	b.until(t, "one", "healthy", func(s run.AppState) bool { return s.State == run.Healthy })
}

func TestITServerAppsTellWhoRefuses(t *testing.T) {
	b := itRuntime(t)
	gone := busybox
	gone.Digest = "sha256:" + strings.Repeat("0", 64)
	if err := b.Pull(t.Context(), []spec.Image{gone}, nil); !errors.Is(err, run.ErrRegistry) {
		t.Errorf("a registry without the image: %v", err)
	}
	err := b.start(t, b.shell("one", "", func(p *spec.Plan) { p.Services[0].Entrypoint = []spec.Text{spec.Plain("/none")} }))
	if err == nil || errors.Is(err, run.ErrEngine) {
		t.Errorf("a program that is not there: %v", err)
	}
}

func TestITServerAppsKeepWhatTheirImagesPutOutsideTheirFolders(t *testing.T) {
	b := itRuntime(t)
	ctx := t.Context()
	names := func() []string {
		t.Helper()
		all, err := b.volumes(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, v := range all {
			if v.Anonymous {
				out = append(out, v.Name)
			}
		}
		slices.Sort(out)
		return out
	}
	was := names()
	free, _, ok := b.locks(ctx)
	if !ok {
		t.Fatal("the engine does not say how many locks it has")
	}
	s := b.shell("one", "echo real >/var/lib/postgresql/data/x; sleep 1000", func(p *spec.Plan) { p.Services[0].Image = postgres })
	if err := b.start(t, s); err != nil {
		t.Fatal(err)
	}
	b.until(t, "one", "running", func(run.AppState) bool { return len(names()) == len(was)+1 })
	b.ran(t, "one", "web", "test -s /var/lib/postgresql/data/x")
	s.Plan.Services[0].Command = shellWords("sleep 1001")
	if err := errors.Join(b.Stop(ctx, "one", 1), b.Prepare(ctx, s)); err != nil {
		t.Fatal(err)
	}
	kept := strings.Fields(b.record("one").Volumes)
	if len(kept) != 1 {
		t.Fatalf("the volume of the plan before is not known: %q", kept)
	}
	if err := b.Remove(ctx, "one", 1, false); err != nil {
		t.Fatal(err)
	}
	b.off.Store(int64(time.Hour))
	if err := b.sweepVolumes(ctx); err != nil {
		t.Fatal(err)
	}
	b.off.Store(0)
	if now := names(); !slices.Contains(now, kept[0]) || len(now) != len(was)+1 {
		t.Fatalf("%q, before %q", now, was)
	}
	if err := b.Remove(ctx, "one", 1, true); err != nil {
		t.Fatal(err)
	}
	if now := names(); !slices.Equal(now, was) {
		t.Errorf("%q, before %q", now, was)
	}
	s = b.shell("two", "sleep 1000", func(p *spec.Plan) { p.Services[0].Image = postgres })
	if err := b.start(t, s); err != nil {
		t.Fatal(err)
	}
	s.Plan.Services[0].Command = shellWords("sleep 1001")
	if err := errors.Join(b.Stop(ctx, "two", 1), b.Prepare(ctx, s), b.Remove(ctx, "two", 1, false)); err != nil {
		t.Fatal(err)
	}
	if now := names(); !slices.Equal(now, was) || b.record("two").Volumes != "" {
		t.Errorf("an empty volume stayed: %q, before %q", now, was)
	}
	if err := b.Remove(ctx, "two", 1, true); err != nil {
		t.Fatal(err)
	}
	if now, _, _ := b.locks(ctx); now < free {
		t.Errorf("%d locks are free, before %d", now, free)
	}
}
