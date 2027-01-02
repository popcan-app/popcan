package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/packs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/runtest"
	"github.com/popcan-app/popcan/internal/serverapps/serverappstest"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

const readySkill = `import { fn, s } from "popcan"
export const meta = { name: "Tool", description: "A tool", needs: [] }
export const ready = fn({ why: "Look", needs: [], mutates: false, returns: s.boolean() }, async () => true)
export const waits = fn({ why: "Look", needs: [], mutates: false, returns: s.boolean() }, async () => false)
export const first = fn({ why: "Run", needs: [], mutates: false, returns: s.number() }, async () => 1)
export const breaks = fn({ why: "Run", needs: [], mutates: false, returns: s.number() }, async () => { throw new Error("no") })
`

func TestAJoinBeginsWithTheMergedFiles(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	waitSkills(t, e.a)
	ctx := t.Context()
	e.askingChat()
	if _, err := e.a.Agents.Skills.Save(ctx, "tool", scripthost.Files{"index.ts": readySkill, "old.ts": "export const old = 1\n"}, "x", "Owner"); err != nil {
		t.Fatal(err)
	}
	have, err := packFiles{e.a}.Files(ctx, []string{"workflows/tool"})
	if err != nil || len(have) != 2 {
		t.Fatalf("%v %v", have, err)
	}
	next := maps.Clone(have)
	delete(next, "workflows/tool/old.ts")
	next["workflows/tool/new.ts"] = "export const fresh = 2\n"
	chats := packChats{e.a}
	chat, err := chats.Begin(ctx, packs.Joining{Title: "Join", Text: "Join both.", Files: next, Gone: []string{"workflows/tool/old.ts"}})
	if err != nil {
		t.Fatal(err)
	}
	e.idle(chat)
	if got, err := chats.Draft(ctx, chat, []string{"workflows/tool"}); err != nil || !maps.Equal(got, next) {
		t.Fatalf("%v %v", got, err)
	}
	if got, err := (packFiles{e.a}).Files(ctx, []string{"workflows/tool"}); err != nil || !maps.Equal(got, have) {
		t.Fatalf("main changed: %v %v", got, err)
	}
}

func TestThePhoneGetsTheAppOfAPack(t *testing.T) {
	t.Parallel()
	e := storeEnv(t)
	ctx := t.Context()
	p := packPhone{e.a}
	if here, err := p.App(ctx, newsApp); err != nil || here.There {
		t.Fatalf("%+v %v", here, err)
	}
	if err := p.Install(ctx, newsApp, "Daily News"); err != nil {
		t.Fatal(err)
	}
	here, err := p.App(ctx, newsApp)
	if err != nil || !here.There || here.Code != 7 || len(here.Signers) == 0 || here.Signers[0] != newsCert {
		t.Fatalf("%+v %v", here, err)
	}
	if err := p.Install(ctx, "com.example.nowhere", "Nowhere"); !errors.Is(err, packs.ErrNoStore) {
		t.Fatal(err)
	}
}

func TestTheFunctionsOfAPackRunForTheOwner(t *testing.T) {
	t.Parallel()
	a := buildWithSkills(t)
	ctx := t.Context()
	if _, err := a.Agents.Skills.Save(ctx, "tool", scripthost.Files{"index.ts": readySkill}, "x", "Owner"); err != nil {
		t.Fatal(err)
	}
	r := packRuns{a}
	for ref, want := range map[string]bool{"tool#ready": true, "tool#waits": false} {
		if got, err := r.Ready(ctx, ref); err != nil || got != want {
			t.Errorf("%s: %v %v", ref, got, err)
		}
	}
	if _, err := r.Ready(ctx, "tool#breaks"); err == nil {
		t.Error("what broke is ready")
	}
	if err := r.First(ctx, "tool#first"); err != nil {
		t.Error(err)
	}
	if err := r.First(ctx, "tool#breaks"); err == nil {
		t.Error("what broke went well")
	}
}

func TestAPhoneThatDoesNotAnswerIsLeftAloneForAWhile(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	a := bridgeApp(t)
	f := withFakeFleet(t, a, nil)
	if err := errors.Join(f.m.Start(ctx), f.m.WaitReady(ctx, 10*time.Second)); err != nil {
		t.Fatal(err)
	}
	if a.phoneLanguage(ctx) == "" {
		t.Fatal("the phone says no language")
	}
	a.language.at = time.Time{}
	gone, stop := context.WithCancel(ctx)
	stop()
	_ = a.phoneLanguage(gone)
	if !a.language.lost.IsZero() {
		t.Fatal("a page that was closed counts as a phone that is lost")
	}
	late, end := context.WithTimeout(ctx, -time.Second)
	defer end()
	if got := a.phoneLanguage(late); got != "" {
		t.Fatal(got)
	}
	if got := a.phoneLanguage(ctx); got != "" {
		t.Fatalf("it was asked again at once: %q", got)
	}
	a.language.lost = time.Now().Add(-packLanguageAgain)
	if a.phoneLanguage(ctx) == "" {
		t.Fatal("it is never asked again")
	}
}

func TestAppsHaveTheZoneOfTheComputerWhileNobodyChoseOne(t *testing.T) {
	t.Parallel()
	d := openDoor(t, func(a *App) {
		a.serverSide.ground = &serverAppGround{runtimes: serverappstest.Runtimes{"": runtest.NewFake(time.Now)}, digests: &serverappstest.Digests{}}
	})
	ctx := t.Context()
	d.a.Settings.OnHost("Asia/Tokyo")
	d.turn(t, "true")
	files := serverapps.ServerAppFiles{Compose: strings.Replace(notesFile, "{KEY: $KEY}", "{KEY: $KEY, TZ: $TZ}", 1)}
	zone := func(p spec.Plan) string {
		t.Helper()
		for _, s := range p.Services {
			for _, v := range s.Env {
				if v.Name == "TZ" {
					return fmt.Sprint(v.Value)
				}
			}
		}
		t.Fatalf("no zone in %+v", p)
		return ""
	}
	want := fmt.Sprint(spec.Plain("Asia/Tokyo"))
	p, lines := packServer{d.a}.read(ctx, "notes", files)
	if got := zone(p); got != want {
		t.Errorf("an app of a pack has %s: %v", got, lines)
	}
	if _, err := d.a.serverSide.apps.PutDraft(ctx, "notes", files, serverapps.By{Owner: true}); err != nil {
		t.Fatal(err)
	}
	row, err := d.a.Store.Q.ServerAppPlanNewest(ctx, "notes")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(row.Plan), &p); err != nil {
		t.Fatal(err)
	}
	if got := zone(p); got != want {
		t.Errorf("an app on the server has %s", got)
	}
}

func TestAServerAppIsThereBeforeItsSideIsReady(t *testing.T) {
	t.Parallel()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	s := packServer{&App{Store: st}}
	has := func(want bool) {
		t.Helper()
		if got, err := s.Has(t.Context(), "tool"); err != nil || got != want {
			t.Fatalf("%v %v, want %v", got, err, want)
		}
	}
	has(false)
	if err := st.Q.ServerAppCreate(t.Context(), db.ServerAppCreateParams{ID: "tool", Title: "Tool", Machine: "local", State: string(serverapps.Running)}); err != nil {
		t.Fatal(err)
	}
	has(true)
	if _, err := st.Q.ServerAppStateSet(t.Context(), db.ServerAppStateSetParams{ID: "tool", State: string(serverapps.Removed)}); err != nil {
		t.Fatal(err)
	}
	has(false)
}
