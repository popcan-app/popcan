package examples_test

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/assets"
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

	shopPictures = "https://images.greenleaf.example/"
	rowsSeen     = 2
)

type shopOffer struct {
	ID       string  `json:"id"`
	Type     string  `json:"type"`
	Title    string  `json:"title"`
	Text     string  `json:"text"`
	Category *string `json:"category"`
	Price    *string `json:"price"`
	OldPrice *string `json:"oldPrice"`
	Percent  *int    `json:"percent"`
	Label    *string `json:"label"`
	Points   int     `json:"points"`
	Progress int     `json:"progress"`
	Picture  *string `json:"picture"`
	Personal bool    `json:"personal"`
	Active   *bool   `json:"active"`
	Starts   string  `json:"starts"`
	Ends     string  `json:"ends"`
}

func offer(id, kind, category, ends string) shopOffer {
	o := shopOffer{ID: id, Type: kind, Title: "Offer " + id, Text: "One pack", Picture: new(shopPictures + id + ".png"), Starts: "2026-12-14T00:00:00Z", Ends: ends + "T21:59:59Z"}
	if category != "" {
		o.Category = &category
	}
	return o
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
	// personal is the switch in the profile of the app.
	personal bool
	pictures []string
	groups   []any
	page     int
}

func (s *shop) picture(_ context.Context, req fetch.Request) (fetch.Response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pictures = append(s.pictures, strings.TrimPrefix(req.URL, shopPictures))
	if strings.HasSuffix(req.URL, "gone.png") {
		return fetch.Response{Status: 404}, nil
	}
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	n := len(s.pictures)
	img.Set(n%8, n/8, color.White)
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return fetch.Response{Status: 200, Encoding: "base64", Body: base64.StdEncoding.EncodeToString(b.Bytes())}, nil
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
		if o.Active != nil && !*o.Active {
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
		o.Active = new(true)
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
	case "/v1/profile":
		return s.flow("GET", ch.Path, 200, true, map[string]any{"personalOffers": s.personal}), nil
	case "/v1/categories":
		if s.groups != nil {
			return s.flow("GET", ch.Path, 200, true, map[string]any{"items": s.groups}), nil
		}
		return s.flow("GET", ch.Path, 200, true, map[string]any{"items": []any{
			map[string]any{"id": "dairy", "name": "Dairy and eggs", "picture": shopPictures + "dairy.png"},
			map[string]any{"id": "bread", "name": "Bread and bakery", "picture": shopPictures + "gone.png"},
			map[string]any{"id": "pantry", "name": "Pantry", "picture": nil},
		}}), nil
	case "/v1/offers":
		return s.flow("GET", ch.Path, 200, true, map[string]any{"items": s.offers}), nil
	case "/v1/purchases":
		v, _ := url.ParseQuery(query)
		var page int
		_, _ = fmt.Sscan(v.Get("page"), &page)
		size := cmp.Or(s.page, 2)
		from := (page - 1) * size
		to := min(from+size, len(s.bought))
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
		"id": fmt.Sprintf("r%d", n), "at": time.Date(2026, 12, n, 12, 0, 0, 0, time.UTC).Format(time.RFC3339), "shop": "Greenleaf Harbour", "total": 2.5, "saved": 0.5, "points": 2,
		"lines": []any{map[string]any{"name": "Milk Äppel", "qty": 2, "price": 1.25, "sum": 2.5, "saved": 0.5}},
	}
}

// visited is the example skill, saved and approved, beside the shop it reads.
type visited struct {
	wal   *wallet.Service
	drawn *views.Service
	sync  func() (string, error)
	later func(time.Duration)
}

func visit(t *testing.T, s *shop) visited {
	t.Helper()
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
	t.Cleanup(func() { works.End(w) })
	s.Devices, s.ring, s.work = fake.New(), traffic.NewRing(200), w.ID
	pics, err := assets.New(t.TempDir(), st.Q, now)
	if err != nil {
		t.Fatal(err)
	}
	wal, wid := wallet.New(st, now), widgets.New(st.Q, now)
	svc := skills.New(skills.MemoryRepo(now), st.Q, runnertest.New(t), skills.Deps{Devices: s, Data: data, Widgets: wid, Wallet: wal, Assets: pics, Fetch: s.picture, Traffic: s.ring, Replay: s.replay}, now)
	wal.SetAssets(pics)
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
		s.taps, s.asked, s.pictures, s.open = nil, nil, nil, false
		out, err := svc.Call(work.With(ctx, w), skills.Caller{Kind: "owner"}, shopSlug+"#sync", nil, skills.Hooks{})
		if drawn.Flush(ctx) {
			t.Fatal("scripts were gone")
		}
		return string(out), err
	}
	return visited{wal, drawn, sync, func(d time.Duration) { at = at.Add(d) }}
}

func TestTheLoyaltyCardFillsTheWalletFromAShop(t *testing.T) {
	ctx := t.Context()
	s := &shop{
		offers: []shopOffer{
			offer("c1", "coupon", "bread", "2026-12-27"),
			offer("c2", "points", "", "2026-12-31"),
			offer("c3", "coupon", "pantry", "2026-12-30"),
			offer("c4", "coupon", "pantry", "2026-12-24"),
			offer("w1", "product", "dairy", "2026-12-27"),
			offer("w2", "product", "bread", "2026-12-27"),
			offer("w3", "product", "seasonal", "2026-12-27"),
			offer("h1", "challenge", "dairy", "2026-12-27"),
			offer("t1", "ticket", "", "2026-12-31"),
		},
		bought: []map[string]any{purchase(18), purchase(11), purchase(4)},
	}
	s.offers[0].Active, s.offers[2].Active, s.offers[3].Active = new(false), new(true), new(false)
	s.offers[1].Active, s.offers[1].Points = new(false), 300
	s.offers[4].Price, s.offers[4].OldPrice, s.offers[4].Percent = new("€1.19"), new("€1.99"), new(40)
	s.offers[5].Picture = nil
	s.offers[7].Points, s.offers[7].Progress = 50, 66
	v := visit(t, s)
	wal, drawn, sync := v.wal, v.drawn, v.sync
	offers := func() map[string]wallet.WalletItem {
		l, err := wal.List(ctx, wallet.KindOffer, "", "", 100, true)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]wallet.WalletItem{}
		for _, o := range l.Items {
			out[strings.TrimPrefix(o.Key, "offer.")] = o
		}
		return out
	}

	const ask = "Personal offers are turned off in the Greenleaf app. Turn them on in Profile, Personal offers, then press Check now."
	result := func(want string) {
		t.Helper()
		if out, err := sync(); err != nil || out != want {
			t.Fatal(out, err)
		}
	}
	hand, err := wal.Upsert(ctx, "agent:builtin", wallet.Keyed{Key: "greenleaf", Kind: wallet.KindCard, Title: "Greenleaf by hand", Number: "2900001234566", Package: new(shopApp)}, wallet.WalletActor{Kind: "agent", Name: "Agent"})
	if err != nil {
		t.Fatal(err)
	}
	result(`{"offers":9,"byType":{"coupon":3,"points":1,"product":3,"challenge":1,"ticket":1},"withoutCategory":3,"purchases":3,"ask":"` + ask + `"}`)
	if !slices.Equal(s.taps, []string{"c1", "c4"}) || !slices.Equal(s.asked, []string{"/v1/profile", "/v1/categories", "/v1/offers", "/v1/purchases?page=1", "/v1/purchases?page=2"}) {
		t.Fatalf("tapped %v, asked %v", s.taps, s.asked)
	}
	if len(s.pictures) != 10 {
		t.Fatalf("pictures %v", s.pictures)
	}
	card := func() wallet.WalletItem {
		t.Helper()
		l, err := wal.List(ctx, wallet.KindCard, "", "", 10, true)
		if err != nil || len(l.Items) != 1 {
			t.Fatalf("%+v %v", l, err)
		}
		return l.Items[0]
	}
	c := card()
	if c.ID != hand.Item.ID || c.Title != "Greenleaf" || c.By.Kind != "skill" {
		t.Fatalf("the card put in by hand did not become the skill's: %+v", c)
	}
	late, err := wal.Upsert(ctx, "agent:builtin", wallet.Keyed{Key: "again", Kind: wallet.KindCard, Title: "Again", Package: new(shopApp)}, wallet.WalletActor{Kind: "agent", Name: "Agent"})
	if err != nil || late.KeptBy != shopSlug || card().Title != "Greenleaf" {
		t.Fatalf("%+v %v", late, err)
	}
	if c.Number != "2900001234566" || c.CodeFormat != "ean13" || c.Balance != "1240" || c.BalanceValue != "€12.40" || c.Data.Tier != "Gold" || c.Data.Note != ask {
		t.Fatalf("%+v", c)
	}
	if k := c.Data.Categories; len(k) != 3 || k[0].ID != "dairy" || k[0].Image == "" || k[1].Name != "Bread and bakery" || k[1].Image != "" {
		t.Fatalf("%+v", k)
	}
	got := offers()
	for id, want := range map[string]string{"c1": "coupon bread on", "c2": "points  off", "c3": "coupon pantry on", "c4": "coupon pantry on", "w1": "product dairy ", "w2": "product bread ", "w3": "product  ", "h1": "challenge dairy ", "t1": "ticket  "} {
		if d := got[id].Data; d.Type+" "+d.Category+" "+d.State != want || (d.Image == "") != (id == "w2") {
			t.Errorf("%s: %+v", id, d)
		}
	}
	if d := got["w1"].Data; len(got) != 9 || d.Price != "€1.19" || d.OldPrice != "€1.99" || d.Discount != 40 || got["h1"].Data.Progress != 66 || got["h1"].Data.Points != 50 {
		t.Fatalf("%+v", got)
	}
	if l, err := drawn.List(ctx, shopSlug); err != nil || len(l) != 1 || l[0].Error != "" {
		t.Fatalf("%+v %v", l, err)
	}
	p, err := drawn.Page(ctx, views.TableRequest{Skill: shopSlug, View: "card", Item: "card", Search: "äppel"})
	if err != nil || p.Total != 3 || p.Row == nil || p.Row.Note != "count" || p.Rows[0][2] != "1 item" {
		t.Fatalf("%+v %v", p, err)
	}
	if p, err = drawn.Page(ctx, views.TableRequest{Skill: shopSlug, View: "card", Item: "card", Parent: "r18"}); err != nil || p.Row == nil || p.Rows[0][1] != "2 x €1.25" {
		t.Fatalf("%+v %v", p, err)
	}

	v.later(24 * time.Hour)
	s.bought = slices.Insert(s.bought, 0, purchase(19))
	s.personal = true
	s.offers = slices.Delete(s.offers, 0, 1)
	mine := offer("p1", "coupon", "dairy", "2026-12-30")
	mine.Personal, mine.Active = true, new(true)
	s.offers = append(s.offers, mine)
	result(`{"offers":9,"byType":{"points":1,"coupon":3,"product":3,"challenge":1,"ticket":1},"withoutCategory":3,"purchases":4,"ask":""}`)
	if len(s.taps) != 0 || len(s.asked) != 4 || !slices.Equal(slices.Sorted(slices.Values(s.pictures)), []string{"gone.png", "p1.png"}) {
		t.Fatal(s.taps, s.asked, s.pictures)
	}
	if got := offers(); len(got) != 9 || got["c1"].ID != "" || !got["p1"].Data.Personal || got["w1"].Data.Image == "" {
		t.Fatalf("an offer that is gone stayed: %v", got)
	}
	if c := card(); c.Data.Note != "" {
		t.Fatalf("the card still asks: %q", c.Data.Note)
	}
}

func TestABigShopStandsInTheWalletAsOneCard(t *testing.T) {
	ctx := t.Context()
	s := &shop{personal: true, page: 20}
	for i := range 13 {
		s.groups = append(s.groups, map[string]any{"id": fmt.Sprintf("g%d", i), "name": fmt.Sprintf("Category %d", i), "picture": nil})
	}
	for i := range 400 {
		o := offer(fmt.Sprintf("o%d", i), "product", fmt.Sprintf("g%d", i%13), "2026-12-27")
		o.Price, o.OldPrice, o.Percent = new("€1.19"), new("€1.99"), new(1+i%50)
		s.offers = append(s.offers, o)
	}
	for i := range 53 {
		p := purchase(1 + i%19)
		p["id"] = fmt.Sprintf("r%d", i)
		s.bought = append(s.bought, p)
	}
	v := visit(t, s)
	hand, err := v.wal.Upsert(ctx, "agent:builtin", wallet.Keyed{Key: "greenleaf", Kind: wallet.KindCard, Title: "By hand", Number: "2900001234566", Package: new(shopApp)}, wallet.WalletActor{Kind: "agent", Name: "Agent"})
	if err != nil {
		t.Fatal(err)
	}
	visits := func(want string) {
		t.Helper()
		if out, err := v.sync(); err != nil || out != want {
			t.Fatal(out, err)
		}
		l, err := v.wal.List(ctx, wallet.KindCard, "", "", 10, false)
		if err != nil || len(l.Items) != 1 || l.Items[0].ID != hand.Item.ID || l.Items[0].Title != "Greenleaf" || len(l.Items[0].Data.Categories) != 13 {
			t.Fatalf("%+v %v", l, err)
		}
	}
	page := func(q wallet.OffersQuery) wallet.WalletOffers {
		t.Helper()
		q.Limit = 12
		r, err := v.wal.Offers(ctx, hand.Item.ID, q)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	visits(`{"offers":400,"byType":{"product":400},"withoutCategory":0,"purchases":53,"ask":""}`)
	r := page(wallet.OffersQuery{})
	if len(r.Items) != 12 || r.Total != 400 || r.All != 400 || len(r.Categories) != 13 || r.Categories[0].Count != 31 || r.Categories[12].Count != 30 || r.Items[0].Discount != 50 || r.Items[0].Image == "" {
		t.Fatalf("%+v", r)
	}
	if b, _ := json.Marshal(r); len(b) > 6000 {
		t.Errorf("the first answer is %d bytes", len(b))
	}
	p, err := v.drawn.Page(ctx, views.TableRequest{Skill: shopSlug, View: "card", Item: "card", Limit: 4})
	if err != nil || p.Total != 53 || len(p.Rows) != 4 || p.Row == nil {
		t.Fatalf("%+v %v", p, err)
	}
	kept := map[string]string{}
	first, err := v.wal.List(ctx, wallet.KindOffer, hand.Item.ID, "", 200, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range first.Items {
		kept[o.Key] = o.ID
	}

	v.later(24 * time.Hour)
	for i := range 133 {
		id := fmt.Sprintf("n%d", i)
		s.offers[i].ID, s.offers[i].Title, s.offers[i].Picture = id, "New "+id, new(shopPictures+id+".png")
	}
	s.offers[399].OldPrice, s.offers[399].Percent = nil, nil
	visits(`{"offers":400,"byType":{"product":400},"withoutCategory":0,"purchases":53,"ask":""}`)
	if len(s.pictures) != 133 {
		t.Errorf("%d pictures were read again", len(s.pictures))
	}
	if r = page(wallet.OffersQuery{}); r.Total != 400 || len(r.Items) != 12 {
		t.Fatalf("%+v", r)
	}
	if r = page(wallet.OffersQuery{Q: "NEW N"}); r.Total != 133 {
		t.Fatalf("%d new ones", r.Total)
	}
	if r = page(wallet.OffersQuery{Q: "offer o399"}); r.Total != 1 || r.Items[0].OldPrice != "" || r.Items[0].Discount != 0 || kept[r.Items[0].Key] != "" && kept[r.Items[0].Key] != r.Items[0].ID {
		t.Fatalf("%+v", r.Items)
	}
}
