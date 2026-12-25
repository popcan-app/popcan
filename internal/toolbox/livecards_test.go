package toolbox_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/cards"
	"github.com/popcan-app/popcan/internal/errtext"
	"github.com/popcan-app/popcan/internal/pagedef"
	"github.com/popcan-app/popcan/internal/pages"
	"github.com/popcan-app/popcan/internal/signin"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/widgetdef"
	"github.com/popcan-app/popcan/internal/widgets"
)

type liveSnapshot struct {
	ID       string            `json:"id"`
	Title    string            `json:"title"`
	Size     string            `json:"size"`
	Version  int64             `json:"version"`
	Taps     map[string]string `json:"taps"`
	CanPress bool              `json:"canPress"`
	Link     string            `json:"link"`
	Tree     json.RawMessage   `json:"tree"`
}

func liveWidget(t *testing.T, res toolbox.Result) liveSnapshot {
	t.Helper()
	if res.Card == nil || res.Card.Name != cards.Widget {
		t.Fatalf("no widget card: %+v", res.Card)
	}
	var v liveSnapshot
	if err := json.Unmarshal(res.Card.Data, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestAWidgetIsShownLiveAndOnlyTheOwnerPressesIt(t *testing.T) {
	t.Parallel()
	box, w, a := previewBox(t)
	ctx := toolbox.WithOrigin(t.Context(), "https://popcan.test")
	pic, err := a.Save(ctx, "token:a", noise(t, 8, 255))
	if err != nil {
		t.Fatal(err)
	}
	var def widgets.Definition
	if err := json.Unmarshal([]byte(`{"title":"List","size":"m","face":{"title":"List","picture":{"kind":"photo","src":"`+pic.Ref+`","alt":"a"}},"blocks":[{"type":"check","id":"todo","items":[{"id":"milk","title":"Milk"}]}]}`), &def); err != nil {
		t.Fatal(err)
	}
	for owner, id := range map[string]string{"token:a": "list", "skill:shop": "orders", "token:b": "theirs"} {
		if _, err := w.Define(ctx, owner, id, def); err != nil {
			t.Fatal(err)
		}
	}
	rw := scopes("widgets.read", "widgets.write")
	token := toolbox.Caller{Kind: "token", ID: "a", Can: rw}
	owner := toolbox.Caller{Kind: "owner", ID: "owner"}
	lite, client := token, token
	lite.Lite, client.Client = true, "cl_1"

	res, err := box.Call(ctx, token, toolbox.WidgetShow, json.RawMessage(`{"id":"list"}`))
	if err != nil {
		t.Fatal(err)
	}
	v := liveWidget(t, res)
	if v.ID != "list" || v.Size != "m" || v.CanPress || v.Link != "https://popcan.test/" || len(v.Taps) == 0 || !strings.Contains(res.Text, "Milk") {
		t.Fatalf("%+v\n%s", v, res.Text)
	}
	if !strings.Contains(string(v.Tree), widgetdef.MediaPrefix+pic.ID) {
		t.Fatalf("the tree names no picture: %s", v.Tree)
	}
	images, _ := res.Card.Private(ctx)[toolbox.CardImages].(map[string]string)
	if !strings.HasPrefix(images[pic.ID], "data:image/png;base64,") {
		t.Fatalf("the card got no picture: %v", images)
	}
	var check string
	for place, id := range v.Taps {
		if strings.HasPrefix(place, "blocks.0") {
			check = id
		}
	}
	press := json.RawMessage(`{"id":"list","action":"` + check + `","version":` + jsonNumber(v.Version) + `,"key":"0123456789abcdef0123","size":"m","done":true}`)
	if _, err := box.Call(ctx, token, "widget_tap", press); !errors.Is(err, toolbox.ErrOwnerPresses) {
		t.Fatalf("a token pressed: %v", err)
	}
	if _, err := box.Call(ctx, owner, "widget_tap", press); err != nil {
		t.Fatal(err)
	}
	again, err := box.Call(ctx, owner, toolbox.WidgetShow, json.RawMessage(`{"id":"list","size":"s"}`))
	if err != nil {
		t.Fatal(err)
	}
	if v := liveWidget(t, again); !v.CanPress || v.Size != "s" || !strings.Contains(string(v.Tree), `"done":true`) {
		t.Fatalf("the press did not stay: %+v %s", v, v.Tree)
	}

	for _, c := range []struct {
		name string
		by   toolbox.Caller
		id   string
		err  error
	}{
		{"of a skill", token, "orders", nil},
		{"of another client", token, "theirs", widgets.ErrNotFound},
		{"owner, of another client", owner, "theirs", nil},
		{"lite", lite, "list", toolbox.ErrUnknownTool},
		{"client chat", client, "list", toolbox.ErrUnknownTool},
		{"without the scope", toolbox.Caller{Kind: "token", ID: "a", Can: scopes()}, "list", toolbox.ErrDenied},
	} {
		_, err := box.Call(ctx, c.by, toolbox.WidgetShow, json.RawMessage(`{"id":"`+c.id+`"}`))
		if c.err == nil && err != nil || c.err != nil && !errors.Is(err, c.err) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	ownerClient := owner
	ownerClient.Client = "cl_1"
	for _, c := range []toolbox.Caller{lite, client, ownerClient} {
		if _, err := box.Call(ctx, c, "widget_tap", press); !errors.Is(err, toolbox.ErrUnknownTool) {
			t.Errorf("%+v pressed: %v", c, err)
		}
		if _, err := box.Call(ctx, c, toolbox.WidgetShow, json.RawMessage(`{"id":"list"}`)); !errors.Is(err, toolbox.ErrUnknownTool) {
			t.Errorf("%+v was shown it: %v", c, err)
		}
	}

	w.SetPaused(func(_ context.Context, slug string) bool { return slug == "shop" })
	if _, err := box.Call(ctx, owner, toolbox.WidgetShow, json.RawMessage(`{"id":"orders"}`)); toolbox.Message(err) != errtext.Of(widgets.ErrPaused) {
		t.Errorf("a widget of a paused skill: %v", err)
	}
	if _, err := w.SetLayout(ctx, "list", widgets.Layout{Size: "m", Tone: "plain", Hidden: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := box.Call(ctx, owner, toolbox.WidgetShow, json.RawMessage(`{"id":"list"}`)); !errors.Is(err, widgets.ErrNotFound) {
		t.Errorf("a hidden widget: %v", err)
	}
}

func TestAWidgetCardDoesNotGiveAwayAHiddenValue(t *testing.T) {
	t.Parallel()
	read := func(value string) (agent, owner toolbox.Result) {
		t.Helper()
		mask := signin.NewMask(time.Now)
		mask.Add(value, time.Now().Add(time.Hour))
		box, w, _ := maskedBox(t, mask)
		var def widgets.Definition
		if err := json.Unmarshal([]byte(`{"title":"Code `+value+`","size":"s","face":{"title":"Code `+value+`","buttons":[{"label":"Sort","action":"shop#sort"},{"label":"Inbox","action":"open:/inbox"}]},"blocks":[]}`), &def); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Define(t.Context(), "skill:shop", "code", def); err != nil {
			t.Fatal(err)
		}
		show := func(c toolbox.Caller) toolbox.Result {
			res, err := box.Call(t.Context(), c, toolbox.WidgetShow, json.RawMessage(`{"id":"code"}`))
			if err != nil {
				t.Fatal(err)
			}
			res.Card.Data, res.Card.Brief = clocks.ReplaceAll(res.Card.Data, nil), clocks.ReplaceAll(res.Card.Brief, nil)
			res.Text = clocks.ReplaceAllString(res.Text, "")
			return res
		}
		return show(toolbox.Caller{Kind: "token", ID: "a", Can: scopes("widgets.read")}), show(toolbox.Caller{Kind: "owner", ID: "owner"})
	}
	a, ownA := read("48213977")
	b, ownB := read("10293847")
	if !strings.Contains(a.Text, signin.Hidden) || !strings.Contains(a.Text, "hidden") || a.Text != b.Text || !bytes.Equal(a.Card.Data, b.Card.Data) {
		t.Errorf("two hidden values can be told apart:\n%s\n%s\n%s\n%s", a.Text, b.Text, a.Card.Data, b.Card.Data)
	}
	if ownA.Text != ownB.Text || !bytes.Equal(ownA.Card.Brief, ownB.Card.Brief) || !strings.Contains(string(ownA.Card.Brief), `"canPress":false`) {
		t.Errorf("the model of the owner's client can tell them apart:\n%s\n%s\n%s\n%s", ownA.Text, ownB.Text, ownA.Card.Brief, ownB.Card.Brief)
	}
	if a.Card.Brief != nil {
		t.Error("a card nobody presses in needs no other data")
	}
	if strings.Contains(string(ownA.Card.Data), `"hidden1"`) {
		t.Error("the owner cannot press in the card")
	}
}

var clocks = regexp.MustCompile(`"(readAt|version)":[0-9]+`)

func jsonNumber(n int64) string {
	raw, _ := json.Marshal(n)
	return string(raw)
}

type fakePages struct {
	shown   pages.PageShown
	err     error
	pressed []pages.PagePress
	looked  []string
}

func (f *fakePages) Get(_ context.Context, slug, name, query string) (pages.PageShown, error) {
	if f.err != nil {
		return pages.PageShown{}, f.err
	}
	p := f.shown
	p.Skill, p.Name, p.Params = slug, name, query
	return p, nil
}

func (f *fakePages) Peek(ctx context.Context, slug, name, query string) (pages.PageShown, error) {
	f.looked = append(f.looked, query)
	return f.Get(ctx, slug, name, query)
}

func (f *fakePages) Press(_ context.Context, _, _ string, in pages.PagePress) (pages.PageAnswer, error) {
	f.pressed = append(f.pressed, in)
	return pages.PageAnswer{Outcome: widgets.OutcomeOpen, Open: "/pages/docs/scan?mode=qr"}, nil
}

func TestAPageIsShownLiveAndOnlyTheOwnerPressesIt(t *testing.T) {
	t.Parallel()
	_, _, a := previewBox(t)
	ctx := toolbox.WithOrigin(t.Context(), "https://popcan.test")
	pic, err := a.Save(ctx, "skill:docs", noise(t, 8, 255))
	if err != nil {
		t.Fatal(err)
	}
	fp := &fakePages{shown: pages.PageShown{
		PageInfo: pages.PageInfo{Title: "Documents"},
		Page: &pagedef.Page{Title: "Documents", Blocks: []pagedef.PageBlock{
			{Type: pagedef.TypeImage, Src: widgetdef.MediaPrefix + pic.ID, Alt: "scan"},
			{Type: "grid", Items: []pagedef.PageItem{{ID: "x", Title: "Bill", Image: "/elsewhere/" + pic.ID}}},
			{Type: "button", Label: "Scan", Tap: "abcdefghijklmnop"},
		}},
	}}
	box, err := toolbox.Default(toolbox.Deps{Devices: fake.New(), Assets: a, Pages: fp})
	if err != nil {
		t.Fatal(err)
	}
	reader := toolbox.Caller{Kind: "token", ID: "r", Can: scopes("data.read", "data.write")}
	owner := toolbox.Caller{Kind: "owner", ID: "owner"}
	lite, client := reader, reader
	lite.Lite, client.Client = true, "cl_1"

	res, err := box.Call(ctx, reader, toolbox.PageShow, json.RawMessage(`{"skill":"docs","page":"scan","params":"mode=qr"}`))
	if err != nil {
		t.Fatal(err)
	}
	if res.Card == nil || res.Card.Name != cards.Page {
		t.Fatalf("no page card: %+v", res.Card)
	}
	var v struct {
		Page     pages.PageShown `json:"page"`
		CanPress bool            `json:"canPress"`
		Link     string          `json:"link"`
	}
	if err := json.Unmarshal(res.Card.Data, &v); err != nil {
		t.Fatal(err)
	}
	if v.CanPress || v.Link != "https://popcan.test/pages/docs/scan?mode=qr" || v.Page.Title != "Documents" || !strings.Contains(res.Text, `"Scan"`) {
		t.Fatalf("%+v\n%s", v, res.Text)
	}
	images, _ := res.Card.Private(ctx)[toolbox.CardImages].(map[string]string)
	if len(images) != 1 || images[pic.ID] == "" {
		t.Fatalf("only the /media/ picture goes along: %v", images)
	}

	press := json.RawMessage(`{"skill":"docs","page":"scan","params":"mode=qr","action":"abcdefghijklmnop","key":"0123456789abcdef0123"}`)
	if _, err := box.Call(ctx, reader, "page_press", press); !errors.Is(err, toolbox.ErrOwnerPresses) {
		t.Fatalf("a token pressed: %v", err)
	}
	out, err := box.Call(ctx, owner, "page_press", press)
	if err != nil {
		t.Fatal(err)
	}
	if len(fp.pressed) != 1 || fp.pressed[0].Params != "mode=qr" || fp.pressed[0].Action != "abcdefghijklmnop" {
		t.Fatalf("%+v", fp.pressed)
	}
	if out.Card == nil || out.Card.Name != cards.Page || !strings.Contains(out.Text, `"open":"https://popcan.test/pages/docs/scan?mode=qr"`) {
		t.Fatalf("%s %+v", out.Text, out.Card)
	}
	for _, c := range []toolbox.Caller{lite, client} {
		for _, tool := range []string{toolbox.PageShow, "page_press"} {
			if _, err := box.Call(ctx, c, tool, press); !errors.Is(err, toolbox.ErrUnknownTool) {
				t.Errorf("%s for %+v: %v", tool, c, err)
			}
		}
	}
	if len(fp.looked) != 1 || fp.looked[0] != "mode=qr" {
		t.Fatalf("a caller but the owner asked for params to be drawn: %v", fp.looked)
	}
	mine, err := box.Call(ctx, owner, toolbox.PageShow, json.RawMessage(`{"skill":"docs","page":"scan","params":"mode=document"}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(mine.Card.Data, &v); err != nil {
		t.Fatal(err)
	}
	if !v.CanPress || len(fp.looked) != 1 || !strings.Contains(string(mine.Card.Data), "abcdefghijklmnop") {
		t.Fatalf("the owner: %+v %v", v, fp.looked)
	}
	if brief := string(mine.Card.Brief); !strings.Contains(brief, `"canPress":false`) || !strings.Contains(brief, "hidden1") || strings.Contains(brief+mine.Text, "abcdefghijklmnop") {
		t.Fatalf("the model of the owner's client gets the ids of presses: %s\n%s", brief, mine.Text)
	}
	ownerClient := owner
	ownerClient.Client = "cl_1"
	for _, tool := range []string{toolbox.PageShow, "page_press"} {
		if _, err := box.Call(ctx, ownerClient, tool, press); !errors.Is(err, toolbox.ErrUnknownTool) {
			t.Errorf("%s for the owner in a client chat: %v", tool, err)
		}
	}
	fp.err = pages.ErrParams
	if _, err := box.Call(ctx, reader, toolbox.PageShow, json.RawMessage(`{"skill":"docs","page":"scan","params":"x=1"}`)); toolbox.Message(err) != errtext.Of(pages.ErrParams) {
		t.Fatalf("%v", err)
	}
}

func TestPressesAreForCardsOnly(t *testing.T) {
	t.Parallel()
	box, err := toolbox.Default(toolbox.Deps{Devices: fake.New(), Widgets: widgets.New(nil, nil), Pages: &fakePages{}})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"widget_tap", "page_press"} {
		tool, ok := box.Find(name)
		if !ok || tool.Group != toolbox.GroupCard || !tool.Mutates || !tool.NoClients {
			t.Errorf("%s: %+v", name, tool)
		}
	}
	for name, card := range map[string]string{toolbox.WidgetShow: cards.Widget, toolbox.PageShow: cards.Page} {
		if tool, ok := box.Find(name); !ok || tool.Group != "" || tool.Card == nil || tool.Card.Name != card || !tool.NoClients {
			t.Errorf("%s: %+v", name, tool)
		}
	}
}
