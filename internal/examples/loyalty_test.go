package examples_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/examples"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/storetest"
	"github.com/popcan-app/popcan/internal/traffic"
	"github.com/popcan-app/popcan/internal/views"
	"github.com/popcan-app/popcan/internal/wallet"
	"github.com/popcan-app/popcan/internal/widgets"
	"github.com/popcan-app/popcan/internal/work"
)

const (
	shopApp  = "com.greenleaf.example"
	shopSlug = "com-greenleaf-example"
	shopAPI  = "https://api.greenleaf.example"
	rowsSeen = 2
)

type shopOffer struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Text     string `json:"text"`
	Ends     string `json:"ends"`
	Personal bool   `json:"personal"`
	Active   bool   `json:"active"`
	Points   int    `json:"points"`
}

// shop is the app of a shop on a phone with its server: the app signs in, a replay without its sign-in is refused.
type shop struct {
	*fake.Devices
	mu      sync.Mutex
	ring    *traffic.Ring
	work    string
	offers  []shopOffer
	bought  []map[string]any
	open    bool
	top     int
	taps    []string
	asked   []string
	refused bool
}

func (s *shop) flow(method, path string, status int, replay bool, body any) traffic.Flow {
	raw, _ := json.Marshal(body)
	f := traffic.Flow{
		Work: s.work, Package: shopApp, Method: method, URL: shopAPI + path, Host: "api.greenleaf.example", Status: status, Decrypted: true, Replay: replay,
		RespHead: map[string]string{"content-type": "application/json"}, RespBody: raw, RespSize: int64(len(raw)),
	}
	f.ID = s.ring.Add(f)
	return f
}

func (s *shop) StopApp(context.Context, string, int) error { return nil }

func (s *shop) LaunchApp(context.Context, int, string, int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.open, s.top = false, 0
	s.flow("GET", "/v1/card", 200, false, map[string]any{"number": "2900001234566", "points": 1240, "worth": 12.4, "tier": "Gold"})
	return nil
}

func (s *shop) Act(_ context.Context, _ int, sel agenttools.Selector, act agenttools.Action) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case act.Kind == "click" && sel.Text == "Offers":
		s.open = true
	case act.Kind == "scroll" && s.open:
		s.top = min(s.top+rowsSeen, max(0, len(s.offers)-rowsSeen))
	default:
		return agenttools.ErrNotFound
	}
	return nil
}

func (s *shop) UITree(context.Context, int) (agenttools.UINode, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := func(v string) string { return shopApp + ":id/" + v }
	root := agenttools.UINode{Bounds: [4]int{0, 0, 1080, 2400}}
	if !s.open {
		return root, nil
	}
	list := agenttools.UINode{Resource: id("offer_list"), Bounds: [4]int{0, 0, 1080, 2400}}
	for i, o := range s.offers[s.top:min(s.top+rowsSeen, len(s.offers))] {
		y := i * 200
		card := agenttools.UINode{Resource: id("offer_card"), Bounds: [4]int{0, y, 1080, y + 200}, Children: []agenttools.UINode{{Text: o.Title, Resource: id("offer_title")}}}
		if o.Points > 0 {
			card.Children = append(card.Children, agenttools.UINode{Text: fmt.Sprint(o.Points, " points"), Resource: id("offer_points")})
		}
		if !o.Active {
			card.Children = append(card.Children, agenttools.UINode{Text: "Activate", Resource: id("offer_activate"), Bounds: [4]int{800, y, 1000, y + 100}})
		}
		list.Children = append(list.Children, card)
	}
	root.Children = []agenttools.UINode{list}
	return root, nil
}

func (s *shop) Tap(_ context.Context, _, _, y int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	o := &s.offers[s.top+y/200]
	s.taps = append(s.taps, o.ID)
	status := 200
	if s.refused {
		status = 409
	} else {
		o.Active = true
	}
	s.flow("POST", "/v1/offers/"+o.ID+"/activate", status, false, map[string]any{})
	return nil
}

func (s *shop) replay(_ context.Context, _ string, id uint64, ch traffic.ReplayChange) (traffic.Flow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if f, ok := s.ring.Get(id); !ok || f.Package != shopApp {
		return traffic.Flow{}, traffic.ErrReplayNoFlow
	}
	query := ""
	if ch.Query != nil {
		query = *ch.Query
	}
	s.asked = append(s.asked, strings.TrimSuffix(ch.Path+"?"+query, "?"))
	switch ch.Path {
	case "/v1/offers":
		return s.flow("GET", ch.Path, 200, true, map[string]any{"items": s.offers}), nil
	case "/v1/purchases":
		v, _ := url.ParseQuery(query)
		var page int
		_, _ = fmt.Sscan(v.Get("page"), &page)
		from := (page - 1) * 2
		to := min(from+2, len(s.bought))
		var next any
		if to < len(s.bought) {
			next = page + 1
		}
		return s.flow("GET", ch.Path+"?"+query, 200, true, map[string]any{"items": s.bought[from:to], "next": next}), nil
	}
	return s.flow("GET", ch.Path, 404, true, map[string]any{}), nil
}

func purchase(n int) map[string]any {
	return map[string]any{
		"id": fmt.Sprintf("r%d", n), "at": time.Date(2026, 12, n, 12, 0, 0, 0, time.UTC).Format(time.RFC3339), "shop": "Greenleaf Harbour", "total": 2.5,
		"lines": []any{map[string]any{"name": "Milk", "qty": 2, "sum": 2.5}},
	}
}

func TestTheLoyaltyCardFillsTheWalletFromAShop(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(ctx, storetest.File(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	at := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	now := func() time.Time { return at }
	data := agentdata.New(t.TempDir(), now)
	t.Cleanup(func() { _ = data.Close() })
	works := work.New(work.Options{Slots: slots.NewManager(nil, time.Now)})
	w, err := works.Begin(work.KindRun, "owner:", "run", 0)
	if err != nil {
		t.Fatal(err)
	}
	defer works.End(w)
	s := &shop{
		Devices: fake.New(), ring: traffic.NewRing(200), work: w.ID,
		offers: []shopOffer{
			{ID: "c1", Title: "Rye bread -20%", Ends: "2026-12-27T21:59:59Z"},
			{ID: "c2", Title: "Free coffee", Ends: "2026-12-31T21:59:59Z", Points: 300},
			{ID: "c3", Title: "Tea -10%", Ends: "2026-12-30T21:59:59Z", Active: true},
			{ID: "p1", Title: "Apples -30%", Ends: "2026-12-24T21:59:59Z", Personal: true},
		},
		bought: []map[string]any{purchase(18), purchase(11), purchase(4)},
	}
	wal, wid := wallet.New(st, now), widgets.New(st.Q, now)
	svc := skills.New(skills.MemoryRepo(now), st.Q, runnertest.New(t), skills.Deps{Devices: s, Data: data, Widgets: wid, Wallet: wal, Traffic: s.ring, Replay: s.replay}, now)
	drawn := views.New(views.Deps{Q: st.Q, Skills: svc, Data: data, Widgets: wid, Wallet: wal, Tx: st.Tx, Now: now})
	data.OnChange(drawn.DataChanged)
	svc.OnCode(drawn.Touch)

	e, err := examples.Get("loyalty-card")
	if err != nil {
		t.Fatal(err)
	}
	sk, err := svc.Save(ctx, shopSlug, e.Module(), "Start", "Owner")
	if err != nil {
		t.Fatal(err)
	}
	rv, err := svc.Review(ctx, shopSlug)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(sk.Functions))
	for _, f := range sk.Functions {
		names = append(names, f.Name)
	}
	if _, err := svc.ApproveAnyway(ctx, shopSlug, names, rv.Shown); err != nil {
		t.Fatal(err)
	}
	sync := func() (string, error) {
		s.taps, s.asked = nil, nil
		out, err := svc.Call(work.With(ctx, w), skills.Caller{Kind: "owner"}, shopSlug+"#sync", nil, skills.Hooks{})
		if drawn.Flush(ctx) {
			t.Fatal("scripts were gone")
		}
		return string(out), err
	}
	offers := func() map[string]string {
		l, err := wal.List(ctx, wallet.KindOffer, "", "", 100, true)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, o := range l.Items {
			out[strings.TrimPrefix(o.Key, "offer.")] = o.Status + o.Data.Badge
		}
		return out
	}

	if out, err := sync(); err != nil || out != `{"offers":4,"on":3,"purchases":3}` {
		t.Fatal(out, err)
	}
	if !slices.Equal(s.taps, []string{"c1", "p1"}) || !slices.Equal(s.asked, []string{"/v1/offers", "/v1/purchases?page=1", "/v1/purchases?page=2"}) {
		t.Fatalf("tapped %v, asked %v", s.taps, s.asked)
	}
	cards, err := wal.List(ctx, wallet.KindCard, "", "", 10, true)
	if err != nil || len(cards.Items) != 1 {
		t.Fatalf("%+v %v", cards, err)
	}
	c := cards.Items[0]
	if c.Number != "2900001234566" || c.CodeFormat != "ean13" || c.Balance != "1240" || c.BalanceValue != "€12.40" || c.Data.Tier != "Gold" {
		t.Fatalf("%+v", c)
	}
	if got := offers(); len(got) != 4 || got["c1"] != "activeOn" || got["c2"] != "active300 pts" || got["p1"] != "activeOn" {
		t.Fatalf("%v", got)
	}
	if l, err := drawn.List(ctx, shopSlug); err != nil || len(l) != 1 || l[0].Error != "" {
		t.Fatalf("%+v %v", l, err)
	}

	at = at.Add(24 * time.Hour)
	s.bought = slices.Insert(s.bought, 0, purchase(19))
	s.offers = slices.Delete(s.offers, 0, 1)
	if out, err := sync(); err != nil || out != `{"offers":3,"on":2,"purchases":4}` || len(s.taps) != 0 || len(s.asked) != 2 {
		t.Fatal(out, err, s.taps, s.asked)
	}
	if got := offers(); len(got) != 3 || got["c1"] != "" {
		t.Fatalf("an offer that is gone stayed: %v", got)
	}
}
