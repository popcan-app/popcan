//go:build network

package publicpage_test

import (
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/npmget"
	"github.com/popcan-app/popcan/internal/publicpage"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/storetest"
)

func TestTheRealReactBuildsAPage(t *testing.T) {
	st, err := store.Open(t.Context(), storetest.File(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	engine := runnertest.New(t)
	builder, _ := engine.(publicpage.Builder)
	pages := publicpage.New(publicpage.Options{
		Q: st.Q, Builder: builder, Packages: npmget.New(npmget.Options{Dir: t.TempDir(), Q: st.Q}),
		Skills: skills.New(skills.MemoryRepo(time.Now), st.Q, engine, skills.Deps{}, time.Now),
	})
	if err := pages.Keep(t.Context(), map[string]string{"poll": publicpage.Poll, "countdown": publicpage.Countdown}); err != nil {
		t.Fatal(err)
	}
	p, err := pages.Get(t.Context(), "poll")
	if err != nil {
		t.Fatal(err)
	}
	head, _, _ := strings.Cut(p.Browser, "*/")
	if !strings.Contains(head, "react-dom@"+publicpage.React) || !strings.Contains(head, "Permission is hereby granted") {
		t.Fatalf("notice %q", head)
	}
	p, err = pages.Get(t.Context(), "countdown")
	if err != nil || !strings.Contains(p.Browser, "canvas-confetti@1.9.3") || len(p.Browser) > 400<<10 {
		t.Fatalf("%d bytes, %v", len(p.Browser), err)
	}
}
