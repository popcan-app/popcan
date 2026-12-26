// Package role is what a machine with a server of Popcan is: the main one, or one that must give no orders.
package role

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/machines/wire"
)

// File lies beside the term, in no backup. Without it the server is the main one.
const File = "role.json"

const maxFile = 64 << 10

type State string

const (
	Main State = ""
	// Waits is a machine that helps and has the ports of a server, so that it can become the main one.
	Waits State = "waits"
	// Frozen gave its last order and stands still for the last copy. It may still become Main again by itself.
	Frozen State = "frozen"
	// Given is the switch: this machine gave the role away and tells the other one until that answers.
	Given State = "given"
	// Begun has the role and puts the data that came in its place.
	Begun State = "begun"
	// Helps was the main one and serves the new one. Its own data still lies here until it is cleared.
	Helps State = "helps"
	// Replaced heard with a proof that another server took over after a loss.
	Replaced State = "replaced"
)

var (
	ErrBroken = errors.New("machines: what this machine is cannot be read, so it gives no orders")
	ErrNext   = errors.New("machines: a machine cannot become this from what it is")
)

type Role struct {
	State State  `json:"state"`
	Job   string `json:"job,omitempty"`
	Since int64  `json:"since"`
	// Term is the one of the machine that has the role now: the new one here from Given on.
	Term wire.Term `json:"term"`
	// To is the machine that gets or has the role, Name and Panel are for the page that stands here meanwhile.
	To    string `json:"to,omitempty"`
	Name  string `json:"name,omitempty"`
	Panel string `json:"panel,omitempty"`
	// Code says why a machine that was to be the main one waits again.
	Code string `json:"code,omitempty"`
}

// next has every change there is. One with owner needs the owner's word.
var next = map[State][]struct {
	to    State
	owner bool
}{
	Main: {{Frozen, false}, {Replaced, false}, {Waits, false}},
	// A machine that waits may still have its data of an earlier time as the main one, when a way back failed.
	Waits:  {{Begun, false}, {Waits, false}, {Main, true}},
	Frozen: {{Main, false}, {Given, false}},
	// From Given to Main only when the other machine was never asked to begin, or answered wire.MainDrop: it never begins
	// this job then.
	Given: {{Helps, false}, {Main, false}},
	Begun: {{Main, false}, {Waits, false}},
	Helps: {{Main, true}, {Waits, false}},
	// A server that another one took over from may join that one, once its own data lies aside.
	Replaced: {{Main, true}, {Waits, true}},
}

// Next says whether a machine may go from one state to another. owner is the owner's word that the other server is off.
func Next(from, to State, owner bool) error {
	for _, n := range next[from] {
		if n.to == to && (owner || !n.owner) {
			return nil
		}
	}
	return ErrNext
}

// Orders says that this machine may order others and run what only the main one runs.
func (r Role) Orders() bool { return r.State == Main }

// MayBegin is for a machine that is ordered to be the main one. A Code is there after a try that failed and after the job was
// dropped; the machine that gave the role away may have taken it back then.
func (r Role) MayBegin(job string) bool {
	return r.State == Waits && job != "" && r.Job == job && r.Code == ""
}

func (r Role) Check() error {
	if _, ok := next[r.State]; !ok || r.Since < 0 {
		return ErrBroken
	}
	if slices.Contains([]State{Given, Begun, Helps, Replaced}, r.State) && r.Term.Check() != nil {
		return ErrBroken
	}
	return nil
}

// Read is ErrBroken for a file that says nothing clear. Whoever reads it must then not be the main one.
func Read(dir string) (Role, error) {
	f, err := os.Open(filepath.Join(dir, File))
	if errors.Is(err, os.ErrNotExist) {
		return Role{}, nil
	}
	if err != nil {
		return Role{}, err
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, maxFile))
	if err != nil {
		return Role{}, err
	}
	var r Role
	if json.Unmarshal(b, &r) != nil || r.State == Main || r.Check() != nil {
		return Role{}, ErrBroken
	}
	return r, nil
}

// Change is on the disk when it returns without an error, whole or not at all.
func Change(dir string, to Role, owner bool, now time.Time) error {
	was, err := Read(dir)
	if err != nil {
		return err
	}
	if err := Next(was.State, to.State, owner); err != nil {
		return err
	}
	to.Since = now.Unix()
	if err := to.Check(); err != nil {
		return err
	}
	if to.State == Main {
		if err := os.Remove(filepath.Join(dir, File)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return Settle(dir)
	}
	b, err := json.Marshal(to)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	t, err := os.CreateTemp(dir, File+".*.tmp")
	if err != nil {
		return err
	}
	_, err = t.Write(b)
	if err = errors.Join(err, t.Sync(), t.Close()); err == nil {
		err = os.Rename(t.Name(), filepath.Join(dir, File))
	}
	if err != nil {
		_ = os.Remove(t.Name())
		return err
	}
	return Settle(dir)
}

// Settle brings to the disk what Change wrote, when nobody knows whether it did: a name may be there and not on the disk yet.
func Settle(dir string) error {
	d, err := os.Open(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}
