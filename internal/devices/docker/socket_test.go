package docker

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestTheDefaultSocketFallsBackToPodmansRuntimeDirectory(t *testing.T) {
	dir, err := os.MkdirTemp("", "pc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	podman := filepath.Join(dir, "podman.sock")
	ln, err := net.Listen("unix", podman)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ApiVersion":"1.41"}`))
	})}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { srv.Close() })

	oldDefault, oldPodman := defaultSocket, podmanSocket
	defaultSocket, podmanSocket = filepath.Join(dir, "docker.sock"), podman
	t.Cleanup(func() { defaultSocket, podmanSocket = oldDefault, oldPodman })

	for _, socket := range []string{defaultSocket, "unix://" + defaultSocket} {
		if _, err := newEngine(socket).base(context.Background()); err != nil {
			t.Errorf("%s: %v", socket, err)
		}
	}
	if _, err := newEngine(filepath.Join(dir, "other.sock")).base(context.Background()); err == nil {
		t.Error("a socket set in Settings fell back to Podman's")
	}
}
