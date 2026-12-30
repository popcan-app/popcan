package toolbox

import (
	"context"
	"encoding/json"
	"errors"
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
	if id := namedWork(args); id != "" {
		w, err := b.works.Get(id, c.key())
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

func namedWork(args json.RawMessage) string {
	var in struct {
		Work string `json:"work"`
	}
	_ = json.Unmarshal(args, &in)
	return in.Work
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
	Display   *int     `json:"display"`
	Own       bool     `json:"own"`
	Apps      []string `json:"apps"`
	Resources []string `json:"resources"`
	WaitMs    int      `json:"waitMs"`
}

type released struct {
	Released bool             `json:"released"`
	Work     string           `json:"work,omitempty"`
	Leases   []work.LeaseView `json:"leases,omitempty"`
	Named    []string         `json:"named,omitempty"`
	Yours    string           `json:"yourWork,omitempty"`
	Note     string           `json:"note,omitempty"`
}

func leaseTools(b *Box) []Tool {
	view := func(w *work.Work) (Result, error) {
		v := b.works.View(w)
		return jsonText(struct {
			Work string `json:"work"`
			work.View
			ID string `json:"id,omitempty"`
		}{Work: v.ID, View: v})
	}
	return []Tool{
		{
			Name: "lease_request", Scope: "devices.control", Mutates: true,
			Description: "Take a lease before acting: a display on the phone with the apps and device resources (keyboard, clipboard, …) you will use, and server resources (line:<number>, alias:<address>, account:<id>). Everything in one call is granted together. Without display and own you get the display your work holds, else the main screen, which the owner sees and which waits while they use the phone. To work beside the owner set own: a display is made for you, its number is in leases of the answer, and device calls with your work use it. Name the resources you will need at once, such as keyboard to type. Returns your work; MCP clients pass it as work in device calls. Without calls for 2 minutes the lease is released. If others hold what you asked for, the answer says queued with your position, the reason and what works now; ask again later with the same work to keep your place.",
			Schema: obj(map[string]prop{
				"work":      workProp(),
				"display":   display(),
				"own":       {"type": "boolean", "description": "Take a display of your own instead of the main screen; leave display out"},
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
				hasPhone := in.Display != nil || in.Own || len(in.Apps) > 0 || len(res) > 0
				if in.Own && in.Display != nil || !hasPhone && len(keys) == 0 {
					return Result{}, ErrArgs
				}
				w, err := b.callerWork(ctx, c, in.Work, true)
				if err != nil {
					return Result{}, err
				}
				need := work.Need{Keys: keys}
				if hasPhone {
					need.Own, need.DisplaySet = in.Own, !in.Own
					if in.Display != nil {
						need.Display = *in.Display
					} else if n, ok := b.works.DisplayOf(w); ok && !in.Own {
						need.Display = n
					}
					need.Apps = in.Apps
					need.Resources = res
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
			Description: "Give up your lease on the phone and server resources. Answers what was released; a work that ended held nothing any more.",
			Schema:      obj(map[string]prop{"work": workProp()}),
			Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
				in, err := decode[leaseIn](args)
				if err != nil {
					return Result{}, err
				}
				cur, inCtx := work.From(ctx)
				if inCtx && (cur.Ended() || in.Work != "" && in.Work != cur.ID) {
					out := released{Note: "This work has ended or is not yours. Nothing was released."}
					if !cur.Ended() {
						out.Yours = cur.ID
					}
					return jsonText(out)
				}
				w, err := b.callerWork(ctx, c, in.Work, false)
				if errors.Is(err, work.ErrNotFound) {
					return jsonText(released{Note: "No live work of yours has this id: it has ended, or it was never yours. Nothing was released."})
				}
				if err != nil {
					return Result{}, err
				}
				v := b.works.View(w)
				out := released{Released: len(v.Leases)+len(v.Named) > 0 || v.Waiting != nil, Work: w.ID, Leases: v.Leases, Named: v.Named}
				if !out.Released {
					out.Note = "This work held nothing."
				}
				if inCtx {
					b.works.Release(w)
				} else {
					b.works.End(w)
				}
				return jsonText(out)
			},
		},
	}
}
