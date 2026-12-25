package app

import (
	"path/filepath"
	"testing"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

func TestAttachedFilesComeBackWithARestore(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx, svc := t.Context(), e.a.Agents.Agent
	const words = "Milk, bread"
	f, err := svc.Upload(ctx, "owner", "notes.txt", []byte(words))
	if err != nil {
		t.Fatal(err)
	}
	chat, err := svc.Create(ctx, "Shopping", agent.SourceChat, "")
	if err != nil {
		t.Fatal(err)
	}
	if n, err := e.a.Store.Q.ClaimAgentFile(ctx, db.ClaimAgentFileParams{Chat: chat.ID, ID: f.ID, Uploader: "owner"}); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	e.a.Surfaces.Backups.SetDevices(nil)
	it, err := e.a.Surfaces.Backups.Create(ctx, "manual")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(ctx, chat.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.File(ctx, chat.ID, f.ID); err == nil {
		t.Fatal("a file outlived its chat")
	}
	if _, err := e.a.Surfaces.Backups.Restore(ctx, it.ID, backup.RestoreRequest{}); err != nil {
		t.Fatal(err)
	}
	if err := e.a.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := backup.ApplyPending(e.dir); err != nil {
		t.Fatal(err)
	}
	a, err := Build(ctx, config.Config{DataDir: e.dir, Listen: ":0"}, filepath.Join(e.dir, "popcan.db"), store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	got, data, err := a.Agents.Agent.File(ctx, chat.ID, f.ID)
	if err != nil || got != f || string(data) != words {
		t.Fatalf("%+v %q %v", got, data, err)
	}
}
