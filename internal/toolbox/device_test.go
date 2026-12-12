package toolbox_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/assets"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/work"
)

func TestCropOutsideTheImageSaysItsSize(t *testing.T) {
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	as, err := assets.New(t.TempDir(), st.Q, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	box, err := toolbox.Default(toolbox.Deps{Devices: fake.New(), Assets: as})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ tool, args string }{
		{"device_screenshot", `{"device":"pixel-1","crop":[40,0,10,10]}`},
		{"image_codes", `{"device":"pixel-1","crop":[0,90,10,10]}`},
		{"assets_save", `{"device":"pixel-1","crop":[36,80,4,4]}`},
	} {
		_, err := box.Call(t.Context(), owner, tc.tool, json.RawMessage(tc.args))
		if !errors.Is(err, agenttools.ErrInvalid) || !strings.Contains(toolbox.Message(err), "outside the 36x80 image") {
			t.Fatalf("%s: %v", tc.tool, err)
		}
	}
	res, err := box.Call(t.Context(), owner, "device_screenshot", json.RawMessage(`{"device":"pixel-1","crop":[0,0,18,40]}`))
	if err != nil || !strings.Contains(res.Text, `"sourceWidth":36,"sourceHeight":80`) || !strings.Contains(res.Text, `"width":18,"height":40`) {
		t.Fatalf("%v %s", err, res.Text)
	}
}

func TestDeviceToolsDefaultToTheDisplayTheWorkHolds(t *testing.T) {
	m := slots.NewManager(nil, time.Now)
	m.DisplaysPresent("pixel-1", []int{0, 2})
	ws := work.New(work.Options{Slots: m})
	dev := fake.New()
	box, err := toolbox.Default(toolbox.Deps{Devices: gated{dev, ws}, Works: ws})
	if err != nil {
		t.Fatal(err)
	}
	agent := toolbox.Caller{Kind: "agent", ID: "builtin", Label: "Chat", Can: scopes("devices.read", "devices.control")}
	w, err := ws.Begin(work.KindChat, "agent:builtin", "Chat", 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ws.End(w) })
	ctx := work.WithTurn(t.Context(), w)
	for _, args := range []string{`{"device":"pixel-1","display":2,"x":1,"y":1}`, `{"device":"pixel-1","x":2,"y":2}`, `{"device":"pixel-1","display":0,"x":3,"y":3}`, `{"device":"pixel-1","x":4,"y":4}`} {
		if _, err := box.Call(ctx, agent, "device_tap", json.RawMessage(args)); err != nil {
			t.Fatal(err)
		}
	}
	if want := []string{"tap pixel-1/2 1,1", "tap pixel-1/2 2,2", "tap pixel-1/0 3,3", "tap pixel-1/0 4,4"}; !slices.Equal(dev.Log(), want) {
		t.Fatalf("%v", dev.Log())
	}
}

func TestUITreeSaysWhenTheDeviceCutIt(t *testing.T) {
	dev := fake.New()
	box, err := toolbox.Default(toolbox.Deps{Devices: dev})
	if err != nil {
		t.Fatal(err)
	}
	res, err := box.Call(t.Context(), owner, "device_ui_tree", json.RawMessage(`{"device":"pixel-1"}`))
	if err != nil || strings.Contains(res.Text, "omitted") {
		t.Fatalf("%v %s", err, res.Text)
	}
	dev.SetTree("pixel-1", agenttools.UINode{Class: "display", Truncated: true, Children: []agenttools.UINode{{Class: "window", Bounds: [4]int{0, 80, 1080, 2320}}}})
	res, err = box.Call(t.Context(), owner, "device_ui_tree", json.RawMessage(`{"device":"pixel-1"}`))
	if err != nil || !strings.Contains(res.Text, "window [0,80,1080,2320]") || !strings.HasSuffix(res.Text, "[more nodes omitted]\n") {
		t.Fatalf("%v %s", err, res.Text)
	}
}

type refusing struct{ *fake.Devices }

func (refusing) Tap(context.Context, string, int, int, int) error {
	return fmt.Errorf("%w: nothing on the display took the action", agenttools.ErrRejected)
}

func TestRefusedTapReachesTheAgent(t *testing.T) {
	box, err := toolbox.Default(toolbox.Deps{Devices: refusing{fake.New()}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = box.Call(t.Context(), owner, "device_tap", json.RawMessage(`{"device":"pixel-1","x":1,"y":1}`))
	if msg := toolbox.Message(err); !strings.Contains(msg, "nothing on the display took the action") {
		t.Fatalf("%v: %q", err, msg)
	}
}
