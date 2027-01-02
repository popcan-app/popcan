package opened_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/opened"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/storetest"
)

const (
	shop  = "com.example.shop"
	notes = "com.example.notes"
)

type env struct {
	*opened.Service
	t    *testing.T
	st   *store.Store
	soon map[string]bool
}

func setup(t *testing.T) *env {
	t.Helper()
	st, err := store.Open(t.Context(), storetest.File(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	e := &env{t: t, st: st, soon: map[string]bool{}}
	e.again()
	return e
}

// again is the service after a restart of the server.
func (e *env) again() {
	e.t.Helper()
	s, err := opened.New(e.t.Context(), opened.Options{
		Q: e.st.Q, Now: time.Now, Skip: func(app string) bool { return app == "app.popcan.device" },
		Soon: func(context.Context) func(app, chain string) bool {
			return func(app, chain string) bool { return e.soon[app] || e.soon[chain] }
		},
	})
	if err != nil {
		e.t.Fatal(err)
	}
	e.Service = s
}

func (e *env) begin(chain string, display int, open ...string) {
	e.t.Helper()
	e.Begin(e.t.Context(), chain, "", display, false, func() ([]opened.Shown, error) {
		var out []opened.Shown
		for _, a := range open {
			out = append(out, opened.Shown{App: a})
		}
		return out, nil
	})
}

func (e *env) due(want ...string) {
	e.t.Helper()
	if got := e.Due(e.t.Context()); !slices.Equal(got, want) {
		e.t.Fatalf("due %v, want %v", got, want)
	}
}

func TestOnlyWhatAChainOpenedIsDueAndOnlyAfterIt(t *testing.T) {
	t.Parallel()
	for name, restart := range map[string]bool{"at once": false, "over restarts": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := setup(t)
			ctx := t.Context()
			step := func() {
				if restart {
					e.again()
				}
			}
			e.begin("task:a", 3, notes)
			step()
			for _, app := range []string{shop, notes, "app.popcan.device"} {
				e.Launching(ctx, "task:a", app)
			}
			step()
			e.due()
			e.Over(ctx, "task:a", []opened.Shown{{App: "com.example.link", Display: 3}, {App: "com.example.other", Display: 0}, {App: notes, Display: 3}})
			step()
			e.due("com.example.link", shop)
			if len(e.Going()) != 0 {
				t.Fatal("still going")
			}
			e.Closed(ctx, shop)
			step()
			e.due("com.example.link")
		})
	}
}

func TestAChainThatCouldNotLookClosesNothing(t *testing.T) {
	t.Parallel()
	e := setup(t)
	e.Begin(t.Context(), "task:a", "", 0, false, func() ([]opened.Shown, error) { return nil, errors.New("gone") })
	e.again()
	e.Launching(t.Context(), "task:a", shop)
	e.Over(t.Context(), "task:a", nil)
	e.due()
}

func TestWhatRestsIsTakenByTheNextChain(t *testing.T) {
	t.Parallel()
	e := setup(t)
	ctx := t.Context()
	e.begin("task:a", 0)
	e.Launching(ctx, "task:a", shop)
	e.Over(ctx, "task:a", nil)
	e.soon["task:a"] = true
	e.due()
	e.begin("task:b", 0, shop)
	e.Launching(ctx, "task:b", shop)
	delete(e.soon, "task:a")
	e.due()
	e.Over(ctx, "task:b", nil)
	e.due(shop)
	e.soon[shop] = true
	e.due()
}

func TestAnAppOfTwoChainsGoesWithItsFirst(t *testing.T) {
	t.Parallel()
	e := setup(t)
	ctx := t.Context()
	e.begin("task:a", 0)
	e.Launching(ctx, "task:a", shop)
	e.begin("task:b", 1)
	e.Launching(ctx, "task:b", shop)
	e.Over(ctx, "task:b", nil)
	e.due()
	e.Over(ctx, "task:a", nil)
	e.due(shop)
}

func TestTheOwnersUseKeepsAnApp(t *testing.T) {
	t.Parallel()
	e := setup(t)
	ctx := t.Context()
	e.begin("task:a", 0)
	e.Launching(ctx, "task:a", shop)
	e.Touched(ctx, shop, 0)
	e.Launching(ctx, "task:a", notes)
	e.OwnerHas(ctx, notes)
	e.Launching(ctx, "task:a", notes)
	e.Owner(ctx)
	e.again()
	e.begin("task:a", 0)
	e.Over(ctx, "task:a", []opened.Shown{{App: "com.example.theirs", Display: 0}})
	e.due(shop)
	e.Touched(ctx, shop, 0)
	e.due()
}

func TestLeaveForgetsTheApps(t *testing.T) {
	t.Parallel()
	e := setup(t)
	ctx := t.Context()
	e.begin("task:a", 0)
	e.Launching(ctx, "task:a", shop)
	if got := e.Leave(ctx, "task:a"); !slices.Equal(got, []string{shop}) {
		t.Fatal(got)
	}
	e.again()
	if e.Any() || e.Goes("task:a") {
		t.Fatal("remembered")
	}
}

func TestIdleTwiceInARow(t *testing.T) {
	t.Parallel()
	e := setup(t)
	e.begin("task:a", 0)
	for i, c := range []struct{ idle, over bool }{{true, false}, {false, false}, {true, false}, {true, true}} {
		if got := e.Idle("task:a", c.idle); got != c.over {
			t.Fatalf("look %d: %v", i, got)
		}
	}
	e.Idle("task:a", true)
	e.begin("task:a", 0)
	if e.Idle("task:a", true) || e.Idle("task:unknown", true) {
		t.Fatal("over right after it got the phone again")
	}
}

func TestWhatTheOwnerOpensWhileAChainGoesStays(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		before, after int
		opened        bool
		want          []string
	}{
		"before the chain opens it, on the main screen":        {before: 0, after: -1, opened: true},
		"help on the display of the chain":                     {before: -1, after: 3, opened: true, want: []string{shop}},
		"the chain's app on the main screen":                   {before: -1, after: 0, opened: true},
		"what the chain reached through a link on its display": {before: 3, after: -1, want: []string{shop}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := setup(t)
			ctx := t.Context()
			e.begin("task:a", 3)
			if c.before >= 0 {
				e.Touched(ctx, shop, c.before)
				e.again()
			}
			if c.opened {
				e.Launching(ctx, "task:a", shop)
			}
			if c.after >= 0 {
				e.Touched(ctx, shop, c.after)
			}
			e.Over(ctx, "task:a", []opened.Shown{{App: shop, Display: 3}})
			e.due(c.want...)
		})
	}
}

func TestAnAppOfTwoChainsStaysUntilBothAreOver(t *testing.T) {
	t.Parallel()
	e := setup(t)
	ctx := t.Context()
	for i, name := range []string{"task:a", "task:b", "task:c"} {
		e.begin(name, i+1)
		e.Launching(ctx, name, shop)
	}
	for _, name := range []string{"task:a", "task:b"} {
		e.again()
		e.Over(ctx, name, nil)
		e.due()
	}
	e.again()
	e.Over(ctx, "task:c", nil)
	e.due(shop)
}

func TestAnAppLeftOpenIsNoOtherChains(t *testing.T) {
	t.Parallel()
	for name, first := range map[string]string{"it opened the app": "task:radio", "it opened the app second": "task:other"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := setup(t)
			ctx := t.Context()
			second := map[string]string{"task:radio": "task:other", "task:other": "task:radio"}[first]
			e.begin(first, 1)
			e.Launching(ctx, first, shop)
			e.begin(second, 2)
			if second == "task:radio" {
				e.Launching(ctx, second, shop)
			}
			if got := e.Leave(ctx, "task:radio"); !slices.Equal(got, []string{shop}) {
				t.Fatal(got)
			}
			e.again()
			e.Launching(ctx, "task:other", shop)
			e.Over(ctx, "task:other", []opened.Shown{{App: shop, Display: 2}})
			e.due()
		})
	}
}

func TestAChainLooksAgainBeforeItOpensAnApp(t *testing.T) {
	t.Parallel()
	e := setup(t)
	ctx := t.Context()
	blind := func() ([]opened.Shown, error) { return nil, errors.New("gone") }
	e.Begin(ctx, "task:a", "", 0, false, blind)
	e.Know(ctx, "task:a", blind)
	e.Know(ctx, "task:a", func() ([]opened.Shown, error) { return []opened.Shown{{App: notes}}, nil })
	e.Know(ctx, "task:a", func() ([]opened.Shown, error) { t.Error("looked a third time"); return nil, nil })
	e.again()
	e.Launching(ctx, "task:a", notes)
	e.Launching(ctx, "task:a", shop)
	e.Over(ctx, "task:a", nil)
	e.due(shop)
}
