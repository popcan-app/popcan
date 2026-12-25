package app

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/publish"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/sendlimits"
	"github.com/popcan-app/popcan/internal/store/db"
)

const kitPage = `import { ai, kv, notify, s, server, sms } from "popcan/public"
export const meta = { title: "Kit" }
const io = { input: s.object({}), output: s.any() }
export const count = server({ ...io, needs: ["kv"], mutates: true }, () => { kv.set("n", Number(kv.get("n") ?? 0) + 1); return kv.get("n") })
export const tell = server({ ...io, needs: ["notify"] }, () => { notify.send("Hello", "from a visitor"); return true })
export const text = server({ ...io, needs: ["sms.send"] }, () => sms.send({ to: "+15550142", text: "Hi" }).status)
export const think = server({ ...io, needs: ["ai"] }, () => ai.text({ prompt: "Hi" }))
export const sneak = server({ ...io }, () => kv.get("n"))
`

func TestAPageUsesWhatPopcanPublicOffers(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	ctx := t.Context()
	if err := e.a.Settings.Set(ctx, "server.pagesOrigin", "https://pages.example"); err != nil {
		t.Fatal(err)
	}
	_, fns, err := e.a.Agents.Skills.Check(ctx, scripthost.Files{"index.ts": kitPage})
	if err != nil {
		t.Fatal(err)
	}
	functions, _ := json.Marshal(fns)
	if err := e.a.Store.Q.PutPublicPage(ctx, db.PutPublicPageParams{Name: "kit", Version: "v1", Title: "Kit", Functions: string(functions), Hosts: "[]", Bookings: "{}", Shared: "[]", Server: kitPage}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.a.published.Preview(ctx, "kit"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.a.published.Publish(ctx, "kit", "v1", true, &publish.SharedLinkInput{Kind: publish.KindReadable, Path: "kit"}); err != nil {
		t.Fatal(err)
	}
	pages := &door{t: t, a: e.a, h: e.a.PagesHandler()}
	for _, c := range []struct {
		fn   string
		code int
	}{{"count", http.StatusOK}, {"count", http.StatusOK}, {"tell", http.StatusOK}, {"text", http.StatusOK}, {"think", http.StatusInternalServerError}, {"sneak", http.StatusInternalServerError}} {
		if code := pages.ask(http.MethodPost, "https://pages.example/kit/call/"+c.fn, "{}", nil).StatusCode; code != c.code {
			t.Errorf("%s: %d", c.fn, code)
		}
	}
	if n := e.used(sendlimits.SMS, "page:kit"); n != 1 {
		t.Errorf("%d messages count", n)
	}
	items, _, err := e.a.Surfaces.Inbox.List(ctx, inbox.FilterAll, "", 50)
	if err != nil {
		t.Fatal(err)
	}
	told := 0
	for _, it := range items {
		if strings.Contains(it.Body, "from a visitor") {
			told++
		}
	}
	if told != 1 {
		t.Errorf("%d notices", told)
	}
}
