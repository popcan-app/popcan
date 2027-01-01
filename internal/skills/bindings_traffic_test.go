package skills

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/traffic"
	"github.com/popcan-app/popcan/internal/work"
)

const trafficSkill = `import { fn, s, traffic } from "popcan"
const Promos = s.object({ items: s.array(s.object({ id: s.string() })), total: s.number() })
export const list = fn({ why: "List", needs: ["traffic"] }, () => traffic.since(0, { host: "greenleaf" }).map((f) => f.endpoint))
export const parse = fn({ why: "Parse", needs: ["traffic"] }, () => {
  const f = traffic.wait({ path: "/v2/promos", status: 200 }, { timeoutMs: 1000 })
  return traffic.json(f, Promos).items.length
})
export const wrong = fn({ why: "Wrong shape", needs: ["traffic"] }, () => traffic.json(traffic.wait({ path: "/v2/promos" }), s.object({ nope: s.string() })))
export const late = fn({ why: "Late", needs: ["traffic"] }, () => {
  const r = traffic.capture(() => "clicked", { path: "/v2/cart/{id}", method: "POST" }, { timeoutMs: 2000 })
  return [r.result, r.flow.status]
})
export const none = fn({ why: "Nothing", needs: ["traffic"] }, () => traffic.wait({ path: "/never" }, { timeoutMs: 50 }))
export const pinned = fn({ why: "Pinned", needs: ["traffic"] }, () => traffic.json(traffic.wait({ host: "pay.greenleaf" }, { timeoutMs: 50 })))
`

func gzipped(s string) []byte {
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	_, _ = w.Write([]byte(s))
	_ = w.Close()
	return b.Bytes()
}

func TestTrafficModule(t *testing.T) {
	t.Parallel()
	ws := work.New(work.Options{Slots: slots.NewManager(nil, time.Now)})
	w, _ := ws.Begin(work.KindRun, "owner:", "run", 0)
	defer ws.End(w)
	ring := traffic.NewRing(50)
	ring.Add(traffic.Flow{Work: "wk_other", Method: "GET", URL: "https://api.greenleaf.example/v2/secret", Host: "api.greenleaf.example", Status: 200})
	ring.Add(traffic.Flow{
		Work: w.ID, Method: "GET", URL: "https://api.greenleaf.example/v2/promos?page=1", Host: "api.greenleaf.example", Status: 200, Decrypted: true,
		RespHead: map[string]string{"Content-Type": "application/json", "Content-Encoding": "gzip"}, RespBody: gzipped(`{"items":[{"id":"a"},{"id":"b"}],"total":2}`),
	})
	marked := make(chan struct{}, 1)
	mod := trafficModule(trafficSource{ring: ring, work: runWork, mark: func() uint64 {
		defer func() { marked <- struct{}{} }()
		return ring.Seq()
	}})
	h := runnertest.New(t)
	files := scripthost.Files{"index.ts": trafficSkill}
	call := func(ctx context.Context, name string) (string, error) {
		out, err := h.Call(ctx, files, "index.ts", name, nil, false, scripthost.Env{Modules: map[string]scripthost.Module{"traffic": mod}, Granted: []string{"traffic"}})
		return string(out), err
	}
	ctx := work.With(t.Context(), w)
	if out, err := call(ctx, "list"); err != nil || out != `["GET api.greenleaf.example/v2/promos?page"]` {
		t.Fatalf("since: %s %v", out, err)
	}
	if out, err := call(ctx, "parse"); err != nil || out != "2" {
		t.Fatalf("json: %s %v", out, err)
	}
	if _, err := call(ctx, "wrong"); !errors.Is(err, scripthost.ErrScript) || !strings.Contains(err.Error(), "schema") {
		t.Fatalf("schema mismatch: %v", err)
	}
	go func() {
		<-marked
		time.Sleep(50 * time.Millisecond)
		ring.Add(traffic.Flow{Work: w.ID, Method: "POST", URL: "https://api.greenleaf.example/v2/cart/77", Host: "api.greenleaf.example", Status: 201})
	}()
	if out, err := call(ctx, "late"); err != nil || out != `["clicked",201]` {
		t.Fatalf("capture: %s %v", out, err)
	}
	if _, err := call(ctx, "none"); !errors.Is(err, scripthost.ErrScript) || !strings.Contains(err.Error(), "not captured") {
		t.Fatalf("wait timeout: %v", err)
	}
	ring.Add(traffic.Flow{Work: w.ID, Method: "GET", URL: "https://pay.greenleaf.example/", Host: "pay.greenleaf.example", Status: 0})
	if _, err := call(ctx, "pinned"); !errors.Is(err, scripthost.ErrScript) || !strings.Contains(err.Error(), "not decrypted") {
		t.Fatalf("a pinned flow: %v", err)
	}
	if _, err := call(t.Context(), "list"); !errors.Is(err, scripthost.ErrScript) {
		t.Fatalf("no work: %v", err)
	}
	out, err := h.Call(ctx, files, "index.ts", "list", nil, false, scripthost.Env{Modules: map[string]scripthost.Module{"traffic": mod}})
	if !errors.Is(err, scripthost.ErrCapability) {
		t.Fatalf("without the need: %s %v", out, err)
	}
}

func TestTrafficFixturesInSkillTests(t *testing.T) {
	t.Parallel()
	recs, _ := json.Marshal([]map[string]any{{"method": "GET", "url": "https://api.greenleaf.example/v2/promos", "status": 200, "body": map[string]any{"items": []any{map[string]any{"id": "x"}}, "total": 1}}})
	files := scripthost.Files{"index.ts": trafficSkill, "fixtures/traffic.json": string(recs)}
	out, err := runnertest.New(t).Call(t.Context(), files, "index.ts", "parse", nil, false, scripthost.Env{Modules: testModules(files), Granted: []string{"*"}})
	if err != nil || string(out) != "1" {
		t.Fatalf("%s %v", out, err)
	}
}

const replaySkill = `import { fn, traffic } from "popcan"
export const detail = fn({ why: "Detail", needs: ["traffic", "apps:lt.iki.app"] }, (p: { id: number }) =>
  traffic.replay({ host: "iki.lt", path: "/wp-json/iki-app/v1/orders" }, { path: "/wp-json/iki-app/v1/orders/" + p.id }))
export const byId = fn({ why: "By id", needs: ["traffic", "apps:lt.iki.app"] }, (p: { flow: number; query?: unknown }) =>
  traffic.replay(p.flow, { query: p.query as Record<string, string> }))
export const method = fn({ why: "Method", needs: ["traffic", "apps:lt.iki.app"] }, (p: { flow: number }) =>
  traffic.replay(p.flow, { path: "/x", method: "POST" } as never))
`

func TestTheBrowsersTrafficIsNotReadByDefault(t *testing.T) {
	t.Parallel()
	ws := work.New(work.Options{Slots: slots.NewManager(nil, time.Now)})
	w, _ := ws.Begin(work.KindRun, "owner:", "run", 0)
	defer ws.End(w)
	ctx := work.With(t.Context(), w)
	ring := traffic.NewRing(50)
	unread := true
	seen := ring.Add(traffic.Flow{Work: w.ID, Package: traffic.Browser, Method: "GET", URL: "https://shop.example/", Host: "shop.example"})
	mod := trafficModule(trafficSource{
		ring: ring, work: runWork, mark: ring.Seq, granted: []string{"traffic", "apps:" + traffic.Browser}, policy: within([]string{"shop.example"}),
		unread: func(context.Context) bool { return unread },
	})
	browser := map[string]any{"package": traffic.Browser}
	short := map[string]any{"timeoutMs": 10.0}
	for name, args := range map[string][]any{
		"since": {0.0, browser}, "wait": {browser, map[string]any{"timeoutMs": 60000.0}}, "json": {float64(seen)}, "replay": {browser},
	} {
		if _, err := mod[name].Call(ctx, args); !errors.Is(err, scripthost.ErrScript) || !strings.Contains(err.Error(), "not read by default") || !strings.Contains(err.Error(), `via "browser"`) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := mod["wait"].Call(ctx, []any{map[string]any{"path": "/orders"}, short}); err == nil || !strings.Contains(err.Error(), "not read by default") {
		t.Errorf("a run that may use the browser: %v", err)
	}
	if _, err := mod["wait"].Call(ctx, []any{map[string]any{"package": "com.example.shop"}, short}); err == nil || strings.Contains(err.Error(), "not read by default") {
		t.Errorf("another app: %v", err)
	}
	unread = false
	if got, err := mod["since"].Call(ctx, []any{0.0, browser}); err != nil || len(got.([]FlowView)) != 1 {
		t.Errorf("after the owner chose Always: %v %v", got, err)
	}
}

func within(hosts []string) func(context.Context) fetch.Policy {
	return func(context.Context) fetch.Policy {
		return fetch.Policy{Allow: hosts, Lists: "meta.hosts", Deny: []string{"*.blocked.iki.lt"}, DenyLists: "Agent settings"}
	}
}

func TestTrafficReplay(t *testing.T) {
	t.Parallel()
	ws := work.New(work.Options{Slots: slots.NewManager(nil, time.Now)})
	w, _ := ws.Begin(work.KindRun, "owner:", "run", 0)
	defer ws.End(w)
	ring := traffic.NewRing(50)
	list := ring.Add(traffic.Flow{Work: w.ID, Package: "lt.iki.app", Method: "GET", URL: "https://iki.lt/wp-json/iki-app/v1/orders", Host: "iki.lt", Status: 200, Decrypted: true})
	other := ring.Add(traffic.Flow{Work: "wk_other", Package: "lt.iki.app", Method: "GET", URL: "https://iki.lt/wp-json/iki-app/v1/orders", Host: "iki.lt", Status: 200, Decrypted: true})
	foreign := ring.Add(traffic.Flow{Work: w.ID, Package: "com.example.bank", Method: "GET", URL: "https://bank.example/a", Host: "bank.example", Status: 200, Decrypted: true})
	denied := ring.Add(traffic.Flow{Work: w.ID, Package: "lt.iki.app", Method: "GET", URL: "https://a.blocked.iki.lt/a", Host: "a.blocked.iki.lt", Status: 200, Decrypted: true})
	offHost := ring.Add(traffic.Flow{Work: w.ID, Package: "lt.iki.app", Method: "GET", URL: "https://cdn.iki.lt/a", Host: "cdn.iki.lt", Status: 200, Decrypted: true})
	ring.Add(traffic.Flow{Work: w.ID, Package: "lt.iki.app", Method: "POST", URL: "https://iki.lt/wp-json/iki-app/v1/orders", Host: "iki.lt", Status: 201, Decrypted: true})
	ring.Add(traffic.Flow{Work: w.ID, Package: "lt.iki.app", Method: "GET", URL: "https://iki.lt/wp-json/iki-app/v1/orders", Host: "iki.lt", Decrypted: true, Error: "reset"})
	ring.Add(traffic.Flow{Work: w.ID, Package: "lt.iki.web", Method: "GET", URL: "https://iki.lt/wp-json/iki-app/v1/orders", Host: "iki.lt", Status: 200, Decrypted: true})
	var asked []traffic.ReplayChange
	status := 200
	blocked := false
	replay := func(_ context.Context, wk string, id uint64, ch traffic.ReplayChange) (traffic.Flow, error) {
		if wk != w.ID || id != list {
			return traffic.Flow{}, traffic.ErrReplayNoFlow
		}
		asked = append(asked, ch)
		if blocked {
			return traffic.Flow{Work: wk, Method: "GET", Host: "iki.lt", Decrypted: true, Replay: true, Error: traffic.ReplayBlocked}, nil
		}
		u, _ := traffic.ReplayURL("https://iki.lt/wp-json/iki-app/v1/orders", ch)
		return traffic.Flow{Work: wk, Method: "GET", URL: u, Host: "iki.lt", Status: status, Decrypted: true, Replay: true, RespBody: []byte(`{"id":7,"items":[{"name":"Pienas"}]}`)}, nil
	}
	mod := trafficModule(trafficSource{ring: ring, work: runWork, mark: ring.Seq, replay: replay, granted: []string{"traffic", "apps:lt.iki.app"}, policy: within([]string{"iki.lt", "a.blocked.iki.lt"})})
	h := runnertest.New(t)
	files := scripthost.Files{"index.ts": replaySkill}
	call := func(name string, params any) (string, error) {
		p, _ := json.Marshal(params)
		out, err := h.Call(work.With(t.Context(), w), files, "index.ts", name, p, false, scripthost.Env{Modules: map[string]scripthost.Module{"traffic": mod}, Granted: []string{"traffic", "apps:lt.iki.app"}})
		return string(out), err
	}
	if out, err := call("detail", map[string]any{"id": 7}); err != nil || out != `{"id":7,"items":[{"name":"Pienas"}]}` || asked[0].Path != "/wp-json/iki-app/v1/orders/7" {
		t.Fatalf("detail: %s %v %+v", out, err, asked)
	}
	if _, err := call("byId", map[string]any{"flow": list, "query": map[string]any{"page": 2, "q": "a b"}}); err != nil || *asked[1].Query != "page=2&q=a+b" {
		t.Fatalf("query object: %v %+v", err, asked)
	}
	for name, c := range map[string]struct {
		fn     string
		params any
		want   error
		text   string
		class  string
	}{
		"other work's flow":     {"byId", map[string]any{"flow": other}, scripthost.ErrScript, "no such flow", ""},
		"other app":             {"byId", map[string]any{"flow": foreign}, scripthost.ErrCapability, "apps:com.example.bank", ""},
		"host not in meta":      {"byId", map[string]any{"flow": offHost}, scripthost.ErrCapability, "meta.hosts", ""},
		"a blocked host":        {"byId", map[string]any{"flow": denied}, scripthost.ErrCapability, "blocked hosts of Agent settings", ClassLocal},
		"method change":         {"method", map[string]any{"flow": list}, scripthost.ErrScript, "only path and query", ""},
		"query with a fragment": {"byId", map[string]any{"flow": list, "query": "a=1#x"}, scripthost.ErrScript, "query", ""},
	} {
		if _, err := call(c.fn, c.params); !errors.Is(err, c.want) || !strings.Contains(err.Error(), c.text) {
			t.Errorf("%s: %v", name, err)
		}
		if name == "host not in meta" || name == "a blocked host" {
			_, err := mod["replay"].Call(work.With(t.Context(), w), []any{float64(map[string]uint64{"host not in meta": offHost, "a blocked host": denied}[name])})
			if !errors.Is(err, c.want) || ClassOf(causeOf(err)) != c.class {
				t.Errorf("%s class: err=%v got=%q want=%q", name, err, ClassOf(causeOf(err)), c.class)
			}
		}
	}
	blocked = true
	if _, err := call("detail", map[string]any{"id": 8}); !errors.Is(err, scripthost.ErrScript) || !strings.Contains(err.Error(), "route blocks iki.lt") {
		t.Fatalf("blocked: %v", err)
	}
	blocked = false
	status = 401
	if _, err := call("detail", map[string]any{"id": 8}); !errors.Is(err, scripthost.ErrScript) || !strings.Contains(err.Error(), "answered 401") {
		t.Fatalf("expired session: %v", err)
	}
	noLease := trafficModule(trafficSource{ring: ring, work: runWork, mark: ring.Seq, replay: replay, granted: []string{"traffic"}, policy: within([]string{"iki.lt"})})
	_, err := h.Call(work.With(t.Context(), w), files, "index.ts", "byId", []byte(`{"flow":`+strconv.FormatUint(list, 10)+`}`), false, scripthost.Env{Modules: map[string]scripthost.Module{"traffic": noLease}, Granted: []string{"traffic", "apps:lt.iki.app"}})
	if !errors.Is(err, scripthost.ErrCapability) {
		t.Fatalf("without apps: granted to the run: %v", err)
	}
	if _, err := h.Call(t.Context(), files, "index.ts", "detail", []byte(`{"id":1}`), false, scripthost.Env{Modules: map[string]scripthost.Module{"traffic": mod}, Granted: []string{"traffic", "apps:lt.iki.app"}}); !errors.Is(err, scripthost.ErrScript) {
		t.Fatalf("no lease: %v", err)
	}
}

func TestTrafficReplayFixtures(t *testing.T) {
	t.Parallel()
	recs, _ := json.Marshal([]map[string]any{
		{"method": "GET", "url": "https://iki.lt/wp-json/iki-app/v1/orders", "status": 200, "body": []any{map[string]any{"id": 7}}},
		{"method": "GET", "url": "https://iki.lt/wp-json/iki-app/v1/orders/7", "status": 200, "body": map[string]any{"id": 7, "total": 3.5}},
	})
	files := scripthost.Files{"index.ts": replaySkill, "fixtures/traffic.json": string(recs)}
	out, err := runnertest.New(t).Call(t.Context(), files, "index.ts", "detail", []byte(`{"id":7}`), false, scripthost.Env{Modules: testModules(files), Granted: []string{"*"}})
	if err != nil || string(out) != `{"id":7,"total":3.5}` {
		t.Fatalf("%s %v", out, err)
	}
	if _, err := runnertest.New(t).Call(t.Context(), files, "index.ts", "detail", []byte(`{"id":8}`), false, scripthost.Env{Modules: testModules(files), Granted: []string{"*"}}); err == nil || !strings.Contains(err.Error(), "no recorded flow for GET https://iki.lt/wp-json/iki-app/v1/orders/8") {
		t.Fatalf("missing fixture: %v", err)
	}
}

func TestFlowFilterBody(t *testing.T) {
	t.Parallel()
	sale := traffic.Flow{Method: "POST", URL: "https://iki.lt/v2/offers", Host: "iki.lt", ReqBody: []byte("sale=true&page=1"), ReqSize: 16}
	all := traffic.Flow{Method: "POST", URL: "https://iki.lt/v2/offers", Host: "iki.lt"}
	for _, tc := range []struct {
		filter      map[string]any
		sale, whole bool
	}{
		{map[string]any{"path": "/v2/offers"}, true, true},
		{map[string]any{"path": "/v2/offers", "body": "sale=true"}, true, false},
		{map[string]any{"path": "/v2/offers", "body": ""}, false, true},
	} {
		q, err := filterArg([]any{tc.filter}, 0)
		if err != nil {
			t.Fatal(err)
		}
		if q.match(sale) != tc.sale || q.match(all) != tc.whole {
			t.Errorf("%v: sale %v, all %v", tc.filter, q.match(sale), q.match(all))
		}
	}
	if _, err := filterArg([]any{map[string]any{"body": strings.Repeat("x", maxBodyFilter+1)}}, 0); !errors.Is(err, scripthost.ErrScript) || !strings.Contains(err.Error(), "at most 1000") {
		t.Fatal(err)
	}
}
