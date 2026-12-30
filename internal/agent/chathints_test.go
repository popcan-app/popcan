package agent_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/usage"
)

func TestAChatSaysWhereItsTitleComesFrom(t *testing.T) {
	e := setup(t)
	for source, want := range map[string]string{agent.SourceChat: agent.TitleFirst, agent.SourceAssist: agent.TitleFirst, agent.SourceTask: agent.TitleGiven, agent.SourceRepair: agent.TitleGiven} {
		if c, err := e.svc.Create(t.Context(), "", source, ""); err != nil || c.TitleBy != want || c.Title != "New chat" {
			t.Error(source, c.TitleBy, err)
		}
		if c, err := e.svc.Create(t.Context(), "Name", source, ""); err != nil || c.TitleBy != agent.TitleGiven || c.Title != "Name" {
			t.Error(source, c.TitleBy, err)
		}
	}
}

func TestAChangeOfAChatLeavesTheRest(t *testing.T) {
	e := setup(t)
	c, err := e.svc.Create(t.Context(), "Name", agent.SourceChat, "")
	if err != nil {
		t.Fatal(err)
	}
	agent.Register(e.api.API, e.svc)
	e.api.Start()
	e.api.Owner()
	path := "/api/v1/agent/chats/" + c.ID
	for _, body := range []string{`{"connection":"` + e.conn.ID + `"}`, `{"observe":"full"}`, `{}`} {
		if code, out := e.api.Do(http.MethodPatch, path, body); code != 200 {
			t.Fatal(body, code, out)
		}
	}
	if got, _ := e.svc.Get(t.Context(), c.ID); got.Connection != e.conn.ID || got.Observe != "full" {
		t.Fatalf("%+v", got)
	}
	if _, err := e.svc.Update(t.Context(), c.ID, agent.ChatChange{Observe: "loud"}); !errors.Is(err, agent.ErrInvalid) {
		t.Fatal(err)
	}
}

func TestNothingWaitsInAChatYet(t *testing.T) {
	e := setup(t)
	c, err := e.svc.Create(t.Context(), "Name", agent.SourceChat, "")
	if err != nil {
		t.Fatal(err)
	}
	agent.Register(e.api.API, e.svc)
	e.api.Start()
	e.api.Owner()
	for _, method := range []string{http.MethodDelete, http.MethodPost} {
		if code, out := e.api.Do(method, "/api/v1/agent/chats/"+c.ID+"/next", ""); code != 409 {
			t.Error(method, code, out)
		}
		if code, out := e.api.Do(method, "/api/v1/agent/chats/chat_none/next", ""); code != 404 {
			t.Error(method, code, out)
		}
	}
	code, out := e.api.Do(http.MethodGet, "/api/v1/agent/chats/"+c.ID, "")
	if code != 200 || !strings.Contains(out, `"replies":[]`) || strings.Contains(out, `"queued"`) {
		t.Fatal(code, out)
	}
}

func TestQueriesOfTitlesRepliesAndTheNextMessage(t *testing.T) {
	e := setup(t)
	ctx, id := t.Context(), "chat_q"
	if err := e.q.InsertAgentChat(ctx, db.InsertAgentChatParams{ID: id, Title: "First words", TitleBy: agent.TitleFirst, Source: agent.SourceChat, UpdatedAt: 7}); err != nil {
		t.Fatal(err)
	}
	changed := func(name string, want int64, n int64, err error) {
		t.Helper()
		if err != nil || n != want {
			t.Fatal(name, n, err)
		}
	}
	n, err := e.q.NameAgentChat(ctx, db.NameAgentChatParams{Title: "Model", ID: id})
	changed("a model names it", 1, n, err)
	n, err = e.q.RenameAgentChat(ctx, db.RenameAgentChatParams{Title: "Owner", ID: id})
	changed("the owner names it", 1, n, err)
	n, err = e.q.NameAgentChat(ctx, db.NameAgentChatParams{Title: "Late", ID: id})
	changed("a model comes too late", 0, n, err)

	if err := e.q.InsertAgentMessage(ctx, db.InsertAgentMessageParams{ChatID: id, Role: "assistant", Content: "[]"}); err != nil {
		t.Fatal(err)
	}
	seq, err := e.q.LastAgentMessage(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	n, err = e.q.SetAgentChatReplies(ctx, db.SetAgentChatRepliesParams{Replies: `["Yes"]`, Seq: seq, ID: id})
	changed("replies to the last message", 1, n, err)
	n, err = e.q.SetAgentChatReplies(ctx, db.SetAgentChatRepliesParams{Replies: `["No"]`, Seq: seq - 1, ID: id})
	changed("replies to an older one", 0, n, err)

	n, err = e.q.PutAgentChatNext(ctx, db.PutAgentChatNextParams{NextMessage: "a", ID: id})
	changed("a message waits", 1, n, err)
	n, err = e.q.PutAgentChatNext(ctx, db.PutAgentChatNextParams{NextMessage: "b", ID: id})
	changed("a second does not", 0, n, err)
	if ids, err := e.q.ListAgentChatsWithNext(ctx, 10); err != nil || len(ids) != 1 {
		t.Fatal(ids, err)
	}
	n, err = e.q.TakeAgentChatNext(ctx, db.TakeAgentChatNextParams{ID: id, Message: "b"})
	changed("another message is taken", 0, n, err)
	n, err = e.q.TakeAgentChatNext(ctx, db.TakeAgentChatNextParams{ID: id, Message: "a"})
	changed("it is taken", 1, n, err)

	r, err := e.q.GetAgentChat(ctx, id)
	if err != nil || r.Title != "Owner" || r.TitleBy != agent.TitleOwner || r.Replies != `["Yes"]` || r.RepliesSeq != seq || r.NextMessage != "" || r.UpdatedAt != 7 {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestTheFirstMessageNamesTheChat(t *testing.T) {
	e := bareWith(t, false, func(d *agent.Deps) {
		d.Hidden = "[secret]"
		d.Hide = func(s string, _ bool) string { return strings.ReplaceAll(s, "hunter2", "[secret]") }
	})
	if _, err := e.svc.Connect(t.Context(), agent.NewConnection{Name: "Main", Provider: agent.ProviderAnthropic, Model: "m", APIKey: "k"}); err != nil {
		t.Fatal(err)
	}
	c, _ := run(t, e, "Sign in with hunter2 at the shop. Then buy milk.")
	if c.Title != "Sign in with … at the shop" || c.TitleBy != agent.TitleFirst {
		t.Fatalf("%q %s", c.Title, c.TitleBy)
	}
	if _, err := e.svc.Send(t.Context(), c.ID, "Something else"); err != nil {
		t.Fatal(err)
	}
	if c, _ = e.svc.Wait(t.Context(), c.ID, 5*time.Second); c.Title != "Sign in with … at the shop" {
		t.Fatal(c.Title)
	}
	rep, err := e.use.Report(t.Context(), 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rep.Rows {
		if r.Kind == usage.KindChat && r.Label != c.Title {
			t.Fatalf("%+v", r)
		}
	}
}

func TestTheOwnerRenamesAChat(t *testing.T) {
	e := setup(t)
	e.model.gate = make(chan struct{})
	owner := agent.AsOwner(t.Context())
	c, err := e.svc.Create(owner, "", agent.SourceChat, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Send(owner, c.ID, "Hello there"); err != nil {
		t.Fatal(err)
	}
	before, _ := e.svc.Get(owner, c.ID)
	title, conn := " Mine\n\u202e now ", e.conn.ID
	if _, err := e.svc.Update(t.Context(), c.ID, agent.ChatChange{Title: &title}); !errors.Is(err, agent.ErrRename) {
		t.Fatal(err)
	}
	if _, err := e.svc.Update(owner, c.ID, agent.ChatChange{Title: &title, Connection: &conn}); !errors.Is(err, agent.ErrRunning) {
		t.Fatal(err)
	}
	got, err := e.svc.Update(owner, c.ID, agent.ChatChange{Title: &title})
	if err != nil || got.Title != "Mine now" || got.TitleBy != agent.TitleOwner || got.UpdatedAt != before.UpdatedAt {
		t.Fatalf("%+v %v", got, err)
	}
	if l := e.svc.Live(); len(l) != 1 || l[0].Chat.Title != "Mine now" {
		t.Fatalf("%+v", l)
	}
	close(e.model.gate)
	if _, err := e.svc.Wait(owner, c.ID, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	empty := " "
	if _, err := e.svc.Update(owner, c.ID, agent.ChatChange{Title: &empty}); !errors.Is(err, agent.ErrInvalid) {
		t.Fatal(err)
	}
	title = "Again"
	if _, err := e.svc.Update(owner, c.ID, agent.ChatChange{Title: &title}); err != nil {
		t.Fatal(err)
	}
	rep, err := e.use.Report(owner, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rep.Rows {
		if r.Kind == usage.KindChat && r.Label != "Again" {
			t.Fatalf("%+v", r)
		}
	}
}
