package widgets_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/contracts/phone"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/widgetdef"
	"github.com/popcan-app/popcan/internal/widgets"
)

const phoneDef = `{"title":"Docs","face":{"title":"Scanned",
	"buttons":[{"label":"Scan","action":"open:page:docs/scan?mode=qr"},{"label":"Sort","action":"docs#sort"}],
	"rows":[{"title":"Wallet","action":"open:/wallet"},{"title":"Old","action":"open:page:docs/gone"}]},
	"blocks":[{"type":"reveal","label":"Door","button":"Show","secret":{"text":"471 902"}}]}`

// snapshotOf checks a snapshot against the contract a phone reads, field for field.
func snapshotOf(t *testing.T, s widgets.PhoneSnapshot) phone.Snapshot {
	t.Helper()
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if err := phone.Check(raw); err != nil {
		t.Fatalf("the contract refuses %s: %v", raw, err)
	}
	got, err := phone.Decode(raw)
	if err != nil {
		t.Fatalf("the contract refuses %s: %v", raw, err)
	}
	again, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var a, b map[string]any
	if json.Unmarshal(raw, &a) != nil || json.Unmarshal(again, &b) != nil || !reflect.DeepEqual(a, b) {
		t.Fatalf("fields differ from the contract:\n%s\n%s", raw, again)
	}
	return got
}

func phoneService(t *testing.T) (*widgets.Service, *apitest.Env) {
	t.Helper()
	e := apitest.New(t)
	svc := widgets.New(e.Store.Q, func() time.Time { return time.Unix(100, 0) })
	declared := map[string]bool{"open:page:docs/scan?mode=qr": true, "open:page:docs/gone": true}
	svc.SetLinks(func(_ context.Context, l widgetdef.Link) error {
		if declared[l.String()] {
			return nil
		}
		return errors.New("no such page")
	})
	if _, err := svc.Define(t.Context(), "skill:docs", "docs", def(t, phoneDef)); err != nil {
		t.Fatal(err)
	}
	delete(declared, "open:page:docs/gone")
	return svc, e
}

func TestAPhoneGetsTheWidgetWithTheLinksItsPressesOpen(t *testing.T) {
	svc, _ := phoneService(t)
	ctx := t.Context()
	s, err := svc.Render(ctx, "docs", "android", "m")
	if err != nil {
		t.Fatal(err)
	}
	got := snapshotOf(t, s)
	if got.Size != "m" || got.Frame.W != 360 || got.Frame.H != 234 || got.TTL != widgets.PhoneTTL || s.Tree.Size != "m" {
		t.Fatalf("%+v", got)
	}
	raw, _ := json.Marshal(s)
	if strings.Contains(string(raw), "471 902") {
		t.Fatal("the secret of a reveal block reached the phone")
	}
	paths := map[string]string{}
	for _, l := range s.Links {
		paths[l.Path] = l.ActionID
	}
	if len(s.Links) != 2 || paths["/pages/docs/scan?mode=qr"] == "" || paths["/wallet"] == "" {
		t.Fatalf("links %+v", s.Links)
	}
	if s.Taps["face.buttons.0"] != paths["/pages/docs/scan?mode=qr"] || s.Taps["face.buttons.1"] == "" || s.Taps["face.rows.1"] == "" {
		t.Fatalf("taps %+v", s.Taps)
	}
	w, err := svc.Get(ctx, "docs")
	if err != nil || got.Version != w.UpdatedAt {
		t.Fatalf("version %d, widget %+v %v", got.Version, w, err)
	}
	a, err := svc.Tap(ctx, "docs", widgets.TapRequest{Action: paths["/pages/docs/scan?mode=qr"], Version: got.Version, Key: "phone-key-00000001", Size: got.Size})
	if err != nil || a.Outcome != widgets.OutcomeOpen || a.Open != "/pages/docs/scan?mode=qr" {
		t.Fatalf("a press on the link opens elsewhere: %+v %v", a, err)
	}
	ios, err := svc.Render(ctx, "docs", "ios", "m")
	if err != nil || snapshotOf(t, ios).Frame.W != 338 || ios.Rev != s.Rev {
		t.Fatalf("%+v %v", ios, err)
	}
}

func TestTheRevOfASnapshotFollowsItsTree(t *testing.T) {
	svc, _ := phoneService(t)
	ctx := t.Context()
	first, err := svc.Render(ctx, "docs", "android", "s")
	if err != nil {
		t.Fatal(err)
	}
	same, err := svc.Render(ctx, "docs", "android", "s")
	if err != nil || same.Rev != first.Rev {
		t.Fatalf("%s %s %v", first.Rev, same.Rev, err)
	}
	if _, err := svc.Update(ctx, "skill:docs", "docs", &widgetdef.Face{Title: "Changed"}, nil); err != nil {
		t.Fatal(err)
	}
	after, err := svc.Render(ctx, "docs", "android", "s")
	if err != nil || after.Rev == first.Rev {
		t.Fatalf("%s %s %v", first.Rev, after.Rev, err)
	}
}

func TestAPhoneAsksForWhatCannotBeDrawn(t *testing.T) {
	svc, _ := phoneService(t)
	ctx := t.Context()
	if _, err := svc.Render(ctx, "nope", "android", "s"); !errors.Is(err, widgets.ErrNotFound) {
		t.Fatal(err)
	}
	for _, c := range [][2]string{{"web", "s"}, {"android", "w"}, {"ios", ""}} {
		if _, err := svc.Render(ctx, "docs", c[0], c[1]); !errors.Is(err, widgets.ErrInvalid) {
			t.Fatalf("%v: %v", c, err)
		}
	}
}

func TestAViewsWidgetAnswersTheNearestSizeItHas(t *testing.T) {
	b := newBench(t)
	if err := b.publish(map[string]string{"s": smallDef, "l": largeDef}); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	seen := 0
	b.svc.SetSeen(func(slug, id string) {
		if slug == "shop" && id == "glasses" {
			seen++
		}
	})
	for asked, want := range map[string]string{"s": "Small", "m": "Large", "l": "Large"} {
		s, err := b.svc.Render(ctx, "glasses", "ios", asked)
		if err != nil {
			t.Fatal(err)
		}
		got := snapshotOf(t, s)
		if s.Tree.Face.Title != want || got.TTL != widgets.PhoneTTL {
			t.Fatalf("%s: %s %d", asked, s.Tree.Face.Title, got.TTL)
		}
		raw, _ := json.Marshal(s)
		if strings.Contains(string(raw), "471 902") {
			t.Fatal("the secret of a reveal block reached the phone")
		}
	}
	if seen != 3 {
		t.Fatalf("the view was told of %d looks", seen)
	}
	large, err := b.svc.Render(ctx, "glasses", "android", "l")
	if err != nil {
		t.Fatal(err)
	}
	a, err := b.svc.Tap(ctx, "glasses", widgets.TapRequest{Action: large.Taps["blocks.0"], Version: large.Version, Key: "phone-key-00000002", Size: large.Size})
	if err != nil || a.Outcome != widgets.OutcomeDone {
		t.Fatalf("a press from the snapshot: %+v %v", a, err)
	}
	if err := b.env.Store.Q.PutRenderedView(ctx, db.PutRenderedViewParams{Skill: "shop", Name: "glasses", Size: "s", Kind: "widget", Item: "glasses", Tree: mustTree(t, smallDef), Signals: "c42"}); err != nil {
		t.Fatal(err)
	}
	s, err := b.svc.Render(ctx, "glasses", "android", "s")
	if err != nil || s.TTL != widgets.PhoneTTLLive {
		t.Fatalf("a widget drawn with the clock: %d %v", s.TTL, err)
	}
	if err := b.publish(map[string]string{"w": smallDef}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.svc.Render(ctx, "glasses", "android", "s"); !errors.Is(err, widgets.ErrInvalid) {
		t.Fatalf("a widget drawn only wide: %v", err)
	}
}

func mustTree(t *testing.T, js string) string {
	t.Helper()
	d := def(t, js)
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestTheRenderEndpoint(t *testing.T) {
	svc, e := phoneService(t)
	widgets.Register(e.API, svc)
	e.Start()
	e.Owner()
	c, body := e.Do(http.MethodGet, "/api/v1/widgets/docs/render?platform=android&size=l", "")
	if c != http.StatusOK {
		t.Fatal(c, body)
	}
	if err := phone.Check([]byte(body)); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
	for path, want := range map[string]int{
		"/api/v1/widgets/docs/render?platform=web&size=s":  http.StatusUnprocessableEntity,
		"/api/v1/widgets/docs/render?platform=ios&size=w":  http.StatusUnprocessableEntity,
		"/api/v1/widgets/docs/render?platform=ios":         http.StatusUnprocessableEntity,
		"/api/v1/widgets/nope/render?platform=ios&size=s":  http.StatusNotFound,
		"/api/v1/widgets/NOPE!/render?platform=ios&size=s": http.StatusNotFound,
	} {
		if c, got := e.Do(http.MethodGet, path, ""); c != want {
			t.Errorf("%s: %d %s", path, c, got)
		}
	}
	id, tok, err := e.Auth.CreateAPIToken(t.Context(), "phone", []string{"widgets.read"})
	if err != nil {
		t.Fatal(err)
	}
	e.Token = tok
	if c, _ := e.Do(http.MethodGet, "/api/v1/widgets/docs/render?platform=ios&size=s", ""); c != http.StatusOK {
		t.Errorf("a reader: %d", c)
	}
	if err := e.Auth.SetMode(t.Context(), id, auth.ModeLite); err != nil {
		t.Fatal(err)
	}
	if c, _ := e.Do(http.MethodGet, "/api/v1/widgets/docs/render?platform=ios&size=s", ""); c != http.StatusForbidden {
		t.Errorf("a lite token got a widget: %d", c)
	}
	_, other, err := e.Auth.CreateAPIToken(t.Context(), "other", []string{"wallet.read"})
	if err != nil {
		t.Fatal(err)
	}
	e.Token = other
	if c, _ := e.Do(http.MethodGet, "/api/v1/widgets/docs/render?platform=ios&size=s", ""); c != http.StatusForbidden {
		t.Errorf("a token without widgets.read: %d", c)
	}
	e.Token = ""
	if c, _ := e.Do(http.MethodGet, "/api/v1/widgets/docs/render?platform=ios&size=s", ""); c != http.StatusUnauthorized {
		t.Errorf("a stranger: %d", c)
	}
}

func shortcuts(n int) string {
	var bs []string
	for b := range (n + widgetdef.MaxShortcuts - 1) / widgetdef.MaxShortcuts {
		var items []string
		for i := b * widgetdef.MaxShortcuts; i < min(n, (b+1)*widgetdef.MaxShortcuts); i++ {
			items = append(items, fmt.Sprintf(`{"id":"i%d","label":"Go","icon":"play","action":"docs#f%d"}`, i, i))
		}
		bs = append(bs, `{"type":"shortcuts","items":[`+strings.Join(items, ",")+`]}`)
	}
	return `{"title":"Many","blocks":[` + strings.Join(bs, ",") + `]}`
}

func TestAWidgetWithMorePressesThanAPhoneTakesIsNotDrawn(t *testing.T) {
	svc, e := phoneService(t)
	ctx := t.Context()
	if _, err := svc.Define(ctx, "skill:docs", "most", def(t, shortcuts(phone.MaxTaps))); err != nil {
		t.Fatal(err)
	}
	s, err := svc.Render(ctx, "most", "android", "l")
	if err != nil {
		t.Fatal(err)
	}
	if got := snapshotOf(t, s); len(got.Taps) != phone.MaxTaps {
		t.Fatalf("%d taps", len(got.Taps))
	}
	if _, err := svc.Define(ctx, "skill:docs", "many", def(t, shortcuts(phone.MaxTaps+8))); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Render(ctx, "many", "android", "l"); !errors.Is(err, widgets.ErrInvalid) {
		t.Fatalf("a snapshot the contract refuses: %v", err)
	}
	widgets.Register(e.API, svc)
	e.Start()
	e.Owner()
	if c, body := e.Do(http.MethodGet, "/api/v1/widgets/many/render?platform=ios&size=l", ""); c != http.StatusUnprocessableEntity {
		t.Fatal(c, body)
	}
}

func TestAPhoneGetsNoWidgetTheOverviewLeavesOut(t *testing.T) {
	b := newBench(t)
	if err := b.publish(map[string]string{"s": smallDef}); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	seen := 0
	b.svc.SetSeen(func(string, string) { seen++ })
	paused := false
	b.svc.SetPaused(func(_ context.Context, slug string) bool { return paused && slug == "shop" })
	if _, err := b.svc.Render(ctx, "glasses", "android", "s"); err != nil || seen != 1 {
		t.Fatalf("%v, seen %d", err, seen)
	}
	paused = true
	if _, err := b.svc.Render(ctx, "glasses", "android", "s"); !errors.Is(err, widgets.ErrPaused) {
		t.Fatalf("a paused skill's widget: %v", err)
	}
	paused = false
	w, err := b.svc.Get(ctx, "glasses")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.svc.SetLayout(ctx, "glasses", widgets.Layout{Size: w.Size, Tone: w.Tone, Position: w.Position, Hidden: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.svc.Render(ctx, "glasses", "android", "s"); !errors.Is(err, widgets.ErrNotFound) {
		t.Fatalf("a removed widget: %v", err)
	}
	if seen != 1 {
		t.Fatalf("the view was told of %d looks", seen)
	}
	widgets.Register(b.env.API, b.svc)
	b.env.Start()
	b.env.Owner()
	if c, _ := b.env.Do(http.MethodGet, "/api/v1/widgets/glasses/render?platform=ios&size=s", ""); c != http.StatusNotFound {
		t.Errorf("a removed widget: %d", c)
	}
	if _, err := b.svc.SetLayout(ctx, "glasses", widgets.Layout{Size: w.Size, Tone: w.Tone, Position: w.Position}); err != nil {
		t.Fatal(err)
	}
	paused = true
	if c, _ := b.env.Do(http.MethodGet, "/api/v1/widgets/glasses/render?platform=ios&size=s", ""); c != http.StatusConflict {
		t.Errorf("a paused skill's widget: %d", c)
	}
	if seen != 1 {
		t.Fatalf("the view was told of %d looks", seen)
	}
}

func TestTheServerDrawsTheContractsExample(t *testing.T) {
	want, err := phone.Decode(phone.Example())
	if err != nil {
		t.Fatal(err)
	}
	svc, _ := phoneService(t)
	ctx := t.Context()
	var tree map[string]any
	if err := json.Unmarshal(want.Tree, &tree); err != nil {
		t.Fatal(err)
	}
	delete(tree, "version")
	delete(tree, "id")
	raw, _ := json.Marshal(tree)
	links := func(context.Context, widgetdef.Link) error { return nil }
	svc.SetLinks(links)
	if _, err := svc.Define(ctx, "skill:scan-docs", want.ID, def(t, string(raw))); err != nil {
		t.Fatal(err)
	}
	s, err := svc.Render(ctx, want.ID, want.Platform, want.Size)
	if err != nil {
		t.Fatal(err)
	}
	got := snapshotOf(t, s)
	if got.Frame != want.Frame || len(got.Taps) != len(want.Taps) || len(got.Links) != len(want.Links) {
		t.Fatalf("got %+v, the example %+v", got, want)
	}
	for place, id := range want.Taps {
		if _, ok := got.Taps[place]; !ok {
			t.Fatalf("the example names %s, the server %v", place, got.Taps)
		}
		for i, l := range want.Links {
			if l.ActionID == id && (got.Links[i].ActionID != got.Taps[place] || got.Links[i].Kind != l.Kind || got.Links[i].Path != l.Path) {
				t.Fatalf("link %+v, the example %+v", got.Links[i], l)
			}
		}
	}
}
