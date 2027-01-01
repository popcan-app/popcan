package inbox

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"unicode"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	// SupportKey is the sender of the one entry about answers of popcan.app. Nothing but Support posts with it.
	SupportKey = "system:support"

	supportAsker  = "support"
	supportSender = "popcan.app"
	supportTitle  = "Support answered"
)

func reserved(key string) bool {
	visible := strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, key)
	visible = strings.ToLower(textcap.Line(visible, maxRef))
	return visible == SupportKey || strings.HasPrefix(visible, PostsKey)
}

// Support keeps one entry while support has messages the owner has not seen. It leads to ticket and never has a word of
// them; an empty ticket closes it. With came it is unread again, or posted when it was closed. No mute hides it.
func (s *Service) Support(ctx context.Context, ticket string, came bool) error {
	s.logMu.Lock()
	defer s.logMu.Unlock()
	defer s.changed(ctx)
	now := s.now().Unix()
	if ticket == "" {
		return s.q.InboxDoneBySender(ctx, db.InboxDoneBySenderParams{DoneAt: now, SenderKey: SupportKey})
	}
	if textcap.Line(ticket, maxRef) != ticket {
		return ErrInvalid
	}
	r, err := s.q.InboxSenderOpen(ctx, db.InboxSenderOpenParams{Kind: string(KindMessage), SenderKey: SupportKey})
	switch {
	case err == nil && came:
		return s.q.InboxSupportPut(ctx, db.InboxSupportPutParams{Ref: ticket, CreatedAt: now, Came: 1, Push: s.pushed(ctx, PushSupport), ID: r.ID})
	case err == nil && r.Ref == ticket:
		return nil
	case err == nil:
		return s.q.InboxSupportPut(ctx, db.InboxSupportPutParams{Ref: ticket, CreatedAt: r.CreatedAt, ReadAt: r.ReadAt, ID: r.ID})
	case !errors.Is(err, sql.ErrNoRows):
		return err
	case !came:
		return nil
	}
	return s.insert(ctx, db.InboxInsertParams{
		ID: ids.New("inb_"), Kind: string(KindMessage), Source: "system", Sender: supportSender, SenderKey: SupportKey, Asker: supportAsker, Ref: ticket,
		Title: supportTitle, Options: "[]", Actions: "[]", Thread: "[]", Status: StatusOpen, CreatedAt: now, Push: s.pushed(ctx, PushSupport),
	})
}
