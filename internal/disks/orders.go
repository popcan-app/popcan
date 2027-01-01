package disks

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	maxOrders = 200

	actorOwner  = "owner"
	actorPopcan = "popcan"
)

func dbOrdersOf(id string) db.DiskOrdersOfParams {
	return db.DiskOrdersOfParams{Disk: id, Limit: maxOrders}
}

func checkedLately(all []db.DiskOrder, now time.Time) bool {
	return slices.ContainsFunc(all, func(o db.DiskOrder) bool {
		return o.Word == string(wire.DiskCheck) && now.Sub(time.Unix(o.At, 0)) < checkAgain
	})
}

func orderOf(r db.DiskOrder) DiskOrder {
	o := DiskOrder{Number: r.Number, Machine: r.Machine, Do: r.Word, Disk: r.Disk, Name: r.Name, At: r.At, Code: r.Code, EndedAt: r.EndedAt}
	var d DiskDrive
	if r.Drive != "{}" && json.Unmarshal([]byte(r.Drive), &d) == nil {
		o.Drive = &d
	}
	return o
}

// Orders are the last ones, the newest first; disk is empty for all.
func (s *Service) Orders(ctx context.Context, disk string) ([]DiskOrder, error) {
	if _, err := s.state(ctx); err != nil {
		return nil, err
	}
	rows, err := s.o.Store.Q.DiskOrders(ctx, maxOrders)
	if disk != "" {
		rows, err = s.o.Store.Q.DiskOrdersOf(ctx, dbOrdersOf(disk))
	}
	if err != nil {
		return nil, err
	}
	out := []DiskOrder{}
	for _, r := range rows {
		out = append(out, orderOf(r))
	}
	return out, nil
}

// asked is one order as it is written down. may says what speaks against it, by what root says at that moment.
type asked struct {
	machine string
	wish    wire.DiskWish
	actor   string
	name    string
	usedFor string
	drive   *DiskDrive
	may     func(st *state, m Machine, a *asked) error
}

// ready is the machine while it can take an order.
func (s *Service) ready(ctx context.Context, st *state, id string) (Machine, error) {
	m, ok := st.machine(id)
	switch {
	case !ok:
		return m, ErrNoMachine
	case m.Away:
		return m, ErrAway
	case m.Disks == nil:
		return m, ErrNoRoot
	case m.Disks.Number > 0 && m.Disks.Ended == "":
		return m, ErrDoing
	}
	orders, err := s.o.Store.Q.DiskOrdersOpen(ctx)
	if err != nil {
		return m, err
	}
	if slices.ContainsFunc(orders, func(o db.DiskOrder) bool { return o.Machine == keyOf(m) }) {
		return m, ErrDoing
	}
	return m, nil
}

func (s *Service) order(ctx context.Context, a asked) (DiskOrder, error) {
	m, row, err := s.write(ctx, &a)
	if err != nil {
		return DiskOrder{}, err
	}
	if s.o.Audit != nil {
		target := a.wish.Disk
		if target == "" {
			target = a.name
		}
		s.o.Audit(ctx, a.actor, "disks."+string(a.wish.Do), target)
	}
	s.o.Log.Info("root of a machine got an order about its disks", "order", string(a.wish.Do), "number", a.wish.Number, "disk", a.wish.Disk, "machine", m.ID, "by", a.actor)
	if m.Main {
		err = s.o.TellHere(a.wish)
	} else {
		err = s.o.Tell(ctx, m.ID, a.wish)
	}
	// Another machine that did not answer may have heard it all the same. Then its report or the clock ends the order.
	if err == nil || !m.Main && !errors.Is(err, wire.ErrAway) {
		if err != nil {
			s.o.Log.Warn("nobody knows whether a machine got its order", "machine", m.ID, "err", err)
		}
		return orderOf(row), nil
	}
	ended := db.DiskOrderEndParams{Code: CodeLost, EndedAt: max(s.o.Now().Unix(), row.At), Number: row.Number}
	_, err2 := s.o.Store.Q.DiskOrderEnd(context.WithoutCancel(ctx), ended)
	if errors.Is(err, wire.ErrAway) {
		return DiskOrder{}, errors.Join(ErrAway, err2)
	}
	return DiskOrder{}, errors.Join(err, err2)
}

// write puts an order down before root hears it, so that none is done that nobody knows of.
func (s *Service) write(ctx context.Context, a *asked) (m Machine, row db.DiskOrder, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.sync(ctx)
	if err != nil {
		return m, row, err
	}
	if m, err = s.ready(ctx, st, a.machine); err != nil {
		return m, row, err
	}
	if a.may != nil {
		if err := a.may(st, m, a); err != nil {
			return m, row, err
		}
	}
	newest, err := s.o.Store.Q.DiskOrders(ctx, 1)
	if err != nil {
		return m, row, err
	}
	now := s.o.Now()
	a.wish.Number = max(now.UnixMilli(), m.Disks.Number+1)
	if len(newest) > 0 {
		a.wish.Number = max(a.wish.Number, newest[0].Number+1)
	}
	if err := a.wish.Check(); err != nil {
		return m, row, err
	}
	drive := []byte("{}")
	if a.drive != nil {
		if drive, err = json.Marshal(a.drive); err != nil {
			return m, row, err
		}
	}
	row = db.DiskOrder{
		Number: a.wish.Number, Machine: keyOf(m), Word: string(a.wish.Do), Disk: a.wish.Disk, Drive: string(drive), Name: a.name, UsedFor: a.usedFor, Actor: a.actor, At: max(now.Unix(), 1),
	}
	return m, row, s.o.Store.Q.DiskOrderPut(ctx, db.DiskOrderPutParams{
		Number: row.Number, Machine: row.Machine, Word: row.Word, Disk: row.Disk, Drive: row.Drive, Name: row.Name, UsedFor: row.UsedFor, Actor: row.Actor, At: row.At,
	})
}

func (s *Service) Look(ctx context.Context, machine string) (DiskOrder, error) {
	return s.order(ctx, asked{machine: machine, actor: actorOwner, wish: wire.DiskWish{Do: wire.DiskLook}})
}

func cleanName(name string) (string, error) {
	if name = textcap.Line(name, maxName); name == "" {
		return "", ErrName
	}
	return name, nil
}

func (s *Service) Set(ctx context.Context, id string, c DiskChange) error {
	name, err := cleanName(c.Name)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.o.Store.Tx(ctx, func(q *db.Queries) error {
		rows, err := q.Disks(ctx)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(rows, func(r db.Disk) bool { return r.ID == id })
		if i < 0 {
			return ErrNotFound
		}
		if named(rows, rows[i].Machine, id, name) {
			return ErrName
		}
		comes := int64(0)
		if c.Comes {
			comes = 1
		}
		_, err = q.DiskSet(ctx, db.DiskSetParams{Name: name, UsedFor: c.UsedFor, Comes: comes, ID: id})
		return err
	})
}

// known is a disk of the owner and the machine it is on.
func (s *Service) known(ctx context.Context, id string) (*state, *disk, error) {
	st, err := s.state(ctx)
	if err != nil {
		return nil, nil, err
	}
	d := st.disk(id)
	if d == nil {
		return nil, nil, ErrNotFound
	}
	return st, d, nil
}

func working(m Machine, id string) bool {
	return slices.ContainsFunc(m.Disks.Works, func(w wire.DiskWork) bool { return w.Disk == id })
}

func (s *Service) CheckDisk(ctx context.Context, id string) (DiskOrder, error) {
	return s.check(ctx, id, actorOwner)
}

func (s *Service) check(ctx context.Context, id, actor string) (DiskOrder, error) {
	_, d, err := s.known(ctx, id)
	if err != nil {
		return DiskOrder{}, err
	}
	return s.order(ctx, asked{
		machine: d.Machine, actor: actor, name: d.Name, wish: wire.DiskWish{Do: wire.DiskCheck, Disk: id},
		may: func(st *state, m Machine, _ *asked) error {
			switch d := st.disk(id); {
			case d == nil:
				return ErrNotFound
			case d.State != string(wire.DiskHere):
				return ErrNotReady
			case working(m, id):
				return ErrWorking
			}
			return nil
		},
	})
}

func (s *Service) Use(ctx context.Context, id string, in DiskUseInput) (DiskOrder, error) {
	return s.order(ctx, asked{
		machine: in.Machine, actor: actorOwner, name: in.Name, usedFor: in.UsedFor, wish: wire.DiskWish{Do: wire.DiskUse, Disk: id, Expect: in.Accept},
		may: func(st *state, m Machine, a *asked) error {
			d, drives := st.disk(id), drivesOf(m.Disks, id)
			if d == nil && len(drives) == 0 {
				return ErrNotFound
			}
			if len(drives) > 1 {
				return ErrDouble
			}
			if d != nil && d.Machine != keyOf(m) {
				if other, there := st.machine(d.Machine); there && open(wire.DiskState(d.State)) && !other.Away {
					return ErrUsed
				}
			}
			if len(drives) == 1 {
				a.drive = seen(st.drive(drives[0]))
			}
			if a.name == "" {
				if d != nil {
					a.name = d.Name
				}
				return nil
			}
			return s.nameFor(ctx, m, id, a)
		},
	})
}

func (s *Service) nameFor(ctx context.Context, m Machine, except string, a *asked) error {
	name, err := cleanName(a.name)
	if err != nil {
		return err
	}
	rows, err := s.o.Store.Q.Disks(ctx)
	if err != nil {
		return err
	}
	if named(rows, keyOf(m), except, name) {
		return ErrName
	}
	a.name = name
	return nil
}

// seen is what stays in the record of a drive, with the print by which the panel finds the order that is about it.
func seen(d DiskDrive) *DiskDrive {
	d.Advice = nil
	return &d
}

func (s *Service) Close(ctx context.Context, id string, anyway bool) (DiskOrder, error) {
	_, d, err := s.known(ctx, id)
	if err != nil {
		return DiskOrder{}, err
	}
	things, err := s.usedBy(ctx, d)
	if err != nil {
		return DiskOrder{}, err
	}
	if len(things) > 0 && !anyway {
		return DiskOrder{}, ErrUsedBy
	}
	return s.order(ctx, asked{
		machine: d.Machine, actor: actorOwner, name: d.Name, wish: wire.DiskWish{Do: wire.DiskClose, Disk: id},
		may: func(_ *state, m Machine, _ *asked) error {
			if working(m, id) {
				return ErrWorking
			}
			return nil
		},
	})
}

func (s *Service) Forget(ctx context.Context, id string) (DiskOrder, error) {
	st, d, err := s.known(ctx, id)
	if err != nil {
		return DiskOrder{}, err
	}
	m, there := st.machine(d.Machine)
	if there && (m.Away || m.Disks == nil || entryOf(m.Disks, id) != nil) {
		return s.order(ctx, asked{
			machine: d.Machine, actor: actorOwner, name: d.Name, wish: wire.DiskWish{Do: wire.DiskForget, Disk: id},
			may: func(st *state, _ Machine, _ *asked) error {
				if d := st.disk(id); d != nil && open(wire.DiskState(d.State)) {
					return ErrUsed
				}
				return nil
			},
		})
	}
	return s.drop(ctx, d)
}

// drop takes a disk off the list that root does not have on its own.
func (s *Service) drop(ctx context.Context, d *disk) (DiskOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.o.Now()
	row := db.DiskOrderPutParams{Number: now.UnixMilli(), Machine: d.Machine, Word: string(wire.DiskForget), Disk: d.ID, Drive: "{}", Name: d.Name, Actor: actorOwner, At: max(now.Unix(), 1)}
	err := s.o.Store.Tx(ctx, func(q *db.Queries) error {
		newest, err := q.DiskOrders(ctx, 1)
		if err != nil {
			return err
		}
		if len(newest) > 0 {
			row.Number = max(row.Number, newest[0].Number+1)
		}
		_, err1 := q.DiskDelete(ctx, d.ID)
		err2 := q.DiskOrderPut(ctx, row)
		_, err3 := q.DiskOrderEnd(ctx, db.DiskOrderEndParams{Code: "ok", EndedAt: row.At, Number: row.Number})
		return errors.Join(err1, err2, err3)
	})
	if err != nil {
		return DiskOrder{}, err
	}
	s.forgetLying()
	return DiskOrder{Number: row.Number, Machine: row.Machine, Do: row.Word, Disk: row.Disk, Name: row.Name, At: row.At, Code: "ok", EndedAt: row.At}, nil
}

func driveBy(d *wire.Disks, seen string) (wire.Drive, bool) {
	i := slices.IndexFunc(d.Drives, func(v wire.Drive) bool { return v.Print == seen })
	if i < 0 {
		return wire.Drive{}, false
	}
	return d.Drives[i], true
}

func (s *Service) OpenGuest(ctx context.Context, in DiskGuestInput) (DiskOrder, error) {
	return s.order(ctx, asked{
		machine: in.Machine, actor: actorOwner, wish: wire.DiskWish{Do: wire.DiskGuests, Print: in.Print},
		may: func(st *state, m Machine, a *asked) error {
			v, ok := driveBy(m.Disks, in.Print)
			if !ok {
				return ErrChanged
			}
			if v.Contents == wire.DriveSystem || v.Contents == wire.DriveOther || slices.ContainsFunc(v.Parts, func(p wire.DrivePart) bool {
				e := entryOf(m.Disks, strings.ToLower(p.ID))
				return e != nil && open(e.State)
			}) {
				return ErrUsed
			}
			a.drive = seen(st.drive(v))
			return nil
		},
	})
}

func (s *Service) CloseGuest(ctx context.Context, machine string) (DiskOrder, error) {
	return s.order(ctx, asked{machine: machine, actor: actorOwner, wish: wire.DiskWish{Do: wire.DiskGuests}})
}

// Erase gives root the order only for the drive the owner saw, as it was then, and after what the owner typed fits it.
func (s *Service) Erase(ctx context.Context, in DiskEraseInput) (DiskOrder, error) {
	return s.order(ctx, asked{
		machine: in.Machine, actor: actorOwner, name: in.Name, usedFor: in.UsedFor, wish: wire.DiskWish{Do: wire.DiskErase, Print: in.Print, Expect: in.Expect},
		may: func(st *state, m Machine, a *asked) error {
			v, ok := driveBy(m.Disks, in.Print)
			if !ok {
				return ErrChanged
			}
			switch st.erase(m.Disks, v).Refused {
			case "":
			case refusedDouble:
				return ErrDouble
			default:
				return ErrUsed
			}
			if (v.Contents == wire.DriveEmpty) != (in.Expect == wire.ExpectEmpty) {
				return ErrChanged
			}
			if v.Contents != wire.DriveEmpty {
				if _, text := confirms(v.Serial, v.Size); !confirmed(in.Typed, text) {
					return ErrTyped
				}
			}
			a.drive = seen(st.drive(v))
			return s.nameFor(ctx, m, "", a)
		},
	})
}

// Erasing says that a disk of the machine is being erased, which a restart would cut off. What cannot be read counts as that.
func (s *Service) Erasing(ctx context.Context, machine string) bool {
	st, err := s.state(ctx)
	if err != nil {
		return true
	}
	m, ok := st.machine(machine)
	if !ok {
		return false
	}
	if d := m.Disks; d != nil && d.Did == wire.DiskErase && d.Ended == "" {
		return true
	}
	orders, err := s.o.Store.Q.DiskOrdersOpen(ctx)
	return err != nil || slices.ContainsFunc(orders, func(o db.DiskOrder) bool { return o.Machine == keyOf(m) && o.Word == string(wire.DiskErase) })
}
