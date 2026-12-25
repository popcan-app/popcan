package pages_test

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/errtext"
	"github.com/popcan-app/popcan/internal/pages"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/views"
)

type shownLive struct {
	Page     pages.PageShown `json:"page"`
	CanPress bool            `json:"canPress"`
}

func showThrough(t *testing.T, box *toolbox.Box, c toolbox.Caller, params string) (shownLive, error) {
	t.Helper()
	args, _ := json.Marshal(map[string]string{"skill": "shop", "page": "orders", "params": params})
	res, err := box.Call(t.Context(), c, toolbox.PageShow, args)
	if err != nil {
		return shownLive{}, err
	}
	var v shownLive
	if err := json.Unmarshal(res.Card.Data, &v); err != nil {
		t.Fatal(err)
	}
	return v, nil
}

func TestThePageCardToolsReachThePages(t *testing.T) {
	e := newEnv(t)
	withParams(e, "orders")
	e.drawnWith(t, "id=1")
	box, err := toolbox.Default(toolbox.Deps{Devices: fake.New(), Pages: e.Service})
	if err != nil {
		t.Fatal(err)
	}
	owner := toolbox.Caller{Kind: "owner", ID: "owner"}
	agent := toolbox.Caller{Kind: "agent", ID: "agent", Can: func(sc string) bool { return sc == "data.read" }}

	if v, err := showThrough(t, box, agent, "id=1"); err != nil || v.Page.Page == nil || v.CanPress {
		t.Fatalf("a kept set: %v %+v", err, v)
	}
	for i := range views.MaxAsks + 1 {
		if _, err := showThrough(t, box, agent, "id="+strconv.Itoa(i+2)); !errors.Is(err, pages.ErrNotDrawn) || !strings.Contains(toolbox.Message(err), "owner") {
			t.Fatalf("the agent asked for a new set: %v", err)
		}
	}
	if _, err := showThrough(t, box, agent, "mode=photo"); toolbox.Message(err) != errtext.Of(pages.ErrParams) {
		t.Fatalf("%v", err)
	}

	for i := range views.MaxAsks {
		v, err := showThrough(t, box, owner, "id="+strconv.Itoa(100+i))
		if err != nil || !v.Page.Waiting || v.Page.Error != "" || !v.CanPress {
			t.Fatalf("%d: %v %+v", i, err, v)
		}
	}
	if v, err := showThrough(t, box, owner, "id=999"); err != nil || v.Page.Waiting || !strings.Contains(v.Page.Error, "in the last hour") {
		t.Fatalf("the hourly cap: %v %+v", err, v)
	}

	args, _ := json.Marshal(map[string]string{"skill": "shop", "page": "orders", "params": "id=1", "action": e.tap["Pay"], "key": e.key()})
	if _, err := box.Call(t.Context(), agent, "page_press", args); !errors.Is(err, toolbox.ErrUnknownTool) && !errors.Is(err, toolbox.ErrOwnerPresses) && !errors.Is(err, toolbox.ErrDenied) {
		t.Fatalf("the agent pressed: %v", err)
	}
	res, err := box.Call(t.Context(), owner, "page_press", args)
	if err != nil || !strings.Contains(res.Text, `"outcome":"confirm"`) || len(e.f.asked) != 1 {
		t.Fatalf("%v %s", err, res.Text)
	}
}
