// Package handover moves Popcan itself from one server to another while both run.
package handover

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	// Thing and Kind are how a move of Popcan is written in server_jobs.
	Thing = "popcan"
	Kind  = "main-move"
	// KeepsFor is how long the old server keeps its data without a word of the owner.
	KeepsFor = 7 * 24 * time.Hour
	// StandsFor is the longest a server stands still before it goes on by itself, as long as it gave nothing away.
	StandsFor = 15 * time.Minute

	// Coming holds what was brought to the new server until it begins, Gone what was in its place.
	Coming = "coming"
	Gone   = "gone"
)

// Data is the data of a server_jobs row. It goes along in the copy, so the new server ends the job.
type Data struct {
	// Was and To are ids of machines, never empty.
	Was  string `json:"was"`
	To   string `json:"to"`
	Keep bool   `json:"keep"`
	// Address is the one To had as a helper. The old server has it afterwards.
	Address string    `json:"address"`
	Panel   string    `json:"panel,omitempty"`
	UDP     []string  `json:"udp,omitempty"`
	Term    wire.Term `json:"term"`
	Sum     string    `json:"sum,omitempty"`
	Bytes   int64     `json:"bytes,omitempty"`
	Total   int64     `json:"total,omitempty"`
}

// Ground is what a move needs of the machines. internal/machines/service implements it.
type Ground interface {
	// MainSelf is this machine with its term.
	MainSelf() (id string, term wire.Term)
	// MainTargets are the other machines with what speaks against each as the main one.
	MainTargets(ctx context.Context) ([]machines.MainTarget, error)
	MainAt(ctx context.Context, machine string) (Orders, error)
	// MainTerm is a term after that of this machine, made for another one with the main key.
	MainTerm(machine string) (wire.Term, error)
	// MainDoor takes connections of that one machine at wire.PortMain until it is closed.
	MainDoor(machine string) net.Listener
}

// Orders go to the machine that takes the place.
type Orders interface {
	MainGround(ctx context.Context, a wire.MainGrounds) error
	MainFetch(ctx context.Context, a wire.MainFetches, said func(devices.Fetched)) (wire.MainCopied, error)
	MainDrop(ctx context.Context, job string) error
	MainBegin(ctx context.Context, a wire.MainBegins) error
	MainClear(ctx context.Context) error
	// MainSide is nil on a machine that has nothing to do with it.
	MainSide(ctx context.Context) (*wire.MainSide, error)
}

type Options struct {
	Store  *store.Store
	Ground Ground
	// Data is the data folder and Dir the machine's own one in it, with the role.
	Data, Dir string
	Digest    func(ctx context.Context) (string, error)
	// Quiet is machines.ErrState while something runs that must come to its end before.
	Quiet func(ctx context.Context) error
	// Restart ends the process, which begins anew in the role that is on the disk.
	Restart func()
	// Saved is when the last good backup was made.
	Saved func(ctx context.Context) (time.Time, error)
	On    func(ctx context.Context) bool
	Now   func() time.Time
	Log   *slog.Logger
}

type Mover struct{ o Options }

var _ machines.MainMover = (*Mover)(nil)

func New(o Options) *Mover {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	return &Mover{o}
}

// Run goes on with a move that this server began or got.
func (m *Mover) Run(ctx context.Context) { <-ctx.Done() }

func (m *Mover) State(ctx context.Context) (machines.MainMoveState, error) {
	out := machines.MainMoveState{Targets: []machines.MainTarget{}, Changes: []machines.MainChange{}}
	was, err := m.o.Store.Q.MachineMain(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	out.Before = &machines.MainBefore{Machine: was.Was, Name: was.Name, Way: was.Way, Since: was.Since, ClearAt: was.ClearAt, Heard: was.ToldAt > 0}
	return out, nil
}

func (m *Mover) Move(context.Context, string, bool) (machines.MainMove, error) {
	return machines.MainMove{}, machines.ErrNotBuilt
}

func (m *Mover) Stop(context.Context) (machines.MainMove, error) {
	return machines.MainMove{}, machines.ErrNoWay
}

func (m *Mover) Back(context.Context) (machines.MainMove, error) {
	return machines.MainMove{}, machines.ErrNotBuilt
}

func (m *Mover) Clear(context.Context) error { return machines.ErrNotBuilt }

// Turned is one change of the main machine, as its rows see it.
type Turned struct {
	Was, To string
	// Key and Address are those of Was as a helper, Main is the main key.
	Key, Main wire.Key
	Address   string
	Name      string
	Since     time.Time
	Panels    []string
	ClearAt   time.Time
}

// Turn makes To the main machine in the rows, where the main one has the empty name. The second time it changes nothing.
func Turn(ctx context.Context, st *store.Store, t Turned) error {
	addresses, err := json.Marshal(append([]string{}, t.Panels...))
	if err != nil {
		return err
	}
	return st.Tx(ctx, func(q *db.Queries) error {
		self, err := q.MachineSelf(ctx)
		if err != nil {
			return err
		}
		if self.Machine == t.To {
			return nil
		}
		if self.Machine != t.Was || t.Was == t.To {
			return machines.ErrState
		}
		if err := errors.Join(
			q.PhoneTurn(ctx, db.PhoneTurnParams{Was: t.Was, Now: t.To}),
			q.ServerAppsTurn(ctx, db.ServerAppsTurnParams{Was: t.Was, Now: t.To}),
			q.WaysBackTurn(ctx, db.WaysBackTurnParams{Was: t.Was, Now: t.To}),
			q.PhoneFillsDrop(ctx, t.To), q.MachineCodesClear(ctx),
		); err != nil {
			return err
		}
		for _, x := range []db.MachineRekeyParams{
			{ID: t.Was, PublicKey: t.Key.String(), Address: "-"},
			{ID: t.To, PublicKey: t.Main.String(), Address: wire.Main.String()},
			{ID: t.Was, PublicKey: t.Key.String(), Address: t.Address},
		} {
			if n, err := q.MachineRekey(ctx, x); err != nil || n != 1 {
				return errors.Join(err, notOne(n))
			}
		}
		if err := q.MachineSelfPut(ctx, db.MachineSelfPutParams{Machine: t.To, KeySecret: self.KeySecret}); err != nil {
			return err
		}
		clearAt := int64(0)
		if !t.ClearAt.IsZero() {
			clearAt = t.ClearAt.Unix()
		}
		return q.MachineMainPut(ctx, db.MachineMainPutParams{Way: "move", Was: t.Was, Name: t.Name, Since: t.Since.Unix(), Addresses: string(addresses), ClearAt: clearAt})
	})
}

func notOne(n int64) error {
	if n != 1 {
		return machines.ErrNotFound
	}
	return nil
}
