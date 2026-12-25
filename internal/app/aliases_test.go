package app

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/aliases"
	"github.com/popcan-app/popcan/internal/aliases/aliasestest"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/secrets/stash"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/vault"
	"github.com/popcan-app/popcan/internal/work"
)

func aliasApp(t *testing.T) (*App, *aliasestest.Cloud, *work.Work) {
	t.Helper()
	a, cloud := mailApp(t), aliasestest.New(t)
	a.aliases = aliases.New(aliases.Deps{Q: a.Store.Q, Secrets: stash.New(a.Surfaces.Stash), Now: time.Now, Log: a.Log, HTTP: cloud.Client()})
	if err := a.aliases.Connect(t.Context(), aliases.SimpleLogin, aliasestest.SimpleLoginKey); err != nil {
		t.Fatal(err)
	}
	cloud.Calls()
	w, err := a.Works.Begin(work.KindChat, "agent:builtin", "t", 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Works.End(w) })
	return a, cloud, w
}

func loginsOf(t *testing.T, a *App, address string) []vault.AutofillRecord {
	t.Helper()
	recs, err := a.Surfaces.Stash.AutofillRecords(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return slices.DeleteFunc(recs, func(r vault.AutofillRecord) bool { return r.Username != address })
}

func TestTheAddressForASiteComesInOrder(t *testing.T) {
	t.Parallel()
	a, cloud, w := aliasApp(t)
	tools := a.mailTools(nil)
	get := func(c toolbox.Caller, site string) toolbox.SiteAddress {
		t.Helper()
		got, err := tools.Address(t.Context(), c, w, site, "")
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	saveLogin(t, a, "one.example", "me@example.com", vault.AccessAll)
	cloud.Add(aliasestest.Alias{Address: "one@sl.example", Note: "one.example"}, aliasestest.Alias{Address: "old@sl.example", Note: "old.example"})
	if got := get(builtinAgent, "one.example"); got.Source != toolbox.AddressSaved || got.Address != "me@example.com" || len(cloud.Calls()) != 0 {
		t.Fatalf("a saved login: %+v", got)
	}
	if got := get(builtinAgent, "www.old.example"); got.Source != toolbox.AddressAlias || got.Address != "old@sl.example" || len(cloud.Aliases()) != 2 {
		t.Fatalf("an alias of the site: %+v", got)
	}
	if got := get(mcpClient, "new.example"); got.Source != toolbox.AddressNone || got.Address != "" || len(cloud.Aliases()) != 2 {
		t.Fatalf("a client without mail.write made an alias: %+v", got)
	}
	made := get(builtinAgent, "new.example")
	if made.Source != toolbox.AddressNew || !strings.HasSuffix(made.Address, "@sl.example") || made.Next != "" {
		t.Fatalf("new alias: %+v", made)
	}
	if recs := loginsOf(t, a, made.Address); len(recs) != 1 || recs[0].Access != vault.AccessAll || !recs[0].NoClients {
		t.Fatalf("the alias is not a login: %+v", recs)
	}
	if again := get(builtinAgent, "app.new.example"); again.Address != made.Address || again.Source != toolbox.AddressSaved || len(cloud.Aliases()) != 3 {
		t.Fatalf("second time: %+v, first %+v", again, made)
	}
}

func TestARefusalNeverGivesTheOwnersAddress(t *testing.T) {
	t.Parallel()
	a, cloud, w := aliasApp(t)
	saveLogin(t, a, "one.example", "me@example.com", vault.AccessAll)
	run := skillRun(t, a, w, "run_1", "schedule", false)
	for _, status := range []int{0, http.StatusUnauthorized, http.StatusForbidden, http.StatusTooManyRequests, http.StatusBadGateway} {
		cloud.Break(status)
		cloud.Fill(true)
		got, err := a.mailTools(nil).Address(t.Context(), builtinAgent, w, "new.example", "")
		if err != nil || got.Source != toolbox.AddressNone || got.Address != "" || len(got.Choose) != 0 || !strings.Contains(got.Next, "alias service") || !strings.Contains(got.Next, "Tell the owner") || strings.Contains(got.Next, "@") || strings.Contains(got.Next, aliasestest.SimpleLoginKey) {
			t.Fatalf("%d: %+v %v", status, got, err)
		}
		if at, err := a.skillCodes().Address(run, skills.CommCaller{}, "new.example"); err == nil || at.Address != "" || !strings.Contains(err.Error(), "Tell the owner") {
			t.Fatalf("%d: a skill got %+v %v", status, at, err)
		}
	}
}

func skillRun(t *testing.T, a *App, w *work.Work, id, kind string, draft bool) context.Context {
	t.Helper()
	return skillRunBy(t, a, w, id, kind, "c", draft)
}

func skillRunBy(t *testing.T, a *App, w *work.Work, id, kind, caller string, draft bool) context.Context {
	t.Helper()
	if err := a.Store.Q.InsertRun(t.Context(), db.InsertRunParams{ID: id, Ref: "shop.main", Skill: "shop", Function: "main", CallerKind: kind, CallerID: caller, Status: "running"}); err != nil {
		t.Fatal(err)
	}
	return runs.With(work.With(t.Context(), w), runs.Running{ID: id, Skill: "shop", Draft: draft})
}

func TestASkillGetsTheAddressByTheSameRule(t *testing.T) {
	t.Parallel()
	a, cloud, w := aliasApp(t)
	codes := a.skillCodes()
	plain, client, draft := skillRun(t, a, w, "run_1", "schedule", false), skillRun(t, a, w, "run_2", "token", false), skillRun(t, a, w, "run_3", "schedule", true)
	if got, err := codes.Address(draft, skills.CommCaller{}, "new.example"); err == nil || len(cloud.Aliases()) != 0 {
		t.Fatalf("a draft made an alias: %+v %v", got, err)
	}
	made, err := codes.Address(plain, skills.CommCaller{}, "new.example")
	if err != nil || !made.New || made.Site != "new.example" || len(loginsOf(t, a, made.Address)) != 1 {
		t.Fatalf("%+v %v", made, err)
	}
	if got, err := codes.Address(draft, skills.CommCaller{}, "new.example"); err != nil || got.Address != made.Address || got.New {
		t.Fatalf("%+v %v", got, err)
	}
	task := skillRun(t, a, w, "run_5", "task", false)
	for _, run := range []context.Context{client, task} {
		if got, err := codes.Address(run, skills.CommCaller{}, "new.example"); err == nil {
			t.Fatalf("a run for a client got what the client would not: %+v", got)
		}
	}
	before := len(cloud.Aliases())
	reader, _, err := a.Auth.CreateAPIToken(t.Context(), "reads", []string{"codes.read"})
	if err != nil {
		t.Fatal(err)
	}
	for _, run := range []context.Context{client, task, skillRunBy(t, a, w, "run_6", "token", reader, false)} {
		if got, err := codes.Address(run, skills.CommCaller{}, "fresh.example"); err == nil || len(cloud.Aliases()) != before {
			t.Fatalf("a run for a client without the right made an alias: %+v %v", got, err)
		}
	}
	writer, _, err := a.Auth.CreateAPIToken(t.Context(), "writes", []string{"codes.read", "mail.write"})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := codes.Address(skillRunBy(t, a, w, "run_4", "token", writer, false), skills.CommCaller{}, "fresh.example"); err != nil || !got.New {
		t.Fatalf("a run for a client with the right: %+v %v", got, err)
	}
	saveLogin(t, a, "asked.example", "me@example.com", vault.AccessAsk)
	saveLogin(t, a, "two.example", "a@example.com", vault.AccessAll)
	saveLogin(t, a, "two.example", "b@example.com", vault.AccessAll)
	for _, site := range []string{"asked.example", "two.example"} {
		if got, err := codes.Address(plain, skills.CommCaller{}, site); err == nil || strings.Contains(err.Error(), "@") {
			t.Fatalf("%s: %+v %v", site, got, err)
		}
	}
}

func TestAnAliasIsKeptWithoutStash(t *testing.T) {
	t.Parallel()
	a, cloud, w := aliasApp(t)
	if _, err := a.Store.DB.ExecContext(t.Context(), `CREATE TRIGGER no_stash BEFORE INSERT ON stash_entries BEGIN SELECT RAISE(ABORT, 'no'); END`); err != nil {
		t.Fatal(err)
	}
	made, err := a.mailTools(nil).Address(t.Context(), builtinAgent, w, "new.example", "")
	if err != nil || made.Source != toolbox.AddressNew || made.Address == "" || made.Next == "" {
		t.Fatalf("%+v %v", made, err)
	}
	if again, err := a.mailTools(nil).Address(t.Context(), builtinAgent, w, "new.example", ""); err != nil || again.Source != toolbox.AddressAlias || again.Address != made.Address || len(cloud.Aliases()) != 1 {
		t.Fatalf("%+v %v", again, err)
	}
}

func TestASavedAddressDoesNotWaitForTheAliasService(t *testing.T) {
	t.Parallel()
	a, _, w := aliasApp(t)
	saveLogin(t, a, "one.example", "me@example.com", vault.AccessAll)
	a.addresses.Lock()
	defer a.addresses.Unlock()
	done := make(chan string, 1)
	go func() {
		got, _ := a.mailTools(nil).Address(context.WithoutCancel(t.Context()), builtinAgent, w, "one.example", "")
		done <- got.Address
	}()
	select {
	case got := <-done:
		if got != "me@example.com" {
			t.Fatal(got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("it waits")
	}
}
