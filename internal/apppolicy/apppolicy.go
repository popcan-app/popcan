package apppolicy

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"

	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/store/db"
)

var ErrInvalid = errors.New("apppolicy: invalid request")

type Rules map[asks.Act]asks.Level

type Service struct {
	q       *db.Queries
	now     func() time.Time
	changed func(ctx context.Context)
}

func New(q *db.Queries, now func() time.Time) *Service { return &Service{q: q, now: now} }

// OnChange hears of every changed rule once it is stored. It is set before the first change.
func (s *Service) OnChange(f func(ctx context.Context)) { s.changed = f }

func (s *Service) own(ctx context.Context, target string) (Rules, error) {
	r, err := s.q.AppPolicyGet(ctx, db.AppPolicyGetParams{Device: fleet.PhoneID, Package: target})
	if errors.Is(err, sql.ErrNoRows) {
		return Rules{}, nil
	}
	if err != nil {
		return nil, err
	}
	return Rules{asks.Open: asks.Level(r.OpenRule), asks.Send: asks.Level(r.SendRule), asks.Pay: asks.Level(r.PayRule), asks.Delete: asks.Level(r.DeleteRule)}, nil
}

// Rules are the rules that hold for the target: its own, and for a profile the ones of the app itself where it has none.
func (s *Service) Rules(ctx context.Context, target string) (Rules, error) {
	pkg, user, ok := deviceapi.ParseAppTarget(target)
	if !ok {
		return nil, ErrInvalid
	}
	base, err := s.own(ctx, pkg)
	if err != nil {
		return nil, err
	}
	if user == 0 {
		return full(base), nil
	}
	own, err := s.own(ctx, deviceapi.FormatAppTarget(pkg, user))
	if err != nil {
		return nil, err
	}
	for act, l := range own {
		if l != asks.Default {
			base[act] = l
		}
	}
	return full(base), nil
}

func full(r Rules) Rules {
	for _, act := range asks.Acts {
		if _, ok := r[act]; !ok {
			r[act] = asks.Default
		}
	}
	return r
}

func (s *Service) Level(ctx context.Context, target string, act asks.Act) (asks.Level, error) {
	r, err := s.Rules(ctx, target)
	return r[act], err
}

func (s *Service) Set(ctx context.Context, target string, change Rules) error {
	pkg, user, ok := deviceapi.ParseAppTarget(target)
	if !ok {
		return ErrInvalid
	}
	for act, l := range change {
		if !act.Valid() || !l.Valid() {
			return ErrInvalid
		}
	}
	canon := deviceapi.FormatAppTarget(pkg, user)
	r, err := s.own(ctx, canon)
	if err != nil {
		return err
	}
	empty := true
	for _, act := range asks.Acts {
		if l, ok := change[act]; ok {
			r[act] = l
		}
		empty = empty && r[act] == asks.Default
	}
	if empty {
		err = s.q.AppPolicyDelete(ctx, db.AppPolicyDeleteParams{Device: fleet.PhoneID, Package: canon})
	} else {
		err = s.q.AppPolicyPut(ctx, db.AppPolicyPutParams{
			Device: fleet.PhoneID, Package: canon, UpdatedAt: s.now().Unix(),
			OpenRule: string(r[asks.Open]), SendRule: string(r[asks.Send]), PayRule: string(r[asks.Pay]), DeleteRule: string(r[asks.Delete]),
		})
	}
	if err == nil && s.changed != nil {
		s.changed(ctx)
	}
	return err
}

// Forget drops the rules of the copies in a removed profile, whose number the phone may use again.
func (s *Service) Forget(ctx context.Context, user int) error {
	if user <= 0 {
		return nil
	}
	err := s.q.AppPoliciesForget(ctx, db.AppPoliciesForgetParams{Device: fleet.PhoneID, Copies: "%@" + strconv.Itoa(user)})
	if err == nil && s.changed != nil {
		s.changed(ctx)
	}
	return err
}

func (s *Service) AgentsAllowed(ctx context.Context, target string) (bool, error) {
	l, err := s.Level(ctx, target, asks.Open)
	return err == nil && l != asks.Never, err
}

func (s *Service) SetAgentsAllowed(ctx context.Context, target string, allowed bool) error {
	if !allowed {
		return s.Set(ctx, target, Rules{asks.Open: asks.Never})
	}
	if ok, err := s.AgentsAllowed(ctx, target); err != nil || ok {
		return err
	}
	l := asks.Default
	if _, user, _ := deviceapi.ParseAppTarget(target); user > 0 {
		l = asks.Allow
	}
	return s.Set(ctx, target, Rules{asks.Open: l})
}

// Guarded are the targets with a rule that stops or asks before agents use the app.
func (s *Service) Guarded(ctx context.Context) (map[string]bool, error) {
	rows, err := s.q.AppPolicyGuarded(ctx, fleet.PhoneID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(rows))
	for _, p := range rows {
		out[p] = true
	}
	return out, nil
}
