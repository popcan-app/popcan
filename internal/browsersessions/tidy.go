package browsersessions

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/store/db"
)

// Run removes what is over: at once when a run ends or the owner says so, and otherwise at the next start of the phone.
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(tick)
	defer t.Stop()
	up, looked := false, time.Time{}
	for {
		now := s.o.Now()
		ready := s.o.Phone.Ready()
		look := ready && (!up || now.Sub(looked) >= lookEvery)
		if look {
			looked = now
		}
		up = ready
		if err := s.Tidy(ctx, look); err != nil && ctx.Err() == nil {
			s.o.Log.Warn("browser sessions not tidied", "err", err)
			up = up && !look
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.kick:
		}
	}
}

// Tidy ends the sessions whose time is over and deletes them on the phone. With look it also compares the phone with the
// list: a session nobody lists goes, and an entry the phone does not know.
func (s *Service) Tidy(ctx context.Context, look bool) error {
	s.tidy.Lock()
	defer s.tidy.Unlock()
	waiting, err := s.expire(ctx)
	if err != nil || !s.o.Phone.Ready() || waiting == 0 && !look {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, phoneWait)
	defer cancel()
	err = s.phone(ctx, func(c *deviceapi.Client) error {
		there, err := c.BrowserSessions(ctx)
		if err != nil {
			return err
		}
		drop, err := s.settled(ctx, there)
		if err != nil || len(drop) == 0 {
			return err
		}
		for part := range slices.Chunk(drop, deviceapi.MaxSessionsRemoved) {
			gone, err := c.RemoveBrowserSessions(ctx, part)
			if err != nil {
				return err
			}
			for _, p := range gone {
				if slices.Contains(part, p) {
					err = errors.Join(err, s.o.Store.DropBrowserSession(ctx, p))
				}
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
	if errors.Is(err, ErrOld) {
		return nil
	}
	return err
}

func (s *Service) phone(ctx context.Context, f func(*deviceapi.Client) error) error {
	return s.o.Phone.Do(ctx, func(c *deviceapi.Client) error {
		if !c.Hello().Has(deviceapi.FeatureBrowserSessions) {
			return ErrOld
		}
		return f(c)
	})
}

// expire marks what is over and answers how many sessions wait for the phone.
func (s *Service) expire(ctx context.Context) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.o.Store.BrowserSessions(ctx)
	if err != nil {
		return 0, err
	}
	now, n := s.o.Now(), 0
	for _, r := range rows {
		if r.Removing == 0 {
			if !s.over(r, now) {
				continue
			}
			if err := s.o.Store.EndBrowserSession(ctx, r.Profile); err != nil {
				return n, err
			}
		}
		n++
	}
	return n, nil
}

func (s *Service) over(r db.BrowserSession, now time.Time) bool {
	switch {
	case len(s.held[r.Profile]) > 0:
		return false
	case r.Run != "":
		return !s.live[r.Run]
	case r.Keep == int64(agenttools.KeepAlways):
		return false
	}
	return now.Sub(time.Unix(r.UsedAt, 0)) >= time.Duration(r.Keep)*day
}

// settled answers what to delete on the phone. The list is read after the phone was asked: every session gets its entry
// before its first page, so one without an entry belongs to nobody.
func (s *Service) settled(ctx context.Context, there []deviceapi.BrowserSession) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.o.Store.BrowserSessions(ctx)
	if err != nil {
		return nil, err
	}
	on, shared := map[string]bool{}, false
	for _, x := range there {
		on[x.Name] = true
		shared = shared || x.Name == ""
	}
	var drop []string
	now, lost := s.o.Now(), map[string]time.Time{}
	for _, r := range rows {
		known, busy := on[r.Profile], len(s.held[r.Profile]) > 0
		delete(on, r.Profile)
		if !known && !busy && r.Removing == 0 {
			since, before := s.lost[r.Profile]
			if !before {
				since = now
			}
			if now.Sub(since) < lostAfter {
				lost[r.Profile] = since
				continue
			}
		}
		switch {
		case busy:
		case r.Removing != 0 && known:
			drop = append(drop, r.Profile)
		case known || !shared:
		default:
			if err := s.o.Store.DropBrowserSession(ctx, r.Profile); err != nil {
				return nil, err
			}
		}
	}
	s.lost = lost
	for p := range on {
		if p != "" {
			drop = append(drop, p)
		}
	}
	slices.Sort(drop)
	return drop, nil
}
