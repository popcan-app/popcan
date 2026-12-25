package signin

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/hpke"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/storetest"
	"github.com/popcan-app/popcan/internal/vault"
)

const (
	shop   = "com.example.shop"
	marked = "Marked-Passw0rd-71"
)

var shopSigner = strings.Repeat("a", 64)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time      { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) { c.mu.Lock(); c.t = c.t.Add(d); c.mu.Unlock() }

type phone struct {
	signer string
	typed  []string
	places []Place
	refuse bool

	address string
}

func (p *phone) App(context.Context, string) (string, []string, error) {
	return "Shop", []string{p.signer}, nil
}

func (p *phone) Type(_ context.Context, t Typing) (bool, error) {
	p.places, p.address = append(p.places, t.Place), t.Address
	v, err := t.Value()
	if err != nil {
		return false, err
	}
	if p.refuse {
		return false, Refuse("not in front")
	}
	p.typed = append(p.typed, v)
	return false, nil
}

type env struct {
	*Service
	st     *store.Store
	stash  *vault.Service
	inbox  *inbox.Service
	phone  *phone
	clock  *clock
	dir    string
	log    *bytes.Buffer
	audit  *[]string
	policy *agentpolicy.Policy
}

func newEnv(t *testing.T) env {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(t.Context(), storetest.In(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	c := &clock{t: time.Unix(1_800_000_000, 0)}
	var out bytes.Buffer
	log := slog.New(slog.NewTextHandler(&out, nil))
	v := vault.New(st, vault.NewKeyring(vault.KeyPath(dir)), c.now, func(k string) string { return "from the environment: " + k })
	in := inbox.New(st.Q, c.now, log)
	ph := &phone{signer: shopSigner}
	var audit []string
	pol := &agentpolicy.Policy{Working: true, SignIn: agentpolicy.SignInSaved}
	s := New(Deps{Q: st.Q, Stash: v, Inbox: in, Phone: ph, Mask: NewMask(c.now), Now: c.now, Log: log, Policy: func(context.Context) agentpolicy.Policy { return *pol }, Audit: func(_ context.Context, actor, action, target string) {
		audit = append(audit, actor+" "+action+" "+target)
	}})
	in.OnResolved(Asker, inbox.CallbackFunc(s.Resolved))
	return env{s, st, v, in, ph, c, dir, &out, &audit, pol}
}

var agentA = Caller{Key: "token:a", Label: "Claude", Reader: "mcp"}

func (e env) ask(t *testing.T, c Caller, fields ...string) Ticket {
	t.Helper()
	tk, err := e.Request(t.Context(), c, Request{App: shop, Fields: fields, Reason: "To read your orders"})
	if err != nil {
		t.Fatal(err)
	}
	return tk
}

// seal is the page's side, written against crypto/hpke.
func seal(t testing.TB, public, id, app, site string, fields []string, values map[string]string) Sealed {
	t.Helper()
	raw, err := base64.RawURLEncoding.DecodeString(public)
	if err != nil {
		t.Fatal(err)
	}
	pk, err := hpke.DHKEM(ecdh.P256()).NewPublicKey(raw)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(values)
	ct, err := hpke.Seal(pk, hpke.HKDFSHA256(), hpke.AES128GCM(), sealInfo(id, app, site, fields), b)
	if err != nil {
		t.Fatal(err)
	}
	return Sealed{Enc: base64.RawURLEncoding.EncodeToString(ct[:encLen]), Ciphertext: base64.RawURLEncoding.EncodeToString(ct[encLen:])}
}

func sealFor(t testing.TB, tk Ticket, values map[string]string) Sealed {
	return seal(t, tk.PublicKey, tk.ID, tk.App, tk.Site, tk.Asked, values)
}

var both = map[string]string{"login": "kim@example.com", "password": marked}

func TestAskAnswerFill(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	tk := e.ask(t, agentA, "login", "password")
	if tk.Status != StatusPending || tk.PublicKey == "" || tk.Reference != "" || tk.Label != "Shop" {
		t.Fatalf("ticket %+v", tk)
	}
	if again := e.ask(t, agentA, "password", "login"); again.ID != tk.ID {
		t.Fatal("the same question was asked twice")
	}
	items, _, err := e.inbox.List(ctx, inbox.FilterAll, "", 10)
	if err != nil || len(items) != 1 || items[0].SignIn != tk.ID {
		t.Fatalf("inbox %+v %v", items, err)
	}
	done, err := e.Answer(ctx, tk.ID, tk.nonce, Answer{Sealed: sealFor(t, tk, both), Save: true})
	if err != nil || done.Status != StatusAnswered || !strings.HasPrefix(done.Reference, "stash:") {
		t.Fatalf("answer %+v %v", done, err)
	}
	items, _, _ = e.inbox.List(ctx, inbox.FilterAll, "", 10)
	if items[0].Status == inbox.StatusPending {
		t.Fatal("the Inbox copy stayed open")
	}
	got, err := e.Wait(ctx, agentA, tk.ID, 0)
	if err != nil || got.Reference != done.Reference {
		t.Fatalf("wait %+v %v", got, err)
	}
	for _, f := range []string{"login", "password"} {
		if _, err := e.Fill(ctx, agentA, done.Reference, f, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	if strings.Join(e.phone.typed, " ") != "kim@example.com "+marked || e.phone.places[0].App != shop || e.phone.places[0].Signers[0] != shopSigner {
		t.Fatalf("typed %v %v", e.phone.typed, e.phone.places)
	}
	if next := e.ask(t, agentA, "login", "password"); next.Status != StatusAnswered || next.Reference != done.Reference {
		t.Fatalf("Stash was not used: %+v", next)
	}
	if again, err := e.Request(ctx, agentA, Request{App: shop, Fields: []string{"password"}, Reason: "Wrong password", Again: true}); err != nil || again.Status != StatusPending {
		t.Fatalf("again %+v %v", again, err)
	}
}

func TestFirstAnswerWins(t *testing.T) {
	e := newEnv(t)
	tk := e.ask(t, agentA, "login", "password")
	var wg sync.WaitGroup
	var mu sync.Mutex
	won := 0
	for i := range 8 {
		wg.Go(func() {
			a := Answer{Values: both, Save: true}
			if i%2 == 0 {
				a = Answer{Deny: true}
			}
			_, err := e.Answer(context.Background(), tk.ID, tk.nonce, a)
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				won++
			} else if !errors.Is(err, ErrClosed) {
				t.Errorf("loser: %v", err)
			}
		})
	}
	wg.Wait()
	if won != 1 {
		t.Fatalf("%d answers were taken", won)
	}
	if n := e.stash.Count(t.Context()); n > 1 {
		t.Fatalf("%d entries", n)
	}
}

func TestPlaintextAndForeignCiphertextAreRefused(t *testing.T) {
	e := newEnv(t)
	tk := e.ask(t, agentA, "login", "password")
	other := e.ask(t, Caller{Key: "token:b", Label: "Other", Reader: "mcp"}, "login", "password")
	plain, _ := json.Marshal(both)
	flipped := sealFor(t, tk, both)
	first := "A"
	if flipped.Ciphertext[0] == 'A' {
		first = "B"
	}
	flipped.Ciphertext = first + flipped.Ciphertext[1:]
	good := sealFor(t, tk, both)
	for name, s := range map[string]Sealed{
		"empty":             {},
		"plain json":        {Enc: good.Enc, Ciphertext: string(plain)},
		"plain in base64":   {Enc: good.Enc, Ciphertext: base64.RawURLEncoding.EncodeToString(plain)},
		"plain as key":      {Enc: marked, Ciphertext: good.Ciphertext},
		"another request":   sealFor(t, other, both),
		"another id":        seal(t, tk.PublicKey, other.ID, tk.App, tk.Site, tk.Asked, both),
		"another app":       seal(t, tk.PublicKey, tk.ID, "com.evil.app", tk.Site, tk.Asked, both),
		"a site instead":    seal(t, tk.PublicKey, tk.ID, "", "shop.example", tk.Asked, both),
		"other fields":      seal(t, tk.PublicKey, tk.ID, tk.App, tk.Site, []string{"password"}, both),
		"shifted":           seal(t, tk.PublicKey, tk.ID+tk.App, "", tk.Site, tk.Asked, both),
		"changed":           flipped,
		"a padded alphabet": {Enc: good.Enc + "=", Ciphertext: good.Ciphertext},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := e.Answer(t.Context(), tk.ID, tk.nonce, Answer{Sealed: s})
			if !errors.Is(err, ErrPlain) {
				t.Fatalf("got %v", err)
			}
			if strings.Contains(err.Error(), marked) {
				t.Fatal("the error repeats the value")
			}
		})
	}
	for name, values := range map[string]map[string]string{
		"missing": {"login": "kim"}, "extra": {"login": "kim", "password": "x", "code": "1"}, "empty": {"login": "kim", "password": ""}, "two lines": {"login": "kim", "password": "a\nb"},
		"too long": {"login": "kim", "password": strings.Repeat("x", MaxValue+1)},
	} {
		if _, err := e.Answer(t.Context(), tk.ID, tk.nonce, Answer{Sealed: sealFor(t, tk, values)}); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, nonce := range []string{"", "x", other.nonce} {
		if _, err := e.Answer(t.Context(), tk.ID, nonce, Answer{Sealed: good}); !errors.Is(err, ErrNotFound) {
			t.Errorf("nonce %q: %v", nonce, err)
		}
	}
	if _, err := e.Answer(t.Context(), tk.ID, tk.nonce, Answer{Sealed: good}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Answer(t.Context(), tk.ID, tk.nonce, Answer{Sealed: good}); !errors.Is(err, ErrClosed) {
		t.Fatalf("replayed: %v", err)
	}
	if r, _ := e.st.Q.SignInGet(t.Context(), tk.ID); len(r.SealedKey) != 0 || r.Nonce != "" {
		t.Fatal("the request's key outlived it")
	}
}

func TestExpiry(t *testing.T) {
	e := newEnv(t)
	live := e.ask(t, agentA, "password")
	un := agentA
	un.Key, un.Unattended = "token:cron", true
	late := e.ask(t, un, "password")
	var closed []string
	e.OnClosed(func(_ context.Context, tk Ticket) { closed = append(closed, tk.ID+" "+tk.Status) })
	e.clock.add(LiveTTL)
	if _, err := e.Answer(t.Context(), live.ID, live.nonce, Answer{Values: map[string]string{"password": "late"}, Save: true}); !errors.Is(err, ErrClosed) {
		t.Fatalf("answered after its time: %v", err)
	}
	if tk, _ := e.Get(t.Context(), late.ID); tk.Status != StatusPending {
		t.Fatalf("unattended request %s", tk.Status)
	}
	e.clock.add(UnattendedTTL)
	e.Sweep(t.Context())
	if len(closed) != 2 || closed[1] != late.ID+" expired" {
		t.Fatalf("closed %v", closed)
	}
	if e.stash.Count(t.Context()) != 0 {
		t.Fatal("something was saved")
	}
}

func TestOnlyTheCallerUsesItsReference(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	tk := e.ask(t, agentA, "login", "password")
	b := Caller{Key: "token:b", Reader: "mcp"}
	if _, err := e.Own(ctx, b, tk.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another caller sees it: %v", err)
	}
	done, err := e.Answer(ctx, tk.ID, tk.nonce, Answer{Values: both, Save: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		caller     Caller
		ref, field string
	}{{b, done.Reference, "password"}, {agentA, "stash:other", "password"}, {agentA, done.Reference, "code"}, {agentA, done.Reference, "Pin"}, {agentA, "code:" + tk.ID, "password"}, {agentA, "", "password"}} {
		if _, err := e.Fill(ctx, c.caller, c.ref, c.field, nil, nil); !errors.Is(err, ErrReference) {
			t.Errorf("%+v: %v", c, err)
		}
	}
	e.clock.add(GrantTTL + time.Second)
	if _, err := e.Fill(ctx, agentA, done.Reference, "password", nil, nil); !errors.Is(err, ErrReference) {
		t.Fatalf("a day later: %v", err)
	}
	if len(e.phone.typed) != 0 {
		t.Fatalf("typed %v", e.phone.typed)
	}
}

func TestCodeIsUsedOnceAndNeverStored(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	tk := e.ask(t, agentA, "code")
	done, err := e.Answer(ctx, tk.ID, tk.nonce, Answer{Sealed: sealFor(t, tk, map[string]string{"code": " 739154 "})})
	if err != nil || done.Reference != "code:"+tk.ID {
		t.Fatalf("%+v %v", done, err)
	}
	e.phone.refuse = true
	if _, err := e.Fill(ctx, agentA, done.Reference, "code", nil, nil); !errors.Is(err, ErrRefused) {
		t.Fatal(err)
	}
	e.phone.refuse = false
	if _, err := e.Fill(ctx, agentA, done.Reference, "code", nil, nil); err != nil || e.phone.typed[0] != "739154" {
		t.Fatalf("%v %v", e.phone.typed, err)
	}
	if _, err := e.Fill(ctx, agentA, done.Reference, "code", nil, nil); !errors.Is(err, ErrUsed) {
		t.Fatalf("used twice: %v", err)
	}
	if e.stash.Count(ctx) != 0 {
		t.Fatal("a code went into Stash")
	}
	if where := e.leaks(t, "739154"); where != "" {
		t.Fatalf("the code is in %s", where)
	}
	old := e.ask(t, agentA, "code")
	if old, err = e.Answer(ctx, old.ID, old.nonce, Answer{Values: map[string]string{"code": "111222"}, Save: true}); err != nil {
		t.Fatal(err)
	}
	e.clock.add(CodeTTL)
	if _, err := e.Fill(ctx, agentA, old.Reference, "code", nil, nil); !errors.Is(err, ErrUsed) {
		t.Fatalf("an old code: %v", err)
	}
}

func (e env) leaks(t *testing.T, secret string) string {
	t.Helper()
	found := ""
	_ = filepath.WalkDir(e.dir, func(p string, d fs.DirEntry, _ error) error {
		if d.IsDir() {
			return nil
		}
		if b, err := os.ReadFile(p); err == nil && bytes.Contains(b, []byte(secret)) {
			found = filepath.Base(p)
		}
		return nil
	})
	if strings.Contains(e.log.String(), secret) {
		found = "the log"
	}
	if strings.Contains(strings.Join(*e.audit, "\n"), secret) {
		found = "the audit"
	}
	return found
}

func TestNothingPlainOnDisk(t *testing.T) {
	e := newEnv(t)
	tk := e.ask(t, agentA, "login", "password", "Member number")
	if _, err := e.Answer(t.Context(), tk.ID, tk.nonce, Answer{Sealed: sealFor(t, tk, map[string]string{"login": "kim", "password": marked, "Member number": "MARKED-55512"}), Save: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Fill(t.Context(), agentA, "stash:shop", "Member number", nil, nil); err != nil || e.phone.typed[0] != "MARKED-55512" {
		t.Fatalf("%v %v", e.phone.typed, err)
	}
	for _, s := range []string{marked, "MARKED-55512"} {
		if where := e.leaks(t, s); where != "" {
			t.Errorf("%s is in %s", s, where)
		}
	}
	if got := *e.audit; len(got) != 1 || got[0] != "token:a signin-fill "+shop {
		t.Fatalf("audit %v", got)
	}
}

func TestCodesThatArrivedAndAuthenticators(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	c := agentA
	c.Code = func(_ context.Context, app, _ string) string { return map[string]string{shop: "482913"}[app] }
	tk := e.ask(t, c, "code")
	if tk.Status != StatusAnswered || tk.PublicKey == "" && len(tk.Asked) != 0 {
		t.Fatalf("%+v", tk)
	}
	if _, err := e.Fill(ctx, c, tk.Reference, "code", nil, nil); err != nil || e.phone.typed[0] != "482913" {
		t.Fatalf("%v %v", e.phone.typed, err)
	}
	if _, err := e.stash.Create(ctx, vault.StashInput{Kind: vault.KindLogin, Name: "Shop 2FA", Seed: new("JBSWY3DPEHPK3PXP"), Apps: []string{shop}, Access: vault.AccessAll}, vault.StashActor{Kind: "you"}); err != nil {
		t.Fatal(err)
	}
	a := Caller{Key: "agent:builtin", Reader: "agents"}
	tk = e.ask(t, a, "code")
	if tk.Status != StatusAnswered {
		t.Fatalf("an authenticator in Stash did not answer: %+v", tk)
	}
	if _, err := e.Fill(ctx, a, tk.Reference, "code", nil, nil); err != nil || len(e.phone.typed[1]) != 6 {
		t.Fatalf("%v %v", e.phone.typed, err)
	}
}

func TestStashIsUsedOnlyWhenItIsCertain(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	add := func(name, user string, apps, sites []string, a vault.Access) string {
		x, err := e.stash.Create(ctx, vault.StashInput{Kind: vault.KindLogin, Name: name, Username: user, Value: new(marked), Apps: apps, Sites: sites, Access: a}, vault.StashActor{Kind: "you"})
		if err != nil {
			t.Fatal(err)
		}
		return x.ID
	}
	a := Caller{Key: "agent:builtin", Reader: "agents"}
	never := add("Shop", "kim", []string{shop}, nil, vault.AccessAsk)
	mcp := e.ask(t, agentA, "login", "password")
	if mcp.Status != StatusPending {
		t.Fatal("an entry that asks every time was used without asking")
	}
	if _, saved := e.Private(ctx, mcp); len(saved) != 1 || saved[0].ID != never {
		t.Fatalf("the panel does not offer it: %+v", saved)
	}
	if done, err := e.Answer(ctx, mcp.ID, mcp.nonce, Answer{Saved: never}); err != nil || done.Reference != "stash:shop" {
		t.Fatalf("%+v %v", done, err)
	}
	if tk := e.ask(t, a, "login", "password"); tk.Status != StatusPending {
		t.Fatalf("the owner's yes to one caller counted for another: %+v", tk)
	}
	e.clock.add(LiveTTL)
	e.Sweep(ctx)
	if _, err := e.stash.Update(ctx, never, vault.StashInput{Name: "Shop", Username: "kim", Apps: []string{shop}, Access: vault.AccessAll}, vault.StashActor{Kind: "you"}); err != nil {
		t.Fatal(err)
	}
	if tk := e.ask(t, a, "login", "password"); tk.Status != StatusAnswered {
		t.Fatalf("one clear match: %+v", tk)
	}
	e.phone.signer = strings.Repeat("b", 64)
	if tk := e.ask(t, a, "login", "password"); tk.Status != StatusPending || !tk.Changed {
		t.Fatalf("another signer got the password: %+v", tk)
	}
	e.phone.signer = shopSigner
	add("Shop work", "kim@work", []string{shop}, nil, vault.AccessAll)
	if tk := e.ask(t, a, "login", "password"); tk.Status != StatusPending {
		t.Fatal("picked one of two")
	}
	if _, err := e.Request(ctx, a, Request{App: shop + "@10", Fields: []string{"password"}, Reason: "r"}); err != nil {
		t.Fatal(err)
	}
	site := add("Site", "kim", nil, []string{"shop.example"}, vault.AccessAll)
	for host, want := range map[string]string{
		"shop.example": StatusAnswered, "https://SHOP.example./login?x=1": StatusAnswered, "www.shop.example": StatusPending, "shop.example.evil.com": StatusPending, "shop.example:8443": StatusPending, "http://shop.example": StatusPending,
	} {
		tk, err := e.Request(ctx, a, Request{Site: host, Fields: []string{"login", "password"}, Reason: "r"})
		if errors.Is(err, ErrFull) {
			e.clock.add(LiveTTL)
			e.Sweep(ctx)
			tk, err = e.Request(ctx, a, Request{Site: host, Fields: []string{"login", "password"}, Reason: "r"})
		}
		if err != nil || tk.Status != want {
			t.Errorf("%s: %+v %v", host, tk, err)
		}
	}
	_ = site
}

func TestAnswersThroughAClientNeverReplaceWhatIsSaved(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	old, err := e.stash.Create(ctx, vault.StashInput{Kind: vault.KindLogin, Name: "Shop", Username: "kim@example.com", Value: new("the real one"), Apps: []string{shop}}, vault.StashActor{Kind: "you"})
	if err != nil {
		t.Fatal(err)
	}
	tk := e.ask(t, agentA, "login", "password")
	if _, err := e.Answer(ctx, tk.ID, tk.nonce, Answer{Sealed: sealFor(t, tk, both), Save: true}); err != nil {
		t.Fatal(err)
	}
	if v, _ := e.stash.Part(ctx, old.ID, vault.PartPassword); v != "the real one" {
		t.Fatalf("a client replaced a saved password with %q", v)
	}
	tk, err = e.Request(ctx, agentA, Request{App: shop, Fields: []string{"login", "password"}, Reason: "Wrong", Again: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Answer(ctx, tk.ID, tk.nonce, Answer{Values: both, Save: true}); err != nil {
		t.Fatal(err)
	}
	if n := e.stash.Count(ctx); n != 2 {
		t.Fatalf("%d entries", n)
	}
}

func TestValuesAreNeverReferences(t *testing.T) {
	e := newEnv(t)
	for _, v := range []string{"env:HOME", "file:/etc/passwd"} {
		tk, err := e.Request(t.Context(), agentA, Request{App: shop, Fields: []string{"password"}, Reason: "r", Again: true})
		if err != nil {
			t.Fatal(err)
		}
		done, err := e.Answer(t.Context(), tk.ID, tk.nonce, Answer{Sealed: sealFor(t, tk, map[string]string{"password": v}), Save: true})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.Fill(t.Context(), agentA, done.Reference, "password", nil, nil); err != nil || e.phone.typed[len(e.phone.typed)-1] != v {
			t.Fatalf("%s was read as a reference: %v %v", v, e.phone.typed, err)
		}
	}
}

func TestContinuedRunTakesTheAnswerOver(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	first := Caller{Key: "skill:shop", Reader: "skills", Run: "run_1", Unattended: true}
	tk := e.ask(t, first, "code")
	if _, err := e.Answer(ctx, tk.ID, tk.nonce, Answer{Values: map[string]string{"code": "482913"}, Save: true}); err != nil {
		t.Fatal(err)
	}
	next := Caller{Key: "skill:shop", Reader: "skills", Run: "run_2", After: "run_1", Adopt: "run_2", Unattended: true}
	if got := e.ask(t, next, "code"); got.ID != tk.ID || got.Status != StatusAnswered {
		t.Fatalf("asked again: %+v", got)
	}
	other := next
	other.Key = "skill:other"
	if got := e.ask(t, other, "code"); got.ID == tk.ID {
		t.Fatal("another skill took the answer")
	}
	if got := e.ask(t, next, "code"); got.ID == tk.ID {
		t.Fatal("the answer was taken over twice")
	}
	if of := e.OfRun(ctx, "run_2"); len(of) != 3 {
		t.Fatalf("%d requests of the run", len(of))
	}
}

func TestRequestValidation(t *testing.T) {
	e := newEnv(t)
	for name, r := range map[string]Request{
		"no place": {Fields: []string{"password"}, Reason: "r"}, "two places": {App: shop, Site: "shop.example", Fields: []string{"password"}, Reason: "r"},
		"no fields": {App: shop, Reason: "r"}, "twice": {App: shop, Fields: []string{"login", "username"}, Reason: "r"}, "no reason": {App: shop, Fields: []string{"password"}, Reason: " \n"},
		"many": {App: shop, Fields: strings.Split("a b c d e f g h i", " "), Reason: "r"}, "bad site": {Site: "ftp://x", Fields: []string{"password"}, Reason: "r"}, "user in site": {Site: "https://shop.example@evil.com", Fields: []string{"password"}, Reason: "r"},
	} {
		if _, err := e.Request(t.Context(), agentA, r); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for i := range maxOpen + 1 {
		_, err := e.Request(t.Context(), agentA, Request{App: shop, Fields: []string{string(rune('a' + i))}, Reason: "r"})
		if (i == maxOpen) != errors.Is(err, ErrFull) {
			t.Fatalf("request %d: %v", i, err)
		}
	}
}

func TestMaskSurvivesARestart(t *testing.T) {
	e := newEnv(t)
	tk := e.ask(t, agentA, "login", "password")
	if _, err := e.Answer(t.Context(), tk.ID, tk.nonce, Answer{Values: both, Save: true}); err != nil {
		t.Fatal(err)
	}
	fresh := New(Deps{Q: e.st.Q, Stash: e.stash, Inbox: e.inbox, Mask: NewMask(e.clock.now), Now: e.clock.now, Log: slog.Default()})
	if fresh.Mask().Active() {
		t.Fatal("already knows")
	}
	fresh.Start(t.Context())
	if got := fresh.Mask().Text("typed " + marked); got != "typed "+Hidden {
		t.Fatal(got)
	}
}

func TestWaitWakesAtTheAnswer(t *testing.T) {
	e := newEnv(t)
	tk := e.ask(t, agentA, "login", "password")
	got := make(chan Ticket, 1)
	go func() {
		r, _ := e.Wait(context.Background(), agentA, tk.ID, time.Minute)
		got <- r
	}()
	time.Sleep(30 * time.Millisecond)
	if _, err := e.Answer(t.Context(), tk.ID, tk.nonce, Answer{Deny: true}); err != nil {
		t.Fatal(err)
	}
	select {
	case r := <-got:
		if r.Status != StatusDenied {
			t.Fatalf("%+v", r)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("still waiting")
	}
}

func FuzzOpenSealed(f *testing.F) {
	private, public, err := newKey()
	if err != nil {
		f.Fatal(err)
	}
	info := sealInfo("signin_1", shop, "", []string{"password"})
	good := seal(f, base64.RawURLEncoding.EncodeToString(public), "signin_1", shop, "", []string{"password"}, map[string]string{"password": marked})
	f.Add(good.Enc, good.Ciphertext)
	f.Add("", "")
	f.Add(good.Enc, `{"password":"x"}`)
	f.Fuzz(func(t *testing.T, enc, ct string) {
		got, err := openSealed(private, info, Sealed{Enc: enc, Ciphertext: ct})
		if err == nil && (enc != good.Enc || ct != good.Ciphertext || got["password"] != marked) {
			t.Fatalf("opened what was never sealed: %q", got)
		}
	})
}

func FuzzCleanSite(f *testing.F) {
	for _, s := range []string{"shop.example", "https://shop.example:443/x", "http://[::1]:8080", "bücher.example", "a@b", "//x", "shop.example\n.evil"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		got, err := CleanSite(raw)
		if err != nil {
			return
		}
		if strings.ContainsAny(got, "@ \n\t?#\\") || strings.Contains(strings.TrimPrefix(got, "http://"), "/") {
			t.Fatalf("%q became %q", raw, got)
		}
		if again, err := CleanSite(got); err != nil || again != got {
			t.Fatalf("%q is not stable: %q %v", got, again, err)
		}
	})
}

// The message was sealed by the card's own code; web/src/cards/sign-in.test.tsx makes it again from the same keys.
func TestWhatThePageSealsOpens(t *testing.T) {
	b, err := os.ReadFile("testdata/page-sealed.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		PrivateKey, Enc, Ciphertext, ID, Package, Site string
		Fields                                         []string
		Values                                         map[string]string
	}
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	key, err := base64.RawURLEncoding.DecodeString(f.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	s := Sealed{Enc: f.Enc, Ciphertext: f.Ciphertext}
	got, err := openSealed(key, sealInfo(f.ID, f.Package, f.Site, f.Fields), s)
	if err != nil || !maps.Equal(got, f.Values) {
		t.Fatalf("%v %v", got, err)
	}
	for _, info := range [][]byte{
		sealInfo("signin_other", f.Package, f.Site, f.Fields), sealInfo(f.ID, "com.example.evil", f.Site, f.Fields),
		sealInfo(f.ID, f.Package, "shop.example", f.Fields), sealInfo(f.ID, f.Package, f.Site, f.Fields[:2]),
	} {
		if _, err := openSealed(key, info, s); !errors.Is(err, ErrPlain) {
			t.Fatal("opened for something else than was asked")
		}
	}
}

func TestAClientCannotVouchForAnotherSigner(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	tk := e.ask(t, agentA, "login", "password")
	if _, err := e.Answer(ctx, tk.ID, tk.nonce, Answer{Values: both, Save: true}); err != nil {
		t.Fatal(err)
	}
	e.phone.signer = strings.Repeat("b", 64)
	tk, err := e.Request(ctx, agentA, Request{App: shop, Fields: []string{"login"}, Reason: "r"})
	if err != nil || tk.Status != StatusPending || !tk.Changed {
		t.Fatalf("%+v %v", tk, err)
	}
	if _, err := e.Answer(ctx, tk.ID, tk.nonce, Answer{Sealed: sealFor(t, tk, map[string]string{"login": both["login"]}), Save: true}); err != nil {
		t.Fatal(err)
	}
	if tk := e.ask(t, agentA, "password"); tk.Status != StatusPending || !tk.Changed {
		t.Fatalf("an answer through a client made the new signer trusted: %+v", tk)
	}
}

func TestAnUnattendedCallerGivesACodeTimeToArrive(t *testing.T) {
	e := newEnv(t)
	n := 0
	c := Caller{Key: "skill:shop", Reader: "skills", Run: "run_1", Unattended: true, Code: func(context.Context, string, string) string {
		if n++; n < 3 {
			return ""
		}
		return "482913"
	}}
	e.codeTries, e.codePause = 5, time.Millisecond
	if tk := e.ask(t, c, "code"); tk.Status != StatusAnswered {
		t.Fatalf("the owner was asked for a code that was on its way: %+v", tk)
	}
	n = -100
	if tk := e.ask(t, c, "code"); tk.Status != StatusPending || n != -95 {
		t.Fatalf("%+v after %d", tk, n)
	}
}
