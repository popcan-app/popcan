package app

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/packs"
)

const (
	packsAt   = "/api/v1/packs"
	memosPack = packsAt + "/community/memos"
)

func TestPacksAreTheOwnersToAdd(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	all := e.fullToken("*")
	var list []packs.Row
	if err := json.Unmarshal([]byte(e.get(e.owner, packsAt)), &list); err != nil || len(list) == 0 {
		t.Fatalf("%+v %v", list, err)
	}
	var card packs.View
	if err := json.Unmarshal([]byte(e.get(e.owner, memosPack)), &card); err != nil || card.CardHash == "" || card.Digest == "" || card.Header.Server == nil {
		t.Fatalf("%+v %v", card, err)
	}
	yes, err := json.Marshal(packs.Yes{Digest: card.Digest, CardHash: card.CardHash})
	if err != nil {
		t.Fatal(err)
	}
	if c, b := e.ask(e.owner, http.MethodPost, memosPack+"/add", string(yes)); c != http.StatusConflict || !strings.Contains(b, "notice") {
		t.Fatal(c, b)
	}
	if c, b := e.ask(all, http.MethodGet, memosPack, ""); c != http.StatusOK {
		t.Fatal(c, b)
	}
	for _, x := range []struct{ method, path, body string }{
		{http.MethodPost, packsAt + "/notice", `{"version":1}`},
		{http.MethodPost, memosPack + "/add", string(yes)},
		{http.MethodPost, memosPack + "/update", string(yes)},
		{http.MethodPost, memosPack + "/step", `{"name":"keys","do":"skip"}`},
		{http.MethodPost, memosPack + "/back", ""},
		{http.MethodPost, memosPack + "/keep", ""},
		{http.MethodPost, memosPack + "/anyway", ""},
		{http.MethodPost, memosPack + "/join", ""},
		{http.MethodDelete, memosPack, ""},
		{http.MethodPost, packsAt + "/sources", `{"address":"https://example.com/a/b"}`},
	} {
		if c, b := e.ask(all, x.method, x.path, x.body); c != http.StatusForbidden {
			t.Errorf("%s %s: %d %s", x.method, x.path, c, b)
		}
	}
	if c, b := e.ask(e.owner, http.MethodPost, packsAt+"/notice", `{"version":1}`); c != http.StatusOK || e.a.Settings.Get(t.Context(), packs.SettingNotice) != "1" {
		t.Fatal(c, b)
	}
	card.CardHash = strings.Repeat("0", len(card.CardHash))
	yes, _ = json.Marshal(packs.Yes{Digest: card.Digest, CardHash: card.CardHash})
	if c, b := e.ask(e.owner, http.MethodPost, memosPack+"/add", string(yes)); c != http.StatusConflict || !strings.Contains(b, "changed") {
		t.Fatal(c, b)
	}
}

func TestAnAgentOffersAPackAndAddsNothing(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	s := e.mcp(e.fullToken("*"))
	res, found := e.call(s, "packs_find", map[string]any{"query": "memos"})
	if text, _ := found["text"].(string); res.IsError || !strings.Contains(text, "community/memos") || !strings.HasSuffix(text, "</from-pack>") {
		t.Fatalf("%v", found)
	}
	if res, got := e.call(s, "packs_offer", map[string]any{"pack": "community/memos"}); res.IsError {
		t.Fatalf("%v", got)
	}
	items, _, err := e.a.Surfaces.Inbox.List(t.Context(), inbox.FilterAll, "", 20)
	if err != nil || !slices.ContainsFunc(items, func(it inbox.InboxItem) bool {
		return strings.Contains(it.Title, "Laptop") && strings.Contains(it.Body, "/apps/packs/community/memos") && strings.Contains(it.Body, "Nothing was added")
	}) {
		t.Fatalf("%+v %v", items, err)
	}
	if rows, err := e.a.Store.Q.PackList(t.Context()); err != nil || len(rows) != 0 {
		t.Fatalf("%+v %v", rows, err)
	}
	if res, _ := e.call(s, "packs_offer", map[string]any{"pack": "community/nothing"}); !res.IsError {
		t.Error("a pack that is not there was offered")
	}
}

func TestEveryPathOfPacksTakesWhatItNames(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	for at, item := range e.a.API.API.OpenAPI().Paths {
		if !strings.HasPrefix(at, packsAt) {
			continue
		}
		for _, op := range []*huma.Operation{item.Get, item.Put, item.Post, item.Delete} {
			if op == nil {
				continue
			}
			n := 0
			for _, p := range op.Parameters {
				if p.In == "path" {
					n++
				}
			}
			if n != strings.Count(at, "{") {
				t.Errorf("%s reads %d parts of %s", op.OperationID, n, at)
			}
		}
	}
}
