package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"testing"

	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

func TestTheOneListShowsATokenWhatTheTwoListsShowIt(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	a, err := Build(ctx, config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	token := func(name string, scopes ...string) (string, string) {
		id, tok, err := a.Auth.CreateAPIToken(ctx, name, scopes)
		if err != nil {
			t.Fatal(err)
		}
		return id, tok
	}
	bothID, both := token("both", "tasks.read", "agent.read", "skills.read")
	_, other := token("other", "tasks.read", "agent.read", "skills.read")
	_, chats := token("chats", "tasks.read", "agent.read")
	_, runs := token("runs", "tasks.read", "skills.read")
	_, neither := token("neither", "tasks.read")
	_, noTasks := token("no tasks", "agent.read", "skills.read")

	q := a.Store.Q
	for i := range 6 {
		n := strconv.Itoa(i)
		if err := q.InsertAgentChat(ctx, db.InsertAgentChatParams{ID: "chat_" + n, Title: "Chat " + n, Source: "chat", CreatedAt: int64(i), UpdatedAt: int64(100 + 2*i)}); err != nil {
			t.Fatal(err)
		}
		caller, kind := "", "owner"
		if i%2 == 0 {
			caller, kind = bothID, "token"
		}
		if err := q.InsertRun(ctx, db.InsertRunParams{ID: "run_" + n, Ref: "a#b", Skill: "a", Function: "b", CallerKind: kind, CallerID: caller, Status: "done", Steps: "[]", Logs: "[]", QueuedAt: int64(101 + 2*i)}); err != nil {
			t.Fatal(err)
		}
	}
	ask := func(tok, path string, into any) int {
		r := httptest.NewRequest(http.MethodGet, "http://localhost"+path, nil)
		r.Header.Set("Authorization", "Bearer "+tok)
		w := httptest.NewRecorder()
		a.Handler().ServeHTTP(w, r)
		if w.Code == http.StatusOK {
			if err := json.Unmarshal(w.Body.Bytes(), into); err != nil {
				t.Fatal(err)
			}
		}
		return w.Code
	}
	type row struct {
		ID string `json:"id"`
	}
	for name, tok := range map[string]string{"both": both, "other": other, "chats": chats, "runs": runs, "neither": neither} {
		var want []string
		for _, path := range []string{"/api/v1/agent/chats", "/api/v1/runs"} {
			var l []row
			ask(tok, path, &l)
			for _, x := range l {
				want = append(want, x.ID)
			}
		}
		var got []string
		next := ""
		for {
			var page struct {
				Items []row  `json:"items"`
				Next  string `json:"next"`
			}
			if code := ask(tok, "/api/v1/tasks-recent?limit=2&before="+next, &page); code != http.StatusOK {
				t.Fatal(name, code)
			}
			for _, x := range page.Items {
				got = append(got, x.ID)
			}
			if next = page.Next; next == "" {
				break
			}
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s sees %v, the two lists show %v", name, got, want)
		}
		if name == "both" && len(got) != 9 {
			t.Errorf("both sees %d", len(got))
		}
	}
	if code := ask(noTasks, "/api/v1/tasks-recent", nil); code != http.StatusForbidden {
		t.Error("without tasks.read:", code)
	}
	if code := ask(both, "/api/v1/tasks-recent?before=nowhere", nil); code != http.StatusUnprocessableEntity {
		t.Error("a wrong place:", code)
	}
}
