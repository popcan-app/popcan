package widgets_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/home"
	"github.com/popcan-app/popcan/internal/widgetdef"
	"github.com/popcan-app/popcan/internal/widgets"
)

func linkDef(t *testing.T, action string) widgets.Definition {
	t.Helper()
	return def(t, `{"title":"Docs","face":{"title":"Scanned","buttons":[{"label":"Scan","action":"`+action+`"}]}}`)
}

func TestALinkToAPageNamesOneItsSkillDeclares(t *testing.T) {
	e := apitest.New(t)
	svc := widgets.New(e.Store.Q, func() time.Time { return time.Unix(100, 0) })
	errNo := errors.New("no such page")
	var asked []string
	svc.SetLinks(func(_ context.Context, l widgetdef.Link) error {
		asked = append(asked, l.String())
		if l.Module == "docs" && l.Page == "scan" && l.Query() != "mode=photo" {
			return nil
		}
		return errNo
	})
	ctx := t.Context()
	w, err := svc.Define(ctx, "skill:docs", "docs", linkDef(t, "open:page:docs/scan?mode=qr"))
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct{ owner, action string }{
		"an undeclared page":   {"agent", "open:page:docs/other"},
		"an undeclared param":  {"agent", "open:page:docs/scan?mode=photo"},
		"another skill's page": {"skill:shop", "open:page:docs/scan"},
		"a web address":        {"agent", "open:page:https://example.com"},
	} {
		if _, err := svc.Define(ctx, c.owner, "x", linkDef(t, c.action)); !errors.Is(err, widgets.ErrInvalid) && !errors.Is(err, widgetdef.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := svc.Define(ctx, "agent", "y", linkDef(t, "open:/wallet")); err != nil {
		t.Fatal(err)
	}
	if len(asked) != 3 {
		t.Fatalf("%q", asked)
	}
	ws, err := svc.Home().Widgets(ctx)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(ws, func(h home.HomeWidget) bool { return strings.HasSuffix(h.ID, "docs") })
	shown, ok := home.Shown(widgets.HomeSource, ws[i])
	if !ok {
		t.Fatal("not shown")
	}
	a, err := svc.Tap(ctx, "docs", widgets.TapRequest{Action: shown.Taps["face.buttons.0"], Version: w.UpdatedAt, Key: "kkkkkkkkkkkkkkkkk"})
	if err != nil || a.Outcome != widgets.OutcomeOpen || a.Open != "/pages/docs/scan?mode=qr" {
		t.Fatalf("%v %+v", err, a)
	}
}
