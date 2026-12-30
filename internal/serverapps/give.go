package serverapps

import (
	"context"
	"errors"
	"io"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps/run"
)

var (
	ErrTakesNone = errors.New("serverapps: the app takes no files")
	// ErrElsewhere: only the machine of the server can take a file for now.
	ErrElsewhere = errors.New("serverapps: the app is on another machine")
)

// ServerAppTaker is an app with a folder for new files.
type ServerAppTaker struct {
	App      string `json:"app"`
	Title    string `json:"title"`
	IconPath string `json:"iconPath,omitempty" doc:"Its icon as WebP, a path of this server"`
}

type ServerAppGiven struct {
	Name  string `json:"name"`
	Taken bool   `json:"taken"`
}

func (r record) takes() bool {
	return r.runs != nil && r.runs.plan.Takes != "" && slices.Contains([]State{Running, Starting, Failing, Stopped}, State(r.State))
}

// Takers are the apps a file can be sent to: those on the machine of the server that have a folder for new files.
func (m *Manager) Takers(ctx context.Context) ([]ServerAppTaker, error) {
	rows, err := m.o.Store.Q.ServerAppList(ctx)
	if err != nil {
		return nil, err
	}
	out := []ServerAppTaker{}
	for _, row := range rows {
		r, err := m.record(ctx, row)
		if err != nil {
			return nil, err
		}
		if r.takes() && r.Machine == "" {
			out = append(out, ServerAppTaker{App: r.ID, Title: r.Title, IconPath: m.iconPath(ctx, r.ID)})
		}
	}
	return out, nil
}

// whole is a body that has to have as many bytes as was said.
type whole struct {
	from io.Reader
	left int64
}

func (w *whole) Read(b []byte) (int, error) {
	n, err := w.from.Read(b)
	if w.left -= int64(n); w.left < 0 || w.left > 0 && errors.Is(err, io.EOF) {
		return n, io.ErrUnexpectedEOF
	}
	return n, err
}

// Give puts a file into the folder where an app takes new ones. With wait it also looks whether the app took it away.
func (m *Manager) Give(ctx context.Context, app, name string, size int64, body io.Reader, wait time.Duration) (ServerAppGiven, error) {
	var out ServerAppGiven
	r, err := m.find(ctx, app)
	if err != nil {
		return out, err
	}
	switch {
	case r.runs == nil || State(r.State) == Removed:
		return out, ErrNotFound
	case r.runs.plan.Takes == "":
		return out, ErrTakesNone
	case r.Machine != "":
		return out, ErrElsewhere
	case !r.takes():
		return out, ErrBusy
	}
	last, err := some(m.o.Store.Q.ServerJobLast(ctx, thingPrefix+app))
	if err != nil {
		return out, err
	}
	if last != nil && Still(*last) {
		return out, ErrBusy
	}
	rt, err := m.o.Runtimes.Apps(ctx, r.Machine)
	if err != nil {
		return out, outside(err)
	}
	to, err := run.HandsOf(rt)
	if err != nil {
		return out, ErrElsewhere
	}
	if out.Name, err = to.Hand(ctx, app, r.Placement, name, size, &whole{body, size}); err != nil {
		return out, outside(err)
	}
	if wait <= 0 {
		return out, nil
	}
	if out.Taken, err = to.Handed(ctx, app, r.Placement, out.Name, wait); err != nil {
		m.warn(ctx, "it is not known whether the app took the file", app, err)
	}
	return out, nil
}
