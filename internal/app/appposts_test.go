package app

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/appposts"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/msgscan"
	"github.com/popcan-app/popcan/internal/people/peopletest"
	"github.com/popcan-app/popcan/internal/push/pushtest"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/store/db"
)

func postsEnv(t *testing.T) (*signInEnv, *household, *pushtest.Service) {
	t.Helper()
	service, made := pushtest.New(t), &lateService{}
	e := newSignInEnv(t, func(a *App) { a.pushClient, a.serverSide.people = service.Client(), made })
	made.Service = e.a.newPeople(peopletest.Apps{{ID: "notes", Title: "Notes", Works: true}}, nil)
	if err := e.a.Store.Q.ServerAppCreate(t.Context(), db.ServerAppCreateParams{ID: "notes", Title: "Notes", State: "running"}); err != nil {
		t.Fatal(err)
	}
	e.set(serverapps.Setting, "true")
	return e, &household{t: t, a: e.a, h: e.a.Handler(), owner: e.owner}, service
}

func letter(to, subject, secret string) appposts.Post {
	link := "https://notes.example.com/reset-password?token=" + secret
	return appposts.Post{
		App: "notes", Kind: appposts.Mail, To: []string{to}, Title: subject,
		Text: subject + ".\n\nChoose a new password here:\n" + link + "\n\nYour code is 739204.", Links: []msgscan.Anchor{{URL: link}},
	}
}

// walk asks every route that reads, with every id it is given, and gives what each answered.
func (h *household) walk(words string, ids []string, cookies ...string) map[string]string {
	h.t.Helper()
	out := map[string]string{}
	for path, item := range h.a.API.API.OpenAPI().Paths {
		if item.Get == nil {
			continue
		}
		for _, id := range ids {
			at := pathParam.ReplaceAllString(strings.NewReplacer("{app}", "notes", "{package}", "com.example.notes").Replace(strings.TrimPrefix(path, "/api/v1")), id)
			tries := []string{at, at + "?q=" + words + "&query=" + words}
			if path == "/api/v1/inbox" {
				tries = append(tries, at+"?filter=all", at+"?filter=done")
			}
			for _, to := range tries {
				if _, done := out[to]; done {
					continue
				}
				ctx, stop := context.WithTimeout(h.t.Context(), 5*time.Second)
				w := h.askIn(ctx, to, cookies...)
				stop()
				out[to] = fmt.Sprintf("%d %s", w.Code, w.Body)
			}
		}
	}
	return out
}

func TestNobodyElseHearsWhatAMailSays(t *testing.T) {
	t.Parallel()
	e, h, service := postsEnv(t)
	ctx := t.Context()
	browser, device := e.pushTo(service)
	if code, body := e.send(e.owner, http.MethodPatch, "/api/v1/push/devices/"+device.ID, `{"words":true}`); code != http.StatusNoContent {
		t.Fatal(code, body)
	}
	e.set("notify.apps", "inbox")
	e.set("agents.read", "all")
	_, anna, _ := h.join("Anna", `["notes"]`)
	ben, his, _ := h.join("Ben", `["notes"]`)
	h.want(h.asOwner(http.MethodPatch, "/people/"+ben, `{"name":"Ben","email":"ben@example.com"}`), http.StatusOK, nil)
	h.want(h.asOwner(http.MethodPatch, "/server-apps/notes/messages", `{"place":"phone","people":["","`+ben+`"]}`), http.StatusOK, nil)

	for _, p := range []appposts.Post{
		letter("ben@example.com", "Zanzibar waits for Ben", "secretofben"),
		letter("martin@example.com", "Quokka waits for Martin", "secretofmartin"),
		letter(appposts.OwnerMail, "Walrus waits for you", "secretofowner"),
	} {
		if err := e.a.posts.Take(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	foreign := []string{"zanzibar", "quokka", "secretofben", "secretofmartin"}
	clean := func(where, said string, more ...string) {
		t.Helper()
		low := strings.ToLower(said)
		for _, w := range append(slices.Clone(foreign), more...) {
			if strings.Contains(low, w) {
				t.Errorf("%s tells %q: %.600s", where, w, said)
			}
		}
	}

	var list appposts.AppPostList
	h.want(h.asOwner(http.MethodGet, "/app-posts", ""), http.StatusOK, &list)
	var bens, strangers string
	ids := []string{"1", ben}
	for _, p := range list.Items {
		ids = append(ids, p.ID)
		switch p.For.Who {
		case appposts.Person:
			bens = p.ID
		case appposts.Nobodys:
			strangers = p.ID
		}
	}
	rows, _, err := e.a.Surfaces.Inbox.List(ctx, inbox.FilterAll, "", 50)
	if err != nil || len(list.Items) != 3 || bens == "" || strangers == "" {
		t.Fatalf("%+v %v", list, err)
	}
	for _, r := range rows {
		ids = append(ids, r.ID)
	}

	for _, word := range []string{"Zanz", "secretof", "martin@example.com"} {
		asked := h.walk(word, ids, api.SessionCookie, h.owner)
		if len(asked) < 600 || !slices.ContainsFunc(slices.Collect(maps.Values(asked)), func(s string) bool { return strings.Contains(s, "Walrus") }) || !slices.ContainsFunc(slices.Collect(maps.Values(asked)), func(s string) bool { return strings.Contains(s, "secretofowner") }) {
			t.Fatalf("%d asked, and the mail of the owner is not found", len(asked))
		}
		for to, said := range asked {
			clean("the owner at "+to, said)
		}
		for to, said := range h.walk(word, ids, api.MemberCookie, anna) {
			clean("Anna at "+to, said, "walrus", "secretofowner", "739204", "martin@example.com\"")
		}
	}

	_, token := e.lite("Dev", "*")
	answered := 0
	for to, said := range h.walk("Zanz", ids, "Bearer", token) {
		if strings.HasPrefix(said, "200") {
			answered++
		}
		clean("an agent at "+to, said, "secretofowner", "739204", "martin@example.com")
	}
	if answered < 5 {
		t.Errorf("an agent got only %d answers", answered)
	}
	s := e.mcp(token)
	tools, err := s.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	asked := 0
	for _, tool := range tools.Tools {
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			continue
		}
		for _, args := range []string{`{}`, `{"filter":"all"}`, `{"query":"Zanz"}`, `{"q":"Zanz"}`, `{"id":"` + bens + `"}`, `{"id":"` + strangers + `"}`, `{"id":"` + rows[0].ID + `"}`} {
			in, stop := context.WithTimeout(ctx, 5*time.Second)
			res, err := s.CallTool(in, &sdk.CallToolParams{Name: tool.Name, Arguments: json.RawMessage(args)})
			stop()
			if err != nil {
				continue
			}
			asked++
			clean("the tool "+tool.Name+" "+args, string(mustJSON(res)), "secretofowner", "739204", "martin@example.com")
		}
	}
	if asked < 20 {
		t.Errorf("only %d tools answered", asked)
	}

	waitPush(t, service, browser)
	if err := e.a.posts.Take(ctx, letter("ben@example.com", "Zanzibar once more", "secretofben2")); err != nil {
		t.Fatal(err)
	}
	if err := e.a.posts.Take(ctx, letter("mia@example.com", "Quokka for Mia", "secretofmartin2")); err != nil {
		t.Fatal(err)
	}
	if _, err := e.a.Surfaces.Inbox.Post(ctx, inbox.Message{Kind: inbox.KindMessage, Sender: "Phone", Title: "Missed call", Body: "Mira Okafor", Push: inbox.PushCall}); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(10 * time.Second); ; {
		n := waitPush(t, service, browser)
		clean("a notice", fmt.Sprintf("%+v", n), "secretofowner", "739204", "walrus")
		if strings.Contains(n.Text, "Mira") || time.Now().After(end) {
			break
		}
	}

	for _, who := range []string{anna, his} {
		for _, id := range []string{strangers, bens, "nothing"} {
			want := http.StatusNotFound
			if who == his && id == bens {
				want = http.StatusOK
			}
			h.want(h.ask(http.MethodGet, "/me/messages/"+id, "", api.MemberCookie, who), want, nil)
			h.want(h.ask(http.MethodPost, "/app-posts/"+id+"/show", "", api.MemberCookie, who), http.StatusUnauthorized, nil)
		}
		h.want(h.ask(http.MethodPost, "/me/messages/"+strangers+"/read", "", api.MemberCookie, who), http.StatusNotFound, nil)
		h.want(h.ask(http.MethodDelete, "/me/messages/"+strangers, "", api.MemberCookie, who), http.StatusNotFound, nil)
	}
	if code, body := e.send(token, http.MethodPost, "/api/v1/app-posts/"+bens+"/show", ""); code != http.StatusForbidden {
		t.Errorf("an agent is shown a mail: %d %s", code, body)
	}
	var mine appposts.AppPost
	h.want(h.ask(http.MethodGet, "/me/messages/"+bens, "", api.MemberCookie, his), http.StatusOK, &mine)
	if mine.Title != "Zanzibar waits for Ben" || mine.Link == nil || !strings.Contains(mine.Link.URL, "secretofben") || mine.Shown != 0 {
		t.Errorf("%+v", mine)
	}

	var shown appposts.AppPost
	h.want(h.asOwner(http.MethodPost, "/app-posts/"+bens+"/show", ""), http.StatusOK, &shown)
	if shown.Title != "Zanzibar waits for Ben" || shown.Link == nil {
		t.Errorf("%+v", shown)
	}
	h.want(h.ask(http.MethodGet, "/me/messages/"+bens, "", api.MemberCookie, his), http.StatusOK, &mine)
	if mine.Shown == 0 {
		t.Error("Ben does not see that the owner looked")
	}
	history := h.asOwner(http.MethodGet, "/audit", "").Body.String()
	if !strings.Contains(history, "app-posts-show") || !strings.Contains(history, bens) {
		t.Errorf("the history does not say that the owner looked: %s", history)
	}
	clean("the history", history)
	for to, said := range h.walk("Zanz", ids, api.SessionCookie, h.owner) {
		clean("after a look the owner at "+to, said)
	}
	clean("the log", e.log.String(), "walrus", "secretofowner", "739204")
}
