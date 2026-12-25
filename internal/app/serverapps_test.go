package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/config"
	appdoor "github.com/popcan-app/popcan/internal/door"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/runtest"
	"github.com/popcan-app/popcan/internal/serverapps/serverappstest"
	"github.com/popcan-app/popcan/internal/store"
)

const notesFile = `name: notes
services:
  web:
    image: example.org/notes:1
    environment: {KEY: $KEY}
x-popcan:
  version: 1
  web: {service: web, port: 80}
  secrets: {KEY: {make: password}}
`

func TestServerAppsWithTheRealStash(t *testing.T) {
	t.Parallel()
	a, err := Build(t.Context(), config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if err := a.Settings.Set(t.Context(), serverapps.Setting, "true"); err != nil {
		t.Fatal(err)
	}
	fake := runtest.NewFake(time.Now)
	m := a.startServerApps(t.Context(), serverAppGround{
		runtimes: serverappstest.Runtimes{"": fake}, digests: &serverappstest.Digests{}, files: &serverappstest.Files{},
		address: func(context.Context, string) string { return "https://notes.example.org" },
	})
	owner := serverapps.By{Key: "owner", Owner: true}
	ended := func(j serverapps.ServerJob) {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); j.Status == serverapps.JobRunning && time.Now().Before(end); time.Sleep(time.Millisecond) {
			if j, err = m.Job(t.Context(), j.ID); err != nil {
				t.Fatal(err)
			}
		}
		if j.Status != serverapps.JobDone {
			t.Fatalf("%+v", j)
		}
	}
	c, err := m.PutDraft(t.Context(), "notes", serverapps.ServerAppFiles{Compose: notesFile}, owner)
	if err != nil || c.Plan == nil {
		t.Fatalf("%+v %v", c, err)
	}
	pages := serverAppPages{m}
	if _, err := pages.Page(t.Context(), "notes"); !errors.Is(err, appdoor.ErrNoApp) {
		t.Fatalf("a draft has a page: %v", err)
	}
	done, err := m.Apply(t.Context(), "notes", serverapps.ServerAppApply{Plan: c.Plan.Hash}, owner)
	if err != nil {
		t.Fatal(err)
	}
	ended(*done.Job)
	key, err := m.ShowSecret(t.Context(), "notes", "KEY")
	if err != nil || len(key) < 20 {
		t.Fatalf("no password: %v", err)
	}
	if p, err := pages.Page(t.Context(), "notes"); err != nil || p.State != appdoor.Open || p.Web.Port != 80 {
		t.Fatalf("%+v %v", p, err)
	}
	if my, err := pages.ForPeople(t.Context(), []string{"notes", "gone"}); err != nil || len(my) != 1 || !my[0].Works {
		t.Fatalf("%+v %v", my, err)
	}
	j, err := m.Remove(t.Context(), "notes", true, owner)
	if err != nil {
		t.Fatal(err)
	}
	ended(j)
	if n := a.Surfaces.Stash.Count(t.Context()); n != 0 {
		t.Fatalf("%d entries are left in Stash", n)
	}
}

func TestTheOwnerHearsAboutServerApps(t *testing.T) {
	t.Parallel()
	a, err := Build(t.Context(), config.Config{DataDir: t.TempDir(), Listen: ":0"}, ":memory:", store.NopLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	for _, x := range []struct {
		n    serverapps.Notice
		want string
	}{
		{serverapps.Notice{App: "notes", Title: "Notes", Kind: serverapps.NoticeAsks, By: "Claude"}, "“Claude” asks to install or change the server app “Notes”"},
		{serverapps.Notice{App: "notes", Title: "Notes", Kind: serverapps.NoticeTrouble, Code: serverapps.CodeLimit}, "Server app “Notes” needs a look"},
		{serverapps.Notice{App: "notes", Title: "Notes", Kind: serverapps.NoticeJob, Job: serverapps.Change, Back: true}, "Server app “Notes” was not changed"},
		{serverapps.Notice{Kind: serverapps.NoticeAway}, "The machine of your server apps does not answer"},
	} {
		a.tellServerApp(t.Context(), x.n)
		items, _, err := a.Surfaces.Inbox.List(t.Context(), inbox.FilterAll, "", 10)
		if err != nil {
			t.Fatal(err)
		}
		heard := false
		for _, it := range items {
			heard = heard || it.Title == x.want
		}
		if !heard {
			t.Errorf("not told: %s", x.want)
		}
	}
}
