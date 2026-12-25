package docker

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/tunnel/fence"
)

const (
	helperImage = "example.com/helper@sha256:" + "abababababababababababababababababababababababababababababababab"
	helperKey   = "the-tunnels-key"
)

type tunnelEngine struct {
	runnerEngine
	exits bool
}

func (f *tunnelEngine) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, apiVersion)
	switch {
	case strings.HasSuffix(path, "/wait"):
		if !f.exits {
			<-r.Context().Done()
			return
		}
		_, _ = w.Write([]byte(`{"StatusCode":1}`))
	case path == "/containers/json":
		role := "fence"
		if strings.Contains(r.URL.Query().Get("filters"), "helper") {
			role = "helper"
		}
		f.runnerEngine.ServeHTTP(httptest.NewRecorder(), r)
		writeJSON(w, 200, []map[string]any{{"Id": "old-" + role}})
	default:
		f.runnerEngine.ServeHTTP(w, r)
	}
}

func tunnelOn(t *testing.T, f *tunnelEngine) *Tunnel {
	t.Helper()
	hs := httptest.NewServer(f)
	t.Cleanup(hs.Close)
	return NewTunnel("one", helperImage, func(context.Context) Config { return Config{Socket: hs.URL, SidecarImage: "example.com/popcan:1"} })
}

func TestTheTunnelsHelperHasNoNetworkOfItsOwn(t *testing.T) {
	t.Parallel()
	f := &tunnelEngine{}
	sent := []byte("through the fence")
	done := errors.New("done")
	err := tunnelOn(t, f).Run(t.Context(), helperKey, func(_ context.Context, rw io.ReadWriteCloser) error {
		_, _ = rw.Write(sent)
		got := make([]byte, len(sent))
		if _, err := io.ReadFull(rw, got); err != nil || !bytes.Equal(got, sent) {
			t.Errorf("%q %v", got, err)
		}
		return done
	})
	if !errors.Is(err, done) {
		t.Fatal(err)
	}
	made := f.find(http.MethodPost, "/containers/create")
	if len(made) != 2 {
		t.Fatal(made)
	}
	var walls, helper containerConfig
	for i, to := range []*containerConfig{&walls, &helper} {
		if err := json.Unmarshal([]byte(made[i].body), to); err != nil {
			t.Fatal(err)
		}
		hc := to.HostConfig
		if to.User != "65532:65532" || len(to.Env) != 0 || to.Labels[labelTunnel] != "one" || !hc.ReadonlyRootfs || !slices.Equal(hc.CapDrop, []string{"ALL"}) || len(hc.CapAdd) != 0 ||
			!slices.Equal(hc.SecurityOpt, []string{"no-new-privileges"}) || len(hc.Devices) != 0 || hc.Memory == 0 || hc.MemorySwap != hc.Memory || hc.PidsLimit == 0 || hc.LogConfig.Type != "none" || hc.RestartPolicy.Name != "no" {
			t.Errorf("%+v", *to)
		}
		if strings.Contains(made[i].body, helperKey) {
			t.Error("the key is in a container's settings")
		}
	}
	if walls.HostConfig.NetworkMode != "none" || len(walls.HostConfig.Mounts) != 0 || !walls.OpenStdin || !slices.Equal(walls.Cmd, []string{"sidecar", "fence"}) || walls.Image != "example.com/popcan:1" {
		t.Errorf("%+v", walls)
	}
	name := strings.TrimPrefix(made[0].query, "name=")
	if helper.HostConfig.NetworkMode != "container:"+name || helper.Image != helperImage || !slices.Equal(helper.Cmd, fence.HelperArgs("/run/popcan/key")) ||
		len(helper.HostConfig.Mounts) != 1 || helper.HostConfig.Mounts[0].Type != "volume" || helper.HostConfig.Mounts[0].Source != "" {
		t.Errorf("%+v", helper)
	}
	kept := false
	for _, c := range f.find(http.MethodPut, "/containers/") {
		tr := tar.NewReader(strings.NewReader(c.body))
		for h, err := tr.Next(); err == nil; h, err = tr.Next() {
			b, _ := io.ReadAll(tr)
			kept = kept || h.Name == "key" && string(b) == helperKey
		}
	}
	if !kept {
		t.Error("the helper has no key")
	}
	gone := f.find(http.MethodDelete, "/containers/")
	if len(gone) != 2 || strings.HasSuffix(gone[0].path, "-fence") || !strings.HasSuffix(gone[1].path, "-fence") || !strings.Contains(gone[0].query, "v=1") {
		t.Errorf("left behind: %v", gone)
	}
}

func TestTheTunnelEndsWithItsHelper(t *testing.T) {
	t.Parallel()
	f := &tunnelEngine{exits: true}
	err := tunnelOn(t, f).Run(t.Context(), helperKey, func(ctx context.Context, _ io.ReadWriteCloser) error {
		<-ctx.Done()
		return ctx.Err()
	})
	if !errors.Is(err, devices.ErrState) || len(f.find(http.MethodDelete, "/containers/")) != 2 {
		t.Fatal(err)
	}
	f = &tunnelEngine{}
	f.noStart = true
	if err := tunnelOn(t, f).Run(t.Context(), helperKey, nil); err == nil || len(f.find(http.MethodDelete, "/containers/")) != 2 {
		t.Fatal(err)
	}
}

func TestTunnelSweepTakesTheHelperFirst(t *testing.T) {
	t.Parallel()
	f := &tunnelEngine{}
	if err := tunnelOn(t, f).Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	gone := f.find(http.MethodDelete, "/containers/")
	if len(gone) != 2 || gone[0].path != "/containers/old-helper" || gone[1].path != "/containers/old-fence" {
		t.Fatal(gone)
	}
	for _, c := range f.find(http.MethodGet, "/containers/json") {
		if !strings.Contains(c.query, "app.popcan.tunnel%3Done") {
			t.Errorf("another server's containers are listed: %s", c.query)
		}
	}
}
