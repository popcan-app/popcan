package mail

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const MaxSendAs = 20

type MailIdentityInput struct {
	DisplayName string   `json:"displayName" maxLength:"200"`
	Signature   string   `json:"signature" maxLength:"2000"`
	SendAs      []string `json:"sendAs" maxItems:"20"`
}

func cleanSendAs(main string, in []string) ([]string, error) {
	out := make([]string, 0, len(in))
	for _, a := range in {
		a = strings.ToLower(strings.TrimSpace(a))
		if a == "" || a == main || slices.Contains(out, a) {
			continue
		}
		if !validAddress(a) {
			return nil, ErrInvalid
		}
		out = append(out, a)
	}
	if len(out) > MaxSendAs {
		return nil, ErrInvalid
	}
	return out, nil
}

func (s *Service) SetIdentity(ctx context.Context, id string, in MailIdentityInput) (MailAccount, error) {
	r, err := s.st.Q.MailAccountGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return MailAccount{}, ErrNotFound
	}
	if err != nil {
		return MailAccount{}, err
	}
	sendAs, err := cleanSendAs(r.Address, in.SendAs)
	if err != nil {
		return MailAccount{}, err
	}
	if err := s.st.Q.MailAccountSetSendAs(ctx, db.MailAccountSetSendAsParams{
		DisplayName: textcap.Line(in.DisplayName, 200), Signature: textcap.Clean(in.Signature, 2000), SendAs: jsonOf(sendAs),
		UpdatedAt: s.now().Unix(), ID: id,
	}); err != nil {
		return MailAccount{}, err
	}
	return s.Account(ctx, id)
}

func fromAddress(acc MailAccount, want string) (string, error) {
	want = strings.ToLower(strings.TrimSpace(want))
	if want == "" || want == acc.Address {
		return acc.Address, nil
	}
	if slices.Contains(acc.SendAs, want) {
		return want, nil
	}
	return "", ErrInvalid
}
