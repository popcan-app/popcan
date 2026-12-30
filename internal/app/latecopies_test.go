package app

import (
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store/db"
)

func (d *door) openFrom(t *testing.T, sender string) []inbox.InboxItem {
	t.Helper()
	all, _, err := d.a.Surfaces.Inbox.List(t.Context(), inbox.FilterAll, "", 50)
	if err != nil {
		t.Fatal(err)
	}
	var out []inbox.InboxItem
	for _, x := range all {
		if x.Sender == "Backups" && strings.HasPrefix(x.Title, sender) {
			out = append(out, x)
		}
	}
	return out
}

func TestOneMessageAboutEverythingLate(t *testing.T) {
	t.Parallel()
	d, ctx := openDoor(t), t.Context()
	last := time.Date(2026, 12, 3, 12, 0, 0, 0, time.Local)
	late := []backup.LateThing{{Thing: "popcan", Last: last.Unix()}, {Thing: "app", Name: "Immich"}, {Thing: "shared", Name: "attic"}}
	const title = "Nothing new was backed up"
	if err := d.a.tellLate(ctx, late, false); err != nil || len(d.openFrom(t, title)) != 0 {
		t.Fatalf("the owner is called again within a day: %v", err)
	}
	for range 2 {
		if err := d.a.tellLate(ctx, late, true); err != nil {
			t.Fatal(err)
		}
	}
	got := d.openFrom(t, title)
	if len(got) != 1 {
		t.Fatalf("%d messages", len(got))
	}
	for _, want := range []string{"Popcan: last backed up on 3 December 2026", "Immich", "The shared folders on ", "no backup yet"} {
		if !strings.Contains(got[0].Body, want) {
			t.Errorf("%q is not in %q", want, got[0].Body)
		}
	}
	if err := d.a.tellLate(ctx, late[1:2], false); err != nil {
		t.Fatal(err)
	}
	if got = d.openFrom(t, title); len(got) != 1 || strings.Contains(got[0].Body, "Popcan:") {
		t.Fatalf("%+v", got)
	}
	if err := d.a.tellLate(ctx, nil, false); err != nil {
		t.Fatal(err)
	}
	if n, err := d.a.Store.Q.InboxSenderOpen(ctx, db.InboxSenderOpenParams{Kind: "info", SenderKey: lateSender}); err == nil {
		t.Fatalf("still open: %+v", n)
	}
}

func TestSharedFoldersOfAppsAreNamedOnce(t *testing.T) {
	t.Parallel()
	d, ctx := withApp(t, ownOf{}, ""), t.Context()
	b, err := spec.Encode(spec.Plan{App: "notes", Title: "Notes", Folders: []spec.Folder{{Kind: spec.Shared, Name: "photos"}, {Kind: spec.Shared, Name: "."}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.a.Store.Q.ServerAppPlanPut(ctx, db.ServerAppPlanPutParams{App: "notes", Hash: "h", Plan: string(b), CreatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := d.a.tellUnkept(ctx); err != nil {
			t.Fatal(err)
		}
	}
	got := d.openFrom(t, "Shared folders are in no backup")
	if len(got) != 1 || !strings.Contains(got[0].Body, "photos") {
		t.Fatalf("%+v", got)
	}
}

func TestWhatIsThereToBackUp(t *testing.T) {
	t.Parallel()
	d, ctx := withApp(t, ownOf{}, ""), t.Context()
	app := backup.ThingOfApp("notes")
	d.turn(t, "false")
	if got, err := d.a.keptThings(ctx); err != nil || len(got) != 0 {
		t.Fatalf("server apps are off: %v %v", got, err)
	}
	if err := d.a.Settings.Set(ctx, serverapps.Setting, "true"); err != nil {
		t.Fatal(err)
	}
	if got, err := d.a.keptThings(ctx); err != nil || got[app].Name != "Notes" || len(got) != 1 {
		t.Fatalf("%v %v", got, err)
	}
}
