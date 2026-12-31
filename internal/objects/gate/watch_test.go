package gate

import (
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/objects/objectstest"
)

type counts struct{ began, ended atomic.Int64 }

func (c *counts) Begin(string)     { c.began.Add(1) }
func (c *counts) End(string, bool) { c.ended.Add(1) }

// TestAWatchThatEndsAsAWriteBegins: a bucket that moves takes no write its move does not hear of.
func TestAWatchThatEndsAsAWriteBegins(t *testing.T) {
	t.Parallel()
	for name, moving := range map[string]bool{"moving": true, "the move is over": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := objectstest.NewWorld()
			s := w.Add(objects.Storage{ID: "sto_a"}, "files")
			w.Set(objects.Bucket{Name: "files", At: objects.Side{Storage: "sto_a", Bucket: "files", Gen: 1}, Moving: moving})
			g := New(Options{Table: w, Storages: w, Clients: w}).(*gate)
			list := &counts{}
			g.Watch("files", list)
			r := g.room("files")
			var x *watcher
			for x = range r.watch {
			}
			x.mu.Lock()
			done := make(chan error, 1)
			go func() {
				_, err := g.Inside().Put(t.Context(), "files", "a", strings.NewReader("1"), 1, objects.Object{}, objects.Condition{})
				done <- err
			}()
			for n := 0; n == 0; n, _ = g.Busy("files") {
				time.Sleep(time.Millisecond)
			}
			r.mu.Lock()
			delete(r.watch, x)
			r.mu.Unlock()
			x.off = true
			x.mu.Unlock()
			err := <-done
			if there := s.Files("files")["a"] != ""; there == moving || moving != errors.Is(err, objects.ErrClosed) {
				t.Fatal(there, err)
			}
			if n, _ := g.Busy("files"); n != 0 || list.began.Load() != 0 || list.ended.Load() != 0 {
				t.Fatal("it is not as before", n)
			}
		})
	}
}
