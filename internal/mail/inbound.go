package mail

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/mailalias"
	"github.com/popcan-app/popcan/internal/mailparse"
	"github.com/popcan-app/popcan/internal/store/db"
)

const keepOutboxFor = 30 * 24 * time.Hour

func (s *Service) inboundAccount(ctx context.Context, rcpts []string) (db.MailAccount, bool) {
	rows, err := s.st.Q.MailAccountList(ctx)
	if err != nil {
		return db.MailAccount{}, false
	}
	for _, r := range rows {
		if r.Kind == KindWebhook && r.Enabled == 1 && slices.Contains(rcpts, r.Address) {
			return r, true
		}
	}
	domains := s.aliasDomains(ctx)
	aliased := slices.ContainsFunc(rcpts, func(a string) bool { return slices.Contains(domains, mailalias.Domain(a)) })
	if !aliased {
		return db.MailAccount{}, false
	}
	if id := s.aliasMailbox(ctx); id != "" {
		for _, r := range rows {
			if r.ID == id {
				return r, true
			}
		}
	}
	for _, kind := range []string{KindWebhook, KindIMAP} {
		for _, r := range rows {
			if r.Kind == kind && r.Enabled == 1 {
				return r, true
			}
		}
	}
	return db.MailAccount{}, false
}

func (s *Service) Accept(ctx context.Context, rcpt string) bool {
	_, ok := s.inboundAccount(ctx, []string{strings.ToLower(rcpt)})
	return ok
}

func (s *Service) Deliver(ctx context.Context, from string, rcpts []string, raw []byte) error {
	low := make([]string, 0, len(rcpts))
	for _, r := range rcpts {
		low = append(low, strings.ToLower(r))
	}
	acc, ok := s.inboundAccount(ctx, low)
	if !ok {
		return ErrHookUnknown
	}
	id, err := s.deliver(ctx, delivery{acc: acc, raw: raw, source: "smtp", folder: FolderInbox, rcpts: low})
	if err != nil {
		return err
	}
	if id != "" {
		s.prune(ctx)
		s.log.Info("mail received", "account", acc.ID, "source", "smtp")
	}
	return nil
}

func (s *Service) receiveMany(ctx context.Context, r db.MailAccount, raws [][]byte) (int, error) {
	stored := 0
	var firstErr, lost error
	for _, raw := range raws {
		id, err := s.ingest(ctx, r, raw, "hook", FolderInbox, false)
		if err != nil && firstErr == nil {
			firstErr = err
		}
		if err != nil && !unreadable(err) {
			lost = err
		}
		if id != "" {
			stored++
		}
	}
	if lost != nil {
		return stored, lost
	}
	if stored == 0 && firstErr != nil {
		return 0, firstErr
	}
	return stored, nil
}

// unreadable mail stays so however often it comes. Any other error is worth another try.
func unreadable(err error) bool {
	return errors.Is(err, mailparse.ErrMalformed) || errors.Is(err, mailparse.ErrTooLarge)
}

func (s *Service) Sweep(ctx context.Context) {
	now := s.now()
	if keep := s.keepFor(ctx); keep > 0 {
		if n, err := s.st.Q.MailMessagesBefore(ctx, now.Add(-keep).Unix()); err == nil && n > 0 {
			s.log.Info("mail retention removed messages", "count", n)
		}
	}
	_ = s.st.Q.MailDropsPrune(ctx, s.today()-dropsKeptForDays)
	_ = s.st.Q.MailOutboxPrune(ctx, now.Add(-keepOutboxFor).Unix())
}
