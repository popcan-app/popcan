package service

import (
	"cmp"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/link"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	codeID = "mc_"
	// openCodes is how many codes may wait at once. One more ends the oldest: each time the page is opened anew one is left.
	openCodes = 8
	// addressRests is how long nobody gets the address of a machine that left.
	addressRests = 24 * time.Hour
)

func (s *Service) Changed() <-chan struct{} { return s.lines.wait() }

// desk is the service as the tunnel sees it: Changed means another thing there.
type desk struct{ *Service }

func (d desk) Changed() <-chan struct{} { return d.peers.wait() }

func (s *Service) Hello(ctx context.Context) (wire.Hello, error) {
	if s.line.Load() == nil || !s.o.On(ctx) {
		return wire.Hello{}, wire.ErrClosed
	}
	codes, err := s.o.Store.Q.MachineCodesLive(ctx, s.o.Now().Unix())
	if err != nil {
		return wire.Hello{}, err
	}
	if !slices.ContainsFunc(codes, func(c db.MachineCode) bool { return c.Machine == "" }) {
		return wire.Hello{}, wire.ErrClosed
	}
	return wire.Hello{Protocol: wire.Protocol, Main: s.me().key.Public(), UDP: s.addresses(ctx).UDP}, nil
}

func (s *Service) Peers(ctx context.Context) ([]wire.Peer, error) {
	if !s.o.On(ctx) {
		return nil, nil
	}
	rows, err := s.o.Store.Q.MachineList(ctx)
	if err != nil {
		return nil, err
	}
	codes, err := s.o.Store.Q.MachineCodesLive(ctx, s.o.Now().Unix())
	if err != nil {
		return nil, err
	}
	var out []wire.Peer
	add := func(key, address, machine string, until time.Time) error {
		k, err := wire.ParseKey(key)
		if err != nil {
			return err
		}
		a, err := netip.ParseAddr(address)
		out = append(out, wire.Peer{Key: k, Address: a, Machine: machine, Until: until})
		return err
	}
	for _, r := range rows {
		if r.ID == s.me().id {
			continue
		}
		if err := add(r.PublicKey, r.Address, r.ID, time.Time{}); err != nil {
			return nil, err
		}
	}
	for _, c := range codes {
		if err := add(c.PublicKey, c.Address, "", time.Unix(c.ExpiresAt, 0)); err != nil {
			return nil, err
		}
	}
	slices.SortFunc(out, func(a, b wire.Peer) int { return a.Address.Compare(b.Address) })
	return out, nil
}

func (s *Service) serveJoin(w http.ResponseWriter, r *http.Request) {
	who, _ := link.Caller(r.Context())
	var j wire.Join
	err := wire.Decode(r.Body, wire.MaxMessage, &j)
	var got wire.Joined
	if err == nil {
		got, err = s.Join(r.Context(), who.Key, j)
	}
	if err != nil {
		s.o.Log.Info("a machine did not join", "error", err)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(wire.Say(got, err))
}

func (s *Service) Join(ctx context.Context, by wire.Key, j wire.Join) (wire.Joined, error) {
	if err := j.Check(); err != nil {
		return wire.Joined{}, err
	}
	if j.Protocol != wire.Protocol {
		return wire.Joined{}, wire.ErrProtocol
	}
	l := s.line.Load()
	if l == nil || !s.o.On(ctx) {
		return wire.Joined{}, wire.ErrClosed
	}
	me := s.me()
	if me.term == (wire.Term{}) || s.newer.Load() {
		return wire.Joined{}, wire.ErrClosed
	}
	if j.Key == by || j.Key == me.key.Public() {
		return wire.Joined{}, wire.ErrMessage
	}
	facts, networks := said{Facts: j.Facts, CheckedAt: s.o.Now().Unix()}, ""
	if len(j.Facts.Networks.Guard) > 0 {
		b, err := json.Marshal(j.Facts.Networks)
		if err != nil {
			return wire.Joined{}, err
		}
		networks = string(b)
	}
	facts.Facts.Term, facts.Facts.Networks, facts.Facts.Held = wire.Term{}, wire.Networks{}, nil
	text, err := json.Marshal(facts)
	if err != nil {
		return wire.Joined{}, err
	}
	from := ""
	if a := l.From(by); a.IsValid() {
		from = a.Unmap().String()
	}
	s.join.Lock()
	defer s.join.Unlock()
	var row db.Machine
	fresh, back := false, false
	err = s.o.Store.Tx(ctx, func(q *db.Queries) error {
		now := s.o.Now()
		c, err := q.MachineCodeOfKey(ctx, by.String())
		if errors.Is(err, sql.ErrNoRows) || err == nil && c.ExpiresAt <= now.Unix() {
			return wire.ErrClosed
		}
		if err != nil {
			return err
		}
		known, err := q.MachineOfKey(ctx, j.Key.String())
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if j.Back != "" {
			if row = known; err != nil || known.ID != j.Back || known.State != "joined" || c.Machine != "" && c.Machine != known.ID {
				return wire.ErrClosed
			}
			if c.Machine != "" {
				return nil
			}
			if n, err := q.MachineCodeUse(ctx, db.MachineCodeUseParams{Machine: row.ID, Now: now.Unix(), PublicKey: by.String()}); err != nil || n == 0 {
				return errors.Join(err, wire.ErrClosed)
			}
			back = true
			return nil
		}
		if c.Machine != "" || err == nil {
			if row = known; err != nil || known.State == removed || c.Machine != known.ID {
				return wire.ErrClosed
			}
			return nil
		}
		rows, err := q.MachineList(ctx)
		if err != nil {
			return err
		}
		if len(rows) >= wire.MaxMachines {
			return wire.ErrFull
		}
		taken, err := q.MachineAddressesTaken(ctx, now.Add(-addressRests).Unix())
		if err != nil {
			return err
		}
		at, err := freeAddress(taken)
		if err != nil {
			return err
		}
		fresh = true
		row = db.Machine{ID: ids.New(wire.MachineID), Name: nextName(rows), Address: at.String()}
		if n, err := q.MachineCodeUse(ctx, db.MachineCodeUseParams{Machine: row.ID, Now: now.Unix(), PublicKey: by.String()}); err != nil || n == 0 {
			return errors.Join(err, wire.ErrClosed)
		}
		return q.MachineAdd(ctx, db.MachineAddParams{
			ID: row.ID, Name: row.Name, PublicKey: j.Key.String(), Address: row.Address, Facts: string(text), Networks: networks, JoinedFrom: from, Now: now.Unix(),
		})
	})
	if err != nil {
		return wire.Joined{}, err
	}
	if back {
		s.peers.fire()
		s.Kick()
		if s.o.Returned != nil {
			s.o.Returned(row.ID)
		}
	}
	if fresh {
		s.peers.fire()
		s.Kick()
		where := "Remove it on its page if this was not you."
		if from != "" {
			where = "It came from " + from + ". " + where
		}
		s.o.Tell(ctx, row.Name+" was added to your servers", where)
	}
	at, err := netip.ParseAddr(row.Address)
	if err != nil {
		return wire.Joined{}, err
	}
	phone, err := s.o.Store.Q.GetDevice(ctx, s.o.Phone)
	if err = ignoreNone(err); err != nil {
		return wire.Joined{}, err
	}
	a := s.addresses(ctx)
	return wire.Joined{Machine: row.ID, Name: row.Name, Address: at, Main: me.key.Public(), Term: me.term, UDP: a.UDP, Panel: a.Panel, PhoneElsewhere: phone.DataID != "" && phone.Machine != row.ID}, nil
}

func freeAddress(taken []string) (netip.Addr, error) {
	for a := wire.Main.Next(); wire.Helper(a); a = a.Next() {
		if !slices.Contains(taken, a.String()) {
			return a, nil
		}
	}
	return netip.Addr{}, wire.ErrFull
}

func nextName(rows []db.Machine) string {
	for n := 2; ; n++ {
		name := "Server " + strconv.Itoa(n)
		if !slices.ContainsFunc(rows, func(r db.Machine) bool { return r.Name == name }) {
			return name
		}
	}
}

func (s *Service) NewCode(ctx context.Context) (machines.NewCode, error) {
	a := s.addresses(ctx)
	if a.Panel == "" {
		return machines.NewCode{}, machines.ErrAddress
	}
	if err := machines.MainBusy(ctx, s.o.Store.Q); err != nil {
		return machines.NewCode{}, err
	}
	if _, err := s.up(ctx); err != nil {
		return machines.NewCode{}, err
	}
	if err := s.mayOrder(); err != nil {
		return machines.NewCode{}, err
	}
	s.join.Lock()
	defer s.join.Unlock()
	now := s.o.Now()
	rows, err := s.o.Store.Q.MachineList(ctx)
	if err != nil {
		return machines.NewCode{}, err
	}
	live, err := s.o.Store.Q.MachineCodesLive(ctx, now.Unix())
	if err != nil {
		return machines.NewCode{}, err
	}
	live = slices.DeleteFunc(live, func(c db.MachineCode) bool { return c.Machine != "" })
	if len(rows) >= wire.MaxMachines {
		return machines.NewCode{}, machines.ErrFull
	}
	if len(live) >= openCodes {
		old := slices.MinFunc(live, func(x, y db.MachineCode) int {
			return cmp.Or(cmp.Compare(x.CreatedAt, y.CreatedAt), cmp.Compare(x.ID, y.ID))
		})
		if _, err := s.o.Store.Q.MachineCodeDrop(ctx, old.ID); err != nil {
			return machines.NewCode{}, err
		}
	}
	main := s.me().key.Public()
	for range 5 {
		c, err := wire.NewCode(rand.Reader, main)
		if err != nil {
			return machines.NewCode{}, err
		}
		out := machines.NewCode{ID: ids.New(codeID), Command: "popcan-join " + strings.TrimRight(a.Panel, "/") + " " + c.Open(), ExpiresAt: now.Add(wire.CodeLives).Unix()}
		// An address another code has already is drawn again.
		if err = s.o.Store.Q.MachineCodeAdd(ctx, db.MachineCodeAddParams{ID: out.ID, PublicKey: c.Key(main).Public().String(), Address: c.Address(main).String(), CreatedAt: now.Unix(), ExpiresAt: out.ExpiresAt}); err == nil {
			s.peers.fire()
			return out, nil
		}
		if !strings.Contains(err.Error(), "UNIQUE") {
			return machines.NewCode{}, err
		}
	}
	return machines.NewCode{}, machines.ErrFull
}

func (s *Service) Code(ctx context.Context, id string) (machines.Code, error) {
	c, err := s.o.Store.Q.MachineCodeGet(ctx, id)
	if err != nil {
		return machines.Code{}, missing(err)
	}
	out := machines.Code{ID: c.ID, State: machines.CodeOpen, ExpiresAt: c.ExpiresAt, UsedAt: c.UsedAt}
	switch {
	case c.Machine != "":
		out.State = machines.CodeUsed
		if m, err := s.one(ctx, c.Machine); err == nil {
			v, err := s.server(ctx, m)
			if err != nil {
				return machines.Code{}, err
			}
			out.Machine = &v
		}
	case c.ExpiresAt <= s.o.Now().Unix():
		out.State = machines.CodeExpired
	}
	return out, nil
}

func (s *Service) DropCode(ctx context.Context, id string) error {
	n, err := s.o.Store.Q.MachineCodeDrop(ctx, id)
	if err != nil {
		return err
	}
	if n == 0 {
		return machines.ErrNotFound
	}
	s.peers.fire()
	return nil
}

func missing(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return machines.ErrNotFound
	}
	return err
}
