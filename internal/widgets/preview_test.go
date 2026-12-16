package widgets_test

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/widgetdef"
	"github.com/popcan-app/popcan/internal/widgets"
)

func TestPreviewRefusesWhatASaveRefuses(t *testing.T) {
	e := apitest.New(t)
	svc := widgets.New(e.Store.Q, func() time.Time { return time.Unix(100, 0) })
	ctx := t.Context()
	if _, err := svc.Define(ctx, "token:other", "taken", def(t, `{"title":"T","blocks":[]}`)); err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("x", 2000)
	many := strings.Repeat(`{"type":"text","text":"`+long+`"},`, 39)
	cases := []struct{ name, owner, id, js string }{
		{"id", "token:a", "Bad Id", `{"title":"T","blocks":[]}`},
		{"no owner", "", "a", `{"title":"T","blocks":[]}`},
		{"title", "token:a", "a", `{"title":"` + strings.Repeat("x", 81) + `","blocks":[]}`},
		{"icon", "token:a", "a", `{"title":"T","icon":"<svg>","blocks":[]}`},
		{"control characters", "token:a", "a", `{"title":"T\u0000","blocks":[]}`},
		{"web image", "token:a", "a", `{"title":"T","blocks":[{"type":"image","src":"https://evil.example/x.png","alt":"x"}]}`},
		{"script action", "token:a", "a", `{"title":"T","blocks":[{"type":"button","label":"x","action":"javascript:alert(1)"}]}`},
		{"code", "token:a", "a", `{"title":"T","blocks":[{"type":"code","format":"ean13","value":"4006381333932","label":"C"}]}`},
		{"a skill's reach", "skill:one", "a", `{"title":"T","blocks":[{"type":"button","label":"x","action":"two#run"}]}`},
		{"too big", "token:a", "a", `{"title":"T","blocks":[` + many + `{"type":"divider"}]}`},
		{"someone else's", "token:a", "taken", `{"title":"T","blocks":[]}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, saved := svc.Define(ctx, tc.owner, tc.id, def(t, tc.js))
			_, shown := svc.Preview(ctx, tc.owner, tc.id, def(t, tc.js))
			if saved == nil || shown == nil || saved.Error() != shown.Error() {
				t.Fatalf("a save says %v, a preview %v", saved, shown)
			}
		})
	}
	for i := range widgets.MaxPerOwner {
		if _, err := svc.Define(ctx, "token:full", "w"+strconv.Itoa(i), def(t, `{"title":"T","blocks":[]}`)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.Preview(ctx, "token:full", "one-more", def(t, `{"title":"T","blocks":[]}`)); !errors.Is(err, widgets.ErrTooMany) {
		t.Fatal(err)
	}
}

func TestPreviewStoresNothing(t *testing.T) {
	e := apitest.New(t)
	svc := widgets.New(e.Store.Q, func() time.Time { return time.Unix(100, 0) })
	ctx := t.Context()
	const js = `{"title":"Card","size":"l","blocks":[{"type":"code","format":"qr","value":"GL-1","label":"Card"}]}`
	p, err := svc.Preview(ctx, "token:a", "card", def(t, js))
	if err != nil {
		t.Fatal(err)
	}
	if l, err := svc.List(ctx, ""); err != nil || len(l) != 0 {
		t.Fatal("a preview was stored", l, err)
	}
	code := p.View.Blocks[0].(*widgetdef.Code)
	if p.Replaces || p.View.Size != "l" || p.View.Accent != "primary" || len(code.Modules) == 0 || code.Value != "" {
		t.Fatalf("%+v", p)
	}
	raw, err := json.Marshal(p.Draft)
	if err != nil {
		t.Fatal(err)
	}
	w, err := svc.Define(ctx, "token:a", "card", def(t, string(raw)))
	if err != nil || w.Size != "l" || w.Blocks[0].(*widgetdef.Code).Value != "GL-1" {
		t.Fatal("the cleaned draft does not save as shown", err, w)
	}
	if _, err := svc.SetLayout(ctx, "card", widgets.Layout{Size: "w", Tone: "solid"}); err != nil {
		t.Fatal(err)
	}
	p, err = svc.Preview(ctx, "token:a", "card", def(t, js))
	if err != nil || !p.Replaces || p.View.Size != "w" || p.View.Tone != "solid" {
		t.Fatalf("a replaced widget must show the owner's layout: %+v %v", p, err)
	}
}
