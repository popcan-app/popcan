package agent_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/store/db"
)

func TestAChatSaysWhereItsTitleComesFrom(t *testing.T) {
	e := setup(t)
	for source, want := range map[string]string{agent.SourceChat: agent.TitleFirst, agent.SourceAssist: agent.TitleFirst, agent.SourceTask: agent.TitleGiven, agent.SourceRepair: agent.TitleGiven} {
		if c, err := e.svc.Create(t.Context(), "Name", source, ""); err != nil || c.TitleBy != want {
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
