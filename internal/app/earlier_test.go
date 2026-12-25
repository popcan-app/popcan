package app

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/store"
)

func TestTheEarlierAddressWorksUntilTheNewOneIsOpened(t *testing.T) {
	t.Parallel()
	d := openDoor(t)
	c := d.setUp("http://old.example", map[string]string{"Origin": "https://old.example"}).Cookies()[0]
	seen := func(host string, cookies ...*http.Cookie) int {
		return d.ask(http.MethodGet, "http://"+host+"/api/v1/session", "", nil, cookies...).StatusCode
	}
	set := func(to string) {
		if err := d.a.Settings.Set(t.Context(), "server.origin", to); err != nil {
			t.Fatal(err)
		}
	}
	set("https://typo.example")
	if seen("old.example") != http.StatusOK || seen("typo.example") != http.StatusOK || seen("other.example") != http.StatusMisdirectedRequest {
		t.Fatal("the earlier address is refused before the new one was opened")
	}
	if code := d.ask(http.MethodGet, "http://old.example/api/v1/settings", "", nil, c).StatusCode; code != http.StatusOK {
		t.Fatalf("signed out at the earlier address: %d", code)
	}
	body := `{"password":"` + hostsPassword + `"}`
	in := d.ask(http.MethodPost, "http://old.example/api/v1/session/password", body, map[string]string{"Origin": "https://old.example"})
	if in.StatusCode != http.StatusOK || !strings.HasPrefix(in.Cookies()[0].Name, "__Host-") {
		t.Fatalf("signing in at the earlier address: %d", in.StatusCode)
	}
	set("https://new.example")
	if seen("typo.example") != http.StatusMisdirectedRequest || seen("old.example") != http.StatusOK {
		t.Fatal("an address nobody opened took the place of the one that works")
	}
	if a := d.a.earlier.address(); a != "https://old.example" {
		t.Fatal(a)
	}
	in = d.ask(http.MethodPost, "http://new.example/api/v1/session/password", body, map[string]string{"Origin": "https://new.example"})
	if code := seen("new.example", in.Cookies()...); in.StatusCode != http.StatusOK || code != http.StatusOK {
		t.Fatalf("the new address: %d, %d", in.StatusCode, code)
	}
	if code := seen("old.example"); code != http.StatusMisdirectedRequest || d.a.earlier.address() != "" {
		t.Fatalf("the earlier address goes on after the new one was opened: %d %q", code, d.a.earlier.address())
	}
	set("https://again.example")
	set("")
	if seen("new.example") != http.StatusMisdirectedRequest {
		t.Fatal("an address the owner took away still works")
	}
}

func TestTheEarlierAddressOutlivesARestart(t *testing.T) {
	t.Parallel()
	cfg := config.Config{DataDir: t.TempDir(), Listen: ":0"}
	for i := range 2 {
		a, err := Build(t.Context(), cfg, filepath.Join(cfg.DataDir, "popcan.db"), store.NopLogger())
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			_ = a.Settings.Set(t.Context(), "server.origin", "https://old.example")
			a.opened(t.Context(), "https://old.example")
			_ = a.Settings.Set(t.Context(), "server.origin", "https://new.example")
		}
		if got := a.earlier.address(); got != "https://old.example" {
			t.Fatalf("%d: %q", i, got)
		}
		_ = a.Close()
	}
}

func TestAnAddressNobodyOpenedIsNoEarlierOne(t *testing.T) {
	t.Parallel()
	cfg := config.Config{DataDir: t.TempDir(), Listen: ":0"}
	for _, to := range []string{"https://never-a.example", "https://never-b.example", "https://never-c.example"} {
		a, err := Build(t.Context(), cfg, filepath.Join(cfg.DataDir, "popcan.db"), store.NopLogger())
		if err != nil {
			t.Fatal(err)
		}
		for _, origin := range []string{to, strings.Replace(to, "never", "nobody", 1)} {
			if err := a.Settings.Set(t.Context(), "server.origin", origin); err != nil {
				t.Fatal(err)
			}
			if got := a.earlier.address(); got != "" || !a.earlier.waiting() {
				t.Errorf("%s: %q still works", origin, got)
			}
		}
		_ = a.Close()
	}
}
