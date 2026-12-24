package app

import (
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
)

func TestTheCardOfAChangeSaysWhichCheckItLoosened(t *testing.T) {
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
	src := "import { fn } from \"popcan\"\nexport const meta = { name: \"Hi\" }\nexport const hi = fn({ why: \"Hi\" }, () => {\n  assert(\"some\", 1 > 0)\n  return 1\n})\n"
	if _, err := sk.Save(ctx, "hi", scripthost.Files{"index.ts": src}, "Start", "Owner"); err != nil {
		t.Fatal(err)
	}
	rv, _ := sk.Review(ctx, "hi")
	if _, err := sk.Approve(ctx, "hi", []string{"hi"}, rv.Shown); err != nil {
		t.Fatal(err)
	}
	agent := skills.Caller{Kind: "agent", ID: "builtin", Allow: func(string) bool { return true }}
	start, _ := sk.Get(ctx, "hi")
	const weak = `assert "some" is removed or weaker`
	last := ""
	for _, step := range []struct {
		from, to string
		want     bool
	}{{"return 1", "return 2", false}, {"1 > 0", "true", true}, {"return 2", "return 3", false}} {
		src = strings.Replace(src, step.from, step.to, 1)
		if _, _, err := sk.SaveDraft(ctx, agent, "Agent", "hi", []skills.FileChange{{Path: "index.ts", Content: &src}}, false, "Edit"); err != nil {
			t.Fatal(err)
		}
		res, err := sk.ApplyDraft(ctx, agent, "Agent", "hi", "a note")
		if err != nil || !res.Applied || len(res.Reasons) != 0 {
			t.Fatal(res, err)
		}
		var it inbox.InboxItem
		items, _, _ := in.List(ctx, inbox.FilterAll, "", 10)
		for _, x := range items {
			if strings.Contains(x.Details, "+") && strings.Contains(x.Details, step.to) {
				it = x
			}
		}
		if strings.Contains(it.Body, weak) != step.want || strings.Contains(it.Body, "Needs you") || !strings.HasSuffix(it.Body, "a note") {
			t.Errorf("%s: %q", step.to, it.Body)
		}
		last = res.TreeHash
	}
	if got := sk.FixReasons(ctx, "hi", start.TreeHash, last); len(got) != 1 || got[0] != weak {
		t.Errorf("the changes together: %q", got)
	}
}
