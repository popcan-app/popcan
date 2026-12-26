package docker

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/devices"
)

func TestOwn(t *testing.T) {
	t.Parallel()
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/version" {
			_, _ = w.Write([]byte(`{"ApiVersion":"1.47"}`))
			return
		}
		if !strings.HasSuffix(r.URL.Path, "/containers/self/json") {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"Id":"c1","HostConfig":{"NetworkMode":"bridge","RestartPolicy":{"Name":"unless-stopped"},"PortBindings":{
			"8080/tcp":[{"HostIp":"127.0.0.1","HostPort":"9000"},{"HostIp":"","HostPort":"9001"},{"HostIp":"","HostPort":"x"}],"20000/udp":[{"HostIp":"0.0.0.0","HostPort":"20000"}]}}}`))
	}))
	defer hs.Close()
	own, err := provider(hs.URL, func(c *Config) { c.Self = "self" }).Own(t.Context())
	want := []netip.AddrPort{netip.MustParseAddrPort("127.0.0.1:9000"), netip.MustParseAddrPort("0.0.0.0:9001")}
	if err != nil || !own.Restarts || own.HostNetwork || len(own.Ports) != 1 || !slices.Equal(own.Ports[8080], want) {
		t.Fatalf("%+v %v", own, err)
	}
	if _, err := provider(hs.URL, func(c *Config) { c.Self = "" }).Own(t.Context()); !errors.Is(err, devices.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestTheDigestOfTheServersOwnImage(t *testing.T) {
	t.Parallel()
	digests := `"ghcr.io/somebody/popcan@sha256:aa","ghcr.io/popcan-app/popcan@sha256:bb"`
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/version":
			_, _ = w.Write([]byte(`{"ApiVersion":"1.47","Components":[{"Name":"Podman Engine"}]}`))
		case strings.HasSuffix(r.URL.Path, "/containers/self/json"):
			_, _ = w.Write([]byte(`{"Id":"c1","Image":"sha256:cc"}`))
		case strings.HasSuffix(r.URL.Path, "/libpod/images/sha256:cc/json"):
			_, _ = w.Write([]byte(`{"Digest":"sha256:ab"}`))
		case strings.HasSuffix(r.URL.Path, "/images/sha256:cc/json"):
			_, _ = w.Write([]byte(`{"Id":"sha256:cc","RepoDigests":[` + digests + `]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer hs.Close()
	p := provider(hs.URL, func(c *Config) { c.Self = "self" })
	if d, err := p.OwnDigest(t.Context()); err != nil || d != "sha256:bb" {
		t.Fatal(d, err)
	}
	digests = `"ghcr.io/popcan-app/popcan@sha256:ab","ghcr.io/popcan-app/popcan@sha256:bb"`
	if d, err := p.OwnDigest(t.Context()); err != nil || d != "sha256:bb" {
		t.Fatal("the image of one processor alone:", d, err)
	}
	digests = `"ghcr.io/somebody/popcan@sha256:aa"`
	if d, err := p.OwnDigest(t.Context()); !errors.Is(err, devices.ErrNotFound) {
		t.Fatal(d, err)
	}
}
