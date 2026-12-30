package tickets

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/popcan-app/contracts/bundle"
	"github.com/popcan-app/contracts/contractstest"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/link"
	"github.com/popcan-app/popcan/internal/link/portal"
	"github.com/popcan-app/popcan/internal/secrets/memory"
)

func TestTheRoutes(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.publish(func(b *bundle.Bundle) {
		b.Help.Articles[0].Texts["en"] = bundle.ArticleText{Title: "<img src=x>", Body: "https://example.com/\n<script>alert(1)</script>"}
	})
	e := apitest.New(t)
	keeper := link.NewKeeper(e.Store.Q, memory.New(), nil, w.c.now)
	l := link.New(link.Options{
		Q: e.Store.Q, Root: contractstest.Public(contractstest.RootKey()), Fetch: portal.New(w.c.now), Identity: keeper, Now: w.c.now,
		Switches: func(context.Context) link.Switches { return link.Switches{Enabled: true, Portal: w.url} },
	})
	svc := New(Options{Store: e.Store, Link: l.Tickets(), Version: "1.2.3", Now: w.c.now, Checks: func(_ context.Context, topic string) []TicketFinding {
		if topic != bundle.TopicPhone {
			return nil
		}
		return []TicketFinding{{ID: "memory", Result: "warn", Detail: "little"}}
	}})
	Register(e.API, svc)
	e.Start()
	e.Owner()
	must(t, l.Refresh(t.Context()))

	ask := func(want int, method, path, body string, parts ...string) string {
		t.Helper()
		code, got := e.Do(method, "/api/v1/tickets"+path, body)
		if code != want {
			t.Fatalf("%s %s: %d %s", method, path, code, got)
		}
		for _, p := range parts {
			if !strings.Contains(got, p) {
				t.Fatalf("%s %s: no %s in %s", method, path, p, got)
			}
		}
		return got
	}
	ask(http.StatusOK, http.MethodGet, "", "", `"link":"no-id"`, `"why":"no-id"`)
	ask(http.StatusConflict, http.MethodPost, "", `{"topic":"phone","text":"Hi"}`, `"code":"no-id"`)
	_, _, err := keeper.Create(t.Context(), false)
	must(t, err)
	ask(http.StatusOK, http.MethodGet, "?locale=de", "", `"link":"on"`, `"shown":true`, `"mayWrite":true`, `"text":8000`, `"title":"<img src=x>"`)
	ask(http.StatusNoContent, http.MethodPut, "/draft", `{"topic":"phone","text":"Hal"}`)
	ask(http.StatusOK, http.MethodGet, "", "", `"draft":{`, `"text":"Hal"`)
	got := ask(http.StatusOK, http.MethodPost, "", `{"topic":"phone","text":"Hi","about":{"version":"1.2.3","checks":[{"id":"memory","result":"ok"}]}}`, `"state":"sending"`, `"status":"on-its-way"`)
	ticket := regexp.MustCompile(`"ticket":"([a-z2-7]{26})"`).FindStringSubmatch(got)[1]
	ask(http.StatusOK, http.MethodPost, "/"+ticket+"/messages", `{"text":"More"}`, `"text":"More"`)
	ask(http.StatusUnprocessableEntity, http.MethodPost, "/"+ticket+"/messages", `{"text":"\u200b"}`, `"code":"empty"`)
	ask(http.StatusUnprocessableEntity, http.MethodPost, "", `{"topic":"phone","text":"`+strings.Repeat("a", 8001)+`"}`, `"code":"too-long"`)
	ask(http.StatusUnprocessableEntity, http.MethodPost, "", `{"topic":"weather","text":"Hi"}`)
	ask(http.StatusOK, http.MethodPost, "/"+ticket+"/close", "", `"closing":true`)
	ask(http.StatusOK, http.MethodGet, "/checks?topic=calls", "", `"checks":[]`)
	ask(http.StatusOK, http.MethodGet, "/checks?topic=phone", "", `{"id":"memory","result":"warn","detail":"little"}`)
	ask(http.StatusUnprocessableEntity, http.MethodGet, "/checks?topic=weather", "")
	ask(http.StatusNoContent, http.MethodDelete, "/"+ticket, "")
	ask(http.StatusOK, http.MethodGet, "/"+ticket, "", `"state":"deleted"`, `"entries":[]`)
	ask(http.StatusNotFound, http.MethodGet, "/"+strings.Repeat("a", 26), "")

	_, e.Token, err = e.Auth.CreateAPIToken(t.Context(), "all", []string{"*"})
	must(t, err)
	for _, r := range [][2]string{
		{http.MethodGet, ""},
		{http.MethodGet, "/" + ticket},
		{http.MethodGet, "/checks?topic=phone"},
		{http.MethodPut, "/draft"},
		{http.MethodPost, ""},
		{http.MethodPost, "/" + ticket + "/messages"},
		{http.MethodPost, "/" + ticket + "/close"},
		{http.MethodDelete, "/" + ticket},
	} {
		ask(http.StatusForbidden, r[0], r[1], `{"topic":"phone","text":"Hi"}`)
	}
}
