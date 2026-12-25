package docker

import (
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// Closing any test server closes the idle connections of the transport that clients share by default. One is idle for a
// moment before the answer it brought is handed over, and that request then failed.
func TestTheEngineSharesItsConnectionsWithNobody(t *testing.T) {
	t.Parallel()
	var opened atomic.Int32
	hs := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	hs.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			opened.Add(1)
		}
	}
	hs.Start()
	defer hs.Close()
	e := newEngine(hs.URL)
	e.version = apiVersion
	for range 3 {
		if err := e.do(t.Context(), http.MethodPost, "/containers/a/start", nil, nil, nil); err != nil {
			t.Fatal(err)
		}
		http.DefaultClient.CloseIdleConnections()
	}
	if n := opened.Load(); n != 1 {
		t.Fatalf("%d connections for three requests one after another", n)
	}
}
