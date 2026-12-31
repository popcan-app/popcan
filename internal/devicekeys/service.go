package devicekeys

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	maxName   = 80
	maxValue  = 128
	usedEvery = time.Minute
)

type Deps struct {
	Store *store.Store
	Apps  Apps
	// Ended hears of a key that ended, and looks at every connection that is still open.
	Ended func(ctx context.Context)
	Now   func() time.Time
}

type Keys struct{ d Deps }

var _ Service = (*Keys)(nil)

func New(d Deps) *Keys { return &Keys{d: d} }

func ownerOr(person string) sql.NullString {
	return sql.NullString{String: person, Valid: person != ""}
}

func text(s string) sql.NullString { return sql.NullString{String: s, Valid: true} }

// may refuses a member an app they may not open, as if there was none.
func may(ctx context.Context, q *db.Queries, person, app string) error {
	if a, err := q.ServerAppGet(ctx, app); errors.Is(err, sql.ErrNoRows) || err == nil && a.State == "removed" {
		return ErrNotFound
	} else if err != nil || person == "" {
		return err
	}
	who, err := q.PersonsOfApp(ctx, app)
	if err == nil && !slices.Contains(who, person) {
		return ErrNotFound
	}
	return err
}

func keysOf(ctx context.Context, q *db.Queries, person, app string) ([]db.DeviceKeysOfAppRow, error) {
	all, err := q.DeviceKeysOfApp(ctx, text(app))
	if person != "" {
		all = slices.DeleteFunc(all, func(k db.DeviceKeysOfAppRow) bool { return k.Person.String != person })
	}
	return all, err
}

func (k *Keys) List(ctx context.Context, person, app string) (DeviceKeys, error) {
	if err := may(ctx, k.d.Store.Q, person, app); err != nil {
		return DeviceKeys{}, err
	}
	facts, err := k.d.Apps.ForKeys(ctx, app)
	if err != nil {
		return DeviceKeys{}, err
	}
	rows, err := keysOf(ctx, k.d.Store.Q, person, app)
	if err != nil {
		return DeviceKeys{}, err
	}
	out := DeviceKeys{Keys: []DeviceKey{}, Address: facts.Address, Header: Header, Phones: facts.Phones}
	for _, r := range rows {
		out.Keys = append(out.Keys, DeviceKey{ID: r.ID, Name: r.Name, Person: r.Holder, Created: r.CreatedAt, Used: r.UsedAt})
	}
	return out, nil
}

func (k *Keys) Create(ctx context.Context, person, session, app, name string) (NewDeviceKey, error) {
	if name = textcap.Line(name, maxName); name == "" {
		return NewDeviceKey{}, ErrInvalid
	}
	if _, err := k.d.Apps.ForKeys(ctx, app); err != nil {
		return NewDeviceKey{}, err
	}
	value, err := auth.NewToken(Prefix)
	if err != nil {
		return NewDeviceKey{}, err
	}
	hash, now := auth.HashToken(value), k.d.Now().Unix()
	made := DeviceKey{ID: "key_" + hash[:16], Name: name, Created: now}
	err = k.d.Store.Tx(ctx, func(q *db.Queries) error {
		if err := may(ctx, q, person, app); err != nil {
			return err
		}
		all, err := q.DeviceKeysOfApp(ctx, text(app))
		if err != nil {
			return err
		}
		own := 0
		for _, r := range all {
			if r.Person == ownerOr(person) {
				own++
			}
		}
		if own >= MaxKeys {
			return ErrLimit
		}
		if person != "" {
			ss, err := q.PersonSessionGet(ctx, db.PersonSessionGetParams{TokenHash: auth.HashToken(session), Now: now})
			if errors.Is(err, sql.ErrNoRows) || err == nil && ss.Person != person {
				return auth.ErrUnauthorized
			}
			if err != nil {
				return err
			}
			who, err := q.PersonGet(ctx, person)
			if err != nil {
				return err
			}
			made.Person = who.Name
		}
		return q.DeviceKeyCreate(ctx, db.DeviceKeyCreateParams{ID: made.ID, Purpose: string(ForApp), App: text(app), Person: ownerOr(person), Name: name, Hash: hash, Now: now})
	})
	if err != nil {
		return NewDeviceKey{}, err
	}
	return NewDeviceKey{Key: made, Value: value}, nil
}

func (k *Keys) End(ctx context.Context, person, app, id string) error {
	n, err := k.d.Store.Q.DeviceKeyDelete(ctx, db.DeviceKeyDeleteParams{ID: id, App: text(app), Person: person})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	if k.d.Ended != nil {
		k.d.Ended(context.WithoutCancel(ctx))
	}
	return nil
}

// OpenApp answers whose key this is, or ErrWrong. Whether that person may still open the app is asked by StillOpen.
func (k *Keys) OpenApp(ctx context.Context, app, value string) (Holder, error) {
	if !strings.HasPrefix(value, Prefix) || len(value) > maxValue {
		return Holder{}, ErrWrong
	}
	row, err := k.d.Store.Q.DeviceKeyForApp(ctx, db.DeviceKeyForAppParams{Hash: auth.HashToken(value), App: text(app)})
	if errors.Is(err, sql.ErrNoRows) {
		return Holder{}, ErrWrong
	}
	if err != nil {
		return Holder{}, err
	}
	if err := k.StillOpen(ctx, app, row.ID); err != nil {
		return Holder{}, err
	}
	if now := k.d.Now().Unix(); now-row.UsedAt >= int64(usedEvery/time.Second) {
		_ = k.d.Store.Q.DeviceKeyUsed(ctx, db.DeviceKeyUsedParams{Now: now, ID: row.ID})
	}
	return Holder{ID: row.ID, Person: row.Person.String}, nil
}

// StillOpen answers ErrWrong once the key ended or its person may no longer open the app.
func (k *Keys) StillOpen(ctx context.Context, app, id string) error {
	open, err := k.d.Store.Q.DeviceKeyMay(ctx, db.DeviceKeyMayParams{ID: id, App: text(app)})
	if err == nil && open == 0 {
		return ErrWrong
	}
	return err
}
