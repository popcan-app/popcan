package app

import (
	"testing"

	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/signin"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/vault"
)

const codeSkill = `import { fn, codes } from "popcan"
export const meta = { name: "Code", needs: ["stash.otp:shop"] }
export const code = fn({ why: "Code", needs: ["stash.otp:shop"] }, () => codes.totp("shop").code.length)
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
	if _, err := e.a.Agents.Skills.Save(ctx, "code", scripthost.Files{"index.ts": codeSkill}, "x", "Agent"); err != nil {
		t.Fatal(err)
	}
	e.approve("code")

	const goes, asks, refused = "goes", "asks", "refused"
	for _, x := range []struct {
		access       vault.Access
		answer       string
		signIn, code string
	}{
		{vault.AccessAll, agentpolicy.SignInSaved, goes, goes},
		{vault.AccessAll, agentpolicy.Ask, asks, asks},
		{vault.AccessAll, agentpolicy.Never, refused, refused},
		{vault.AccessAsk, agentpolicy.SignInSaved, asks, asks},
		{vault.AccessAsk, agentpolicy.Ask, asks, asks},
		{vault.AccessAsk, agentpolicy.Never, refused, refused},
		{vault.AccessMe, agentpolicy.SignInSaved, asks, refused},
		{vault.AccessMe, agentpolicy.Ask, asks, refused},
		{vault.AccessMe, agentpolicy.Never, refused, refused},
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

		got := refused
		tk, err := e.a.Surfaces.SignIn.Request(ctx, signin.Caller{Key: "agent:x", Label: "X", Reader: "agents", Chat: name}, signin.Request{App: shopApp, Fields: []string{"login", "password"}, Reason: "r"})
		if err == nil {
			got = map[string]string{signin.StatusAnswered: goes, signin.StatusPending: asks}[tk.Status]
		}
		if got != x.signIn {
			t.Errorf("%s: a sign-in %s, want %s: %v", name, got, x.signIn, err)
		}

		r, err := e.a.Agents.Runs.Submit(ctx, runs.Request{Ref: "code#code", Caller: skills.Caller{Kind: "task", ID: "t"}, CallerLabel: "Test"})
		if err != nil {
			t.Fatal(name, err)
		}
		r = e.settled(r.ID)
		got = map[string]string{runs.StatusDone: goes, runs.StatusWaiting: asks, runs.StatusFailed: refused}[r.Status]
		if got != x.code {
			t.Errorf("%s: a code %s, want %s: %s", name, got, x.code, r.Error)
		}
		if got == asks {
			for _, it := range e.waiting() {
				_ = e.a.Surfaces.Inbox.Decide(ctx, it.ID, it.Nonce, inbox.Deny)
			}
		}
	}
}
