package machinetest

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httputil"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/engine/restic"
	"github.com/popcan-app/popcan/internal/backup/enginetest"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
)

// Disk is the fake provider with the data of its phone in folders, for backups with the real program.
type Disk struct {
	*fake.Provider
	// Run is told of every run of the program before it starts.
	Run func(engine.Command)

	root, program, cache string
	mu                   sync.Mutex
}

var _ devices.VolumeKeeper = (*Disk)(nil)

func NewDisk(t testing.TB) *Disk {
	t.Helper()
	d := &Disk{Provider: fake.New(nil), root: t.TempDir(), cache: t.TempDir(), program: enginetest.Program(t, restic.Version), Run: func(engine.Command) {}}
	t.Cleanup(func() { _ = d.Close() })
	return d
}

func (d *Disk) at(volume string) string { return filepath.Join(d.root, volume) }

// Data is the folder with the files of the phone.
func (d *Disk) Data(id string) string {
	at := filepath.Join(d.at(d.DataVolume(id)), engine.VolumeFolder)
	_ = os.MkdirAll(at, 0o700)
	return at
}

// Copies are the ids of all copies.
func (d *Disk) Copies(id string) (out []string) {
	list, _ := d.ListSnapshots(context.Background(), id)
	for _, s := range list {
		out = append(out, s.ID)
	}
	return out
}

func (d *Disk) copy(from, to string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := os.RemoveAll(d.at(to)); err != nil {
		return err
	}
	return os.CopyFS(d.at(to), os.DirFS(d.at(from)))
}

func (d *Disk) CreateSnapshot(ctx context.Context, id, name string, peer *uint32) (devices.Snapshot, error) {
	s, err := d.Provider.CreateSnapshot(ctx, id, name, peer)
	if err != nil {
		return s, err
	}
	d.Data(id)
	return s, d.copy(d.DataVolume(id), d.SnapshotVolume(id, s.ID))
}

func (d *Disk) EmptySnapshot(ctx context.Context, id, name string, peer *uint32) (devices.Snapshot, error) {
	s, err := d.Provider.EmptySnapshot(ctx, id, name, peer)
	if err != nil {
		return s, err
	}
	return s, os.MkdirAll(filepath.Join(d.at(d.SnapshotVolume(id, s.ID)), engine.VolumeFolder), 0o700)
}

func (d *Disk) RestoreSnapshot(ctx context.Context, id, snap string) error {
	if err := d.Provider.RestoreSnapshot(ctx, id, snap); err != nil {
		return err
	}
	return d.copy(d.SnapshotVolume(id, snap), d.DataVolume(id))
}

func (d *Disk) DeleteSnapshot(ctx context.Context, id, snap string) error {
	return errors.Join(d.Provider.DeleteSnapshot(ctx, id, snap), os.RemoveAll(d.at(d.SnapshotVolume(id, snap))))
}

// Backups is restic beside the phone. dial is its only way to the main machine; without one it has the network.
func (d *Disk) Backups(dial func(ctx context.Context, address string) (net.Conn, error)) engine.Engine {
	return restic.New(through{d, dial})
}

type through struct {
	d    *Disk
	dial func(ctx context.Context, address string) (net.Conn, error)
}

func (r through) Run(ctx context.Context, c engine.Command) (int, error) {
	volumes := map[string]string{}
	for _, m := range c.Mounts {
		if m.Volume != "" {
			volumes[m.Volume] = r.d.at(m.Volume)
		}
	}
	if r.dial != nil {
		l, err := (&net.ListenConfig{}).Listen(ctx, "tcp", "127.0.0.1:0")
		if err != nil {
			return 0, engine.ErrCannotRun
		}
		way := &http.Transport{DisableCompression: true, DialContext: func(ctx context.Context, _, address string) (net.Conn, error) { return r.dial(ctx, address) }}
		defer way.CloseIdleConnections()
		proxy := &http.Server{Handler: &httputil.ReverseProxy{Transport: way, Rewrite: func(*httputil.ProxyRequest) {}}, ReadHeaderTimeout: time.Minute}
		defer func() { _ = proxy.Close() }()
		go func() { _ = proxy.Serve(l) }()
		c.Env = append(c.Env, engine.Var{Name: "HTTP_PROXY", Value: engine.Text("http://" + l.Addr().String())})
	}
	r.d.Run(c)
	return enginetest.Local{Program: r.d.program, Cache: r.d.cache, Volumes: volumes}.Run(ctx, c)
}
