package app

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/agentcli/claude"
	"github.com/popcan-app/popcan/internal/settings"
	"github.com/popcan-app/popcan/internal/store/db"
)

type keptImages struct {
	refs  []string
	calls int
	err   error
}

func (k *keptImages) KeepImages(_ context.Context, refs []string) error {
	k.calls++
	k.refs = refs
	return k.err
}

func TestTheServerKeepsTheImagesItRuns(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx := t.Context()
	if err := e.a.keepImages(ctx); err != nil {
		t.Fatal("a server without an engine has nothing to keep", err)
	}
	k := &keptImages{}
	e.a.images = k
	if _, err := e.a.upkeepCleanup(ctx); err != nil || k.calls != 1 {
		t.Fatal("service time keeps no images", k.calls, err)
	}
	device := e.a.Settings.Get(ctx, "devices.image")
	if !slices.Contains(k.refs, settings.AgentsImage) || !slices.Contains(k.refs, device) || slices.Contains(k.refs, settings.ShellImage) {
		t.Fatal(k.refs)
	}
	if err := e.a.Settings.Set(ctx, "agents.image", "example.test/own:1"); err != nil {
		t.Fatal(err)
	}
	if err := e.a.Store.Q.InsertAgentConnection(ctx, db.InsertAgentConnectionParams{ID: "conn_cli", Name: "CLI", Kind: agent.KindExternal, Provider: claude.New().Info().ID}); err != nil {
		t.Fatal(err)
	}
	e.a.keepImagesOnceUp(ctx)
	for _, want := range []string{"example.test/own:1", settings.ShellImage, claude.New().Recipe().Image} {
		if !slices.Contains(k.refs, want) {
			t.Errorf("%s is not kept: %v", want, k.refs)
		}
	}
	if slices.Contains(k.refs, settings.AgentsImage) {
		t.Error("an image that is no longer set is kept")
	}
	k.err = errors.New("away")
	if _, err := e.a.upkeepCleanup(ctx); err == nil {
		t.Error("a failure is not told")
	}
}
