package app

import (
	"errors"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/backup"
	"github.com/popcan-app/popcan/internal/inbox"
)

func TestABackupNeverGoesToPopcansOwnNetworks(t *testing.T) {
	t.Parallel()
	mine := func() ([]net.Addr, error) {
		return []net.Addr{&net.IPNet{IP: net.IPv4(10, 89, 0, 5), Mask: net.CIDRMask(24, 32)}}, nil
	}
	broken := func() ([]net.Addr, error) { return nil, errors.New("no") }
	for _, c := range []struct {
		addrs     ifaceAddrs
		contained bool
		ip        string
		want      bool
	}{
		{mine, true, "10.89.0.1", false},
		{mine, true, "::ffff:10.89.0.9", false},
		{mine, true, "64:ff9b::a59:1", false},
		{mine, true, "2002:a59:1::1", false},
		{mine, true, "64:ff9b::c0a8:114", true},
		{mine, true, "192.168.1.20", true},
		{mine, true, "198.51.100.7", true},
		{mine, true, "127.0.0.1", false},
		{mine, true, "169.254.169.254", false},
		{mine, false, "10.89.0.1", true},
		{mine, false, "127.0.0.1", false},
		{broken, true, "192.168.1.20", false},
	} {
		if got := ownNetworks(c.addrs, c.contained)(netip.MustParseAddr(c.ip)); got != c.want {
			t.Errorf("%s, contained %v: %v", c.ip, c.contained, got)
		}
	}
}

func TestWhatTheInboxSaysOfBackups(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	for _, n := range []backup.Notice{
		{Why: backup.TroubleKey},
		{Backup: "bk_1", Why: backup.TroubleNoSpace},
		{Backup: "bk_1", Why: backup.TroubleAway},
		{Place: "p", Name: "NAS", Mended: true},
		{Place: "p", Name: "NAS", Why: backup.TroubleDamaged},
		{Place: "p", Name: "NAS", Why: backup.TroubleNoSpace},
		{Place: "p", Name: "NAS", Why: backup.TroubleHostKey},
		{Place: "p", Name: "NAS", Why: backup.TroubleGone},
		{Place: "p", Name: "NAS", Why: backup.TroubleTaken},
		{Place: "p", Name: "NAS", Why: backup.TroubleAway},
		{Place: "p", Name: "NAS", Unplug: true},
		{Place: "p", Name: "NAS", Unseen: true},
	} {
		title, body := backupWords(n)
		if seen[title] || title == "" || body == "" || n.Name != "" && !strings.Contains(title+body, "NAS") {
			t.Errorf("%+v: %q %q", n, title, body)
		}
		seen[title] = true
	}
}

func TestAMissingBackupKeyIsOneNoticeUntilItIsBack(t *testing.T) {
	t.Parallel()
	data := t.TempDir()
	open := func(a *App) int {
		t.Helper()
		items, _, err := a.Surfaces.Inbox.List(t.Context(), inbox.FilterAll, "", 50)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, it := range items {
			if it.Title == "The backup key is missing" {
				n++
			}
		}
		return n
	}
	start := func(want int) *App {
		t.Helper()
		a := builtAt(t, data)
		if n := open(a); n != want {
			t.Fatalf("%d notices, not %d", n, want)
		}
		return a
	}
	stop := func(a *App) {
		t.Helper()
		if err := a.Close(); err != nil {
			t.Fatal(err)
		}
	}
	stop(start(0))
	key := filepath.Join(backup.KeysDir(data), "key.json")
	good, err := os.ReadFile(key)
	if err != nil {
		t.Fatal(err)
	}
	broken := func() {
		t.Helper()
		if err := os.WriteFile(key, []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	broken()
	stop(start(1))
	stop(start(1))
	if err := os.WriteFile(key, good, 0o600); err != nil {
		t.Fatal(err)
	}
	stop(start(0))
	broken()
	a := start(1)
	if _, err := a.Surfaces.Own.StartOver(t.Context(), false); err != nil || open(a) != 0 {
		t.Fatalf("%v, %d notices after starting over", err, open(a))
	}
}
