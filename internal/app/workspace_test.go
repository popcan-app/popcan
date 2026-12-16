package app

import (
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

func TestLayoutSkills(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	dir := filepath.Join(t.TempDir(), "skills")
	r, err := git.PlainInit(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	w, err := r.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	for _, slug := range []string{"com-vinted", "weather"} {
		if err := os.MkdirAll(filepath.Join(dir, slug), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, slug, "index.ts"), []byte("export const x = 1\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Add(slug); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := w.Commit("Old", &git.CommitOptions{Author: &object.Signature{Name: "Owner", When: time.Unix(1, 0)}}); err != nil {
		t.Fatal(err)
	}
	if err := st.Q.BindSkillApp(ctx, db.BindSkillAppParams{Slug: "com-vinted", Package: "com.vinted", ChangedAt: 1}); err != nil {
		t.Fatal(err)
	}
	repo, err := skills.OpenRepo(dir, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	layoutSkills(ctx, &App{Store: st, Log: slog.New(slog.DiscardHandler)}, repo)
	for _, p := range []string{"apps/com.vinted/index.ts", "workflows/weather/index.ts", ".gitignore"} {
		if _, err := os.Stat(filepath.Join(dir, p)); err != nil {
			t.Error(err)
		}
	}
}

func TestCardsNameWhatChanged(t *testing.T) {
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
