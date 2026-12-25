package mail

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/mailbox"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	agentsNew = "new"
	agentsYes = "yes"
	agentsNo  = "no"

	SeeEvery = "every"
	SeeNone  = "none"
	SeeSome  = "some"

	LureWords  = "words"
	LureStrong = "strong"

	checkTimeout = 30 * time.Second
)

// CheckError says why a mailbox could not be opened with what the owner typed, in the words of MailAccount.Error.
type CheckError struct{ Class string }

func (e *CheckError) Error() string { return "mail: the mailbox did not open: " + e.Class }

func answer(yes bool) string {
	if yes {
		return agentsYes
	}
	return agentsNo
}

func lureOf(words, junk bool) string {
	switch {
	case words && junk:
		return LureStrong
	case words:
		return LureWords
	}
	return ""
}

// Check signs in to the mailbox a change describes, before it is saved. A mailbox that is off is not asked, nor is a
// stored one whose connection stays as it is.
func (s *Service) Check(ctx context.Context, id string, in MailAccountInput) error {
	var prev *db.MailAccount
	if id != "" {
		r, err := s.st.Q.MailAccountGet(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		prev = &r
	}
	c, err := clean(in, prev)
	if err != nil {
		return err
	}
	if in.Password == "" && prev == nil {
		return ErrInvalid
	}
	if !c.enabled || prev != nil && in.Password == "" && prev.Enabled == 1 && encodeServer(c.imap) == prev.Imap {
		return nil
	}
	if s.lister == nil {
		return ErrUnavailable
	}
	pw := in.Password
	if pw == "" {
		if pw, err = s.secrets.Value(ctx, prev.SecretID, readerName); err != nil {
			return &CheckError{errSecret}
		}
	}
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	srv := mailbox.Server{Host: c.imap.Host, Port: c.imap.Port, Security: mailbox.Security(c.imap.Security), Username: c.imap.Username, Password: pw}
	if _, err := s.lister.Folders(ctx, srv); err != nil {
		class := classify(err)
		s.log.Info("a mailbox did not open", "error", class)
		return &CheckError{class}
	}
	return nil
}

// ShowAgents answers for every mailbox there is now whether agents may see it. One added later is hidden again until the
// owner answers for it.
func (s *Service) ShowAgents(ctx context.Context, see string, ids []string) (MailAccountList, error) {
	if (see == SeeSome) != (len(ids) > 0) || !slices.Contains([]string{SeeEvery, SeeNone, SeeSome}, see) {
		return MailAccountList{}, ErrInvalid
	}
	err := s.st.Tx(ctx, func(q *db.Queries) error {
		rows, err := q.MailAccountList(ctx)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if !slices.ContainsFunc(rows, func(r db.MailAccount) bool { return r.ID == id }) {
				return ErrNotFound
			}
		}
		for _, r := range rows {
			if _, err := q.MailAccountSetAgents(ctx, db.MailAccountSetAgentsParams{Agents: answer(see == SeeEvery || slices.Contains(ids, r.ID)), ID: r.ID}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return MailAccountList{}, err
	}
	return s.Accounts(ctx)
}

func (s *Service) aliasOf(ctx context.Context, to []MailAddress) *MailAlias {
	list := make([]string, 0, len(to))
	for _, a := range to {
		list = append(list, strings.ToLower(a.Address))
	}
	if len(list) == 0 {
		return nil
	}
	rows, err := s.st.Q.AliasSitesByAddress(ctx, list)
	if err != nil || len(rows) == 0 {
		return nil
	}
	return &MailAlias{Address: rows[0].Address, Site: rows[0].Site, Service: rows[0].Service}
}
