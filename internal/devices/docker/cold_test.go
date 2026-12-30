package docker

import (
	"bufio"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/popcan-app/popcan/internal/coldmem"
	"github.com/popcan-app/popcan/internal/devices"
)

func TestColdMemoryIsMovedByAContainerWithOneFile(t *testing.T) {
	t.Parallel()
	f, _ := startFake(t)
	f.podman = true
	var made []byte
	group := ""
	var steps atomic.Int32
	var limit, both int64
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v4.0.0/libpod/containers/"+androidName("dcold")+"/json" && group != "":
			writeJSON(w, 200, map[string]any{"Id": "abc", "State": map[string]any{"Running": true, "CgroupPath": group}, "HostConfig": map[string]any{"Memory": limit, "MemorySwap": both}})
			return
		case strings.HasSuffix(r.URL.Path, "/attach"):
			conn, rw, err := w.(http.Hijacker).Hijack()
			if err != nil {
				return
			}
			_, _ = rw.WriteString("HTTP/1.1 101 UPGRADED\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n")
			_ = rw.Flush()
			go func() {
				defer conn.Close()
				for lines := bufio.NewScanner(conn); lines.Scan(); {
					said := "{}\n"
					if steps.Add(1) == 5 {
						said = `{"end":"nothing"}` + "\n"
					}
					_, _ = conn.Write(slices.Concat(frame(2, "noise"), frame(1, said)))
				}
			}()
			return
		case r.URL.Query().Get("name") == coldName("dcold"):
			made = body(t, r)
		}
		f.ServeHTTP(w, r)
	}))
	t.Cleanup(hs.Close)
	p := provider(hs.URL, nil)
	if _, err := p.Create(t.Context(), devices.Spec{ID: "dcold", Name: "x", Kind: devices.Phone, SidecarToken: testToken}); err != nil {
		t.Fatal(err)
	}
	group = "/libpod_parent/libpod-abc"
	n := 0
	end, err := p.CoolDown(t.Context(), "dcold", func() bool { n++; return n <= 3 })
	if err != nil || end != coldmem.Whole || steps.Load() != 3 {
		t.Fatal(end, err, steps.Load())
	}
	if end, err := p.CoolDown(t.Context(), "dcold", func() bool { return true }); err != nil || end != coldmem.Nothing || steps.Load() != 5 {
		t.Fatal(end, err, steps.Load())
	}
	var c containerConfig
	if err := json.Unmarshal(made, &c); err != nil {
		t.Fatal(err)
	}
	hc := c.HostConfig
	if !slices.Equal(c.Cmd, []string{"sidecar", "cold"}) || hc.NetworkMode != "none" || !hc.ReadonlyRootfs || !slices.Equal(hc.CapDrop, []string{"ALL"}) || len(hc.CapAdd) > 0 || !hc.AutoRemove || hc.Memory == 0 {
		t.Fatalf("%+v", c)
	}
	if want := []mount{{Type: "bind", Source: "/sys/fs/cgroup/libpod_parent/libpod-abc/memory.reclaim", Target: coldmem.Reclaim}}; !slices.Equal(hc.Mounts, want) {
		t.Fatalf("it sees more than the one file: %+v", hc.Mounts)
	}

	made = nil
	limit, both = 1<<30, 1<<30
	if end, err := p.CoolDown(t.Context(), "dcold", func() bool { return true }); err != nil || end != coldmem.Nothing || made != nil {
		t.Fatal("a phone with a limit has no swap:", end, err, string(made))
	}
	both = 3 << 29
	if end, err := p.CoolDown(t.Context(), "dcold", func() bool { return false }); err != nil || end != coldmem.Whole || made == nil {
		t.Fatal("a phone with a limit and a share of zram:", end, err)
	}
	made, limit, both = nil, 0, 0
	for _, elsewhere := range []string{"/x", "/", "/libpod_parent", "/libpod_parent/libpod-abc/..", "/libpod_parent/libpod-other"} {
		group = elsewhere
		if end, err := p.CoolDown(t.Context(), "dcold", func() bool { return true }); err != nil || end != coldmem.Unsupported || made != nil {
			t.Fatal("memory of others:", elsewhere, end, err)
		}
	}
	group = ""
	if end, err := p.CoolDown(t.Context(), "dcold", func() bool { return true }); err != nil || end != coldmem.Nothing || made != nil {
		t.Fatal("a phone that is off:", end, err)
	}
}
