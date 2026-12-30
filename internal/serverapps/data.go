package serverapps

import (
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/serverapps/run"
)

// dataOf is the own folder of an app on its machine. While a job works on the app nothing may change there.
func (m *Manager) dataOf(ctx context.Context, app string, change bool) (func(run.DataOrder) (run.DataAnswer, error), error) {
	r, err := m.find(ctx, app)
	if err != nil {
		return nil, err
	}
	if r.runs == nil || r.Placement == 0 || State(r.State) == Removed {
		return nil, ErrState
	}
	if change {
		if last, err := some(m.o.Store.Q.ServerJobLast(ctx, thingPrefix+app)); err != nil || last != nil && last.Status == string(JobRunning) {
			return nil, firstOf(err, ErrBusy)
		}
	}
	rt, err := m.o.Runtimes.Apps(ctx, r.Machine)
	if err != nil {
		return nil, outside(err)
	}
	d, err := run.DataOf(rt)
	if err != nil {
		return nil, ErrNotBuilt
	}
	return func(o run.DataOrder) (run.DataAnswer, error) {
		if o.Check() != nil {
			return run.DataAnswer{}, ErrInvalid
		}
		a, err := d.Data(ctx, app, r.Placement, o)
		for _, x := range []struct{ is, say error }{
			{run.ErrThere, ErrFileThere}, {run.ErrPart, ErrChanged}, {run.ErrDisk, ErrRoom}, {run.ErrFolder, ErrInvalid}, {run.ErrPlacement, ErrState},
		} {
			if errors.Is(err, x.is) {
				return a, x.say
			}
		}
		return a, outside(err)
	}, nil
}

func (m *Manager) Data(ctx context.Context, app, path string) (ServerAppData, error) {
	do, err := m.dataOf(ctx, app, false)
	if err != nil {
		return ServerAppData{}, err
	}
	if path == "" {
		path = "."
	}
	a, err := do(run.DataOrder{Do: run.DataList, Path: path})
	return folderOf(a), err
}

func folderOf(a run.DataAnswer) ServerAppData {
	out := ServerAppData{Path: strings.TrimPrefix(a.Path, "."), Entries: make([]ServerAppDataEntry, 0, len(a.Entries)), More: a.More, Free: a.Free}
	if a.Path != "." {
		out.Path = a.Path
	}
	for _, e := range a.Entries {
		out.Entries = append(out.Entries, ServerAppDataEntry(e))
	}
	slices.SortStableFunc(out.Entries, func(a, b ServerAppDataEntry) int {
		switch {
		case a.Folder == b.Folder:
			return 0
		case a.Folder:
			return -1
		}
		return 1
	})
	return out
}

func uploadOf(id string, a run.DataAnswer, err error) (ServerAppDataUpload, error) {
	if err != nil {
		return ServerAppDataUpload{}, err
	}
	return ServerAppDataUpload{ID: id, Path: a.Path, Size: a.Size, Done: a.Done, Part: MaxDataPart}, nil
}

func (m *Manager) StartData(ctx context.Context, app string, in ServerAppDataStart) (ServerAppDataUpload, error) {
	do, err := m.dataOf(ctx, app, true)
	if err != nil {
		return ServerAppDataUpload{}, err
	}
	id := rand.Text()
	a, err := do(run.DataOrder{Do: run.DataBegin, ID: id, Path: in.Path, Size: in.Size, Over: in.Over})
	return uploadOf(id, a, err)
}

func (m *Manager) DataUpload(ctx context.Context, app, id string) (ServerAppDataUpload, error) {
	do, err := m.dataOf(ctx, app, false)
	if err != nil {
		return ServerAppDataUpload{}, err
	}
	a, err := do(run.DataOrder{Do: run.DataState, ID: id})
	return uploadOf(id, a, err)
}

func (m *Manager) PutData(ctx context.Context, app, id string, at int64, part []byte) (ServerAppDataUpload, error) {
	do, err := m.dataOf(ctx, app, false)
	if err != nil {
		return ServerAppDataUpload{}, err
	}
	a, err := do(run.DataOrder{Do: run.DataPart, ID: id, At: at, Part: part})
	return uploadOf(id, a, err)
}

func (m *Manager) FinishData(ctx context.Context, app, id string) (ServerAppData, error) {
	do, err := m.dataOf(ctx, app, true)
	if err != nil {
		return ServerAppData{}, err
	}
	a, err := do(run.DataOrder{Do: run.DataFinish, ID: id})
	return folderOf(a), err
}

func (m *Manager) StopData(ctx context.Context, app, id string) error {
	do, err := m.dataOf(ctx, app, false)
	if err != nil {
		return err
	}
	_, err = do(run.DataOrder{Do: run.DataDrop, ID: id})
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}
