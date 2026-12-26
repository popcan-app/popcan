package handover

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/helper"
	"github.com/popcan-app/popcan/internal/machines/role"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

const (
	// cameFile says what lies in Coming, beginFile is the order to begin, and swapFile what is put in its place.
	cameFile  = "coming.json"
	beginFile = "begin.json"
	swapFile  = "swap.json"

	codeDropped = "dropped"
	codeCleared = "cleared"
	codeData    = "data"
)

type came struct {
	Job   string         `json:"job"`
	Sum   string         `json:"sum"`
	Found wire.Addresses `json:"found"`
}

// Successor is the other end of a Mover, on the machine that takes the place and on the one that left it.
type Successor struct {
	// Data is the data folder, Dir the machine's own one and Wishes what it asks of root.
	Data, Dir, Wishes string
	// Digest is the image that runs here.
	Digest func(ctx context.Context) (string, error)
	// Server says that this process has the ports of a server, which root gives.
	Server bool
	// Addresses are where this machine is found as the main one.
	Addresses func() wire.Addresses
	// Look opens the database and the Stash in a folder and changes nothing there.
	Look func(ctx context.Context, dir string) error
	Now  func() time.Time

	pause time.Duration
	// at is told before each write, for tests that end the machine there.
	at func(point string)
	mu sync.Mutex
}

var _ helper.Successor = (*Successor)(nil)

func (s *Successor) now() time.Time {
	if s.Now == nil {
		return time.Now()
	}
	return s.Now()
}

func (s *Successor) hook(point string) {
	if s.at != nil {
		s.at(point)
	}
}

func (s *Successor) Ground(ctx context.Context, a wire.MainGrounds) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	own, err := s.Digest(ctx)
	if err != nil || own != a.Digest {
		return wire.ErrProtocol
	}
	r, err := role.Read(s.Dir)
	if err != nil {
		return err
	}
	if r.State == role.Waits && r.Job == a.Job {
		if r.Code != "" {
			return devices.ErrState
		}
		return errors.Join(role.Settle(s.Dir), helper.WishRole(s.Wishes, true))
	}
	if r.State != role.Main && r.State != role.Waits && r.State != role.Helps {
		return devices.ErrState
	}
	if err := errors.Join(drop(s.Dir, cameFile, beginFile, swapFile), drop(s.Data, Coming)); err != nil {
		return err
	}
	s.hook("ground")
	if err := role.Change(s.Dir, role.Role{State: role.Waits, Job: a.Job}, false, s.now()); err != nil {
		return err
	}
	return helper.WishRole(s.Wishes, true)
}

func (s *Successor) Fetch(ctx context.Context, dial helper.Dial, a wire.MainFetches, said func(devices.Fetched)) (wire.MainCopied, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return wire.MainCopied{}, err
	}
	r, err := role.Read(s.Dir)
	if err != nil {
		return wire.MainCopied{}, err
	}
	if !r.MayBegin(a.Job) {
		return wire.MainCopied{}, devices.ErrState
	}
	if err := drop(s.Dir, cameFile); err != nil {
		return wire.MainCopied{}, err
	}
	f, err := s.fetcher(dial, a, said)
	if err != nil {
		return wire.MainCopied{}, full(err)
	}
	defer f.close()
	list, err := f.list(ctx)
	if err != nil {
		return wire.MainCopied{}, err
	}
	brought, err := f.all(ctx, list)
	if err != nil {
		return wire.MainCopied{}, err
	}
	out := wire.MainCopied{Files: int64(len(list)), Bytes: brought, Addresses: s.Addresses()}
	if !a.Last {
		return out, nil
	}
	sums := newTotal()
	for _, x := range list {
		sums.add(x)
	}
	if err := s.Look(ctx, f.dir); err != nil {
		return wire.MainCopied{}, devices.ErrInvalid
	}
	out.Sum = sums.sum()
	s.hook("came")
	return out, writeNote(filepath.Join(s.Dir, cameFile), came{Job: a.Job, Sum: out.Sum, Found: out.Addresses})
}

func (s *Successor) Drop(_ context.Context, a wire.MainDrops) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := role.Read(s.Dir)
	if err != nil {
		return err
	}
	switch {
	case r.State != role.Main && r.State != role.Waits:
		return devices.ErrState
	case r.State == role.Waits && r.Job != a.Job:
		return nil
	case r.Code != "":
		// An earlier try may have failed between the name and the disk, and the answer is a promise.
		if err := role.Settle(s.Dir); err != nil {
			return err
		}
	default:
		s.hook("drop")
		if err := role.Change(s.Dir, role.Role{State: role.Waits, Job: a.Job, Code: codeDropped}, false, s.now()); err != nil {
			return err
		}
	}
	return errors.Join(drop(s.Dir, cameFile, beginFile, swapFile), drop(s.Data, Coming), helper.WishRole(s.Wishes, false))
}

func (s *Successor) Begin(_ context.Context, a wire.MainBegins) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := role.Read(s.Dir)
	if err != nil {
		return err
	}
	if r.State == role.Begun && r.Job == a.Job && r.Term == a.Term {
		return role.Settle(s.Dir)
	}
	var c came
	if !r.MayBegin(a.Job) || !s.Server {
		return devices.ErrState
	}
	if err := readNote(filepath.Join(s.Dir, cameFile), &c); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if c.Job != a.Job || c.Sum != a.Sum {
		// Nobody brings the data again once the role was given, so this says that the old server may take it back.
		return errors.Join(devices.ErrState, role.Change(s.Dir, role.Role{State: role.Waits, Job: a.Job, Code: codeData}, false, s.now()))
	}
	if err := errors.Join(drop(s.Data, Gone), drop(s.Dir, swapFile), writeNote(filepath.Join(s.Dir, beginFile), a)); err != nil {
		return err
	}
	s.hook("begin")
	return role.Change(s.Dir, role.Role{State: role.Begun, Job: a.Job, Term: a.Term, To: a.Was}, false, s.now())
}

// Clear deletes what is left of the time as the main machine. Backups that lie here stay: they are the owner's.
func (s *Successor) Clear(context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := role.Read(s.Dir)
	if err != nil {
		return err
	}
	if r.State != role.Helps && r.State != role.Waits {
		return devices.ErrState
	}
	if r.State == role.Helps {
		// From here on nobody can take the role back on this machine.
		if err := role.Change(s.Dir, role.Role{State: role.Waits, Job: r.Job, Code: codeCleared}, false, s.now()); err != nil {
			return err
		}
	}
	// Without its key no command brings back what is half deleted.
	if err := errors.Join(drop(s.Dir, "main.key"), settle(s.Dir)); err != nil {
		return err
	}
	s.hook("clear")
	top, err := os.ReadDir(s.Data)
	if err != nil {
		return err
	}
	var errs []error
	for _, e := range top {
		if goes(e.Name()) || e.Name() == Coming || e.Name() == Gone || e.Name() == database+"-shm" {
			errs = append(errs, os.RemoveAll(filepath.Join(s.Data, e.Name())))
		}
	}
	errs = append(errs, drop(s.Dir, cameFile, beginFile, swapFile, planFile, "term.json"))
	if err := errors.Join(errs...); err != nil {
		return err
	}
	return errors.Join(settle(s.Data), settle(s.Dir), helper.WishRole(s.Wishes, false))
}

func (s *Successor) Side() *wire.MainSide {
	r, err := role.Read(s.Dir)
	if err != nil || r.State == role.Main {
		return nil
	}
	_, err = os.Stat(filepath.Join(s.Data, database))
	side := &wire.MainSide{State: string(r.State), Job: r.Job, Ready: s.Server, Code: r.Code, Keeps: err == nil && (r.State == role.Helps || r.State == role.Waits)}
	if r.State == role.Helps {
		side.After = r.Term.Machine()
	}
	if s.Server && s.Addresses != nil {
		side.Addresses = s.Addresses()
	}
	return side
}
