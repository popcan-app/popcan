package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/mailbox/mailboxtest"
	"github.com/popcan-app/popcan/internal/npmget"
	"github.com/popcan-app/popcan/internal/publicpage"
	"github.com/popcan-app/popcan/internal/publish"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/workspace"
)

// partsPage uses every part the guide offers to a server function, each in a function of its own.
const partsPage = `import { ai, bookings, defineDatabase, kv, mail, notify, s, server, sms } from "popcan/public"

export const meta = { title: "Parts", hosts: ["api.example.com"] }

const nothing = s.object({})
const calls = bookings({ zone: "Europe/Berlin", days: ["mon", "tue", "wed", "thu", "fri", "sat", "sun"], from: "09:00", to: "17:00", minutes: 60 })

export const db = defineDatabase({
  migrations: ["CREATE TABLE notes (id INTEGER PRIMARY KEY, word TEXT NOT NULL)"],
  tables: { notes: { columns: { id: "int", word: "text" } } },
})

export const keep = server({ input: s.object({ word: s.string({ maxLength: 20 }) }), output: s.integer(), needs: ["db"], mutates: true }, ({ word }) => {
  db.tables.notes.insert({ word })
  return db.tables.notes.count()
})
export const count = server({ input: nothing, output: s.integer(), needs: ["kv"], mutates: true }, () => {
  kv.set("n", ((kv.get("n") as number | null) ?? 0) + 1)
  return kv.get("n") as number
})
export const think = server({ input: nothing, output: s.string(), needs: ["ai"] }, () => ai.text({ prompt: "Say hello" }))
export const write = server({ input: nothing, output: s.string(), needs: ["mail.send"] }, () => mail.send({ to: "owner@example.net", subject: "Hi", text: "From a page" }).status)
export const text = server({ input: nothing, output: s.string(), needs: ["sms.send"] }, () => sms.send({ to: "+15550142", text: "From a page" }).status)
export const tell = server({ input: nothing, output: s.integer(), needs: ["notify"] }, () => {
  notify.send("A visitor", "came by")
  return 1
})
export const load = server({ input: s.object({ path: s.string({ maxLength: 40 }) }), output: s.object({ status: s.integer(), n: s.integer() }), needs: ["net"] }, async ({ path }) => {
  const res = await fetch("https://api.example.com/" + path, { method: "POST", headers: { "x-page": "parts" }, body: "ask" })
  return { status: res.status, n: ((await res.json()) as { n: number }).n }
})
export const stray = server({ input: nothing, output: s.integer(), needs: ["net"] }, async () => (await fetch("https://" + ["other", "example", "com"].join("."))).status)
export const free = server({ input: nothing, output: s.array(s.integer()), needs: ["calendar.free"] }, () => calls.free())
export const book = server(
  {
    input: s.object({ start: s.integer(), name: s.string({ maxLength: 80 }) }),
    output: s.object({ status: s.enum(["booked", "requested", "taken"]), link: s.optional(s.string()) }),
    needs: ["calendar.book"],
    mutates: true,
  },
  (input) => calls.book(input),
)

export default function Page() {
  return <button onClick={() => void count({})}>Go</button>
}
`

// reactHere is React from node_modules in place of the registry's.
type reactHere struct{}

func (reactHere) Tree(context.Context, npmget.Pins) (npmget.Tree, error) {
	root := filepath.Join("..", "..", "node_modules")
	out := npmget.Tree{Files: map[string][]byte{}, Licences: map[string]string{"react@1.0.0": "MIT License"}}
	for _, name := range []string{"react", "react-dom", "scheduler"} {
		err := filepath.WalkDir(filepath.Join(root, name), func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || filepath.Ext(p) != ".js" && filepath.Ext(p) != ".json" {
				return err
			}
			b, err := os.ReadFile(p)
			rel, rerr := filepath.Rel(root, p)
			out.Files["node_modules/"+filepath.ToSlash(rel)] = b
			return errors.Join(err, rerr)
		})
		if err != nil {
			return out, err
		}
	}
	return out, nil
}

// buildsPages lets the app build the pages of its workspace without a registry.
func buildsPages(t *testing.T, a *App) {
	t.Helper()
	if _, err := os.Stat(filepath.Join("..", "..", "node_modules", "react-dom", "package.json")); err != nil {
		t.Skip("no React in node_modules")
	}
	builder, ok := runnertest.New(t).(publicpage.Builder)
	if !ok {
		t.Fatal("the test engine builds no pages")
	}
	waitSkills(t, a)
	a.Agents.Skills.SetPrograms(workspace.PublicPage, publicpage.New(publicpage.Options{Q: a.Store.Q, Builder: builder, Packages: reactHere{}, Skills: a.Agents.Skills}))
	if err := a.Settings.Set(t.Context(), "server.pagesOrigin", "https://pages.example"); err != nil {
		t.Fatal(err)
	}
}

// publishFile takes a page from its file to a link everybody can open.
func publishFile(t *testing.T, a *App, name, source string) {
	t.Helper()
	ctx, sk, owner := t.Context(), a.Agents.Skills, skills.Caller{Kind: "owner"}
	ed, err := sk.EditWorkspace(ctx, owner, "Owner", []skills.FileChange{{Path: "public/" + name + "/index.tsx", Content: &source}}, false, "Add a page")
	if err != nil || slices.ContainsFunc(ed.Problems, func(p skills.CodeProblem) bool { return p.Severity == scripthost.SeverityError }) {
		t.Fatalf("%+v %v", ed.Problems, err)
	}
	if res, err := sk.ApplyWorkspace(ctx, owner, "Owner", ""); err != nil || !res.Applied {
		t.Fatalf("%+v %v", res, err)
	}
	list, err := a.published.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(list.Pages, func(p publish.SharedPage) bool { return p.Name == name })
	if i < 0 {
		t.Fatalf("no page %s: %+v", name, list)
	}
	lookAt(t, a, name)
	if _, err := a.published.Publish(ctx, name, list.Pages[i].Version, true, nil, &publish.SharedLinkInput{Kind: publish.KindReadable, Path: name}); err != nil {
		t.Fatal(err)
	}
}

func callPart(t *testing.T, a *App, page, fn, body string, out any) (int, string) {
	t.Helper()
	res := (&door{t: t, a: a, h: a.PagesHandler()}).ask(http.MethodPost, "https://pages.example/"+page+"/call/"+fn, body, map[string]string{"Origin": "https://pages.example"})
	b, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if out != nil && json.Unmarshal(b, out) != nil {
		t.Fatalf("%s: %d %s", fn, res.StatusCode, b)
	}
	return res.StatusCode, string(b)
}

func lastVisitorRun(t *testing.T, a *App) runs.SkillRun {
	t.Helper()
	l, err := a.Agents.VisitorRuns.List(t.Context(), "", "", 1)
	if err != nil || len(l) != 1 {
		t.Fatalf("%+v %v", l, err)
	}
	return l[0]
}

func TestEveryPartOfTheGuideWorksFromThePagesFileToTheCall(t *testing.T) {
	t.Parallel()
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.Method != http.MethodPost || r.URL.Path != "/v1/n" || r.Header.Get("X-Page") != "parts" || string(b) != "ask" {
			http.Error(w, "{}", http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"n":7}`)
	}))
	t.Cleanup(site.Close)
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"Hello"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`)
	}))
	t.Cleanup(model.Close)
	e := newSendEnv(t, func(a *App) {
		a.skillFetch = func(ctx context.Context, req fetch.Request) (fetch.Response, error) {
			at, ok := strings.CutPrefix(req.URL, "https://api.example.com")
			if !ok {
				t.Errorf("the page reached %s", req.URL)
			}
			r, err := http.NewRequestWithContext(ctx, req.Method, site.URL+at, strings.NewReader(req.Body))
			if err != nil {
				return fetch.Response{}, err
			}
			for k, v := range req.Headers {
				r.Header.Set(k, v)
			}
			res, err := http.DefaultClient.Do(r)
			if err != nil {
				return fetch.Response{}, err
			}
			defer func() { _ = res.Body.Close() }()
			b, err := io.ReadAll(res.Body)
			return fetch.Response{Status: res.StatusCode, URL: req.URL, Body: string(b)}, err
		}
	})
	ctx := t.Context()
	srv, box := mailboxtest.SMTPServer(t, "alex", "secret")
	newPostBox(t, e.a, sendsBy(srv))
	e.set("models.consent", "true")
	e.set("agent.enabled", "true")
	e.set("agent.consent", "true")
	if _, err := e.a.Agents.Agent.Connect(ctx, agent.NewConnection{Name: "Home", Provider: agent.ProviderCompatible, Model: "m", BaseURL: model.URL}); err != nil {
		t.Fatal(err)
	}
	e.a.Surfaces.Calendar.SetSync(emptyPhone{})
	if err := e.a.Surfaces.Calendar.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	buildsPages(t, e.a)
	publishFile(t, e.a, "parts", partsPage)
	for _, c := range []struct {
		part, fn, body string
		code           int
		want           string
	}{
		{"database", "keep", `{"word":"one"}`, 200, "1"},
		{"database", "keep", `{"word":"two"}`, 200, "2"},
		{"kv", "count", `{}`, 200, "1"},
		{"kv", "count", `{}`, 200, "2"},
		{"ai", "think", `{}`, 200, `"Hello"`},
		{"mail.send", "write", `{}`, 200, `"sent"`},
		{"sms.send", "text", `{}`, 200, `"sent"`},
		{"notify", "tell", `{}`, 200, "1"},
		{"net", "load", `{"path":"v1/n"}`, 200, `{"status":201,"n":7}`},
		{"net, another site", "stray", `{}`, 500, `{"error":"failed"}`},
	} {
		if code, got := callPart(t, e.a, "parts", c.fn, c.body, nil); code != c.code || got != c.want {
			t.Errorf("%s: %d %s, the run says %q", c.part, code, got, lastVisitorRun(t, e.a).Error)
		}
	}
	if len(box.Received()) != 1 || !slices.Equal(e.sms.all(), []string{"+15550142 From a page"}) {
		t.Errorf("%d mails, SMS %q", len(box.Received()), e.sms.all())
	}
	var times []int64
	if code, got := callPart(t, e.a, "parts", "free", `{}`, &times); code != 200 || len(times) == 0 {
		t.Fatalf("bookings: %d %s", code, got)
	}
	var booked struct{ Status, Link string }
	callPart(t, e.a, "parts", "book", string(mustJSON(map[string]any{"start": times[len(times)/2], "name": "Ada"})), &booked)
	if booked.Status != "requested" || !strings.HasPrefix(booked.Link, "https://pages.example/b/") {
		t.Errorf("bookings: %+v", booked)
	}
	items, _, err := e.a.Surfaces.Inbox.List(ctx, inbox.FilterAll, "", 50)
	if err != nil || !slices.ContainsFunc(items, func(it inbox.InboxItem) bool { return strings.Contains(it.Body, "came by") }) {
		t.Errorf("no notice: %+v %v", items, err)
	}
}

const sendingPage = `import { s, server, sms } from "popcan/public"
export const meta = { title: "Text me" }
export const text = server({ input: s.object({}), output: s.string(), needs: ["sms.send"] }, () => sms.send({ to: "+15550142", text: "Hi" }).status)
export default function Page() { return <button onClick={() => void text({})}>Go</button> }
`

func TestTakingAPublishedPageOfflineGoesByTheAnswerAboutDeleting(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	ctx := t.Context()
	buildsPages(t, e.a)
	sk, agentCaller := e.a.Agents.Skills, skills.Caller{Kind: "token", ID: "tok_1", Allow: func(string) bool { return false }}
	shown := func(name string) bool {
		return (&door{t: t, a: e.a, h: e.a.PagesHandler()}).ask(http.MethodGet, "https://pages.example/"+name+"/", "", nil).StatusCode == http.StatusOK
	}
	change := func(changes ...skills.FileChange) skills.ApplyResult {
		t.Helper()
		if _, err := sk.EditWorkspace(ctx, agentCaller, "Helper", changes, false, "Tidy up"); err != nil {
			t.Fatal(err)
		}
		res, err := sk.ApplyWorkspace(ctx, agentCaller, "Helper", "Tidying")
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	source := sendingPage
	gone := skills.FileChange{Path: "public/textme/index.tsx", Delete: true}
	moved := skills.FileChange{Path: "public/moved/index.tsx", Content: &source}
	card := func(title string) inbox.InboxItem {
		t.Helper()
		items, _, err := e.a.Surfaces.Inbox.List(ctx, inbox.FilterAll, "", 50)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(items, func(it inbox.InboxItem) bool { return it.Title == title })
		if i < 0 {
			t.Fatalf("no %q in %+v", title, items)
		}
		return items[i]
	}
	publishFile(t, e.a, "textme", sendingPage)

	e.set("agents.delete", agentpolicy.Never)
	if res := change(gone, moved); res.Applied || res.Review || len(res.Reasons) != 1 || !strings.Contains(res.Reasons[0], "takes the public page “textme” offline") || !shown("textme") {
		t.Fatalf("never: %+v, shown %v", res, shown("textme"))
	}
	empty := ""
	if res := change(skills.FileChange{Path: gone.Path, Content: &empty}); res.Applied || !shown("textme") {
		t.Fatalf("an empty file: %+v", res)
	}

	e.set("agents.delete", agentpolicy.Ask)
	if res := change(gone); res.Applied || !res.Review || !shown("textme") {
		t.Fatalf("ask: %+v", res)
	}
	it := card("Helper wants to take the public page “textme” offline")
	if !strings.Contains(it.Body, "Visitors can open this now") || !slices.Equal(it.Options, []string{answerAccept, answerDrop}) {
		t.Fatalf("%+v", it)
	}
	if err := e.a.Surfaces.Inbox.Answer(ctx, it.ID, it.Nonce, answerAccept); err != nil {
		t.Fatal(err)
	}
	e.until("the page is offline", func() bool { return !shown("textme") })

	e.set("agents.delete", agentpolicy.Yes)
	publishFile(t, e.a, "again", sendingPage)
	if res := change(skills.FileChange{Path: "public/again/index.tsx", Delete: true}); !res.Applied || shown("again") {
		t.Fatalf("yes: %+v", res)
	}
	if it := card("Helper took the public page “again” offline"); !strings.Contains(it.Body, "It was public") {
		t.Fatalf("%+v", it)
	}
}

func TestTheOwnersBlockedHostsCountForSkills(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t, func(a *App) {
		a.skillFetch = func(context.Context, fetch.Request) (fetch.Response, error) {
			return fetch.Response{Status: 200, Body: "ok"}, nil
		}
	})
	const src = `import { fn, http } from "popcan"
export const meta = { hosts: ["*.example.com"] }
export const get = fn({ why: "Get", needs: ["net"] }, () => http.fetch("https://api.example.com/"))
`
	if _, err := e.a.Agents.Skills.Save(t.Context(), "shop", scripthost.Files{"index.ts": src}, "x", "Owner"); err != nil {
		t.Fatal(err)
	}
	get := func() error {
		_, err := e.a.Agents.Skills.Call(t.Context(), skills.Caller{Kind: "owner"}, "shop#get", nil, skills.Hooks{})
		return err
	}
	if err := get(); err != nil {
		t.Fatal(err)
	}
	e.set("agent.httpDeny", "*.example.com")
	if err := get(); err == nil || !strings.Contains(err.Error(), "blocked hosts of Agent settings") {
		t.Fatal(err)
	}
}
