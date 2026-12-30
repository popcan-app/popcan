package app

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/calls"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/mail"
	"github.com/popcan-app/popcan/internal/numbers"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/sendlimits"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/telephony"
	"github.com/popcan-app/popcan/internal/toolbox"
)

func (e *sendEnv) keeps(word string) bool {
	e.t.Helper()
	return e.count("inbox_items WHERE instr(title || body || details || ask || thread || result, '"+word+"') > 0")+e.count("owner_asks WHERE instr(title || body || fields || answer, '"+word+"') > 0") > 0
}

func (e *sendEnv) card(id string) inbox.InboxItem {
	e.t.Helper()
	it, err := e.a.Surfaces.Inbox.Get(e.t.Context(), id)
	if err != nil {
		e.t.Fatal(err)
	}
	return it
}

func (e *sendEnv) asksToText(token, to, text string) {
	e.t.Helper()
	if s, b := e.do(token, http.MethodPost, "/api/v1/numbers/send", `{"line":"`+e.line+`","to":"`+to+`","text":"`+text+`"}`); s != http.StatusOK {
		e.t.Fatal(s, b)
	}
}

func TestDeletedMessagesLeaveNoTextInTheirRequests(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	ctx := t.Context()
	_, token, err := e.a.Auth.CreateAPIToken(ctx, "Claude", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	e.limit(sendlimits.SMS, "0")
	e.asksToText(token, "+15550142", "zebra one")
	yes := e.answer(inbox.AllowOnce)
	e.asksToText(token, "+15550142", "zebra two")
	no := e.answer(inbox.Deny)
	e.run(ctx, "text", map[string]any{"texts": []string{"zebra three"}}, "")
	skill := e.answer(inbox.AllowOnce)
	thread := e.result(skill.ID).Thread
	e.asksToText(token, "+15550143", "other giraffe")
	other := e.answer(inbox.AllowOnce)
	e.asksToText(token, "+15550142", "still waiting")

	if err := e.a.Surfaces.Calls.DropConversation(ctx, thread, calls.DropMessages); err != nil {
		t.Fatal(err)
	}
	if e.keeps("zebra") {
		t.Fatal("a request keeps the text of a deleted message")
	}
	for id, status := range map[string]string{yes.ID: inbox.StatusAllowed, no.ID: inbox.StatusDenied, skill.ID: inbox.StatusAllowed} {
		it := e.card(id)
		if it.Status != status || it.Title != "Send an SMS to +15550142" || it.Sender == "" || it.AnsweredAt == 0 || it.Body != "" || it.Details != "From +15550100 (+15550100)\nIts text was deleted with the conversation." {
			t.Errorf("%+v", it)
		}
	}
	if !e.keeps("other giraffe") || !e.keeps("still waiting") {
		t.Fatal("another conversation, or a request that waits, lost its text")
	}

	if err := e.a.Surfaces.Numbers.DeleteThread(ctx, e.result(other.ID).Thread); err != nil {
		t.Fatal(err)
	}
	if e.keeps("other giraffe") {
		t.Fatal("a request keeps the text of a deleted message")
	}
}

func TestADeletedLineTakesTheTextAndTheRequestsThatWait(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	ctx := t.Context()
	_, token, err := e.a.Auth.CreateAPIToken(ctx, "Claude", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	e.limit(sendlimits.SMS, "0")
	e.asksToText(token, "+15550142", "zebra one")
	e.sms.fail(telephony.ErrRejected)
	e.answer(inbox.AllowOnce)
	e.asksToText(token, "+15550143", "zebra two")
	direct := e.waiting()[0]
	r := e.run(ctx, "text", map[string]any{"texts": []string{"zebra three"}}, "")
	line, err := e.a.Store.Q.TelLineGet(ctx, e.line)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.a.Surfaces.Numbers.Disconnect(ctx, line.AccountID, false); err != nil {
		t.Fatal(err)
	}
	if e.keeps("zebra") {
		t.Fatal("a request keeps the text of a deleted message")
	}
	if it := e.card(direct.ID); it.Status != inbox.StatusExpired || it.Result == nil || it.Result.Reason != "The line was deleted, so nothing was sent." {
		t.Fatalf("%+v", it)
	}
	e.a.Surfaces.Asks.Sweep(ctx)
	if r = e.settledAfter(r.ID); r.Status != runs.StatusFailed {
		t.Fatalf("%+v", r)
	}
}

func TestARemovedMailboxLeavesNoTextInItsRequests(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	ctx := t.Context()
	e.box = newPostBox(t, e.a, sendsNowhere())
	e.limit(sendlimits.Mail, "0")
	letter := toolbox.Letter{To: []string{"bo@example.net"}, Subject: "zebra", Text: "zebra"}
	if _, err := e.a.mailTools(nil).Send(ctx, builtinAgent, letter); err != nil {
		t.Fatal(err)
	}
	first := e.answer(inbox.AllowOnce)
	if _, err := e.a.mailTools(nil).Send(ctx, builtinAgent, letter); err != nil {
		t.Fatal(err)
	}
	waits := e.waiting()[0]
	if !strings.Contains(e.texts(), "zebra") {
		t.Fatal(e.texts())
	}
	if err := e.a.Surfaces.Mail.Delete(ctx, e.box.id); err != nil {
		t.Fatal(err)
	}
	if e.keeps("zebra") || e.texts() != "" {
		t.Fatal("a request or a notice keeps the text of a mail of a removed mailbox")
	}
	if it := e.card(first.ID); it.Status != inbox.StatusAllowed || it.To != "bo@example.net" || !strings.HasSuffix(it.Details, "To: bo@example.net\nIts text was deleted with the mailbox.") {
		t.Fatalf("%+v", it)
	}
	if it := e.card(waits.ID); it.Status != inbox.StatusExpired || it.Result == nil {
		t.Fatalf("%+v", it)
	}
}

func TestTheNoticeAboutAFailedMailNamesNobodyToAnAgentThatMayNotReadThem(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	ctx := t.Context()
	e.box = newPostBox(t, e.a, sendsNowhere())
	e.limit(sendlimits.Mail, "0")
	if _, err := e.a.mailTools(nil).Send(ctx, builtinAgent, toolbox.Letter{To: []string{"bo@example.net"}, Subject: "Dinner", Text: "Hello"}); err != nil {
		t.Fatal(err)
	}
	e.answer(inbox.AllowOnce)
	_, token, err := e.a.Auth.CreateAPIToken(ctx, "Reader", []string{"inbox.read"})
	if err != nil {
		t.Fatal(err)
	}
	notice := e.cards()[0]
	if notice.Conversation != "" || !strings.Contains(notice.Body, "Dinner") {
		t.Fatalf("%+v", notice)
	}
	for read, shown := range map[string]bool{agentpolicy.ReadCodes: false, agentpolicy.ReadAll: true} {
		e.set(agentpolicy.KeyRead, read)
		c, b := e.do(token, http.MethodGet, "/api/v1/inbox/"+notice.ID, "")
		if c != http.StatusOK || strings.Contains(b, "Dinner") != shown || strings.Contains(b, "bo@example.net") != shown || strings.Contains(b, `"withheld":true`) == shown || !strings.Contains(b, "was not sent") {
			t.Fatal(read, c, b)
		}
	}
}

func TestARemovedMailboxTakesTheTextSentFromItsFormerAddress(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	ctx := t.Context()
	e.box = newPostBox(t, e.a, sendsNowhere())
	e.limit(sendlimits.Mail, "0")
	send := func(word string) {
		t.Helper()
		if _, err := e.a.mailTools(nil).Send(ctx, builtinAgent, toolbox.Letter{To: []string{"bo@example.net"}, Subject: word, Text: word}); err != nil {
			t.Fatal(err)
		}
	}
	move := func(id, address string) {
		t.Helper()
		acc, err := e.a.Surfaces.Mail.Account(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.a.Surfaces.Mail.Update(ctx, id, mail.MailAccountInput{Name: acc.Name, Address: address, IMAP: acc.IMAP, SMTP: acc.SMTP}); err != nil {
			t.Fatal(err)
		}
	}
	send("zebra")
	e.answer(inbox.AllowOnce)
	send("zebra waits")
	waits := e.waiting()[0]
	move(e.box.id, "second@example.com")
	move(e.box.id, "third@example.com")
	send("giraffe")
	last := slices.DeleteFunc(e.waiting(), func(it inbox.InboxItem) bool { return it.ID == waits.ID })[0]
	if err := e.a.Surfaces.Inbox.Decide(ctx, last.ID, last.Nonce, inbox.Deny); err != nil {
		t.Fatal(err)
	}
	if err := e.a.Surfaces.Mail.Delete(ctx, e.box.id); err != nil {
		t.Fatal(err)
	}
	if e.keeps("zebra") || e.keeps("giraffe") {
		t.Fatal("a request keeps the text of a mail from an address the mailbox had before")
	}
	if it := e.card(waits.ID); it.Status != inbox.StatusExpired {
		t.Fatalf("%+v", it)
	}
}

func TestAnotherMailboxKeepsTheAddressItTookOver(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	ctx := t.Context()
	e.box = newPostBox(t, e.a, sendsNowhere())
	e.limit(sendlimits.Mail, "0")
	m := e.a.Surfaces.Mail
	acc, err := m.Account(ctx, e.box.id)
	if err != nil {
		t.Fatal(err)
	}
	in := mail.MailAccountInput{Name: acc.Name, Address: "second@example.com", IMAP: acc.IMAP, SMTP: acc.SMTP}
	if _, err := m.Update(ctx, acc.ID, in); err != nil {
		t.Fatal(err)
	}
	in.Address, in.Password = acc.Address, "secret"
	if _, err := m.Create(ctx, in); err != nil {
		t.Fatal(err)
	}
	if _, err := e.a.approveMail(ctx, mail.Approval{Ref: "mo_other", Sender: "Claude", Title: "Send mail to bo@example.net", Details: "From: " + acc.Address + "\nTo: bo@example.net\nSubject: zebra\n\nzebra"}); err != nil {
		t.Fatal(err)
	}
	if err := m.Delete(ctx, acc.ID); err != nil {
		t.Fatal(err)
	}
	if it := e.waiting(); len(it) != 1 || !e.keeps("zebra") {
		t.Fatalf("%+v", it)
	}
}

func TestARequestToSendAMailShowsItsWordsOnlyToThoseWhoMayReadThem(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	ctx := t.Context()
	e.box = newPostBox(t, e.a, sendsNowhere())
	e.limit(sendlimits.Mail, "0")
	if _, err := e.a.mailTools(nil).Send(ctx, builtinAgent, toolbox.Letter{To: []string{"bo@example.net"}, Subject: "Dinner", Text: "Hello"}); err != nil {
		t.Fatal(err)
	}
	card := e.waiting()[0]
	_, token, err := e.a.Auth.CreateAPIToken(ctx, "Reader", []string{"inbox.read"})
	if err != nil {
		t.Fatal(err)
	}
	for read, shown := range map[string]bool{agentpolicy.ReadCodes: false, agentpolicy.ReadAll: true} {
		e.set(agentpolicy.KeyRead, read)
		for _, path := range []string{"/api/v1/inbox/" + card.ID, "/api/v1/inbox"} {
			c, b := e.do(token, http.MethodGet, path, "")
			if c != http.StatusOK || strings.Contains(b, "Dinner") != shown || strings.Contains(b, "bo@example.net") != shown || strings.Contains(b, `"withheld":true`) == shown || !strings.Contains(b, "It is sent only if you allow it.") {
				t.Error(read, path, c, b)
			}
		}
	}
}

func TestARequestInAChatShowsItsWordsOnlyToThoseWhoMayReadThem(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	ctx := t.Context()
	e.box = newPostBox(t, e.a, sendsNowhere())
	chat, err := e.a.Agents.Agent.Create(ctx, "Dinner plans", agent.SourceChat, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []inbox.ApprovalRequest{
		{Asker: numbers.Asker, Ref: "tp_1", Title: sendlimits.SMSTitle("+15550142"), Body: "zebra", Details: "From Home (+15550100)", Facts: inbox.Facts{Effect: "Sends this SMS to +15550142.", To: "+15550142"}},
		{Asker: mail.ApprovalAsker, Ref: "mo_1", Title: "Send mail to bo@example.net", Details: "From: me@example.com\nTo: bo@example.net\nSubject: zebra\n\nzebra", Facts: inbox.Facts{To: "bo@example.net"}},
	} {
		r.Sender, r.Chat = "Claude", chat.ID
		if _, err := e.a.Surfaces.Inbox.RequestApproval(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	_, token, err := e.a.Auth.CreateAPIToken(ctx, "Reader", []string{"inbox.read", "agent.read"})
	if err != nil {
		t.Fatal(err)
	}
	for _, read := range []string{agentpolicy.ReadCodes, agentpolicy.ReadAll} {
		e.set(agentpolicy.KeyRead, read)
		for _, who := range []string{token, e.owner} {
			shown := read == agentpolicy.ReadAll || who == e.owner
			c, b := e.do(who, http.MethodGet, "/api/v1/agent/chats/"+chat.ID, "")
			if c != http.StatusOK || strings.Count(b, `"kind":"approval"`) != 2 {
				t.Fatal(read, c, b)
			}
			for _, word := range []string{"zebra", "+15550142", "bo@example.net"} {
				if strings.Contains(b, word) != shown {
					t.Errorf("%s, a token %v: %s in %s", read, who == token, word, b)
				}
			}
		}
	}
}

func TestForgetAgentsDeletesSkillArtifacts(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	a := buildWithSkills(t)
	arts := skills.SQLArtifacts(a.Store.Q)
	for _, slug := range []string{"com-greenleaf-example", "weather"} {
		if _, err := arts.Put(ctx, slug, skills.SkillArtifact{ID: "state", Kind: skills.ArtifactText}, []byte("private")); err != nil {
			t.Fatal(err)
		}
	}
	f, err := a.forgetAgents(ctx)
	if err != nil || f.Artifacts != 2 {
		t.Errorf("%+v %v", f, err)
	}
	for _, slug := range []string{"com-greenleaf-example", "weather"} {
		if l, err := a.Agents.Skills.ListArtifacts(ctx, slug); err != nil || len(l) != 0 {
			t.Errorf("%s kept %d artifacts: %v", slug, len(l), err)
		}
	}
}
