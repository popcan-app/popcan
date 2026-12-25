package serverapps

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

// StoredFiles keeps the files in the database: the newest ones and those of every plan that is still there.
type StoredFiles struct{ Store *store.Store }

var _ Files = StoredFiles{}

func (s StoredFiles) Put(ctx context.Context, app string, f ServerAppFiles, _ By) (string, error) {
	b, err := json.Marshal(f)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	tree := hex.EncodeToString(sum[:])
	return tree, s.Store.Tx(ctx, func(q *db.Queries) error {
		if err := q.ServerAppFilesPut(ctx, db.ServerAppFilesPutParams{App: app, Tree: tree, Files: string(b)}); err != nil {
			return err
		}
		_, err := q.ServerAppFilesPrune(ctx, db.ServerAppFilesPruneParams{App: app, Newest: tree})
		return err
	})
}

func (s StoredFiles) Get(ctx context.Context, app, tree string) (ServerAppFiles, error) {
	var out ServerAppFiles
	var b string
	var err error
	if tree == "" {
		b, err = s.Store.Q.ServerAppFilesNewest(ctx, app)
	} else {
		b, err = s.Store.Q.ServerAppFilesGet(ctx, db.ServerAppFilesGetParams{App: app, Tree: tree})
	}
	if errors.Is(err, sql.ErrNoRows) {
		return out, ErrNotFound
	}
	if err != nil {
		return out, err
	}
	return out, json.Unmarshal([]byte(b), &out)
}

func (s StoredFiles) Remove(ctx context.Context, app string) error {
	return s.Store.Q.ServerAppFilesDelete(ctx, app)
}
