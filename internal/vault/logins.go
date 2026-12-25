package vault

import (
	"context"

	"github.com/popcan-app/popcan/internal/store/db"
)

// Access is who may use an entry.
type Access string

const (
	// AccessMe keeps an entry for the owner alone.
	AccessMe Access = "me"
	// AccessAsk lets others use it after asking the owner every time.
	AccessAsk Access = "ask"
	// AccessAll lets agents, skills and clients use it.
	AccessAll Access = "all"

	partPasskey   = "passkey"
	maxPasskeysOf = 50
)

func (a Access) valid() bool { return a == AccessMe || a == AccessAsk || a == AccessAll }

// StashPasskey is one passkey of a login, without its key.
type StashPasskey struct {
	ID        string `json:"id"`
	Site      string `json:"site"`
	Username  string `json:"username,omitempty"`
	CreatedAt int64  `json:"createdAt"`
	LastUsed  int64  `json:"lastUsed,omitempty" doc:"In milliseconds"`
	Mark      string `json:"mark,omitempty" enum:"older,replaced" doc:"older: there is a newer one for the same account that was not used yet; replaced: the newer one has signed in"`
}

func (s secret) hasValue(ref string) bool { return s.Value != "" || ref != "" }

func (s secret) hasSeed() bool { return s.Seed != "" || s.SeedRef != "" }

func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func rowOf(r db.StashEntry) db.StashListRow {
	return db.StashListRow{
		ID: r.ID, Kind: r.Kind, Name: r.Name, Slug: r.Slug, Username: r.Username, Email: r.Email, Ref: r.Ref, Access: r.Access, HasPassword: r.HasPassword,
		HasCode: r.HasCode, Passkeys: r.Passkeys, ByKind: r.ByKind, ByName: r.ByName, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, Unplaced: r.Unplaced,
	}
}

func (s *Service) passkeysOf(ctx context.Context, id string) ([]StashPasskey, error) {
	rows, err := s.st.Q.StashPasskeysOf(ctx, id)
	if err != nil {
		return nil, err
	}
	out := make([]StashPasskey, 0, len(rows))
	for _, r := range rows {
		out = append(out, StashPasskey{ID: r.ID, Site: r.RpID, Username: r.Username, CreatedAt: r.CreatedAt, LastUsed: r.LastUsed, Mark: r.Mark})
	}
	return out, nil
}

// Listed says whether the id is of an entry in the owner's list. Entries of Popcan itself are managed where they are used.
func (s *Service) Listed(ctx context.Context, id string) error {
	r, err := s.get(ctx, id)
	if err != nil {
		return err
	}
	if r.Own == 1 {
		return ErrNotFound
	}
	return nil
}

func (s *Service) addPasskey(ctx context.Context, q *db.Queries, entry string, p passkeyData, at int64) error {
	key, err := s.keys.Load()
	if err != nil {
		return err
	}
	used := p.LastUsed
	p.LastUsed = 0
	sealed, err := seal(key, p.CredentialID, []byte(jsonOf(p)))
	if err != nil {
		return err
	}
	if err := q.StashPasskeyAdd(ctx, db.StashPasskeyAddParams{ID: p.CredentialID, EntryID: entry, RpID: p.RPID, Username: p.UserName, Sealed: sealed, CreatedAt: at, LastUsed: used}); err != nil {
		return err
	}
	return q.StashCountPasskeys(ctx, entry)
}

// saveInto readies a login of the owner's list for another passkey.
func (s *Service) saveInto(ctx context.Context, q *db.Queries, id string, by StashActor) (db.StashEntry, error) {
	r, err := s.getIn(ctx, q, id)
	if err != nil {
		return r, err
	}
	if r.Own == 1 || r.Kind != string(KindLogin) {
		return r, ErrNotFound
	}
	if r.Passkeys >= maxPasskeysOf {
		return r, ErrFull
	}
	if err := q.StashTouch(ctx, db.StashTouchParams{ByKind: by.Kind, ByName: by.Name, UpdatedAt: s.now().Unix(), ID: id}); err != nil {
		return r, err
	}
	return r, s.history(ctx, q, id, by, "value", "Passkey added")
}
