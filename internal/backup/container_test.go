package backup

import (
	"errors"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	hereToken  = "pcs_here_0123456789012345678901234567890123"
	thereToken = "pcs_there_012345678901234567890123456789012"
)

func TestAfterABackupOfAnotherServerThePhoneCanBeReached(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		met       bool
		container string
		want, ca  string
	}{
		"this server's phone runs":                          {true, hereToken, hereToken, "here"},
		"a new server beside the phone the backup is of":    {false, thereToken, thereToken, "there"},
		"a phone made here that never answered this server": {false, hereToken, thereToken, "there"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			svc, st, data, clock := setup(t)
			put := func(token, ca string, met bool) {
				t.Helper()
				if _, err := st.DB.ExecContext(ctx, `INSERT INTO devices (id, name, kind, state, memory_mib, sidecar_token, maintenance, created_at, updated_at) VALUES ('phone', ?1, 'phone', 'running', ?2, ?3, ?4, 1, 1)
					ON CONFLICT (id) DO UPDATE SET name = excluded.name, memory_mib = excluded.memory_mib, sidecar_token = excluded.sidecar_token, maintenance = excluded.maintenance, peer_uid = NULL`, ca, 1024*len(ca), token, map[bool]string{true: "", false: `{"kind":"copy"}`}[ca == "here"]); err != nil {
					t.Fatal(err)
				}
				if met {
					if _, err := st.DB.ExecContext(ctx, "UPDATE devices SET peer_uid = 10026"); err != nil {
						t.Fatal(err)
					}
				}
				if err := st.Q.DeleteDeviceCA(ctx, fleet.PhoneID); err != nil {
					t.Fatal(err)
				}
				if err := st.Q.PutDeviceCA(ctx, db.PutDeviceCAParams{Device: fleet.PhoneID, CertPem: []byte(ca), KeyPem: []byte(ca + " key"), CreatedAt: 1}); err != nil {
					t.Fatal(err)
				}
			}
			put(thereToken, "there", true)
			if err := errors.Join(
				st.Q.ContactSyncDeviceEnsure(ctx, fleet.PhoneID),
				st.Q.ContactSyncDeviceListed(ctx, db.ContactSyncDeviceListedParams{Listed: 1, Device: fleet.PhoneID}),
				st.Q.PutDevicePackage(ctx, db.PutDevicePackageParams{Device: fleet.PhoneID, Package: "com.example.shop", Signers: "[]", SeenAt: 1}),
			); err != nil {
				t.Fatal(err)
			}
			it, err := svc.Create(ctx, "manual")
			if err != nil {
				t.Fatal(err)
			}
			put(hereToken, "here", c.met)
			if _, err := svc.Restore(ctx, it.ID, RestoreRequest{}); err != nil {
				t.Fatal(err)
			}
			_ = st.Close()
			if _, err := ApplyPending(data); err != nil {
				t.Fatal(err)
			}
			st = reopen(t, data)
			r, err := st.Q.GetDevice(ctx, fleet.PhoneID)
			if err != nil || r.SidecarToken != c.want || r.MemoryMib != int64(1024*len(c.ca)) || r.Name != "there" || r.Maintenance != "" {
				t.Fatalf("%s: %+v %v", c.ca, r, err)
			}
			sync, err := st.Q.ContactSyncDeviceGet(ctx, fleet.PhoneID)
			if apps, aerr := st.Q.HasDevicePackages(ctx, fleet.PhoneID); errors.Join(err, aerr) != nil || sync.Listed != 0 || apps != 0 {
				t.Fatalf("the phone counts as holding what the backup's phone had: %+v %d %v %v", sync, apps, err, aerr)
			}
			if ca, err := st.Q.GetDeviceCA(ctx, fleet.PhoneID); err != nil || string(ca.CertPem) != c.ca || string(ca.KeyPem) != c.ca+" key" {
				t.Fatalf("the CA is %q, want %q: %v", ca.CertPem, c.ca, err)
			}
			reach(t, st, clock, c.container, c.container == c.want)
		})
	}
}

// reach asks the phone something. A running container keeps the token it started with, a stopped one gets the row's.
func reach(t *testing.T, st *store.Store, c *clock, container string, runs bool) {
	t.Helper()
	ctx := t.Context()
	p := fake.New(c.now)
	p.SetInitial(func() deviceapitest.State {
		s, uid := deviceapitest.Default(), uint32(10030)
		s.UID, s.SocketUID = &uid, &uid
		return s
	})
	defer p.Close()
	if _, err := p.Create(ctx, devices.Spec{ID: fleet.PhoneID, Name: "Phone", Kind: devices.Phone, SidecarToken: container}); err != nil {
		t.Fatal(err)
	}
	if runs {
		if err := p.Start(ctx, fleet.PhoneID); err != nil {
			t.Fatal(err)
		}
	}
	m := fleet.New(fleet.Options{Provider: p, Queries: st.Q, Now: c.now})
	defer m.Close()
	if err := errors.Join(m.Start(ctx), m.WaitReady(ctx, 0)); err != nil {
		t.Fatal("the server cannot reach the phone", err)
	}
}
