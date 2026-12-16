package toolbox_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/assets"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/widgetdef"
	"github.com/popcan-app/popcan/internal/widgets"
)

func noise(t *testing.T, side int, alpha uint8) []byte {
	t.Helper()
	r := rand.New(rand.NewPCG(1, 2))
	img := image.NewNRGBA(image.Rect(0, 0, side, side))
	for i := range side * side {
		img.Set(i%side, i/side, color.NRGBA{uint8(r.Uint32()), uint8(r.Uint32()), uint8(r.Uint32()), alpha})
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func previewBox(t *testing.T) (*toolbox.Box, *widgets.Service, *assets.Service) {
	t.Helper()
	e := apitest.New(t)
	clock := func() time.Time { return time.Unix(1000, 0) }
	a, err := assets.New(t.TempDir(), e.Store.Q, clock)
	if err != nil {
		t.Fatal(err)
	}
	w := widgets.New(e.Store.Q, clock)
	w.SetAssets(func(ctx context.Context, id string) bool { _, err := a.Get(ctx, id); return err == nil })
	box, err := toolbox.Default(toolbox.Deps{Devices: fake.New(), Widgets: w, Assets: a})
	if err != nil {
		t.Fatal(err)
	}
	return box, w, a
}

func TestWidgetPreview(t *testing.T) {
	box, w, a := previewBox(t)
	ctx := t.Context()
	reader := toolbox.Caller{Kind: "token", ID: "r", Can: scopes("widgets.read")}
	writer := toolbox.Caller{Kind: "token", ID: "w", Can: scopes("widgets.read", "widgets.write")}
	refs := make([]string, 0, 3)
	for _, raw := range [][]byte{noise(t, 8, 255), noise(t, 900, 255), noise(t, 700, 128)} {
		as, err := a.Save(ctx, "token:w", raw)
		if err != nil {
			t.Fatal(err)
		}
		refs = append(refs, as.Ref)
	}
	args := json.RawMessage(`{"id":"card","definition":{"title":"<script>alert(1)</script>","blocks":[{"type":"text","text":"</script><img src=x onerror=alert(1)>"},{"type":"image","src":"` + refs[0] + `","alt":"a"},{"type":"row","blocks":[{"type":"image","src":"` + refs[1] + `","alt":"b"},{"type":"image","src":"` + refs[2] + `","alt":"c"},{"type":"image","src":"` + refs[0] + `","alt":"d"}]}]}}`)
	res, err := box.Call(ctx, writer, "widget_preview", args)
	if err != nil {
		t.Fatal(err)
	}
	var text struct {
		Valid, Saved bool
		Definition   struct{ Title string }
	}
	if json.Unmarshal([]byte(res.Text), &text) != nil || !text.Valid || text.Saved || text.Definition.Title != "<script>alert(1)</script>" {
		t.Fatal(res.Text)
	}
	var card struct {
		ID      string
		CanSave bool
		View    struct {
			Blocks []struct{ Src, Text string }
		}
	}
	if res.Card == nil || json.Unmarshal(res.Card.Data, &card) != nil || !card.CanSave || !strings.HasPrefix(card.View.Blocks[1].Src, "/media/") {
		t.Fatalf("%+v", res.Card)
	}
	if bytes.Contains(res.Card.Data, []byte("</script")) {
		t.Fatal("markup is not escaped in the card's data")
	}
	pics := res.Card.Private(ctx)[toolbox.CardImages].(map[string]string)
	if len(pics) != 3 {
		t.Fatal(len(pics), "images")
	}
	for id, url := range pics {
		kind, data, ok := strings.Cut(url, ";base64,")
		raw, err := base64.StdEncoding.DecodeString(data)
		if !ok || err != nil || len(url) > 65536 || kind != "data:image/png" && kind != "data:image/jpeg" {
			t.Fatal(id, kind, len(url), err)
		}
		if _, _, _, err := assets.Normalize(raw); err != nil {
			t.Fatal(id, err)
		}
	}
	if l, _ := w.List(ctx, ""); len(l) != 0 {
		t.Fatal("stored", l)
	}
	res, err = box.Call(ctx, reader, "widget_preview", args)
	if err != nil || !strings.Contains(string(res.Card.Data), `"canSave":false`) || !strings.Contains(res.Text, "widgets.write") {
		t.Fatal(err, res.Text)
	}
	if _, err := box.Call(ctx, reader, "widget_define", args); !errors.Is(err, toolbox.ErrDenied) {
		t.Fatal("a reader saved", err)
	}
	if _, err := box.Call(ctx, toolbox.Caller{Kind: "token", ID: "n", Can: scopes("widgets.write")}, "widget_preview", args); !errors.Is(err, toolbox.ErrDenied) {
		t.Fatal(err)
	}
	if _, err := box.Call(ctx, writer, "widget_define", args); err != nil {
		t.Fatal("what was previewed does not save", err)
	}
}

func TestWidgetPreviewSaysWhatDefineSays(t *testing.T) {
	box, _, _ := previewBox(t)
	c := toolbox.Caller{Kind: "token", ID: "w", Can: scopes("widgets.read", "widgets.write")}
	blocks := func(b string) string {
		return `{"id":"card","definition":{"title":"T","blocks":[` + b + `]}}`
	}
	for name, args := range map[string]string{
		"unknown field": blocks(`{"type":"text","text":"x","onclick":"alert(1)"}`),
		"unknown type":  blocks(`{"type":"iframe","src":"https://evil.example"}`),
		"web image":     blocks(`{"type":"image","src":"https://evil.example/x.png","alt":"x"}`),
		"media path":    blocks(`{"type":"image","src":"/api/v1/stash","alt":"x"}`),
		"missing asset": blocks(`{"type":"image","src":"asset:` + strings.Repeat("a", 64) + `","alt":"x"}`),
		"number":        blocks(`{"type":"text","text":5}`),
		"no blocks":     `{"id":"card","definition":{"title":"T"}}`,
		"oversized":     blocks(`{"type":"text","text":"` + strings.Repeat(" ", widgetdef.MaxArgsBytes) + `"}`),
		"deep":          blocks(strings.Repeat(`{"type":"row","blocks":[`, 9) + strings.Repeat(`]}`, 9)),
	} {
		t.Run(name, func(t *testing.T) {
			res, shown := box.Call(t.Context(), c, "widget_preview", json.RawMessage(args))
			_, saved := box.Call(t.Context(), c, "widget_define", json.RawMessage(args))
			if shown == nil || saved == nil || toolbox.Message(shown) != toolbox.Message(saved) || toolbox.Message(shown) == "the tool failed" || res.Card != nil {
				t.Fatalf("preview says %v, define %v", shown, saved)
			}
		})
	}
}

func TestCardsAreCheckedAgainstTheirTool(t *testing.T) {
	call := func(name string, size int) toolbox.Tool {
		return toolbox.Tool{Name: name, Schema: json.RawMessage(`{"type":"object"}`), Call: func(context.Context, toolbox.Caller, json.RawMessage) (toolbox.Result, error) {
			return toolbox.Result{Text: "x", Card: &toolbox.Card{Name: "one", Data: json.RawMessage(`"` + strings.Repeat("x", size) + `"`)}}, nil
		}}
	}
	plain, other, big, fine := call("plain", 1), call("other", 1), call("big", toolbox.MaxCardBytes), call("fine", 1)
	other.Card, big.Card, fine.Card = &toolbox.CardSpec{Name: "two"}, &toolbox.CardSpec{Name: "one"}, &toolbox.CardSpec{Name: "one"}
	fine.Group = toolbox.GroupCard
	box, err := toolbox.New(plain, other, big, fine)
	if err != nil {
		t.Fatal(err)
	}
	c := toolbox.Caller{Kind: "owner"}
	for _, name := range []string{"plain", "other", "big", "fine"} {
		res, err := box.Call(t.Context(), c, name, nil)
		if err != nil || res.Text != "x" || (res.Card != nil) != (name == "fine") {
			t.Fatal(name, res, err)
		}
	}
	isFine := func(t toolbox.Tool) bool { return t.Name == "fine" }
	if slices.ContainsFunc(box.List(c, toolbox.GroupSkill), isFine) || !slices.ContainsFunc(box.List(c, toolbox.GroupCard), isFine) {
		t.Fatal("a card's own tool is listed to a model")
	}
}
