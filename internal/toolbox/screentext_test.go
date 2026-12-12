package toolbox_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/assets"
	"github.com/popcan-app/popcan/internal/toolbox"
)

func TestScreenTextOff(t *testing.T) {
	allow := false
	dev := fake.New()
	dev.SetTree("pixel-1", agenttools.UINode{Class: "android.widget.Button", Text: "Secret balance 1,234", Desc: "account", Resource: "app:id/balance"})
	box, err := toolbox.Default(toolbox.Deps{Devices: dev, Web: fake.WebContent{}, ScreenText: func(context.Context) bool { return allow }, Assets: &assets.Service{}})
	if err != nil {
		t.Fatal(err)
	}
	res, err := box.Call(t.Context(), owner, "device_ui_tree", json.RawMessage(`{"device":"pixel-1"}`))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.Text, "Secret") || strings.Contains(res.Text, "account") || !strings.Contains(res.Text, "app:id/balance") {
		t.Fatalf("tree with text off: %q", res.Text)
	}
	if _, err := box.Call(t.Context(), owner, "web_page", json.RawMessage(`{"device":"pixel-1"}`)); !errors.Is(err, toolbox.ErrScreenText) {
		t.Fatalf("web page with text off: %v", err)
	}
	if _, err := box.Call(t.Context(), owner, "image_codes", json.RawMessage(`{"device":"pixel-1"}`)); !errors.Is(err, toolbox.ErrScreenText) {
		t.Fatalf("image codes of the screen with text off: %v", err)
	}
	if _, err := box.Call(t.Context(), owner, "assets_save", json.RawMessage(`{"device":"pixel-1"}`)); !errors.Is(err, toolbox.ErrScreenText) {
		t.Fatalf("saving the screen with text off: %v", err)
	}
	allow = true
	if _, err := box.Call(t.Context(), owner, "image_codes", json.RawMessage(`{"device":"pixel-1"}`)); err != nil {
		t.Fatalf("image codes of the screen with text on: %v", err)
	}
	res, _ = box.Call(t.Context(), owner, "device_ui_tree", json.RawMessage(`{"device":"pixel-1"}`))
	if !strings.Contains(res.Text, "Secret balance") {
		t.Fatalf("tree with text on: %q", res.Text)
	}
}
