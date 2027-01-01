package podman

import (
	"bytes"
	"context"
	"errors"
	"io"

	"github.com/popcan-app/popcan/internal/serverapps/folders"
	"github.com/popcan-app/popcan/internal/serverapps/run"
)

var _ run.Data = (*Runtime)(nil)

func (r *Runtime) Data(ctx context.Context, app string, placement int64, o run.DataOrder) (run.DataAnswer, error) {
	if o.Check() != nil {
		return run.DataAnswer{}, run.ErrInvalid
	}
	x, err := r.find(app, placement)
	if err != nil {
		return run.DataAnswer{}, err
	}
	g, err := r.ground(x.Seat)
	if err != nil {
		return run.DataAnswer{}, err
	}
	j := folders.Data{App: app, DataOrder: o, Length: int64(len(o.Part))}
	j.Part = nil
	var in io.Reader
	if len(o.Part) > 0 {
		in = bytes.NewReader(o.Part)
	}
	out, err := r.work(ctx, g, folders.Job{Data: &j}, nil, in)
	for _, x := range []struct{ is, say error }{{folders.ErrNone, run.ErrNotFound}, {folders.ErrThere, run.ErrThere}, {folders.ErrPart, run.ErrPart}, {folders.ErrFull, run.ErrDisk}} {
		if errors.Is(err, x.is) {
			return run.DataAnswer{}, x.say
		}
	}
	if err == nil && (out.Data == nil || out.Data.Check() != nil) {
		err = run.ErrRefused
	}
	if err != nil {
		return run.DataAnswer{}, err
	}
	return *out.Data, nil
}
