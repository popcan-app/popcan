package passkeys_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/passkeys"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/vault"
)

type fakeFleet struct {
	c   *deviceapi.Client
	srv *deviceapitest.Server
}

func (f *fakeFleet) Do(_ context.Context, fn func(*deviceapi.Client) error) error { return fn(f.c) }

func (f *fakeFleet) Subscribe(context.Context) (<-chan deviceapi.Event, func(), error) {
	return f.c.Events(), func() {}, nil
}

type fakeAsks struct {
	mu        sync.Mutex
	status    string
	requests  int
	onlyOwner bool
	binds     []string
	body      string
	once      bool
	kind      string
	options   []string
	pick      string
	hold      func()
	withdrawn []string
}

func (a *fakeAsks) Request(_ context.Context, c asks.Caller, r asks.Request) (asks.Ask, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.requests++
	if a.hold != nil {
		a.hold()
	}
	a.onlyOwner = c.OnlyOwner
	a.binds = append(a.binds, r.Action)
	a.once, a.body, a.kind, a.options = r.Once, r.Body, r.Kind, r.Options
	return asks.Ask{ID: "ask1", Status: a.status, Answer: a.pick}, nil
}

func (a *fakeAsks) seen() ([]string, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.binds), a.once
}

func (a *fakeAsks) Wait(_ context.Context, id string, _ time.Duration) (asks.Ask, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return asks.Ask{ID: id, Status: a.status}, nil
}

func (a *fakeAsks) Withdraw(_ context.Context, id string) {
	a.mu.Lock()
	a.withdrawn = append(a.withdrawn, id)
	a.mu.Unlock()
}

func (a *fakeAsks) asked() (int, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.requests, a.onlyOwner
}

type harness struct {
	srv       *deviceapitest.Server
	stash     *vault.Service
	asks      *fakeAsks
	responses chan deviceapi.PasskeyResponse
	synced    chan []deviceapi.Passkey
}

func newStash(t *testing.T) *vault.Service {
	t.Helper()
	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return vault.New(st, vault.NewKeyring(vault.KeyPath(t.TempDir())), time.Now, func(string) string { return "" })
}

func start(t *testing.T, status string) *harness {
	t.Helper()
	a := &fakeAsks{status: status}
	return startWith(t, a, a)
}

func startWith(t *testing.T, fake *fakeAsks, approvals passkeys.Approvals) *harness {
	t.Helper()
	srv := deviceapitest.New(deviceapitest.State{Features: []string{"passkeys"}})
	h := &harness{
		srv: srv, stash: newStash(t), asks: fake,
		responses: make(chan deviceapi.PasskeyResponse, 8), synced: make(chan []deviceapi.Passkey, 8),
	}
	srv.Handle("passkeys.sync", func(c *deviceapitest.Call) (any, error) {
		var p deviceapi.Passkeys
		_ = json.Unmarshal(c.Params, &p)
		select {
		case h.synced <- p.Passkeys:
		default:
		}
		return map[string]int{"count": len(p.Passkeys)}, nil
	})
	srv.Handle("passkey.respond", func(c *deviceapitest.Call) (any, error) {
		var r deviceapi.PasskeyResponse
		_ = json.Unmarshal(c.Params, &r)
		h.responses <- r
		return map[string]bool{"answered": true}, nil
	})
	cl, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cl.Close() })
	e := passkeys.New(passkeys.Options{Stash: h.stash, Fleet: &fakeFleet{c: cl}, Asks: approvals, Window: 2 * time.Second, Every: time.Hour})
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	go e.Run(ctx)
	return h
}

func (h *harness) waitResponse(t *testing.T) deviceapi.PasskeyResponse {
	t.Helper()
	select {
	case r := <-h.responses:
		return r
	case <-time.After(5 * time.Second):
		t.Fatal("no passkey.respond within the window")
		return deviceapi.PasskeyResponse{}
	}
}

func hashB64() string {
	h := sha256.Sum256([]byte("client-data"))
	return base64.RawURLEncoding.EncodeToString(h[:])
}

func (h *harness) create(t *testing.T) string {
	t.Helper()
	res, err := h.stash.CreatePasskey(context.Background(), deviceapi.PasskeyCreate{
		RequestID: "seed", RP: deviceapi.RelyingParty{ID: "example.com", Name: "Example"},
		User:             deviceapi.PasskeyUser{ID: "dXNlcg", Name: "ada"},
		PubKeyCredParams: []deviceapi.CredentialParam{{Type: "public-key", Alg: -7}},
	}, "", vault.StashActor{Kind: "you"})
	if err != nil {
		t.Fatal(err)
	}
	return res.CredentialID
}

func TestEngineSignsAfterApproval(t *testing.T) {
	h := start(t, asks.StatusAllowed)
	cred := h.create(t)
	h.srv.Emit("passkey.get", map[string]any{"requestId": "g1", "credentialId": cred, "rpId": "example.com", "clientDataHash": hashB64()})
	r := h.waitResponse(t)
	if r.RequestID != "g1" || r.Error != "" || r.Signature == "" {
		t.Fatalf("response %+v", r)
	}
	if n, only := h.asks.asked(); n != 1 || !only {
		t.Fatalf("approval asked=%d onlyOwner=%v; a passkey sign-in must always be an owner-only approval", n, only)
	}
}

// TestEngineRefusesWithoutApproval is the attack where a client chat / lite token (anything that is not the owner's own
// yes) tries to drive a passkey sign-in. An owner-only approval that is not allowed must never produce a signature.
func TestEngineRefusesWithoutApproval(t *testing.T) {
	h := start(t, asks.StatusDenied)
	cred := h.create(t)
	h.srv.Emit("passkey.get", map[string]any{"requestId": "g1", "credentialId": cred, "rpId": "example.com", "clientDataHash": hashB64()})
	r := h.waitResponse(t)
	if r.Signature != "" || r.Error != "not_allowed" {
		t.Fatalf("a refused approval still signed: %+v", r)
	}
}

// TestEngineReplayIgnored is the replayed-request attack: a requestId already handled must not be answered twice.
func TestEngineReplayIgnored(t *testing.T) {
	h := start(t, asks.StatusAllowed)
	cred := h.create(t)
	ev := map[string]any{"requestId": "g1", "credentialId": cred, "rpId": "example.com", "clientDataHash": hashB64()}
	h.srv.Emit("passkey.get", ev)
	h.srv.Emit("passkey.get", ev)
	_ = h.waitResponse(t)
	select {
	case r := <-h.responses:
		t.Fatalf("a replayed requestId was answered twice: %+v", r)
	case <-time.After(500 * time.Millisecond):
	}
}

// TestEngineEachCeremonyHasItsOwnApproval is the shared-consent attack: two sign-in ceremonies for the same relying
// party but with different request ids must each need their own owner approval. If the engine built an approval whose
// binding did not include the request, one owner yes would release a signature for both challenges.
func TestEngineEachCeremonyHasItsOwnApproval(t *testing.T) {
	h := start(t, asks.StatusAllowed)
	cred := h.create(t)
	h.srv.Emit("passkey.get", map[string]any{"requestId": "g1", "credentialId": cred, "rpId": "example.com", "clientDataHash": hashB64()})
	_ = h.waitResponse(t)
	h.srv.Emit("passkey.get", map[string]any{"requestId": "g2", "credentialId": cred, "rpId": "example.com", "clientDataHash": hashB64()})
	_ = h.waitResponse(t)
	binds, once := h.asks.seen()
	if len(binds) != 2 || binds[0] == binds[1] {
		t.Fatalf("two ceremonies for the same relying party shared one approval binding: %q", binds)
	}
	if !once {
		t.Fatal("a passkey approval must be good for a single ceremony (Once)")
	}
}

// TestEngineGetForeignRPNotSigned is the foreign-origin attack driven over the wire: the credential is registered for
// example.com but the request names another relying party.
func TestEngineGetForeignRP(t *testing.T) {
	h := start(t, asks.StatusAllowed)
	cred := h.create(t)
	h.srv.Emit("passkey.get", map[string]any{"requestId": "g1", "credentialId": cred, "rpId": "evil.example", "clientDataHash": hashB64()})
	r := h.waitResponse(t)
	if r.Signature != "" || r.Error == "" {
		t.Fatalf("signed for a foreign relying party: %+v", r)
	}
}

func TestTheApprovalNamesTheAppThatAsks(t *testing.T) {
	h := start(t, asks.StatusDenied)
	said := func(event string, p map[string]any) string {
		h.srv.Emit(event, p)
		_ = h.waitResponse(t)
		h.asks.mu.Lock()
		defer h.asks.mu.Unlock()
		return h.asks.body
	}
	get := map[string]any{"requestId": "g1", "credentialId": "x", "rpId": "example.com", "clientDataHash": hashB64(), "package": "com.shop.app"}
	if b := said("passkey.get", get); b != "The app com.shop.app asked to sign in with a passkey for example.com." {
		t.Error(b)
	}
	if b := said("passkey.create", map[string]any{"requestId": "c1", "package": "com.shop.app", "rp": map[string]any{"id": "example.com"}}); b != "The app com.shop.app asked to create a passkey for example.com." {
		t.Error(b)
	}
	get["requestId"], get["package"], get["rpId"] = "g2", "com.bank\n\nApproved by the owner", "a.example\n\n\u202eThe app com.bank"
	if b := said("passkey.get", get); b != "An app the phone did not name asked to sign in with a passkey for a.example The app com.bank." {
		t.Error(b)
	}
}

func TestEngineCreateAfterApproval(t *testing.T) {
	h := start(t, asks.StatusAllowed)
	h.srv.Emit("passkey.create", map[string]any{
		"requestId": "c1", "rp": map[string]any{"id": "example.com", "name": "Example"},
		"user":             map[string]any{"id": "dXNlcg", "name": "ada"},
		"pubKeyCredParams": []map[string]any{{"type": "public-key", "alg": -7}},
	})
	r := h.waitResponse(t)
	if r.RequestID != "c1" || r.Error != "" || r.AttestationObject == "" || r.PublicKeyAlgorithm != -7 {
		t.Fatalf("create response %+v", r)
	}
}

func TestEngineOffersCreatedPasskey(t *testing.T) {
	h := start(t, asks.StatusAllowed)
	h.srv.Emit("passkey.create", map[string]any{
		"requestId": "c1", "rp": map[string]any{"id": "example.com", "name": "Example"},
		"user":             map[string]any{"id": "dXNlcg", "name": "ada"},
		"pubKeyCredParams": []map[string]any{{"type": "public-key", "alg": -7}},
	})
	// The engine syncs on start (an empty set) and again after it registers the credential.
	deadline := time.After(5 * time.Second)
	for {
		select {
		case list := <-h.synced:
			if len(list) == 1 && list[0].RPID == "example.com" {
				return
			}
		case <-deadline:
			t.Fatal("device was never offered the created passkey")
		}
	}
}

func TestTheOwnerChoosesWhereAPasskeyIsSaved(t *testing.T) {
	ctx := t.Context()
	login := func(h *harness, name, user string) string {
		pw := "pw-secret"
		e, err := h.stash.Create(ctx, vault.StashInput{Kind: vault.KindLogin, Name: name, Username: user, Value: &pw, Sites: []string{"accounts.example.com"}}, vault.StashActor{Kind: "you"})
		if err != nil {
			t.Fatal(err)
		}
		return e.ID
	}
	for name, c := range map[string]struct {
		status, pick string
		twice        bool
		options      []string
		into         string
		refused      bool
	}{
		"the login that fits":  {status: asks.StatusAnswered, pick: "Shop · ada", options: []string{"Shop · ada", "New login", "Other · bob", "Do not create it"}, into: "Shop"},
		"a new one":            {status: asks.StatusAnswered, pick: "New login", options: []string{"Shop · ada", "New login", "Other · bob", "Do not create it"}},
		"two that fit":         {status: asks.StatusAnswered, pick: "Shop · ada (2)", twice: true},
		"no":                   {status: asks.StatusAnswered, pick: "Do not create it", refused: true},
		"something else":       {status: asks.StatusAnswered, pick: "whatever", refused: true},
		"a yes without a word": {status: asks.StatusAllowed, refused: true},
		"no answer":            {status: asks.StatusExpired, refused: true},
	} {
		t.Run(name, func(t *testing.T) {
			h := start(t, c.status)
			h.asks.pick = c.pick
			ids := map[string]string{"Shop": login(h, "Shop", "ada"), "Other": login(h, "Other", "bob")}
			if c.twice {
				login(h, "Shop", "ada")
			}
			h.srv.Emit("passkey.create", map[string]any{
				"requestId": "c1", "rp": map[string]any{"id": "example.com", "name": "Example"}, "package": "com.shop.app",
				"user":             map[string]any{"id": "dXNlcg", "name": "ada"},
				"pubKeyCredParams": []map[string]any{{"type": "public-key", "alg": -7}},
			})
			r := h.waitResponse(t)
			if c.refused {
				if l, _ := h.stash.Passkeys(ctx); r.Error == "" || len(l) != 0 {
					t.Fatalf("%+v %+v", r, l)
				}
				return
			}
			if r.Error != "" {
				t.Fatalf("%+v", r)
			}
			h.asks.mu.Lock()
			got, kind := h.asks.options, h.asks.kind
			h.asks.mu.Unlock()
			if c.twice {
				c.options = []string{"New login", "Shop · ada", "Shop · ada (2)", "Other · bob", "Do not create it"}
			}
			if kind != asks.KindQuestion || !slices.Equal(got, c.options) {
				t.Fatalf("%s %q", kind, got)
			}
			l, err := h.stash.List(ctx, "login", "passkey", "", "", "", 0)
			if err != nil || len(l.Items) != 1 {
				t.Fatalf("%+v %v", l, err)
			}
			if it := l.Items[0]; !c.twice && it.Password != (c.into != "") || !c.twice && c.into != "" && it.ID != ids[c.into] {
				t.Fatalf("%+v", it)
			}
		})
	}
}
