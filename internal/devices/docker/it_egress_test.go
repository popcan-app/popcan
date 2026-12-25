//go:build it

package docker

import (
	"context"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"testing"
)

func TestITAHelperKeepsItsAddress(t *testing.T) {
	image := os.Getenv("POPCAN_IT_SIDECAR_IMAGE")
	if os.Getenv("POPCAN_IT_BACKUP") == "" {
		t.Skip("POPCAN_IT_BACKUP is not set (scripts/it-backup.sh runs this test in a container)")
	}
	const network = "popcan-it-keeps"
	self := ""
	p := New(func(context.Context) Config { return Config{Network: network, Self: self, Keeps: true} }, nil)
	_, e := p.config(t.Context())
	remove := func(kind, name string) {
		_ = e.do(context.Background(), http.MethodDelete, "/"+kind+"/"+name, url.Values{"force": {"1"}, "v": {"1"}}, nil, nil)
	}
	if err := e.createInternal(t.Context(), network, nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { remove("networks", network) })
	address := func(name string) netip.Addr {
		t.Helper()
		body := map[string]any{"Image": image, "OpenStdin": true, "Entrypoint": []string{"/bin/sh", "-c", "read -r x"}}
		if err := e.do(t.Context(), http.MethodPost, "/containers/create", url.Values{"name": {name}}, body, nil); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { remove("containers", name) })
		if err := e.do(t.Context(), http.MethodPost, "/containers/"+name+"/start", nil, nil, nil); err != nil {
			t.Fatal(err)
		}
		self = name
		a, err := p.EgressAddr(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		t.Log(name, a)
		return a
	}
	first := address("popcan-it-keeps-1")
	if beside := address("popcan-it-keeps-2"); beside == first {
		t.Fatal("two have one address", first)
	}
	remove("containers", "popcan-it-keeps-1")
	if next := address("popcan-it-keeps-3"); next != first {
		t.Fatalf("the next helper is at %s, not %s", next, first)
	}
	_, e = p.config(t.Context())
	if want := p.keptAddr(t.Context(), Config{Network: network}, e); first != want {
		t.Fatalf("%s is not the last one, %s", first, want)
	}
}
