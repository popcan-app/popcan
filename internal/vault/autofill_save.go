package vault

import (
	"context"
	"crypto/subtle"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

// AutofillTyped is a login the owner typed on the phone and chose to keep, with the one place it is for: an app and its
// certificate, or a site.
type AutofillTyped struct {
	// Into is the login that gets the password, empty for a new one.
	Into     string
	Name     string
	Username string
	Password string
	// App is written as FormatAppTarget does.
	App  string
	Cert string
	// BindTarget is the binding of Into that has no certificate yet.
	BindTarget string
	Site       string
	// At is the app it was typed in, which for a site is the browser.
	At string
}

// AutofillHolds names the first of these logins that has this password already, empty for none.
func (s *Service) AutofillHolds(ctx context.Context, ids []string, password string) string {
	for _, id := range ids {
		if has, err := s.Part(ctx, id, PartPassword); err == nil && subtle.ConstantTimeCompare([]byte(has), []byte(password)) == 1 {
			return id
		}
	}
	return ""
}

// AutofillSave keeps a login typed on the phone. A new one asks the owner before others use it, as every new login does.
// A login that is there gets the password and nothing else; its earlier one stays among the earlier values.
func (s *Service) AutofillSave(ctx context.Context, in AutofillTyped, by StashActor) (string, error) {
	if in.Password == "" || (in.App == "") == (in.Site == "") || in.App != "" && in.Cert == "" {
		return "", ErrInvalid
	}
	id, at := in.Into, Place{App: in.At}
	if in.Site != "" {
		at = Place{Site: in.Site}
	}
	typed := mark{change: "read", summary: typedSummary, used: PartPassword, place: at}
	err := s.st.Tx(ctx, func(q *db.Queries) error {
		if id != "" {
			r, err := s.getIn(ctx, q, id)
			if err != nil {
				return err
			}
			if r.Own == 1 || r.Kind != string(KindLogin) || r.Ref != "" || r.ByKind == byClient || !boundTo(r).usableAt(in.At) {
				return ErrClosed
			}
			if err := s.updateSignIn(ctx, q, r, SignIn{Password: in.Password}, by); err != nil {
				return err
			}
			if err := s.noted(ctx, q, id, by, typed); err != nil || in.BindTarget == "" || in.Cert == "" {
				return err
			}
			return q.StashBindAppCert(ctx, db.StashBindAppCertParams{EntryID: id, Target: in.BindTarget, Cert: in.Cert})
		}
		create := StashInput{Kind: KindLogin, Name: in.Name, Username: textcap.Line(in.Username, 300), Value: &in.Password, Literal: true}
		if in.App != "" {
			if _, _, ok := deviceapi.ParseAppTarget(in.App); !ok {
				return ErrInvalid
			}
			create.Apps = []string{in.App}
		} else {
			create.Sites = []string{in.Site}
		}
		var err error
		if id, err = s.create(ctx, q, create, by); err != nil {
			return err
		}
		if err := s.noted(ctx, q, id, by, typed); err != nil || in.App == "" {
			return err
		}
		return q.StashBindAppCert(ctx, db.StashBindAppCertParams{EntryID: id, Target: in.App, Cert: in.Cert})
	})
	if err != nil {
		return "", err
	}
	return id, nil
}
