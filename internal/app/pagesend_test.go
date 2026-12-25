package app

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/mailbox/mailboxtest"
)

func TestAPageThatCannotSendSaysWhy(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	ctx := t.Context()
	buildsPages(t, e.a)
	publishFile(t, e.a, "textme", sendingPage)
	cannot := func() (bool, string) {
		t.Helper()
		l, err := e.a.published.List(ctx)
		if err != nil {
			t.Fatal(err)
		}
		at, err := e.a.published.Preview(ctx, "textme")
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll((&door{t: t, a: e.a, h: e.a.PagesHandler()}).ask(http.MethodGet, at, "", nil).Body)
		if err != nil {
			t.Fatal(err)
		}
		return l.Pages[0].CannotSend, string(b)
	}
	const why = "Up to a daily limit"
	if told, html := cannot(); told || strings.Contains(html, "role=\"note\"") {
		t.Errorf("a page that can send: %v %s", told, html)
	}
	for _, answer := range []string{agentpolicy.Ask, agentpolicy.Never} {
		e.set("agents.send", answer)
		if told, html := cannot(); !told || !strings.Contains(html, `<p role="note">Preview: this page sends mail or SMS`) || !strings.Contains(html, why) {
			t.Errorf("%s: %v %s", answer, told, html)
		}
		if code, body := callPart(t, e.a, "textme", "text", `{}`, nil); code != 500 || body != `{"error":"failed"}` {
			t.Errorf("%s: %d %s", answer, code, body)
		}
		if r := lastVisitorRun(t, e.a); !strings.Contains(r.Error, why) {
			t.Errorf("%s: the run says %q", answer, r.Error)
		}
	}
	e.set("agents.send", agentpolicy.Limit)
	e.set(agentpolicy.KeyWork, "false")
	if told, html := cannot(); told || strings.Contains(html, why) {
		t.Errorf("paused, with an answer that lets mail out: %v %s", told, html)
	}
	e.set(agentpolicy.KeyWork, "true")
	e.set("agents.send", agentpolicy.Ask)
	if b, _ := io.ReadAll((&door{t: t, a: e.a, h: e.a.PagesHandler()}).ask(http.MethodGet, "https://pages.example/textme/", "", nil).Body); strings.Contains(string(b), "note") {
		t.Error("visitors read the note")
	}
}

const mailingPage = `import { mail, s, server } from "popcan/public"
export const meta = { title: "Write me" }
export const write = server({ input: s.object({}), output: s.string(), needs: ["mail.send"] }, () => mail.send({ to: "owner@example.net", subject: "Hi", text: "Hi" }).status)
export default function Page() { return <button onClick={() => void write({})}>Go</button> }
`

func TestTheRunOfAPageThatCannotMailSaysWhy(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	srv, box := mailboxtest.SMTPServer(t, "alex", "secret")
	newPostBox(t, e.a, sendsBy(srv))
	buildsPages(t, e.a)
	publishFile(t, e.a, "writeme", mailingPage)
	for _, answer := range []string{agentpolicy.Ask, agentpolicy.Never} {
		e.set("agents.send", answer)
		if code, body := callPart(t, e.a, "writeme", "write", `{}`, nil); code != 500 || body != `{"error":"failed"}` {
			t.Errorf("%s: %d %s", answer, code, body)
		}
		if r := lastVisitorRun(t, e.a); !strings.Contains(r.Error, "Up to a daily limit") {
			t.Errorf("%s: the run says %q", answer, r.Error)
		}
	}
	if n := len(box.Received()); n != 0 {
		t.Errorf("%d mails left", n)
	}
}
