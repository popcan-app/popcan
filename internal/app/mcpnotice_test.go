package app

import (
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/store"
)

func TestTheInboxSaysWhichMCPServerWantsASignIn(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	a, err := Build(ctx, config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.mcpSignInNotice(ctx, "notes", false)
	a.mcpSignInNotice(ctx, "tracker", true)
	all, _, err := a.Surfaces.Inbox.List(ctx, inbox.FilterAll, "", 50)
	if err != nil {
		t.Fatal(err)
	}
	var titles []string
	for _, i := range all {
		titles = append(titles, i.Title)
	}
	got := strings.Join(titles, "\n")
	if !strings.Contains(got, "Sign in to notes again") || !strings.Contains(got, "Sign in to tracker to give it more rights") {
		t.Fatalf("Inbox: %s", got)
	}
}
