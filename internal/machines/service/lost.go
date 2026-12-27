package service

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/netip"
	"net/url"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	bringWaits  = "waits"
	bringComes  = "comes"
	bringBack   = "back"
	bringFailed = "failed"
	bringNone   = "none"
	// bringAsks gives an app back to the owner, who has to choose. codeSide is one that waits because a server that has not
	// come may have a newer one.
	bringAsks = ""
	codeSide  = "side"
	// codeHere is one that nobody had to bring.
	codeHere = "here"
)

// bringing is an app that comes back from its copy, or waits for its turn.
type bringing struct {
	ID      string `json:"id"`
	State   string `json:"state"`
	Code    string `json:"code,omitempty"`
	Ordered bool   `json:"ordered,omitempty"`
}

func (b bringing) ended() bool { return b.State != bringWaits && b.State != bringComes }

// originOf is an address without its path, empty for what is none.
func originOf(at string) string {
	u, err := url.Parse(at)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Hostname() == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func origins(all ...string) []string {
	out := []string{}
	for _, a := range all {
		if a = originOf(a); a != "" && !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	return out
}

// ownPanels are where this server is found: at the address of its panel and at home.
func (s *Service) ownPanels(ctx context.Context) []string {
	home := ""
	if s.o.Home != nil {
		home = s.o.Home(ctx)
	}
	return origins(s.addresses(ctx).Panel, home)
}

// foundAt are the panels of this server that another one can reach.
func (s *Service) foundAt(ctx context.Context) []string {
	return slices.DeleteFunc(s.ownPanels(ctx), func(a string) bool {
		u, _ := url.Parse(a)
		ip, err := netip.ParseAddr(u.Hostname())
		return u.Hostname() == "localhost" || err == nil && (ip.IsLoopback() && !s.o.loopback || ip.IsUnspecified())
	})
}

// noteAddresses keeps in the database where this server is, so that a server made from its backup finds it.
func (s *Service) noteAddresses(ctx context.Context) {
	if s.asking() || s.newer.Load() {
		return
	}
	own := s.foundAt(ctx)
	if len(own) == 0 {
		return
	}
	b, err := json.Marshal(own)
	if err == nil {
		_, err = s.o.Store.Q.MachineSelfAddressesSet(ctx, string(b))
	}
	if err != nil {
		s.o.Log.Warn("the address of this server is written down later", "error", err)
	}
}

// lostPanels is for a database that was just restored. The settings are not asked: they may have the address of this server
// by now.
func (s *Service) lostPanels(ctx context.Context) ([]string, error) {
	text, err := s.o.Store.Q.MachineSelfAddresses(ctx)
	if err != nil {
		return nil, err
	}
	var kept []string
	if err := json.Unmarshal([]byte(text), &kept); err != nil {
		return nil, err
	}
	return s.notHere(ctx, origins(kept...)), nil
}

// notHere leaves out where this server itself is. A name may lead to either, and the lost one is asked for a proof there.
func (s *Service) notHere(ctx context.Context, all []string) []string {
	home := ""
	if s.o.Home != nil {
		home = originOf(s.o.Home(ctx))
	}
	own := origins(home)
	if home == "" {
		own = s.ownPanels(ctx)
	}
	return slices.DeleteFunc(all, func(a string) bool { return slices.Contains(own, a) })
}

// lostAt are the places where the lost server may be found when it comes back.
func (s *Service) lostAt(ctx context.Context, t *taking) []string {
	all := slices.Concat(t.Lost, t.Named)
	for _, id := range t.Machines {
		if t.Compared[id] == nil {
			all = append(all, s.mainsOf(id)...)
		}
	}
	all = s.notHere(ctx, origins(all...))
	return all[:min(len(all), wire.MaxAddresses)]
}

func (s *Service) mainsOf(id string) []string {
	s.mu.Lock()
	f := s.far[id]
	s.mu.Unlock()
	if f == nil {
		return nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.said.Facts.Mains)
}

// tellLost looks for the lost server where it may be found, to tell it that it is not the main one any more. An address its
// machines name may be that of an older main server, so it goes on until one the lost server itself named answered.
func (s *Service) tellLost(ctx context.Context) {
	now := s.o.Now()
	if s.o.HTTP == nil || now.Sub(s.lostTold) < tellLostEvery || s.asking() || s.newer.Load() {
		return
	}
	m, err := s.o.Store.Q.MachineMain(ctx)
	if err != nil {
		// The loss may be written down in a moment.
		return
	}
	s.lostTold = now
	t, _ := s.took()
	if t == nil || m.Way != "loss" || m.TellUntil <= now.Unix() || slices.ContainsFunc(t.Heard, func(a string) bool { return slices.Contains(t.Lost, a) }) {
		return
	}
	me := s.me()
	n := me.key.SayNewer(me.term, strings.TrimRight(s.addresses(ctx).Panel, "/"))
	for _, to := range s.lostAt(ctx, t) {
		if slices.Contains(t.Heard, to) {
			continue
		}
		s.works.Go(func() {
			ctx, stop := context.WithTimeout(ctx, tellLostWait)
			defer stop()
			if err := sayNewer(ctx, s.o.HTTP, me.key, to, n); err != nil {
				s.o.Log.Debug("the lost server was not told", "error", err)
				return
			}
			if err := s.change(func(t *taking) { t.Heard = origins(append(t.Heard, to)...) }); err != nil {
				s.o.Log.Warn("the lost server is told again", "error", err)
			}
			if n, err := s.o.Store.Q.MachineMainTold(ctx, s.o.Now().Unix()); err == nil && n > 0 {
				s.o.Tell(ctx, "The lost server came back", "It heard that this server is the main one now, and turned itself off.")
			}
		})
	}
}

// aloneAfterLoss is for a server made from the backup of one without others. The owner said before the restore that the old
// one is off, and there is nobody to ask, so nothing waits.
func (s *Service) aloneAfterLoss(ctx context.Context) error {
	if !s.o.Restored {
		return nil
	}
	t, err := s.lostOne(ctx)
	if err != nil {
		return err
	}
	t.Since, t.Left = s.o.Now().Unix(), true
	if err := s.write(t); err != nil {
		return err
	}
	s.mu.Lock()
	s.taking = t.clone()
	s.mu.Unlock()
	return nil
}

// BringApps orders every app back that is on no machine now. One the owner left out stays out.
func (s *Service) BringApps(ctx context.Context) (machines.MainTaking, error) {
	s.answers.Lock()
	defer s.answers.Unlock()
	t, asks := s.took()
	if t == nil || asks {
		return machines.MainTaking{}, machines.ErrTaking
	}
	if s.o.Bring == nil {
		return machines.MainTaking{}, machines.ErrNotBuilt
	}
	list := []bringing{}
	for _, x := range s.nowhere(ctx, t) {
		if t.kindOf(x) != kindApp || t.Missing[kindApp+":"+x.ID] == answerLeave {
			continue
		}
		row, err := s.o.Store.Q.ServerAppGet(ctx, x.ID)
		if ignoreNone(err) != nil {
			return machines.MainTaking{}, err
		}
		if err != nil || row.State == removed || row.Placement > x.Placement {
			continue
		}
		if newer, err := s.leftNewer(ctx, t, x.ID); err != nil {
			return machines.MainTaking{}, err
		} else if newer {
			continue
		}
		if i := slices.IndexFunc(t.Bring, func(b bringing) bool { return b.ID == x.ID && !b.ended() }); i >= 0 {
			list = append(list, t.Bring[i])
			continue
		}
		b := bringing{ID: x.ID, State: bringWaits}
		if s.sideAway(ctx, t, x) {
			b.Code = codeSide
		}
		list = append(list, b)
	}
	if len(list) == 0 {
		return s.Taking(ctx)
	}
	if s.o.AppsTurnOn != nil {
		if err := s.o.AppsTurnOn(ctx); err != nil {
			return machines.MainTaking{}, err
		}
	}
	err := s.change(func(t *taking) {
		for _, b := range list {
			if b.Code != codeSide {
				t.Missing[kindApp+":"+b.ID] = answerTake
			}
			t.Bring = slices.DeleteFunc(t.Bring, func(x bringing) bool { return x.ID == b.ID })
		}
		t.Bring = append(t.Bring, list...)
	})
	if err != nil {
		return machines.MainTaking{}, err
	}
	s.settled()
	s.Kick()
	return s.Taking(ctx)
}

// leftNewer says that what an app left behind is newer than its copy. Only the owner chooses between the two.
func (s *Service) leftNewer(ctx context.Context, t *taking, app string) (bool, error) {
	at := int64(0)
	for machine, list := range t.Compared {
		for _, f := range list {
			if f.Kind == kindApp && f.ID == app && f.Fate == fateOlder && !s.gone(ctx, machine) {
				at = max(at, f.At)
			}
		}
	}
	if at == 0 || s.o.CopyOf == nil {
		return false, nil
	}
	_, copied, err := s.o.CopyOf(ctx, app)
	return at > copied, err
}

// sideAway says that an app left something behind on a server that has not come yet and was not given up.
func (s *Service) sideAway(ctx context.Context, t *taking, x thing) bool {
	for machine := range x.Sides {
		if slices.Contains(t.Machines, machine) && t.Compared[machine] == nil && !s.gone(ctx, machine) {
			return true
		}
	}
	return false
}

// Brings says that an app waits for its turn, so nobody else brings it back.
func (s *Service) Brings(app string) bool {
	t, _ := s.took()
	return t != nil && slices.ContainsFunc(t.Bring, func(b bringing) bool { return b.ID == app && !b.ended() })
}

func (s *Service) unbring(t *taking, app string) {
	t.Bring = slices.DeleteFunc(t.Bring, func(b bringing) bool { return b.ID == app })
}

// bringNext goes through the apps one after another. One whose copy is not known yet does not hold up the others.
func (s *Service) bringNext(ctx context.Context) {
	t, asks := s.took()
	if t == nil || asks || s.o.Bring == nil || !slices.ContainsFunc(t.Bring, func(b bringing) bool { return !b.ended() }) || !s.bringing.CompareAndSwap(false, true) {
		return
	}
	s.works.Go(func() {
		defer s.bringing.Store(false)
		for _, b := range t.Bring {
			if b.ended() {
				continue
			}
			now, err := s.bringOne(ctx, t, b)
			if err != nil {
				s.o.Log.Warn("an app of the lost server is brought back later", "app", b.ID, "error", err)
				return
			}
			if now != b {
				err := s.change(func(t *taking) {
					i := slices.IndexFunc(t.Bring, func(x bringing) bool { return x.ID == b.ID })
					switch {
					case i < 0:
					case now.State == bringAsks:
						s.unbring(t, b.ID)
						delete(t.Missing, kindApp+":"+b.ID)
					default:
						t.Bring[i] = now
					}
				})
				if err != nil {
					s.o.Log.Warn("how far the apps of the lost server are is written down later", "error", err)
					return
				}
			}
			if now.State == bringAsks {
				s.o.Tell(ctx, "An app waits for your choice", "What "+textcap.Quote(t.titleOf(b.ID), 80)+" left on another server is newer than its copy. Choose one of the two on the page of the lost server, under Servers.")
			}
			if now.State == bringComes {
				return
			}
		}
		s.tellBrought(ctx)
	})
}

// sideFirst looks right before an app comes back whether another server has a newer one, or one that has not come may.
func (s *Service) sideFirst(ctx context.Context, app string) (wait, asks bool, err error) {
	t, _ := s.took()
	i := slices.IndexFunc(t.Apps, func(x thing) bool { return x.ID == app })
	if i < 0 {
		return false, false, nil
	}
	if s.sideAway(ctx, t, t.Apps[i]) {
		return true, false, nil
	}
	if asks, err = s.leftNewer(ctx, t, app); err != nil || asks || t.Missing[kindApp+":"+app] == answerTake {
		return false, asks, err
	}
	return false, false, s.change(func(t *taking) { t.Missing[kindApp+":"+app] = answerTake })
}

func (t *taking) titleOf(app string) string {
	if i := slices.IndexFunc(t.Apps, func(x thing) bool { return x.ID == app }); i >= 0 {
		return cmp.Or(t.Apps[i].Title, app)
	}
	return app
}

func (t *taking) placementOf(app string) int64 {
	if i := slices.IndexFunc(t.Apps, func(x thing) bool { return x.ID == app }); i >= 0 {
		return t.Apps[i].Placement
	}
	return 0
}

func (s *Service) bringOne(ctx context.Context, t *taking, b bringing) (bringing, error) {
	row, err := s.o.Store.Q.ServerAppGet(ctx, b.ID)
	if errors.Is(err, sql.ErrNoRows) || err == nil && row.State == removed {
		b.State = bringNone
		return b, nil
	}
	if err != nil {
		return b, err
	}
	if row.Machine != "" {
		if !s.gone(ctx, row.Machine) {
			b.State = bringBack
			return b, nil
		}
		if err := s.bringHere(ctx, row.Machine); err != nil {
			return b, err
		}
	}
	if !b.Ordered && row.Placement <= t.placementOf(b.ID) {
		wait, asks, err := s.sideFirst(ctx, b.ID)
		if err != nil {
			return b, err
		}
		if asks {
			b.State, b.Code = bringAsks, ""
			return b, nil
		}
		if wait {
			b.Code = codeSide
			return b, nil
		}
	}
	b.State, b.Code, err = s.o.Bring(ctx, b.ID, b.Ordered)
	b.Ordered = b.Ordered || b.State == bringComes
	return b, err
}

// bringHere gives the apps of a machine that is gone to this one, where they have no data yet and are not started without.
func (s *Service) bringHere(ctx context.Context, machine string) error {
	_, err := s.o.Store.Q.ServerAppsBring(ctx, db.ServerAppsBringParams{Machine: machine, Now: s.o.Now().Unix()})
	return err
}

// tellBrought is said once, when nothing waits any more.
func (s *Service) tellBrought(ctx context.Context) {
	t, _ := s.took()
	if t == nil || slices.ContainsFunc(t.Bring, func(b bringing) bool { return !b.ended() }) {
		return
	}
	names := map[string][]string{}
	for _, b := range t.Bring {
		state := b.State
		if state == bringBack && !b.Ordered {
			state = codeHere
		}
		names[state] = append(names[state], textcap.Quote(t.titleOf(b.ID), 80))
	}
	lines := []string{}
	for _, x := range []struct{ state, text string }{
		{bringBack, "Back from their copies: "}, {codeHere, "Here already: "}, {bringFailed, "Not back, look at their pages: "}, {bringNone, "Without a copy: "},
	} {
		if len(names[x.state]) > 0 {
			lines = append(lines, x.text+strings.Join(names[x.state], ", ")+".")
		}
	}
	if len(lines) == 0 {
		return
	}
	s.o.Tell(ctx, "Popcan went through the apps of the lost server", strings.Join(lines, "\n"))
}
