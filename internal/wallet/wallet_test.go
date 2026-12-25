package wallet

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/store"
)

func newSvc(t *testing.T) (*Service, *time.Time) {
	t.Helper()
	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Unix(1_800_000_000, 0)
	return New(st, func() time.Time { return now }), &now
}

var agent = WalletActor{Kind: "agent", Name: "Built-in agent"}

func TestAnEmptyWalletIsLookedAt(t *testing.T) {
	s, _ := newSvc(t)
	n := 0
	s.SetTables(func(context.Context) func(owner, key string) *WalletTable {
		n++
		return func(string, string) *WalletTable { return nil }
	})
	if _, err := s.List(t.Context(), KindCard, "", "", 10, false); err != nil || n != 1 {
		t.Fatalf("%v: a view that drew nothing at night would never be drawn again: %d", err, n)
	}
}

func TestCreateValidate(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	card, err := s.Create(ctx, WalletInput{Kind: KindCard, Title: "Greenleaf Market", Number: "2041 8812 0042", CodeFormat: "code128", Balance: "1 240", Unit: "pts", Data: WalletData{Stamps: []int{3, 10}, Fields: []WalletPair{{Label: "Tier", Value: "Gold"}}}}, agent)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		in   WalletInput
		err  error
	}{
		{"unknown kind", WalletInput{Kind: "boat", Title: "x"}, ErrInvalid},
		{"no title", WalletInput{Kind: KindOrder, Title: " "}, ErrInvalid},
		{"no exact format", WalletInput{Kind: KindCard, Title: "x", CodeFormat: "barcode", Number: "ABC"}, ErrInvalid},
		{"bad format", WalletInput{Kind: KindCard, Title: "x", CodeFormat: "teapot"}, ErrInvalid},
		{"aztec", WalletInput{Kind: KindCard, Title: "x", CodeFormat: "aztec", Number: "PASS-1"}, nil},
		{"wrong ean check digit", WalletInput{Kind: KindCard, Title: "x", CodeFormat: "ean13", Number: "4006381333932"}, ErrInvalid},
		{"letters in ean", WalletInput{Kind: KindCard, Title: "x", CodeFormat: "ean8", Number: "ABCDEFG"}, ErrInvalid},
		{"image not an asset", WalletInput{Kind: KindPromo, Title: "x", Data: WalletData{Image: "https://example.com/a.png"}}, ErrInvalid},
		{"logo not an asset", WalletInput{Kind: KindCard, Title: "x", Data: WalletData{Logo: "asset:XYZ"}}, ErrInvalid},
		{"non-ascii code128", WalletInput{Kind: KindCard, Title: "x", CodeFormat: "code128", Number: "é"}, ErrInvalid},
		{"offer without card", WalletInput{Kind: KindOffer, Title: "x"}, ErrInvalid},
		{"parent on non-offer", WalletInput{Kind: KindOrder, Title: "x", ParentID: card.ID}, ErrInvalid},
		{"offer on card", WalletInput{Kind: KindOffer, Title: "20% off bread", ParentID: card.ID}, nil},
		{"bad status", WalletInput{Kind: KindOrder, Title: "x", Status: "lost"}, ErrInvalid},
		{"huge data", WalletInput{Kind: KindReceipt, Title: "x", Data: WalletData{Note: strings.Repeat("x", 3000), Lines: manyLines()}}, ErrInvalid},
	}
	for _, c := range cases {
		if _, err := s.Create(ctx, c.in, agent); !errors.Is(err, c.err) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	got, _ := s.Get(ctx, card.ID)
	if len(got.Data.Stamps) != 2 || got.By.Name != "Built-in agent" {
		t.Fatalf("card %+v", got)
	}
	if err := s.Delete(ctx, card.ID, agent); err != nil {
		t.Fatal(err)
	}
	if l, _ := s.List(ctx, KindOffer, "", "", 0, false); len(l.Items) != 0 {
		t.Fatal("offers outlived their card")
	}
}

func manyLines() []WalletPair {
	out := make([]WalletPair, 100)
	for i := range out {
		out[i] = WalletPair{Label: strings.Repeat("l", 80), Value: strings.Repeat("v", 300)}
	}
	return out
}

func TestNeedsOrderAndTx(t *testing.T) {
	ctx := context.Background()
	s, now := newSvc(t)
	mk := func(title string, deadline int64, action string) WalletItem {
		it, err := s.Create(ctx, WalletInput{Kind: KindPass, Title: title, Deadline: deadline, Action: action}, agent)
		if err != nil {
			t.Fatal(err)
		}
		*now = now.Add(time.Second)
		return it
	}
	late := mk("Trial ends", 1_800_500_000, "Cancel trial")
	soon := mk("Parking", 1_800_000_900, "Extend")
	mk("No action", 1_800_000_100, "")
	mk("No deadline", 0, "Open")
	sum, err := s.Summary(ctx)
	if err != nil || len(sum.Needs) != 2 || sum.Needs[0].ID != soon.ID || sum.Needs[1].ID != late.ID || sum.Total != 4 {
		t.Fatalf("needs %+v %v", sum, err)
	}
	_ = s.SetStatus(ctx, soon.ID, "done")
	if s.NeedsCount(ctx) != 1 {
		t.Fatal("done item still needs action")
	}
	for i := range keepTx + 5 {
		if err := s.AddTx(ctx, late.ID, WalletTx{At: int64(1000 + i), What: "Charge", Amount: "€9.99"}); err != nil {
			t.Fatal(err)
		}
	}
	tx, _ := s.Transactions(ctx, late.ID, 200)
	if len(tx) != 200 || tx[0].At != int64(1000+keepTx+4) {
		t.Fatalf("tx %d first %d", len(tx), tx[0].At)
	}
	if err := s.AddTx(ctx, late.ID, WalletTx{What: " "}); !errors.Is(err, ErrInvalid) {
		t.Fatal("empty tx")
	}
	if err := s.RunAction(ctx, late.ID, ""); !errors.Is(err, ErrInvalid) {
		t.Fatal("action without a skill ref ran")
	}
	upd, err := s.Update(ctx, late.ID, WalletInput{Title: "Trial ends", Action: "Cancel trial", ActionRef: new("cloudnotes#cancel"), Deadline: late.Deadline}, agent)
	if err != nil || !upd.HasAction || upd.Kind != KindPass {
		t.Fatalf("update %+v %v", upd, err)
	}
	if err := s.RunAction(ctx, late.ID, ""); !errors.Is(err, ErrUnavailable) {
		t.Fatal("ran without a runner")
	}
	fr := &FakeRunner{}
	s.SetRunner(fr)
	if err := s.RunAction(ctx, late.ID, ""); err != nil || fr.Runs[0] != "cloudnotes#cancel@"+late.ID {
		t.Fatalf("runner %v %v", err, fr.Runs)
	}
}

func TestListPaging(t *testing.T) {
	ctx := context.Background()
	s, now := newSvc(t)
	for range 5 {
		_, _ = s.Create(ctx, WalletInput{Kind: KindReceipt, Title: "Receipt"}, agent)
		*now = now.Add(time.Second)
	}
	seen := map[string]bool{}
	cur := ""
	for {
		l, err := s.List(ctx, KindReceipt, "", cur, 2, false)
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range l.Items {
			if seen[it.ID] {
				t.Fatal("duplicate")
			}
			seen[it.ID] = true
		}
		if l.Next == "" {
			break
		}
		cur = l.Next
	}
	if len(seen) != 5 {
		t.Fatalf("%d", len(seen))
	}
}

func TestAPI(t *testing.T) {
	e := apitest.New(t)
	s := New(e.Store, time.Now)
	Register(e.API, s, Auth{})
	e.Start()
	e.Owner()
	c, b := e.Do(http.MethodPost, "/api/v1/wallet/items", `{"kind":"ticket","title":"Café Example","deadline":1900000000,"action":"Show booking","data":{"fields":[{"label":"Table","value":"2"}]}}`)
	if c != 200 {
		t.Fatalf("create %d %s", c, b)
	}
	var it WalletItem
	_ = json.Unmarshal([]byte(b), &it)
	if c, b := e.Do(http.MethodGet, "/api/v1/wallet", ""); c != 200 || !strings.Contains(b, it.ID) {
		t.Fatalf("summary %d", c)
	}
	if c, _ := e.Do(http.MethodGet, "/api/v1/wallet/items?kind=ticket", ""); c != 200 {
		t.Fatalf("list %d", c)
	}
	if c, _ := e.Do(http.MethodPost, "/api/v1/wallet/items/"+it.ID+"/act", ""); c != 422 {
		t.Fatalf("act without ref %d", c)
	}
	_, tok, _ := e.Auth.CreateAPIToken(context.Background(), "mcp", []string{"wallet.*"})
	e.Token = tok
	if c, _ := e.Do(http.MethodPost, "/api/v1/wallet/items/"+it.ID+"/act", ""); c != 403 {
		t.Fatalf("token ran an action %d", c)
	}
	if c, _ := e.Do(http.MethodPut, "/api/v1/wallet/items/"+it.ID+"/status", `{"status":"done"}`); c != 204 {
		t.Fatalf("status %d", c)
	}
	if c, _ := e.Do(http.MethodGet, "/api/v1/wallet/items/wal_missing", ""); c != 404 {
		t.Fatalf("missing %d", c)
	}
}

func TestAPIParallelDeletes(t *testing.T) {
	e := apitest.NewFile(t)
	s := New(e.Store, time.Now)
	Register(e.API, s, Auth{})
	e.Start()
	e.Owner()
	const n = 8
	ids := make([]string, n)
	for i := range ids {
		c, b := e.Do(http.MethodPost, "/api/v1/wallet/items", `{"kind":"ticket","title":"Ticket","data":{"fields":[{"label":"Seat","value":"1"}]}}`)
		if c != 200 {
			t.Fatalf("create %d %s", c, b)
		}
		var it WalletItem
		_ = json.Unmarshal([]byte(b), &it)
		ids[i] = it.ID
	}
	for round := range 5 {
		codes := make([]int, n)
		bodies := make([]string, n)
		var wg sync.WaitGroup
		for i, id := range ids {
			wg.Go(func() {
				req, _ := http.NewRequestWithContext(t.Context(), http.MethodDelete, e.Server.URL+"/api/v1/wallet/items/"+id, nil)
				req.Header.Set("Authorization", "Bearer "+e.Token)
				res, err := e.Server.Client().Do(req)
				if err != nil {
					bodies[i] = err.Error()
					return
				}
				b, _ := io.ReadAll(res.Body)
				_ = res.Body.Close()
				codes[i], bodies[i] = res.StatusCode, string(b)
			})
		}
		wg.Wait()
		want := 204
		if round > 0 {
			want = 404
		}
		for i := range codes {
			if codes[i] != want {
				t.Fatalf("round %d delete %d: %d %s", round, i, codes[i], bodies[i])
			}
		}
	}
}
