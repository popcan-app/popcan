//go:build it

package docker

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"net/netip"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup/clouds"
	"github.com/popcan-app/popcan/internal/backup/clouds/cloudtest"
	"github.com/popcan-app/popcan/internal/backup/clouds/dropbox"
	"github.com/popcan-app/popcan/internal/backup/clouds/dropbox/dropboxtest"
	"github.com/popcan-app/popcan/internal/backup/clouds/google"
	"github.com/popcan-app/popcan/internal/backup/clouds/google/googletest"
	"github.com/popcan-app/popcan/internal/backup/clouds/onedrive"
	"github.com/popcan-app/popcan/internal/backup/clouds/onedrive/onedrivetest"
	"github.com/popcan-app/popcan/internal/backup/doors"
	backup "github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/engine/restic"
	"github.com/popcan-app/popcan/internal/backup/enginetest"
	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/backup/rest"
	"github.com/popcan-app/popcan/internal/backup/webdav/webdavtest"
)

// TestITResticBehindTheDoor has restic in its container reach small clouds through the fence and the door in this process.
func TestITResticBehindTheDoor(t *testing.T) {
	root := itFolder(t, "doors")
	t.Setenv("TMPDIR", root)
	for _, c := range []struct {
		kind  places.Kind
		world *cloudtest.World
		open  func(*http.Client) clouds.Provider
		who   string
	}{
		{places.KindGoogle, googletest.New(t), google.New, googletest.Account},
		{places.KindDropbox, dropboxtest.New(t), dropbox.New, dropboxtest.Account},
		{places.KindOneDrive, onedrivetest.New(t), onedrive.New, onedrivetest.Account},
		{places.KindWebDAV, webdavtest.New(t, true), nil, ""},
	} {
		t.Run(string(c.kind), func(t *testing.T) {
			door := rest.New(time.Now)
			defer door.Close()
			o := doors.Options{
				Door: door, Cloud: c.world.Client(), WebDAV: func(string) *http.Client { return c.world.Client() }, Now: time.Now,
				Allow: func(netip.Addr) bool { return true }, Renew: func(string, backup.Secret, backup.Secret) error { return places.ErrNotFound },
				Providers: map[clouds.Cloud]clouds.Provider{}, Clients: map[clouds.Cloud]clouds.Client{},
			}
			p := places.Place{Name: "Far", Kind: c.kind}
			if c.open != nil {
				o.Providers[clouds.Cloud(c.kind)], o.Clients[clouds.Cloud(c.kind)] = c.open(c.world.Client()), clouds.Client{ID: "it"}
				p.Account, p.Grant = c.who, backup.NewSecret(c.world.Auth.Grant())
			} else {
				p.Address, p.User, p.Password = "https://cloud.example.com", webdavtest.User, backup.NewSecret(webdavtest.Password)
			}
			b := itBackups(t, "it-doors").Through(func(ctx context.Context, address string) (net.Conn, error) {
				if address != net.JoinHostPort(rest.Host, strconv.Itoa(rest.Port)) {
					t.Errorf("the run asks for %s", address)
				}
				return door.Dial(ctx)
			}, 0)
			book, err := places.Open(places.Options{
				Keys: filepath.Join(root, string(c.kind), "keys"), Areas: filepath.Join(root, string(c.kind), "areas"), Disks: filepath.Join(root, "disks"), Doors: doors.New(o),
			})
			if err != nil {
				t.Fatal(err)
			}
			e, key := restic.New(b), backup.NewSecret("the common key")
			var got places.Tried
			at := time.Now()
			p, err = book.Save(t.Context(), p, func(ctx context.Context, p places.Place) (err error) {
				got, err = book.Try(ctx, e, p, places.Trial{Thing: "popcan", Key: key})
				return err
			})
			if err != nil || !got.Made || got.KeepsAll {
				t.Fatalf("%+v %v", got, err)
			}
			t.Log("the test of the place took", time.Since(at).Round(10*time.Millisecond))
			a, err := book.Area(t.Context(), p, "popcan", key, got.Hint)
			if err != nil {
				t.Fatal(err)
			}
			enginetest.Trip(t, e, a)
			if err := func() error { _, err := e.Check(t.Context(), a, 1, 1); return err }(); err != nil {
				t.Error(err)
			}
			for _, name := range c.world.Paths() {
				if b, _ := c.world.Get(name); bytes.Contains(b, []byte("the common key")) {
					t.Errorf("%s has the key in it", name)
				}
			}
			if n := itContainers(t, b); n != 0 {
				t.Errorf("%d containers stay", n)
			}
		})
	}
}
