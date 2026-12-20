package npmget

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost"
)

func TestHeldKeysGoWhenNobodyHoldsThem(t *testing.T) {
	s := New(Options{})
	var wg sync.WaitGroup
	for i := range 50 {
		wg.Go(func() {
			done := s.hold(strings.Repeat("k", i%5+1))
			done()
		})
	}
	wg.Wait()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.keys) != 0 {
		t.Fatalf("%d keys are kept", len(s.keys))
	}
}

func TestTheRegistryIsReachedOnPublicAddressesOnly(t *testing.T) {
	hit := false
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hit = true }))
	defer srv.Close()
	reg, err := newRegistry(srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = reg.packument(t.Context(), "a")
	if !errors.Is(err, ErrRefused) || errors.Is(err, scripthost.ErrUnavailable) || !strings.Contains(err.Error(), "private") {
		t.Fatalf("got %v", err)
	}
	if hit {
		t.Fatal("the server on loopback was asked")
	}
}

func TestMemoryKeepsTheRecentBundlesWithinItsBytes(t *testing.T) {
	m := memory{most: 10, code: map[string]string{}}
	m.put("a", "aaaa")
	m.put("b", "bbbb")
	if _, ok := m.get("a"); !ok {
		t.Fatal("a is gone")
	}
	m.put("c", "cccc")
	if _, ok := m.get("b"); ok {
		t.Fatal("the least recently used stays")
	}
	m.put("big", strings.Repeat("x", 11))
	if _, ok := m.get("big"); ok || m.size > m.most {
		t.Fatalf("over the bytes: %d", m.size)
	}
	m.drop("a")
	if _, ok := m.get("a"); ok || m.size != 4 {
		t.Fatalf("drop: %d", m.size)
	}
}
