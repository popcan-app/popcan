package app

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/declare"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/vault"
)

const notesService = `import { db, defineService, s, tool } from "popcan/service"
export default defineService({ title: "Notes", description: "Keeps notes", check: { tool: "count" } })
const kept = db.table("main", "notes", { columns: { id: "int", text: "text" }, key: "id" })
export const add = tool({ description: "Keep a note", mutates: true, input: s.object({ text: s.string() }), output: s.integer() }, ({ text }) => {
  kept.insert({ id: kept.count() + 1, text })
  return kept.count()
})
export const count = tool({ description: "How many notes there are", input: s.object({}), output: s.integer() }, () => kept.count())
export const broken = tool({ description: "Answers something else", input: s.object({}), output: s.integer() }, () => "three")
`

func (e *signInEnv) notes(src string) {
	e.t.Helper()
	if _, err := e.a.Agents.Skills.Save(e.t.Context(), "notes", scripthost.Files{"index.ts": src, "test.ts": "import { test } from \"popcan/test\"\ntest(\"x\", () => {})\n"}, "x", "Agent"); err != nil {
		e.t.Fatal(err)
	}
}

func TestAServiceFromCodeAnswersPrograms(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	e.notes(notesService)
	if status, _ := e.send(e.owner, http.MethodPost, "/api/v1/mcp-services/notes/keys", `{"name":"Claude"}`); status != http.StatusNotFound {
		t.Fatalf("a service nobody approved: %d", status)
	}
	e.approve("notes")
	if !e.a.moduleShown(t.Context(), "notes") {
		t.Fatal("the schedules of a service would never be repaired")
	}
	key := e.serviceKey("notes")
	s := e.program("notes", key)
	l, err := s.ListTools(t.Context(), nil)
	if err != nil || len(l.Tools) != 4 || l.Tools[0].Name != "add" || l.Tools[0].Description != "Keep a note" {
		t.Fatalf("%+v %v", l, err)
	}
	if res, _ := e.call(s, "add", map[string]any{"text": "Milk"}); res.IsError || said(res) != "1" {
		t.Fatal(said(res))
	}
	if res, _ := e.call(s, "add", map[string]any{"words": "Milk"}); !res.IsError {
		t.Fatal("a wrong input ran:", said(res))
	}
	if res, _ := e.call(s, "broken", map[string]any{}); !res.IsError || !strings.Contains(said(res), "no longer fits") || strings.Contains(said(res), "three") {
		t.Fatal(said(res))
	}
	list, err := e.a.Agents.Runs.List(t.Context(), "notes", "", 5)
	if err != nil || len(list) != 2 || list[0].CallerKind != skills.CallerService {
		t.Fatalf("%+v %v", list, err)
	}

	if err := e.a.Agents.Services.CheckDue(t.Context()); err != nil {
		t.Fatal(err)
	}
	v, err := e.a.Agents.Services.Get(t.Context(), "notes")
	if err != nil || v.File != "services/notes" || v.Check == nil || !v.Check.OK || v.Check.Run == "" {
		t.Fatalf("%+v %v", v, err)
	}
	if r, err := e.a.Agents.Runs.Get(t.Context(), v.Check.Run); err != nil || r.CallerKind != skills.CallerCheck || r.Status != runs.StatusDone {
		t.Fatalf("%+v %v", r, err)
	}

	e.notes(strings.NewReplacer("export const count", "export const total", `, check: { tool: "count" }`, "").Replace(notesService))
	if err := e.a.Agents.Services.Sync(t.Context()); err == nil {
		s = e.program("notes", key)
	} else {
		t.Fatal(err)
	}
	if res, _ := e.call(s, "count", map[string]any{}); !res.IsError || !strings.Contains(said(res), "owner") {
		t.Fatal("a version nobody approved answers:", said(res))
	}
	if status, _ := e.send(e.owner, http.MethodDelete, "/api/v1/mcp-services/notes", ""); status != http.StatusNoContent {
		t.Fatalf("%d", status)
	}
	if _, err := e.a.Agents.Skills.Get(t.Context(), "notes"); !errors.Is(err, skills.ErrNotFound) {
		t.Fatal("the code outlives its service", err)
	}
	if status, _ := e.send(e.owner, http.MethodDelete, "/api/v1/mcp-services/notes", ""); status != http.StatusNotFound {
		t.Fatalf("%d", status)
	}
}

func TestASkillsKeyComesFromItsFilledSlot(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx := t.Context()
	slot := declare.DeclaredSlot{Kind: declare.KindSecret, Key: "library", Title: "Library API key", Fields: []string{"Library API key"}, Sites: []string{"library.example.com"}}
	if _, err := e.a.skillKey(ctx, "library", slot, 0); !errors.Is(err, skills.ErrNoKeyValue) {
		t.Fatal(err)
	}
	const value = "invented-key-value-1"
	entry, err := e.a.Surfaces.Stash.Create(ctx, vault.StashInput{Kind: vault.KindKey, Name: "Library", Value: new(value), Access: "all"}, vault.StashActor{Kind: "you"})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.a.Surfaces.Stash.LinkSlot(ctx, "library", 0, entry.ID); err != nil {
		t.Fatal(err)
	}
	k, err := e.a.skillKey(ctx, "library", slot, 0)
	if err != nil || k.Value != value {
		t.Fatal("the slot is filled and gave no key", err)
	}
	if b, _ := json.Marshal(k.Hide("got " + value)); strings.Contains(string(b), value) {
		t.Fatal("the key is not masked once it was used")
	}
}
