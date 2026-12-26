package service

import (
	"context"
	"net"
	"net/netip"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/dialguard"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/remote"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	// startsFor is how long a machine may take until its engine for server apps answers.
	startsFor = 2 * time.Minute
	readyLook = 200 * time.Millisecond
)

// AppMachines are the machines a server app can be on, this one first.
func (s *Service) AppMachines(ctx context.Context) ([]machines.AppMachine, error) {
	if !s.o.On(ctx) {
		return nil, nil
	}
	list, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]machines.AppMachine, 0, len(list))
	for _, v := range list {
		x := machines.AppMachine{ID: v.ID, Name: v.Name, Main: v.Main, State: v.State, Disk: v.Room.Disk}
		s.mu.Lock()
		f := s.far[v.ID]
		s.mu.Unlock()
		x.Starting = !v.Main && f != nil && f.starting()
		out = append(out, x)
	}
	return out, nil
}

// starting says that the machine was told a moment ago to run server apps and has no room for them yet.
func (f *far) starting() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return !f.away && f.said.Facts.Apps == wire.AppsRoom{} && time.Now().Before(f.starts)
}

// AppsReady waits for a machine that still makes its engine for server apps ready. It is for work, never for a page.
func (s *Service) AppsReady(ctx context.Context, id string) error {
	row, err := s.o.Store.Q.MachineGet(ctx, id)
	if err != nil {
		return missing(err)
	}
	f, err := s.farOf(row)
	if err != nil {
		return err
	}
	t := time.NewTicker(readyLook)
	defer t.Stop()
	for f.starting() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
	return nil
}

// Apps runs server apps on a machine that is not this one. It is ErrNotFound for one that was removed or lost.
func (s *Service) Apps(ctx context.Context, id string) (run.Runtime, error) {
	return s.apps(ctx, id)
}

func (s *Service) apps(ctx context.Context, id string) (remote.Apps, error) {
	row, err := s.o.Store.Q.MachineGet(ctx, id)
	if err != nil {
		return remote.Apps{}, missing(err)
	}
	f, err := s.farOf(row)
	if err != nil {
		return remote.Apps{}, err
	}
	if _, away := s.heard(id); away || !s.o.On(ctx) {
		return remote.Apps{}, wire.ErrAway
	}
	return f.phone.Apps(), nil
}

// DialApp opens a port of an app on a machine that is not this one.
func (s *Service) DialApp(ctx context.Context, id string, to wire.AppPort) (net.Conn, error) {
	a, err := s.apps(ctx, id)
	if err != nil {
		return nil, err
	}
	return a.Dial(ctx, to)
}

// AppsRoom is what the machine said last of the room for all apps together.
func (s *Service) AppsRoom(ctx context.Context, id string) (wire.AppsRoom, error) {
	row, err := s.o.Store.Q.MachineGet(ctx, id)
	if err != nil {
		return wire.AppsRoom{}, missing(err)
	}
	f, err := s.farOf(row)
	if err != nil {
		return wire.AppsRoom{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.said.Facts.Apps, nil
}

// tellWants says whether the machine shall have the engine for server apps. Its engine comes a moment later, so the
// facts are asked for again soon.
func (s *Service) tellWants(ctx context.Context, row db.Machine, f *far) {
	w := wire.Wants{Apps: s.o.AppsOn(ctx), Public: []netip.Addr{}}
	if at, err := netip.ParseAddr(row.JoinedFrom); err == nil && dialguard.Public.Allows(at.Unmap()) {
		w.Public = append(w.Public, at.Unmap())
	}
	f.mu.Lock()
	was, told := f.wants, f.hasWants
	f.mu.Unlock()
	if told && was.Apps == w.Apps && slices.Equal(was.Public, w.Public) || !told && !w.Apps && f.quietApps() {
		return
	}
	if err := f.phone.Want(ctx, w); err != nil {
		s.o.Log.Debug("a machine was not told about server apps", "machine", f.id, "error", err)
		return
	}
	f.mu.Lock()
	if w.Apps && !was.Apps {
		f.starts = time.Now().Add(startsFor)
	}
	f.wants, f.hasWants = w, true
	f.said.CheckedAt = 0
	f.mu.Unlock()
}

// quietApps says that the machine has no engine for server apps.
func (f *far) quietApps() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.said.Facts.Apps == wire.AppsRoom{}
}
