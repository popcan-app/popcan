package skills

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/scripthost"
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
	ws := work.New(work.Options{Slots: slots.NewManager(nil, time.Now)})
	w, _ := ws.Begin(work.KindRun, "owner:", "run", 0)
	defer ws.End(w)
	ring := traffic.NewRing(50)
	ring.Add(traffic.Flow{Work: "wk_other", Method: "GET", URL: "https://api.greenleaf.example/v2/secret", Host: "api.greenleaf.example", Status: 200})
	ring.Add(traffic.Flow{
		Work: w.ID, Method: "GET", URL: "https://api.greenleaf.example/v2/promos?page=1", Host: "api.greenleaf.example", Status: 200, Decrypted: true,
		RespHead: map[string]string{"Content-Type": "application/json", "Content-Encoding": "gzip"}, RespBody: gzipped(`{"items":[{"id":"a"},{"id":"b"}],"total":2}`),
	})
	mod := trafficModule(trafficSource{ring: ring, work: runWork, mark: ring.Seq})
	h := scripthost.New(nil, nil)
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
	recs, _ := json.Marshal([]map[string]any{{"method": "GET", "url": "https://api.greenleaf.example/v2/promos", "status": 200, "body": map[string]any{"items": []any{map[string]any{"id": "x"}}, "total": 1}}})
	files := scripthost.Files{"index.ts": trafficSkill, "fixtures/traffic.json": string(recs)}
	out, err := scripthost.New(nil, nil).Call(t.Context(), files, "index.ts", "parse", nil, false, scripthost.Env{Modules: testModules(files), Granted: []string{"*"}})
	if err != nil || string(out) != "1" {
		t.Fatalf("%s %v", out, err)
	}
}
