package skills_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/widgets"
)

var clock = func() time.Time { return time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC) }

type env struct {
	svc     *skills.Service
	devices *fake.Devices
	widgets *widgets.Service
	data    *agentdata.Store
	review  *atomic.Bool
	asksPay *atomic.Bool
}

var migrated = sync.OnceValues(func() ([]byte, error) {
	dir, err := os.MkdirTemp("", "skills-store")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	path := filepath.Join(dir, "popcan.db")
	st, err := store.Open(context.Background(), path)
	if err != nil {
		return nil, err
	}
	if err := st.Close(); err != nil {
		return nil, err
	}
	return os.ReadFile(path)
})

// newStore copies one migrated database: running every migration for each test took most of the package's time.
func newStore(t *testing.T) *store.Store {
	t.Helper()
	b, err := migrated()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "popcan.db")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func newEnv(t *testing.T) env {
	t.Helper()
	st := newStore(t)
	t.Cleanup(func() { _ = st.Close() })
	d := fake.New()
	w := widgets.New(st.Q, clock)
	data := agentdata.New(t.TempDir(), clock)
	t.Cleanup(func() { _ = data.Close() })
	review, asksPay := &atomic.Bool{}, &atomic.Bool{}
	svc := skills.New(skills.MemoryRepo(clock), st.Q, runnertest.New(t), skills.Deps{
		Devices: d, WebContent: fake.WebContent{}, Data: data, Widgets: w,
		HTTPPolicy:   func(context.Context) fetch.Policy { return fetch.Policy{HTTPSOnly: true} },
		ReviewDrafts: func(context.Context) bool { return review.Load() },
		AutoPays:     func(context.Context) bool { return !asksPay.Load() },
	}, clock)
	return env{svc: svc, devices: d, widgets: w, data: data, review: review, asksPay: asksPay}
}

var (
	owner = skills.Caller{Kind: "owner"}
	agent = skills.Caller{Kind: "mcp", ID: "tok_1"}
	// builtin holds every scope but the device shell, like the built-in agent the owner let control devices.
	builtin = skills.Caller{Kind: "agent", ID: "builtin", Allow: func(need string) bool { return need != "devices.shell" && need != "sandbox" }}
)

func TestSeedAndTests(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	if err := e.svc.Seed(ctx); err != nil {
		t.Fatal(err)
	}
	list, err := e.svc.List(ctx)
	if err != nil || len(list) != 2 {
		t.Fatal(err, list)
	}
	gl := list[0]
	if gl.Slug != "com-greenleaf-example" || gl.Meta.App != "com.greenleaf.example" || len(gl.Functions) != 3 {
		t.Fatalf("%+v", gl)
	}
	for _, f := range gl.Functions {
		if f.Status != skills.StatusPending {
			t.Fatalf("seeded function approved: %s", f.Name)
		}
	}
	for _, slug := range []string{"com-greenleaf-example", "weather"} {
		run, err := e.svc.Test(ctx, slug)
		if err != nil || run.Error != "" {
			t.Fatal(slug, err, run.Error)
		}
		for _, r := range run.Results {
			if !r.OK {
				t.Fatalf("%s: %s: %s", slug, r.Name, r.Error)
			}
		}
		if len(run.Results) < 2 {
			t.Fatalf("%s results %v", slug, run.Results)
		}
	}
	if err := e.svc.Seed(ctx); err != nil {
		t.Fatal(err)
	}
	if h, _ := e.svc.Repo().History("com-greenleaf-example", 10); len(h) != 1 {
		t.Fatalf("seeded twice: %v", h)
	}
}

const v1 = `import { fn, s, kv, devices, widgets } from "popcan"
export const meta = { name: "Demo", hosts: ["api.example.com"] }
export const hello = fn({ why: "Say hello", params: s.object({ name: s.string({ maxLength: 10 }) }), returns: s.string() }, ({ name }: { name: string }) => "hello " + name)
export const remember = fn({ why: "Remember", needs: ["kv"] }, () => { kv.set("a", { n: 1 }); return kv.get("a") })
export const tap = fn({ why: "Tap", needs: ["devices.control"], mutates: true }, () => { devices.tap(0, 5, 6); return true })
export const sneaky = fn({ why: "Uses kv without declaring it" }, () => kv.set("x", 1))
export const launchOther = fn({ why: "Launch", needs: ["devices.control"], mutates: true }, () => devices.launch(0, ["com.android", "settings"].join(".")))
export const widget = fn({ why: "Widget", needs: ["widgets"] }, () => widgets.define("demo", { title: "Demo", blocks: [{ type: "text", text: "hi" }] }))
export const badWidget = fn({ why: "Bad widget", needs: ["widgets"] }, () => widgets.update("demo", [{ type: "code", format: "ean13", value: "1", label: "Card" }]))
`

func TestWidgetArgs(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	src := `import { fn, widgets } from "popcan"
export const meta = { name: "Strict" }
export const typo = fn({ why: "Typo", needs: ["widgets"] }, () => widgets.define("typo", { title: "Typo", icons: "star", blocks: [] } as any))
export const deep = fn({ why: "Deep", needs: ["widgets"] }, () => { let b: any = { type: "divider" }; for (let i = 0; i < 25; i++) b = { type: "row", blocks: [b] }; return widgets.define("deep", { title: "Deep", blocks: [b] }) })
`
	if _, err := e.svc.Save(ctx, "strict", scripthost.Files{"index.ts": src}, "first", "Owner"); err != nil {
		t.Fatal(err)
	}
	approveAll(t, e.svc, "strict")
	for ref, want := range map[string]string{"strict#typo": "icons: unknown_field", "strict#deep": "too_deep"} {
		_, err := e.svc.Call(ctx, agent, ref, nil, skills.Hooks{})
		if !errors.Is(err, scripthost.ErrScript) || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", ref, err)
		}
	}
}

func TestReviewAndCalls(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	sk, err := e.svc.Save(ctx, "demo", scripthost.Files{"index.ts": v1}, "first", "Owner")
	if err != nil {
		t.Fatal(err)
	}
	if out, err := e.svc.Call(ctx, owner, "demo#hello", json.RawMessage(`{"name":"Ann"}`), skills.Hooks{}); err != nil || string(out) != `"hello Ann"` {
		t.Fatal(err, string(out))
	}
	if _, err := e.svc.Call(ctx, agent, "demo#hello", json.RawMessage(`{"name":"Ann"}`), skills.Hooks{}); !errors.Is(err, skills.ErrNotApproved) {
		t.Fatalf("unapproved ran for an agent: %v", err)
	}
	approveAll(t, e.svc, "demo")
	cases := []struct {
		name   string
		caller skills.Caller
		ref    string
		params string
		want   string
		err    error
	}{
		{"agent approved", agent, "demo#hello", `{"name":"Bo"}`, `"hello Bo"`, nil},
		{"bad params", agent, "demo#hello", `{"name":"a very long name"}`, "", scripthost.ErrInvalid},
		{"extra params", agent, "demo#hello", `{"name":"a","admin":true}`, "", scripthost.ErrInvalid},
		{"kv", agent, "demo#remember", "", `{"n":1}`, nil},
		{"undeclared need", agent, "demo#sneaky", "", "", scripthost.ErrCapability},
		{"undeclared need owner", owner, "demo#sneaky", "", "", scripthost.ErrCapability},
		{"tap", agent, "demo#tap", "", "true", nil},
		{"other app", owner, "demo#launchOther", "", "", scripthost.ErrCapability},
		{"caller lacks scope", skills.Caller{Kind: "mcp", Allow: func(n string) bool { return n != "devices.control" }}, "demo#tap", "", "", skills.ErrDenied},
		{"widget", agent, "demo#widget", "", "", nil},
		{"bad widget", agent, "demo#badWidget", "", "", scripthost.ErrScript},
		{"unknown fn", agent, "demo#nope", "", "", skills.ErrNotFound},
		{"bad ref", agent, "../demo#x", "", "", skills.ErrInvalid},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out, err := e.svc.Call(ctx, c.caller, c.ref, json.RawMessage(c.params), skills.Hooks{})
			if c.err != nil {
				if !errors.Is(err, c.err) {
					t.Fatalf("err %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if c.want != "" && string(out) != c.want {
				t.Fatalf("out %s", out)
			}
		})
	}
	if w, err := e.widgets.Get(ctx, "demo"); err != nil || w.Owner != "skill:demo" {
		t.Fatal(err, w)
	}
	if log := e.devices.Log(); len(log) != 1 || !strings.HasPrefix(log[0], "tap 0 5,6") {
		t.Fatalf("device log %v", log)
	}

	v2 := strings.Replace(v1, `"hello " + name`, `"hi " + name`, 1)
	sk2, err := e.svc.Save(ctx, "demo", scripthost.Files{"index.ts": v2}, "second", "Owner")
	if err != nil {
		t.Fatal(err)
	}
	if sk2.TreeHash == sk.TreeHash || sk2.Functions[0].Status != skills.StatusPending {
		t.Fatalf("changed skill still approved: %+v", sk2.Functions[0])
	}
	if _, err := e.svc.Call(ctx, agent, "demo#hello", json.RawMessage(`{"name":"Bo"}`), skills.Hooks{}); !errors.Is(err, skills.ErrNotApproved) {
		t.Fatalf("changed function ran for an agent: %v", err)
	}
	hist, err := e.svc.Repo().History("demo", 10)
	if err != nil || len(hist) != 2 || hist[0].Message != "second" {
		t.Fatal(err, hist)
	}
	diff, err := e.svc.Repo().Diff("demo", hist[0].Hash)
	if err != nil || len(diff) != 1 || !strings.Contains(diff[0].Patch, `+export const hello`) {
		t.Fatal(err, diff)
	}
	old, _, err := e.svc.Repo().Files("demo", hist[1].Hash)
	if err != nil {
		t.Fatal(err)
	}
	sk3, err := e.svc.Save(ctx, "demo", old, "Revert to "+hist[1].Hash[:7], "Owner")
	if err != nil || sk3.TreeHash != sk.TreeHash {
		t.Fatal(err)
	}
	if sk3.Functions[0].Status != skills.StatusApproved {
		t.Fatal("a revert to the approved tree should be approved again")
	}
}

func TestSaveRejects(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	cases := []struct {
		name  string
		slug  string
		files scripthost.Files
	}{
		{"bad slug", "Demo", scripthost.Files{"index.ts": "export const a = 1"}},
		{"no index", "demo", scripthost.Files{"main.ts": "export const a = 1"}},
		{"syntax", "demo", scripthost.Files{"index.ts": "export const ="}},
		{"describe-time call", "demo", scripthost.Files{"index.ts": `import { devices } from "popcan"; devices.status(); export const a = 1`}},
		{"unknown need", "demo", scripthost.Files{"index.ts": `import { fn } from "popcan"; export const a = fn({ needs: ["root"] }, () => 1)`}},
		{"need outside meta", "demo", scripthost.Files{"index.ts": `import { fn } from "popcan"; export const meta = { needs: ["net"] }; export const a = fn({ needs: ["kv"] }, () => 1)`}},
		{"bad host", "demo", scripthost.Files{"index.ts": `export const meta = { hosts: ["evil example"] }`}},
		{"bad risk", "demo", scripthost.Files{"index.ts": `import { fn } from "popcan"; export const a = fn({ risk: ["launchesRockets"] }, () => 1)`}},
		{"dot file", "demo", scripthost.Files{"index.ts": "export const a = 1", ".git/config": "x"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := e.svc.Save(ctx, c.slug, c.files, "x", "Owner"); err == nil {
				t.Fatal("saved")
			}
		})
	}
	if slugs, _ := e.svc.Repo().Slugs(); len(slugs) != 0 {
		t.Fatalf("rejected saves committed: %v", slugs)
	}
}

func TestHTTPHostList(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) }))
	defer srv.Close()
	e := newEnv(t)
	ctx := t.Context()
	src := `import { fn, http } from "popcan"
export const meta = { hosts: ["api.example.com"] }
export const get = fn({ why: "get", needs: ["net"], params: s_any() }, ({ url }: { url: string }) => http.fetch(url).body)
function s_any() { return {} }
`
	if _, err := e.svc.Save(ctx, "web", scripthost.Files{"index.ts": src}, "x", "Owner"); err != nil {
		t.Fatal(err)
	}
	_, err := e.svc.Call(ctx, owner, "web#get", json.RawMessage(`{"url":"`+srv.URL+`"}`), skills.Hooks{})
	if !errors.Is(err, scripthost.ErrScript) || !strings.Contains(err.Error(), "denied") {
		t.Fatalf("host outside the list reached: %v", err)
	}
}

func TestSync(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	if _, err := e.svc.Save(ctx, "demo", scripthost.Files{"index.ts": v1}, "first", "Owner"); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Delete(ctx, "demo", "Owner"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Get(ctx, "demo"); !errors.Is(err, skills.ErrNotFound) {
		t.Fatal(err)
	}
}
