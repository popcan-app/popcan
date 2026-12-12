package toolbox

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/work"
)

const maxLeaseWait = 60 * time.Second

func workProp() prop {
	return str("Work id from lease_request; without it the call takes a lease for itself only", 80)
}

func (c Caller) key() string { return c.Kind + ":" + c.ID }

func (c Caller) workKind() work.Kind {
	if c.Kind == "agent" {
		return work.KindChat
	}
	return work.KindMCP
}

// inWork runs a leased tool inside the caller's work: the one in ctx (a chat or a run;
// a chat's turn gets a fresh one when its work ended), the one named by "work", or a
// work for this call alone.
func (b *Box) inWork(ctx context.Context, c Caller, args json.RawMessage) (context.Context, func(), error) {
	if _, ok := work.From(ctx); ok {
		if _, err := b.works.Renew(ctx); err != nil {
			return nil, nil, err
		}
		return ctx, func() {}, nil
	}
	var in struct {
		Work string `json:"work"`
	}
	_ = json.Unmarshal(args, &in)
	if in.Work != "" {
		w, err := b.works.Get(in.Work, c.key())
		if err != nil {
			return nil, nil, err
		}
		b.works.Touch(w)
		return work.With(ctx, w), func() {}, nil
	}
	w, err := b.works.Begin(c.workKind(), c.key(), c.Label, 0)
	if err != nil {
		return nil, nil, err
	}
	return work.With(ctx, w), func() { b.works.End(w) }, nil
}

func (b *Box) callerWork(ctx context.Context, c Caller, id string, create bool) (*work.Work, error) {
	if _, ok := work.From(ctx); ok {
		return b.works.Renew(ctx)
	}
	if id != "" {
		w, err := b.works.Get(id, c.key())
		if err == nil {
			b.works.Touch(w)
		}
		return w, err
	}
	if !create {
		return nil, work.ErrNotFound
	}
	return b.works.Begin(c.workKind(), c.key(), c.Label, work.DefaultIdle)
}

type leaseIn struct {
	Work      string   `json:"work"`
	Device    string   `json:"device"`
	Display   int      `json:"display"`
	Apps      []string `json:"apps"`
	Resources []string `json:"resources"`
	WaitMs    int      `json:"waitMs"`
}

func leaseTools(b *Box) []Tool {
	view := func(w *work.Work) (Result, error) { return jsonText(b.works.View(w)) }
	return []Tool{
		{
			Name: "lease_request", Scope: "devices.control", Mutates: true,
			Description: "Take a lease before acting: a display of a device with the apps and device resources (keyboard, clipboard, …) you will use, and server resources (line:<number>, alias:<address>, account:<id>). Everything in one call is granted together. Returns your work id; MCP clients pass it as work in device calls. Without calls for 2 minutes the lease is released. If others hold what you asked for, the answer says queued with your position; ask again later with the same work to keep your place.",
			Schema: obj(map[string]prop{
				"work":      workProp(),
				"device":    device(),
				"display":   display(),
				"apps":      array("Android packages", str("", 255), 16),
				"resources": array("Device resources or server resources", str("", 200), 16),
				"waitMs":    integer("How long to wait in the queue before answering", 0, int(maxLeaseWait/time.Millisecond)),
			}),
			Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
				in, err := decode[leaseIn](args)
				if err != nil {
					return Result{}, err
				}
				var res []slots.Resource
				var keys []string
				for _, r := range in.Resources {
					if strings.Contains(r, ":") {
						keys = append(keys, r)
					} else {
						res = append(res, slots.Resource(r))
					}
				}
				if in.Device == "" && (len(keys) == 0 || len(in.Apps) > 0 || len(res) > 0) {
					return Result{}, ErrArgs
				}
				w, err := b.callerWork(ctx, c, in.Work, true)
				if err != nil {
					return Result{}, err
				}
				need := work.Need{Keys: keys}
				if in.Device != "" {
					need.Devices = []work.DeviceNeed{{Device: in.Device, Display: in.Display, Apps: in.Apps, Resources: res}}
				}
				if err := b.works.Acquire(ctx, w, need, min(time.Duration(in.WaitMs)*time.Millisecond, maxLeaseWait)); err != nil {
					return Result{}, err
				}
				return view(w)
			},
		},
		{
			Name: "lease_status", Scope: "devices.read",
			Description: "What your work holds and waits for, with your place in the queue.",
			Schema:      obj(map[string]prop{"work": workProp()}),
			Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
				in, err := decode[leaseIn](args)
				if err != nil {
					return Result{}, err
				}
				w, err := b.callerWork(ctx, c, in.Work, false)
				if err != nil {
					return Result{}, err
				}
				return view(w)
			},
		},
		{
			Name: "lease_release", Scope: "devices.control", Mutates: true,
			Description: "Give up your lease on one device, or everything your work holds when no device is named.",
			Schema:      obj(map[string]prop{"work": workProp(), "device": device()}),
			Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
				in, err := decode[leaseIn](args)
				if err != nil {
					return Result{}, err
				}
				w, err := b.callerWork(ctx, c, in.Work, false)
				if err != nil {
					return Result{}, err
				}
				_, inCtx := work.From(ctx)
				if in.Device == "" && !inCtx {
					b.works.End(w)
					return Result{Text: `{"ok":true}`}, nil
				}
				b.works.Release(w, in.Device)
				return view(w)
			},
		},
	}
}
