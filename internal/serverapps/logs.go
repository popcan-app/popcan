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
	// lastLines are told to the owner with an app that ended.
	lastLines   = 5
	maxLastLine = 200
	logsIn      = 5 * time.Second
)

func (m *Manager) Logs(ctx context.Context, app string, q ServerAppLogQuery) ([]run.Line, error) {
	row, err := found(m.o.Store.Q.ServerAppGet(ctx, app))
	if err != nil {
		return nil, err
	}
	if row.Placement == 0 || State(row.State) == Removed {
		return []run.Line{}, nil
	}
	rt, err := m.o.Runtimes.Apps(ctx, row.Machine)
	if err != nil {
		return nil, outside(err)
	}
	return m.lines(ctx, rt, app, q)
}

func (m *Manager) lines(ctx context.Context, rt run.Runtime, app string, q ServerAppLogQuery) ([]run.Line, error) {
	have, _, err := m.values(ctx, app)
	if err != nil {
		return nil, err
	}
	lines, err := rt.Logs(ctx, app, q.Service, q.Since, min(q.Most, run.MaxLines))
	if errors.Is(err, run.ErrNotFound) && q.Service == "" {
		return []run.Line{}, nil
	}
	if err != nil {
		return nil, outside(err)
	}
	more, err := m.secretsGiven(ctx, app)
	if err != nil {
		return nil, outside(err)
	}
	for _, v := range more {
		have["\x00"+v] = v
	}
	theirs, err := m.passwordsOfPeople(ctx, app)
	if err != nil {
		return nil, err
	}
	for _, v := range theirs {
		have["\x00"+v] = v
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

// ended is the service that took the app down, empty when that is not known. What was stopped after it says nothing.
func ended(st *run.AppState) string {
	if st == nil {
		return ""
	}
	var out run.ServiceState
	for _, s := range st.Services {
		if givenUp(s) && (out.Service == "" || rank(s) > rank(out) || rank(s) == rank(out) && s.Since.Before(out.Since)) {
			out = s
		}
	}
	return out.Service
}

func rank(s run.ServiceState) int {
	n := 0
	if s.State == run.Failing {
		n++
	}
	if s.Exit != 0 || s.Memory {
		n += 2
	}
	return n
}

// last is what the part of an app that ended wrote before.
func (m *Manager) last(ctx context.Context, machine, app string) []string {
	ctx, stop := context.WithTimeout(ctx, logsIn)
	defer stop()
	rt, err := m.o.Runtimes.Apps(ctx, machine)
	if err != nil {
		return nil
	}
	all, err := rt.State(ctx)
	if err != nil {
		return nil
	}
	lines, err := m.lines(ctx, rt, app, ServerAppLogQuery{Service: ended(pick(all, app)), Most: lastLines})
	if err != nil {
		return nil
	}
	out := []string{}
	for _, l := range lines {
		out = append(out, textcap.Line(l.Text, maxLastLine))
	}
	return out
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
