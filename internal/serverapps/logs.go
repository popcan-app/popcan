package serverapps

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/signin"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	maxLogLine = 4000
	minLine    = 8
)

func (m *Manager) Logs(ctx context.Context, app string, q ServerAppLogQuery) ([]run.Line, error) {
	row, err := found(m.o.Store.Q.ServerAppGet(ctx, app))
	if err != nil {
		return nil, err
	}
	if row.Placement == 0 || State(row.State) == Removed {
		return []run.Line{}, nil
	}
	have, _, err := m.values(ctx, app)
	if err != nil {
		return nil, err
	}
	rt, err := m.o.Runtimes.Apps(ctx, row.Machine)
	if err != nil {
		return nil, outside(err)
	}
	lines, err := rt.Logs(ctx, app, q.Service, q.Since, min(q.Most, run.MaxLines))
	if errors.Is(err, run.ErrNotFound) && q.Service == "" {
		return []run.Line{}, nil
	}
	if err != nil {
		return nil, outside(err)
	}
	hide := hider(m.o.Now, have)
	out := make([]run.Line, 0, len(lines))
	for _, l := range lines {
		l.Service = textcap.Line(l.Service, 64)
		l.Text = m.o.Hide(hide.Text(textcap.Line(l.Text, maxLogLine)))
		out = append(out, l)
	}
	return out, nil
}

// hider knows the passwords of an app, and every long line of one that has several, such as a key.
func hider(now func() time.Time, values map[string]string) *signin.Mask {
	hide, until := signin.NewMask(now), now().Add(time.Hour)
	for _, v := range values {
		hide.Add(v, until)
		hide.Add(textcap.Line(v, maxLogLine), until)
		for line := range strings.Lines(v) {
			if line = strings.TrimSpace(line); len(line) >= minLine {
				hide.Add(line, until)
			}
		}
	}
	return hide
}

// outside is an error of a runtime for whoever asked over the API.
func outside(err error) error {
	switch {
	case errors.Is(err, run.ErrUnavailable):
		return ErrUnavailable
	case errors.Is(err, run.ErrNotFound):
		return ErrNotFound
	}
	return err
}
