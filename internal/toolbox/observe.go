package toolbox

import (
	"context"
	"encoding/json"
	"time"

	"github.com/popcan-app/popcan/internal/digest"
	"github.com/popcan-app/popcan/internal/traffic"
	"github.com/popcan-app/popcan/internal/work"
)

// Traffic is the flow ring as agents see it: only flows tagged with their work, and
// nothing when the owner turned agents' access to traffic off.
type Traffic interface {
	Visible(ctx context.Context) bool
	OfWork(work string, after uint64, limit int) []traffic.Flow
	Get(id uint64) (traffic.Flow, bool)
}

// Replayer sends a decrypted GET or HEAD request an app made in a work again with another
// path or query, through the device and with the app's own headers. A Traffic may implement it.
type Replayer interface {
	Replay(ctx context.Context, work string, id uint64, ch traffic.ReplayChange) (traffic.Flow, error)
}

// Capture says whether an app's traffic is captured on the phone, so a traffic tool that
// finds nothing can tell an agent why. A Traffic may implement it.
type Capture interface {
	Capture(ctx context.Context, pkg string) AppCapture
}

// AppCapture mirrors network.Capture: State is on, window, owner-off, default-off,
// browser, no-consent or restart; Pinned lists hosts the app or the server refuses us for.
type AppCapture struct {
	State  string
	Pinned []string
}

// Settler waits until a display is quiet after an action and says how long it took.
type Settler interface {
	Settle(ctx context.Context, display int) time.Duration
}

func withObserve(schema json.RawMessage) json.RawMessage {
	var m map[string]any
	if json.Unmarshal(schema, &m) != nil {
		return schema
	}
	props, _ := m["properties"].(map[string]any)
	if props == nil {
		props = map[string]any{}
	}
	props["observe"] = enum("Report after the action: brief (default, what changed), full (the whole screen with the middle of each place, ready to tap, so no device_ui_tree after it, and the shapes of new answers) or none", "brief", "full", "none")
	m["properties"] = props
	b, err := json.Marshal(m)
	if err != nil {
		return schema
	}
	return b
}

type observer struct {
	d     Deps
	works *work.Service
}

func (o *observer) report(ctx context.Context, args json.RawMessage) string {
	w, ok := work.From(ctx)
	if !ok {
		return ""
	}
	var in struct {
		Display *int   `json:"display"`
		Observe string `json:"observe"`
	}
	_ = json.Unmarshal(args, &in)
	cur := digest.Of(w)
	mode := cur.Mode()
	if m, ok := digest.ParseMode(in.Observe); ok {
		mode = m
	}
	if mode == digest.None {
		return ""
	}
	display := 0
	if in.Display != nil {
		display = *in.Display
	} else if o.works != nil {
		display, _ = o.works.DisplayOf(w)
	}
	var settled time.Duration
	if o.d.Settle != nil {
		settled = o.d.Settle.Settle(ctx, display)
	}
	rep := digest.Input{Settled: settled, Display: display, Work: w.ID, Text: o.d.screenText(ctx)}
	if tree, err := o.d.Devices.UITree(ctx, display); err == nil {
		rep.Tree = &tree
		_, rep.Whole = printTree(tree, display, rep.Text)
	}
	if o.d.Traffic != nil {
		rep.Traffic = o.d.Traffic.Visible(ctx)
		if rep.Traffic {
			rep.Flows = o.d.Traffic.OfWork(w.ID, cur.After(), digest.MaxFlows)
		}
	}
	return cur.Report(rep, mode)
}
