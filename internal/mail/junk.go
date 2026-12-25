package mail

import (
	"context"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/mailbox"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	inboxName = "INBOX"
	junkEvery = 24 * time.Hour
)

// findJunk looks for the junk folder at the first sync and then once a day while there is none.
func (s *Service) findJunk(ctx context.Context, r db.MailAccount, srv mailbox.Server) {
	now := s.now()
	if s.lister == nil || now.Sub(time.Unix(r.JunkAt, 0)) < junkEvery {
		return
	}
	rows, err := s.st.Q.MailFolderList(ctx, r.ID)
	if err != nil {
		return
	}
	have := slices.IndexFunc(rows, func(f db.MailFolder) bool { return f.Junk == 1 })
	if have >= 0 && rows[have].Missing == 0 {
		return
	}
	list, err := s.lister.Folders(ctx, srv)
	if err != nil {
		return
	}
	if i := slices.IndexFunc(list, func(f mailbox.Folder) bool { return f.Role == mailbox.RoleJunk }); i >= 0 {
		if have >= 0 && rows[have].Folder != list[i].Name {
			_ = s.st.Q.MailFolderDelete(ctx, db.MailFolderDeleteParams{AccountID: r.ID, Folder: rows[have].Folder})
		}
		if s.st.Q.MailFolderInsert(ctx, db.MailFolderInsertParams{AccountID: r.ID, Folder: list[i].Name, Junk: 1}) != nil {
			return
		}
	}
	_ = s.st.Q.MailAccountSetJunk(ctx, db.MailAccountSetJunkParams{JunkAt: now.Unix(), ID: r.ID})
}
