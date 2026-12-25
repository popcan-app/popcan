package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
)

func TestCardsNameWhatChanged(t *testing.T) {
	t.Parallel()
	for want, a := range map[string]skills.SkillApply{
		"the skill shop":      {Slug: "shop", Modules: []string{"shop"}},
		"the skill one":       {Modules: []string{"one"}},
		"the skills one, two": {Modules: []string{"one", "two"}},
		"4 skills":            {Modules: []string{"a", "b", "c", "d"}},
		"the workspace":       {Paths: []string{"AGENTS.local.md"}},
	} {
		if got := subject(a); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

// TestBackgroundChatsGiveWay: repairs and scheduled chats edit in the background, a chat with the owner does not.
func TestBackgroundChatsGiveWay(t *testing.T) {
	t.Parallel()
	a := &App{}
	sk := skills.New(skills.MemoryRepo(time.Now), nil, noScripts{}, skills.Deps{}, time.Now)
	for source, background := range map[string]bool{agent.SourceRepair: true, agent.SourceTask: true, agent.SourceChat: false} {
		ctx, done := a.chatWork(t.Context(), agent.Chat{Source: source})
		c := skills.Caller{Kind: "agent", ID: source}
		if err := sk.Hold(ctx, c, source, source); err != nil {
			t.Fatal(err)
		}
		if l, ok := sk.EditedBy(source); !ok || l.Background != background {
			t.Errorf("%s: %+v", source, l)
		}
		done()
	}
}

// TestInstructionCards: instructions are in force once the owner answers, so the card says so and shows them first.
func TestInstructionCards(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	in := inbox.New(st.Q, time.Now, nil)
	sk := skills.New(skills.MemoryRepo(time.Now), st.Q, runnertest.New(t), skills.Deps{}, time.Now)
	sk.SetNotices(skillNotices{in: in})
	in.OnResolved(skillsAsker, inbox.CallbackFunc(func(ctx context.Context, r inbox.Resolution) error { return resolveSkillCard(ctx, sk, r) }))
	c := skills.Caller{Kind: "agent", ID: "builtin"}
	rule, filler := strings.Repeat("Be kind.\n", 300)+"The last line.\n", strings.Repeat("// filler\n", 1000)
	if _, err := sk.EditWorkspace(ctx, c, "Agent", []skills.FileChange{{Path: "shared/a.ts", Content: &filler}, {Path: "tasks/z/AGENTS.local.md", Content: &rule}}, false, "x"); err != nil {
		t.Fatal(err)
	}
	if res, err := sk.ApplyWorkspace(ctx, c, "Agent", ""); err != nil || !res.Review {
		t.Fatal(res, err)
	}
	items, _, _ := in.List(ctx, inbox.FilterAll, "", 10)
	if len(items) != 1 || items[0].Options[0] != answerAccept || !strings.Contains(items[0].Body, "in force at once") || !strings.Contains(items[0].Details, "+The last line.") {
		t.Fatalf("%+v", items)
	}
	if err := in.Answer(ctx, items[0].ID, items[0].Nonce, answerAccept); err != nil {
		t.Fatal(err)
	}
	if got, err := sk.WorkspaceRead(ctx, c, "tasks/z/AGENTS.local.md", true); err != nil || got != rule {
		t.Fatal(got, err)
	}
}
