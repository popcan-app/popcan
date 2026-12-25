package app

import (
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/store"
)

func TestPrintedLinksUseTheAddressOfTheServer(t *testing.T) {
	t.Parallel()
	routed := func() netip.Addr { return netip.MustParseAddr("192.0.2.7") }
	none := func() netip.Addr { return netip.Addr{} }
	for name, tt := range map[string]struct {
		listen, file string
		contained    bool
		routed       func() netip.Addr
		want         string
	}{
		"written by the machine":    {":8080", "192.0.2.9:9000\n", true, routed, "http://192.0.2.9:9000"},
		"a name on the owner's Mac": {":8080", "localhost:8080\n", true, routed, "http://localhost:8080"},
		"a name of the owner":       {":8080", "popcan-1.home.example:9000\n", true, routed, "http://popcan-1.home.example:9000"},
		"a name with a path":        {":8080", "home.example/x:9000", true, routed, "http://localhost:8080"},
		"a name with a sign-in":     {":8080", "a@home.example:9000", true, routed, "http://localhost:8080"},
		"a port alone":              {":8080", ":9000", true, routed, "http://localhost:8080"},
		"an address of IPv6":        {":8080", "[2001:db8::1]:9000\n", true, routed, "http://[2001:db8::1]:9000"},
		"a name without a port":     {":8080", "localhost:/x", true, routed, "http://localhost:8080"},
		"on the machine itself":     {":8080", "", false, routed, "http://192.0.2.7:8080"},
		"every address":             {"0.0.0.0:8080", "", false, routed, "http://192.0.2.7:8080"},
		"no network":                {":8080", "", false, none, "http://localhost:8080"},
		"an address of its own":     {"127.0.0.1:9000", "", false, routed, "http://127.0.0.1:9000"},
		"a container knows less":    {":8080", "", true, routed, "http://localhost:8080"},
		"a file with other words":   {":8080", "https://evil.example/", true, routed, "http://localhost:8080"},
		"a long file":               {":8080", strings.Repeat("9", 4096), true, routed, "http://localhost:8080"},
	} {
		file := filepath.Join(t.TempDir(), "address")
		if tt.file != "" {
			if err := os.WriteFile(file, []byte(tt.file), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if got := localAddress(tt.listen, file, tt.contained, tt.routed); got != tt.want {
			t.Errorf("%s: %s", name, got)
		}
	}
}

func TestAPrintedLinkFollowsThePublicAddress(t *testing.T) {
	t.Parallel()
	a, err := Build(t.Context(), config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if err := a.Settings.Set(t.Context(), "server.origin", "https://panel.example/"); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := a.PrintLink(t.Context(), &out, auth.PurposeSetup); err != nil || !strings.Contains(out.String(), "  https://panel.example/setup#pcu_") {
		t.Fatalf("%v %s", err, out.String())
	}
}
