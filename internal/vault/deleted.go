package vault

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

// KeepDeleted is how long a deleted entry can be brought back.
const KeepDeleted = 30 * 24 * time.Hour

const maxDeleted = 1000

// StashDeleted is an entry in "Recently deleted".
type StashDeleted struct {
	StashSummary
	DeletedAt int64 `json:"deletedAt"`
	GoneAt    int64 `json:"goneAt" doc:"When it is deleted for good"`
}

func live(r db.StashEntry) bool { return r.DeletedAt == 0 && r.JoinedInto == "" }

// any reads an entry that is deleted or joined into another as well.
func (s *Service) any(ctx context.Context, q *db.Queries, id string) (db.StashEntry, error) {
	r, err := q.StashGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return db.StashEntry{}, ErrNotFound
	}
	return r, err
}

// Delete puts an entry of the owner's list into "Recently deleted" and deletes one of Popcan itself for good.
func (s *Service) Delete(ctx context.Context, id string, by StashActor) error {
	r, err := s.get(ctx, id)
	if err != nil {
		return err
	}
	if r.Own == 1 {
		n, err := s.st.Q.StashDelete(ctx, id)
		if err == nil && n == 0 {
			return ErrNotFound
		}
		return err
	}
	err = s.st.Tx(ctx, func(q *db.Queries) error { return s.bin(ctx, q, id, by, "Deleted") })
	if err == nil && r.Passkeys > 0 {
		s.notifyPasskey()
	}
	return err
}

func (s *Service) bin(ctx context.Context, q *db.Queries, id string, by StashActor, summary string) error {
	now := s.now().Unix()
	n, err := q.StashSetDeleted(ctx, db.StashSetDeletedParams{At: now, ID: id})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	if err := q.StashEmptySlots(ctx, db.StashEmptySlotsParams{At: now, ID: id}); err != nil {
		return err
	}
	return s.history(ctx, q, id, by, "edit", summary)
}

// Deleted lists what can still be brought back, the last deleted first.
func (s *Service) Deleted(ctx context.Context) ([]StashDeleted, error) {
	rows, err := s.st.Q.StashDeleted(ctx, maxDeleted)
	if err != nil {
		return nil, err
	}
	out := make([]StashDeleted, 0, len(rows))
	for _, r := range rows {
		out = append(out, StashDeleted{
			StashSummary: summaryOf(db.StashListRow{
				ID: r.ID, Kind: r.Kind, Name: r.Name, Slug: r.Slug, Username: r.Username, Email: r.Email, Ref: r.Ref, Access: r.Access, HasPassword: r.HasPassword,
				HasCode: r.HasCode, Passkeys: r.Passkeys, ByKind: r.ByKind, ByName: r.ByName, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, Unplaced: r.Unplaced,
			}),
			DeletedAt: r.DeletedAt, GoneAt: r.DeletedAt + int64(KeepDeleted/time.Second),
		})
	}
	return out, nil
}

func (s *Service) deletedEntry(ctx context.Context, q *db.Queries, id string) (db.StashEntry, error) {
	r, err := s.any(ctx, q, id)
	if err != nil {
		return r, err
	}
	if r.Own == 1 || r.DeletedAt == 0 || r.JoinedInto != "" {
		return r, ErrNotFound
	}
	return r, nil
}

func (s *Service) Restore(ctx context.Context, id string, by StashActor) (StashEntry, error) {
	var had bool
	err := s.st.Tx(ctx, func(q *db.Queries) error {
		r, err := s.deletedEntry(ctx, q, id)
		if err != nil {
			return err
		}
		had = r.Passkeys > 0
		if _, err := q.StashSetDeleted(ctx, db.StashSetDeletedParams{At: 0, ID: id}); err != nil {
			return err
		}
		return s.history(ctx, q, id, by, "edit", "Restored")
	})
	if err != nil {
		return StashEntry{}, err
	}
	if had {
		s.notifyPasskey()
	}
	return s.Get(ctx, id)
}

// Purge deletes for good what is in "Recently deleted", with everything joined into it.
func (s *Service) Purge(ctx context.Context, id string) error {
	return s.st.Tx(ctx, func(q *db.Queries) error {
		if _, err := s.deletedEntry(ctx, q, id); err != nil {
			return err
		}
		return s.purge(ctx, q, id)
	})
}

func (s *Service) purge(ctx context.Context, q *db.Queries, id string) error {
	parts, err := q.StashParts(ctx, id)
	if err != nil {
		return err
	}
	for _, p := range parts {
		if err := s.purge(ctx, q, p.ID); err != nil {
			return err
		}
	}
	_, err = q.StashDelete(ctx, id)
	return err
}

// PurgeOld deletes for good what was deleted longer ago than KeepDeleted.
func (s *Service) PurgeOld(ctx context.Context) error {
	return s.st.Tx(ctx, func(q *db.Queries) error {
		old, err := q.StashOverdue(ctx, s.now().Add(-KeepDeleted).Unix())
		if err != nil {
			return err
		}
		for _, id := range old {
			if err := s.purge(ctx, q, id); err != nil {
				return err
			}
		}
		return nil
	})
}

// RemovePasskey takes one passkey off a login. It goes to "Recently deleted" as a login of its own.
func (s *Service) RemovePasskey(ctx context.Context, id, passkey string, by StashActor) error {
	err := s.st.Tx(ctx, func(q *db.Queries) error {
		r, err := s.getIn(ctx, q, id)
		if err != nil {
			return err
		}
		if r.Own == 1 {
			return ErrNotFound
		}
		keys, err := q.StashPasskeysOf(ctx, id)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(keys, func(k db.StashPasskey) bool { return k.ID == passkey })
		if i < 0 {
			return ErrNotFound
		}
		k := keys[i]
		slug, err := s.uniqueSlug(ctx, q, Slugify(r.Name), "")
		if err != nil {
			return err
		}
		now, out := s.now().Unix(), ids.New("stash_")
		sealed, err := s.sealSecret(out, secret{})
		if err != nil {
			return err
		}
		if err := q.StashInsert(ctx, db.StashInsertParams{
			ID: out, Kind: string(KindLogin), Name: textcap.Line(r.Name, 200), Slug: slug, Username: k.Username, Sealed: sealed, Meta: "{}", Access: r.Access, NoClients: r.NoClients,
			Sites: jsonOf([]string{k.RpID}), Apps: r.Apps, Unplaced: r.Unplaced, Devices: "[]", ByKind: by.Kind, ByName: by.Name, CreatedAt: k.CreatedAt, UpdatedAt: now,
		}); err != nil {
			return err
		}
		if err := s.movePasskeys(ctx, q, id, out, []string{k.ID}); err != nil {
			return err
		}
		if err := s.touch(ctx, q, id, by, "Passkey removed"); err != nil {
			return err
		}
		return s.bin(ctx, q, out, by, "Deleted")
	})
	if err == nil {
		s.notifyPasskey()
	}
	return err
}

func (s *Service) movePasskeys(ctx context.Context, q *db.Queries, from, to string, keys []string) error {
	for _, k := range keys {
		if _, err := q.StashPasskeyMove(ctx, db.StashPasskeyMoveParams{Into: to, ID: k, Source: from}); err != nil {
			return err
		}
	}
	return errors.Join(q.StashCountPasskeys(ctx, from), q.StashCountPasskeys(ctx, to))
}

func (s *Service) touch(ctx context.Context, q *db.Queries, id string, by StashActor, summary string) error {
	if err := q.StashTouch(ctx, db.StashTouchParams{ByKind: by.Kind, ByName: by.Name, UpdatedAt: s.now().Unix(), ID: id}); err != nil {
		return err
	}
	return s.history(ctx, q, id, by, "edit", summary)
}
