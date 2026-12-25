package mail

import (
	"context"
	"database/sql"
	"errors"
	"net/url"

	"github.com/popcan-app/popcan/internal/mailparse"
	"github.com/popcan-app/popcan/internal/msgscan"
)

// linkOf is the link of a mail that signs in or confirms something.
func linkOf(p mailparse.Message) string {
	anchors := make([]msgscan.Anchor, 0, len(p.Links))
	for _, l := range p.Links {
		anchors = append(anchors, msgscan.Anchor{URL: l.URL, Text: l.Text})
	}
	l, _ := msgscan.BestLink(p.Subject+"\n"+p.Text, anchors)
	return l.URL
}

func siteOf(link string) string {
	u, err := url.Parse(link)
	if err != nil || u.Hostname() == "" {
		return ""
	}
	return msgscan.Site(u.Hostname())
}

// OnLink takes what opens a link on the phone.
func (s *Service) OnLink(f func(ctx context.Context, link string) error) { s.openLink = f }

// OpenLink opens the link of a mail on the phone for the owner. The server never fetches it, because that could use it up.
func (s *Service) OpenLink(ctx context.Context, id string) error {
	r, err := s.st.Q.MailMessageGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) || err == nil && r.Link == "" {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if s.openLink == nil {
		return ErrNoPhone
	}
	if err := s.openLink(ctx, r.Link); err != nil {
		s.log.Warn("the link of a mail was not opened", "message", id)
		return errors.Join(ErrNoPhone, err)
	}
	return nil
}
