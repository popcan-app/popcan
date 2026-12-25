package app

import (
	"context"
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

var errUntold = errors.New("no card")

type untold struct{ skills.Notices }

func (untold) RevertAsks(context.Context, skills.SkillApply, []skills.FileDiff) error {
	return errUntold
}

func TestRevertAsksAboutAPagePublishedSince(t *testing.T) {
	t.Parallel()
	for name, published := range map[string]bool{"published since": true, "never published": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newSendEnv(t)
			ctx := t.Context()
			buildsPages(t, e.a)
			sk, helper := e.a.Agents.Skills, skills.Caller{Kind: "token", ID: "tok_1", Allow: func(string) bool { return true }}
			e.set("agents.delete", agentpolicy.Never)
			source := sendingPage
			if _, err := sk.EditWorkspace(ctx, helper, "Helper", []skills.FileChange{{Path: "public/textme/index.tsx", Content: &source}}, false, "Change"); err != nil {
				t.Fatal(err)
			}
			res, err := sk.ApplyWorkspace(ctx, helper, "Helper", "")
			if err != nil || !res.Applied {
				t.Fatalf("%+v %v", res, err)
			}
			card := func() inbox.InboxItem {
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
			there := func() bool {
				t.Helper()
				l, err := e.a.published.List(ctx)
				if err != nil {
					t.Fatal(err)
				}
				return slices.ContainsFunc(l.Pages, func(p publish.SharedPage) bool { return p.Name == "textme" })
			}
			open := func() bool {
				return (&door{t: t, a: e.a, h: e.a.PagesHandler()}).ask(http.MethodGet, "https://pages.example/textme/", "", nil).StatusCode == http.StatusOK
			}
			revert := func(it inbox.InboxItem, want error) {
				t.Helper()
				if err := e.a.Surfaces.Inbox.Answer(ctx, it.ID, it.Nonce, answerRevert); !errors.Is(err, want) {
					t.Fatal(err)
				}
			}
			old := card()
			if published {
				l, err := e.a.published.List(ctx)
				if err != nil || len(l.Pages) != 1 {
					t.Fatal(l, err)
				}
				lookAt(t, e.a, "textme")
				if _, err := e.a.published.Publish(ctx, "textme", l.Pages[0].Version, true, nil, &publish.SharedLinkInput{Kind: publish.KindReadable, Path: "textme"}); err != nil {
					t.Fatal(err)
				}
				sk.SetNotices(untold{})
				for range 2 {
					if _, err := sk.Revert(ctx, res.Apply); !errors.Is(err, errUntold) || !open() {
						t.Fatalf("taken back though the owner was not told: %v", err)
					}
				}
				sk.SetNotices(skillNotices{in: e.a.Surfaces.Inbox, audit: e.a.Audit, loc: e.a.Settings.Location})
				revert(old, inbox.ErrNoEffect)
				if !open() {
					t.Fatal("the page went offline without a word about it")
				}
				if old = card(); old.Title != "Taking back the change of Helper takes the public page “textme” offline" || !strings.HasPrefix(old.Body, "Published on ") {
					t.Fatalf("%+v", old)
				}
			}
			revert(old, nil)
			if open() || there() {
				t.Fatal("the change was not taken back")
			}
		})
	}
}
