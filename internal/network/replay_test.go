package network

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/traffic"
)

type replayRig struct {
	s     *Service
	sent  []traffic.ReplayRequest
	holds bool
}

func newReplayRig(t *testing.T) *replayRig {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	s, err := New(ctx, st.Q, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	r := &replayRig{s: s, holds: true}
	s.Holds = func(pkg, lease string) bool {
		return r.holds && pkg == "lt.iki.app" && lease == "w1"
	}
	for _, pkg := range []string{"lt.iki.app", "com.example.other"} {
		if err := s.SetPolicy(ctx, traffic.AppPolicy{Package: pkg, Mode: traffic.Always, Consent: true}); err != nil {
			t.Fatal(err)
		}
	}
	s.SetReplaySender(func(_ context.Context, req traffic.ReplayRequest) (traffic.Flow, error) {
		r.sent = append(r.sent, req)
		return traffic.Flow{
			Package: "spoofed", Work: "spoofed", Method: "GET", URL: "https://evil.example/", Status: 200, Decrypted: true, Reason: "direct:replay",
			ReqHead: req.Header, RespHead: map[string]string{"Content-Type": "application/json", "Set-Cookie": "sid=2"}, RespBody: []byte(`{"id":42}`),
		}, nil
	})
	return r
}

func (r *replayRig) add(f traffic.Flow) uint64 { return r.s.AddFlow(f) }

func iki(mut ...func(*traffic.Flow)) traffic.Flow {
	f := traffic.Flow{
		Package: "lt.iki.app", Work: "w1", UID: 10123, Host: "iki.lt", Dst: "203.0.113.7:443", Decrypted: true, Status: 200,
		Method: "GET", URL: "https://iki.lt/wp-json/iki-app/v1/orders", ReqHead: map[string]string{"Cookie": "sid=1", "Authorization": "Bearer t"},
	}
	for _, m := range mut {
		m(&f)
	}
	return f
}

func TestReplaySendsTheAppsRequestThroughTheDevice(t *testing.T) {
	r := newReplayRig(t)
	id := r.add(iki())
	if got, _ := r.s.Ring.Get(id); got.ReqHead["Cookie"] != "[redacted]" {
		t.Fatal("the ring still redacts the app's credentials")
	}
	f, err := r.s.Replay(t.Context(), "w1", id, traffic.ReplayChange{Path: "/wp-json/iki-app/v1/orders/42"})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.sent) != 1 || r.sent[0].Header["Cookie"] != "sid=1" || r.sent[0].URL != "https://iki.lt/wp-json/iki-app/v1/orders/42" || r.sent[0].Host != "iki.lt" {
		t.Fatalf("sent %+v", r.sent)
	}
	if !f.Replay || f.Work != "w1" || f.Package != "lt.iki.app" || f.URL != "https://iki.lt/wp-json/iki-app/v1/orders/42" || f.ID == 0 {
		t.Fatalf("the server, not the sidecar, names the flow: %+v", f)
	}
	if f.ReqHead["Cookie"] != "[redacted]" || f.RespHead["Set-Cookie"] != "[redacted]" || string(f.RespBody) != `{"id":42}` {
		t.Fatalf("the replay is stored and returned like any flow: %+v", f)
	}
	if _, err := r.s.Replay(t.Context(), "w1", f.ID, traffic.ReplayChange{}); !errors.Is(err, traffic.ErrReplayNoFlow) {
		t.Fatalf("a replay of a replay: %v", err)
	}
	r.s.Ring.Hide(func(f traffic.Flow) traffic.Flow { f.RespBody = []byte("hidden"); return f })
	if f, err = r.s.Replay(t.Context(), "w1", id, traffic.ReplayChange{Path: "/wp-json/iki-app/v1/orders/43"}); err != nil || string(f.RespBody) != "hidden" {
		t.Fatalf("a replay passes the mask: %q %v", f.RespBody, err)
	}
}

func TestReplayRefusals(t *testing.T) {
	r := newReplayRig(t)
	post := r.add(iki(func(f *traffic.Flow) { f.Method = "POST" }))
	plain := r.add(iki(func(f *traffic.Flow) { f.Decrypted = false }))
	other := r.add(iki(func(f *traffic.Flow) { f.Package, f.Work = "com.example.other", "w2" }))
	mine := r.add(iki())
	cases := []struct {
		name string
		work string
		id   uint64
		ch   traffic.ReplayChange
		want error
	}{
		{"post", "w1", post, traffic.ReplayChange{}, traffic.ErrReplayMethod},
		{"not decrypted", "w1", plain, traffic.ReplayChange{}, traffic.ErrReplayNotSaved},
		{"other app's flow", "w1", other, traffic.ReplayChange{}, traffic.ErrReplayNoFlow},
		{"no work", "", mine, traffic.ReplayChange{}, traffic.ErrReplayNoFlow},
		{"unknown", "w1", 999, traffic.ReplayChange{}, traffic.ErrReplayNoFlow},
		{"other host", "w1", mine, traffic.ReplayChange{Path: "//evil.example/x"}, traffic.ErrReplayTarget},
	}
	for _, c := range cases {
		if _, err := r.s.Replay(t.Context(), c.work, c.id, c.ch); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
	}
	r.holds = false
	if _, err := r.s.Replay(t.Context(), "w1", mine, traffic.ReplayChange{}); !errors.Is(err, traffic.ErrReplayLease) {
		t.Fatalf("lease gone: %v", err)
	}
	r.holds = true
	if err := r.s.SetPolicy(t.Context(), traffic.AppPolicy{Package: "lt.iki.app", Mode: traffic.Never}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.Replay(t.Context(), "w1", mine, traffic.ReplayChange{}); !errors.Is(err, traffic.ErrReplayPrivate) {
		t.Fatalf("owner's never: %v", err)
	}
	if len(r.sent) != 0 {
		t.Fatalf("refused replays sent %d requests", len(r.sent))
	}
	r.s.ClearFlows()
	if r.s.Replays.Kept("w1", mine) {
		t.Fatal("clearing flows forgets their requests")
	}
}

func TestReplayExpires(t *testing.T) {
	r := newReplayRig(t)
	now := time.Now()
	r.s.Replays = traffic.NewReplays(func() time.Time { return now })
	id := r.add(iki())
	now = now.Add(traffic.ReplayMaxAge + time.Minute)
	if _, err := r.s.Replay(t.Context(), "w1", id, traffic.ReplayChange{}); !errors.Is(err, traffic.ErrReplayExpired) {
		t.Fatalf("stale token: %v", err)
	}
}
