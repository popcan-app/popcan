package mail

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/popcan-app/popcan/internal/mailbox"
	"github.com/popcan-app/popcan/internal/store/db"
)

const MaxSyncFolders = 20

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
	out := MailServerFolderList{Items: make([]MailServerFolder, 0, len(list))}
	for _, f := range list {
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
	rows, err := s.st.Q.MailFolderList(ctx, id)
	if err != nil {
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
