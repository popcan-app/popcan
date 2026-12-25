package app

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/mcpservices"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
)

func TestTheOwnerSeesServicesWithoutAnAddress(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx := t.Context()
	if err := e.a.Store.Q.InsertAgentChat(ctx, db.InsertAgentChatParams{ID: "chat_abcdefghijklmnop", Title: "Notes", Source: "chat", CreatedAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	drafts := func() []mcpservices.McpServiceDraft {
		t.Helper()
		status, body := e.send(e.owner, http.MethodGet, "/api/v1/mcp-services/drafts", "")
		var out []mcpservices.McpServiceDraft
		if err := json.Unmarshal([]byte(body), &out); status != http.StatusOK || err != nil {
			t.Fatal(status, err)
		}
		return out
	}
	src, plain := notesService, "export const x = 1\n"
	c := skills.Caller{Kind: "agent", ID: agent.CallerID, Draft: "chat_abcdefghijklmnop"}
	for slug, code := range map[string]*string{"notes": &src, "helper": &plain} {
		if _, _, err := e.a.Agents.Skills.SaveDraft(ctx, c, "Agent", slug, []skills.FileChange{{Path: "index.ts", Content: code}}, true, "Start"); err != nil {
			t.Fatal(err)
		}
	}
	if l := drafts(); len(l) != 1 || l[0].Name != "notes" || l[0].State != mcpservices.DraftWriting || l[0].Chat != "chat_abcdefghijklmnop" || l[0].Updated == 0 {
		t.Fatalf("%+v", l)
	}
	e.notes(notesService)
	if l := drafts(); len(l) != 1 || l[0].Title != "Notes" || l[0].State != mcpservices.DraftReview {
		t.Fatalf("%+v", l)
	}
	e.approve("notes")
	if l := drafts(); len(l) != 0 {
		t.Fatalf("%+v", l)
	}
}
