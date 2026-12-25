package app

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/mail"
	"github.com/popcan-app/popcan/internal/sendlimits"
	"github.com/popcan-app/popcan/internal/toolbox"
)

func TestAnAgentSendsAMailWithinThePolicy(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	ctx := t.Context()
	_, box := e.mailbox()
	e.box.deliver(codeLetter, plainLetter)
	e.set(mail.KeyAgentRead, mail.ReadAll)
	e.limit(sendlimits.Mail, "2")
	tools := e.a.mailTools(nil)
	l, _, err := tools.Search(ctx, builtinAgent, toolbox.MailQuery{Query: "lunch", Limit: 5})
	if err != nil || len(l) != 1 {
		t.Fatal(l, err)
	}
	s, err := tools.Send(ctx, builtinAgent, toolbox.Letter{Reply: l[0].ID, Text: "At noon, yes"})
	if err != nil || s.Status != mail.OutboxSent {
		t.Fatalf("%+v %v", s, err)
	}
	if to := box.Recipients(); len(to) != 1 || !slices.Equal(to[0], []string{"ann@example.org"}) {
		t.Fatal(to)
	}
	if raw := string(box.Received()[0]); !strings.Contains(raw, "Subject: Re: Lunch") || !strings.Contains(raw, "In-Reply-To: <p1@example.org>") {
		t.Fatal(raw)
	}
	s, err = tools.Send(ctx, builtinAgent, toolbox.Letter{To: []string{"bo@example.net", "cy@example.net"}, Subject: "Hi", Text: "Hello"})
	if err != nil || s.Status != mail.OutboxPending || s.Note == "" || len(box.Received()) != 1 {
		t.Fatalf("past the limit: %+v %v", s, err)
	}
	if it := e.answer(inbox.AllowOnce); it.Sender == "API token" {
		t.Fatalf("%+v", it)
	}
	e.until("the letter leaves", func() bool { return len(box.Received()) == 2 })
	if _, err := tools.Send(ctx, builtinAgent, toolbox.Letter{Mailbox: "ma_none", To: []string{"bo@example.net"}, Text: "x"}); !errors.Is(err, mail.ErrNoSender) {
		t.Fatal(err)
	}
	for _, to := range []string{e.box.id, ""} {
		if _, err := e.a.Surfaces.Mail.ShowAgents(ctx, "none", nil); err != nil {
			t.Fatal(err)
		}
		if _, err := tools.Send(ctx, builtinAgent, toolbox.Letter{Mailbox: to, To: []string{"bo@example.net"}, Text: "x"}); !errors.Is(err, mail.ErrNoSender) {
			t.Fatalf("a hidden mailbox is told from one that is not there: %v", err)
		}
	}
	e.set(mail.KeyAgentSend, agentpolicy.Never)
	if _, err := tools.Send(ctx, builtinAgent, toolbox.Letter{To: []string{"bo@example.net"}, Text: "x"}); !errors.Is(err, mail.ErrForbidden) {
		t.Fatal(err)
	}
}

func TestAServiceHasMailWithinItsOwnLimit(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	_, box := e.mailbox()
	e.box.deliver(codeLetter, plainLetter)
	e.set(mail.KeyAgentRead, mail.ReadAll)
	key := e.service("post", `{"name":"post","title":"Post","limits":{"perMinute":60,"perDay":100,"sendsPerDay":1},"tools":[{"name":"find","ready":"mail_search"},{"name":"read","ready":"mail_read"},{"name":"report","ready":"mail_send","fixed":{"to":["me@example.net"],"subject":"Report"}}]}`)
	s := e.program("post", key)
	res, out := e.call(s, "find", map[string]any{})
	if text := said(res); res.IsError || strings.Contains(text, "739204") || !strings.Contains(text, "Lunch") {
		t.Fatal(text)
	}
	for _, m := range out["mails"].([]any) {
		if res, _ := e.call(s, "read", map[string]any{"id": m.(map[string]any)["id"]}); res.IsError || strings.Contains(said(res), "739204") {
			t.Fatal(said(res))
		}
	}
	if res, _ := e.call(s, "report", map[string]any{"text": "x", "to": []string{"else@example.net"}}); !res.IsError {
		t.Fatal("the fixed recipient was replaced:", said(res))
	}
	if res, out := e.call(s, "report", map[string]any{"text": "All good"}); res.IsError || out["status"] != mail.OutboxSent {
		t.Fatal(said(res))
	}
	rows, err := e.a.Store.Q.ListMCPServices(t.Context())
	if err != nil || e.used(sendlimits.Mail, rows[0].ID) != 1 || !slices.Equal(box.Recipients()[0], []string{"me@example.net"}) {
		t.Fatal(err, box.Recipients())
	}
	for range maxLettersWaiting {
		if res, out := e.call(s, "report", map[string]any{"text": "More"}); res.IsError || out["status"] != mail.OutboxPending {
			t.Fatal(said(res))
		}
	}
	if res, _ := e.call(s, "report", map[string]any{"text": "Too many"}); !res.IsError || !strings.Contains(said(res), toolbox.Message(asks.ErrFull)) {
		t.Fatal(said(res))
	}
	if w := e.waiting(); len(w) != maxLettersWaiting || len(box.Received()) != 1 || !strings.Contains(w[0].Sender, "Claude") {
		t.Fatalf("%d wait, %d sent, %+v", len(w), len(box.Received()), w[0])
	}
}
