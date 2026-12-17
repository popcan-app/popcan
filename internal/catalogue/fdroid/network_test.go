//go:build network

package fdroid

import (
	"context"
	"runtime"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/appupdates"
	"github.com/popcan-app/popcan/internal/catalogue"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/store"
)

func TestTheRealIndex(t *testing.T) {
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	up := appupdates.New(st.Q, nil, time.Now, func(context.Context) ([]deviceapi.Package, error) { return nil, nil })
	runtime.GC()
	var before, now runtime.MemStats
	runtime.ReadMemStats(&before)
	s := New(Options{ID: "fdroid", Name: "F-Droid", Base: Main, Dir: t.TempDir(), Repo: up, Now: time.Now})
	defer s.Close()
	stop := make(chan struct{})
	peak := make(chan uint64)
	go func() {
		var top uint64
		tick := time.NewTicker(50 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				peak <- top
				return
			case <-tick.C:
				var m runtime.MemStats
				runtime.ReadMemStats(&m)
				top = max(top, m.HeapAlloc)
			}
		}
	}()
	at := time.Now()
	err = s.Refresh(t.Context())
	close(stop)
	top := <-peak
	if err != nil {
		t.Fatal(err)
	}
	runtime.GC()
	runtime.ReadMemStats(&now)
	t.Logf("%d apps in %s, %d KiB on disk, %d KiB kept, %d KiB at the peak", s.Info(t.Context()).Apps, time.Since(at).Round(time.Second), s.head.Size>>10, (now.HeapAlloc-before.HeapAlloc)>>10, (top-before.HeapAlloc)>>10)
	p, err := s.Search(t.Context(), catalogue.Query{Text: "f-droid"})
	if err != nil || len(p.Items) == 0 {
		t.Fatal(p, err)
	}
	at = time.Now()
	for _, l := range s.head.Lines {
		if _, err := s.App(t.Context(), l.Package); err != nil {
			t.Errorf("%s: %v", l.Package, err)
		}
	}
	t.Logf("every page read in %s", time.Since(at).Round(time.Millisecond))
}
