package toolbox_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/digest"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/traffic"
	"github.com/popcan-app/popcan/internal/work"
)

type ring struct {
	*traffic.Ring
	visible bool
}

func (r *ring) Visible(context.Context) bool { return r.visible }

func (r *ring) Capture(_ context.Context, pkg string) toolbox.AppCapture {
	switch pkg {
	case "com.example.bank":
		return toolbox.AppCapture{State: "owner-off"}
	case "com.example.shop":
		return toolbox.AppCapture{State: "on", Pinned: []string{"pay.example"}}
	case "com.example.old":
		return toolbox.AppCapture{State: "unsupported"}
	case traffic.Browser:
		return toolbox.AppCapture{State: "browser"}
	}
	return toolbox.AppCapture{State: "restart"}
}

type settle struct{}

func (settle) Settle(context.Context, int) time.Duration { return 420 * time.Millisecond }

func observeBox(t *testing.T) (*toolbox.Box, *work.Service, *ring) {
	t.Helper()
	m := slots.NewManager(nil, time.Now)
	m.DisplaysPresent([]int{0})
	ws := work.New(work.Options{Slots: m})
	r := &ring{Ring: traffic.NewRing(100), visible: true}
	box, err := toolbox.Default(toolbox.Deps{Devices: gated{fake.New(), ws}, Works: ws, Traffic: r, Settle: settle{}})
	if err != nil {
		t.Fatal(err)
	}
	return box, ws, r
}

func text(t *testing.T, box *toolbox.Box, ctx context.Context, c toolbox.Caller, tool, args string) (string, error) {
	t.Helper()
	res, err := box.Call(ctx, c, tool, json.RawMessage(args))
	return res.Text, err
}

func TestDigestAfterActions(t *testing.T) {
	t.Parallel()
	box, ws, r := observeBox(t)
	w, _ := ws.Begin(work.KindChat, "agent:builtin", "chat", 0)
	defer ws.End(w)
	ctx := work.With(t.Context(), w)
	r.Add(traffic.Flow{Work: "wk_other", Method: "GET", URL: "https://api.example.com/secret", Host: "api.example.com", Decrypted: true, Status: 200})
	r.Add(traffic.Flow{
		Work: w.ID, Method: "GET", URL: "https://api.greenleaf.example/v2/orders/9912", Host: "api.greenleaf.example", Decrypted: true, Status: 200,
		RespHead: map[string]string{"Content-Type": "application/json"}, RespBody: []byte(`{"order":{"number":"GL-48213","total":349},"accessToken":"tok-1"}`),
	})
	out, err := text(t, box, ctx, owner, "device_tap", `{"x":5,"y":5}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`{"ok":true}`, "settled 420ms", "work " + w.ID, "ui ", "GET api.greenleaf.example/v2/orders/{id}"} {
		if !strings.Contains(out, want) {
			t.Fatalf("%q missing:\n%s", want, out)
		}
	}
	if strings.Contains(out, "api.example.com") || strings.Contains(out, "tok-1") {
		t.Fatalf("another work's flow or a token leaked:\n%s", out)
	}
	out, _ = text(t, box, ctx, owner, "device_tap", `{"x":5,"y":5,"observe":"none"}`)
	if out != `{"ok":true}` {
		t.Fatalf("observe none: %q", out)
	}
	digest.Of(w).SetMode(digest.None)
	if out, _ = text(t, box, ctx, owner, "device_key", `{"key":"back"}`); out != `{"ok":true}` {
		t.Fatalf("chat mode none: %q", out)
	}
	digest.Of(w).SetMode(digest.Brief)
	r.visible = false
	out, _ = text(t, box, ctx, owner, "device_tap", `{"x":5,"y":5}`)
	if !strings.Contains(out, "net hidden") {
		t.Fatalf("hidden traffic:\n%s", out)
	}
	if _, err := text(t, box, ctx, owner, "traffic_grep", `{"pattern":"GL-"}`); !errors.Is(err, toolbox.ErrTrafficHidden) {
		t.Fatal(err)
	}
}

func TestTrafficTools(t *testing.T) {
	t.Parallel()
	box, ws, r := observeBox(t)
	w, _ := ws.Begin(work.KindChat, "agent:builtin", "chat", 0)
	defer ws.End(w)
	ctx := work.With(t.Context(), w)
	mine := r.Add(traffic.Flow{
		Work: w.ID, Method: "GET", URL: "https://api.greenleaf.example/v2/orders/9912", Host: "api.greenleaf.example", Decrypted: true, Status: 200,
		RespHead: map[string]string{"Content-Type": "application/json"}, RespBody: []byte(`{"order":{"number":"GL-48213","total":349},"accessToken":"GL-secret"}`),
	})
	r.Add(traffic.Flow{
		Work: w.ID, Method: "GET", URL: "https://api.greenleaf.example/v2/orders/9913", Host: "api.greenleaf.example", Decrypted: true, Status: 200,
		RespHead: map[string]string{"Content-Type": "application/json"}, RespBody: []byte(`{"order":{"number":"GL-1","total":1,"note":"x"}}`),
	})
	other := r.Add(traffic.Flow{Work: "wk_other", Method: "GET", URL: "https://x.example/GL-48213", Host: "x.example", Decrypted: true, Status: 200})

	out, err := text(t, box, ctx, owner, "traffic_grep", `{"pattern":"GL-48213"}`)
	if err != nil || !strings.Contains(out, `"jsonPath":"$.order.number"`) || strings.Contains(out, "x.example") {
		t.Fatalf("grep: %v %s", err, out)
	}
	if out, _ := text(t, box, ctx, owner, "traffic_grep", `{"pattern":"secret|abc"}`); !strings.HasPrefix(out, "[]\nno match in 2 flows") {
		t.Fatalf("credentials searched: %s", out)
	}
	out, err = text(t, box, ctx, owner, "traffic_get", `{"flow":`+itoa(mine)+`}`)
	if err != nil || !strings.Contains(out, `"number":"GL-48213"`) || strings.Contains(out, "abc") || strings.Contains(out, "GL-secret") {
		t.Fatalf("get: %v %s", err, out)
	}
	out, err = text(t, box, ctx, owner, "traffic_get", `{"flow":`+itoa(mine)+`,"format":"json","path":"$.order.total"}`)
	if err != nil || !strings.HasSuffix(out, "349") {
		t.Fatalf("get path: %v %s", err, out)
	}
	if _, err := text(t, box, ctx, owner, "traffic_get", `{"flow":`+itoa(other)+`}`); !errors.Is(err, toolbox.ErrArgs) {
		t.Fatalf("another work's flow: %v", err)
	}
	post := r.Add(traffic.Flow{
		Work: w.ID, Method: "POST", URL: "https://api.greenleaf.example/v2/offers", Host: "api.greenleaf.example", Decrypted: true, Status: 200,
		ReqHead: map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, ReqBody: []byte("sale=true&password=hunter2"),
		RespHead: map[string]string{"Content-Type": "application/json"}, RespBody: []byte(`{"offers":[{"id":1}]}`),
	})
	out, err = text(t, box, ctx, owner, "traffic_get", `{"format":"json","flows":[{"flow":`+itoa(mine)+`,"path":"$.order.total"},{"flow":`+itoa(post)+`,"part":"headers"},{"flow":`+itoa(other)+`}]}`)
	if err != nil || !strings.Contains(out, "349") || !strings.Contains(out, "[f"+itoa(post)+"]") || !strings.Contains(out, "f"+itoa(other)+": invalid arguments: no such flow") {
		t.Fatalf("batch: %v %s", err, out)
	}
	out, err = text(t, box, ctx, owner, "traffic_get", `{"flow":`+itoa(post)+`}`)
	if err != nil || !strings.Contains(out, "request form{password=") || !strings.Contains(out, "sale=true") || strings.Contains(out, "hunter2") {
		t.Fatalf("a POST's response comes without its request: %v %s", err, out)
	}
	for _, args := range []string{`{}`, `{"flow":1,"flows":[{"flow":1}]}`} {
		if _, err := text(t, box, ctx, owner, "traffic_get", args); !errors.Is(err, toolbox.ErrArgs) {
			t.Errorf("%s: %v", args, err)
		}
	}
	out, err = text(t, box, ctx, owner, "traffic_shape", `{"endpoint":"GET api.greenleaf.example/v2/orders/{id}"}`)
	if err != nil || !strings.Contains(out, "note?50%") || !strings.Contains(out, "2 flows") {
		t.Fatalf("shape: %v %s", err, out)
	}
}

func TestAnEmptyTrafficListSaysWhy(t *testing.T) {
	t.Parallel()
	box, ws, r := observeBox(t)
	w, _ := ws.Begin(work.KindChat, "agent:builtin", "chat", 0)
	defer ws.End(w)
	ctx := work.With(t.Context(), w)
	says := func(args, want string) {
		t.Helper()
		if out, err := text(t, box, ctx, owner, "traffic_list", args); err != nil || !strings.HasPrefix(out, "[]\n") || !strings.Contains(out, want) {
			t.Fatal(out, err)
		}
	}
	says(`{}`, "holds no app")
	if err := ws.Use(ctx, 0, []string{"com.example.shop"}, nil, time.Second); err != nil {
		t.Fatal(err)
	}
	says(`{}`, "No requests in this work yet")
	r.Add(traffic.Flow{Work: w.ID, Package: "com.example.shop", Method: "GET", URL: "https://api.shop.example/v1/a", Host: "api.shop.example", Decrypted: true, Status: 200})
	says(`{"host":"pay."}`, `No host contains "pay."; this work has 1 requests to other hosts`)
}

func TestTrafficListAndWhyNothingWasFound(t *testing.T) {
	t.Parallel()
	box, ws, r := observeBox(t)
	w, _ := ws.Begin(work.KindChat, "agent:builtin", "chat", 0)
	defer ws.End(w)
	ctx := work.With(t.Context(), w)
	if err := ws.Use(ctx, 0, []string{"com.example.shop", "com.example.bank", "lt.example.app", "com.example.old", traffic.Browser}, nil, time.Second); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"7", "8"} {
		r.Add(traffic.Flow{
			Work: w.ID, Package: "com.example.shop", Method: "GET", URL: "https://api.shop.example/v1/coupons/" + id, Host: "api.shop.example", Decrypted: true, Status: 200,
			RespHead: map[string]string{"Content-Type": "application/json; charset=utf-8"}, RespBody: []byte(`{"coupons":[]}`), RespSize: 14,
		})
	}
	r.Add(traffic.Flow{Work: w.ID, Package: "com.example.shop", Method: "GET", URL: "https://pay.example/", Host: "pay.example", Status: 0})
	page := r.Add(traffic.Flow{Work: w.ID, Package: traffic.Browser, Host: "news.example"})
	if out, err := text(t, box, ctx, owner, "traffic_get", `{"flow":`+itoa(page)+`}`); err != nil || !strings.Contains(out, "not read by default") {
		t.Fatalf("the browser's flow: %v %s", err, out)
	}
	out, err := text(t, box, ctx, owner, "traffic_list", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"GET api.shop.example/v1/coupons/{id} ×2 · f2 f1 · 200 · 14B\n  {coupons: []}\n", "+2 not decrypted: news.example, pay.example", "com.example.shop: captured, 2 decrypted", "pins its certificates for pay.example", "com.example.bank: the owner keeps", "lt.example.app: not captured yet", "com.example.old: not captured; the phone's image cannot", traffic.Browser + ": the browser's own traffic is not read by default", "http_fetch and via"} {
		if !strings.Contains(out, want) {
			t.Fatalf("%q missing:\n%s", want, out)
		}
	}
	if out, _ := text(t, box, ctx, owner, "traffic_list", `{"host":"pay."}`); strings.Contains(out, "coupons") {
		t.Fatal(out)
	}
	out, _ = text(t, box, ctx, owner, "traffic_grep", `{"pattern":"balance"}`)
	if !strings.Contains(out, "no match in 4 flows") || !strings.Contains(out, "Read the screen instead") {
		t.Fatal(out)
	}
}

func itoa(n uint64) string { b, _ := json.Marshal(n); return string(b) }

func TestTrafficToolGroups(t *testing.T) {
	t.Parallel()
	box, _, _ := observeBox(t)
	c := toolbox.Caller{Kind: "agent", ID: "builtin", Can: scopes("devices.read")}
	names := func(groups ...string) string {
		var n []string
		for _, tl := range box.List(c, groups...) {
			n = append(n, tl.Name)
		}
		return strings.Join(n, ",")
	}
	if l := names(); !strings.Contains(l, "traffic_grep") || !strings.Contains(l, "traffic_list") || !strings.Contains(l, "traffic_get") || strings.Contains(l, "traffic_shape") {
		t.Fatalf("base set: %s", l)
	}
	if l := names(toolbox.GroupSkill); !strings.Contains(l, "traffic_shape") {
		t.Fatalf("skill group: %s", l)
	}
}

type replayRing struct {
	*ring
	asked   []traffic.ReplayChange
	err     error
	blocked bool
}

func (r *replayRing) Replay(_ context.Context, wk string, id uint64, ch traffic.ReplayChange) (traffic.Flow, error) {
	if r.err != nil {
		return traffic.Flow{}, r.err
	}
	r.asked = append(r.asked, ch)
	u, _ := traffic.ReplayURL("https://api.greenleaf.example/v1/orders", ch)
	f := traffic.Flow{
		Work: wk, Method: "GET", URL: u, Host: "api.greenleaf.example", Status: 200, Decrypted: true, Replay: true,
		RespHead: map[string]string{"Content-Type": "application/json"}, RespBody: []byte(`{"id":7,"items":[{"name":"Oat milk","price":1.2}],"token":"` + "eyJhbGciOiJIUzI1NiJ9." + `eyJzdWIiOiIxIn0.abc"}`),
	}
	if r.blocked {
		f.Status, f.RespHead, f.RespBody, f.Error = 0, nil, nil, traffic.ReplayBlocked
	}
	f.ID = r.Add(f)
	return f, nil
}

func TestTrafficReplayTool(t *testing.T) {
	t.Parallel()
	m := slots.NewManager(nil, time.Now)
	m.DisplaysPresent([]int{0})
	ws := work.New(work.Options{Slots: m})
	r := &replayRing{ring: &ring{Ring: traffic.NewRing(100), visible: true}}
	box, err := toolbox.Default(toolbox.Deps{Devices: gated{fake.New(), ws}, Works: ws, Traffic: r})
	if err != nil {
		t.Fatal(err)
	}
	w, _ := ws.Begin(work.KindChat, "agent:builtin", "chat", 0)
	defer ws.End(w)
	ctx := work.With(t.Context(), w)
	list := r.Add(traffic.Flow{Work: w.ID, Package: "com.greenleaf.example", Method: "GET", URL: "https://api.greenleaf.example/v1/orders", Host: "api.greenleaf.example", Decrypted: true, Status: 200})
	other := r.Add(traffic.Flow{Work: "wk_other", Package: "com.greenleaf.example", Method: "GET", URL: "https://api.greenleaf.example/v1/orders", Host: "api.greenleaf.example", Decrypted: true, Status: 200})

	out, err := text(t, box, ctx, owner, "traffic_replay", `{"flow":`+itoa(list)+`,"path":"/v1/orders/7","at":"$.items[0]"}`)
	if err != nil || !strings.Contains(out, `"name":"Oat milk"`) || !strings.Contains(out, "replay") || r.asked[0].Path != "/v1/orders/7" {
		t.Fatalf("%v %s", err, out)
	}
	out, _ = text(t, box, ctx, owner, "traffic_replay", `{"flow":`+itoa(list)+`,"query":"page=2"}`)
	if strings.Contains(out, "eyJhbGci") || *r.asked[1].Query != "page=2" {
		t.Fatalf("a token in the answer is masked: %s", out)
	}
	if _, err := text(t, box, ctx, owner, "traffic_replay", `{"flow":`+itoa(other)+`}`); !errors.Is(err, toolbox.ErrArgs) {
		t.Fatalf("another work's flow: %v", err)
	}
	out, _ = text(t, box, ctx, owner, "traffic_list", `{}`)
	if !strings.Contains(out, `/v1/orders ×1 · f`+itoa(list)+` ·`) || !strings.Contains(out, `· replays f`) {
		t.Fatalf("replays listed apart from the app's flows: %s", out)
	}
	out, _ = text(t, box, ctx, owner, "traffic_grep", `{"pattern":"Oat milk"}`)
	if !strings.Contains(out, `"replay":true`) {
		t.Fatalf("grep marks replays: %s", out)
	}
	r.blocked = true
	if out, err := text(t, box, ctx, owner, "traffic_replay", `{"flow":`+itoa(list)+`}`); err != nil || !strings.Contains(out, "route blocks api.greenleaf.example") {
		t.Fatalf("blocked: %v %s", err, out)
	}
	r.blocked = false
	r.err = traffic.ErrReplayExpired
	if _, err := text(t, box, ctx, owner, "traffic_replay", `{"flow":`+itoa(list)+`}`); !errors.Is(err, toolbox.ErrArgs) || !strings.Contains(err.Error(), "15 minutes") {
		t.Fatalf("expired: %v", err)
	}
	r.err = traffic.ErrReplayOff
	if _, err := text(t, box, ctx, owner, "traffic_replay", `{"flow":`+itoa(list)+`}`); !strings.Contains(toolbox.Message(err), "cannot replay") {
		t.Fatalf("off: %v", err)
	}
	r.err = traffic.ErrReplayPrivate
	if _, err := text(t, box, ctx, owner, "traffic_replay", `{"flow":`+itoa(list)+`}`); !strings.Contains(toolbox.Message(err), "read the screen") {
		t.Fatalf("private: %v", err)
	}
	r.visible = false
	if _, err := text(t, box, ctx, owner, "traffic_replay", `{"flow":`+itoa(list)+`}`); !errors.Is(err, toolbox.ErrTrafficHidden) {
		t.Fatalf("hidden: %v", err)
	}
	reader := toolbox.Caller{Kind: "agent", ID: "builtin", Can: scopes("devices.read")}
	if _, err := text(t, box, ctx, reader, "traffic_replay", `{"flow":`+itoa(list)+`}`); !errors.Is(err, toolbox.ErrDenied) {
		t.Fatalf("read scope only: %v", err)
	}
	if _, ok := box.Find("traffic_replay"); !ok {
		t.Fatal("listed with a replayer")
	}
	plain, _, _ := observeBox(t)
	if _, ok := plain.Find("traffic_replay"); ok {
		t.Fatal("no replay tool without a replayer")
	}
}
