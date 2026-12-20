package pages_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/pages"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/views"
)

func TestOnlyTheOwnersSessionPresses(t *testing.T) {
	e := apitest.New(t)
	now := func() time.Time { return time.Unix(1_800_000_000, 0) }
	f := &fakes{}
	s := pages.New(pages.Deps{Q: e.Store.Q, Views: views.New(views.Deps{Q: e.Store.Q, Now: now}), Skills: noSkills{}, Chats: chats{f}, Now: now})
	s.SetRunner(f)
	pages.Register(e.API, s)
	tree := `{"title":"T","blocks":[{"type":"button","label":"Go","action":"shop#sync"},{"type":"ask","label":"Ask"}]}`
	if err := e.Store.Q.PutRenderedView(t.Context(), db.PutRenderedViewParams{Skill: "shop", Name: "page_a", Kind: "page", Tree: tree, RenderedAt: 1}); err != nil {
		t.Fatal(err)
	}
	e.Start()
	e.Owner()
	p, err := s.Get(t.Context(), "shop", "page_a", "")
	if err != nil {
		t.Fatal(err)
	}
	do := func(what string, i, n int) int {
		body := `{"action":"` + p.Page.Blocks[i].Tap + `","key":"` + strings.Repeat(string(what[0]), 16+n) + `"`
		if what == "ask" {
			body += `,"text":"Which?"`
		}
		c, _ := e.Do(http.MethodPost, "/api/v1/pages/shop/page_a/"+what, body+`}`)
		return c
	}
	for i, what := range []string{"tap", "ask"} {
		if c := do(what, i, 0); c != http.StatusOK {
			t.Fatalf("the owner's %s: %d", what, c)
		}
	}
	for _, mode := range []string{auth.ModeDev, auth.ModeLite} {
		_, tok, _, err := e.Auth.CreateOwnerToken(t.Context(), "agent "+mode, []string{"data.read", "data.write"}, time.Hour, mode)
		if err != nil {
			t.Fatal(err)
		}
		e.Token = tok
		for i, what := range []string{"tap", "ask"} {
			if c := do(what, i, 1); c != http.StatusForbidden {
				t.Errorf("a token's %s: %d", what, c)
			}
		}
		if c, _ := e.Do(http.MethodPut, "/api/v1/views/shop/config", `{"values":{}}`); c == http.StatusOK {
			t.Error("a token changed the settings")
		}
	}
	e.Token = ""
	if c := do("tap", 0, 2); c != http.StatusUnauthorized {
		t.Error(c)
	}
	if len(f.runs) != 1 || len(f.chats) != 1 {
		t.Fatalf("%v %v", f.runs, f.chats)
	}
}

type noSkills struct{}

func (noSkills) Get(context.Context, string) (skills.Skill, error) {
	return skills.Skill{}, skills.ErrNotFound
}
