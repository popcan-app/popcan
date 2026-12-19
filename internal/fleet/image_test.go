package fleet

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
)

func TestUpdateImage(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name       string
		publish    string
		healthy    bool
		running    bool
		want       error
		changed    bool
		rolledBack bool
		finalImage string
		snapshots  int
	}{
		{"up to date", "", true, true, nil, false, false, fake.DefaultImageID, 0},
		{"healthy update while running", "sha256:fake0002", true, true, nil, true, false, "sha256:fake0002", 1},
		{"healthy update while stopped", "sha256:fake0003", true, false, nil, true, false, "sha256:fake0003", 1},
		{"broken image rolls back", "sha256:fake0004", false, true, ErrUpdateFailed, true, true, fake.DefaultImageID, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, p, _ := clocked(t)
			if err := m.Start(ctx); err != nil {
				t.Fatal(err)
			}
			if !tc.running {
				if err := m.Stop(ctx); err != nil {
					t.Fatal(err)
				}
			}
			if tc.publish != "" {
				p.PublishImage(fake.DefaultImage, tc.publish, tc.healthy)
			}
			u, err := m.UpdateImage(ctx, 5*time.Second)
			if !errors.Is(err, tc.want) || u.Changed != tc.changed || u.RolledBack != tc.rolledBack {
				t.Fatalf("%+v %v", u, err)
			}
			got, _ := m.Get(ctx)
			if got.ImageID != tc.finalImage {
				t.Fatalf("image %s", got.ImageID)
			}
			wantState := devices.Stopped
			if tc.running {
				wantState = devices.Running
			}
			if got.State != wantState {
				t.Fatalf("state %s, want %s", got.State, wantState)
			}
			if s, _ := m.Snapshots(ctx); len(s) != tc.snapshots {
				t.Fatalf("snapshots %v", s)
			}
			removed := p.RemovedImages()
			if tc.changed && !tc.rolledBack && (len(removed) != 1 || removed[0] != fake.DefaultImageID) {
				t.Fatalf("old image left: removed %v", removed)
			}
			if (!tc.changed || tc.rolledBack) && len(removed) != 0 {
				t.Fatalf("removed %v", removed)
			}
		})
	}
}

func TestUpdatesKeepOneSnapshotOfTheirOwn(t *testing.T) {
	ctx := context.Background()
	m, p, _ := clocked(t)
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := m.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	mine, err := m.CreateSnapshot(ctx, "Mine")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.CreateSnapshot(ctx, " "+updateSnapshotName+" "); !errors.Is(err, devices.ErrInvalid) {
		t.Fatalf("the owner took the update snapshots' name: %v", err)
	}
	var last string
	for _, id := range []string{"sha256:fake0005", "sha256:fake0006", "sha256:fake0007"} {
		p.PublishImage(fake.DefaultImage, id, true)
		u, err := m.UpdateImage(ctx, 5*time.Second)
		if err != nil || !u.Changed || u.Snapshot == "" {
			t.Fatalf("%+v %v", u, err)
		}
		last = u.Snapshot
	}
	s, err := m.Snapshots(ctx)
	if err != nil || len(s) != 2 || !slices.ContainsFunc(s, func(x devices.Snapshot) bool { return x.ID == mine.ID }) || !slices.ContainsFunc(s, func(x devices.Snapshot) bool { return x.ID == last }) {
		t.Fatalf("%+v %v", s, err)
	}
	if got := p.RemovedImages(); !slices.Equal(got, []string{fake.DefaultImageID, "sha256:fake0005", "sha256:fake0006"}) {
		t.Fatalf("removed %v", got)
	}
}

func TestUpdateImageGuards(t *testing.T) {
	m, _, _ := clocked(t)
	ctx := context.Background()
	m.updating.Store(PhoneID, struct{}{})
	if _, err := m.UpdateImage(ctx, time.Second); !errors.Is(err, devices.ErrState) {
		t.Fatalf("concurrent update: %v", err)
	}
	m.updating.Delete(PhoneID)
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if n, err := m.DataUsage(ctx); err != nil || n <= 0 {
		t.Fatal(n, err)
	}
	if u, err := m.DiskUsage(ctx); err != nil || len(u.Devices) != 1 || u.Devices[0].ID != PhoneID || u.ImageBytes() <= 0 {
		t.Fatal(u, err)
	}
}

func TestImagePending(t *testing.T) {
	ctx := context.Background()
	m, p, _ := clocked(t)
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if pending, err := m.ImagePending(ctx); err != nil || pending {
		t.Fatal(pending, err)
	}
	p.PublishImage(fake.DefaultImage, "sha256:fake0009", true)
	if pending, err := m.ImagePending(ctx); err != nil || !pending {
		t.Fatal(pending, err)
	}
	got, _ := m.Get(ctx)
	if got.State != devices.Running || got.ImageID != fake.DefaultImageID {
		t.Fatalf("looking changed the phone: %+v", got)
	}
}
