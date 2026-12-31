package autofill_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/autofill"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/vault"
)

type fakeFleet struct{ c *deviceapi.Client }

func (f *fakeFleet) Do(_ context.Context, fn func(*deviceapi.Client) error) error { return fn(f.c) }
func (f *fakeFleet) Subscribe(context.Context) (<-chan deviceapi.Event, func(), error) {
	return f.c.Events(), func() {}, nil
}

type bindCall struct{ entryID, target, cert string }

type fakeStash struct {
	mu        sync.Mutex
	recs      []vault.AutofillRecord
	secrets   map[string]vault.AutofillSecret
	bound     []bindCall
	revealErr error
	want      vault.AutofillWant
	by        []vault.StashActor
	ended     chan bool
	saved     []vault.AutofillTyped
}

func (s *fakeStash) AutofillRecords(context.Context) ([]vault.AutofillRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.recs, nil
}

func (s *fakeStash) AutofillReveal(_ context.Context, id string, want vault.AutofillWant, _ vault.Place, by []vault.StashActor) (vault.AutofillSecret, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.revealErr != nil {
		return vault.AutofillSecret{}, s.revealErr
	}
	s.by, s.want = by, want
	return s.secrets[id], nil
}

func (s *fakeStash) AutofillBindCert(_ context.Context, id, target, cert string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.bound = append(s.bound, bindCall{id, target, cert})
	return nil
}

func (s *fakeStash) AutofillDone(_ context.Context, notes []int64, filled bool) error {
	if s.ended != nil && len(notes) == 1 && notes[0] == 7 {
		s.ended <- filled
	}
	return nil
}

func (s *fakeStash) AutofillHolds(_ context.Context, ids []string, password string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range ids {
		if s.secrets[id].Password == password {
			return id
		}
	}
	return ""
}

func (s *fakeStash) AutofillSave(_ context.Context, in vault.AutofillTyped, by vault.StashActor) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saved = append(s.saved, in)
	s.by = []vault.StashActor{by}
	return "new", nil
}

func (s *fakeStash) kept() []vault.AutofillTyped {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]vault.AutofillTyped(nil), s.saved...)
}

func (s *fakeStash) binds() []bindCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]bindCall(nil), s.bound...)
}

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

type harness struct {
	srv    *deviceapitest.Server
	stash  *fakeStash
	clk    *clock
	logs   *bytes.Buffer
	offers chan deviceapi.AutofillOffer
	resp   chan deviceapi.AutofillResponse
}

func start(t *testing.T, stash *fakeStash) *harness {
	t.Helper()
	return startWith(t, stash, autofill.Options{})
}

func startWith(t *testing.T, stash *fakeStash, o autofill.Options) *harness {
	t.Helper()
	return startOn(t, stash, o, []string{"autofill"})
}

func startOn(t *testing.T, stash *fakeStash, o autofill.Options, features []string) *harness {
	t.Helper()
	srv := deviceapitest.New(deviceapitest.State{Features: features})
	h := &harness{
		srv: srv, stash: stash, clk: &clock{t: time.Unix(1700000000, 0)}, logs: &bytes.Buffer{},
		offers: make(chan deviceapi.AutofillOffer, 8), resp: make(chan deviceapi.AutofillResponse, 8),
	}
	srv.Handle("autofill.offer", func(c *deviceapitest.Call) (any, error) {
		var o deviceapi.AutofillOffer
		_ = json.Unmarshal(c.Params, &o)
		h.offers <- o
		return map[string]any{}, nil
	})
	srv.Handle("autofill.respond", func(c *deviceapitest.Call) (any, error) {
		var r deviceapi.AutofillResponse
		_ = json.Unmarshal(c.Params, &r)
		h.resp <- r
		return map[string]bool{"answered": true}, nil
	})
	cl, err := deviceapi.New(t.Context(), srv.Pipe(), deviceapi.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cl.Close() })
	log := slog.New(slog.NewTextHandler(h.logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	o.Stash, o.Fleet, o.Log, o.Now, o.Resub = stash, &fakeFleet{c: cl}, log, h.clk.now, time.Hour
	e := autofill.New(o)
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	go e.Run(ctx)
	return h
}

func (h *harness) query(req, pkg string, signers []string, webDomain string) {
	m := map[string]any{"requestId": req, "package": pkg, "signers": signers, "fields": []map[string]any{{"hint": "username"}, {"hint": "password"}}}
	if webDomain != "" {
		m["webDomain"] = webDomain
	}
	h.srv.Emit("autofill.query", m)
}

func (h *harness) waitOffer(t *testing.T) deviceapi.AutofillOffer {
	t.Helper()
	select {
	case o := <-h.offers:
		return o
	case <-time.After(5 * time.Second):
		t.Fatal("no autofill.offer within the window")
		return deviceapi.AutofillOffer{}
	}
}

func (h *harness) waitResp(t *testing.T) deviceapi.AutofillResponse {
	t.Helper()
	select {
	case r := <-h.resp:
		return r
	case <-time.After(5 * time.Second):
		t.Fatal("no autofill.respond within the window")
		return deviceapi.AutofillResponse{}
	}
}

func (h *harness) noResp(t *testing.T) {
	t.Helper()
	select {
	case r := <-h.resp:
		t.Fatalf("unexpected autofill.respond: %+v", r)
	case <-time.After(400 * time.Millisecond):
	}
}

func appRec(id, pkg, cert, pw, user string) vault.AutofillRecord {
	return vault.AutofillRecord{
		ID: id, Label: id, Username: user,
		Apps: []vault.AutofillAppBinding{{Target: pkg, Package: pkg, Cert: cert}},
	}
}

func TestEngineAppMatchOffersAndFills(t *testing.T) {
	st := &fakeStash{
		recs:    []vault.AutofillRecord{appRec("e1", "com.example", "C1", "pw", "ada")},
		secrets: map[string]vault.AutofillSecret{"e1": {Username: "ada", Password: "s3cret"}},
	}
	h := start(t, st)
	h.query("r1", "com.example", []string{"C1"}, "")
	o := h.waitOffer(t)
	if len(o.Entries) != 1 || o.Entries[0].ID != "e1" || o.Entries[0].Username != "ada" {
		t.Fatalf("offer %+v", o)
	}
	h.srv.Emit("autofill.get", map[string]any{"requestId": "r1", "entryId": "e1"})
	r := h.waitResp(t)
	if r.Password != "s3cret" || r.Username != "ada" || r.Error != "" {
		t.Fatalf("respond %+v", r)
	}
}

func TestEngineSiteMatchTrustedChromium(t *testing.T) {
	st := &fakeStash{
		recs:    []vault.AutofillRecord{{ID: "e1", Label: "Example", Username: "ada", Sites: []string{"example.com"}}},
		secrets: map[string]vault.AutofillSecret{"e1": {Username: "ada", Password: "pw"}},
	}
	h := start(t, st)
	h.query("r1", "com.chromium", nil, "https://login.example.com")
	o := h.waitOffer(t)
	if len(o.Entries) != 1 || o.Entries[0].ID != "e1" {
		t.Fatalf("a same-registrable-domain site must be offered: %+v", o)
	}
}

func TestEngineTOFUBindsCertOnFirstFill(t *testing.T) {
	st := &fakeStash{
		recs:    []vault.AutofillRecord{{ID: "e1", Label: "Example", Apps: []vault.AutofillAppBinding{{Target: "com.example", Package: "com.example"}}}},
		secrets: map[string]vault.AutofillSecret{"e1": {Password: "pw", Notes: []int64{1}}},
	}
	h := start(t, st)
	h.query("r1", "com.example", []string{"C9", "C1"}, "")
	if o := h.waitOffer(t); len(o.Entries) != 1 {
		t.Fatalf("a binding with no cert yet must be offered on first use: %+v", o)
	}
	h.srv.Emit("autofill.get", map[string]any{"requestId": "r1", "entryId": "e1"})
	_ = h.waitResp(t)
	binds := st.binds()
	if len(binds) != 1 || binds[0].entryID != "e1" || binds[0].target != "com.example" || binds[0].cert != "C1" {
		t.Fatalf("first fill must bind the smallest signer: %+v", binds)
	}
}

// TestEngineForgedPackage: the record is bound to com.good; a caller the device reports as com.evil is offered nothing,
// even when it presents the right signer. Identity comes only from the device event.
func TestEngineForgedPackage(t *testing.T) {
	st := &fakeStash{recs: []vault.AutofillRecord{appRec("e1", "com.good", "C1", "pw", "ada")}}
	h := start(t, st)
	h.query("r1", "com.evil", []string{"C1"}, "")
	if o := h.waitOffer(t); len(o.Entries) != 0 {
		t.Fatalf("a different package was offered another app's entry: %+v", o)
	}
}

// TestEngineRepackagedApp: same package, wrong signing cert. A repackaged app with a different certificate gets nothing.
func TestEngineRepackagedApp(t *testing.T) {
	st := &fakeStash{recs: []vault.AutofillRecord{appRec("e1", "com.example", "C1", "pw", "ada")}}
	h := start(t, st)
	h.query("r1", "com.example", []string{"C2"}, "")
	if o := h.waitOffer(t); len(o.Entries) != 0 {
		t.Fatalf("a repackaged app (cert not in signers) was offered the entry: %+v", o)
	}
}

func TestEngineForeignAndHTTPWebDomain(t *testing.T) {
	st := &fakeStash{recs: []vault.AutofillRecord{{ID: "e1", Sites: []string{"example.com"}}}}
	h := start(t, st)
	h.query("r1", "com.chromium", nil, "https://evil.example")
	if o := h.waitOffer(t); len(o.Entries) != 0 {
		t.Fatalf("a foreign site was offered: %+v", o)
	}
	h.query("r2", "com.chromium", nil, "http://example.com")
	if o := h.waitOffer(t); len(o.Entries) != 0 {
		t.Fatalf("an http webDomain produced a site match: %+v", o)
	}
}

// TestEngineWebDomainAbsentNoSiteEntry: a record with only a web binding is unbound for an app-only caller.
func TestEngineWebDomainAbsentNoSiteEntry(t *testing.T) {
	st := &fakeStash{recs: []vault.AutofillRecord{{ID: "e1", Sites: []string{"example.com"}}}}
	h := start(t, st)
	h.query("r1", "com.example", []string{"C1"}, "")
	if o := h.waitOffer(t); len(o.Entries) != 0 {
		t.Fatalf("a web-only record was offered to an app-only caller: %+v", o)
	}
}

// TestEngineGetUnofferedEntry: a get naming an entry that was never offered yields a refusal, never a secret.
func TestEngineGetUnofferedEntry(t *testing.T) {
	st := &fakeStash{
		recs:    []vault.AutofillRecord{appRec("e1", "com.example", "C1", "pw", "ada")},
		secrets: map[string]vault.AutofillSecret{"e1": {Password: "pw"}, "secret": {Password: "leak"}},
	}
	h := start(t, st)
	h.query("r1", "com.example", []string{"C1"}, "")
	_ = h.waitOffer(t)
	h.srv.Emit("autofill.get", map[string]any{"requestId": "r1", "entryId": "secret"})
	r := h.waitResp(t)
	if r.Password != "" || r.Error == "" {
		t.Fatalf("an unoffered entry was filled: %+v", r)
	}
}

// TestEngineRequestIDReuse: a requestId already answered is dead; replaying the query or the get does nothing.
func TestEngineRequestIDReuse(t *testing.T) {
	st := &fakeStash{
		recs:    []vault.AutofillRecord{appRec("e1", "com.example", "C1", "pw", "ada")},
		secrets: map[string]vault.AutofillSecret{"e1": {Password: "pw"}},
	}
	h := start(t, st)
	h.query("r1", "com.example", []string{"C1"}, "")
	_ = h.waitOffer(t)
	h.srv.Emit("autofill.get", map[string]any{"requestId": "r1", "entryId": "e1"})
	_ = h.waitResp(t)
	h.srv.Emit("autofill.get", map[string]any{"requestId": "r1", "entryId": "e1"})
	h.noResp(t)
	// A replayed query reuses the dead requestId and must not be served again.
	h.query("r1", "com.example", []string{"C1"}, "")
	select {
	case o := <-h.offers:
		t.Fatalf("a replayed requestId was offered again: %+v", o)
	case <-time.After(400 * time.Millisecond):
	}
}

// TestEngineExpiry: a get after the request's TTL fills nothing.
func TestEngineExpiry(t *testing.T) {
	st := &fakeStash{
		recs:    []vault.AutofillRecord{appRec("e1", "com.example", "C1", "pw", "ada")},
		secrets: map[string]vault.AutofillSecret{"e1": {Password: "pw"}},
	}
	h := start(t, st)
	h.query("r1", "com.example", []string{"C1"}, "")
	_ = h.waitOffer(t)
	h.clk.advance(2 * time.Minute)
	h.srv.Emit("autofill.get", map[string]any{"requestId": "r1", "entryId": "e1"})
	h.noResp(t)
}

func TestEngineMalformedQueryIgnored(t *testing.T) {
	st := &fakeStash{recs: []vault.AutofillRecord{appRec("e1", "com.example", "C1", "pw", "ada")}}
	h := start(t, st)
	h.srv.Emit("autofill.query", map[string]any{"package": "com.example"}) // no requestId
	select {
	case o := <-h.offers:
		t.Fatalf("a malformed query was answered: %+v", o)
	case <-time.After(400 * time.Millisecond):
	}
}

// TestEngineSecretNeverLogged is the SEC-3 canary: across a full fill the secret leaves only in the single respond call;
// it never appears in the offer and never in the engine's logs.
func TestEngineSecretNeverLogged(t *testing.T) {
	const secret = "TOPSECRETvalue123"
	st := &fakeStash{
		recs:    []vault.AutofillRecord{appRec("e1", "com.example", "C1", "pw", "ada")},
		secrets: map[string]vault.AutofillSecret{"e1": {Username: "ada", Password: secret}},
	}
	h := start(t, st)
	h.query("r1", "com.example", []string{"C1"}, "")
	o := h.waitOffer(t)
	ob, _ := json.Marshal(o)
	if strings.Contains(string(ob), secret) {
		t.Fatalf("the secret leaked into the offer: %s", ob)
	}
	h.srv.Emit("autofill.get", map[string]any{"requestId": "r1", "entryId": "e1"})
	r := h.waitResp(t)
	if r.Password != secret {
		t.Fatalf("the respond did not carry the secret: %+v", r)
	}
	if strings.Contains(h.logs.String(), secret) {
		t.Fatalf("the secret leaked into the logs: %s", h.logs.String())
	}
}

type farAway struct {
	mu          sync.Mutex
	closed      bool
	yes         bool
	asked, sent []string
	filled      []string
}

func (f *farAway) Open(context.Context) (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return "Attic", !f.closed
}

func (f *farAway) May(_ context.Context, entry, target string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, entry+" "+target)
	return f.yes
}

func (f *farAway) Sent(_ context.Context, entry, target string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, entry+" "+target)
}

func (f *farAway) Filled(_ context.Context, entry, target string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.filled = append(f.filled, entry+" "+target)
}

func (f *farAway) set(closed, yes bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed, f.yes = closed, yes
}

func TestAPhoneOnAnotherMachineGetsALoginOnlyByItsRule(t *testing.T) {
	st := &fakeStash{
		recs: []vault.AutofillRecord{
			appRec("e1", "com.example", "C1", "pw", "ada"), {ID: "e2", Label: "Site", Sites: []string{"example.com"}},
		},
		secrets: map[string]vault.AutofillSecret{"e1": {Password: "pw"}, "e2": {Password: "pw"}},
	}
	at := &farAway{}
	h := startWith(t, st, autofill.Options{Machine: at})
	pick := func(req, entry string) deviceapi.AutofillResponse {
		h.srv.Emit("autofill.get", map[string]any{"requestId": req, "entryId": entry})
		return h.waitResp(t)
	}
	h.query("r1", "com.example", []string{"C1"}, "")
	h.waitOffer(t)
	if r := pick("r1", "e1"); r.Error != "not_allowed" || r.Password != "" || len(at.filled) != 0 {
		t.Fatalf("without a yes: %+v", r)
	}
	at.set(false, true)
	// The profile and the names under one site are the device's word alone, and make no new question.
	h.srv.Emit("autofill.query", map[string]any{"requestId": "r2", "package": "com.example", "user": 77, "signers": []string{"C1"}, "webDomain": "https://x9.example.com"})
	h.waitOffer(t)
	if r := pick("r2", "e1"); r.Password != "pw" {
		t.Fatalf("%+v", r)
	}
	h.query("r3", "com.chromium", nil, "https://x9.example.com")
	h.waitOffer(t)
	if r := pick("r3", "e2"); r.Password != "pw" {
		t.Fatalf("%+v", r)
	}
	if got := strings.Join(at.asked, ","); got != "e1 com.example,e1 com.example,e2 example.com" {
		t.Error(got)
	}
	if got := strings.Join(at.sent, ","); got != "e1 com.example,e2 example.com" || len(at.filled) != 0 {
		t.Error(got, at.filled)
	}
	if st.by[0] != (vault.StashActor{Kind: "you", Name: "Attic"}) {
		t.Errorf("%+v", st.by)
	}
	h.query("r4", "com.example", []string{"C1"}, "")
	h.waitOffer(t)
	at.set(true, true)
	if r := pick("r4", "e1"); r.Error != "not_allowed" {
		t.Errorf("after the stop: %+v", r)
	}
	h.query("r5", "com.example", []string{"C1"}, "")
	if o := h.waitOffer(t); len(o.Entries) != 0 {
		t.Errorf("offered after the stop: %+v", o)
	}
}

func TestAFormGetsWhatItAsksFor(t *testing.T) {
	st := &fakeStash{
		recs:    []vault.AutofillRecord{appRec("e1", "com.example", "C1", "pw", "ada")},
		secrets: map[string]vault.AutofillSecret{"e1": {Username: "ada", Notes: []int64{7}}},
	}
	at := &farAway{yes: true}
	h := startWith(t, st, autofill.Options{Machine: at})
	for i, c := range []struct {
		fields string
		want   vault.AutofillWant
	}{
		{`[]`, vault.AutofillWant{}},
		{`[{"hint":"username"}]`, vault.AutofillWant{Login: true}},
		{`[{"hint":"emailAddress"},{"type":"129"}]`, vault.AutofillWant{Login: true}},
		{`[{"hint":"username"},{"hint":"new-password"}]`, vault.AutofillWant{Login: true}},
		{`[{"hint":"current-password"}]`, vault.AutofillWant{Password: true}},
		{`[{"hint":"username"},{"hint":"password"},{"hint":"one-time-code"}]`, vault.AutofillWant{Login: true, Password: true, Code: true}},
		{`[{"hint":"smsOTPCode"}]`, vault.AutofillWant{Code: true}},
	} {
		req := "r" + strconv.Itoa(i)
		h.srv.Emit("autofill.query", map[string]any{"requestId": req, "package": "com.example", "signers": []string{"C1"}, "fields": json.RawMessage(c.fields)})
		h.waitOffer(t)
		h.srv.Emit("autofill.get", map[string]any{"requestId": req, "entryId": "e1"})
		h.waitResp(t)
		st.mu.Lock()
		if st.want != c.want {
			t.Errorf("%s: %+v", c.fields, st.want)
		}
		st.mu.Unlock()
	}
	at.mu.Lock()
	defer at.mu.Unlock()
	if len(at.sent) != 0 {
		t.Errorf("a user name counts as a login that was sent: %v", at.sent)
	}
}

func TestALoginCountsAsFilledOnlyByThePhonesWord(t *testing.T) {
	st := &fakeStash{
		recs:    []vault.AutofillRecord{appRec("e1", "com.example", "C1", "pw", "ada")},
		secrets: map[string]vault.AutofillSecret{"e1": {Username: "ada", Password: "pw", Notes: []int64{7}}},
		ended:   make(chan bool, 8),
	}
	at := &farAway{yes: true}
	told := make(chan string, 8)
	h := startWith(t, st, autofill.Options{Machine: at, Unfilled: func(_ context.Context, label, reason string) { told <- label + " " + reason }})
	pick := func(req string) {
		h.query(req, "com.example", []string{"C1"}, "")
		h.waitOffer(t)
		h.srv.Emit("autofill.get", map[string]any{"requestId": req, "entryId": "e1"})
		if r := h.waitResp(t); r.Password != "pw" {
			t.Fatalf("%+v", r)
		}
	}
	done := func(req, entry string, filled bool, reason string) {
		h.srv.Emit("autofill.done", map[string]any{"requestId": req, "entryId": entry, "filled": filled, "reason": reason})
	}
	ended := func(want bool) {
		t.Helper()
		select {
		case got := <-st.ended:
			if got != want {
				t.Fatalf("noted as filled: %t", got)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("the phone's word is not noted")
		}
	}
	filled := func() int {
		at.mu.Lock()
		defer at.mu.Unlock()
		return len(at.filled)
	}

	pick("r1")
	done("other", "e1", true, "")
	done("r1", "e2", true, "")
	h.query("r2", "com.example", []string{"C1"}, "")
	h.waitOffer(t)
	if len(st.ended) != 0 || filled() != 0 {
		t.Fatal("a word about another request or login counts")
	}
	done("r1", "e1", false, "no_value")
	ended(false)
	if got := <-told; got != "e1 no_value" || filled() != 0 {
		t.Fatal(got, filled())
	}
	done("r1", "e1", true, "")

	pick("r3")
	done("r3", "e1", false, "whatever")
	ended(false)
	pick("r4")
	done("r4", "e1", true, "")
	ended(true)
	pick("r5")
	h.clk.advance(3 * time.Minute)
	done("r5", "e1", true, "")
	pick("r6")
	if len(st.ended) != 0 || filled() != 1 || len(told) != 0 {
		t.Fatalf("ended %d, filled %d, told %d", len(st.ended), filled(), len(told))
	}
}
