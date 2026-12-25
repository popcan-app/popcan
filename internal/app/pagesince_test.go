package app

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/publish"
	"github.com/popcan-app/popcan/internal/skills"
)

func TestAnOldCardAsksAgainAboutAPagePublishedSince(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		delete string
		again  bool
	}{
		"the owner is asked about deleting": {agentpolicy.Ask, true},
		"agents may delete":                 {agentpolicy.Yes, true},
		"agents never delete":               {agentpolicy.Never, false},
		"the agent applies it again":        {agentpolicy.Ask, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newSendEnv(t)
			ctx := t.Context()
			buildsPages(t, e.a)
			sk, agentCaller := e.a.Agents.Skills, skills.Caller{Kind: "token", ID: "tok_1", Allow: func(string) bool { return false }}
			change := func(c skills.Caller, by string, files map[string]*string) skills.ApplyResult {
				t.Helper()
				var changes []skills.FileChange
				for path, content := range files {
					changes = append(changes, skills.FileChange{Path: path, Content: content, Delete: content == nil})
				}
				if _, err := sk.EditWorkspace(ctx, c, by, changes, false, "Change"); err != nil {
					t.Fatal(err)
				}
				res, err := sk.ApplyWorkspace(ctx, c, by, "")
				if err != nil {
					t.Fatal(err)
				}
				return res
			}
			open := func() []inbox.InboxItem {
				t.Helper()
				items, _, err := e.a.Surfaces.Inbox.List(ctx, inbox.FilterAll, "", 50)
				if err != nil {
					t.Fatal(err)
				}
				return slices.DeleteFunc(items, func(it inbox.InboxItem) bool { return it.Status != inbox.StatusPending || it.Sender != "Helper" })
			}
			shown := func() bool {
				return (&door{t: t, a: e.a, h: e.a.PagesHandler()}).ask(http.MethodGet, "https://pages.example/textme/", "", nil).StatusCode == http.StatusOK
			}
			source, rule := sendingPage, "Be kind.\n"
			if res := change(skills.Caller{Kind: "owner"}, "Owner", map[string]*string{"public/textme/index.tsx": &source}); !res.Applied {
				t.Fatalf("%+v", res)
			}
			e.set("agents.delete", c.delete)
			if res := change(agentCaller, "Helper", map[string]*string{"public/textme/index.tsx": nil, "AGENTS.local.md": &rule}); !res.Review {
				t.Fatalf("%+v", res)
			}
			old := open()
			if len(old) != 1 || strings.Contains(old[0].Title, "offline") {
				t.Fatalf("%+v", old)
			}
			list, err := e.a.published.List(ctx)
			if err != nil || len(list.Pages) != 1 {
				t.Fatal(list, err)
			}
			lookAt(t, e.a, "textme")
			if _, err := e.a.published.Publish(ctx, "textme", list.Pages[0].Version, true, nil, &publish.SharedLinkInput{Kind: publish.KindReadable, Path: "textme"}); err != nil {
				t.Fatal(err)
			}

			if name == "the agent applies it again" {
				if res, err := sk.ApplyWorkspace(ctx, agentCaller, "Helper", ""); err != nil || !res.Review {
					t.Fatalf("%+v %v", res, err)
				}
			} else if err := e.a.Surfaces.Inbox.Answer(ctx, old[0].ID, old[0].Nonce, answerAccept); !errors.Is(err, inbox.ErrNoEffect) {
				t.Fatal(err)
			}
			if !shown() {
				t.Fatal("the page went offline without a word about it")
			}
			now := open()
			if !c.again {
				items, _, _ := e.a.Surfaces.Inbox.List(ctx, inbox.FilterAll, "", 50)
				if len(now) != 0 || !slices.ContainsFunc(items, func(it inbox.InboxItem) bool { return strings.Contains(it.Body, "you do not let agents delete") }) {
					t.Fatalf("%+v", items)
				}
				return
			}
			if len(now) != 1 || now[0].Title != "Helper wants to take the public page “textme” offline" || !strings.HasPrefix(now[0].Body, "Published on ") {
				t.Fatalf("%+v", now)
			}
			if err := e.a.Surfaces.Inbox.Answer(ctx, now[0].ID, now[0].Nonce, answerAccept); err != nil {
				t.Fatal(err)
			}
			if shown() || len(open()) != 0 {
				t.Fatal("the answer to the new card counted for nothing")
			}
		})
	}
}

func TestANewCardNamesEveryPageItTakesOfflineOnce(t *testing.T) {
	t.Parallel()
	e := newSendEnv(t)
	ctx := t.Context()
	buildsPages(t, e.a)
	sk := e.a.Agents.Skills
	change := func(c skills.Caller, by string, files ...skills.FileChange) skills.ApplyResult {
		t.Helper()
		if _, err := sk.EditWorkspace(ctx, c, by, files, false, "Change"); err != nil {
			t.Fatal(err)
		}
		res, err := sk.ApplyWorkspace(ctx, c, by, "")
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	publishPage := func(name string) {
		t.Helper()
		list, err := e.a.published.List(ctx)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(list.Pages, func(p publish.SharedPage) bool { return p.Name == name })
		if i < 0 {
			t.Fatalf("%+v", list)
		}
		lookAt(t, e.a, name)
		if _, err := e.a.published.Publish(ctx, name, list.Pages[i].Version, true, nil, &publish.SharedLinkInput{Kind: publish.KindReadable, Path: name}); err != nil {
			t.Fatal(err)
		}
	}
	open := func() inbox.InboxItem {
		t.Helper()
		items, _, err := e.a.Surfaces.Inbox.List(ctx, inbox.FilterAll, "", 50)
		if err != nil {
			t.Fatal(err)
		}
		items = slices.DeleteFunc(items, func(it inbox.InboxItem) bool { return it.Status != inbox.StatusPending || it.Sender != "Helper" })
		if len(items) != 1 {
			t.Fatalf("%+v", items)
		}
		return items[0]
	}
	source := sendingPage
	change(skills.Caller{Kind: "owner"}, "Owner",
		skills.FileChange{Path: "public/one/index.tsx", Content: &source}, skills.FileChange{Path: "public/two/index.tsx", Content: &source})
	publishPage("one")
	e.set("agents.delete", agentpolicy.Ask)
	agentCaller := skills.Caller{Kind: "token", ID: "tok_1", Allow: func(string) bool { return false }}
	if res := change(agentCaller, "Helper", skills.FileChange{Path: "public/one/index.tsx", Delete: true}, skills.FileChange{Path: "public/two/index.tsx", Delete: true}); !res.Review {
		t.Fatalf("%+v", res)
	}
	publishPage("two")
	old := open()
	if err := e.a.Surfaces.Inbox.Answer(ctx, old.ID, old.Nonce, answerAccept); !errors.Is(err, inbox.ErrNoEffect) {
		t.Fatal(err)
	}
	if now := open(); now.ID == old.ID || strings.Count(now.Body, "“one”") != 1 || strings.Count(now.Body, "“two”") != 1 {
		t.Fatalf("%q", now.Body)
	}
}
