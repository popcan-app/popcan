package service

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	loginsIn = time.Hour
	// maxLogins is how many different logins the phone's machine may ask for within loginsIn.
	maxLogins = 5
)

// Login is one entry of Stash for one app or site, on the machine of the phone.
type Login struct{ Machine, Entry, Target string }

// Open, May, Sent and Filled are the rule for a phone on another machine: whoever holds that machine can name one app and site
// after another. On the machine Popcan runs on they say yes to everything and note nothing.

// Open says whether logins go to the phone at all, and which machine it is on, in the owner's words.
func (s *Service) Open(ctx context.Context) (machine string, ok bool) {
	at := s.where().Machine
	if at == "" {
		return "", true
	}
	row, err := s.o.Store.Q.MachineGet(ctx, at)
	return row.Name, err == nil && row.State != leaving && row.FillsStoppedAt == 0
}

// May says whether a login goes to the phone now. The first time the owner is asked, and it does not.
func (s *Service) May(ctx context.Context, entry, target string) bool {
	at := s.where().Machine
	if at == "" {
		return true
	}
	l, now := Login{at, entry, target}, s.o.Now()
	ok, stopped, name := false, false, ""
	err := s.o.Store.Tx(ctx, func(q *db.Queries) error {
		row, err := q.MachineGet(ctx, at)
		if err != nil || row.State == leaving || row.FillsStoppedAt != 0 {
			return errors.Join(err, machines.ErrState)
		}
		name = row.Name
		was, err := q.PhoneFillGet(ctx, db.PhoneFillGetParams{Machine: at, Entry: entry, Target: target})
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err := q.PhoneFillAsk(ctx, db.PhoneFillAskParams{Machine: at, Entry: entry, Target: target, AskedAt: now.Unix()}); err != nil {
			return err
		}
		n, err := q.PhoneFillsCount(ctx, db.PhoneFillsCountParams{Machine: at, Since: now.Add(-loginsIn).Unix()})
		if err != nil {
			return err
		}
		if n > maxLogins {
			stopped = true
			_, err := q.MachineFillsStop(ctx, db.MachineFillsStopParams{FillsStoppedAt: now.Unix(), ID: at})
			return err
		}
		ok = was.AllowedAt > 0
		return nil
	})
	switch {
	case err != nil:
		return false
	case stopped:
		s.o.Tell(ctx, "Logins on "+name+" are stopped", "The phone there asked for more than 5 different logins within an hour. If that was you, let them go on in the phone's settings.")
		return false
	case ok:
		return true
	}
	s.mu.Lock()
	no, asked := s.denied[l]
	s.mu.Unlock()
	if asked && now.Sub(no) < loginsIn {
		return false
	}
	if err := s.o.Ask(ctx, l); err != nil {
		s.o.Log.Warn("the owner was not asked about a login", "error", err)
	}
	return false
}

// Sent notes that a login went to the phone, whatever the phone says later.
func (s *Service) Sent(ctx context.Context, entry, target string) {
	at := s.where().Machine
	if at == "" {
		return
	}
	if _, err := s.o.Store.Q.PhoneFillSent(ctx, db.PhoneFillSentParams{SentAt: s.o.Now().Unix(), Machine: at, Entry: entry, Target: target}); err != nil {
		s.o.Log.Warn("a login that was sent is not noted", "error", err)
	}
}

// Filled notes that the phone filled a login in.
func (s *Service) Filled(ctx context.Context, entry, target string) {
	at := s.where().Machine
	if at == "" {
		return
	}
	if _, err := s.o.Store.Q.PhoneFillDone(ctx, db.PhoneFillDoneParams{FilledAt: s.o.Now().Unix(), Machine: at, Entry: entry, Target: target}); err != nil {
		s.o.Log.Warn("a login that was filled in is not noted", "error", err)
	}
}

// AnswerLogin is the owner's answer to Ask. A no holds for an hour.
func (s *Service) AnswerLogin(ctx context.Context, l Login, yes bool) error {
	now := s.o.Now()
	if yes {
		_, err := s.o.Store.Q.PhoneFillAllow(ctx, db.PhoneFillAllowParams{AllowedAt: now.Unix(), Machine: l.Machine, Entry: l.Entry, Target: l.Target})
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, at := range s.denied {
		if now.Sub(at) >= loginsIn {
			delete(s.denied, k)
		}
	}
	s.denied[l] = now
	return nil
}

func (s *Service) Logins(ctx context.Context) (machines.PhoneLogins, error) {
	out := machines.PhoneLogins{Machine: s.where().Machine, Asked: []machines.PhoneLogin{}}
	if out.Machine == "" {
		return out, nil
	}
	row, err := s.one(ctx, out.Machine)
	if err != nil {
		return machines.PhoneLogins{}, err
	}
	out.StoppedAt = row.FillsStoppedAt
	until := s.o.Now().Unix()
	if out.StoppedAt != 0 {
		until = out.StoppedAt
	}
	list, err := s.o.Store.Q.PhoneFillsSince(ctx, db.PhoneFillsSinceParams{Machine: row.ID, AskedAt: until - int64(loginsIn/time.Second)})
	if err != nil {
		return machines.PhoneLogins{}, err
	}
	for _, f := range list {
		out.Asked = append(out.Asked, machines.PhoneLogin{Entry: f.Entry, Title: s.o.Title(ctx, f.Entry), Target: f.Target, AskedAt: f.AskedAt, SentAt: f.SentAt, FilledAt: f.FilledAt})
	}
	return out, nil
}

func (s *Service) AllowLogins(ctx context.Context, on bool) (machines.PhoneLogins, error) {
	at := s.where().Machine
	if at == "" {
		return machines.PhoneLogins{}, machines.ErrState
	}
	now, err := s.o.Now().Unix(), error(nil)
	if on {
		_, err = s.o.Store.Q.MachineFillsAllow(ctx, db.MachineFillsAllowParams{FillsFrom: now, ID: at})
	} else {
		_, err = s.o.Store.Q.MachineFillsStop(ctx, db.MachineFillsStopParams{FillsStoppedAt: now, ID: at})
	}
	if err != nil {
		return machines.PhoneLogins{}, err
	}
	return s.Logins(ctx)
}
