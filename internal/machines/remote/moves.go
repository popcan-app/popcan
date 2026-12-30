package remote

import (
	"context"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

var (
	_ devices.Trier      = (*Provider)(nil)
	_ devices.CopyMarker = (*Provider)(nil)
	_ run.Copies         = Apps{}
	_ run.EndsCarry      = Apps{}
	_ run.Shares         = Apps{}
)

func (p *Provider) StartOnTrial(ctx context.Context, id string, trial time.Duration) error {
	_, err := again(ctx, p, wire.PhoneStart, wire.Phone{ID: id, Trial: trial}, nil, nothing)
	return err
}

func (p *Provider) ConfirmTrial(ctx context.Context, id string) error {
	_, err := again(ctx, p, wire.PhoneConfirm, wire.Phone{ID: id}, nil, nothing)
	return err
}

// StartCarry and EndCarry order one side of a copy of the phone. Its connections come through carry.Hub, so there is no
// Dial here as on this machine.
func (p *Provider) StartCarry(ctx context.Context, id string, c wire.Carry) error {
	_, err := again(ctx, p, wire.PhoneCarry, wire.Phone{ID: id, Carry: &c}, nil, nothing)
	return err
}

func (p *Provider) EndCarry(ctx context.Context, id string, c wire.Carry) error {
	_, err := again(ctx, p, wire.PhoneCarryEnd, wire.Phone{ID: id, Carry: &c}, nil, nothing)
	return err
}

func (p *Provider) Mark(ctx context.Context, id string) (devices.Mark, error) {
	return ask(ctx, p, wire.AskMark, wire.Phone{ID: id}, func(m devices.Mark) bool { return m.Number >= 0 && len(m.Job) <= 64 })
}

// Used takes the number of the placement this provider was made for.
func (p *Provider) Used(ctx context.Context, id string, _ int64) error {
	_, err := again(ctx, p, wire.PhoneUsed, wire.Phone{ID: id}, nil, nothing)
	return err
}

func (p *Provider) Whole(ctx context.Context, id, job string) error {
	c := wire.Carry{Job: job, Side: devices.Take, Deep: []string{}, Drop: []string{}}
	_, err := again(ctx, p, wire.PhoneWhole, wire.Phone{ID: id, Carry: &c}, nil, nothing)
	return err
}

func (p *Provider) DropCarry(ctx context.Context, id string) error {
	_, err := again(ctx, p, wire.PhoneCarryDrop, wire.Phone{ID: id}, nil, nothing)
	return err
}

func (a Apps) StartCarry(ctx context.Context, app string, placement int64, c wire.Carry) error {
	return a.one(ctx, wire.AppCarry, app, placement, wire.App{Carry: &c})
}

func (a Apps) EndCarry(ctx context.Context, app string, placement int64, c run.Carry) error {
	x := wire.Carry(c)
	return a.one(ctx, wire.AppCarryEnd, app, placement, wire.App{Carry: &x})
}

func (a Apps) Save(ctx context.Context, app string, placement int64, v run.Vault, said func(devices.Fetched)) (run.Saved, error) {
	if placement <= 0 || !spec.ValidCopied(app) {
		return run.Saved{}, run.ErrInvalid
	}
	b := wire.Backup(v)
	// It is not repeated: the caller looks for the snapshot first.
	s, err := give(ctx, a.p, wire.AppSave, placement, wire.App{App: app, Backup: &b}, said, func(s run.Saved) bool {
		return s.Files >= 0 && s.Size >= 0 && s.Unread >= 0 && len(s.Snapshot) <= 64
	})
	return s, runs(ctx, err)
}

func (a Apps) Bring(ctx context.Context, app string, placement int64, job string, v run.Vault, said func(devices.Fetched)) error {
	if placement <= 0 || !spec.ValidCopied(app) {
		return run.ErrInvalid
	}
	b := wire.Backup(v)
	return a.do(ctx, wire.AppBring, placement, wire.App{App: app, Job: job, Backup: &b}, said)
}

func (a Apps) Swap(ctx context.Context, app string, placement int64, job string, back bool) error {
	return a.one(ctx, wire.AppSwap, app, placement, wire.App{Job: job, Back: back})
}

func (a Apps) DropBeside(ctx context.Context, app string, placement int64, job string) error {
	return a.one(ctx, wire.AppDrop, app, placement, wire.App{Job: job})
}

func (a Apps) Settle(ctx context.Context, name, job string, to run.Settling) error {
	return a.one(ctx, wire.AppSettle, name, 1, wire.App{Job: job, Settle: &to})
}

func (a Apps) Data(ctx context.Context, app string, placement int64, o run.DataOrder) (run.DataAnswer, error) {
	if placement <= 0 || !spec.ValidApp(app) || o.Check() != nil {
		return run.DataAnswer{}, run.ErrInvalid
	}
	rest := o.Part
	for {
		o.Part = rest[:min(len(rest), wire.MaxAppPart)]
		rest = rest[len(o.Part):]
		out, err := give(ctx, a.p, wire.AppData, placement, wire.App{App: app, Order: &o}, nil, func(d run.DataAnswer) bool { return d.Check() == nil })
		if err != nil || len(rest) == 0 {
			return out, runs(ctx, err)
		}
		o.At += int64(len(o.Part))
	}
}
