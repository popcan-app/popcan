package inbox

import (
	"context"
	"testing"

	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/auth"
)

func TestACopyIsASenderOfItsOwn(t *testing.T) {
	t.Parallel()
	s, _ := newSvc(t)
	ctx := t.Context()
	post := func(app, key string) string {
		id, err := s.Notify(ctx, Notification{App: app, AppLabel: "Chat", Key: key, Title: "Ann", Body: "Hello " + key})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	const app = "com.example.chat"
	post(app, "0|a")
	copied := post(app+"@10", "10|a")
	it, err := s.Get(ctx, copied)
	if err != nil || it.App() != app+"@10" || !it.Of([]string{app}) || it.Of([]string{"com.example"}) {
		t.Fatalf("%+v %v", it, err)
	}
	for f, want := range map[string]int{"": 2, app: 1, app + "@10": 1, app + "@11": 0} {
		if l, err := s.RecentNotifications(ctx, RecentFilter{App: f}); err != nil || len(l) != want {
			t.Errorf("%q: %+v %v", f, l, err)
		}
	}
	if err := s.Mute(ctx, copied); err != nil {
		t.Fatal(err)
	}
	if post(app+"@10", "10|b") != "" || post(app, "0|b") == "" || post(app+"@110", "110|b") == "" {
		t.Fatal("a mute did not keep to its copy")
	}
	if err := s.SetAppForwarding(ctx, app+"@110", "", false); err != nil {
		t.Fatal(err)
	}
	if err := s.UnmuteCopies(ctx, 10); err != nil {
		t.Fatal(err)
	}
	ten, _ := s.AppForwarding(ctx, app+"@10")
	other, _ := s.AppForwarding(ctx, app+"@110")
	if !ten || other {
		t.Fatalf("the mutes of a removed profile: %v %v", ten, other)
	}
}

func TestACopyOfAKeptAppIsKeptToo(t *testing.T) {
	t.Parallel()
	s, _ := newSvc(t)
	s.Limit(func(ctx context.Context) agentpolicy.Policy {
		return agentpolicy.Policy{Working: true, Read: agentpolicy.ReadAll}
	}, func(context.Context) []string { return []string{"com.example.bank"} })
	for _, app := range []string{"com.example.bank", "com.example.bank@10", "com.example.shop@10"} {
		if _, err := s.Notify(t.Context(), Notification{App: app, AppLabel: app, Key: app, Title: "Hello", Body: "There"}); err != nil {
			t.Fatal(err)
		}
	}
	ctx := api.WithPrincipal(t.Context(), auth.Principal{Kind: "token"})
	l, _, err := s.List(ctx, FilterAll, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, it := range l {
		if it, ok := s.shown(ctx, it); ok {
			n++
			if it.App() != "com.example.shop@10" {
				t.Errorf("shown: %s", it.App())
			}
		}
	}
	if n != 1 {
		t.Fatalf("%d shown", n)
	}
}
