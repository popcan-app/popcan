package app

import (
	"testing"

	"github.com/popcan-app/popcan/internal/examples"
	"github.com/popcan-app/popcan/internal/home"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/widgets"
)

func TestATapOnAKeptValueIsDrawnWithoutARun(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx, ag := t.Context(), &e.a.Agents
	ex, err := examples.Get("split-bill")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ag.Skills.Save(ctx, "split-bill", scripthost.Files(ex.Module()), "x", "Agent"); err != nil {
		t.Fatal(err)
	}
	e.approve("split-bill")
	ag.Views.Flush(ctx)
	shown := func() (string, home.HomeWidget) {
		t.Helper()
		ws, err := ag.Widgets.Home().Widgets(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range ws {
			if v, ok := home.Shown(widgets.HomeSource, w); ok && v.Definition.Title == "Split the bill" {
				return v.Definition.Face.Big, v
			}
		}
		t.Fatal("not shown")
		return "", home.HomeWidget{}
	}
	big, w := shown()
	if big != "$20.00" {
		t.Fatal(big)
	}
	list, err := ag.Widgets.List(ctx, "skill:split-bill")
	if err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	a, err := ag.Widgets.Tap(ctx, list[0].ID, widgets.TapRequest{Action: w.Taps["face.buttons.1"], Version: w.UpdatedAt, Key: "press-0000000001", Size: w.Size})
	if err != nil || a.Outcome != "done" || a.Run != "" {
		t.Fatalf("%+v %v", a, err)
	}
	ag.Views.Flush(ctx)
	if big, _ := shown(); big != "$22.50" {
		t.Fatal("the tap did not reach the views:", big)
	}
	if runs, err := ag.Runs.List(ctx, "split-bill", "", 10); err != nil || len(runs) != 0 {
		t.Fatal(runs, err)
	}
}
