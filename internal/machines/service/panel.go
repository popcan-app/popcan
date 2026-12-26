package service

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/link"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const lineCheck = "line"

func (s *Service) one(ctx context.Context, id string) (db.Machine, error) {
	if _, err := s.up(ctx); err != nil {
		return db.Machine{}, err
	}
	row, err := s.o.Store.Q.MachineGet(ctx, id)
	return row, missing(err)
}

// other is a machine that is not this one.
func (s *Service) other(ctx context.Context, id string) (db.Machine, *far, error) {
	row, err := s.one(ctx, id)
	if err != nil {
		return db.Machine{}, nil, err
	}
	if row.ID == s.me().id {
		return db.Machine{}, nil, machines.ErrMain
	}
	f, err := s.farOf(row)
	return row, f, err
}

// here is what this machine says of itself.
func (s *Service) hereSaid(ctx context.Context, now bool) said {
	s.mu.Lock()
	was := s.mine
	s.mu.Unlock()
	at := s.o.Now()
	if !now && at.Unix()-was.CheckedAt < int64(hereEvery/time.Second) {
		return was
	}
	got := said{Facts: s.o.Facts(ctx), CheckedAt: at.Unix()}
	s.mu.Lock()
	s.mine = got
	s.mu.Unlock()
	return got
}

func (s *Service) atHome(machine string) bool { return machine == "" || machine == s.me().id }

func (s *Service) hasPhone(id string) bool {
	at := s.where().Machine
	return at == id || at == "" && s.atHome(id)
}

func tight(r machines.Room) []string {
	out := []string{}
	if r.Memory > 0 && r.MemoryFree < r.Memory/10 {
		out = append(out, "memory")
	}
	if r.Disk > 0 && r.DiskFree < r.Disk/10 {
		out = append(out, "disk")
	}
	return out
}

func (s *Service) server(ctx context.Context, row db.Machine) (machines.Server, error) {
	d, err := s.detail(ctx, row)
	return d.Server, err
}

func (s *Service) detail(ctx context.Context, row db.Machine) (machines.ServerDetail, error) {
	v := machines.Server{
		ID: row.ID, Name: row.Name, State: machines.Works, SeenAt: row.SeenAt, JoinedAt: row.JoinedAt, From: row.JoinedFrom,
		Phone: s.hasPhone(row.ID) && s.made(ctx), Exit: row.ExitOn != 0, Apps: []machines.App{},
	}
	var what said
	line := machines.Check{ID: lineCheck, Status: "ok"}
	if row.ID == s.me().id {
		what = s.hereSaid(ctx, false)
		v.Main, v.Way, v.SeenAt = true, machines.WayHere, s.o.Now().Unix()
	} else {
		f, err := s.farOf(row)
		if err != nil {
			return machines.ServerDetail{}, err
		}
		st, away := s.heard(row.ID)
		f.mu.Lock()
		what = f.said
		outdated, updating := f.outdated, !f.updating.IsZero()
		f.mu.Unlock()
		v.SeenAt = f.since(row).Unix()
		switch v.Way = machines.WayNone; {
		case away:
			line.Status = "fail"
		case st.Way == link.UDP:
			v.Way = machines.WayDirect
		case st.Way == link.Web:
			v.Way, line.Status = machines.WayPanel, "warn"
		}
		if away {
			v.Since = v.SeenAt
		}
		switch {
		case row.State == leaving:
			v.State = machines.Leaving
		case updating:
			v.State = machines.Updating
		case away:
			v.State = machines.Away
		case outdated:
			v.State = machines.Outdated
		}
	}
	v.Version, v.Arch, v.CPUs = what.Facts.Version, what.Facts.Arch, what.Facts.CPUs
	v.Room = machines.Room{Memory: what.Facts.Memory, MemoryFree: what.Facts.MemoryFree, Disk: what.Facts.Disk, DiskFree: what.Facts.DiskFree}
	v.Tight = tight(v.Room)
	uses, err := s.usedBy(ctx, row.ID)
	if err != nil {
		return machines.ServerDetail{}, err
	}
	for _, u := range uses {
		if u.Kind == machines.UseApp {
			v.Apps = append(v.Apps, machines.App{ID: u.ID, Title: u.Title})
		}
	}
	d := machines.ServerDetail{Server: v, CheckedAt: what.CheckedAt, Checks: []machines.Check{line}, Speed: what.Speed, Problems: machines.Fit(what.Facts, v.State, what.Speed, v.Phone)}
	for _, c := range what.Facts.Checks {
		d.Checks = append(d.Checks, machines.Check{ID: c.ID, Status: c.Status, Detail: c.Detail})
	}
	return d, nil
}

func (s *Service) made(ctx context.Context) bool {
	d, err := s.o.Store.Q.GetDevice(ctx, s.o.Phone)
	return err == nil && d.DataID != ""
}

func (s *Service) List(ctx context.Context) ([]machines.Server, error) {
	rows, err := s.rows(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]machines.Server, 0, len(rows))
	for _, r := range rows {
		v, err := s.server(ctx, r)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// rows has this machine first.
func (s *Service) rows(ctx context.Context) ([]db.Machine, error) {
	if _, err := s.up(ctx); err != nil {
		return nil, err
	}
	rows, err := s.o.Store.Q.MachineList(ctx)
	me := s.me().id
	slices.SortStableFunc(rows, func(a, b db.Machine) int {
		switch {
		case a.ID == me:
			return -1
		case b.ID == me:
			return 1
		}
		return 0
	})
	return rows, err
}

func (s *Service) Get(ctx context.Context, id string) (machines.ServerDetail, error) {
	row, err := s.one(ctx, id)
	if err != nil {
		return machines.ServerDetail{}, err
	}
	return s.detail(ctx, row)
}

func (s *Service) Uses(ctx context.Context, id string) ([]machines.Use, error) {
	row, err := s.one(ctx, id)
	if err != nil {
		return nil, err
	}
	out, err := s.usedBy(ctx, row.ID)
	for i, u := range out {
		if u.Kind == machines.UseKept && u.ID == phoneThing {
			out[i].Copies = s.copiesAt(ctx, row.ID)
		}
	}
	return out, err
}

func (s *Service) usedBy(ctx context.Context, id string) ([]machines.Use, error) {
	out := []machines.Use{}
	if s.hasPhone(id) && s.made(ctx) {
		out = append(out, machines.Use{Kind: machines.UsePhone, ID: s.o.Phone})
	}
	kept, err := s.o.Store.Q.WaysBackAt(ctx, s.keyOf(id))
	if err != nil {
		return nil, err
	}
	for _, w := range kept {
		out = append(out, machines.Use{Kind: machines.UseKept, ID: strings.TrimPrefix(w.Thing, "app:")})
	}
	out = append(out, s.leftAt(id)...)
	for _, u := range s.users {
		more, err := u.Uses(ctx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, more...)
	}
	return out, nil
}

// copiesAt is -1 while they cannot be counted.
func (s *Service) copiesAt(ctx context.Context, id string) int {
	if _, away := s.heard(id); away && s.keyOf(id) != "" {
		return -1
	}
	p, free, err := s.PhoneAt(ctx, s.keyOf(id), 0)
	if err != nil {
		return -1
	}
	defer func() { _ = free() }()
	list, err := p.ListSnapshots(ctx, s.o.Phone)
	if errors.Is(err, devices.ErrNotFound) {
		return 0
	}
	if err != nil {
		return -1
	}
	return len(list)
}

func (s *Service) Rename(ctx context.Context, id, name string) (machines.Server, error) {
	name = strings.TrimSpace(name)
	if name == "" || !textcap.Valid(name, machines.MaxName) || textcap.Line(name, machines.MaxName) != name {
		return machines.Server{}, machines.ErrName
	}
	if _, err := s.one(ctx, id); err != nil {
		return machines.Server{}, err
	}
	if _, err := s.o.Store.Q.MachineRename(ctx, db.MachineRenameParams{Name: name, ID: id}); err != nil {
		return machines.Server{}, err
	}
	s.lines.fire()
	return s.again(ctx, id)
}

func (s *Service) again(ctx context.Context, id string) (machines.Server, error) {
	d, err := s.Get(ctx, id)
	return d.Server, err
}

func (s *Service) SetExit(ctx context.Context, id string, on bool) (machines.Server, error) {
	if _, err := s.one(ctx, id); err != nil {
		return machines.Server{}, err
	}
	to := int64(0)
	if on {
		to = 1
		if s.o.Room != nil {
			if err := s.exitFits(ctx, id); err != nil {
				return machines.Server{}, err
			}
		}
	}
	n, err := s.o.Store.Q.MachineExitSet(ctx, db.MachineExitSetParams{ExitOn: to, ID: id})
	if err != nil {
		return machines.Server{}, err
	}
	if n == 0 {
		return machines.Server{}, machines.ErrState
	}
	s.lines.fire()
	return s.again(ctx, id)
}

func (s *Service) exitFits(ctx context.Context, id string) error {
	row, err := s.one(ctx, id)
	if err != nil || row.ExitOn != 0 {
		return err
	}
	left, err := s.o.Room(ctx)
	if err == nil && left <= 0 {
		err = machines.ErrExits
	}
	return err
}

func (s *Service) Check(ctx context.Context, id string) (machines.ServerDetail, error) {
	row, f, err := s.other(ctx, id)
	if errors.Is(err, machines.ErrMain) {
		s.hereSaid(ctx, true)
		return s.Get(ctx, id)
	}
	if err != nil {
		return machines.ServerDetail{}, err
	}
	if _, away := s.heard(row.ID); away {
		return machines.ServerDetail{}, wire.ErrAway
	}
	if err := s.ask(ctx, f, true); err != nil && !errors.Is(err, wire.ErrProtocol) {
		return machines.ServerDetail{}, err
	}
	return s.Get(ctx, id)
}

func (s *Service) Update(ctx context.Context, id string) (machines.Server, error) {
	row, f, err := s.other(ctx, id)
	if err != nil {
		return machines.Server{}, err
	}
	if row.State == leaving || s.newer.Load() {
		return machines.Server{}, machines.ErrState
	}
	if err := s.mayOrder(); err != nil {
		return machines.Server{}, err
	}
	if _, away := s.heard(id); away {
		return machines.Server{}, wire.ErrAway
	}
	if err := s.upgrade(ctx, f); err != nil {
		return machines.Server{}, err
	}
	return s.again(ctx, id)
}

func (s *Service) Remove(ctx context.Context, id string, lost bool) (machines.Server, error) {
	row, f, err := s.other(ctx, id)
	if err != nil {
		return machines.Server{}, err
	}
	v, err := s.server(ctx, row)
	if err != nil {
		return machines.Server{}, err
	}
	if lost {
		if err := s.moving(ctx, id); err != nil {
			return machines.Server{}, err
		}
		if err := s.takeOut(ctx, id); err != nil {
			return machines.Server{}, err
		}
		v.State = machines.Leaving
		return v, nil
	}
	if row.State == leaving {
		return v, nil
	}
	if err := s.mayLeave(id); err != nil {
		return machines.Server{}, err
	}
	// Whoever makes a phone there right now has it there in a moment.
	if !s.making.TryLock() {
		return machines.Server{}, machines.ErrState
	}
	defer s.making.Unlock()
	uses, err := s.usedBy(ctx, id)
	if err != nil {
		return machines.Server{}, err
	}
	if slices.ContainsFunc(uses, func(u machines.Use) bool { return u.Kind == machines.UsePhone || u.Kind == machines.UseApp }) {
		return machines.Server{}, machines.ErrUsed
	}
	if _, away := s.heard(id); away {
		return machines.Server{}, wire.ErrAway
	}
	if err := s.dropOldPhone(ctx, id); err != nil {
		return machines.Server{}, err
	}
	// Also when the phone is placed elsewhere: an older backup of this server knows nothing of one that runs there.
	if there, err := s.phoneOn(ctx, f.phone); err != nil || there {
		return machines.Server{}, errors.Join(err, usedIf(there))
	}
	err = s.o.Store.Tx(ctx, func(q *db.Queries) error {
		if _, err := q.PhoneLost(ctx, id); err != nil {
			return err
		}
		n, err := q.MachineLeave(ctx, id)
		if err == nil && n == 0 {
			if _, err := q.MachineGet(ctx, id); err != nil {
				return missing(err)
			}
			return machines.ErrUsed
		}
		return err
	})
	if err != nil {
		return machines.Server{}, err
	}
	if err := s.readPlace(ctx); err != nil {
		return machines.Server{}, err
	}
	s.Kick()
	v.State, v.Phone, v.Exit = machines.Leaving, false, false
	return v, nil
}

func usedIf(there bool) error {
	if there {
		return machines.ErrUsed
	}
	return nil
}

// phoneThere asks the machine itself: the row knows of a phone only after it was made.
func (s *Service) phoneThere(ctx context.Context) (bool, error) {
	at, err := s.Place(ctx)
	if err != nil {
		return false, err
	}
	return s.phoneOn(ctx, at.Phone)
}

func (s *Service) phoneOn(ctx context.Context, p devices.Provider) (bool, error) {
	_, err := devices.Fill(p).DataID(ctx, s.o.Phone)
	if errors.Is(err, devices.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

func (s *Service) Phone(ctx context.Context) (machines.PhonePlace, error) {
	rows, err := s.rows(ctx)
	if err != nil {
		return machines.PhonePlace{}, err
	}
	at := s.where().Machine
	made := s.made(ctx)
	if at == "" || !slices.ContainsFunc(rows, func(r db.Machine) bool { return r.ID == at }) {
		// A phone on a machine that was removed is gone.
		made = made && at == ""
		at = s.me().id
	}
	out := machines.PhonePlace{Machine: at, Made: made, Places: []machines.Place{}}
	for _, r := range rows {
		d, err := s.detail(ctx, r)
		if err != nil {
			return machines.PhonePlace{}, err
		}
		out.Places = append(out.Places, machines.Place{Machine: r.ID, Name: r.Name, Main: d.Main, Problems: d.Problems})
	}
	return out, nil
}

// DeletePhone leaves the place as it is: a new phone is made there, or where the owner says then.
func (s *Service) DeletePhone(ctx context.Context) (machines.PhonePlace, error) {
	if s.o.DeletePhone == nil {
		return machines.PhonePlace{}, machines.ErrState
	}
	if s.Held(ctx, kindPhone, s.o.Phone) {
		return machines.PhonePlace{}, machines.ErrTaking
	}
	if err := s.moving(ctx, ""); err != nil {
		return machines.PhonePlace{}, err
	}
	if at := s.where().Machine; at != "" {
		if _, away := s.heard(at); away {
			return machines.PhonePlace{}, wire.ErrAway
		}
		if s.outdated(at) {
			return machines.PhonePlace{}, wire.ErrProtocol
		}
	}
	if err := s.o.DeletePhone(ctx); err != nil {
		return machines.PhonePlace{}, err
	}
	return s.Phone(ctx)
}

func (s *Service) outdated(id string) bool {
	s.mu.Lock()
	f := s.far[id]
	s.mu.Unlock()
	if f == nil {
		return false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.outdated
}

func (s *Service) PlacePhone(ctx context.Context, id string) (machines.PhonePlace, error) {
	d, err := s.Get(ctx, id)
	if err != nil {
		return machines.PhonePlace{}, err
	}
	if s.hasPhone(id) {
		return s.Phone(ctx)
	}
	if s.Held(ctx, kindPhone, s.o.Phone) {
		return machines.PhonePlace{}, machines.ErrTaking
	}
	to := id
	if d.Main {
		to = ""
	}
	if err := s.moving(ctx, ""); err != nil {
		return machines.PhonePlace{}, err
	}
	place, err := s.Phone(ctx)
	if err != nil {
		return machines.PhonePlace{}, err
	}
	if place.Made {
		return machines.PhonePlace{}, machines.ErrPhone
	}
	if err := s.inTheWay(ctx, to); err != nil {
		return machines.PhonePlace{}, err
	}
	if slices.ContainsFunc(d.Problems, func(p machines.Problem) bool { return p.Hard }) {
		return machines.PhonePlace{}, machines.ErrFit
	}
	if !s.making.TryLock() {
		return machines.PhonePlace{}, machines.ErrPhone
	}
	defer s.making.Unlock()
	there, err := s.phoneThere(ctx)
	if err != nil {
		return machines.PhonePlace{}, err
	}
	if there {
		return machines.PhonePlace{}, machines.ErrPhone
	}
	err = s.o.Store.Tx(ctx, func(q *db.Queries) error {
		if to != "" {
			// It may have begun to leave since.
			if row, err := q.MachineGet(ctx, to); err != nil || row.State == leaving {
				return errors.Join(missing(err), machines.ErrState)
			}
			if err := q.PhoneFillsForget(ctx, to); err != nil {
				return err
			}
		}
		n, err := q.PhonePlace(ctx, db.PhonePlaceParams{Machine: to, ID: s.o.Phone})
		if err == nil && n == 0 {
			return machines.ErrPhone
		}
		return err
	})
	if err == nil {
		err = s.o.Store.Flush()
	}
	if err != nil {
		return machines.PhonePlace{}, err
	}
	if err := s.readPlace(ctx); err != nil {
		return machines.PhonePlace{}, err
	}
	return s.Phone(ctx)
}
