package wallet

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/secrets/memory"
	"github.com/popcan-app/popcan/internal/store/db"
)

func TestActionsValidated(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	cases := []struct {
		name string
		acts map[string]string
		ok   bool
	}{
		{"none", nil, true},
		{"known", map[string]string{"stop": "parkly#stop", "extend": "parkly#extend"}, true},
		{"unknown name", map[string]string{"wire": "bank#send"}, false},
		{"local name", map[string]string{LocalKeepTrial: "x#y"}, false},
		{"no fn", map[string]string{"stop": "parkly"}, false},
		{"shell", map[string]string{"stop": "parkly#stop; rm -rf /"}, false},
		{"upper slug", map[string]string{"stop": "Parkly#stop"}, false},
		{"digit fn", map[string]string{"stop": "parkly#1stop"}, false},
		{"long", map[string]string{"stop": strings.Repeat("a", 65) + "#stop"}, false},
	}
	for _, c := range cases {
		_, err := s.Create(ctx, WalletInput{Kind: KindPass, Title: "Parking", Actions: c.acts}, agent)
		if (err == nil) != c.ok {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	it, _ := s.Create(ctx, WalletInput{Kind: KindPass, Title: "Parking", Actions: map[string]string{"stop": "parkly#stop", "extend": "parkly#extend"}}, agent)
	if len(it.Actions) != 2 || it.Actions[0] != "extend" || it.ActionRefs["stop"] != "parkly#stop" {
		t.Fatalf("names unsorted or refs missing: %+v", it)
	}
}

func TestPackageAndSourceValidated(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	bad := []WalletInput{
		{Package: new("notapackage")},
		{Package: new("com.example.app; am start")},
		{Package: new(".com.example")},
		{Package: new("com..example")},
		{Package: new(strings.Repeat("a.", 120) + "b")},
		{SourceRef: new("mail:")},
		{SourceRef: new("ftp:abc")},
		{SourceRef: new("mail:abc def")},
		{SourceRef: new("mail:" + strings.Repeat("a", 151))},
		{SourceRef: new("mail:a\u202eb")},
	}
	for i, in := range bad {
		in.Kind, in.Title = KindOrder, "Parcel"
		if _, err := s.Create(ctx, in, agent); !errors.Is(err, ErrInvalid) {
			t.Errorf("%d accepted: %v", i, err)
		}
	}
	if _, err := s.Create(ctx, WalletInput{Kind: KindOrder, Title: "Parcel", Package: new("com.example.parcelo"), SourceRef: new("mail:msg_01J9.x@example.com")}, agent); err != nil {
		t.Fatal(err)
	}
}

func TestNamedActionsAndKeepTrial(t *testing.T) {
	ctx := context.Background()
	s, now := newSvc(t)
	park, _ := s.Create(ctx, WalletInput{Kind: KindPass, Title: "Parking", Deadline: 1_800_000_600, Action: "Extend", Actions: map[string]string{"stop": "parkly#stop"}}, agent)
	if err := s.RunAction(ctx, park.ID, "stop"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("ran without a runner: %v", err)
	}
	fr := &FakeRunner{}
	s.SetRunner(fr)
	if err := s.RunAction(ctx, park.ID, "stop"); err != nil || fr.Runs[0] != "parkly#stop@"+park.ID+"/stop" {
		t.Fatalf("stop %v %v", err, fr.Runs)
	}
	for _, a := range []string{"extend", "wire", LocalKeepTrial} {
		if err := s.RunAction(ctx, park.ID, a); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", a, err)
		}
	}
	if err := s.RunAction(ctx, park.ID, "stop"); !errors.Is(err, ErrBusy) {
		t.Fatalf("repeat %v", err)
	}
	*now = now.Add(actWindow)
	fr.Err = errors.New("queue full")
	if err := s.RunAction(ctx, park.ID, "stop"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("runner error %v", err)
	}
	if err := s.RunAction(ctx, "wal_missing", "stop"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	trial, _ := s.Create(ctx, WalletInput{Kind: KindSubscription, Title: "CloudNotes", Deadline: 1_800_100_000, Action: "Cancel trial", Data: WalletData{Trial: true, Price: "€4.99", Period: "month"}}, agent)
	before := s.NeedsCount(ctx)
	if err := s.RunAction(ctx, trial.ID, LocalKeepTrial); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(ctx, trial.ID)
	if !got.Data.TrialKept || got.Action != "" || s.NeedsCount(ctx) != before-1 {
		t.Fatalf("keep trial %+v", got)
	}
	if _, err := s.Create(ctx, WalletInput{Kind: KindSubscription, Title: "x", Data: WalletData{TrialKept: true}}, agent); err != nil {
		t.Fatal(err)
	}
	l, _ := s.List(ctx, KindSubscription, "", "", 0, false)
	for _, it := range l.Items {
		if it.Data.TrialKept && !it.Data.Trial {
			t.Fatal("kept a trial that is not one")
		}
	}
}

func TestSecretsAreSealedAndRevealed(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	const code = "GIFT-7731-0042-SECRET"
	if _, err := s.Create(ctx, WalletInput{Kind: KindGiftcard, Title: "Bookshop", Secret: new(code)}, agent); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("stored a secret with no store: %v", err)
	}
	mem := memory.New()
	s.SetSecrets(mem)
	for _, hostile := range []string{"a\x00b", "line\nbreak", "bidi\u202ecode", strings.Repeat("x", maxSecret+1), "\xff\xfe"} {
		if _, err := s.Create(ctx, WalletInput{Kind: KindGiftcard, Title: "Bookshop", Secret: new(hostile)}, agent); !errors.Is(err, ErrInvalid) {
			t.Errorf("hostile secret %q: %v", hostile, err)
		}
	}
	if mem.Len() != 0 {
		t.Fatal("a rejected secret was stored")
	}
	g, err := s.Create(ctx, WalletInput{Kind: KindGiftcard, Title: "Bookshop", Number: "6012 0000 1111", Secret: new(code)}, agent)
	if err != nil || !g.HasSecret {
		t.Fatalf("create %+v %v", g, err)
	}
	b, _ := json.Marshal(g)
	if strings.Contains(string(b), code) {
		t.Fatal("secret in the item")
	}
	var raw db.WalletItem
	if raw, err = s.st.Q.WalletGet(ctx, g.ID); err != nil || strings.Contains(raw.Data+raw.Number+raw.SecretID+raw.StashSlug, code) {
		t.Fatal("secret stored in the wallet row")
	}
	if v, err := s.Reveal(ctx, g.ID); err != nil || v != code {
		t.Fatalf("reveal %v", err)
	}
	upd, err := s.Update(ctx, g.ID, WalletInput{Title: "Bookshop", Secret: new("NEW-CODE")}, owner)
	if err != nil || !upd.HasSecret || mem.Len() != 1 {
		t.Fatalf("replace %v %d", err, mem.Len())
	}
	if v, _ := s.Reveal(ctx, g.ID); v != "NEW-CODE" {
		t.Fatal("not replaced")
	}
	if upd, err = s.Update(ctx, g.ID, WalletInput{Title: "Bookshop"}, owner); err != nil || !upd.HasSecret {
		t.Fatal("update without secret dropped it")
	}
	if upd, err = s.Update(ctx, g.ID, WalletInput{Title: "Bookshop", Secret: new("")}, owner); err != nil || upd.HasSecret || mem.Len() != 0 {
		t.Fatalf("clear %v %d", err, mem.Len())
	}
	if _, err := s.Reveal(ctx, g.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("revealed a cleared secret")
	}
	card, _ := s.Create(ctx, WalletInput{Kind: KindCard, Title: "Greenleaf", Secret: new("1234")}, agent)
	_, _ = s.Create(ctx, WalletInput{Kind: KindOffer, ParentID: card.ID, Title: "Coupon", Secret: new("COUPON")}, agent)
	if mem.Len() != 2 {
		t.Fatal(mem.Len())
	}
	if err := s.Delete(ctx, card.ID, owner); err != nil || mem.Len() != 0 {
		t.Fatalf("delete left %d secrets", mem.Len())
	}
}

func TestParcelBySource(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	src := "mail:msg_42"
	if _, err := s.ParcelBySource(ctx, src); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	_, _ = s.Create(ctx, WalletInput{Kind: KindReceipt, Title: "Receipt", SourceRef: &src, Data: WalletData{Tracking: "X"}}, agent)
	plain, _ := s.Create(ctx, WalletInput{Kind: KindOrder, Title: "No tracking", SourceRef: new("mail:msg_43")}, agent)
	if _, err := s.ParcelBySource(ctx, src); !errors.Is(err, ErrNotFound) {
		t.Fatal("a receipt answered as a parcel")
	}
	if _, err := s.ParcelBySource(ctx, plain.SourceRef); !errors.Is(err, ErrNotFound) {
		t.Fatal("an order with no tracking answered as a parcel")
	}
	o, _ := s.Create(ctx, WalletInput{Kind: KindOrder, Title: "Earbuds", SourceRef: &src, Deadline: 1_800_200_000, Data: WalletData{Carrier: "Parcelo", Tracking: "PX123", Steps: []string{"Ordered", "Shipped", "In locker"}, Step: 2}}, agent)
	p, err := s.ParcelBySource(ctx, src)
	if err != nil || p.ItemID != o.ID || p.Tracking != "PX123" || p.Step != 2 || p.Status != "moving" || p.Eta != 1_800_200_000 {
		t.Fatalf("parcel %+v %v", p, err)
	}
	_ = s.SetStatus(ctx, o.ID, "done")
	if p, _ = s.ParcelBySource(ctx, src); p.Status != "delivered" {
		t.Fatal(p.Status)
	}
	_ = s.SetStatus(ctx, o.ID, "expired")
	if p, _ = s.ParcelBySource(ctx, src); p.Status != "problem" {
		t.Fatal(p.Status)
	}
	for _, bad := range []string{"", "mail", "mail:", "x:1", "mail:a b", "mail:%27--"} {
		if _, err := s.ParcelBySource(ctx, bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

func TestOpenInApp(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	bare, _ := s.Create(ctx, WalletInput{Kind: KindOrder, Title: "Earbuds"}, agent)
	it, _ := s.Create(ctx, WalletInput{Kind: KindOrder, Title: "Earbuds", Profile: 10, Package: new("com.example.parcelo")}, agent)
	if _, err := s.Create(ctx, WalletInput{Kind: KindOrder, Title: "BadProfile", Profile: 1000, Package: new("com.example.parcelo")}, agent); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if err := s.Open(ctx, bare.ID); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if err := s.Open(ctx, it.ID); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	fl := &FakeLauncher{}
	s.SetLauncher(fl)
	if err := s.Open(ctx, it.ID); err != nil || fl.Opened[0] != "com.example.parcelo@10" {
		t.Fatalf("%v %v", err, fl.Opened)
	}
	fl.Err = errors.New("phone gone")
	if err := s.Open(ctx, it.ID); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
}

func TestAPIRevealNeedsRecentOwner(t *testing.T) {
	e := apitest.New(t)
	s := New(e.Store, time.Now)
	s.SetSecrets(memory.New())
	now := time.Now()
	Register(e.API, s, Auth{SignIns: e.Auth, Window: func(context.Context) time.Duration { return 10 * time.Minute }, Now: func() time.Time { return now }})
	e.Start()
	e.Owner()
	ctx := context.Background()
	gift, _ := s.Create(ctx, WalletInput{Kind: KindGiftcard, Title: "Bookshop", Secret: new("GIFT-1")}, agent)
	order, _ := s.Create(ctx, WalletInput{Kind: KindOrder, Title: "Earbuds", Secret: new("LOCKER-7")}, agent)
	if c, b := e.Do(http.MethodPost, "/api/v1/wallet/items/"+gift.ID+"/secret", ""); c != 200 || !strings.Contains(b, "GIFT-1") {
		t.Fatalf("recent reveal %d", c)
	}
	now = now.Add(time.Hour)
	if c, b := e.Do(http.MethodPost, "/api/v1/wallet/items/"+gift.ID+"/secret", ""); c != 428 || strings.Contains(b, "GIFT-1") {
		t.Fatalf("stale reveal of a gift card %d", c)
	}
	if c, b := e.Do(http.MethodPost, "/api/v1/wallet/items/"+order.ID+"/secret", ""); c != 200 || !strings.Contains(b, "LOCKER-7") {
		t.Fatalf("locker code %d", c)
	}
	if c, _ := e.Do(http.MethodPost, "/api/v1/wallet/items/"+order.ID+"/act", `{"action":"wire"}`); c != 422 {
		t.Fatalf("unknown action %d", c)
	}
	if c, _ := e.Do(http.MethodGet, "/api/v1/wallet/parcel?source=mail%3Ax", ""); c != 404 {
		t.Fatalf("parcel %d", c)
	}
	_, tok, _ := e.Auth.CreateAPIToken(ctx, "mcp", []string{"wallet.*"})
	e.Token = tok
	for _, path := range []string{"/secret", "/open", "/act"} {
		if c, b := e.Do(http.MethodPost, "/api/v1/wallet/items/"+order.ID+path, ""); c != 403 || strings.Contains(b, "LOCKER-7") {
			t.Errorf("token %s %d", path, c)
		}
	}
	if c, _ := e.Do(http.MethodPost, "/api/v1/wallet/items", `{"kind":"giftcard","title":"Agent card","secret":"FROM-AGENT","data":{}}`); c != 200 {
		t.Fatalf("token create with secret %d", c)
	}
}

func FuzzNormalize(f *testing.F) {
	f.Add("Parcel", "com.example.app", "mail:msg_1", "stop", "parkly#stop", "code", 3, 1.5)
	f.Add("\u202e", "a.b", "sms:+1", "wire", "x", "\x00", -1, -2.0)
	f.Fuzz(func(t *testing.T, title, pkg, src, name, ref, secret string, n int, amt float64) {
		in := WalletInput{
			Kind: KindOrder, Title: title, Package: &pkg, SourceRef: &src, ActionRef: &ref, Actions: map[string]string{name: ref}, Secret: &secret,
			Data: WalletData{Headline: title, ReturnDays: n, PickupDays: n, IdleDays: n, Left: amt, Of: amt / 2, Lines: []WalletPair{{Label: title, Value: title, Qty: title}}},
		}
		c, err := normalize(in)
		if err != nil {
			return
		}
		if len([]rune(c.title)) > 200 || c.data.ReturnDays < 0 || c.data.ReturnDays > 730 || c.data.Left < 0 || c.data.Left > maxAmount || (c.data.Of > 0 && c.data.Left > c.data.Of) {
			t.Fatalf("caps broken: %+v", c.data)
		}
		if c.pkg != "" && !packageRe.MatchString(c.pkg) {
			t.Fatal("bad package kept")
		}
		var acts map[string]string
		if json.Unmarshal([]byte(c.actions), &acts) != nil {
			t.Fatal("actions not JSON")
		}
	})
}

func TestFailingActions(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	park, _ := s.Create(ctx, WalletInput{Kind: KindPass, Title: "Parking", Actions: map[string]string{"stop": "parkly#stop", "extend": "parkly#extend"}}, agent)
	s.SetHealth(func(_ context.Context, refs []string) map[string]bool { return map[string]bool{"parkly#stop": true} })
	got, _ := s.Get(ctx, park.ID)
	if !slices.Equal(got.Failing, []string{"stop"}) {
		t.Fatalf("%+v", got.Failing)
	}
	list, _ := s.List(ctx, KindPass, "", "", 10, false)
	if len(list.Items) != 1 || !slices.Equal(list.Items[0].Failing, []string{"stop"}) {
		t.Fatalf("%+v", list.Items)
	}
}
