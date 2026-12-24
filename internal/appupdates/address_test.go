package appupdates

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/store"
)

func TestSourcesAreReachedAtPublicAddressesOnly(t *testing.T) {
	var hits atomic.Int32
	home := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer home.Close()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s := New(st.Q, nil, time.Now, func(context.Context) ([]deviceapi.Package, error) { return nil, nil })
	for name, c := range map[string]*http.Client{"index": s.client, "file": s.files} {
		if _, _, err := fetchURL(t.Context(), c, home.URL+"/entry.json", 100); !errors.Is(err, ErrFetch) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("this machine was asked %d times", n)
	}
}
