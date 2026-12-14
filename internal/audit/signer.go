package audit

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/popcan-app/popcan/internal/store/db"
)

type dbSigner struct {
	key ed25519.PrivateKey
}

func (s dbSigner) PublicKey() ed25519.PublicKey {
	return s.key.Public().(ed25519.PublicKey)
}

func (s dbSigner) Sign(msg []byte) []byte {
	return ed25519.Sign(s.key, msg)
}

func OpenSigner(ctx context.Context, q *db.Queries, now func() time.Time) (Signer, error) {
	if now == nil {
		now = time.Now
	}
	seed, err := q.GetEndpoint(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		seed = make([]byte, ed25519.SeedSize)
		if _, err := rand.Read(seed); err != nil {
			return nil, err
		}
		if err := q.PutEndpoint(ctx, db.PutEndpointParams{Seed: seed, CreatedAt: now().Unix()}); err != nil {
			return nil, err
		}
		seed, err = q.GetEndpoint(ctx)
	}
	if err != nil {
		return nil, err
	}
	if len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("audit: endpoint seed has %d bytes", len(seed))
	}
	return dbSigner{key: ed25519.NewKeyFromSeed(seed)}, nil
}
