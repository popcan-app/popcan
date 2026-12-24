package autofill_test

import (
	"context"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/popcan-app/popcan/internal/autofill"
	"github.com/popcan-app/popcan/internal/vault"
)

func readerRec(id, cert string, r vault.StashReaders) vault.AutofillRecord {
	rec := appRec(id, "com.example", cert, "pw", "ada")
	rec.Readers = r
	return rec
}

func TestAnAgentGetsOnlyWhatIsOpenToIt(t *testing.T) {
	t.Parallel()
	mine := vault.StashReaders{Skills: "never", Agents: "never", MCP: "never"}
	usual := vault.StashReaders{Skills: "bound", Agents: "ask", MCP: "never"}
	all := vault.StashReaders{Skills: "always", Agents: "always", MCP: "always"}
	st := &fakeStash{
		recs:    []vault.AutofillRecord{readerRec("mine", "C1", mine), readerRec("usual", "C1", usual), readerRec("all", "C1", all), readerRec("new", "", all)},
		secrets: map[string]vault.AutofillSecret{"mine": {Password: "p1"}, "usual": {Password: "p2"}, "all": {Password: "p3"}, "new": {Password: "p4"}},
	}
	var by atomic.Pointer[[]vault.StashActor]
	set := func(a ...vault.StashActor) { by.Store(&a) }
	set()
	var hidden atomic.Value
	h := startWith(t, st, autofill.Options{
		Driving: func(_ context.Context, pkg string, _ int) []vault.StashActor {
			if pkg != "com.example" {
				t.Errorf("asked about %q", pkg)
			}
			return *by.Load()
		},
		Hide: func(s vault.AutofillSecret) { hidden.Store(s.Password) },
	})
	offered := func(req string) []string {
		h.query(req, "com.example", []string{"C1"}, "")
		var ids []string
		for _, e := range h.waitOffer(t).Entries {
			ids = append(ids, e.ID)
		}
		return ids
	}
	for i, c := range []struct {
		kind string
		want []string
	}{
		{"agent", []string{"all"}},
		{"mcp", []string{"all"}},
		{"skill", []string{"usual", "all"}},
		{"task", []string{"all"}},
		{"stranger", nil},
	} {
		set(vault.StashActor{Kind: c.kind, Name: "x"})
		if got := offered("q" + string(rune('a'+i))); !slices.Equal(got, c.want) {
			t.Errorf("%s was offered %v, want %v", c.kind, got, c.want)
		}
	}

	set()
	if got := offered("owner"); len(got) != 4 {
		t.Fatalf("the owner was offered %v", got)
	}
	set(vault.StashActor{Kind: "agent", Name: "Helper"})
	h.srv.Emit("autofill.get", map[string]any{"requestId": "owner", "entryId": "mine"})
	if r := h.waitResp(t); r.Password != "" || r.Error != "not_allowed" {
		t.Fatal("an agent took an offer that was made to the owner")
	}

	if got := offered("agent"); !slices.Equal(got, []string{"all"}) {
		t.Fatalf("offered %v", got)
	}
	set()
	h.srv.Emit("autofill.get", map[string]any{"requestId": "agent", "entryId": "all"})
	if r := h.waitResp(t); r.Password != "p3" {
		t.Fatalf("an open entry was not filled: %q", r.Error)
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if !slices.Equal(st.by, []vault.StashActor{{Kind: "agent", Name: "Helper"}}) {
		t.Fatalf("recorded as %+v", st.by)
	}
	if hidden.Load() != "p3" {
		t.Fatal("the filled value was not handed over to be hidden")
	}
}
