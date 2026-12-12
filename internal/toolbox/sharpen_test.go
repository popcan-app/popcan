package toolbox_test

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"path/filepath"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/assets"
	"github.com/popcan-app/popcan/internal/sharpen"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/toolbox"
)

type appCache struct{ original []byte }

func (appCache) TopApp(context.Context, string, int) (string, error) { return "com.example.shop", nil }

func (c appCache) Images(context.Context, string, string, int64, int) (sharpen.Listing, error) {
	return sharpen.Listing{Entries: []sharpen.Entry{{Path: "data/cache/img/a.0", Size: int64(len(c.original)), Mtime: 1, Probed: true, Format: "png", Width: 72, Height: 160}}}, nil
}

func (c appCache) Image(context.Context, string, string, string, int64) ([]byte, error) {
	return c.original, nil
}

func TestAssetsSaveSharpensScreenCrops(t *testing.T) {
	big := image.NewRGBA(image.Rect(0, 0, 72, 160))
	for y := range 160 {
		for x := range 72 {
			big.Set(x, y, color.RGBA{R: uint8(x / 2 * 7), G: uint8(y / 2 * 3), A: 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, big); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc, err := assets.New(filepath.Join(t.TempDir(), "assets"), st.Q, func() time.Time { return time.Unix(1000, 0) })
	if err != nil {
		t.Fatal(err)
	}
	sh := sharpen.New(sharpen.Options{Device: appCache{b.Bytes()}, Assets: svc, Q: st.Q, Wait: time.Minute, Pause: func(context.Context, time.Duration) {}})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { sh.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	box, err := toolbox.Default(toolbox.Deps{Devices: fake.New(), Assets: svc, Sharpen: sh})
	if err != nil {
		t.Fatal(err)
	}
	c := toolbox.Caller{Kind: "token", ID: "a", Can: scopes("widgets.write", "devices.read")}

	var a assets.Asset
	res, err := box.Call(t.Context(), c, "assets_save", json.RawMessage(`{"device":"pixel-1"}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(res.Text), &a); err != nil || a.Upgrade != "" {
		t.Fatalf("a whole screenshot was looked up: %s", res.Text)
	}

	res, err = box.Call(t.Context(), c, "assets_save", json.RawMessage(`{"device":"pixel-1","crop":[0,0,36,80]}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(res.Text), &a); err != nil {
		t.Fatal(err)
	}
	if a.Upgrade != assets.UpgradeDone || a.Width != 72 || a.Height != 160 || a.UpgradedFrom == nil || a.UpgradedFrom.Width != 36 {
		t.Fatalf("%s", res.Text)
	}
}
