package cloudtest

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/engine/restic"
	"github.com/popcan-app/popcan/internal/backup/enginetest"
	"github.com/popcan-app/popcan/internal/backup/rest"
)

// Way is what the proxy of a run is for a program without a container: the only way to the door.
func Way(t testing.TB, d *rest.Door) engine.Var {
	t.Helper()
	through := &http.Transport{DisableCompression: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) { return d.Dial(ctx) }}
	t.Cleanup(through.CloseIdleConnections)
	srv := httptest.NewServer(&httputil.ReverseProxy{Transport: through, Rewrite: func(*httputil.ProxyRequest) {}})
	t.Cleanup(srv.Close)
	return engine.Var{Name: "HTTP_PROXY", Value: engine.Text(srv.URL)}
}

// Reach is the way of the program to an area.
func Reach(r *rest.Run, way engine.Var) engine.Reach {
	return engine.Reach{URL: r.URL(), Env: []engine.Var{way}, Ends: []engine.End{{Host: rest.Host, Port: rest.Port}}, Pack: 64, Why: r.Why}
}

// Engine runs the suite of the engine against a drive. under is where its folder lies in the world.
func Engine(t *testing.T, under string, start Start) {
	t.Helper()
	program := enginetest.Program(t, restic.Version)
	enginetest.Run(t, func(t *testing.T) enginetest.Fixture {
		w, drive := start(t)
		door := rest.New(time.Now)
		t.Cleanup(door.Close)
		way := Way(t, door)
		in := func(a engine.Area) string { return under + "popcan-aaaaaaaa/" + a.Name + "/" }
		change := func(a engine.Area, folder string, do func(b []byte) []byte) {
			at, most := "", -1
			for _, p := range w.Paths() {
				if b, _ := w.Get(p); strings.HasPrefix(p, in(a)+folder) && len(b) > most {
					at, most = p, len(b)
				}
			}
			if at == "" {
				t.Fatal("nothing to change in", in(a)+folder, w.Paths())
			}
			b, _ := w.Get(at)
			if b = do(b); b == nil {
				w.Delete(at)
			} else {
				w.Put(at, b)
			}
		}
		e := restic.New(enginetest.Local{Program: program, Cache: t.TempDir()})
		return enginetest.Fixture{
			Engine: e, Near: enginetest.Folders(t, e).Area,
			Area: func(name string) engine.Area {
				f, err := drive().Area(t.Context(), "popcan-aaaaaaaa/"+name)
				must(t, err)
				return engine.Area{Name: name, Key: engine.NewSecret("key of all"), Reach: Reach(door.Open(f), way)}
			},
			Damage: func(a engine.Area) { change(a, "data/", func([]byte) []byte { return nil }) },
			Rot: func(a engine.Area) {
				change(a, "data/", func(b []byte) []byte { b = append([]byte{}, b...); b[len(b)/3] ^= 1; return b })
			},
			Spoil: func(a engine.Area, id string) {
				change(a, "snapshots/"+id, func([]byte) []byte { return make([]byte, 300) })
			},
			LoseKey: func(a engine.Area, id string) func() {
				at := in(a) + "keys/" + id
				b, ok := w.Get(at)
				if !ok {
					t.Fatal("no key", at)
				}
				w.Delete(at)
				return func() { w.Put(at, b) }
			},
		}
	})
}

