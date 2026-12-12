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

func (r *ring) Capture(_ context.Context, _, pkg string) toolbox.AppCapture {
	switch pkg {
	case "com.example.bank":
		return toolbox.AppCapture{State: "owner-off"}
	case "com.example.shop":
		return toolbox.AppCapture{State: "on", Pinned: []string{"pay.example"}}
	case "com.example.old":
		return toolbox.AppCapture{State: "unsupported"}
	}
	return toolbox.AppCapture{State: "restart"}
}

type settle struct{}

func (settle) Settle(context.Context, string, int) time.Duration { return 420 * time.Millisecond }

func observeBox(t *testing.T) (*toolbox.Box, *work.Service, *ring) {
	t.Helper()
	m := slots.NewManager(nil, time.Now)
	m.DisplaysPresent("pixel-1", []int{0})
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
	box, ws, r := observeBox(t)
	w, _ := ws.Begin(work.KindChat, "agent:builtin", "chat", 0)
	defer ws.End(w)
	ctx := work.With(t.Context(), w)
	r.Add(traffic.Flow{Work: "wk_other", Method: "GET", URL: "https://api.example.com/secret", Host: "api.example.com", Decrypted: true, Status: 200})
	r.Add(traffic.Flow{
		Work: w.ID, Method: "GET", URL: "https://api.greenleaf.example/v2/orders/9912", Host: "api.greenleaf.example", Decrypted: true, Status: 200,
		RespHead: map[string]string{"Content-Type": "application/json"}, RespBody: []byte(`{"order":{"number":"GL-48213","total":349},"accessToken":"tok-1"}`),
	})
	out, err := text(t, box, ctx, owner, "device_tap", `{"device":"pixel-1","x":5,"y":5}`)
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
	out, _ = text(t, box, ctx, owner, "device_tap", `{"device":"pixel-1","x":5,"y":5,"observe":"none"}`)
	if out != `{"ok":true}` {
		t.Fatalf("observe none: %q", out)
	}
	digest.Of(w).SetMode(digest.None)
	if out, _ = text(t, box, ctx, owner, "device_key", `{"device":"pixel-1","key":"back"}`); out != `{"ok":true}` {
		t.Fatalf("chat mode none: %q", out)
	}
	digest.Of(w).SetMode(digest.Brief)
	r.visible = false
	out, _ = text(t, box, ctx, owner, "device_tap", `{"device":"pixel-1","x":5,"y":5}`)
	if !strings.Contains(out, "net hidden") {
		t.Fatalf("hidden traffic:\n%s", out)
	}
	if _, err := text(t, box, ctx, owner, "traffic_grep", `{"pattern":"GL-"}`); !errors.Is(err, toolbox.ErrTrafficHidden) {
		t.Fatal(err)
	}
}

func TestTrafficTools(t *testing.T) {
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
	if err != nil || !strings.Contains(out, `number: "GL-48213"`) || strings.Contains(out, "abc") || strings.Contains(out, "GL-secret") {
		t.Fatalf("get: %v %s", err, out)
	}
	out, err = text(t, box, ctx, owner, "traffic_get", `{"flow":`+itoa(mine)+`,"format":"json","path":"$.order.total"}`)
	if err != nil || !strings.HasSuffix(out, "349") {
		t.Fatalf("get path: %v %s", err, out)
	}
	if _, err := text(t, box, ctx, owner, "traffic_get", `{"flow":`+itoa(other)+`}`); !errors.Is(err, toolbox.ErrArgs) {
		t.Fatalf("another work's flow: %v", err)
	}
	out, err = text(t, box, ctx, owner, "traffic_shape", `{"endpoint":"GET api.greenleaf.example/v2/orders/{id}"}`)
	if err != nil || !strings.Contains(out, "note?50%") || !strings.Contains(out, "2 flows") {
		t.Fatalf("shape: %v %s", err, out)
	}
}

func TestTrafficListAndWhyNothingWasFound(t *testing.T) {
	box, ws, r := observeBox(t)
	w, _ := ws.Begin(work.KindChat, "agent:builtin", "chat", 0)
	defer ws.End(w)
	ctx := work.With(t.Context(), w)
	if err := ws.Use(ctx, "pixel-1", 0, []string{"com.example.shop", "com.example.bank", "lt.example.app", "com.example.old"}, nil, time.Second); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"7", "8"} {
		r.Add(traffic.Flow{
			Work: w.ID, Package: "com.example.shop", Method: "GET", URL: "https://api.shop.example/v1/coupons/" + id, Host: "api.shop.example", Decrypted: true, Status: 200,
			RespHead: map[string]string{"Content-Type": "application/json; charset=utf-8"}, RespBody: []byte(`{"coupons":[]}`), RespSize: 14,
		})
	}
	r.Add(traffic.Flow{Work: w.ID, Package: "com.example.shop", Method: "GET", URL: "https://pay.example/", Host: "pay.example", Status: 0})
	out, err := text(t, box, ctx, owner, "traffic_list", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"endpoint":"GET api.shop.example/v1/coupons/{id}"`, `"type":"application/json"`, `"bytes":28`, `"decrypted":true`, "com.example.shop: captured, 2 decrypted", "pins its certificates for pay.example", "com.example.bank: the owner keeps", "lt.example.app: not captured yet", "com.example.old: not captured; this device's image cannot"} {
		if !strings.Contains(out, want) {
			t.Fatalf("%q missing:\n%s", want, out)
		}
	}
	if out, _ := text(t, box, ctx, owner, "traffic_list", `{"host":"pay."}`); strings.Contains(out, "coupons") {
		t.Fatal(out)
	}
	out, _ = text(t, box, ctx, owner, "traffic_grep", `{"pattern":"balance"}`)
	if !strings.Contains(out, "no match in 3 flows") || !strings.Contains(out, "Read the screen instead") {
		t.Fatal(out)
	}
}

func itoa(n uint64) string { b, _ := json.Marshal(n); return string(b) }

func TestTrafficToolGroups(t *testing.T) {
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
