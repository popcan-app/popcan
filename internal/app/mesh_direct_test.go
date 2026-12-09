package app

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/api/appdataapi"
	"github.com/popcan-app/popcan/internal/api/peersapi"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/mesh"
	"github.com/popcan-app/popcan/internal/peers"
)

func pairDirect(t *testing.T, main, node *server) {
	t.Helper()
	var tok peers.Token
	if c := main.do(http.MethodPost, "/api/v1/servers/tokens", "", &tok); c != http.StatusOK {
		t.Fatalf("token: %d", c)
	}
	body, _ := json.Marshal(map[string]string{"token": tok.Text, "address": main.a.Peers.Addr().String()})
	var a peers.Attempt
	if c := node.do(http.MethodPost, "/api/v1/servers/join", string(body), &a); c != http.StatusOK {
		t.Fatalf("join: %d", c)
	}
	a = node.attempt(a, "compare")
	p := main.pending()
	accept := fmt.Sprintf(`{"accept":true,"fingerprint":%q}`, p.Fingerprint)
	if c := main.do(http.MethodPost, "/api/v1/servers/pending/"+p.ID, accept, nil); c != http.StatusNoContent {
		t.Fatalf("approve: %d", c)
	}
	node.attempt(a, "joined")
}

func (s *server) raw(method, path, body string) (*http.Response, []byte) {
	s.t.Helper()
	req, _ := http.NewRequestWithContext(s.t.Context(), method, s.http.URL+path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+s.token)
	res, err := s.http.Client().Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	b, _ := io.ReadAll(res.Body)
	return res, b
}

func TestDevicesOfServersJoinedOverTLS(t *testing.T) {
	_, start := fakeRelay(t)
	main, node := start("Home", 1, false), start("Office", 2, false)
	pairDirect(t, main, node)
	if ns := roster(t, node); len(ns) != 1 || ns[0].Address == "" {
		t.Fatalf("node roster %+v", ns)
	}
	main.devices(mesh.StateOnline)

	var d fleet.Device
	create := fmt.Sprintf(`{"server":%q,"name":"Pixel","kind":"phone","start":true}`, node.a.Peers.ID())
	if c := main.do(http.MethodPost, "/api/v1/servers/devices", create, &d); c != http.StatusOK {
		t.Fatalf("create on the other server: %d", c)
	}
	dev, server, ok := mesh.ParseID(d.ID)
	if !ok || server != node.a.Peers.ID() || d.Name != "Pixel" {
		t.Fatalf("created %+v", d)
	}
	if _, err := node.a.Fleet.Get(t.Context(), dev); err != nil {
		t.Fatal("the device is not on the node")
	}
	until(t, "remote device connected", func() bool {
		list := main.devices(mesh.StateOnline)
		return len(list[0].Devices) == 1 && list[0].Devices[0].Connected
	})
	var got fleet.Device
	if c := main.do(http.MethodPatch, "/api/v1/devices/"+d.ID, `{"name":"Desk"}`, &got); c != http.StatusOK || got.ID != d.ID || got.Name != "Desk" {
		t.Fatalf("rename: %d %+v", c, got)
	}

	t.Run("files", func(t *testing.T) {
		res, b := main.raw(http.MethodPut, "/api/v1/devices/"+d.ID+"/files/content?volume=device&path=/sdcard/Download/notes.txt", "hello from the main server")
		if res.StatusCode >= 300 {
			t.Fatalf("upload: %d %s", res.StatusCode, b)
		}
		res, b = main.raw(http.MethodGet, "/api/v1/devices/"+d.ID+"/files/content?volume=device&path=/sdcard/Download/notes.txt", "")
		if res.StatusCode != http.StatusOK || string(b) != "hello from the main server" || !strings.HasPrefix(res.Header.Get("Content-Disposition"), "attachment") {
			t.Fatalf("download: %d %q %q", res.StatusCode, b, res.Header.Get("Content-Disposition"))
		}
	})
	t.Run("apps data", func(t *testing.T) {
		var list []mesh.ServerAppsData
		if c := main.do(http.MethodGet, "/api/v1/servers/apps-data", "", &list); c != http.StatusOK || len(list) != 1 || list[0].State != mesh.StateOnline {
			t.Fatalf("apps data: %d %+v", c, list)
		}
		if !slices.ContainsFunc(list[0].Devices, func(x appdataapi.DeviceData) bool { return x.ID == d.ID }) {
			t.Fatalf("the device is missing: %+v", list[0].Devices)
		}
	})
	t.Run("snapshots and delete", func(t *testing.T) {
		if c := main.do(http.MethodGet, "/api/v1/devices/"+d.ID+"/snapshots", "", nil); c != http.StatusOK {
			t.Fatalf("snapshots: %d", c)
		}
		if c := main.do(http.MethodDelete, "/api/v1/devices/"+d.ID, "", nil); c != http.StatusNoContent {
			t.Fatalf("delete: %d", c)
		}
		if _, err := node.a.Fleet.Get(t.Context(), dev); err == nil {
			t.Fatal("the device is still on the node")
		}
	})
	t.Run("a stranger cannot attach", func(t *testing.T) {
		evil := start("Evil", 3, false)
		c, err := evil.a.Peers.DialMesh(t.Context(), main.a.Peers.Addr().String(), main.a.Peers.PublicKey())
		if err == nil {
			defer func() { _ = c.Close() }()
			var b [1]byte
			if _, err := c.Read(b[:]); err == nil {
				t.Fatal("the main server kept a stranger's connection")
			}
		}
	})
	t.Run("removal detaches the node", func(t *testing.T) {
		if c := main.do(http.MethodDelete, "/api/v1/servers/"+node.a.Peers.ID(), "", nil); c != http.StatusNoContent {
			t.Fatalf("remove: %d", c)
		}
		if c := main.do(http.MethodGet, "/api/v1/devices/"+mesh.FormatID("dabc", node.a.Peers.ID())+"/state", "", nil); c != http.StatusNotFound {
			t.Fatalf("after removal: %d", c)
		}
	})
}

func TestRotateKeysWithAJoinedServer(t *testing.T) {
	_, start := fakeRelay(t)
	main, node := start("Home", 1, false), start("Office", 2, false)
	pairDirect(t, main, node)
	var d fleet.Device
	if c := node.do(http.MethodPost, "/api/v1/devices", `{"name":"Pixel","kind":"phone","start":true}`, &d); c != http.StatusOK {
		t.Fatalf("create: %d", c)
	}
	online := func(server string) {
		t.Helper()
		until(t, "devices of "+server, func() bool {
			var list []mesh.ServerDevices
			main.do(http.MethodGet, "/api/v1/servers/devices", "", &list)
			return len(list) == 1 && list[0].ID == server && list[0].State == mesh.StateOnline && len(list[0].Devices) == 1
		})
	}
	online(node.a.Peers.ID())

	oldMain := main.a.Peers.ID()
	var r peersapi.Rotated
	if c := main.do(http.MethodPost, "/api/v1/servers/rotate-key", `{}`, &r); c != http.StatusOK || r.State != "done" || len(r.Unreached) != 0 || r.ID == oldMain || r.ID != main.a.Peers.ID() {
		t.Fatalf("main rotation: %d %+v", c, r)
	}
	if ns := roster(t, node); len(ns) != 1 || ns[0].ID != r.ID {
		t.Fatalf("the node pins %+v", ns)
	}
	online(node.a.Peers.ID())

	oldNode := node.a.Peers.ID()
	if c := node.do(http.MethodPost, "/api/v1/servers/rotate-key", `{}`, &r); c != http.StatusOK || r.State != "waiting" || r.ID != oldNode {
		t.Fatalf("node rotation: %d %+v", c, r)
	}
	var self peersapi.Self
	if node.do(http.MethodGet, "/api/v1/servers", "", &self); !self.Rotating {
		t.Fatal("the node does not say it waits")
	}
	until(t, "the main server pins the node's new key", func() bool {
		main.do(http.MethodGet, "/api/v1/servers/devices", "", nil)
		return node.a.Peers.ID() != oldNode && len(roster(t, main)) == 1 && roster(t, main)[0].ID == node.a.Peers.ID()
	})
	online(node.a.Peers.ID())
	if node.do(http.MethodGet, "/api/v1/servers", "", &self); self.Rotating {
		t.Fatal("still waiting")
	}

	t.Run("an unreachable server stops the rotation", func(t *testing.T) {
		node.stop()
		node.stop = nil
		until(t, "node gone", func() bool {
			var list []mesh.ServerDevices
			main.do(http.MethodGet, "/api/v1/servers/devices", "", &list)
			return len(list) == 1 && list[0].State != mesh.StateOnline
		})
		before := main.a.Peers.ID()
		if c := main.do(http.MethodPost, "/api/v1/servers/rotate-key", `{}`, nil); c != http.StatusConflict || main.a.Peers.ID() != before {
			t.Fatalf("rotation with a server down: %d", c)
		}
		if c := main.do(http.MethodPost, "/api/v1/servers/rotate-key", `{"force":true}`, &r); c != http.StatusOK || len(r.Unreached) != 1 || main.a.Peers.ID() == before {
			t.Fatalf("forced rotation: %d %+v", c, r)
		}
	})
}
