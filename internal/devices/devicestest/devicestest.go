package devicestest

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
)

type Options struct {
	Timeout time.Duration
	Prefix  string
}

func Run(t *testing.T, factory func(t *testing.T) devices.Provider) {
	RunWith(t, factory, Options{})
}

func RunWith(t *testing.T, factory func(t *testing.T) devices.Provider, o Options) {
	if o.Timeout == 0 {
		o.Timeout = 10 * time.Second
	}
	if o.Prefix == "" {
		o.Prefix = "t"
	}
	token := strings.Repeat("k", 43)
	spec := func(id string) devices.Spec {
		return devices.Spec{ID: o.Prefix + id, Name: "Test " + id, Kind: devices.Phone, SidecarToken: token, Identity: map[string]string{"model": "Test Phone", "wifi_mac": "02:00:00:12:34:56"}}
	}
	ctx := func(t *testing.T) context.Context {
		c, cancel := context.WithTimeout(t.Context(), o.Timeout)
		t.Cleanup(cancel)
		return c
	}
	waitState := func(t *testing.T, p devices.Provider, id string, want devices.State) devices.Device {
		t.Helper()
		c := ctx(t)
		for {
			d, err := p.Get(c, id)
			if err == nil && d.State == want {
				return d
			}
			select {
			case <-c.Done():
				t.Fatalf("device %s never reached %s (last %s, %v)", id, want, d.State, err)
			case <-time.After(20 * time.Millisecond):
			}
		}
	}

	t.Run("create get list", func(t *testing.T) {
		p := factory(t)
		c := ctx(t)
		s := spec("create")
		s.Kind = devices.Tablet
		s.Resources = devices.Resources{CPUMillis: 2000, MemoryMiB: 2048}
		d, err := p.Create(c, s)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = p.Delete(context.Background(), s.ID) })
		if d.ID != s.ID || d.Name != s.Name || d.Kind != devices.Tablet || d.State != devices.Stopped || d.Resources != s.Resources || d.Identity["model"] != "Test Phone" {
			t.Fatalf("%+v", d)
		}
		got, err := p.Get(c, s.ID)
		if err != nil || got.Name != s.Name || got.Created.IsZero() {
			t.Fatalf("%+v %v", got, err)
		}
		list, err := p.List(c)
		if err != nil || !slices.ContainsFunc(list, func(x devices.Device) bool { return x.ID == s.ID }) {
			t.Fatalf("%v %v", list, err)
		}
		if _, err := p.Create(c, s); !errors.Is(err, devices.ErrExists) {
			t.Fatalf("duplicate: %v", err)
		}
	})

	t.Run("hostile specs are refused and leave nothing", func(t *testing.T) {
		p := factory(t)
		c := ctx(t)
		before, _ := p.List(c)
		for _, f := range []func(*devices.Spec){
			func(s *devices.Spec) { s.ID = "../etc" },
			func(s *devices.Spec) { s.ID = "UPPER" },
			func(s *devices.Spec) { s.Name = "x\n" + strings.Repeat("y", 100) },
			func(s *devices.Spec) { s.Identity = map[string]string{"ca_certs": "x"} },
			func(s *devices.Spec) { s.Identity = map[string]string{"model": "a\nPOPCAN_SERIAL=x"} },
			func(s *devices.Spec) { s.SidecarToken = "" },
			func(s *devices.Spec) { s.Kind = "" },
		} {
			s := spec("hostile")
			f(&s)
			if _, err := p.Create(c, s); !errors.Is(err, devices.ErrInvalid) {
				t.Fatalf("%+v: %v", s, err)
			}
		}
		after, _ := p.List(c)
		if len(after) != len(before) {
			t.Fatal("a refused spec created a device")
		}
	})

	t.Run("strangers", func(t *testing.T) {
		p := factory(t)
		c := ctx(t)
		for _, id := range []string{o.Prefix + "missing", "../x", ""} {
			check := func(name string, err error) {
				if !errors.Is(err, devices.ErrNotFound) && !errors.Is(err, devices.ErrInvalid) {
					t.Fatalf("%s(%q): %v", name, id, err)
				}
			}
			_, err := p.Get(c, id)
			check("get", err)
			_, err = p.DataID(c, id)
			check("data", err)
			check("start", p.Start(c, id))
			check("stop", p.Stop(c, id))
			check("delete", p.Delete(c, id))
			check("update", p.Update(c, id, devices.Resources{}))
			_, err = p.CreateSnapshot(c, id, "x", nil)
			check("snapshot", err)
			_, err = p.ListSnapshots(c, id)
			check("snapshots", err)
			check("restore", p.RestoreSnapshot(c, id, "x"))
			check("delete snapshot", p.DeleteSnapshot(c, id, "x"))
		}
	})

	t.Run("lifecycle, events and snapshots", func(t *testing.T) {
		p := factory(t)
		c := ctx(t)
		s := spec("life")
		if _, err := p.Create(c, s); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = p.Delete(context.Background(), s.ID) })
		evc, cancel := context.WithCancel(c)
		defer cancel()
		events, err := p.Events(evc)
		if err != nil {
			t.Fatal(err)
		}
		if err := p.Start(c, s.ID); err != nil {
			t.Fatal(err)
		}
		if err := p.Start(c, s.ID); err != nil {
			t.Fatalf("second start: %v", err)
		}
		d := waitState(t, p, s.ID, devices.Running)
		if d.Endpoint == "" {
			t.Fatal("running device without endpoint")
		}
		seen := false
		for !seen {
			select {
			case e := <-events:
				seen = e.DeviceID == s.ID && e.State == devices.Running
			case <-c.Done():
				t.Fatal("no running event")
			}
		}
		if _, err := p.CreateSnapshot(c, s.ID, "live", nil); !errors.Is(err, devices.ErrState) {
			t.Fatalf("snapshot of a running device: %v", err)
		}
		if err := p.Stop(c, s.ID); err != nil {
			t.Fatal(err)
		}
		if err := p.Stop(c, s.ID); err != nil {
			t.Fatalf("second stop: %v", err)
		}
		waitState(t, p, s.ID, devices.Stopped)
		if _, err := p.CreateSnapshot(c, s.ID, "bad\nname", nil); !errors.Is(err, devices.ErrInvalid) {
			t.Fatalf("hostile snapshot name: %v", err)
		}
		snap, err := p.CreateSnapshot(c, s.ID, "Before update", nil)
		if err != nil {
			t.Fatal(err)
		}
		list, err := p.ListSnapshots(c, s.ID)
		if err != nil || len(list) != 1 || list[0].ID != snap.ID || list[0].Name != "Before update" || list[0].DeviceID != s.ID {
			t.Fatalf("%+v %v", list, err)
		}
		if err := p.Start(c, s.ID); err != nil {
			t.Fatal(err)
		}
		waitState(t, p, s.ID, devices.Running)
		if err := p.RestoreSnapshot(c, s.ID, snap.ID); !errors.Is(err, devices.ErrState) {
			t.Fatalf("restore while running: %v", err)
		}
		if err := p.Stop(c, s.ID); err != nil {
			t.Fatal(err)
		}
		waitState(t, p, s.ID, devices.Stopped)
		if err := p.RestoreSnapshot(c, s.ID, snap.ID); err != nil {
			t.Fatal(err)
		}
		if err := p.RestoreSnapshot(c, s.ID, "nosuchsnapshot"); !errors.Is(err, devices.ErrNotFound) && !errors.Is(err, devices.ErrInvalid) {
			t.Fatalf("restore unknown: %v", err)
		}
		if err := p.DeleteSnapshot(c, s.ID, snap.ID); err != nil {
			t.Fatal(err)
		}
		if list, _ := p.ListSnapshots(c, s.ID); len(list) != 0 {
			t.Fatal(list)
		}
	})

	t.Run("the name of the data", func(t *testing.T) {
		p := factory(t)
		c := ctx(t)
		s := spec("data")
		name := func() string {
			t.Helper()
			id, err := p.DataID(c, s.ID)
			if err != nil || id == "" {
				t.Fatalf("%q %v", id, err)
			}
			return id
		}
		if _, err := p.Create(c, s); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = p.Delete(context.Background(), s.ID) })
		first := name()
		peer := uint32(10028)
		one, err := p.CreateSnapshot(c, s.ID, "with", &peer)
		if err != nil || one.Peer == nil || *one.Peer != peer {
			t.Fatalf("%+v %v", one, err)
		}
		two, err := p.CreateSnapshot(c, s.ID, "without", nil)
		if err != nil || two.Peer != nil {
			t.Fatalf("%+v %v", two, err)
		}
		list, err := p.ListSnapshots(c, s.ID)
		if err != nil || len(list) != 2 {
			t.Fatalf("%+v %v", list, err)
		}
		for _, x := range list {
			if (x.Peer != nil) != (x.ID == one.ID) || x.Peer != nil && *x.Peer != peer {
				t.Fatalf("%+v", x)
			}
		}
		if err := errors.Join(p.Update(c, s.ID, devices.Resources{CPUMillis: 1500, MemoryMiB: 3072}), p.RestoreSnapshot(c, s.ID, one.ID)); err != nil {
			t.Fatal(err)
		}
		if name() != first {
			t.Fatal("the same data has another name")
		}
		if err := p.Delete(c, s.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := p.Create(c, s); err != nil {
			t.Fatal(err)
		}
		if name() == first {
			t.Fatal("new data has the old name")
		}
		if err := p.Delete(c, s.ID); err != nil {
			t.Fatal(err)
		}
		s.DataID = "../" + first
		if _, err := p.Create(c, s); !errors.Is(err, devices.ErrInvalid) {
			t.Fatal(err)
		}
		s.DataID = first
		if _, err := p.Create(c, s); err != nil {
			t.Fatal(err)
		}
		if name() != first {
			t.Fatal("data from elsewhere lost its name")
		}
	})

	t.Run("update and delete", func(t *testing.T) {
		p := factory(t)
		c := ctx(t)
		s := spec("upd")
		if _, err := p.Create(c, s); err != nil {
			t.Fatal(err)
		}
		r := devices.Resources{CPUMillis: 1500, MemoryMiB: 3072}
		if err := p.Update(c, s.ID, r); err != nil {
			t.Fatal(err)
		}
		if d, _ := p.Get(c, s.ID); d.Resources != r {
			t.Fatalf("%+v", d.Resources)
		}
		if err := p.Update(c, s.ID, devices.Resources{MemoryMiB: 10}); !errors.Is(err, devices.ErrInvalid) {
			t.Fatal(err)
		}
		if _, err := p.CreateSnapshot(c, s.ID, "keep", nil); err != nil {
			t.Fatal(err)
		}
		if err := p.Delete(c, s.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := p.Get(c, s.ID); !errors.Is(err, devices.ErrNotFound) {
			t.Fatal(err)
		}
		if _, err := p.ListSnapshots(c, s.ID); !errors.Is(err, devices.ErrNotFound) {
			t.Fatal(err)
		}
	})

	t.Run("image and storage", func(t *testing.T) {
		p := factory(t)
		c := ctx(t)
		s := spec("img")
		d, err := p.Create(c, s)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = p.Delete(context.Background(), s.ID) })
		if u, ok := p.(devices.ImageUpdater); ok {
			if d.ImageID == "" {
				t.Fatal("no image id")
			}
			ch, err := u.PullImage(c, s.ID, func(devices.Fetched) {})
			if err != nil || ch.Changed || ch.From != d.ImageID || ch.To != d.ImageID {
				t.Fatalf("pull of the same image: %+v %v", ch, err)
			}
			if _, err := u.PullImage(c, o.Prefix+"nosuch", nil); !errors.Is(err, devices.ErrNotFound) {
				t.Fatalf("pull for an unknown device: %v", err)
			}
			ch, err = u.UpdateImage(c, s.ID, "")
			if err != nil || ch.Changed || ch.From != d.ImageID || ch.To != d.ImageID {
				t.Fatalf("same image: %+v %v", ch, err)
			}
			if _, err := u.UpdateImage(c, o.Prefix+"nosuch", ""); !errors.Is(err, devices.ErrNotFound) {
				t.Fatalf("unknown: %v", err)
			}
			if err := p.Start(c, s.ID); err != nil {
				t.Fatal(err)
			}
			waitState(t, p, s.ID, devices.Running)
			if _, err := u.UpdateImage(c, s.ID, ""); !errors.Is(err, devices.ErrState) {
				t.Fatalf("running: %v", err)
			}
			if err := p.Stop(c, s.ID); err != nil {
				t.Fatal(err)
			}
			waitState(t, p, s.ID, devices.Stopped)
			if r, ok := p.(devices.ImageRemover); ok {
				if err := r.RemoveImage(c, d.ImageID); !errors.Is(err, devices.ErrState) {
					t.Fatalf("removed the image a device uses: %v", err)
				}
				if err := r.RemoveImage(c, "sha256:"+strings.Repeat("0", 64)); err != nil {
					t.Fatalf("an image that is gone: %v", err)
				}
			}
		}
		if r, ok := p.(devices.StorageReader); ok {
			n, err := r.DataUsage(c, s.ID)
			if (err != nil && !errors.Is(err, devices.ErrUnavailable)) || n < 0 {
				t.Fatalf("usage: %d %v", n, err)
			}
			if _, err := r.DataUsage(c, o.Prefix+"nosuch"); !errors.Is(err, devices.ErrNotFound) {
				t.Fatalf("unknown: %v", err)
			}
		}
		if r, ok := p.(devices.DiskReader); ok {
			u, err := r.DiskUsage(c, s.ID)
			if errors.Is(err, devices.ErrUnavailable) {
				return
			}
			if err != nil || !u.Valid() {
				t.Fatalf("disk: %+v %v", u, err)
			}
			if !slices.ContainsFunc(u.Devices, func(d devices.DeviceDisk) bool { return d.ID == s.ID }) {
				t.Fatalf("disk lists no %s: %+v", s.ID, u.Devices)
			}
			if u, err := r.DiskUsage(c, o.Prefix+"nosuch"); err != nil || !u.Valid() {
				t.Fatalf("disk keeping an unknown id: %+v %v", u, err)
			}
		}
	})
}
