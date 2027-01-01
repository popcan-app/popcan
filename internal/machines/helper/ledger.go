package helper

import (
	"context"
	"errors"
	"os"
	"slices"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

// maxRunning orders about apps may be under way at once, and as many others: downloads of apps must not hold back the phone.
const maxRunning = 16

type entry struct {
	Order  wire.Order  `json:"order"`
	Report wire.Report `json:"report"`

	// copy is the copy of the phone the order is about.
	copy string
	stop context.CancelFunc
	done chan struct{}
}

// ledger is guarded by the lock of its Helper.
type ledger struct {
	files   files
	entries []*entry
}

func cutReport(id string) wire.Report {
	return wire.Report{ID: id, State: wire.Cut, Answer: wire.Say(nil, wire.ErrUnknown)}
}

// load reads the orders of before. One that was open then is cut now.
func (l *ledger) load() error {
	err := l.files.read(ordersFile, &l.entries)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	l.entries = slices.DeleteFunc(l.entries, func(e *entry) bool { return e == nil })
	open := false
	for _, e := range l.entries {
		e.done = make(chan struct{})
		close(e.done)
		if e.Report.State == wire.Running {
			e.Report, open = cutReport(e.Order.ID), true
		}
	}
	if !open {
		return nil
	}
	return l.save()
}

func (l *ledger) save() error {
	kept := slices.Clone(l.entries)
	for i, e := range kept {
		if e.Order.Kind == wire.AppDo && e.Report.State == wire.Done && e.Report.Answer.Refusal == nil {
			// What a program printed may be a secret of its app.
			kept[i] = &entry{Order: e.Order, Report: cutReport(e.Order.ID)}
		}
	}
	return l.files.write(ordersFile, kept)
}

func (l *ledger) find(id string) *entry {
	for _, e := range l.entries {
		if e.Order.ID == id {
			return e
		}
	}
	return nil
}

func (l *ledger) running() []*entry {
	var out []*entry
	for _, e := range l.entries {
		if e.Report.State == wire.Running {
			out = append(out, e)
		}
	}
	return out
}

// beside is how many orders are under way on the side of this kind, that of the apps or the other one.
func (l *ledger) beside(k wire.Kind) int {
	n := 0
	for _, e := range l.running() {
		if e.Order.Kind.App() == k.App() {
			n++
		}
	}
	return n
}

// begin has the order on the disk when it returns without an error; else it was never here.
func (l *ledger) begin(o wire.Order, stop context.CancelFunc, about string) (*entry, error) {
	was := l.entries
	e := &entry{Order: o.Kept(), Report: wire.Report{ID: o.ID, State: wire.Running}, copy: about, stop: stop, done: make(chan struct{})}
	kept := append(slices.Clone(was), e)
	for i := 0; i < len(kept) && len(kept) > wire.MaxOrders; {
		if kept[i].Report.State == wire.Running {
			i++
			continue
		}
		kept = slices.Delete(kept, i, i+1)
	}
	l.entries = kept
	if err := l.save(); err != nil {
		l.entries = was
		return nil, err
	}
	return e, nil
}

func (l *ledger) end(e *entry, r wire.Report) error {
	e.Report = r
	close(e.done)
	return l.save()
}

func (l *ledger) left() bool {
	return slices.ContainsFunc(l.entries, func(e *entry) bool {
		return e.Order.Kind == wire.MachineLeave && e.Report.State == wire.Done && e.Report.Answer.Refusal == nil
	})
}

func (e *entry) said(f devices.Fetched) { e.Report.Progress = &f }
