package app

import (
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
)

func TestMicroGSignerChangeKeepsSkillActive(t *testing.T) {
	const (
		spoofed = "f0fd6c5b410f25cb25c3b53346c8972fae30f8ee7411df910480ad6b2d60db83"
		real    = "9bd06727e62796c0130eb6dab39b73157451582cbd138e86c468acc395d14165"
		other   = "abababababababababababababababababababababababababababababababab"
	)
	ctx := t.Context()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if _, err := st.DB.ExecContext(ctx, `INSERT INTO devices (id, name, kind, sidecar_token, created_at, updated_at) VALUES ('d1', 'D1', 'redroid', 't', 0, 0)`); err != nil {
		t.Fatal(err)
	}
	now := func() time.Time { return time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC) }
	sk := skills.New(skills.MemoryRepo(now), st.Q, scripthost.New(nil, nil), skills.Deps{}, now)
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
	p.record(ctx, "d1", []deviceapi.Package{{Package: "com.google.android.gms", Signers: []string{spoofed}}, {Package: "com.example.shop", Signers: []string{spoofed}}})
	if state("com-google-android-gms") != skills.StateActive || state("com-example-shop") != skills.StateActive {
		t.Fatal("first install")
	}
	p.record(ctx, "d1", []deviceapi.Package{{Package: "com.google.android.gms", Signers: []string{real}}, {Package: "com.example.shop", Signers: []string{real}}})
	if got := state("com-google-android-gms"); got != skills.StateActive {
		t.Fatalf("microG reported by its own certificate after the image update is %s", got)
	}
	if got := state("com-example-shop"); got != skills.StateHeld {
		t.Fatalf("another app's new certificate is %s, want held", got)
	}
	p.record(ctx, "d1", []deviceapi.Package{{Package: "com.google.android.gms", Signers: []string{other}}})
	if got := state("com-google-android-gms"); got != skills.StateHeld {
		t.Fatalf("microG signed by another certificate is %s, want held", got)
	}
}
