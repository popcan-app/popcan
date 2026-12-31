package autofill_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/autofill"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/storetest"
	"github.com/popcan-app/popcan/internal/vault"
)

const browser = "org.chromium.chrome"

type fakeAsks struct {
	mu     sync.Mutex
	answer string
	asked  []asks.Request
	from   asks.Caller
}

func (a *fakeAsks) Request(_ context.Context, c asks.Caller, r asks.Request) (asks.Ask, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.asked, a.from = append(a.asked, r), c
	return asks.Ask{ID: "a1", Status: asks.StatusPending}, nil
}

func (a *fakeAsks) Wait(context.Context, string, time.Duration) (asks.Ask, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.answer == "" {
		return asks.Ask{ID: "a1", Status: asks.StatusExpired}, nil
	}
	return asks.Ask{ID: "a1", Status: asks.StatusAnswered, Answer: a.answer}, nil
}

func (a *fakeAsks) Withdraw(context.Context, string) {}

func (a *fakeAsks) seen() []asks.Request {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.asked)
}

type farMachine struct{ closed bool }

func (m farMachine) Open(context.Context) (string, bool)    { return "Attic", !m.closed }
func (farMachine) May(context.Context, string, string) bool { return true }
func (farMachine) Sent(context.Context, string, string)     {}
func (farMachine) Filled(context.Context, string, string)   {}

func startSaving(t *testing.T, st *fakeStash, o autofill.Options, typed deviceapi.AutofillTyped, features ...string) (h *harness, takes func() int) {
	t.Helper()
	if features == nil {
		features = []string{"autofill", "autofillSave"}
	}
	h = startOn(t, st, o, features)
	var mu sync.Mutex
	n := 0
	h.srv.Handle("autofill.take", func(*deviceapitest.Call) (any, error) {
		mu.Lock()
		defer mu.Unlock()
		n++
		return typed, nil
	})
	return h, func() int { mu.Lock(); defer mu.Unlock(); return n }
}

func (h *harness) save(req, pkg string, signers []string, webDomain string, user int) {
	m := map[string]any{"requestId": req, "package": pkg, "signers": signers}
	if webDomain != "" {
		m["webDomain"] = webDomain
	}
	if user != 0 {
		m["user"] = user
	}
	h.srv.Emit("autofill.save", m)
}

func typedLogin() deviceapi.AutofillTyped {
	return deviceapi.AutofillTyped{Username: "ada", Password: "fresh-1"}
}

func taking(r vault.AutofillRecord) vault.AutofillRecord {
	r.Takes = true
	return r
}

func TestThePhoneMayAskToSave(t *testing.T) {
	agent := func(context.Context, string, int) []vault.StashActor {
		return []vault.StashActor{{Kind: "agent", Name: "a"}}
	}
	for name, c := range map[string]struct {
		pkg, site string
		signers   []string
		o         autofill.Options
		features  []string
		want      bool
	}{
		"an app":                       {pkg: "com.example", signers: []string{"C1"}, want: true},
		"a site":                       {pkg: browser, signers: []string{"B"}, site: "https://example.com", want: true},
		"a site without encryption":    {pkg: browser, signers: []string{"B"}, site: "http://example.com"},
		"the browser without a site":   {pkg: browser, signers: []string{"B"}},
		"an app without a certificate": {pkg: "com.example"},
		"an agent at work there":       {pkg: "com.example", signers: []string{"C1"}, o: autofill.Options{Driving: agent}},
		"a machine without logins":     {pkg: "com.example", signers: []string{"C1"}, o: autofill.Options{Machine: farMachine{closed: true}}},
		"a phone that cannot":          {pkg: "com.example", signers: []string{"C1"}, features: []string{"autofill"}},
	} {
		t.Run(name, func(t *testing.T) {
			h, _ := startSaving(t, &fakeStash{}, c.o, typedLogin(), c.features...)
			h.query("r1", c.pkg, c.signers, c.site)
			if o := h.waitOffer(t); o.Save != c.want {
				t.Fatalf("save %v, want %v", o.Save, c.want)
			}
		})
	}
}

func TestATypedLoginIsSaved(t *testing.T) {
	other := appRec("other", "com.example", "C1", "", "bob")
	for name, c := range map[string]struct {
		recs      []vault.AutofillRecord
		pkg, site string
		user      int
		want      vault.AutofillTyped
	}{
		"new in an app":        {recs: []vault.AutofillRecord{taking(other)}, pkg: "com.example", want: vault.AutofillTyped{Name: "com.example", App: "com.example", Cert: "C1", At: "com.example"}},
		"new in a profile":     {pkg: "com.example", user: 10, want: vault.AutofillTyped{Name: "com.example@10", App: "com.example@10", Cert: "C1", At: "com.example@10"}},
		"new at a site":        {pkg: browser, site: "https://www.example.com", want: vault.AutofillTyped{Name: "example.com", Site: "www.example.com", At: browser}},
		"a changed password":   {recs: []vault.AutofillRecord{taking(other), taking(appRec("e1", "com.example", "C1", "", "Ada"))}, pkg: "com.example", want: vault.AutofillTyped{Into: "e1", Name: "com.example", App: "com.example", Cert: "C1", At: "com.example"}},
		"by the mail address":  {recs: []vault.AutofillRecord{{ID: "e1", Username: "x", Email: "ada", Sites: []string{"example.com"}, Takes: true}}, pkg: browser, site: "https://login.example.com", want: vault.AutofillTyped{Into: "e1", Name: "login.example.com", Site: "login.example.com", At: browser}},
		"the very host first":  {recs: []vault.AutofillRecord{{ID: "e2", Username: "ada", Sites: []string{"wiki.example.com"}, Takes: true}, {ID: "e1", Username: "ada", Sites: []string{"https://www.mail.example.com/in"}, Takes: true}}, pkg: browser, site: "https://mail.example.com", want: vault.AutofillTyped{Into: "e1", Name: "mail.example.com", Site: "mail.example.com", At: browser}},
		"an app seen first":    {recs: []vault.AutofillRecord{taking(appRec("e1", "com.example", "", "", "ada"))}, pkg: "com.example", want: vault.AutofillTyped{Into: "e1", Name: "com.example", App: "com.example", Cert: "C1", BindTarget: "com.example", At: "com.example"}},
		"another certificate":  {recs: []vault.AutofillRecord{taking(appRec("e1", "com.example", "C2", "", "ada"))}, pkg: "com.example", want: vault.AutofillTyped{Name: "com.example", App: "com.example", Cert: "C1", At: "com.example"}},
		"a client's own login": {recs: []vault.AutofillRecord{appRec("e1", "com.example", "C1", "", "ada")}, pkg: "com.example", want: vault.AutofillTyped{Name: "com.example", App: "com.example", Cert: "C1", At: "com.example"}},
		"a site an app is not": {recs: []vault.AutofillRecord{{ID: "e1", Username: "ada", Sites: []string{"example.com"}, Takes: true}}, pkg: "com.example", want: vault.AutofillTyped{Name: "com.example", App: "com.example", Cert: "C1", At: "com.example"}},
	} {
		t.Run(name, func(t *testing.T) {
			st, q := &fakeStash{recs: c.recs}, &fakeAsks{}
			var hidden []vault.AutofillSecret
			h, takes := startSaving(t, st, autofill.Options{Asks: q, Hide: func(s vault.AutofillSecret) { hidden = append(hidden, s) }}, typedLogin())
			h.save("s1", c.pkg, []string{"C1", "C9"}, c.site, c.user)
			if r := h.waitResp(t); r != (deviceapi.AutofillResponse{RequestID: "s1"}) {
				t.Fatalf("answer %+v", r)
			}
			c.want.Username, c.want.Password = "ada", "fresh-1"
			if got := st.kept(); len(got) != 1 || got[0] != c.want {
				t.Fatalf("saved %+v, want %+v", got, c.want)
			}
			if len(q.seen()) != 0 {
				t.Fatal("the owner was asked twice")
			}
			if len(hidden) != 1 || hidden[0].Password != "fresh-1" {
				t.Fatal("the password is not hidden from agents")
			}
			if strings.Contains(h.logs.String(), "fresh-1") {
				t.Fatal("the password is in the log")
			}
			h.save("s1", c.pkg, []string{"C1"}, c.site, c.user)
			h.noResp(t)
			if takes() != 1 {
				t.Fatal("a repeated request was taken again")
			}
		})
	}
}

func TestAKnownPasswordChangesNothing(t *testing.T) {
	st := &fakeStash{recs: []vault.AutofillRecord{taking(appRec("e1", "com.example", "C1", "", "ada"))}, secrets: map[string]vault.AutofillSecret{"e1": {Password: "fresh-1"}}}
	h, _ := startSaving(t, st, autofill.Options{}, typedLogin())
	h.save("s1", "com.example", []string{"C1"}, "", 0)
	if r := h.waitResp(t); r.Error != "" || len(st.kept()) != 0 {
		t.Fatalf("%+v %d", r, len(st.kept()))
	}
}

func TestNothingIsTakenFromAPlaceThatCannotBeBound(t *testing.T) {
	for name, c := range map[string]struct {
		pkg, site string
		signers   []string
		machine   autofill.Machine
	}{
		"http":                       {pkg: browser, signers: []string{"B"}, site: "http://example.com"},
		"the browser without a site": {pkg: browser, signers: []string{"B"}},
		"no certificate":             {pkg: "com.example"},
		"a stopped machine":          {pkg: "com.example", signers: []string{"C1"}, machine: farMachine{closed: true}},
	} {
		t.Run(name, func(t *testing.T) {
			st := &fakeStash{}
			h, takes := startSaving(t, st, autofill.Options{Machine: c.machine}, typedLogin())
			h.save("s1", c.pkg, c.signers, c.site, 0)
			if r := h.waitResp(t); r.Error != "not_allowed" || takes() != 0 || len(st.kept()) != 0 {
				t.Fatalf("%+v, taken %d, saved %d", r, takes(), len(st.kept()))
			}
		})
	}
}

func TestTheOwnerIsAskedWhenTheSheetIsNotEnough(t *testing.T) {
	ada, bob := taking(appRec("Shop", "com.example", "C1", "", "ada")), taking(appRec("Work", "com.example", "C1", "", "bob"))
	agent := func(context.Context, string, int) []vault.StashActor {
		return []vault.StashActor{{Kind: "agent", Name: "a"}}
	}
	nameless := deviceapi.AutofillTyped{Password: "fresh-1"}
	at := func(id string, sites ...string) vault.AutofillRecord {
		return vault.AutofillRecord{ID: id, Label: id, Username: "ada", Sites: sites, Apps: []vault.AutofillAppBinding{}, Takes: true}
	}
	for name, c := range map[string]struct {
		recs    []vault.AutofillRecord
		o       autofill.Options
		typed   deviceapi.AutofillTyped
		answer  string
		options []string
		into    string
		saved   bool
		site    string
		same    bool
	}{
		"a service beside it":       {recs: []vault.AutofillRecord{at("Wiki", "wiki.example.com")}, site: "https://mail.example.com", typed: typedLogin(), answer: "New login", options: []string{"Wiki · ada", "New login", "Do not save it"}, saved: true},
		"two hosts above and below": {recs: []vault.AutofillRecord{at("Top", "example.com"), at("Deep", "a.mail.example.com")}, site: "https://mail.example.com", typed: typedLogin(), answer: "Top · ada", options: []string{"Top · ada", "Deep · ada", "New login", "Do not save it"}, into: "Top", saved: true},
		"a known password, far":     {recs: []vault.AutofillRecord{ada}, o: autofill.Options{Machine: farMachine{}}, typed: typedLogin(), same: true, options: []string{"Shop · ada", "New login", "Do not save it"}},
		"a known password, agent":   {recs: []vault.AutofillRecord{ada}, o: autofill.Options{Driving: agent}, typed: typedLogin(), same: true, options: []string{"Shop · ada", "New login", "Do not save it"}},
		"no name, one login":        {recs: []vault.AutofillRecord{ada}, typed: nameless, answer: "Shop · ada", options: []string{"Shop · ada", "New login", "Do not save it"}, into: "Shop", saved: true},
		"no name, two logins":       {recs: []vault.AutofillRecord{ada, bob}, typed: nameless, answer: "Work · bob", options: []string{"Shop · ada", "Work · bob", "New login", "Do not save it"}, into: "Work", saved: true},
		"two of one name":           {recs: []vault.AutofillRecord{ada, ada}, typed: typedLogin(), answer: "New login", options: []string{"Shop · ada", "Shop · ada (2)", "New login", "Do not save it"}, saved: true},
		"an agent at work there":    {o: autofill.Options{Driving: agent}, typed: typedLogin(), answer: "New login", options: []string{"New login", "Do not save it"}, saved: true},
		"a phone on a far machine":  {recs: []vault.AutofillRecord{ada}, o: autofill.Options{Machine: farMachine{}}, typed: typedLogin(), answer: "Do not save it", options: []string{"Shop · ada", "New login", "Do not save it"}},
		"no answer":                 {o: autofill.Options{Driving: agent}, typed: typedLogin(), options: []string{"New login", "Do not save it"}},
		"another answer":            {o: autofill.Options{Driving: agent}, typed: typedLogin(), answer: "yes", options: []string{"New login", "Do not save it"}},
	} {
		t.Run(name, func(t *testing.T) {
			st, q := &fakeStash{recs: c.recs}, &fakeAsks{answer: c.answer}
			c.o.Asks = q
			c.o.AppName = func(context.Context, string) string { return "Trial" }
			if c.same {
				st.secrets = map[string]vault.AutofillSecret{"Shop": {Password: "fresh-1"}}
			}
			h, _ := startSaving(t, st, c.o, c.typed)
			pkg, place := "com.example", "the app “Trial” (com.example)"
			if c.site != "" {
				pkg, place = browser, "mail.example.com"
			}
			h.save("s1", pkg, []string{"C1"}, c.site, 0)
			r := h.waitResp(t)
			got := st.kept()
			if (r.Error == "") != c.saved || !c.saved && r.Error != "declined" || (len(got) == 1) != c.saved || c.saved && got[0].Into != c.into {
				t.Fatalf("answer %+v, saved %d", r, len(got))
			}
			asked := q.seen()
			if len(asked) != 1 || !slices.Equal(asked[0].Options, c.options) || !asked[0].Once || !q.from.OnlyOwner {
				t.Fatalf("asked %+v", asked)
			}
			if !strings.Contains(asked[0].Body, place) {
				t.Fatalf("the question does not name the place: %s", asked[0].Body)
			}
			if b, _ := json.Marshal(asked); strings.Contains(string(b), "fresh-1") {
				t.Fatal("the question shows the password")
			}
		})
	}
}

func TestWithoutAPanelAnUnclearLoginIsNotSaved(t *testing.T) {
	st := &fakeStash{recs: []vault.AutofillRecord{taking(appRec("e1", "com.example", "C1", "", "ada"))}}
	h, _ := startSaving(t, st, autofill.Options{}, deviceapi.AutofillTyped{Password: "fresh-1"})
	h.save("s1", "com.example", []string{"C1"}, "", 0)
	if r := h.waitResp(t); r.Error != "declined" || len(st.kept()) != 0 {
		t.Fatalf("%+v", r)
	}
}

func TestTheRealQuestionIsAnswered(t *testing.T) {
	st, err := store.Open(t.Context(), storetest.File(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	log := slog.New(slog.DiscardHandler)
	in := inbox.New(st.Q, time.Now, log)
	q := asks.New(asks.Deps{Q: st.Q, Inbox: in, Now: time.Now, Log: log, Policy: func(context.Context) agentpolicy.Policy { return agentpolicy.Policy{} }, Audit: func(context.Context, string, string, string) {}})
	in.OnResolved(asks.Asker, inbox.CallbackFunc(q.Resolved))
	stash := &fakeStash{recs: []vault.AutofillRecord{taking(appRec("e1", "com.example", "C1", "", "ada"))}}
	h, _ := startSaving(t, stash, autofill.Options{Asks: q, Machine: farMachine{}}, typedLogin())
	h.save("s1", "com.example", []string{"C1"}, "", 0)
	var items []inbox.InboxItem
	for end := time.Now().Add(5 * time.Second); len(items) == 0 && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if items, _, err = in.List(t.Context(), inbox.FilterNeeds, "", 10); err != nil {
			t.Fatal(err)
		}
	}
	if len(items) != 1 || len(items[0].Options) != 3 || strings.Contains(items[0].Title+items[0].Body, "fresh-1") {
		t.Fatalf("the owner sees %+v", items)
	}
	if err := in.Answer(t.Context(), items[0].ID, items[0].Nonce, items[0].Options[0]); err != nil {
		t.Fatal(err)
	}
	if r := h.waitResp(t); r.Error != "" || len(stash.kept()) != 1 || stash.kept()[0].Into != "e1" {
		t.Fatalf("%+v %+v", r, stash.kept())
	}
}
