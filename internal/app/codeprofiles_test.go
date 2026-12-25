package app

import (
	"errors"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/declare"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/vault"
	"github.com/popcan-app/popcan/internal/work"
)

func (e *signInEnv) codeRun(profile int) runs.SkillRun {
	e.t.Helper()
	r, err := e.a.Agents.Runs.Submit(e.t.Context(), runs.Request{Ref: "com-example-shop#code", Profile: profile, Caller: skills.Caller{Kind: "task", ID: "t"}, CallerLabel: "Test"})
	if err != nil {
		e.t.Fatal(err)
	}
	e.until("the run stops", func() bool {
		r, _ = e.a.Agents.Runs.Get(e.t.Context(), r.ID)
		return r.Status == runs.StatusDone || r.Status == runs.StatusFailed || r.Status == runs.StatusWaiting
	})
	return r
}

func TestASkillGetsCodesOnlyInTheProfilesOfTheLogin(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	ctx := t.Context()
	you := vault.StashActor{Kind: "you"}
	in := vault.StashInput{Kind: vault.KindLogin, Name: "Shop", Slug: "shop", Username: "kim", Seed: new("JBSWY3DPEHPK3PXP"), Sites: []string{"shop.example"}, Access: vault.AccessAll}
	login, err := e.a.Surfaces.Stash.Create(ctx, in, you)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.a.Agents.Skills.Save(ctx, "com-example-shop", scripthost.Files{"index.ts": codeSkill, "stash.ts": codeSlots}, "x", "Agent"); err != nil {
		t.Fatal(err)
	}
	e.approve("com-example-shop")
	check := func(what string, want map[int]bool) {
		t.Helper()
		for profile, gets := range want {
			if r := e.codeRun(profile); (r.Status == runs.StatusDone) != gets {
				t.Errorf("%s: a run in profile %d: %s %s", what, profile, r.Status, r.Error)
			}
		}
	}
	bind := func(apps ...string) {
		t.Helper()
		in.Apps = apps
		if _, err := e.a.Surfaces.Stash.Update(ctx, login.ID, in, you); err != nil {
			t.Fatal(err)
		}
	}
	check("bound to nothing", map[int]bool{0: true, 10: true})
	bind(shopCopy)
	check("one other profile", map[int]bool{0: false, 10: true, 11: false})
	bind(shopApp + "@0")
	check("the main profile", map[int]bool{0: true, 10: false})
	bind(shopCopy)
	if err := e.a.Surfaces.Stash.ForgetProfile(ctx, 10); err != nil {
		t.Fatal(err)
	}
	check("its profile is gone", map[int]bool{0: false, 10: false})
	if o, err := e.a.Surfaces.Stash.OTP(ctx, login.ID); err != nil || len(o.Code) != 6 {
		t.Errorf("the owner sees no code: %v", err)
	}
	bind(shopApp)
	check("the owner chose the app", map[int]bool{0: true, 10: true})
}

func TestAKeyInASlotKeepsToTheProfilesOfItsEntry(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx := t.Context()
	entry, err := e.a.Surfaces.Stash.Create(ctx, vault.StashInput{Kind: vault.KindKey, Name: "Library", Value: new("invented-key-value-2"), Apps: []string{shopCopy}, Access: vault.AccessAll}, vault.StashActor{Kind: "you"})
	if err != nil {
		t.Fatal(err)
	}
	for _, each := range []bool{false, true} {
		slot := declare.DeclaredSlot{Kind: declare.KindSecret, Key: "library", Title: "Library API key", Fields: []string{"Library API key"}, Sites: []string{"library.example.com"}, PerProfile: each}
		if each {
			slot.Key = "each"
		}
		for _, profile := range []int{0, 10} {
			if _, err := e.a.skillKey(ctx, "library", slot, profile); !errors.Is(err, skills.ErrNoKeyValue) {
				t.Fatal(err)
			}
			at := 0
			if each {
				at = profile
			}
			if err := e.a.Surfaces.Stash.LinkSlot(ctx, slot.Key, at, entry.ID); err != nil {
				t.Fatal(err)
			}
			k, err := e.a.skillKey(ctx, "library", slot, profile)
			if got := err == nil && k.Value != ""; got != (profile == 10) {
				t.Errorf("a slot for each %v, profile %d: got the key %v, %v", each, profile, got, err)
			}
			if err := e.a.Surfaces.Stash.LinkSlot(ctx, slot.Key, at, ""); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestTheAddressOfALoginOfAnotherProfileIsKept(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	a := mailApp(t)
	w, err := a.Works.Begin(work.KindChat, "agent:builtin", "t", 0)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Works.End(w)
	if _, err := a.Surfaces.Stash.Create(ctx, vault.StashInput{Kind: vault.KindLogin, Name: "Shop", Username: "kim@example.com", Value: new("x1"), Sites: []string{"shop.example"}, Apps: []string{shopCopy}, Access: vault.AccessAll}, vault.StashActor{Kind: "you"}); err != nil {
		t.Fatal(err)
	}
	got, err := a.mailTools(nil).Address(ctx, builtinAgent, w, "shop.example", "")
	if err != nil || got.Address != "" || !strings.Contains(got.Next, "credentials_request") {
		t.Errorf("%+v %v", got, err)
	}
	if got, err = a.mailTools(nil).Address(ctx, toolbox.Caller{Kind: "owner"}, w, "shop.example", ""); err != nil || got.Address != "kim@example.com" {
		t.Errorf("the owner: %+v %v", got, err)
	}
	run := skillRun(t, a, w, "run_1", "schedule", false)
	for profile, want := range map[int]string{0: "", 10: "kim@example.com", 11: ""} {
		if at, err := a.skillCodes().Address(run, skills.CommCaller{Profile: profile}, "shop.example"); at.Address != want || (err == nil) != (want != "") {
			t.Errorf("a skill in profile %d: %+v %v", profile, at, err)
		}
	}
}
