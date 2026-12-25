package app

import (
	"errors"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
)

func TestStaleHeldCardDeletesNothing(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := func() time.Time { return time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC) }
	sk := skills.New(skills.MemoryRepo(now), st.Q, runnertest.New(t), skills.Deps{}, now)
	src := "import { fn } from \"popcan\"\nexport const meta = { name: \"Shop\", app: \"com.shop.example\" }\nexport const hi = fn({ why: \"Hi\" }, () => 1)\n"
	if _, err := sk.Save(ctx, "com-shop-example", scripthost.Files{"index.ts": src}, "Start", "Owner"); err != nil {
		t.Fatal(err)
	}
	answer := inbox.Resolution{Ref: "com-shop-example", Kind: inbox.KindQuestion, Decision: inbox.Answered, Answer: answerDelete}
	if why, ok := errors.AsType[*inbox.NothingError](resolveHeldCard(ctx, sk, answer)); !ok {
		t.Fatal(why)
	}
	if _, err := sk.Get(ctx, "com-shop-example"); err != nil {
		t.Fatalf("a stale card deleted an active integration: %v", err)
	}
	if _, err := st.DB.ExecContext(ctx, `UPDATE skill_apps SET state = 'paused' WHERE slug = 'com-shop-example'`); err != nil {
		t.Fatal(err)
	}
	if err := resolveHeldCard(ctx, sk, answer); err != nil {
		t.Fatal(err)
	}
	if _, err := sk.Get(ctx, "com-shop-example"); err == nil {
		t.Fatal("Delete integration on a paused skill kept it")
	}
}
