package app

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/mail"
	"github.com/popcan-app/popcan/internal/mailbox/mailboxtest"
	"github.com/popcan-app/popcan/internal/signals"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/vault"
	"github.com/popcan-app/popcan/internal/work"
)

func mailApp(t *testing.T) *App {
	t.Helper()
	a, err := Build(t.Context(), config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	return a
}

func saveLogin(t *testing.T, a *App, site, username string, access vault.Access) {
	t.Helper()
	pw := "secret-1"
	in := vault.StashInput{Kind: vault.KindLogin, Name: site, Username: username, Value: &pw, Sites: []string{site}, Access: access}
	if _, err := a.Surfaces.Stash.Create(t.Context(), in, vault.StashActor{Kind: "you"}); err != nil {
		t.Fatal(err)
	}
}

var (
	builtinAgent = toolbox.Caller{Kind: "agent", ID: "builtin", Label: "Built-in agent"}
	mcpClient    = toolbox.Caller{Kind: "token", ID: "tok_1", Label: "Client", Can: func(s string) bool { return s == "codes.read" }}
)

func TestAddressForASite(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a := mailApp(t)
	tools := a.mailTools(nil)
	w, err := a.Works.Begin(work.KindChat, "agent:builtin", "t", 0)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Works.End(w)
	get := func(c toolbox.Caller, site, picked string) toolbox.SiteAddress {
		t.Helper()
		got, err := tools.Address(ctx, c, w, site, picked)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	if got := get(builtinAgent, "new.example", ""); got.Source != toolbox.AddressNone || got.Address != "" || !strings.Contains(got.Next, "no domain for aliases") {
		t.Fatalf("no alias domain: %+v", got)
	}
	saveLogin(t, a, "one.example", "me@example.com", vault.AccessAll)
	if got := get(builtinAgent, "https://www.one.example/login", ""); got.Source != toolbox.AddressSaved || got.Address != "me@example.com" || got.Site != "one.example" {
		t.Fatalf("one login: %+v", got)
	}
	saveLogin(t, a, "asked.example", "me@example.com", vault.AccessAsk)
	for _, c := range []toolbox.Caller{builtinAgent, mcpClient} {
		if got := get(c, "asked.example", ""); got.Address != "" || got.Next == "" {
			t.Fatalf("a login that asks first: %+v", got)
		}
	}
	saveLogin(t, a, "two.example", "a@example.com", vault.AccessAll)
	saveLogin(t, a, "two.example", "b@example.com", vault.AccessAll)
	saveLogin(t, a, "two.example", "hidden@example.com", vault.AccessAsk)
	got := get(builtinAgent, "two.example", "")
	if !slices.Equal(got.Choose, []string{"a@example.com", "b@example.com"}) || got.Address != "" {
		t.Fatalf("several logins: %+v", got)
	}
	if b, _ := json.Marshal(got); strings.Contains(string(b), "@") {
		t.Fatalf("the choice reaches the agent: %s", b)
	}
	if got := get(builtinAgent, "two.example", "b@example.com"); got.Address != "b@example.com" {
		t.Fatalf("picked: %+v", got)
	}
	if got := get(builtinAgent, "two.example", "hidden@example.com"); got.Address != "" || len(got.Choose) != 2 {
		t.Fatalf("picked what is not offered: %+v", got)
	}

	if err := a.Settings.Set(ctx, mail.KeyAliasDomains, "box.example"); err != nil {
		t.Fatal(err)
	}
	if got := get(mcpClient, "new.example", ""); got.Source != toolbox.AddressNone {
		t.Fatalf("a client without mail.write made an alias: %+v", got)
	}
	made := get(builtinAgent, "new.example", "")
	if made.Source != toolbox.AddressNew || !strings.HasSuffix(made.Address, "@box.example") || made.Next != "" {
		t.Fatalf("new alias: %+v", made)
	}
	recs, err := a.Surfaces.Stash.AutofillRecords(ctx)
	if err != nil || !slices.ContainsFunc(recs, func(r vault.AutofillRecord) bool { return r.Username == made.Address }) {
		t.Fatalf("the alias is not a login: %+v %v", recs, err)
	}
	if again := get(builtinAgent, "app.new.example", ""); again.Address != made.Address {
		t.Fatalf("second time: %+v, first %+v", again, made)
	}
	if _, err := a.Surfaces.Mail.CreateAlias(ctx, mail.MailAliasInput{Site: "old.example"}); err != nil {
		t.Fatal(err)
	}
	if got := get(builtinAgent, "old.example", ""); got.Source != toolbox.AddressAlias {
		t.Fatalf("an alias of the site: %+v", got)
	}
	if err := a.Settings.Set(ctx, mail.KeyAliasPerSignup, "false"); err != nil {
		t.Fatal(err)
	}
	if got := get(builtinAgent, "other.example", ""); got.Source != toolbox.AddressNone {
		t.Fatalf("aliases are off: %+v", got)
	}
}

func TestAgentsReadMailWithoutCodesAndLinks(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a := mailApp(t)
	srv, add := mailboxtest.IMAPServer(t, "alex", "secret")
	acc, err := a.Surfaces.Mail.Create(ctx, mail.MailAccountInput{
		Name: "P", Address: "alex@example.com", Kind: mail.KindIMAP,
		IMAP: &mail.MailServerConfig{Host: srv.Host, Port: srv.Port, Security: "none", Username: "alex"}, Password: "secret",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Surfaces.Mail.SyncNow(ctx, acc.ID); err != nil {
		t.Fatal(err)
	}
	add([]byte("From: Greenleaf <no-reply@greenleaf.example>\r\nTo: alex@example.com\r\nSubject: Your code 739204\r\nMessage-Id: <otp1@greenleaf.example>\r\n\r\nYour Greenleaf code is 739204, or open https://greenleaf.example/verify?token=ab12cd34ef56\r\n"))
	if _, err := a.Surfaces.Mail.SyncNow(ctx, acc.ID); err != nil {
		t.Fatal(err)
	}
	tools := a.mailTools(nil)
	for _, c := range []toolbox.Caller{builtinAgent, mcpClient, {Kind: "owner", ID: "owner"}} {
		hits, reads, err := tools.Search(ctx, c, toolbox.MailQuery{Limit: 10})
		if err != nil || len(hits) != 1 || reads == "" {
			t.Fatalf("%s: %+v %v", c.Kind, hits, err)
		}
		m, err := tools.Read(ctx, c, hits[0].ID)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal([]any{hits, m})
		if s := string(b); strings.Contains(s, "739204") || strings.Contains(s, "ab12cd34ef56") || !strings.Contains(s, "Greenleaf") || !strings.Contains(s, "greenleaf.example") {
			t.Fatalf("%s: %s", c.Kind, s)
		}
		if hits, _, _ := tools.Search(ctx, c, toolbox.MailQuery{Query: "739204", Limit: 10}); len(hits) != 0 {
			t.Fatalf("%s: search tells the code", c.Kind)
		}
	}
	if got, err := tools.Wait(ctx, builtinAgent, toolbox.MailQuery{Query: "greenleaf", Since: time.Now().Add(-time.Hour), Limit: 10}, 0); err != nil || len(got) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	if s := a.agentSettings(ctx).Scopes; !slices.Contains(s, "mail.read") {
		t.Fatal("built-in agent lacks mail.read")
	}
	if err := a.Settings.Set(ctx, mail.KeyAgentRead, mail.ReadNothing); err != nil {
		t.Fatal(err)
	}
	if s := a.agentSettings(ctx).Scopes; slices.Contains(s, "mail.read") {
		t.Fatal("built-in agent has mail.read while it may read nothing")
	}
}

func TestOpenLinkNeedsAClaim(t *testing.T) {
	t.Parallel()
	a := mailApp(t)
	w, err := a.Works.Begin(work.KindChat, "agent:builtin", "t", 0)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Works.End(w)
	if _, err := a.mailTools(a.Agents.WebContent).OpenLink(t.Context(), builtinAgent, w, 0, "sg_none"); !errors.Is(err, signals.ErrNoLink) {
		t.Fatal(err)
	}
}
