//go:build it && linux

package podman

import (
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/runtest"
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

// threadfin declares conf, and its file in the list names two folders below it.
var threadfin = spec.Image{Source: "docker.io/fyb3roptik/threadfin", Digest: "sha256:96122ab220e14b881cbd40d7f8c7b022e1f9c6ecfe05aca2ab801e0321dc0d61"}

func (b *bench) nameless(t *testing.T) int {
	t.Helper()
	all, err := b.volumes(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return len(slices.DeleteFunc(all, func(v engineVolume) bool { return !v.Anonymous }))
}

func TestITServerAppsKeepWhatTheirImagesPutOutsideTheirFolders(t *testing.T) {
	const place = "/var/lib/postgresql/data"
	b := itRuntime(t)
	v, ctx, was := b.vault(t), t.Context(), b.nameless(t)
	s := b.shell("one", "sleep 1000", func(p *spec.Plan) {
		p.Folders, p.Services[0].Mounts, p.Services[0].Image = nil, nil, postgres
	})
	again := func(what string, change func()) {
		t.Helper()
		if err := b.Stop(ctx, "one", 1); err != nil {
			t.Fatal(what, err)
		}
		change()
		if err := b.start(t, s); err != nil {
			t.Fatal(what, err)
		}
	}
	keeps := func(what, want string) {
		t.Helper()
		if got := b.ran(t, "one", "web", "cat "+place+"/x"); got != want {
			t.Fatalf("%s: %q, want %q", what, got, want)
		}
	}
	if err := b.start(t, s); err != nil {
		t.Fatal(err)
	}
	if got := b.ran(t, "one", "web", "stat -c %U "+place+"; ls -A "+place+"; mkdir "+place+"/deep; echo first >"+place+"/x; chown -R postgres "+place+"/x"); got != "postgres" {
		t.Errorf("the folder is not as the image has it: %q", got)
	}
	keeps("the first start", "first")
	old := s.Plan.Services[0].Command
	again("an update", func() { s.Plan.Services[0].Command = shellWords("sleep 1001") })
	keeps("an update", "first")
	again("the way back", func() { s.Plan.Services[0].Command = old })
	keeps("the way back", "first")
	again("another memory", func() {
		s.Plan.Services[0].Limits.Memory += 64 << 20
		s.Plan.Services[0].Limits.MemoryAndSwap = s.Plan.Services[0].Limits.Memory
	})
	keeps("another memory", "first")
	cold := v.save(t, "one")
	b.ran(t, "one", "web", "echo later >"+place+"/x")
	again("a copy", func() {
		v.bring(t, "one", "j1", cold)
		if err := b.Swap(ctx, "one", 1, "j1", false); err != nil {
			t.Fatal(err)
		}
	})
	keeps("a copy", "first")
	if got := b.ran(t, "one", "web", "stat -c %U "+place+"/x"); got != "postgres" {
		t.Errorf("after a copy it belongs to %q", got)
	}
	if err := b.Remove(ctx, "one", 1, false); err != nil {
		t.Fatal(err)
	}
	if err := b.start(t, s); err != nil {
		t.Fatal(err)
	}
	keeps("removed and brought back", "first")
	again("an image that declares it no more", func() { s.Plan.Services[0].Image = busybox })
	keeps("an image that declares it no more", "first")
	if now := b.nameless(t); now != was {
		t.Errorf("%d nameless volumes, before %d", now, was)
	}
	if err := errors.Join(b.Stop(ctx, "one", 1), b.Remove(ctx, "one", 1, true)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(b.where, "data/one")); !errors.Is(err, os.ErrNotExist) {
		t.Error("something is left", err)
	}
}

func TestITServerAppsBringInWhatTheyKeptOutsideBefore(t *testing.T) {
	const place = "/var/lib/postgresql/data"
	for name, running := range map[string]bool{"from the container that ran": true, "from what was written down": false} {
		t.Run(name, func(t *testing.T) {
			b := itRuntime(t)
			ctx, was := t.Context(), b.nameless(t)
			s := b.shell("one", "sleep 1000", func(p *spec.Plan) { p.Services[0].Image = postgres })
			if err := errors.Join(b.Pull(ctx, []spec.Image{postgres}, nil), b.Prepare(ctx, s)); err != nil {
				t.Fatal(err)
			}
			image, err := b.image(ctx, postgres)
			if err != nil {
				t.Fatal(err)
			}
			hash, err := spec.Hash(s.Plan)
			if err != nil {
				t.Fatal(err)
			}
			g, err := b.groundOf("one")
			if err != nil {
				t.Fatal(err)
			}
			c := b.service(g, s, "before", s.Plan.Services[0], image, func(string) string { return "" })
			c.Declared = ""
			if err := errors.Join(b.f.putPlan(s.Plan, hash, nil), b.create(ctx, c), b.act(ctx, c.Name, "start", nil), b.ask(ctx, c.Name, "echo real >"+place+"/x", io.Discard), b.act(ctx, c.Name, "stop", url.Values{"timeout": {"0"}})); err != nil {
				t.Fatal(err)
			}
			if b.nameless(t) != was+1 {
				t.Fatal("the made-up app of before has no nameless volume")
			}
			if !running {
				if err := b.dropService(ctx, "one", "web", c.Name); err != nil {
					t.Fatal(err)
				}
				if left := b.record("one").Volumes; !strings.HasSuffix(left, "=.popcan/web/var%2Flib%2Fpostgresql%2Fdata") {
					t.Fatalf("%q", left)
				} else if err := b.put("one", func(x *record) { x.Volumes = nameOf(left) }); err != nil {
					t.Fatal(err)
				}
			}
			if err := errors.Join(b.put("one", func(x *record) { x.Next, x.NextMark = hash, "before" })); err != nil {
				t.Fatal(err)
			}
			if running {
				// Its container is there until the plan after it starts.
				if err := b.act(ctx, c.Name, "start", nil); err != nil {
					t.Fatal(err)
				}
				if err := b.put("one", func(x *record) { x.Runs, x.RunsMark = hash, "before" }); err != nil {
					t.Fatal(err)
				}
			}
			s.Plan.Services[0].Command = shellWords("sleep 1001")
			if err := errors.Join(b.Prepare(ctx, s), b.Stop(ctx, "one", 1), b.Start(ctx, "one", 1, 0)); err != nil {
				t.Fatal(err)
			}
			if got := b.ran(t, "one", "web", "cat "+place+"/x"); got != "real" {
				t.Errorf("%q", got)
			}
			// Going back brings a copy of before, which has no such folder.
			at := filepath.Join(b.where, "data/one/.popcan/web")
			if err := errors.Join(b.Stop(ctx, "one", 1), os.RemoveAll(at), b.Prepare(ctx, s), b.Start(ctx, "one", 1, 0)); err != nil {
				t.Fatal(err)
			}
			if got := b.ran(t, "one", "web", "cat "+place+"/x"); got != "real" {
				t.Errorf("after the way back: %q", got)
			}
			b.ran(t, "one", "web", "echo newer >"+place+"/x")
			if err := errors.Join(b.Stop(ctx, "one", 1), b.Start(ctx, "one", 1, 0)); err != nil {
				t.Fatal(err)
			}
			if got := b.ran(t, "one", "web", "cat "+place+"/x"); got != "newer" {
				t.Errorf("older data came over newer: %q", got)
			}
			if err := errors.Join(b.Stop(ctx, "one", 1), b.Remove(ctx, "one", 1, true)); err != nil {
				t.Fatal(err)
			}
			if x := b.record("one"); x.Volumes != "" || b.nameless(t) != was {
				t.Errorf("%q is left, %d nameless volumes, before %d", x.Volumes, b.nameless(t), was)
			}
		})
	}
}

func TestITServerAppsThreadfinKeepsItsSettings(t *testing.T) {
	const conf = "/home/threadfin/conf"
	b := itRuntime(t)
	s := run.Slot{Plan: runtest.Bench{Image: threadfin}.Plan("one", "1"), Placement: 1}
	p := &s.Plan
	p.Network.Exit = spec.Direct
	p.Folders = []spec.Folder{{Kind: spec.Own, Name: "backup", From: "web"}, {Kind: spec.Own, Name: "data", From: "web"}}
	x := &p.Services[0]
	x.Command, x.Env = nil, nil
	x.Mounts = []spec.Mount{{Kind: spec.FromOwn, Name: "backup", Target: conf + "/backup"}, {Kind: spec.FromOwn, Name: "data", Target: conf + "/data"}}
	if err := b.start(t, s); err != nil {
		t.Fatal(err)
	}
	b.until(t, "one", "with settings", func(run.AppState) bool {
		return b.ask(t.Context(), named("one", b.record("one").RunsMark, "web"), "test -s "+conf+"/settings.json", io.Discard) == nil
	})
	b.ran(t, "one", "web", "echo mine >"+conf+"/mark; echo inner >"+conf+"/data/mark")
	settings := b.ran(t, "one", "web", "grep -i uuid "+conf+"/settings.json")
	x.Limits.Memory += 64 << 20
	x.Limits.MemoryAndSwap = x.Limits.Memory
	if err := b.Stop(t.Context(), "one", 1); err != nil {
		t.Fatal(err)
	}
	if err := b.start(t, s); err != nil {
		t.Fatal(err)
	}
	if got := b.ran(t, "one", "web", "cat "+conf+"/mark "+conf+"/data/mark"); got != "mine\ninner" {
		t.Errorf("%q", got)
	}
	if got := b.ran(t, "one", "web", "grep -i uuid "+conf+"/settings.json"); got != settings || got == "" {
		t.Errorf("%q, before %q", got, settings)
	}
}
