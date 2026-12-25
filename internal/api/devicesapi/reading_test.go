package devicesapi

import (
	"context"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
)

func TestTheTextViewSaysThatReadingIsOff(t *testing.T) {
	t.Parallel()
	for name, features := range map[string][]string{"tree": nil, "bridge": {deviceapi.FeatureUIBridge}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var off atomic.Bool
			off.Store(true)
			e, id := a11yEnv(t, Options{ReadingOff: func(context.Context) bool { return off.Load() }}, features...)
			dev := e.p.Device(id)
			tree := dev.Handler("ui.tree")
			dev.Handle("ui.tree", func(c *deviceapitest.Call) (any, error) {
				if off.Load() {
					return nil, &deviceapi.Error{Code: "reading_off"}
				}
				return tree(c)
			})
			dev.Handle("ui.subscribe", func(*deviceapitest.Call) (any, error) { return nil, &deviceapi.Error{Code: "reading_off"} })
			c := dialA11y(t, e)
			if s := c.until("screen"); s.Paused != "off" || s.App != "" || len(s.Windows) != 0 {
				t.Fatalf("%+v", s)
			}
			if slices.Contains(dev.Calls(), "ui.tree") {
				t.Fatal("the screen was read")
			}
			c.send(`{"type":"act","seq":1,"id":"w1:0.0","role":"button","name":"Notes","action":"click"}`)
			if m := c.until("error"); m.Seq != 1 || m.Code == "" {
				t.Fatalf("%+v", m)
			}
			if name == "bridge" {
				return
			}
			off.Store(false)
			if s := c.until("screen"); s.Paused != "" || len(s.Windows) == 0 {
				t.Fatalf("after the owner turned it on again: %+v", s)
			}
		})
	}
}
