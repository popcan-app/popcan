package fleet

import (
	"context"
	"errors"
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
			d, err := m.Create(ctx, CreateInput{Name: "Phone", Kind: devices.Phone})
			if err != nil {
				t.Fatal(err)
			}
			if tc.running {
				if err := m.Start(ctx, d.ID); err != nil {
					t.Fatal(err)
				}
			}
			if tc.publish != "" {
				p.PublishImage(fake.DefaultImage, tc.publish, tc.healthy)
			}
			u, err := m.UpdateImage(ctx, d.ID, 5*time.Second)
			if !errors.Is(err, tc.want) || u.Changed != tc.changed || u.RolledBack != tc.rolledBack {
				t.Fatalf("%+v %v", u, err)
			}
			got, _ := m.Get(ctx, d.ID)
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
			if s, _ := m.Snapshots(ctx, d.ID); len(s) != tc.snapshots {
				t.Fatalf("snapshots %v", s)
			}
		})
	}
}

func TestUpdateImageGuards(t *testing.T) {
	m, _, _ := clocked(t)
	ctx := context.Background()
	if _, err := m.UpdateImage(ctx, "dnosuch", time.Second); !errors.Is(err, devices.ErrNotFound) {
		t.Fatal(err)
	}
	d, err := m.Create(ctx, CreateInput{Name: "Phone", Kind: devices.Phone})
	if err != nil {
		t.Fatal(err)
	}
	m.updating.Store(d.ID, struct{}{})
	if _, err := m.UpdateImage(ctx, d.ID, time.Second); !errors.Is(err, devices.ErrState) {
		t.Fatalf("concurrent update: %v", err)
	}
	m.updating.Delete(d.ID)
	if n, err := m.DataUsage(ctx, d.ID); err != nil || n <= 0 {
		t.Fatal(n, err)
	}
}
