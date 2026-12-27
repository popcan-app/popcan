package app

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func TestSharedFoldersComeBeforeTheAppsThatUseThem(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	a := serverIn(t, t.TempDir(), "").a
	add := func(app string, kind spec.FolderKind) {
		t.Helper()
		p := spec.Plan{App: app, Folders: []spec.Folder{{Kind: kind, Name: "media", From: "web"}}}
		b, err := spec.Encode(p)
		if err != nil {
			t.Fatal(err)
		}
		for _, q := range []string{
			"INSERT INTO server_apps (id, title, plan, placement, state, since, created_at) VALUES (?, 'x', ?, 1, 'stopped', 1, 1)",
			"INSERT INTO server_app_plans (app, hash, plan, tree, created_at) VALUES (?, ?, '" + string(b) + "', 't', 1)",
		} {
			if _, err := a.Store.DB.ExecContext(ctx, q, app, "h-"+app); err != nil {
				t.Fatal(err)
			}
		}
	}
	add("files", spec.Shared)
	add("notes", spec.Own)
	machine := "m_aaaaaaaaaaaaaaaa"
	if !a.usesShared(ctx, "files") || a.usesShared(ctx, "notes") {
		t.Fatal("which app uses them")
	}
	o := &oldStore{arriving: map[string]string{"files": "bk_1", "notes": "bk_2", spec.SharedOf(""): "bk_3"}}
	b, tried := &bringer{}, map[string]time.Time{}
	free := func(context.Context, string) appWord { return wordFree }
	pass := func(why string, want ...string) {
		t.Helper()
		a.bringAppsOnce(ctx, o, b, free, tried)
		if slices.Sort(b.asked); !slices.Equal(b.asked, want) {
			t.Errorf("%s: %v", why, b.asked)
		}
	}
	pass("the first look", "notes bk_2", "shared bk_3")
	pass("the folders are on their way", "notes bk_2", "shared bk_3")
	if state, _, err := a.bringInTurn(ctx, &turned{oldStore: *o, left: backup.LeftHas}, b, "files", false); err != nil || state != "waits" {
		t.Error(state, err)
	}
	b.shared = serverapps.JobDone
	pass("they are here", "files bk_1", "notes bk_2", "shared bk_3")
	if !slices.Contains(o.arrived, spec.SharedOf("")) {
		t.Error(o.arrived)
	}
	b, tried = &bringer{shared: serverapps.JobFailed}, map[string]time.Time{}
	o.arriving = map[string]string{"files": "bk_1", spec.SharedOf(machine): "bk_4"}
	pass("they failed", "files bk_1")
	if _, err := a.Store.DB.ExecContext(ctx, "INSERT INTO machines (id, name, public_key, address, joined_at) VALUES (?, 'x', 'k', '10.0.0.2', 1)", machine); err != nil {
		t.Fatal(err)
	}
	b.shared, b.asked = "", nil
	pass("their machine is still there")
}
