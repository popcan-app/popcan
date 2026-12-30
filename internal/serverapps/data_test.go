package serverapps_test

import (
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps"
)

func TestTheOwnerSendsALargeFileIntoTheOwnFolder(t *testing.T) {
	t.Parallel()
	r := started(t)
	ctx := t.Context()
	in := serverapps.ServerAppDataStart{Path: "films/one.bin", Size: 4}
	if _, err := r.m.StartData(ctx, app, in); !errors.Is(err, serverapps.ErrNotFound) {
		t.Fatal(err)
	}
	r.draft(version("1"))
	if _, err := r.m.StartData(ctx, app, in); !errors.Is(err, serverapps.ErrState) {
		t.Fatal(err)
	}
	r.installed(version("1"))
	u := did[serverapps.ServerAppDataUpload](t)(r.m.StartData(ctx, app, in))
	if u.Part != serverapps.MaxDataPart || u.Done != 0 {
		t.Fatalf("%+v", u)
	}
	did[serverapps.ServerAppDataUpload](t)(r.m.PutData(ctx, app, u.ID, 0, []byte("ab")))
	if _, err := r.m.PutData(ctx, app, u.ID, 3, []byte("d")); !errors.Is(err, serverapps.ErrChanged) {
		t.Fatal(err)
	}
	if u = did[serverapps.ServerAppDataUpload](t)(r.m.DataUpload(ctx, app, u.ID)); u.Done != 2 {
		t.Fatalf("%+v", u)
	}
	did[serverapps.ServerAppDataUpload](t)(r.m.PutData(ctx, app, u.ID, 2, []byte("cd")))
	if d := did[serverapps.ServerAppData](t)(r.m.FinishData(ctx, app, u.ID)); d.Path != "films" || len(d.Entries) != 1 {
		t.Fatalf("%+v", d)
	}
	if d := did[serverapps.ServerAppData](t)(r.m.Data(ctx, app, "")); d.Path != "" || len(d.Entries) != 1 || !d.Entries[0].Folder {
		t.Fatalf("%+v", d)
	}
	if _, err := r.m.StartData(ctx, app, in); !errors.Is(err, serverapps.ErrFileThere) {
		t.Fatal(err)
	}
	if _, err := r.m.Data(ctx, app, "../other"); !errors.Is(err, serverapps.ErrInvalid) {
		t.Fatal(err)
	}
	in.Over = true
	u = did[serverapps.ServerAppDataUpload](t)(r.m.StartData(ctx, app, in))
	if err := errors.Join(r.m.StopData(ctx, app, u.ID), r.m.StopData(ctx, app, u.ID)); err != nil {
		t.Fatal(err)
	}
	if _, err := r.m.DataUpload(ctx, app, u.ID); !errors.Is(err, serverapps.ErrNotFound) {
		t.Fatal(err)
	}
}
