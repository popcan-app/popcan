package mail

import (
	"context"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/msgscan"
)

const (
	MaxWait   = 3 * time.Minute
	pollEvery = 10 * time.Second
	hideGap   = "\n\x01\n"
)

// hideBoth hides codes and addresses of links in two texts that belong together, since a word in one says what a number in
// the other is.
func hideBoth(subject, text, code string, wide bool) (string, string) {
	both, _ := msgscan.Hide(subject+hideGap+text, code, wide)
	a, b, ok := strings.Cut(both, hideGap)
	if !ok {
		return "", both
	}
	return a, b
}

// wide: numbers of a receipt are what an agent reads it for, so there only the code itself goes.
func (m *MailMessageSummary) wide() bool { return m.Code != "" || !m.Receipt }

// hide leaves an agent what a message is about. A code or a link goes only to the task it was sent to, through signals.
func (m *MailMessageSummary) hide() {
	m.Subject, m.Preview = hideBoth(m.Subject, m.Preview, m.Code, m.wide())
	m.From.Name, _ = msgscan.Hide(m.From.Name, m.Code, false)
	m.Code = ""
}

func (m *MailMessage) hideAll() {
	_, m.Body = hideBoth(m.Subject, m.Body, m.Code, m.wide())
	m.hide()
}

func (s *Service) arrived() {
	s.wakeMu.Lock()
	close(s.wake)
	s.wake = make(chan struct{})
	s.wakeMu.Unlock()
}

func (s *Service) wakeup() <-chan struct{} {
	s.wakeMu.Lock()
	defer s.wakeMu.Unlock()
	return s.wake
}

// WaitAs answers what an agent may read of the mail stored since f.Since, waiting for the first at most timeout. The
// mailboxes are checked every ten seconds meanwhile.
func (s *Service) WaitAs(ctx context.Context, f MailFilter, timeout time.Duration) (MailMessageList, error) {
	ctx = callerCtx(ctx)
	if f.Since.IsZero() {
		f.Since = s.now()
	}
	wait, cancel := context.WithTimeout(ctx, min(max(timeout, 0), MaxWait))
	defer cancel()
	if l, err := s.MessagesAs(ctx, f); err != nil || len(l.Items) > 0 {
		return l, err
	}
	if !s.PushOn(ctx) && timeout > 0 {
		boxes := s.viewFor(ctx).allowed
		if f.Account != "" {
			boxes = []string{f.Account}
		}
		go s.pollWhile(wait, boxes)
	}
	for {
		ch := s.wakeup()
		if l, err := s.MessagesAs(ctx, f); err != nil || len(l.Items) > 0 {
			return l, err
		}
		select {
		case <-ch:
		case <-ctx.Done():
			return MailMessageList{}, ctx.Err()
		case <-wait.Done():
			return s.MessagesAs(ctx, f)
		}
	}
}

func (s *Service) pollWhile(ctx context.Context, boxes []string) {
	defer func() { _ = recover() }()
	t := time.NewTicker(pollEvery)
	defer t.Stop()
	for {
		s.SyncMailboxes(ctx, boxes, pollEvery)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
