package skills_test

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/skills"
)

type startingPhone struct {
	*fake.Devices
	down atomic.Bool
}

func (d *startingPhone) Tap(ctx context.Context, display, x, y int) error {
	if d.down.Load() {
		return fmt.Errorf("%w: the phone is starting", agenttools.ErrUnavailable)
	}
	return d.Devices.Tap(ctx, display, x, y)
}

func TestAFailureCarriesTheClassOfItsCalls(t *testing.T) {
	t.Parallel()
	st := newStore(t)
	t.Cleanup(func() { _ = st.Close() })
	dev := &startingPhone{Devices: fake.New()}
	svc := skills.New(skills.MemoryRepo(clock), st.Q, runnertest.New(t), skills.Deps{Devices: dev}, clock)
	src := `import { fn, devices } from "popcan"
export const meta = { name: "Tapper" }
export const tap = fn({ why: "Tap", needs: ["devices", "devices.control"], mutates: true }, () => {
  step("tap", () => { try { devices.tap(0, 1, 1) } catch (e) {} ; checkpoint("after", { ui: { text: "Nowhere" }, timeoutMs: 50 }) })
  return true
})
`
	if _, err := svc.Save(t.Context(), "tapper", scripthost.Files{"index.ts": src}, "first", "Owner"); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		down  bool
		class string
	}{{true, skills.ClassTransient}, {false, skills.ClassBreak}} {
		dev.down.Store(c.down)
		var got *skills.Failure
		_, err := svc.Call(t.Context(), owner, "tapper#tap", nil, skills.Hooks{RunID: "run_1", Failed: func(f skills.Failure) { got = &f }})
		if err == nil || got == nil {
			t.Fatalf("down %v: %v %+v", c.down, err, got)
		}
		if got.Class != c.class || got.Kind != scripthost.FailUI {
			t.Fatalf("down %v: %+v", c.down, got)
		}
		if got.Signature() != "tapper#tap\x00after\x00"+scripthost.FailUI {
			t.Fatalf("the signature changed: %q", got.Signature())
		}
	}
}

func TestHostBlockedByOwnerIsLocal(t *testing.T) {
	t.Parallel()
	b := &askedBrowser{}
	e := newEnvWith(t, func(d *skills.Deps) {
		d.WebContent = b
		d.HTTPPolicy = func(context.Context) fetch.Policy {
			return fetch.Policy{HTTPSOnly: true, Deny: []string{"evil.example.com"}, DenyLists: "Agent settings"}
		}
		d.Fetch = func(_ context.Context, r fetch.Request) (fetch.Response, error) {
			return fetch.Response{Status: 200, URL: r.URL, Encoding: "text"}, nil
		}
	})
	src := `import { devices, fn, http, s } from "popcan"
export const meta = { hosts: ["shop.example.com", "evil.example.com"] }
export const server = fn({ why: "Server", needs: ["net"], params: s.object({ url: s.string() }) }, (p: { url: string }) => http.fetch(p.url))
export const browser = fn({ why: "Browser", needs: ["net", "web"], params: s.object({ url: s.string() }) }, (p: { url: string }) => http.fetch(p.url, { via: "browser" }))
export const open = fn({ why: "Open", needs: ["devices", "devices.control"], mutates: true, params: s.object({ url: s.string() }) }, (p: { url: string }) => devices.open(p.url))
`
	if _, err := e.svc.Save(t.Context(), "hosts", scripthost.Files{"index.ts": src}, "first", "Owner"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, fn, url, class string
	}{
		{"serverBlocked", "server", "https://evil.example.com/", skills.ClassLocal},
		{"browserBlocked", "browser", "https://evil.example.com/", skills.ClassLocal},
		{"serverOther", "server", "https://other.example.com/", skills.ClassBreak},
		{"openBlocked", "open", "https://evil.example.com/", skills.ClassLocal},
		{"openOther", "open", "https://other.example.com/", skills.ClassBreak},
	} {
		var got *skills.Failure
		_, err := e.svc.Call(t.Context(), owner, "hosts#"+tc.fn, []byte(`{"url":"`+tc.url+`"}`), skills.Hooks{RunID: "run_" + tc.name, Failed: func(f skills.Failure) { got = &f }})
		if err == nil || got == nil || got.Class != tc.class {
			t.Errorf("%s: err=%v failed=%+v want=%q", tc.name, err, got, tc.class)
		}
	}
}
