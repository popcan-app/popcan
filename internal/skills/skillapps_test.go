package skills_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

func TestAppSlug(t *testing.T) {
	long := "com." + strings.Repeat("verylongcompanyname.", 4) + "app"
	for pkg, want := range map[string]string{
		"lt.iki.app":            "lt-iki-app",
		"com.Example.My_App":    "com-example-my-app",
		"com.greenleaf.example": "com-greenleaf-example",
	} {
		if got := skills.AppSlug(pkg); got != want {
			t.Errorf("%s: %s", pkg, got)
		}
	}
	got := skills.AppSlug(long)
	if len(got) != skills.MaxSlug || !strings.HasPrefix(got, "com-verylongcompanyname-") || got[55] != '-' || !skills.ValidSlug(got) {
		t.Fatalf("%q", got)
	}
	if skills.AppSlug(long+"x") == got {
		t.Fatal("two long packages share a slug")
	}
}

func TestSlugFor(t *testing.T) {
	for _, c := range []struct{ slug, app, want, err string }{
		{"", "lt.iki.app", "lt-iki-app", ""},
		{"lt-iki-app", "lt.iki.app", "lt-iki-app", ""},
		{"iki", "lt.iki.app", "", "is named lt-iki-app"},
		{"weather", "", "weather", ""},
		{"", "", "", "pass app"},
		{"", "not a package", "", "not a package"},
	} {
		got, err := skills.SlugFor(c.slug, c.app)
		if got != c.want || (err == nil) != (c.err == "") || err != nil && !strings.Contains(err.Error(), c.err) {
			t.Errorf("%q %q: %q %v", c.slug, c.app, got, err)
		}
	}
}

func appSkill(name, app string) scripthost.Files {
	meta := `name: "` + name + `"`
	if app != "" {
		meta += `, app: "` + app + `"`
	}
	return scripthost.Files{"index.ts": `import { fn, devices } from "popcan"
export const meta = { ` + meta + `, needs: ["devices.control", "apps:com.shop.example"] }
export const open = fn({ why: "Open", needs: ["devices.control", "apps:com.shop.example"], mutates: true }, () => devices.launch("pixel-1", 0, "com.shop.example"))
`}
}

func TestOneSkillPerApp(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	for _, c := range []struct {
		name, slug, app, msg string
	}{
		{"no meta.app", "com-shop-example", "", "set meta.app"},
		{"an invented name", "shop", "com.shop.example", "is named com-shop-example"},
		{"the app's name", "com-shop-example", "com.shop.example", ""},
		{"a second skill for the app", "com-shop-example-2", "com.shop.example", "already has the skill com-shop-example"},
	} {
		_, err := e.svc.Save(ctx, c.slug, appSkill("Shop", c.app), "x", "Owner")
		if (err == nil) != (c.msg == "") || err != nil && (!errors.Is(err, skills.ErrInvalid) || !strings.Contains(err.Error(), c.msg)) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	sk, err := e.svc.Get(ctx, "com-shop-example")
	if err != nil || sk.App != "com.shop.example" || sk.State != skills.StateActive {
		t.Fatalf("%+v %v", sk, err)
	}
	other := strings.ReplaceAll(appSkill("Shop", "com.other.example")["index.ts"], "com.shop.example", "com.other.example")
	if _, err := e.svc.Save(ctx, "com-shop-example", scripthost.Files{"index.ts": other}, "x", "Owner"); err == nil || !strings.Contains(err.Error(), "belongs to one app") {
		t.Fatalf("a skill moved to another app: %v", err)
	}
	if _, _, err := e.svc.SaveDraft(ctx, agent, "Agent", "shop2", []skills.FileChange{{Path: "index.ts", Content: new(appSkill("Shop", "com.shop.example")["index.ts"])}}, false, "New"); err == nil || !strings.Contains(err.Error(), "com-shop-example") {
		t.Fatalf("an agent drafted a second skill for the app: %v", err)
	}
	if err := e.svc.Delete(ctx, "com-shop-example", "Owner"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Footprint(ctx, "com-shop-example"); !errors.Is(err, skills.ErrNotFound) {
		t.Fatalf("the integration left something: %v", err)
	}
}

type presenceEnv struct {
	svc     *skills.Service
	st      *store.Store
	changes []skills.StateChange
}

func newPresenceEnv(t *testing.T) *presenceEnv {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	p := &presenceEnv{st: st, svc: skills.New(skills.MemoryRepo(clock), st.Q, scripthost.New(nil, nil), skills.Deps{}, clock)}
	p.svc.OnState(func(_ context.Context, c skills.StateChange) { p.changes = append(p.changes, c) })
	for _, id := range []string{"pixel-1", "pixel-2"} {
		if _, err := st.DB.ExecContext(t.Context(), `INSERT INTO devices (id, name, kind, sidecar_token, created_at, updated_at) VALUES (?, ?, 'redroid', 't', 0, 0)`, id, strings.ToUpper(id)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.svc.Save(t.Context(), "com-shop-example", appSkill("Shop", "com.shop.example"), "x", "Owner"); err != nil {
		t.Fatal(err)
	}
	return p
}

func (p *presenceEnv) list(t *testing.T, device string, signers string, pkgs ...string) {
	t.Helper()
	ctx := t.Context()
	if err := p.st.Q.DeleteDevicePackages(ctx, device); err != nil {
		t.Fatal(err)
	}
	for _, pkg := range append([]string{"com.android.settings"}, pkgs...) {
		if err := p.st.Q.PutDevicePackage(ctx, db.PutDevicePackageParams{Device: device, Package: pkg, Signers: signers, Enabled: 1, SeenAt: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.svc.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
}

func (p *presenceEnv) state(t *testing.T) string {
	t.Helper()
	sk, err := p.svc.Get(t.Context(), "com-shop-example")
	if err != nil {
		t.Fatal(err)
	}
	return sk.State
}

func TestSkillFollowsItsApp(t *testing.T) {
	p := newPresenceEnv(t)
	ctx := t.Context()
	p.list(t, "pixel-1", `["aa"]`, "com.shop.example")
	if s := p.state(t); s != skills.StateActive {
		t.Fatalf("a device not listed yet paused the skill: %s", s)
	}
	p.list(t, "pixel-2", `["aa"]`)
	sk, _ := p.svc.Get(ctx, "com-shop-example")
	if sk.State != skills.StateActive || len(sk.MissingOn) != 1 || sk.MissingOn[0] != "PIXEL-2" {
		t.Fatalf("%+v", sk)
	}
	if err := p.svc.Ready(ctx, agent, "com-shop-example#open", "pixel-2"); !errors.Is(err, skills.ErrAppMissing) || !strings.Contains(err.Error(), "not installed on PIXEL-2") {
		t.Fatalf("ran on a device without the app: %v", err)
	}
	if err := p.svc.Ready(ctx, agent, "com-shop-example#open", "pixel-1"); err != nil {
		t.Fatal(err)
	}

	p.list(t, "pixel-1", `["aa"]`)
	if s := p.state(t); s != skills.StatePaused || len(p.changes) != 1 || !p.changes[0].Seen {
		t.Fatalf("%s %+v", s, p.changes)
	}
	var missing *skills.AppMissingError
	if err := p.svc.Ready(ctx, agent, "com-shop-example#open", ""); !errors.As(err, &missing) || !missing.Paused {
		t.Fatalf("a paused skill ran: %v", err)
	}
	if _, err := p.svc.Authorize(ctx, agent, "com-shop-example", "open"); !errors.Is(err, skills.ErrAppMissing) {
		t.Fatalf("a paused skill was authorized: %v", err)
	}
	if err := p.svc.Ready(ctx, owner, "com-shop-example#open", ""); err != nil {
		t.Fatalf("the owner cannot try a paused skill: %v", err)
	}
	if !p.svc.PausedRef(ctx, "com-shop-example#open") {
		t.Fatal("PausedRef")
	}
	if _, err := p.st.DB.ExecContext(ctx, `INSERT INTO devices (id, name, kind, sidecar_token, created_at, updated_at) VALUES ('pixel-3', 'PIXEL-3', 'redroid', 't', 0, 0)`); err != nil {
		t.Fatal(err)
	}
	if err := p.svc.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if s := p.state(t); s != skills.StatePaused || len(p.changes) != 1 {
		t.Fatalf("a device not listed yet resumed a paused skill: %s %+v", s, p.changes)
	}

	p.list(t, "pixel-1", `["aa"]`, "com.shop.example")
	if s := p.state(t); s != skills.StateActive || len(p.changes) != 2 {
		t.Fatalf("%s %+v", s, p.changes)
	}

	p.list(t, "pixel-1", `["bb"]`, "com.shop.example")
	if s := p.state(t); s != skills.StateHeld || len(p.changes) != 3 {
		t.Fatalf("another signer did not hold the skill: %s", s)
	}
	if err := p.svc.Ready(ctx, agent, "com-shop-example#open", "pixel-1"); !errors.As(err, &missing) || !missing.Held {
		t.Fatalf("a held skill ran: %v", err)
	}
	p.list(t, "pixel-1", `["bb"]`)
	p.list(t, "pixel-1", `["bb"]`, "com.shop.example")
	if s := p.state(t); s != skills.StateHeld {
		t.Fatalf("a reinstall cleared the hold: %s", s)
	}
	if sk, err := p.svc.Resume(ctx, "com-shop-example"); err != nil || sk.State != skills.StateActive {
		t.Fatalf("%+v %v", sk, err)
	}
	p.list(t, "pixel-1", `["bb"]`, "com.shop.example")
	if s := p.state(t); s != skills.StateActive {
		t.Fatalf("the resumed signer is not trusted: %s", s)
	}
	if _, err := p.svc.Resume(ctx, "com-shop-example"); !errors.Is(err, skills.ErrChanged) {
		t.Fatalf("resumed an active skill: %v", err)
	}
}

func TestDeleteIntegration(t *testing.T) {
	p := newPresenceEnv(t)
	ctx := t.Context()
	var deleted []string
	p.svc.OnDelete(skills.DeleteHook{
		Count: func(_ context.Context, slug string, f *skills.Footprint) error {
			if len(deleted) == 0 {
				f.Tasks = []string{"Refresh"}
			}
			return nil
		},
		Delete: func(_ context.Context, slug string) error { deleted = append(deleted, slug); return nil },
	})
	f, err := p.svc.Footprint(ctx, "com-shop-example")
	if err != nil || f.App != "com.shop.example" || !f.Code || len(f.Functions) != 1 || len(f.Tasks) != 1 {
		t.Fatalf("%+v %v", f, err)
	}
	if err := p.svc.Delete(ctx, "com-shop-example", "Owner"); err != nil || len(deleted) != 1 {
		t.Fatal(err, deleted)
	}
	if _, err := p.svc.Get(ctx, "com-shop-example"); !errors.Is(err, skills.ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := p.st.Q.GetSkillApp(ctx, "com-shop-example"); err == nil {
		t.Fatal("the binding stayed")
	}
	if _, err := p.svc.Save(ctx, "com-shop-example", appSkill("Shop", "com.shop.example"), "again", "Owner"); err != nil {
		t.Fatalf("the app cannot get a skill again: %v", err)
	}
}

func TestAppUninstalledDuringRun(t *testing.T) {
	p := newPresenceEnv(t)
	ctx := t.Context()
	p.list(t, "pixel-1", `["aa"]`, "com.shop.example")
	p.list(t, "pixel-2", `["aa"]`, "com.shop.example")
	var relisted []string
	p.svc.SetRelist(func(ctx context.Context, device string) {
		relisted = append(relisted, device)
		p.list(t, device, `["aa"]`)
	})
	var failed bool
	_, err := p.svc.Call(ctx, owner, "com-shop-example#open", nil, skills.Hooks{Device: "pixel-1", Failed: func(skills.Failure) { failed = true }})
	var missing *skills.AppMissingError
	if !errors.As(err, &missing) || missing.Paused || !strings.Contains(err.Error(), "not installed on PIXEL-1") {
		t.Fatalf("a run whose app was uninstalled on the phone failed as a script: %v", err)
	}
	if len(relisted) != 1 || relisted[0] != "pixel-1" || !failed {
		t.Fatal(relisted, failed)
	}
	if s := p.state(t); s != skills.StateActive {
		t.Fatalf("the app is still on PIXEL-2: %s", s)
	}
	p.svc.SetRelist(func(context.Context, string) { relisted = append(relisted, "again") })
	if _, err := p.svc.Call(ctx, owner, "com-shop-example#open", nil, skills.Hooks{Device: "pixel-2"}); err == nil || errors.Is(err, skills.ErrAppMissing) {
		t.Fatalf("a script failure with the app installed became app_missing: %v", err)
	}
}
