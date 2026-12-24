package app

import (
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
)

func TestMicroGSignerChange(t *testing.T) {
	t.Parallel()
	const (
		spoofed = "f0fd6c5b410f25cb25c3b53346c8972fae30f8ee7411df910480ad6b2d60db83"
		real    = "4871ef537b081d9d6eae6aec353d7eac91df3a75c8485b3a3b6ffa49ce06c334"
		other   = "abababababababababababababababababababababababababababababababab"
	)
	ctx := t.Context()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if _, err := st.DB.ExecContext(ctx, `INSERT INTO devices (id, name, kind, sidecar_token, created_at, updated_at) VALUES ('phone', 'Phone', 'phone', 't', 0, 0)`); err != nil {
		t.Fatal(err)
	}
	now := func() time.Time { return time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC) }
	sk := skills.New(skills.MemoryRepo(now), st.Q, runnertest.New(t), skills.Deps{}, now)
	for _, app := range []string{"com.google.android.gms", "com.example.shop"} {
		src := "import { fn } from \"popcan\"\nexport const meta = { name: \"X\", app: \"" + app + "\" }\nexport const hi = fn({ why: \"Hi\" }, () => 1)\n"
		if _, err := sk.Save(ctx, strings.ReplaceAll(app, ".", "-"), scripthost.Files{"index.ts": src}, "Start", "Owner"); err != nil {
			t.Fatal(err)
		}
	}
	p := &presence{a: &App{}, q: st.Q, sk: sk, now: now}
	state := func(slug string) string {
		t.Helper()
		s, err := sk.Get(ctx, slug)
		if err != nil {
			t.Fatal(err)
		}
		return s.State
	}
	gms := func(signer string) []deviceapi.Package {
		return []deviceapi.Package{{Package: "com.google.android.gms", Signers: []string{signer}}, {Package: "com.example.shop", Signers: []string{signer}}}
	}
	overridden := deviceapi.SignatureState{Available: true, Enabled: true, Active: true, Packages: []deviceapi.SignaturePackage{{Package: "com.google.android.gms", Granted: true, Chosen: true}, {Package: "com.example.shop", Granted: true, Chosen: true}}}
	reset := func(t *testing.T) {
		t.Helper()
		if _, err := st.DB.ExecContext(ctx, `DELETE FROM device_packages`); err != nil {
			t.Fatal(err)
		}
		if _, err := st.DB.ExecContext(ctx, `UPDATE skill_apps SET state = 'active', signers = '[]'`); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("microG across the image fix", func(t *testing.T) {
		reset(t)
		p.record(ctx, gms(spoofed), overridden)
		if state("com-google-android-gms") != skills.StateActive || state("com-example-shop") != skills.StateActive {
			t.Fatal("first install")
		}
		p.record(ctx, gms(real), overridden)
		if got := state("com-google-android-gms"); got != skills.StateActive {
			t.Fatalf("microG reported by its own certificate after the image update is %s", got)
		}
		if got := state("com-example-shop"); got != skills.StateHeld {
			t.Fatalf("another app's new certificate is %s, want held", got)
		}
		p.record(ctx, []deviceapi.Package{{Package: "com.google.android.gms", Signers: []string{other}}}, overridden)
		if got := state("com-google-android-gms"); got != skills.StateHeld {
			t.Fatalf("microG signed by another certificate is %s, want held", got)
		}
	})

	t.Run("Google Play services replaced by microG", func(t *testing.T) {
		reset(t)
		p.record(ctx, gms(spoofed), deviceapi.SignatureState{})
		if state("com-google-android-gms") != skills.StateActive {
			t.Fatal("first install")
		}
		p.record(ctx, gms(real), overridden)
		if got := state("com-google-android-gms"); got != skills.StateHeld {
			t.Fatalf("microG over Google Play services is %s, want held", got)
		}
	})

	t.Run("microG replaced by Google Play services", func(t *testing.T) {
		reset(t)
		p.record(ctx, gms(real), overridden)
		if state("com-google-android-gms") != skills.StateActive {
			t.Fatal("first install")
		}
		p.record(ctx, gms(spoofed), deviceapi.SignatureState{})
		if got := state("com-google-android-gms"); got != skills.StateHeld {
			t.Fatalf("Google Play services over microG is %s, want held", got)
		}
	})
}
