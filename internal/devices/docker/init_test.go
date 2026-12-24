package docker

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPodmanWithoutAnInit(t *testing.T) {
	const missing = `container create: lookup init binary: exec: "catatonit": executable file not found in $PATH`
	for name, c := range map[string]struct {
		engine, self, message string
		status                int
		want, asks, gone      bool
	}{
		"podman without it":              {engine: "Podman Engine", self: "abc", status: 500, message: missing, want: true, asks: true},
		"podman with it":                 {engine: "Podman Engine", self: "abc", status: 500, message: "that name is already in use", asks: true},
		"podman that made one after all": {engine: "Podman Engine", self: "abc", status: 201, asks: true, gone: true},
		"docker":                         {engine: "Engine", self: "abc", status: 500, message: missing},
		"no container of its own":        {engine: "Podman Engine", self: "other", status: 500, message: missing},
		"on the host":                    {engine: "Podman Engine", status: 500, message: missing},
	} {
		t.Run(name, func(t *testing.T) {
			asked, gone := false, false
			hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch path := strings.TrimPrefix(r.URL.Path, apiVersion); {
				case path == "/version":
					writeJSON(w, 200, map[string]any{"MinAPIVersion": "1.24", "Components": []map[string]string{{"Name": c.engine}}})
				case path == "/containers/abc/json":
					writeJSON(w, 200, map[string]string{"Id": "abc", "Name": "/popcan", "Image": "sha256:1"})
				case path == "/containers/create":
					body, _ := io.ReadAll(r.Body)
					asked = r.URL.Query().Get("name") == "popcan" && strings.Contains(string(body), `"Init":true`) && strings.Contains(string(body), `"Image":"sha256:1"`)
					if c.status != 201 {
						fail(w, c.status, c.message)
						return
					}
					writeJSON(w, 201, map[string]string{"Id": "made"})
				case path == "/containers/made" && r.Method == http.MethodDelete:
					gone = true
					w.WriteHeader(http.StatusNoContent)
				default:
					fail(w, 404, "no such container")
				}
			}))
			defer hs.Close()
			if got := LacksInit(t.Context(), hs.URL, c.self); got != c.want || asked != c.asks || gone != c.gone {
				t.Fatal(got, asked, gone)
			}
		})
	}
	if LacksInit(t.Context(), "/nonexistent/docker.sock", "abc") {
		t.Fatal("no engine is no Podman without an init")
	}
}

func TestPodmanWithCrunUnderAppArmor(t *testing.T) {
	for name, c := range map[string]struct {
		engine, runtime string
		security        []string
		want            bool
	}{
		"crun under AppArmor": {"Podman Engine", "crun", []string{"name=apparmor", "name=seccomp,profile=default"}, true},
		"runc under AppArmor": {"Podman Engine", "runc", []string{"name=apparmor"}, false},
		"crun alone":          {"Podman Engine", "crun", []string{"name=seccomp,profile=default"}, false},
		"docker":              {"Engine", "crun", []string{"name=apparmor"}, false},
	} {
		hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch strings.TrimPrefix(r.URL.Path, apiVersion) {
			case "/version":
				writeJSON(w, 200, map[string]any{"MinAPIVersion": "1.24", "Components": []map[string]string{{"Name": c.engine}}})
			case "/info":
				writeJSON(w, 200, map[string]any{"DefaultRuntime": c.runtime, "SecurityOptions": c.security})
			default:
				fail(w, 404, "no such page")
			}
		}))
		if got := KeepsProcesses(t.Context(), hs.URL); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
		hs.Close()
	}
	if KeepsProcesses(t.Context(), "/nonexistent/docker.sock") {
		t.Error("no engine keeps no processes")
	}
}
