package wallet

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/secrets/memory"
	"github.com/popcan-app/popcan/internal/secrets/stash"
	"github.com/popcan-app/popcan/internal/vault"
)

var owner = WalletActor{Kind: "you"}

func TestRepeatedActionIsDropped(t *testing.T) {
	ctx := context.Background()
	s, now := newSvc(t)
	fr := &FakeRunner{}
	s.SetRunner(fr)
	park, _ := s.Create(ctx, WalletInput{Kind: KindPass, Title: "Parking", Actions: map[string]string{"topUp": "parkly#topUp", "stop": "parkly#stop"}}, agent)
	if err := s.RunAction(ctx, park.ID, "topUp"); err != nil {
		t.Fatal(err)
	}
	if err := s.RunAction(ctx, park.ID, "topUp"); !errors.Is(err, ErrBusy) {
		t.Fatalf("double click ran twice: %v", err)
	}
	if err := s.RunAction(ctx, park.ID, "stop"); err != nil {
		t.Fatalf("another action blocked: %v", err)
	}
	*now = now.Add(actWindow + time.Second)
	if err := s.RunAction(ctx, park.ID, "topUp"); err != nil {
		t.Fatalf("after the window: %v", err)
	}
	if len(fr.Runs) != 3 {
		t.Fatalf("runs %v", fr.Runs)
	}
	*now = now.Add(actWindow + time.Second)
	fr.Err = errors.New("queue full")
	if err := s.RunAction(ctx, park.ID, "topUp"); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	fr.Err = nil
	if err := s.RunAction(ctx, park.ID, "topUp"); err != nil {
		t.Fatalf("a failed submit kept the lock: %v", err)
	}
}

func TestConcurrentActionsRunOnce(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	fr := &FakeRunner{}
	s.SetRunner(fr)
	park, _ := s.Create(ctx, WalletInput{Kind: KindPass, Title: "Parking", Actions: map[string]string{"topUp": "parkly#topUp"}}, agent)
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() { _ = s.RunAction(ctx, park.ID, "topUp") })
	}
	wg.Wait()
	if len(fr.Runs) != 1 {
		t.Fatalf("runs %d", len(fr.Runs))
	}
}

func TestStartedActionsAreCapped(t *testing.T) {
	ctx := context.Background()
	s, now := newSvc(t)
	s.SetRunner(&FakeRunner{})
	ids := make([]string, 0, maxStarted+1)
	for range maxStarted + 1 {
		it, err := s.Create(ctx, WalletInput{Kind: KindPass, Title: "P", Actions: map[string]string{"stop": "parkly#stop"}}, agent)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, it.ID)
	}
	for _, id := range ids[:maxStarted] {
		if err := s.RunAction(ctx, id, "stop"); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.RunAction(ctx, ids[maxStarted], "stop"); !errors.Is(err, ErrBusy) {
		t.Fatalf("over the cap: %v", err)
	}
	if len(s.started) > maxStarted {
		t.Fatalf("map grew to %d", len(s.started))
	}
	*now = now.Add(actWindow + time.Second)
	if err := s.RunAction(ctx, ids[maxStarted], "stop"); err != nil || len(s.started) != 1 {
		t.Fatalf("expired entries kept: %v %d", err, len(s.started))
	}
}

func TestActionRefsAreShown(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	it, _ := s.Create(ctx, WalletInput{Kind: KindPass, Title: "Parking", ActionRef: new("parkly#open"), Actions: map[string]string{"stop": "parkly#stop"}}, agent)
	if it.ActionRefs["stop"] != "parkly#stop" || it.ActionRef != "parkly#open" || len(it.ActionRefs) != 1 {
		t.Fatalf("refs %+v %q", it.ActionRefs, it.ActionRef)
	}
	bare, _ := s.Create(ctx, WalletInput{Kind: KindPass, Title: "Parking"}, agent)
	if bare.ActionRefs == nil {
		t.Fatal("refs must be an empty object")
	}
}

func TestUpdateKeepsOmittedFields(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	it, _ := s.Create(ctx, WalletInput{
		Kind: KindOrder, Title: "Earbuds", Device: "dev_1", Package: new("com.example.parcelo"), SourceRef: new("mail:msg_1"),
		ActionRef: new("parcelo#open"), Actions: map[string]string{"track": "parcelo#track"},
	}, agent)
	var round WalletInput
	b, _ := json.Marshal(it)
	_ = json.Unmarshal(b, &round)
	round.Balance = "2 left"
	got, err := s.Update(ctx, it.ID, round, agent)
	if err != nil {
		t.Fatal(err)
	}
	if got.Package != "com.example.parcelo" || got.SourceRef != "mail:msg_1" || got.ActionRefs["track"] != "parcelo#track" || got.ActionRef != "parcelo#open" || got.Balance != "2 left" {
		t.Fatalf("read-modify-write lost fields: %+v", got)
	}
	got, err = s.Update(ctx, it.ID, WalletInput{Title: "Earbuds", Package: new(""), SourceRef: new(""), ActionRef: new(""), Actions: map[string]string{}}, agent)
	if err != nil || got.Package != "" || got.SourceRef != "" || len(got.ActionRefs) != 0 || got.HasAction {
		t.Fatalf("explicit clear ignored: %+v %v", got, err)
	}
	sub, _ := s.Create(ctx, WalletInput{Kind: KindSubscription, Title: "CloudNotes", Deadline: 1_800_100_000, Action: "Cancel trial", Data: WalletData{Trial: true}}, agent)
	if err := s.RunAction(ctx, sub.ID, LocalKeepTrial); err != nil {
		t.Fatal(err)
	}
	kept, _ := s.Get(ctx, sub.ID)
	kept.Data.Usage = "2 notes"
	if _, err := s.Update(ctx, sub.ID, WalletInput{Title: kept.Title, Deadline: kept.Deadline, Data: WalletData{Trial: true, Usage: "2 notes"}}, agent); err != nil {
		t.Fatal(err)
	}
	if again, _ := s.Get(ctx, sub.ID); !again.Data.TrialKept {
		t.Fatal("an agent update brought a kept trial back")
	}
}

func TestAgentCannotTouchSealedCode(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	mem := memory.New()
	s.SetSecrets(mem)
	g, _ := s.Create(ctx, WalletInput{Kind: KindGiftcard, Title: "Bookshop", Secret: new("PIN-1")}, agent)
	for _, v := range []string{"", "PIN-EVIL"} {
		if _, err := s.Update(ctx, g.ID, WalletInput{Title: "Bookshop", Secret: new(v)}, agent); !errors.Is(err, ErrOwnerOnly) {
			t.Fatalf("agent wrote secret %q: %v", v, err)
		}
	}
	if v, _ := s.Reveal(ctx, g.ID); v != "PIN-1" {
		t.Fatal("the code changed")
	}
	if got, _ := s.Get(ctx, g.ID); got.Title != "Bookshop" {
		t.Fatal(got.Title)
	}
	if err := s.Delete(ctx, g.ID, agent); !errors.Is(err, ErrOwnerOnly) {
		t.Fatalf("agent deleted a sealed code: %v", err)
	}
	card, _ := s.Create(ctx, WalletInput{Kind: KindCard, Title: "Greenleaf"}, agent)
	_, _ = s.Create(ctx, WalletInput{Kind: KindOffer, ParentID: card.ID, Title: "Coupon", Secret: new("COUPON")}, agent)
	if err := s.Delete(ctx, card.ID, agent); !errors.Is(err, ErrOwnerOnly) {
		t.Fatalf("agent deleted an offer's sealed code with its card: %v", err)
	}
	plain, _ := s.Create(ctx, WalletInput{Kind: KindOrder, Title: "Earbuds"}, agent)
	if err := s.Delete(ctx, plain.ID, agent); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update(ctx, g.ID, WalletInput{Title: "Bookshop", Secret: new("PIN-2")}, owner); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, g.ID, owner); err != nil || mem.Len() != 1 {
		t.Fatalf("owner delete %v %d", err, mem.Len())
	}
}

type flakySecrets struct {
	*memory.Store
	putErr bool
}

func (f *flakySecrets) Put(ctx context.Context, id string, sec secrets.Secret) (string, error) {
	if f.putErr {
		return "", secrets.ErrUnavailable
	}
	return f.Store.Put(ctx, id, sec)
}

func TestSecretWriteIsOneCommit(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	fl := &flakySecrets{Store: memory.New()}
	s.SetSecrets(fl)
	g, _ := s.Create(ctx, WalletInput{Kind: KindGiftcard, Title: "Bookshop", Balance: "€10", Secret: new("PIN-1")}, agent)
	fl.putErr = true
	if _, err := s.Update(ctx, g.ID, WalletInput{Title: "Renamed", Balance: "€0", Secret: new("PIN-2")}, owner); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	if got, _ := s.Get(ctx, g.ID); got.Title != "Bookshop" || got.Balance != "€10" || !got.HasSecret {
		t.Fatalf("item changed by a failed update: %+v", got)
	}
	if _, err := s.Create(ctx, WalletInput{Kind: KindGiftcard, Title: "Other", Secret: new("PIN-3")}, agent); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	if l, _ := s.List(ctx, KindGiftcard, "", "", 0, false); len(l.Items) != 1 {
		t.Fatalf("a failed create left %d items", len(l.Items))
	}
	fl.putErr = false
	if _, err := s.Update(ctx, g.ID, WalletInput{Title: "Bookshop", Secret: new("PIN-2")}, owner); err != nil || fl.Len() != 1 {
		t.Fatalf("replace left %d entries: %v", fl.Len(), err)
	}
	if _, err := s.Create(ctx, WalletInput{Kind: KindOffer, ParentID: "wal_missing", Title: "x", Secret: new("PIN-4")}, agent); !errors.Is(err, ErrInvalid) || fl.Len() != 1 {
		t.Fatalf("a rejected create sealed a code: %v %d", err, fl.Len())
	}
}

func newStash(t *testing.T, s *Service) *vault.Service {
	t.Helper()
	v := vault.New(s.st, vault.NewKeyring(filepath.Join(t.TempDir(), "stash.key")), time.Now, func(string) string { return "" })
	s.SetSecrets(stash.New(v))
	return v
}

func TestSealedCodesInRealStash(t *testing.T) {
	ctx := context.Background()
	s, _ := newSvc(t)
	v := newStash(t, s)
	g, err := s.Create(ctx, WalletInput{Kind: KindGiftcard, Title: "Bookshop", Secret: new("PIN-1")}, WalletActor{Kind: "mcp", Name: "tok_1"})
	if err != nil {
		t.Fatal(err)
	}
	row, _ := s.st.Q.WalletGet(ctx, g.ID)
	e, err := v.Get(ctx, row.SecretID)
	if err != nil {
		t.Fatal(err)
	}
	r := e.Meta.Readers
	if r.Skills != "never" || r.Agents != "never" || r.MCP != "never" {
		t.Fatalf("readers %+v", r)
	}
	if e.By.Kind != "mcp" || e.By.Name != "tok_1" {
		t.Fatalf("stash recorded %+v", e.By)
	}
	if got, err := s.Reveal(ctx, g.ID); err != nil || got != "PIN-1" {
		t.Fatalf("reveal %v", err)
	}
	if _, err := s.Update(ctx, g.ID, WalletInput{Title: "Bookshop", Secret: new("PIN-2")}, owner); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Reveal(ctx, g.ID); got != "PIN-2" {
		t.Fatal("not replaced")
	}
	if _, err := v.Get(ctx, row.SecretID); !errors.Is(err, vault.ErrNotFound) {
		t.Fatalf("old entry kept: %v", err)
	}
	row, _ = s.st.Q.WalletGet(ctx, g.ID)
	e, _ = v.Get(ctx, row.SecretID)
	if e.By.Kind != "you" || e.Meta.Readers.Skills != "never" {
		t.Fatalf("replacement %+v %+v", e.By, e.Meta.Readers)
	}
	if err := s.Delete(ctx, g.ID, owner); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Get(ctx, row.SecretID); !errors.Is(err, vault.ErrNotFound) {
		t.Fatal("entry outlived its item")
	}
}

func apiWithRunner(t *testing.T, now *time.Time) (*apitest.Env, *Service, *FakeRunner) {
	t.Helper()
	e := apitest.New(t)
	s := New(e.Store, func() time.Time { return *now })
	s.SetSecrets(memory.New())
	fr := &FakeRunner{}
	s.SetRunner(fr)
	Register(e.API, s, Auth{SignIns: e.Auth, Window: func(context.Context) time.Duration { return 10 * time.Minute }, Now: func() time.Time { return *now }})
	e.Start()
	e.Owner()
	return e, s, fr
}

func TestAPIMoneyActionsNeedRecentSignIn(t *testing.T) {
	now := time.Now()
	e, s, fr := apiWithRunner(t, &now)
	ctx := context.Background()
	park, _ := s.Create(ctx, WalletInput{Kind: KindPass, Title: "Parking", Actions: map[string]string{"topUp": "parkly#topUp", "stop": "parkly#stop"}}, agent)
	path := "/api/v1/wallet/items/" + park.ID + "/act"
	if c, _ := e.Do(http.MethodPost, path, `{"action":"topUp"}`); c != 204 {
		t.Fatalf("recent top up %d", c)
	}
	if c, _ := e.Do(http.MethodPost, path, `{"action":"topUp"}`); c != 409 {
		t.Fatalf("double top up %d", c)
	}
	now = now.Add(time.Hour)
	for _, a := range MoneyActions {
		if c, _ := e.Do(http.MethodPost, path, `{"action":"`+a+`"}`); c != 428 {
			t.Errorf("stale %s %d", a, c)
		}
	}
	if c, _ := e.Do(http.MethodPost, path, `{"action":"stop"}`); c != 204 {
		t.Fatalf("stale stop %d", c)
	}
	if len(fr.Runs) != 2 {
		t.Fatalf("runs %v", fr.Runs)
	}
}

func TestAPITokenCannotTouchSealedCode(t *testing.T) {
	now := time.Now()
	e, s, _ := apiWithRunner(t, &now)
	ctx := context.Background()
	g, _ := s.Create(ctx, WalletInput{Kind: KindGiftcard, Title: "Bookshop", Secret: new("PIN-1")}, agent)
	_, tok, _ := e.Auth.CreateAPIToken(ctx, "mcp", []string{"wallet.*"})
	e.Token = tok
	for _, body := range []string{`{"kind":"giftcard","title":"Bookshop","secret":"","data":{}}`, `{"kind":"giftcard","title":"Bookshop","secret":"X","data":{}}`} {
		if c, _ := e.Do(http.MethodPut, "/api/v1/wallet/items/"+g.ID, body); c != 403 {
			t.Errorf("token secret write %d", c)
		}
	}
	if c, _ := e.Do(http.MethodDelete, "/api/v1/wallet/items/"+g.ID, ""); c != 403 {
		t.Errorf("token delete %d", c)
	}
	if c, _ := e.Do(http.MethodPut, "/api/v1/wallet/items/"+g.ID, `{"kind":"giftcard","title":"Bookshop 2","data":{}}`); c != 200 {
		t.Errorf("token plain update %d", c)
	}
	if v, _ := s.Reveal(ctx, g.ID); v != "PIN-1" {
		t.Fatal("code changed")
	}
}

func TestAPIRevealIsNotCached(t *testing.T) {
	now := time.Now()
	e, s, _ := apiWithRunner(t, &now)
	g, _ := s.Create(context.Background(), WalletInput{Kind: KindOrder, Title: "Locker", Secret: new("LOCK-1")}, agent)
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, e.Server.URL+"/api/v1/wallet/items/"+g.ID+"/secret", strings.NewReader(""))
	req.Header.Set("Authorization", "Bearer "+e.Token)
	res, err := e.Server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK || res.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("%d %q", res.StatusCode, res.Header.Get("Cache-Control"))
	}
}
