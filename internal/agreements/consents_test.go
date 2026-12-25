package agreements

import (
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/store"

	"github.com/popcan-app/popcan/internal/api/apitest"
)

func pendingConsents(t *testing.T, s *Service) (out []ConsentID) {
	t.Helper()
	list, err := s.Agreed(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range list {
		if a.Pending() {
			out = append(out, a.ID)
		}
	}
	return out
}

func TestAConsentHoldsForItsVersion(t *testing.T) {
	t.Parallel()
	e := setup(t, nil)
	ctx := t.Context()
	if got := pendingConsents(t, e.s); len(got) != 2 {
		t.Fatal(got)
	}
	if err := e.s.Decide(ctx, "owner", nil, Consent{ID: Stash, Version: 2}); !errors.Is(err, ErrVersion) {
		t.Fatal(err)
	}
	if err := e.s.Decide(ctx, "owner", []Choice{{Service: Store}}, Consent{ID: "other", Version: 1}); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if list, _ := e.s.Standings(ctx); list[1].Decided {
		t.Fatal("half of a refused answer is kept")
	}
	for range 2 {
		if err := e.s.Decide(ctx, "owner", nil, Consent{ID: Stash, Version: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if got := pendingConsents(t, e.s); len(got) != 1 || got[0] != Apps {
		t.Fatal(got)
	}
	raised := New(Options{Store: e.st, Consents: []ConsentText{{ID: Stash, Version: 2, Text: "stashV2"}}})
	list, err := raised.Agreed(ctx)
	if err != nil || len(list) != 1 || !list[0].Pending() || list[0].AcceptedV != 1 || list[0].AcceptedAt != e.now.Unix() {
		t.Fatalf("a changed text: %+v %v", list, err)
	}
}

func TestConsentsOutliveARestore(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	file := filepath.Join(dir, "kept")
	st, err := store.Open(t.Context(), filepath.Join(dir, "old.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := New(Options{Store: st}).Decide(t.Context(), "owner", nil, Consent{ID: Stash, Version: 1}); err != nil {
		t.Fatal(err)
	}
	_ = st.Close()
	if err := SaveAnswers(t.Context(), filepath.Join(dir, "old.db"), file); err != nil {
		t.Fatal(err)
	}
	e := setup(t, nil)
	if err := e.s.KeepSaved(t.Context(), file); err != nil {
		t.Fatal(err)
	}
	if got := pendingConsents(t, e.s); len(got) != 1 || got[0] != Apps {
		t.Fatal(got)
	}
}

func TestConsentsAreTheOwnersWord(t *testing.T) {
	t.Parallel()
	a := apitest.New(t)
	e := setup(t, a.Store)
	Register(a.API, e.k)
	a.Start()
	if c, _ := a.Do(http.MethodPost, "/api/v1/agreements", `{"consents":[{"id":"stash","version":1}]}`); c != http.StatusUnauthorized {
		t.Fatal(c)
	}
	a.Owner()
	if c, b := a.Do(http.MethodPost, "/api/v1/agreements", `{}`); c != http.StatusUnprocessableEntity {
		t.Fatal(c, b)
	}
	c, b := a.Do(http.MethodPost, "/api/v1/agreements", `{"consents":[{"id":"stash","version":1}]}`)
	if c != http.StatusOK || !strings.Contains(b, `"id":"stash","version":1,"text":"stashV1","pending":false,"acceptedVersion":1,"acceptedAt":`) || !strings.Contains(b, `"id":"apps","version":1,"text":"appsV1","pending":true`) {
		t.Fatal(c, b)
	}
}
