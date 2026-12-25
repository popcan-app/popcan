package app

import (
	"encoding/json"
	"io"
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

const readingPage = `import { defineDatabase, kv, s, server } from "popcan/public"
export const meta = { title: "Reading" }
const io = { input: s.object({}), output: s.any(), needs: ["db", "kv"] }
export const db = defineDatabase({ migrations: ["CREATE TABLE notes (id INTEGER PRIMARY KEY, word TEXT)"], tables: { notes: { columns: { id: "int", word: "text" } } } })
export const count = server(io, () => db.tables.notes.count() + db.query("SELECT 1 FROM notes").rows.length)
export const table = server(io, () => { db.tables.notes.insert({ id: 9, word: "x" }); return 1 })
export const exec = server(io, () => db.exec("INSERT INTO notes (word) VALUES ('x')"))
export const batch = server(io, () => db.batch([{ sql: "INSERT INTO notes (word) VALUES ('x')" }]))
export const query = server(io, () => db.query("INSERT INTO notes (word) VALUES ('x') RETURNING id").rows)
export const set = server(io, () => { kv.set("n", 1); return 1 })
export const remove = server(io, () => { kv.delete("n"); return 1 })
export const write = server({ ...io, mutates: true }, () => { kv.set("n", 1); db.exec("INSERT INTO notes (word) VALUES ('x')"); return db.query("INSERT INTO notes (word) VALUES ('y') RETURNING id").rows.length })
`

func TestAFunctionOfAPageWritesOnlyWhenItSaysSo(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	ctx := t.Context()
	if err := e.a.Settings.Set(ctx, "server.pagesOrigin", "https://pages.example"); err != nil {
		t.Fatal(err)
	}
	_, fns, err := e.a.Agents.Skills.Check(ctx, scripthost.Files{"index.ts": readingPage})
	if err != nil {
		t.Fatal(err)
	}
	functions, _ := json.Marshal(fns)
	if err := e.a.Store.Q.PutPublicPage(ctx, db.PutPublicPageParams{Name: "reading", Version: "v1", Title: "Reading", Functions: string(functions), Hosts: "[]", Bookings: "{}", Shared: "[]", Server: readingPage}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.a.published.Preview(ctx, "reading"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.a.published.Publish(ctx, "reading", "v1", true, &publish.SharedLinkInput{Kind: publish.KindReadable, Path: "reading"}); err != nil {
		t.Fatal(err)
	}
	pages := &door{t: t, a: e.a, h: e.a.PagesHandler()}
	for _, c := range []struct {
		fn   string
		code int
		body string
	}{{"count", 200, "0"}, {"table", 500, ""}, {"exec", 500, ""}, {"batch", 500, ""}, {"query", 500, ""}, {"set", 500, ""}, {"remove", 500, ""}, {"count", 200, "0"}, {"write", 200, "1"}, {"count", 200, "4"}} {
		res := pages.ask(http.MethodPost, "https://pages.example/reading/call/"+c.fn, "{}", nil)
		body, _ := io.ReadAll(res.Body)
		if res.StatusCode != c.code || c.body != "" && strings.TrimSpace(string(body)) != c.body {
			t.Errorf("%s: %d %s", c.fn, res.StatusCode, body)
		}
	}
}
