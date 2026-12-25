package toolbox

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/popcan-app/popcan/internal/signals"
	"github.com/popcan-app/popcan/internal/work"
)

const (
	defaultCodeWait = time.Minute
	codesScope      = "codes.read"
)

type codesIn struct {
	Kind      string `json:"kind"`
	Channel   string `json:"channel"`
	From      string `json:"from"`
	App       string `json:"app"`
	TimeoutMs *int   `json:"timeoutMs"`
}

func codeTools(d Deps) []Tool {
	access := func(ctx context.Context, c Caller) signals.Access {
		if d.CodeAccess == nil {
			return signals.Access{}
		}
		return d.CodeAccess(ctx, c)
	}
	return []Tool{
		{
			Name: "codes_wait", Scope: codesScope, Leased: true,
			Description: "Wait for a one-time code or sign-in link sent to what your work uses (a leased line or alias, an app you lease, an address you typed) and claim it: the value is yours alone and nobody else gets it. Ask right after the step that sends the code. Mail is checked every 10 seconds while you wait. A link comes with the name of its site only: open it with link_open.",
			Schema: obj(map[string]prop{
				"kind":      enum("otp for a code, link for a confirm or sign-in link", signals.KindOTP, signals.KindLink),
				"channel":   enum("Where it comes from", signals.ChannelMail, signals.ChannelSMS, signals.ChannelNotification, signals.ChannelCall),
				"from":      str("Part of the sender's name, number or address", 100),
				"app":       str("Android package of the app it is for, with @10 for its copy in the Android profile 10", 259),
				"timeoutMs": integer("How long to wait; default 60000", 0, int(signals.MaxWait/time.Millisecond)),
			}),
			Call: func(ctx context.Context, c Caller, args json.RawMessage) (Result, error) {
				in, err := decode[codesIn](args)
				if err != nil {
					return Result{}, err
				}
				w, ok := work.From(ctx)
				if !ok || d.Signals == nil {
					return Result{}, signals.ErrInvalid
				}
				timeout := defaultCodeWait
				if in.TimeoutMs != nil {
					timeout = time.Duration(*in.TimeoutMs) * time.Millisecond
				}
				s, err := d.Signals.Wait(ctx, w.ID, access(ctx, c), signals.Query{Kind: in.Kind, Channel: in.Channel, From: in.From, App: in.App}, timeout)
				if errors.Is(err, signals.ErrTimeout) {
					return jsonText(map[string]any{"timeout": true, "work": w.ID})
				}
				if errors.Is(err, signals.ErrStopped) {
					return jsonText(map[string]any{"stopped": true, "work": w.ID, "next": "The owner stopped the wait for the phone call, so no code comes by phone. Do not wait for a call again or have another one made unless the owner asks for it. Go on another way or tell the owner what is missing."})
				}
				if err != nil {
					return Result{}, err
				}
				return jsonText(s)
			},
		},
		{
			Name: "codes_list", Scope: codesScope, Leased: true, Group: GroupSkill,
			Description: "Codes and sign-in links of the last 10 minutes routed to your work, with how sure the match is. Values show only for those you claimed with codes_wait.",
			Schema:      obj(nil),
			Call: func(ctx context.Context, c Caller, _ json.RawMessage) (Result, error) {
				w, ok := work.From(ctx)
				if !ok || d.Signals == nil {
					return Result{}, signals.ErrInvalid
				}
				l, err := d.Signals.List(ctx, w.ID, access(ctx, c))
				if err != nil {
					return Result{}, err
				}
				return jsonText(map[string]any{"work": w.ID, "items": l})
			},
		},
	}
}
