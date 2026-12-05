package mail

import (
	"context"
	"time"
)

const (
	pushBackoffMin = 30 * time.Second
	pushBackoffMax = 10 * time.Minute
	pushHealthy    = 5 * time.Minute
)

type pusher struct {
	cancel  context.CancelFunc
	version int64
}

func (s *Service) stopPush(id string) {
	s.pushMu.Lock()
	defer s.pushMu.Unlock()
	if p, ok := s.pushers[id]; ok {
		p.cancel()
		delete(s.pushers, id)
	}
}

func (s *Service) Pushing() int {
	s.pushMu.Lock()
	defer s.pushMu.Unlock()
	return len(s.pushers)
}

func (s *Service) RunPush(ctx context.Context, tick time.Duration) {
	t := time.NewTicker(tick)
	defer t.Stop()
	defer s.reconcilePush(ctx, map[string]int64{})
	for {
		s.reconcilePush(ctx, s.wantPush(ctx))
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Service) wantPush(ctx context.Context) map[string]int64 {
	want := map[string]int64{}
	if !s.PushOn(ctx) {
		return want
	}
	rows, err := s.st.Q.MailAccountList(ctx)
	if err != nil {
		return want
	}
	for _, r := range rows {
		if r.Kind == KindIMAP && r.Enabled == 1 && len(want) < MaxAccounts {
			want[r.ID] = r.UpdatedAt
		}
	}
	return want
}

func (s *Service) reconcilePush(ctx context.Context, want map[string]int64) {
	s.pushMu.Lock()
	defer s.pushMu.Unlock()
	for id, p := range s.pushers {
		if v, ok := want[id]; !ok || v != p.version {
			p.cancel()
			delete(s.pushers, id)
		}
	}
	if ctx.Err() != nil {
		return
	}
	for id, v := range want {
		if _, ok := s.pushers[id]; ok {
			continue
		}
		c, cancel := context.WithCancel(ctx)
		s.pushers[id] = pusher{cancel: cancel, version: v}
		go s.watch(c, id)
	}
}

func (s *Service) watch(ctx context.Context, id string) {
	defer func() {
		if recover() != nil {
			s.log.Error("mail push crashed", "account", id)
		}
	}()
	kick := make(chan struct{}, 1)
	ring := func() {
		select {
		case kick <- struct{}{}:
		default:
		}
	}
	go func() {
		defer func() { _ = recover() }()
		for {
			select {
			case <-ctx.Done():
				return
			case <-kick:
				_, _ = s.SyncNow(ctx, id)
			}
		}
	}()
	ring()
	backoff := pushBackoffMin
	for ctx.Err() == nil {
		_, srv, err := s.imapAccount(ctx, id)
		if err == nil {
			folder := "INBOX"
			if rows, _ := s.st.Q.MailFolderList(ctx, id); len(rows) > 0 {
				folder = rows[0].Folder
				for _, r := range rows {
					if r.Target == FolderInbox {
						folder = r.Folder
						break
					}
				}
			}
			started := s.now()
			err = s.watcher.Watch(ctx, srv, folder, ring)
			if s.now().Sub(started) > pushHealthy {
				backoff = pushBackoffMin
			}
		}
		if ctx.Err() != nil {
			return
		}
		s.log.Warn("mail push stopped", "account", id, "error", classify(err))
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		backoff = min(backoff*2, pushBackoffMax)
	}
}
