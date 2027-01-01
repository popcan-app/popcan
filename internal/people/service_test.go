package people_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/people"
	"github.com/popcan-app/popcan/internal/people/peopletest"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/secrets/memory"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

var (
	rp   = auth.RP{ID: "home.example", Origin: "https://home.example"}
	from = people.Visitor{RP: rp, Name: "192.0.2.1", UserAgent: "Browser"}
)

type house struct {
	*people.People
	t     *testing.T
	st    *store.Store
	stash *memory.Store
	at    time.Time
	ended int
}

type brokenStash struct{ *memory.Store }

func (brokenStash) Delete(context.Context, string) error { return secrets.ErrUnavailable }

func newHouse(t *testing.T) *house {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	apitest.SetUp(t, st)
	h := &house{t: t, st: st, stash: memory.New(), at: time.Unix(1_800_000_000, 0)}
	for _, id := range []string{"films", "notes", "photos"} {
		if err := st.Q.ServerAppCreate(t.Context(), db.ServerAppCreateParams{ID: id, Title: strings.ToUpper(id[:1]) + id[1:], State: "running"}); err != nil {
			t.Fatal(err)
		}
	}
	h.People = h.with(h.stash)
	return h
}

func (h *house) with(s secrets.Store) *people.People {
	return people.New(people.Deps{
		Q: h.st.Q, Store: h.st, Secrets: s, Apps: peopletest.Apps{{ID: "films", Title: "Films", Works: true}, {ID: "notes", Title: "Notes"}, {ID: "photos", Title: "Photos"}},
		TTL: h.ttl, Recent: func(context.Context) time.Duration { return 10 * time.Minute }, Ended: func(context.Context) { h.ended++ }, Now: func() time.Time { return h.at },
	})
}

// ttl reads the database, as the setting does.
func (h *house) ttl(ctx context.Context) time.Duration {
	if _, err := h.st.Q.GetOwner(ctx); err != nil {
		h.t.Error(err)
	}
	return 30 * 24 * time.Hour
}

func ok[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func (h *house) fails(err, want error) {
	h.t.Helper()
	if !errors.Is(err, want) {
		h.t.Fatalf("%v, want %v", err, want)
	}
}

func (h *house) invite(name string, apps ...string) people.PersonInvitation {
	h.t.Helper()
	return ok[people.PersonInvitation](h.t)(h.Invite(h.t.Context(), people.PersonInput{Name: name}, apps))
}

func (h *house) accept(token string) (*peopletest.Key, people.Signed) {
	h.t.Helper()
	key := peopletest.NewKey(h.t)
	c := ok[people.PersonCeremony](h.t)(h.BeginInvite(h.t.Context(), from, token))
	return key, ok[people.Signed](h.t)(h.FinishInvite(h.t.Context(), from, c.Ceremony, key.Make(h.t, rp, c.Options)))
}

func (h *house) signIn(key *peopletest.Key) (people.Signed, error) {
	h.t.Helper()
	c := ok[people.PersonCeremony](h.t)(h.BeginSignIn(h.t.Context(), from))
	return h.FinishSignIn(h.t.Context(), from, c.Ceremony, key.Sign(h.t, rp, c.Options))
}

func (h *house) in(token string) string {
	p, err := h.Member(h.t.Context(), token)
	if err != nil {
		return ""
	}
	if p.Kind != auth.KindMember || len(p.Scopes) != 0 || p.Can("server.read") {
		h.t.Fatalf("%+v", p)
	}
	return p.Person
}

func (h *house) session(person string) string {
	h.t.Helper()
	token := ok[string](h.t)(auth.NewToken(auth.MemberPrefix))
	if err := h.st.Q.PersonSessionCreate(h.t.Context(), db.PersonSessionCreateParams{TokenHash: auth.HashToken(token), Person: person, Now: h.at.Unix(), ExpiresAt: h.at.Add(time.Hour).Unix()}); err != nil {
		h.t.Fatal(err)
	}
	return token
}

func (h *house) addKey(person string) *peopletest.Key {
	h.t.Helper()
	token := h.session(person)
	defer func() { _ = h.SignOutMe(h.t.Context(), token) }()
	key := peopletest.NewKey(h.t)
	c := ok[people.PersonCeremony](h.t)(h.BeginPasskey(h.t.Context(), person, from, "Laptop"))
	if err := h.FinishPasskey(h.t.Context(), person, token, from, c.Ceremony, key.Make(h.t, rp, c.Options)); err != nil {
		h.t.Fatal(err)
	}
	return key
}

func TestAnInvitationWorksOnceForSevenDays(t *testing.T) {
	t.Parallel()
	h, ctx := newHouse(t), t.Context()
	inv := h.invite(" Mara\n", "films", "photos", "films")
	if inv.Person.Name != "Mara" || len(inv.Person.Apps) != 2 || inv.Expires != h.at.Add(7*24*time.Hour).Unix() || inv.Person.Invited != inv.Expires || inv.Person.Passkeys != 0 {
		t.Fatalf("%+v", inv)
	}
	if w := ok[people.Invited](t)(h.CheckInvite(ctx, from, inv.Token)); w.Name != "Mara" || w.Host != "Owner" || strings.Join(w.Apps, " ") != "Films Photos" || w.Again {
		t.Fatalf("%+v", w)
	}
	first, second := peopletest.NewKey(t), peopletest.NewKey(t)
	a := ok[people.PersonCeremony](t)(h.BeginInvite(ctx, from, inv.Token))
	b := ok[people.PersonCeremony](t)(h.BeginInvite(ctx, from, inv.Token))
	in := ok[people.Signed](t)(h.FinishInvite(ctx, from, a.Ceremony, first.Make(t, rp, a.Options)))
	if h.in(in.Token) != inv.Person.ID || !strings.HasPrefix(in.Token, auth.MemberPrefix) {
		t.Fatal("not signed in")
	}
	_, err := h.FinishInvite(ctx, from, b.Ceremony, second.Make(t, rp, b.Options))
	h.fails(err, auth.ErrBadToken)
	_, err = h.FinishInvite(ctx, from, a.Ceremony, first.Make(t, rp, a.Options))
	h.fails(err, auth.ErrCeremony)
	_, err = h.CheckInvite(ctx, from, inv.Token)
	h.fails(err, auth.ErrLinkUsed)
	_, err = h.BeginInvite(ctx, from, inv.Token)
	h.fails(err, auth.ErrLinkUsed)
	_, err = h.signIn(second)
	h.fails(err, auth.ErrPasskeyRefused)

	late := h.invite("Theo")
	c := ok[people.PersonCeremony](t)(h.BeginInvite(ctx, from, late.Token))
	h.at = h.at.Add(people.InviteTTL)
	_, err = h.CheckInvite(ctx, from, late.Token)
	h.fails(err, auth.ErrLinkExpired)
	_, err = h.FinishInvite(ctx, from, c.Ceremony, second.Make(t, rp, c.Options))
	h.fails(err, auth.ErrBadToken)
	for _, junk := range []string{"", "x", auth.InvitePrefix + "x", auth.HashToken(late.Token)} {
		_, err = h.CheckInvite(ctx, from, junk)
		h.fails(err, auth.ErrBadToken)
		if errors.Is(err, auth.ErrLinkUsed) || errors.Is(err, auth.ErrLinkExpired) {
			t.Fatal("a stranger learns of a link")
		}
	}
}

func TestOneOfManyUsesAnInvitation(t *testing.T) {
	t.Parallel()
	h, ctx := newHouse(t), t.Context()
	inv := h.invite("Mara")
	answers := map[string]json.RawMessage{}
	for range 8 {
		c := ok[people.PersonCeremony](t)(h.BeginInvite(ctx, from, inv.Token))
		answers[c.Ceremony] = peopletest.NewKey(t).Make(t, rp, c.Options)
	}
	var wg sync.WaitGroup
	won := make(chan string, 8)
	for ceremony, answer := range answers {
		wg.Go(func() {
			if s, err := h.FinishInvite(ctx, from, ceremony, answer); err == nil {
				won <- s.Token
			}
		})
	}
	wg.Wait()
	if len(won) != 1 || len(ok[[]people.MyPasskey](t)(h.Passkeys(ctx, inv.Person.ID))) != 1 {
		t.Fatalf("%d got in", len(won))
	}
}

func TestAPasskeySignsInItsPersonAlone(t *testing.T) {
	t.Parallel()
	h, ctx := newHouse(t), t.Context()
	mara, theo := h.invite("Mara"), h.invite("Theo")
	hers, _ := h.accept(mara.Token)
	his, _ := h.accept(theo.Token)
	if s, err := h.signIn(hers); err != nil || h.in(s.Token) != mara.Person.ID {
		t.Fatal(err)
	}
	var handle []byte
	for _, id := range []string{mara.Person.ID, theo.Person.ID} {
		handle = ok[db.Person](t)(h.st.Q.PersonGet(ctx, id)).WebauthnID
		his.Handle(handle)
		s, err := h.signIn(his)
		if id == theo.Person.ID && (err != nil || h.in(s.Token) != id) {
			t.Fatal(err)
		}
		if id == mara.Person.ID {
			h.fails(err, auth.ErrPasskeyRefused)
		}
	}
	owner := ok[db.Owner](t)(h.st.Q.GetOwner(ctx))
	his.Handle(owner.WebauthnID)
	_, err := h.signIn(his)
	h.fails(err, auth.ErrPasskeyRefused)
	his.Handle(handle)

	his.Unverified = true
	_, err = h.signIn(his)
	h.fails(err, auth.ErrPasskeyRefused)
	his.Unverified = false

	c := ok[people.PersonCeremony](t)(h.BeginSignIn(ctx, from))
	if strings.Contains(string(c.Options), "allowCredentials") {
		t.Fatalf("a stranger learns of passkeys: %s", c.Options)
	}
	_, err = h.FinishSignIn(ctx, from, c.Ceremony, his.Sign(t, auth.RP{ID: "evil.example", Origin: "https://evil.example"}, c.Options))
	h.fails(err, auth.ErrPasskeyRefused)
	c = ok[people.PersonCeremony](t)(h.BeginSignIn(ctx, from))
	h.at = h.at.Add(6 * time.Minute)
	_, err = h.FinishSignIn(ctx, from, c.Ceremony, his.Sign(t, rp, c.Options))
	h.fails(err, auth.ErrCeremony)
	_, err = h.FinishSignIn(ctx, from, "", json.RawMessage(`{}`))
	h.fails(err, auth.ErrCeremony)

	thief := peopletest.NewKey(t)
	thief.ID = hers.ID
	c = ok[people.PersonCeremony](t)(h.BeginPasskey(ctx, theo.Person.ID, from, ""))
	h.fails(h.FinishPasskey(ctx, theo.Person.ID, h.session(theo.Person.ID), from, c.Ceremony, thief.Make(t, rp, c.Options)), auth.ErrPasskey)
}

func TestACeremonyServesNothingElse(t *testing.T) {
	t.Parallel()
	h, ctx := newHouse(t), t.Context()
	mara, theo := h.invite("Mara"), h.invite("Theo")
	_, _ = h.accept(mara.Token)
	key := peopletest.NewKey(t)
	add := func() people.PersonCeremony {
		return ok[people.PersonCeremony](t)(h.BeginPasskey(ctx, mara.Person.ID, from, ""))
	}
	c := add()
	h.fails(h.FinishPasskey(ctx, theo.Person.ID, h.session(theo.Person.ID), from, c.Ceremony, key.Make(t, rp, c.Options)), auth.ErrCeremony)
	c = add()
	_, err := h.FinishInvite(ctx, from, c.Ceremony, key.Make(t, rp, c.Options))
	h.fails(err, auth.ErrCeremony)
	c = add()
	_, err = h.FinishSignIn(ctx, from, c.Ceremony, key.Sign(t, rp, c.Options))
	h.fails(err, auth.ErrCeremony)
	c = ok[people.PersonCeremony](t)(h.BeginInvite(ctx, from, theo.Token))
	h.fails(h.FinishPasskey(ctx, theo.Person.ID, h.session(theo.Person.ID), from, c.Ceremony, key.Make(t, rp, c.Options)), auth.ErrCeremony)
	key.Unverified = true
	c = add()
	h.fails(h.FinishPasskey(ctx, mara.Person.ID, h.session(mara.Person.ID), from, c.Ceremony, key.Make(t, rp, c.Options)), auth.ErrPasskey)
}

func TestWhatTheOwnerTakesAwayEndsAtOnce(t *testing.T) {
	t.Parallel()
	for name, take := range map[string]func(*house, string) error{
		"sign-out": func(h *house, id string) error { return h.SignOut(h.t.Context(), id) },
		"new link": func(h *house, id string) error { _, err := h.InviteAgain(h.t.Context(), id); return err },
		"removal":  func(h *house, id string) error { return h.Remove(h.t.Context(), id) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h, ctx := newHouse(t), t.Context()
			mara, theo := h.invite("Mara", "films"), h.invite("Theo", "films")
			hers, one := h.accept(mara.Token)
			_, his := h.accept(theo.Token)
			two := ok[people.Signed](t)(h.signIn(hers))
			for i, hash := range []string{one.Token, two.Token, his.Token} {
				if err := h.st.Q.DoorSessionCreate(ctx, db.DoorSessionCreateParams{Hash: string(rune('a' + i)), App: "films", MemberSession: null(auth.HashToken(hash)), Now: 1}); err != nil {
					t.Fatal(err)
				}
			}
			pending := ok[people.PersonCeremony](t)(h.BeginPasskey(ctx, mara.Person.ID, from, ""))
			before := h.ended
			if err := take(h, mara.Person.ID); err != nil {
				t.Fatal(err)
			}
			if h.in(one.Token) != "" || h.in(two.Token) != "" || h.in(his.Token) != theo.Person.ID || h.ended == before {
				t.Fatal("a session outlived it, or somebody else's did not")
			}
			for i, there := range []bool{false, false, true} {
				if _, err := h.st.Q.DoorSessionGet(ctx, db.DoorSessionGetParams{Hash: string(rune('a' + i)), App: "films"}); (err == nil) != there {
					t.Errorf("door %d: %v", i, err)
				}
			}
			if late, err := h.BeginPasskey(ctx, mara.Person.ID, from, ""); err == nil {
				h.fails(h.FinishPasskey(ctx, mara.Person.ID, one.Token, from, late.Ceremony, peopletest.NewKey(t).Make(t, rp, late.Options)), auth.ErrUnauthorized)
			}
			if err := h.FinishPasskey(ctx, mara.Person.ID, one.Token, from, pending.Ceremony, peopletest.NewKey(t).Make(t, rp, pending.Options)); err == nil {
				t.Fatal("a passkey landed afterwards")
			}
			if _, err := h.signIn(hers); (err == nil) != (name == "sign-out") {
				t.Fatalf("the passkey: %v", err)
			}
		})
	}
}

// A request is let in by its head, and its body can come after the owner or the member ended the session.
func TestAnEndedSessionLeavesNoPasskeyBehind(t *testing.T) {
	t.Parallel()
	h, ctx := newHouse(t), t.Context()
	mara := h.invite("Mara")
	id := mara.Person.ID
	lost, there := h.accept(mara.Token)
	h.addKey(id)
	here := ok[people.Signed](t)(h.signIn(lost))
	if err := h.SignOutOthers(ctx, id, here.Token); err != nil {
		t.Fatal(err)
	}
	c := ok[people.PersonCeremony](t)(h.BeginPasskey(ctx, id, from, ""))
	h.fails(h.FinishPasskey(ctx, id, there.Token, from, c.Ceremony, peopletest.NewKey(t).Make(t, rp, c.Options)), auth.ErrUnauthorized)
	keys := ok[[]people.MyPasskey](t)(h.Passkeys(ctx, id))
	h.fails(h.DeletePasskey(ctx, id, there.Token, keys[0].ID), auth.ErrUnauthorized)
	if len(ok[[]people.MyPasskey](t)(h.Passkeys(ctx, id))) != 2 || h.in(here.Token) != id {
		t.Fatal("an ended session changed something")
	}
}

func TestANewLinkEndsTheOneBefore(t *testing.T) {
	t.Parallel()
	h, ctx := newHouse(t), t.Context()
	old := h.invite("Mara", "films")
	c := ok[people.PersonCeremony](t)(h.BeginInvite(ctx, from, old.Token))
	link := ok[people.PersonInvitation](t)(h.InviteAgain(ctx, old.Person.ID))
	_, err := h.FinishInvite(ctx, from, c.Ceremony, peopletest.NewKey(t).Make(t, rp, c.Options))
	h.fails(err, auth.ErrBadToken)
	_, err = h.CheckInvite(ctx, from, old.Token)
	h.fails(err, auth.ErrBadToken)
	_, _ = h.accept(link.Token)
	h.at = h.at.Add(time.Hour)
	link = ok[people.PersonInvitation](t)(h.InviteAgain(ctx, old.Person.ID))
	if w := ok[people.Invited](t)(h.CheckInvite(ctx, from, link.Token)); !w.Again || len(link.Person.Apps) != 1 || link.Person.Passkeys != 0 || link.Person.LastSeen == 0 {
		t.Fatalf("%+v %+v", w, link)
	}
	_, err = h.InviteAgain(ctx, "nobody")
	h.fails(err, people.ErrNotFound)
}

func TestAnAppClosesWithItsSignIn(t *testing.T) {
	t.Parallel()
	h, ctx := newHouse(t), t.Context()
	mara, theo := h.invite("Mara", "films", "notes"), h.invite("Theo", "films")
	id := mara.Person.ID
	card := people.PersonLogin{Login: "mara", Password: "one"}
	if err := h.SetLogin(ctx, id, "films", card); err != nil {
		t.Fatal(err)
	}
	card.Password = "two"
	if err := h.SetLogin(ctx, id, "films", card); err != nil || h.stash.Len() != 1 {
		t.Fatal(err, h.stash.Len())
	}
	if got := ok[people.PersonLogin](t)(h.Login(ctx, id, "films")); got != card {
		t.Fatalf("%+v", got)
	}
	_, err := h.Login(ctx, theo.Person.ID, "films")
	h.fails(err, people.ErrNotFound)
	apps := ok[[]people.MyApp](t)(h.Apps(ctx, id))
	if len(apps) != 2 || !apps[0].Login || !apps[0].Works || apps[1].Login {
		t.Fatalf("%+v", apps)
	}
	before := h.ended
	if p := ok[people.Person](t)(h.SetApps(ctx, id, []string{"photos"})); strings.Join(p.Apps, " ") != "photos" || len(p.Accounts) != 1 || p.Accounts[0] != (people.PersonAccount{App: "films", State: people.AccountGiven}) || h.ended == before {
		t.Fatalf("%+v", p)
	}
	_, err = h.Login(ctx, id, "films")
	h.fails(err, people.ErrNotFound)
	_, err = h.SetApps(ctx, id, []string{"films", "nothing"})
	h.fails(err, people.ErrNotFound)
	if apps = ok[[]people.MyApp](t)(h.Apps(ctx, id)); len(apps) != 1 || apps[0].ID != "photos" {
		t.Fatalf("a refused list was kept: %+v", apps)
	}
	h.fails(h.SetLogin(ctx, id, "nothing", card), people.ErrNotFound)
	h.fails(h.SetLogin(ctx, "nobody", "films", card), people.ErrNotFound)
	h.fails(h.SetLogin(ctx, id, "films", people.PersonLogin{Login: "a\nb", Password: "x"}), people.ErrInvalid)
	if h.stash.Len() != 1 {
		t.Fatal("a secret nobody names")
	}
	if err := h.DeleteLogin(ctx, id, "films"); err != nil || h.stash.Len() != 0 {
		t.Fatal(err)
	}
	h.fails(h.DeleteLogin(ctx, id, "films"), people.ErrNotFound)
}

func TestAPersonIsLockedOutEvenWhenStashFails(t *testing.T) {
	t.Parallel()
	h, ctx := newHouse(t), t.Context()
	mara := h.invite("Mara", "films")
	key, in := h.accept(mara.Token)
	if err := h.SetLogin(ctx, mara.Person.ID, "films", people.PersonLogin{Login: "m", Password: "x"}); err != nil {
		t.Fatal(err)
	}
	h.fails(h.with(brokenStash{h.stash}).Remove(ctx, mara.Person.ID), secrets.ErrUnavailable)
	if _, err := h.signIn(key); err == nil || h.in(in.Token) != "" {
		t.Fatal("still in")
	}
	if all := ok[[]people.Person](t)(h.List(ctx)); len(all) != 1 {
		t.Fatal("gone with a secret left behind")
	}
	if err := h.Remove(ctx, mara.Person.ID); err != nil || h.stash.Len() != 0 {
		t.Fatal(err)
	}
	h.fails(h.Remove(ctx, mara.Person.ID), people.ErrNotFound)
	h.fails(h.SignOut(ctx, mara.Person.ID), people.ErrNotFound)
}

func TestAMemberLooksAfterTheirOwnPasskeysAndBrowsers(t *testing.T) {
	t.Parallel()
	h, ctx := newHouse(t), t.Context()
	mara, theo := h.invite("Mara"), h.invite("Theo")
	first, here := h.accept(mara.Token)
	_, his := h.accept(theo.Token)
	id := mara.Person.ID
	keys := ok[[]people.MyPasskey](t)(h.Passkeys(ctx, id))
	h.fails(h.DeletePasskey(ctx, id, here.Token, keys[0].ID), people.ErrLast)
	laptop := h.addKey(id)
	there := ok[people.Signed](t)(h.signIn(laptop))
	h.fails(h.DeletePasskey(ctx, theo.Person.ID, his.Token, keys[0].ID), people.ErrNotFound)
	h.fails(h.RenamePasskey(ctx, theo.Person.ID, keys[0].ID, "Mine"), people.ErrNotFound)
	h.fails(h.RenamePasskey(ctx, id, keys[0].ID, " \n"), people.ErrInvalid)
	if err := h.RenamePasskey(ctx, id, keys[0].ID, "Phone"); err != nil {
		t.Fatal(err)
	}
	if s := ok[[]people.MySession](t)(h.Sessions(ctx, id, here.Token)); len(s) != 2 || s[0].Here == s[1].Here || s[0].UserAgent != "Browser" {
		t.Fatalf("%+v", s)
	}
	for _, k := range ok[[]people.MyPasskey](t)(h.Passkeys(ctx, id)) {
		if k.Name == "Laptop" {
			if err := h.DeletePasskey(ctx, id, here.Token, k.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := h.signIn(laptop); err == nil || h.in(there.Token) != "" || h.in(here.Token) != id || h.in(his.Token) == "" {
		t.Fatal("the lost laptop is still in, or somebody else is out")
	}
	other := ok[people.Signed](t)(h.signIn(first))
	if err := h.SignOutOthers(ctx, id, here.Token); err != nil || h.in(other.Token) != "" || h.in(here.Token) != id || h.in(his.Token) == "" {
		t.Fatal(err)
	}
	if me := ok[people.Me](t)(h.Me(ctx, id, here.Token)); me.Name != "Mara" || me.Host != "Owner" || me.Expires != here.Expires.Unix() {
		t.Fatalf("%+v", me)
	}
	_, err := h.Me(ctx, id, his.Token)
	h.fails(err, auth.ErrUnauthorized)
	h.at = h.at.Add(time.Hour)
	if h.in(here.Token) == "" || ok[[]people.Person](t)(h.List(ctx))[0].LastSeen != h.at.Unix() {
		t.Fatal("not seen")
	}
	if err := h.SignOutMe(ctx, here.Token); err != nil || h.in(here.Token) != "" {
		t.Fatal(err)
	}
	h.at = h.at.Add(31 * 24 * time.Hour)
	if h.in(his.Token) != "" {
		t.Fatal("a session without an end")
	}
}

func TestLimitsAndNames(t *testing.T) {
	t.Parallel()
	h, ctx := newHouse(t), t.Context()
	for _, in := range []people.PersonInput{{Name: " \n"}, {Name: "A", Email: "no"}, {Name: "A", Email: "A <a@example.net>"}, {Name: "A", Email: "a@example.net\r\nBcc: b@example.net"}} {
		_, err := h.Invite(ctx, in, nil)
		h.fails(err, people.ErrInvalid)
	}
	_, err := h.Invite(ctx, people.PersonInput{Name: "A"}, []string{"nothing"})
	h.fails(err, people.ErrNotFound)
	if len(ok[[]people.Person](t)(h.List(ctx))) != 0 {
		t.Fatal("half a person")
	}
	mara := h.invite("Mara")
	if p := ok[people.Person](t)(h.Update(ctx, mara.Person.ID, people.PersonInput{Name: "Mara B", Email: "m@example.net"})); p.Name != "Mara B" || p.Email != "m@example.net" {
		t.Fatalf("%+v", p)
	}
	_, err = h.Update(ctx, "nobody", people.PersonInput{Name: "A"})
	h.fails(err, people.ErrNotFound)
	for range people.MaxPasskeys {
		h.addKey(mara.Person.ID)
	}
	_, err = h.BeginPasskey(ctx, mara.Person.ID, from, "")
	h.fails(err, people.ErrLimit)
	for range people.MaxPeople - 1 {
		h.invite("P")
	}
	_, err = h.Invite(ctx, people.PersonInput{Name: "One more"}, nil)
	h.fails(err, people.ErrLimit)
}

func null(s string) sql.NullString { return sql.NullString{String: s, Valid: true} }

func TestAPasskeyIsAddedSoonAfterASignIn(t *testing.T) {
	t.Parallel()
	h, ctx := newHouse(t), t.Context()
	mara, theo := h.invite("Mara"), h.invite("Theo")
	_, hers := h.accept(mara.Token)
	h.at = h.at.Add(10 * time.Minute)
	if err := h.Recent(ctx, mara.Person.ID, hers.Token); err != nil {
		t.Error(err)
	}
	h.fails(h.Recent(ctx, theo.Person.ID, hers.Token), auth.ErrUnauthorized)
	h.at = h.at.Add(time.Second)
	h.fails(h.Recent(ctx, mara.Person.ID, hers.Token), people.ErrOld)
}

func TestKeysOfDevicesEndWithTheRightAndTheSignOut(t *testing.T) {
	t.Parallel()
	h := newHouse(t)
	ctx := t.Context()
	inv := h.invite("Mara", "films", "notes")
	id := inv.Person.ID
	key := func(app string) {
		h.t.Helper()
		err := h.st.Q.DeviceKeyCreate(ctx, db.DeviceKeyCreateParams{
			ID: app, Purpose: "app", App: sql.NullString{String: app, Valid: true}, Person: sql.NullString{String: id, Valid: true}, Name: "Phone", Hash: app, Now: 1,
		})
		if err != nil {
			h.t.Fatal(err)
		}
	}
	left := func() int {
		n := 0
		for _, app := range []string{"films", "notes"} {
			n += len(ok[[]db.DeviceKeysOfAppRow](h.t)(h.st.Q.DeviceKeysOfApp(ctx, sql.NullString{String: app, Valid: true})))
		}
		return n
	}
	key("films")
	key("notes")
	ok[people.Person](t)(h.SetApps(ctx, id, []string{"films"}))
	if n := left(); n != 1 {
		t.Fatal("after a right was taken away", n)
	}
	ok[people.Person](t)(h.SetApps(ctx, id, []string{"films", "notes"}))
	if n := left(); n != 1 {
		t.Fatal("a right given back brings a key back", n)
	}
	if err := h.SignOut(ctx, id); err != nil || left() != 0 {
		t.Fatal("after the sign-out", err, left())
	}
	key("films")
	ok[people.PersonInvitation](t)(h.InviteAgain(ctx, id))
	if n := left(); n != 0 {
		t.Fatal("after a new invitation", n)
	}
}
