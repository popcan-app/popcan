package people_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/people"
	"github.com/popcan-app/popcan/internal/people/peopletest"
)

// gives makes the apps come to accounts as by says.
func (h *house) gives(by map[string]people.Accounts) {
	h.People = people.New(people.Deps{
		Q: h.st.Q, Store: h.st, Secrets: h.stash, Apps: peopletest.Giving{Apps: peopletest.Apps{{ID: "films", Title: "Films", Works: true}}, By: by},
		TTL: h.ttl, Recent: func(context.Context) time.Duration { return 10 * time.Minute }, Now: func() time.Time { return h.at },
	})
}

func (h *house) good(person, app string, at int64) {
	h.t.Helper()
	if _, err := h.st.DB.ExecContext(h.t.Context(), "UPDATE people_logins SET good_at = ? WHERE person = ? AND app = ?", at, person, app); err != nil {
		h.t.Fatal(err)
	}
}

func (h *house) accounts(person string) []people.PersonAccount {
	h.t.Helper()
	all := ok[[]people.Person](h.t)(h.List(h.t.Context()))
	i := slices.IndexFunc(all, func(p people.Person) bool { return p.ID == person })
	return all[i].Accounts
}

func TestWhatAccountSomebodyHasInAnApp(t *testing.T) {
	t.Parallel()
	const none = people.AccountState("")
	asks, makes, off := people.Accounts{Ask: true, On: true}, people.Accounts{Make: true, On: true}, people.Accounts{}
	for what, c := range map[string]struct {
		how  people.Accounts
		good []int64
		shut bool
		want people.AccountState
	}{
		"nothing is known":             {how: off, want: none},
		"the owner gave it":            {how: off, good: []int64{0}, want: people.AccountGiven},
		"the app asks":                 {how: asks, want: people.AccountItself},
		"Popcan makes them":            {how: makes, want: people.AccountItself},
		"neither works now":            {how: people.Accounts{Ask: true}, want: none},
		"may not open it":              {how: asks, shut: true, want: none},
		"joined":                       {how: asks, good: []int64{5}, want: people.AccountJoined},
		"joined, and the app is off":   {how: people.Accounts{Ask: true}, good: []int64{5}, want: people.AccountJoined},
		"not joined":                   {how: asks, good: []int64{0}, want: people.AccountApart},
		"not joined, and nobody is":    {how: people.Accounts{Ask: true}, good: []int64{0}, want: people.AccountGiven},
		"still to be made":             {how: makes, good: []int64{-1}, want: people.AccountItself},
		"the name is somebody else's":  {how: makes, good: []int64{-2}, want: people.AccountTaken},
		"made":                         {how: makes, good: []int64{5}, want: people.AccountItself},
		"made, and no more are":        {how: people.Accounts{Make: true}, good: []int64{5}, want: people.AccountItself},
		"the owner gave one instead":   {how: makes, good: []int64{0}, want: people.AccountGiven},
		"made, and may not open it":    {how: makes, good: []int64{5}, shut: true, want: people.AccountItself},
		"the owner gave it, then shut": {how: off, good: []int64{0}, shut: true, want: people.AccountGiven},
	} {
		h := newHouse(t)
		h.gives(map[string]people.Accounts{"films": c.how})
		open := []string{"films"}
		if c.shut {
			open = nil
		}
		id, other := h.invite("Mara", open...).Person.ID, h.invite("Theo").Person.ID
		for _, at := range c.good {
			if err := h.SetLogin(t.Context(), id, "films", people.PersonLogin{Login: "mara", Password: "x"}); err != nil {
				t.Fatal(err)
			}
			h.good(id, "films", at)
		}
		want := []people.PersonAccount{}
		if c.want != none {
			want = append(want, people.PersonAccount{App: "films", State: c.want})
		}
		if got := h.accounts(id); !slices.Equal(got, want) {
			t.Errorf("%s: %v", what, got)
		}
		if got := h.accounts(other); got == nil || len(got) != 0 {
			t.Errorf("%s: somebody else has %v", what, got)
		}
	}
}

func TestTheSignInOfAnAccountPopcanMadeIsNotForgotten(t *testing.T) {
	t.Parallel()
	h, ctx := newHouse(t), t.Context()
	id := h.invite("Mara", "films").Person.ID
	card := people.PersonLogin{Login: "mara", Password: "x"}
	how := map[string]people.Accounts{"films": {Make: true}}
	h.gives(how)
	if err := h.SetLogin(ctx, id, "films", card); err != nil {
		t.Fatal(err)
	}
	h.good(id, "films", -1)
	h.fails(h.DeleteLogin(ctx, id, "films"), people.ErrMade)
	if _, err := h.Login(ctx, id, "films"); err == nil {
		t.Error("a password of an account that is not there yet was shown")
	}
	if got := ok[[]people.MyApp](t)(h.Apps(ctx, id)); len(got) != 1 || got[0].Login {
		t.Errorf("%+v", got)
	}
	h.good(id, "films", 5)
	h.fails(h.DeleteLogin(ctx, id, "films"), people.ErrMade)
	if got := ok[people.PersonLogin](t)(h.Login(ctx, id, "films")); got != card || h.stash.Len() != 1 {
		t.Errorf("%+v", got)
	}
	how["films"] = people.Accounts{Ask: true, On: true}
	if err := h.DeleteLogin(ctx, id, "films"); err != nil || h.stash.Len() != 0 {
		t.Error("a joined sign-in of the owner's", err)
	}
	how["films"] = people.Accounts{Make: true}
	if err := h.SetLogin(ctx, id, "films", card); err != nil {
		t.Fatal(err)
	}
	if err := h.DeleteLogin(ctx, id, "films"); err != nil {
		t.Error("what the owner gave", err)
	}
}
