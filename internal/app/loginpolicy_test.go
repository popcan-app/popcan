package app

import (
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/signin"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/vault"
)

const codeSkill = `import { fn, codes, signin, http } from "popcan"
export const meta = { name: "Code", app: "com.example.shop", hosts: ["other.example"], needs: ["stash.otp:shop", "devices.control", "net", "apps:com.example.shop"] }
export const login = fn({ why: "Sign in", needs: ["devices.control", "apps:com.example.shop"] }, () => signin.request({ slot: "account" }).reference)
export const key = fn({ why: "Ask the shop", needs: ["net"] }, () => http.fetch(["https://api", "shop", "example"].join("."), { key: { slot: "key" } }).status)
export const code = fn({ why: "Code", needs: ["stash.otp:shop"] }, () => codes.totp("shop").code.length)
`

const codeSlots = `import { stash } from "popcan"
export const account = stash.defineAccount({ key: "account", title: "Shop account", apps: ["com.example.shop"] })
export const key = stash.defineSecret({ key: "key", title: "Shop key", sites: ["api.shop.example"] })
`

func TestTheStricterOfALoginAndTheAnswerCounts(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	ctx := t.Context()
	you := vault.StashActor{Kind: "you"}
	in := vault.StashInput{Kind: vault.KindLogin, Name: "Shop", Slug: "shop", Username: "kim", Value: new("correct horse"), Seed: new("JBSWY3DPEHPK3PXP"), Apps: []string{shopApp}, Access: vault.AccessAll}
	login, err := e.a.Surfaces.Stash.Create(ctx, in, you)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.a.Agents.Skills.Save(ctx, "com-example-shop", scripthost.Files{"index.ts": codeSkill, "stash.ts": codeSlots}, "x", "Agent"); err != nil {
		t.Fatal(err)
	}
	e.approve("com-example-shop")
	// Its host is not one of the skill's, so a request that got the key stops there.
	key, err := e.a.Surfaces.Stash.Create(ctx, vault.StashInput{Kind: vault.KindKey, Name: "Shop key", Value: new("sk-correct-horse"), Access: vault.AccessAll}, you)
	if err != nil {
		t.Fatal(err)
	}

	if err := e.a.Surfaces.Stash.LinkSlot(ctx, "key", 0, key.ID); err != nil {
		t.Fatal(err)
	}

	const goes, asks, refused = "goes", "asks", "refused"
	for _, x := range []struct {
		access       vault.Access
		answer       string
		signIn, code string
		// slot is a login or a key that fills a slot of a skill.
		slot string
	}{
		{vault.AccessAll, agentpolicy.SignInSaved, goes, goes, goes},
		{vault.AccessAll, agentpolicy.Ask, asks, asks, asks},
		{vault.AccessAll, agentpolicy.Never, refused, refused, refused},
		{vault.AccessAsk, agentpolicy.SignInSaved, asks, asks, asks},
		{vault.AccessAsk, agentpolicy.Ask, asks, asks, asks},
		{vault.AccessAsk, agentpolicy.Never, refused, refused, refused},
		{vault.AccessMe, agentpolicy.SignInSaved, asks, refused, refused},
		{vault.AccessMe, agentpolicy.Ask, asks, refused, refused},
		{vault.AccessMe, agentpolicy.Never, refused, refused, refused},
	} {
		name := string(x.access) + " " + x.answer
		e.set(agentpolicy.KeySignIn, x.answer)
		now, err := e.a.Surfaces.Stash.Get(ctx, login.ID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.a.Surfaces.Stash.Update(ctx, login.ID, vault.StashInput{Kind: vault.KindLogin, Name: in.Name, Username: in.Username, Apps: in.Apps, Access: x.access, Version: now.Version}, you); err != nil {
			t.Fatal(name, err)
		}
		if now, err = e.a.Surfaces.Stash.Get(ctx, key.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := e.a.Surfaces.Stash.Update(ctx, key.ID, vault.StashInput{Kind: vault.KindKey, Name: "Shop key", Access: x.access, Version: now.Version}, you); err != nil {
			t.Fatal(name, err)
		}

		got := refused
		tk, err := e.a.Surfaces.SignIn.Request(ctx, signin.Caller{Key: "agent:x", Label: "X", Reader: "agents", Chat: name}, signin.Request{App: shopApp, Fields: []string{"login", "password"}, Reason: "r"})
		if err == nil {
			got = map[string]string{signin.StatusAnswered: goes, signin.StatusPending: asks}[tk.Status]
		}
		if got != x.signIn {
			t.Errorf("%s: a sign-in %s, want %s: %v", name, got, x.signIn, err)
		}

		for fn, want := range map[string]string{"code": x.code, "login": x.slot, "key": x.slot} {
			r, err := e.a.Agents.Runs.Submit(ctx, runs.Request{Ref: "com-example-shop#" + fn, Caller: skills.Caller{Kind: "task", ID: "t"}, CallerLabel: "Test"})
			if err != nil {
				t.Fatal(name, err)
			}
			e.until("the run stops", func() bool {
				r, _ = e.a.Agents.Runs.Get(ctx, r.ID)
				return r.Status == runs.StatusDone || r.Status == runs.StatusFailed || r.Status == runs.StatusWaiting
			})
			got = map[string]string{runs.StatusDone: goes, runs.StatusWaiting: asks, runs.StatusFailed: refused}[r.Status]
			if fn == "key" && strings.Contains(r.Error, "denied by policy") {
				got = goes
			}
			if got != want {
				t.Errorf("%s: a run of %s %s, want %s: %s", name, fn, got, want, r.Error)
			}
			if got == asks {
				for _, it := range e.waiting() {
					_ = e.a.Surfaces.Inbox.Decide(ctx, it.ID, it.Nonce, inbox.Deny)
				}
			}
		}
	}
}

func TestAYesForAKeyCoversTheRun(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	ctx := t.Context()
	key, err := e.a.Surfaces.Stash.Create(ctx, vault.StashInput{Kind: vault.KindKey, Name: "Shop key", Value: new("sk-correct-horse"), Access: vault.AccessAsk}, vault.StashActor{Kind: "you"})
	if err != nil {
		t.Fatal(err)
	}
	src := `import { fn, http } from "popcan"
export const meta = { name: "Keys", app: "com.example.shop", hosts: ["other.example"], needs: ["net"] }
const ask = () => { try { return http.fetch(["https://api", "shop", "example"].join("."), { key: { slot: "key" } }).status } catch (e) { return String(e) } }
export const twice = fn({ why: "Ask the shop", needs: ["net"] }, () => [ask(), ask()].join("|"))
`
	if _, err := e.a.Agents.Skills.Save(ctx, "com-example-shop", scripthost.Files{"index.ts": src, "stash.ts": codeSlots}, "x", "Agent"); err != nil {
		t.Fatal(err)
	}
	e.approve("com-example-shop")
	if err := e.a.Surfaces.Stash.LinkSlot(ctx, "key", 0, key.ID); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		r, err := e.a.Agents.Runs.Submit(ctx, runs.Request{Ref: "com-example-shop#twice", Caller: skills.Caller{Kind: "task", ID: "t"}, CallerLabel: "Test"})
		if err != nil {
			t.Fatal(err)
		}
		if r = e.settled(r.ID); r.Status != runs.StatusWaiting {
			t.Fatalf("a run took the key without asking: %+v", r)
		}
		if it := e.answer(inbox.AllowOnce); it.CanAlways {
			t.Fatal("a key that asks every time can be allowed always")
		}
		e.until("the run goes on", func() bool { n, _ := e.a.Agents.Runs.Get(ctx, r.ID); return n.Status == runs.StatusContinued })
		if r = e.settled(r.ID); r.Status != runs.StatusDone || strings.Count(string(r.Result), "denied by policy") != 2 {
			t.Fatalf("%+v %s", r, r.Result)
		}
	}
}
