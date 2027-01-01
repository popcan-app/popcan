// Package handover moves Popcan itself from one server to another while both run.
package handover

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	// Thing and Kind are how a move of Popcan is written in server_jobs.
	Thing = machines.MainJobs
	Kind  = "main-move"
	// KeepsFor is how long the old server keeps its data without a word of the owner.
	KeepsFor = 7 * 24 * time.Hour
	// StandsFor is the longest a server stands still before it goes on by itself, as long as it gave nothing away.
	StandsFor = 15 * time.Minute
	// GivesFor is how long a server that gave its role away waits for one that did not begin.
	GivesFor = 10 * time.Minute

	// AsksFor is that wait while the new server says nothing and was never asked to begin. It is long enough for a restart.
	AsksFor = 3 * time.Minute

	// TellsFor is how long the other server is looked for after the role was taken back from it.
	TellsFor = 30 * 24 * time.Hour

	// Coming holds what was brought to the new server until it begins, Gone what was in its place.
	Coming = "coming"
	Gone   = "gone"
	// Replaced holds what a server had that another one took over from and that helps now. Nobody deletes it by itself.
	Replaced = "replaced"
)

// Data is the data of a server_jobs row. It goes along in the copy, so the new server ends the job.
type Data struct {
	// Was and To are ids of machines, never empty.
	Was  string `json:"was"`
	To   string `json:"to"`
	Keep bool   `json:"keep"`
	// Address is the one To had as a helper. The old server has it afterwards.
	Address string   `json:"address"`
	Panel   string   `json:"panel,omitempty"`
	UDP     []string `json:"udp,omitempty"`
	// At is where the panel of To stands by its own word, also when Panel is a name that leads there only later.
	At    string    `json:"at,omitempty"`
	Term  wire.Term `json:"term"`
	Sum   string    `json:"sum,omitempty"`
	Bytes int64     `json:"bytes,omitempty"`
	Total int64     `json:"total,omitempty"`
	// Back is why the move is undone, and BackAt since when.
	Back   string `json:"back,omitempty"`
	BackAt int64  `json:"backAt,omitempty"`
}

// Ground is what a move needs of the machines. internal/machines/service implements it.
type Ground interface {
	// MainSelf is this machine with its term.
	MainSelf() (id string, term wire.Term)
	// MainTargets are the other machines with what speaks against each as the main one of that many bytes. tunnel says that
	// the address of the panel goes along, and stops leading here while the last part goes over.
	MainTargets(ctx context.Context, bytes int64, tunnel bool) ([]machines.MainTarget, error)
	MainAt(ctx context.Context, machine string) (Orders, error)
	// MainTerm is a term after that of this machine, made for another one with the main key.
	MainTerm(machine string) (wire.Term, error)
	// MainDoor takes connections of that one machine at wire.PortMain until it is closed.
	MainDoor(machine string) net.Listener
	// MainNews tells the other machines where the next main machine will be, beside where this one is. nil takes it back.
	MainNews(ctx context.Context, next *wire.Addresses)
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
			q.ServerAppsAwayTurn(ctx, db.ServerAppsAwayTurnParams{Was: t.Was, Now: t.To}),
			q.DisksTurnAway(ctx), q.DisksTurnHere(ctx, t.To), q.DisksTurnThere(ctx, t.Was),
			q.DiskOrdersTurn(ctx, db.DiskOrdersTurnParams{Was: t.Was, Now: t.To}),
			q.WaysBackTurn(ctx, db.WaysBackTurnParams{Was: t.Was, Now: t.To}),
			sharedTurn(ctx, q, "", t.Was), sharedTurn(ctx, q, t.To, ""),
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

// sharedTurn lets the copies of shared folders follow the machine these folders are on.
func sharedTurn(ctx context.Context, q *db.Queries, from, to string) error {
	before, after := "app:"+spec.SharedOf(from), "app:"+spec.SharedOf(to)
	return errors.Join(
		q.BackupItemsRename(ctx, db.BackupItemsRenameParams{After: after, Before: before}),
		q.BackupAreasRename(ctx, db.BackupAreasRenameParams{After: after, Before: before}),
		q.BackupPlansRename(ctx, db.BackupPlansRenameParams{After: after, Before: before}),
		q.ServerJobsRename(ctx, db.ServerJobsRenameParams{After: "shared:" + to, Before: "shared:" + from}),
	)
}

func notOne(n int64) error {
	if n != 1 {
		return machines.ErrNotFound
	}
	return nil
}
