package mail

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/mailbox"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	// MaxSyncFolders are INBOX and Junk; no other folder is read.
	MaxSyncFolders = 2
	inboxName      = "INBOX"
	junkEvery      = 24 * time.Hour
	// junkOff is the owner's word that Junk is not read.
	junkOff = -1
)

type MailServerFolder struct {
	Name     string `json:"name"`
	Role     string `json:"role" enum:",inbox,sent,archive,trash,junk,drafts"`
	Target   string `json:"target" enum:"inbox,archive,trash,sent"`
	Selected bool   `json:"selected"`
}

type MailServerFolderList struct {
	Items []MailServerFolder `json:"items"`
}

func targetOf(r mailbox.Role) string {
	switch r {
	case mailbox.RoleSent:
		return FolderSent
	case mailbox.RoleArchive:
		return FolderArchive
	case mailbox.RoleTrash, mailbox.RoleJunk:
		return FolderTrash
	}
	return FolderInbox
}

// readable are the only folders Popcan reads: INBOX and the first one for junk.
func readable(list []mailbox.Folder) []mailbox.Folder {
	var out []mailbox.Folder
	for _, r := range []mailbox.Role{mailbox.RoleInbox, mailbox.RoleJunk} {
		if i := slices.IndexFunc(list, func(f mailbox.Folder) bool { return f.Role == r }); i >= 0 {
			f := list[i]
			if r == mailbox.RoleInbox {
				f.Name = inboxName
			}
			out = append(out, f)
		}
	}
	return out
}

// findJunk looks for the junk folder at the first sync and then once a day while there is none.
func (s *Service) findJunk(ctx context.Context, r db.MailAccount, srv mailbox.Server) {
	now := s.now()
	if s.lister == nil || r.JunkAt == junkOff || now.Sub(time.Unix(r.JunkAt, 0)) < junkEvery {
		return
	}
	rows, err := s.st.Q.MailFolderList(ctx, r.ID)
	if err != nil {
		return
	}
	i := slices.IndexFunc(rows, func(f db.MailFolder) bool { return f.Folder != inboxName })
	if i >= 0 && rows[i].Missing == 0 {
		return
	}
	list, err := s.lister.Folders(ctx, srv)
	if err != nil {
		return
	}
	for _, f := range readable(list) {
		if f.Role != mailbox.RoleJunk {
			continue
		}
		if i >= 0 && rows[i].Folder != f.Name {
			_ = s.st.Q.MailFolderDelete(ctx, db.MailFolderDeleteParams{AccountID: r.ID, Folder: rows[i].Folder})
		}
		if s.st.Q.MailFolderInsert(ctx, db.MailFolderInsertParams{AccountID: r.ID, Folder: f.Name, Target: targetOf(f.Role)}) != nil {
			return
		}
	}
	_ = s.st.Q.MailAccountSetJunk(ctx, db.MailAccountSetJunkParams{JunkAt: now.Unix(), ID: r.ID})
}

func (s *Service) imapAccount(ctx context.Context, id string) (db.MailAccount, mailbox.Server, error) {
	r, err := s.st.Q.MailAccountGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return r, mailbox.Server{}, ErrNotFound
	}
	if err != nil {
		return r, mailbox.Server{}, err
	}
	cfg := decodeServer(r.Imap)
	if r.Kind != KindIMAP || cfg == nil {
		return r, mailbox.Server{}, ErrInvalid
	}
	if s.secrets == nil {
		return r, mailbox.Server{}, ErrUnavailable
	}
	pw, err := s.secrets.Value(ctx, r.SecretID, readerName)
	if err != nil {
		return r, mailbox.Server{}, ErrUnavailable
	}
	return r, mailbox.Server{Host: cfg.Host, Port: cfg.Port, Security: mailbox.Security(cfg.Security), Username: cfg.Username, Password: pw}, nil
}

func (s *Service) ServerFolders(ctx context.Context, id string) (MailServerFolderList, error) {
	if s.lister == nil {
		return MailServerFolderList{}, ErrUnavailable
	}
	_, srv, err := s.imapAccount(ctx, id)
	if err != nil {
		return MailServerFolderList{}, err
	}
	list, err := s.lister.Folders(ctx, srv)
	if err != nil {
		s.log.Warn("mail folder list failed", "account", id, "error", classify(err))
		return MailServerFolderList{}, ErrUnavailable
	}
	rows, _ := s.st.Q.MailFolderList(ctx, id)
	chosen := make([]string, 0, len(rows))
	for _, r := range rows {
		chosen = append(chosen, r.Folder)
	}
	out := MailServerFolderList{Items: make([]MailServerFolder, 0, MaxSyncFolders)}
	for _, f := range readable(list) {
		out.Items = append(out.Items, MailServerFolder{Name: f.Name, Role: string(f.Role), Target: targetOf(f.Role), Selected: slices.Contains(chosen, f.Name)})
	}
	return out, nil
}

func (s *Service) SetFolders(ctx context.Context, id string, names []string) (MailAccount, error) {
	if len(names) == 0 || len(names) > MaxSyncFolders {
		return MailAccount{}, ErrInvalid
	}
	list, err := s.ServerFolders(ctx, id)
	if err != nil {
		return MailAccount{}, err
	}
	want := map[string]string{}
	for _, n := range names {
		i := slices.IndexFunc(list.Items, func(f MailServerFolder) bool { return f.Name == n })
		if i < 0 {
			return MailAccount{}, ErrInvalid
		}
		want[n] = list.Items[i].Target
	}
	if _, ok := want[inboxName]; !ok {
		return MailAccount{}, ErrInvalid
	}
	rows, err := s.st.Q.MailFolderList(ctx, id)
	if err != nil {
		return MailAccount{}, err
	}
	at := s.now().Unix()
	if len(want) == 1 {
		at = junkOff
	}
	if err := s.st.Q.MailAccountSetJunk(ctx, db.MailAccountSetJunkParams{JunkAt: at, ID: id}); err != nil {
		return MailAccount{}, err
	}
	for _, r := range rows {
		if _, ok := want[r.Folder]; !ok {
			if err := s.st.Q.MailFolderDelete(ctx, db.MailFolderDeleteParams{AccountID: id, Folder: r.Folder}); err != nil {
				return MailAccount{}, err
			}
		}
	}
	for _, n := range names {
		if err := s.st.Q.MailFolderInsert(ctx, db.MailFolderInsertParams{AccountID: id, Folder: n, Target: want[n]}); err != nil {
			return MailAccount{}, err
		}
	}
	s.stopPush(id)
	return s.Account(ctx, id)
}
