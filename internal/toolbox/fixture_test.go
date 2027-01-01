package toolbox_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/traffic"
	"github.com/popcan-app/popcan/internal/work"
)

const fixtureSkill = `import { fn, traffic } from "popcan"
import { toOrders } from "./parse"
export const meta = { name: "Shop", needs: ["traffic"] }
export const orders = fn({ why: "Orders", needs: ["traffic"] }, () => toOrders(traffic.json(traffic.wait({ path: "/v2/orders" }))))
`

const fixtureParse = `export function toOrders(b: any): string[] { return b.orders.map((o: any) => o.number) }
`

const fixtureTest = `import { test, expect } from "popcan/test"
import page from "./fixtures/orders.json"
import { toOrders } from "./parse"
import { orders } from "./index"
test("parses the captured page", () => { expect(toOrders(page)).toEqual(["GL-1", "GL-2"]) })
test("reads the replayed traffic", async () => { expect(await orders({})).toEqual(["GL-1", "GL-2"]) })
`

func TestSkillsFixture(t *testing.T) {
	t.Parallel()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	clock := func() time.Time { return time.Unix(1000, 0) }
	sk := skills.New(skills.MemoryRepo(clock), st.Q, runnertest.New(t), skills.Deps{}, clock)
	rs := runs.New(st.Q, sk, clock, runs.Config{})
	rs.Start(t.Context())
	t.Cleanup(func() { _ = rs.Close() })
	m := slots.NewManager(nil, time.Now)
	m.DisplaysPresent([]int{0})
	ws := work.New(work.Options{Slots: m})
	r := &ring{Ring: traffic.NewRing(100), visible: true}
	box, err := toolbox.Default(toolbox.Deps{Skills: sk, Runs: rs, Devices: gated{fake.New(), ws}, Works: ws, Traffic: r, Wait: 10 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	w, _ := ws.Begin(work.KindChat, "agent:builtin", "chat", 0)
	defer ws.End(w)
	ctx := work.With(t.Context(), w)
	body := `{"accessToken":"GL-secret","orders":[{"number":"GL-1","note":"` + strings.Repeat("x", 3000) + `"},{"number":"GL-2"},{"number":"GL-3"}]}`
	flow := r.Add(traffic.Flow{
		Work: w.ID, Method: "GET", URL: "https://api.greenleaf.example/v2/orders?page=1&access_token=abc", Host: "api.greenleaf.example", Decrypted: true, Status: 200,
		RespHead: map[string]string{"Content-Type": "application/json"}, RespBody: []byte(body),
	})
	plain := r.Add(traffic.Flow{Work: w.ID, Method: "GET", URL: "https://api.greenleaf.example/logo.png", Host: "api.greenleaf.example", Decrypted: true, Status: 200, RespHead: map[string]string{"Content-Type": "image/png"}, RespBody: []byte("\x89PNG")})
	builder := toolbox.Caller{Kind: "agent", ID: "builtin", Label: "Built-in agent", Can: scopes("skills.read", "skills.draft", "skills.run", "devices.read")}

	if _, err := box.Call(ctx, builder, "skills_save", json.RawMessage(mustJSON(t, map[string]any{"slug": "shop", "files": []map[string]any{
		{"path": "index.ts", "content": fixtureSkill}, {"path": "parse.ts", "content": fixtureParse}, {"path": "parse.test.ts", "content": fixtureTest},
	}}))); err != nil {
		t.Fatal(err)
	}
	out, err := text(t, box, ctx, builder, "skills_fixture", `{"slug":"shop","flow":`+itoa(flow)+`,"name":"orders","items":2,"traffic":true}`)
	if err != nil || !strings.Contains(out, `"saved":true`) || !strings.Contains(out, `"cut":"$.orders 3 to 2, 1 texts to 2000 bytes"`) || !strings.Contains(out, `number: \"GL-1\"`) || strings.Contains(out, "one-line index.ts") {
		t.Fatalf("%v %s", err, out)
	}
	files, _, _, err := sk.Working(builder.Skills(), "shop")
	if err != nil {
		t.Fatal(err)
	}
	fx, tr := files["fixtures/orders.json"], files["fixtures/traffic.json"]
	if strings.Contains(fx+tr, "GL-secret") || strings.Contains(fx+tr, "abc") || strings.Contains(fx, "GL-3") || !strings.Contains(fx, "GL-2") || !strings.Contains(tr, "page=1") {
		t.Fatalf("fixture:\n%s\ntraffic:\n%s", fx, tr)
	}
	if _, err := text(t, box, ctx, builder, "skills_fixture", `{"slug":"shop","flow":`+itoa(flow)+`,"name":"orders","items":2,"traffic":true}`); err != nil {
		t.Fatal(err)
	}
	if files, _, _, _ = sk.Working(builder.Skills(), "shop"); strings.Count(files["fixtures/traffic.json"], `"method"`) != 1 {
		t.Fatalf("the same flow was added twice:\n%s", files["fixtures/traffic.json"])
	}
	if _, err := text(t, box, ctx, builder, "skills_fixture", `{"slug":"shop","flow":`+itoa(flow)+`,"name":"numbers","path":"$.orders","items":2,"traffic":true}`); err != nil {
		t.Fatal(err)
	}
	files, _, _, _ = sk.Working(builder.Skills(), "shop")
	var recs []struct {
		Body map[string]any `json:"body"`
	}
	if err := json.Unmarshal([]byte(files["fixtures/traffic.json"]), &recs); err != nil || len(recs) != 1 || recs[0].Body["orders"] == nil || strings.HasPrefix(strings.TrimSpace(files["fixtures/numbers.json"]), "{") {
		t.Fatalf("a path narrowed the recorded response: %v\n%s\n%s", err, files["fixtures/traffic.json"], files["fixtures/numbers.json"])
	}
	res, err := text(t, box, ctx, builder, "skills_test", `{"slug":"shop"}`)
	if err != nil || strings.Contains(res, `"passed":0`) || !strings.Contains(res, `"failed":[]`) {
		t.Fatalf("the fixtures do not feed the tests: %s", res)
	}

	cases := []struct {
		name string
		c    toolbox.Caller
		args string
		err  error
	}{
		{"not JSON", builder, `{"slug":"shop","flow":` + itoa(plain) + `,"name":"logo"}`, toolbox.ErrArgs},
		{"a bad name", builder, `{"slug":"shop","flow":` + itoa(flow) + `,"name":"../x"}`, toolbox.ErrArgs},
		{"the traffic name", builder, `{"slug":"shop","flow":` + itoa(flow) + `,"name":"traffic"}`, toolbox.ErrArgs},
		{"nothing at the path", builder, `{"slug":"shop","flow":` + itoa(flow) + `,"name":"x","path":"$.nope"}`, toolbox.ErrArgs},
		{"no traffic scope", toolbox.Caller{Kind: "agent", ID: "builtin", Can: scopes("skills.read", "skills.draft")}, `{"slug":"shop","flow":` + itoa(flow) + `,"name":"x"}`, toolbox.ErrDenied},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := text(t, box, ctx, c.c, "skills_fixture", c.args); !errors.Is(err, c.err) {
				t.Fatal(err)
			}
		})
	}
	if out, err := text(t, box, ctx, builder, "skills_guide", `{}`); err != nil || out != skills.Guide {
		t.Fatal(err, out)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const parallelSkill = `import { fn, traffic } from "popcan"
export const meta = { name: "Shop", needs: ["traffic"] }
export const offers = fn({ why: "Offers", needs: ["traffic"] }, () => {
  const sale = traffic.json(traffic.wait({ path: "/v2/offers", method: "POST", body: "sale=true" })) as any
  const all = traffic.json(traffic.wait({ path: "/v2/offers", method: "POST", body: "page=" })) as any
  return [sale.offers.length, all.offers.length]
})
`

const parallelTest = `import { test, expect } from "popcan/test"
import { offers } from "./index"
test("waits for each request by its body", async () => { expect(await offers({})).toEqual([1, 3]) })
`

func TestSkillsFixtureBatchKeepsParallelRequestsApart(t *testing.T) {
	t.Parallel()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	clock := func() time.Time { return time.Unix(1000, 0) }
	sk := skills.New(skills.MemoryRepo(clock), st.Q, runnertest.New(t), skills.Deps{}, clock)
	rs := runs.New(st.Q, sk, clock, runs.Config{})
	rs.Start(t.Context())
	t.Cleanup(func() { _ = rs.Close() })
	m := slots.NewManager(nil, time.Now)
	m.DisplaysPresent([]int{0})
	ws := work.New(work.Options{Slots: m})
	r := &ring{Ring: traffic.NewRing(100), visible: true}
	box, err := toolbox.Default(toolbox.Deps{Skills: sk, Runs: rs, Devices: gated{fake.New(), ws}, Works: ws, Traffic: r, Wait: 10 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	w, _ := ws.Begin(work.KindChat, "agent:builtin", "chat", 0)
	defer ws.End(w)
	ctx := work.With(t.Context(), w)
	post := func(form, resp string) uint64 {
		return r.Add(traffic.Flow{
			Work: w.ID, Method: "POST", URL: "https://api.shop.example/v2/offers", Host: "api.shop.example", Decrypted: true, Status: 200,
			ReqHead: map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, ReqBody: []byte(form),
			RespHead: map[string]string{"Content-Type": "application/json"}, RespBody: []byte(resp),
		})
	}
	all := post("page=1&token=s3cr3t-value", `{"offers":[{"id":1},{"id":2},{"id":3}]}`)
	sale := post("sale=true", `{"offers":[{"id":9}]}`)
	builder := toolbox.Caller{Kind: "agent", ID: "builtin", Label: "Built-in agent", Can: scopes("skills.read", "skills.draft", "skills.run", "devices.read")}
	if _, err := box.Call(ctx, builder, "skills_save", json.RawMessage(mustJSON(t, map[string]any{"slug": "shop", "files": []map[string]any{
		{"path": "index.ts", "content": parallelSkill}, {"path": "index.test.ts", "content": parallelTest},
	}}))); err != nil {
		t.Fatal(err)
	}
	_, before, _, _ := sk.Working(builder.Skills(), "shop")
	out, err := text(t, box, ctx, builder, "skills_fixture", `{"slug":"shop","traffic":true,"fixtures":[{"flow":`+itoa(sale)+`,"name":"sale"},{"flow":`+itoa(all)+`,"name":"all","items":5}]}`)
	if err != nil || !strings.Contains(out, `"fixtures":[{"path":"fixtures/sale.json"`) {
		t.Fatalf("%v %s", err, out)
	}
	files, after, _, _ := sk.Working(builder.Skills(), "shop")
	if after == before || files["fixtures/sale.json"] == "" || files["fixtures/all.json"] == "" {
		t.Fatal("the fixtures were not saved")
	}
	tr := files["fixtures/traffic.json"]
	if strings.Count(tr, `"method"`) != 2 || !strings.Contains(tr, `"reqBody": "sale=true"`) || strings.Contains(tr, "s3cr3t") {
		t.Fatalf("traffic.json:\n%s", tr)
	}
	res, err := text(t, box, ctx, builder, "skills_test", `{"slug":"shop"}`)
	if err != nil || strings.Contains(res, `"passed":0`) || !strings.Contains(res, `"failed":[]`) {
		t.Fatalf("the body filter does not tell the requests apart: %s", res)
	}
	for _, args := range []string{
		`{"slug":"shop","flow":` + itoa(sale) + `,"name":"x","fixtures":[{"flow":` + itoa(sale) + `,"name":"y"}]}`,
		`{"slug":"shop"}`,
	} {
		if _, err := text(t, box, ctx, builder, "skills_fixture", args); !errors.Is(err, toolbox.ErrArgs) {
			t.Errorf("%s: %v", args, err)
		}
	}
	out, err = text(t, box, ctx, builder, "skills_fixture", `{"slug":"shop","fixtures":[{"flow":`+itoa(sale)+`,"name":"ok"},{"flow":`+itoa(sale)+`,"name":"bad","path":"$.nope"},{"flow":`+itoa(all)+`,"name":"ok"}]}`)
	if err != nil || !strings.Contains(out, `"saved":true`) || !strings.Contains(out, `"failed":[{"name":"bad","flow":`+itoa(sale)+`,"why":"invalid arguments: nothing at that path"},{"name":"ok"`) {
		t.Fatalf("one bad fixture loses the others: %v %s", err, out)
	}
	if files, _, _, _ = sk.Working(builder.Skills(), "shop"); !strings.Contains(files["fixtures/ok.json"], "9") || files["fixtures/bad.json"] != "" {
		t.Fatal(files["fixtures/ok.json"])
	}
}

func TestALargeFixtureIsCutToFitAndBeginsTheDraft(t *testing.T) {
	t.Parallel()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	clock := func() time.Time { return time.Unix(1000, 0) }
	sk := skills.New(skills.MemoryRepo(clock), st.Q, runnertest.New(t), skills.Deps{}, clock)
	m := slots.NewManager(nil, time.Now)
	m.DisplaysPresent([]int{0})
	ws := work.New(work.Options{Slots: m})
	r := &ring{Ring: traffic.NewRing(100), visible: true}
	box, err := toolbox.Default(toolbox.Deps{Skills: sk, Devices: gated{fake.New(), ws}, Works: ws, Traffic: r})
	if err != nil {
		t.Fatal(err)
	}
	w, _ := ws.Begin(work.KindChat, "agent:builtin", "chat", 0)
	defer ws.End(w)
	ctx := work.With(t.Context(), w)
	add := func(path string, body any) uint64 {
		return r.Add(traffic.Flow{Work: w.ID, Package: shopApp, Method: "GET", URL: "https://api.greenleaf.example" + path, Host: "api.greenleaf.example", Decrypted: true, Status: 200, RespHead: map[string]string{"Content-Type": "application/json"}, RespBody: []byte(mustJSON(t, body))})
	}
	shop := add("/v2/shop", map[string]any{"rewards": shopList(40, func(i int) map[string]any {
		item := map[string]any{"id": i, "title": fmt.Sprintf("Reward %d", i), "terms": strings.Repeat("Valid in all stores. ", 110), "variants": shopList(12, func(k int) map[string]any {
			return map[string]any{"sku": k, "about": strings.Repeat("Fresh every day. ", 10)}
		})}
		if i == 33 {
			item["soldOut"] = true
		}
		return item
	})})
	fixed := map[string]any{}
	for i := range 3000 {
		fixed[fmt.Sprintf("store_%04d", i)] = map[string]any{"open": true, "address": "1 Main Street"}
	}
	stores := add("/v2/stores", fixed)
	slug := skills.AppSlug(shopApp)
	builder := toolbox.Caller{Kind: "agent", ID: "builtin", Label: "Built-in agent", Can: scopes("skills.read", "skills.draft", "devices.read")}
	out, err := text(t, box, ctx, builder, "skills_fixture", `{"slug":"`+slug+`","traffic":true,"fixtures":[{"flow":`+itoa(shop)+`,"name":"shop","items":10},{"flow":`+itoa(stores)+`,"name":"stores"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"saved":true`, "$.rewards 40 to ", "$.rewards[].variants 12 to ", "$ (fields) 3000 to ", "one-line index.ts", "soldOut?: true", "fixtures/traffic.json, cut in f" + itoa(shop)} {
		if !strings.Contains(out, want) {
			t.Errorf("%q missing:\n%s", want, out)
		}
	}
	files, _, draft, err := sk.Working(builder.Skills(), slug)
	if err != nil || !draft {
		t.Fatal("no draft holds the fixtures", err)
	}
	for _, name := range []string{"fixtures/shop.json", "fixtures/stores.json"} {
		if n := len(files[name]); n < 8<<10 || n > 64<<10 {
			t.Errorf("%s has %d bytes", name, n)
		}
	}
	if !strings.Contains(files["fixtures/shop.json"], `"soldOut": true`) || !strings.Contains(files["index.ts"], `app: "`+shopApp+`"`) {
		t.Error("the item of another shape is gone, or the draft is not of the app", files["index.ts"])
	}
}
