package vault

import (
	"context"
	"slices"
	"strconv"

	"github.com/popcan-app/popcan/internal/store/db"
)

// ForgetProfile takes a removed profile, whose number the phone may use again, out of the logins, with its slots. The
// logins stay. One that was for this profile alone is used nowhere until the owner chooses an app for it.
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
			had := listOf(r.Apps)
			left := slices.DeleteFunc(slices.Clone(had), func(a string) bool {
				_, u, _, ok := loginApp(a)
				return ok && u == user
			})
			if len(left) == len(had) {
				continue
			}
			if len(left) == 0 {
				if err := q.StashEmptySlots(ctx, db.StashEmptySlotsParams{At: s.now().Unix(), ID: r.ID}); err != nil {
					return err
				}
			}
			keyed = keyed || r.Passkeys > 0
			if err := q.StashSetApps(ctx, db.StashSetAppsParams{Apps: jsonOf(left), Unplaced: b2i(len(left) == 0), UpdatedAt: s.now().Unix(), ID: r.ID}); err != nil {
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
