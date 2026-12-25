package app

import (
	"context"
	"errors"
	"time"
)

var errNoBackup = errors.New("the backup did not finish")

// tidyStash joins what is certainly one login, after a backup, and deletes for good what was deleted long ago.
func (a *App) tidyStash(ctx context.Context) {
	tidied := false
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		if !tidied {
			n, err := a.Surfaces.Stash.Tidy(ctx, func(ctx context.Context) error {
				b, err := a.Surfaces.Backups.Create(ctx, "manual")
				if err == nil && b.Status != "done" {
					err = errNoBackup
				}
				return err
			})
			tidied = err == nil
			if err != nil {
				a.Log.Warn("logins of Stash were not joined, will try again", "err", err)
			} else if n > 0 {
				a.Log.Info("logins of Stash were joined", "count", n)
			}
		}
		if err := a.Surfaces.Stash.PurgeOld(ctx); err != nil && ctx.Err() == nil {
			a.Log.Warn("old deleted entries of Stash were kept", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
