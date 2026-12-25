package vault

import (
	"context"
	"database/sql"
	"slices"
	"strconv"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/store/db"
)

// ForgetProfile takes a removed profile, whose number the phone may use again, out of the logins, with its slots. The
// logins stay. One with a passkey that was for this profile alone becomes one for the main profile alone: a passkey of a
// login without an app is offered in every profile.
func (s *Service) ForgetProfile(ctx context.Context, user int) error {
	if user <= 0 {
		return nil
	}
	copies, keyed := "%@"+strconv.Itoa(user), false
	err := s.st.Tx(ctx, func(q *db.Queries) error {
		rows, err := q.StashOfApps(ctx, copies)
		if err != nil {
			return err
		}
		for _, r := range rows {
			var gone []string
			left := slices.DeleteFunc(listOf(r.Apps), func(a string) bool {
				pkg, u, _, ok := loginApp(a)
				if ok && u == user {
					gone = append(gone, pkg)
				}
				return ok && u == user
			})
			if len(gone) == 0 {
				continue
			}
			if len(left) == 0 {
				if err := q.StashSlotsEmpty(ctx, db.StashSlotsEmptyParams{UpdatedAt: s.now().Unix(), EntryID: sql.NullString{String: r.ID, Valid: true}}); err != nil {
					return err
				}
				if r.Passkeys > 0 {
					for _, pkg := range gone {
						left = append(left, deviceapi.FormatAppTarget(pkg, 0)+mainOnly)
					}
				}
			}
			keyed = keyed || r.Passkeys > 0
			if err := q.StashSetApps(ctx, db.StashSetAppsParams{Apps: jsonOf(left), UpdatedAt: s.now().Unix(), ID: r.ID}); err != nil {
				return err
			}
			if err := s.history(ctx, q, r.ID, StashActor{Kind: byOwner}, "edit", "An app went with its Android profile"); err != nil {
				return err
			}
		}
		if err := q.StashCertsForget(ctx, copies); err != nil {
			return err
		}
		return q.StashSlotsForget(ctx, int64(user))
	})
	if err == nil && keyed {
		s.notifyPasskey()
	}
	return err
}
