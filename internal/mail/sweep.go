package mail

import (
	"context"
	"errors"
	"time"

	"github.com/popcan-app/popcan/internal/mailparse"
)

const (
	// Keep is how long Popcan has the text of a mail. The mailbox itself is the archive.
	Keep          = 90 * 24 * time.Hour
	keepOutboxFor = 30 * 24 * time.Hour
)

// unreadable mail stays so however often it comes. Any other error is worth another try.
func unreadable(err error) bool {
	return errors.Is(err, mailparse.ErrMalformed) || errors.Is(err, mailparse.ErrTooLarge)
}

func (s *Service) Sweep(ctx context.Context) {
	now := s.now()
	if n, err := s.st.Q.MailMessagesBefore(ctx, now.Add(-Keep).Unix()); err == nil && n > 0 {
		s.log.Info("mail retention removed messages", "count", n)
	}
	_ = s.st.Q.MailDropsPrune(ctx, s.today()-dropsKeptForDays)
	_ = s.st.Q.MailOutboxPrune(ctx, now.Add(-keepOutboxFor).Unix())
}
