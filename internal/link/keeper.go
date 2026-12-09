package link

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/popcan-app/contracts/dns"
	"github.com/popcan-app/contracts/id"
	"github.com/popcan-app/contracts/sign"

	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/store/db"
)

var (
	ErrHasIdentity = errors.New("link: this server already has a popcan.app ID")
	errDamaged     = errors.New("link: the ID's Stash entry is gone or no longer matches")
)

const (
	PhraseWordCount   = "wordCount"
	PhraseUnknownWord = "unknownWord"
	PhraseChecksum    = "checksum"

	keeperReader = "popcan.app"
	keeperName   = "popcan.app ID"
)

type PhraseError struct {
	Reason   string
	Position int
}

func (e *PhraseError) Error() string { return "link: recovery phrase refused (" + e.Reason + ")" }

func phraseError(err error) error {
	if w, ok := errors.AsType[*id.UnknownWordError](err); ok {
		return &PhraseError{Reason: PhraseUnknownWord, Position: w.Position}
	}
	if errors.Is(err, id.ErrChecksum) {
		return &PhraseError{Reason: PhraseChecksum}
	}
	return &PhraseError{Reason: PhraseWordCount}
}

type IdentityStore interface {
	Identity
	Create(ctx context.Context, replace bool) (phrase string, popID string, err error)
	Restore(ctx context.Context, phrase string, replace bool) (popID string, err error)
	Forget(ctx context.Context) error
}

type Keeper struct {
	q    *db.Queries
	sec  secrets.Store
	rand io.Reader
	now  func() time.Time

	mu     sync.Mutex
	cached *id.Identity
	dnsFor string
	dnsKey ed25519.PrivateKey
}

func NewKeeper(q *db.Queries, sec secrets.Store, r io.Reader, now func() time.Time) *Keeper {
	if r == nil {
		r = rand.Reader
	}
	if now == nil {
		now = time.Now
	}
	return &Keeper{q: q, sec: sec, rand: r, now: now}
}

func (k *Keeper) Signer(ctx context.Context) (sign.Signer, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.cached != nil {
		return k.cached, nil
	}
	row, err := k.q.LinkIdentityGet(ctx)
	if err != nil {
		return nil, ErrNoIdentity
	}
	ident, err := k.open(ctx, row)
	if err != nil {
		return nil, ErrNoIdentity
	}
	k.cached = ident
	return ident, nil
}

func (k *Keeper) DNSKey(ctx context.Context) (ed25519.PrivateKey, error) {
	s, err := k.Signer(ctx)
	if err != nil {
		return nil, err
	}
	ident, ok := s.(*id.Identity)
	if !ok {
		return nil, ErrNoIdentity
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.dnsFor == ident.ID() && k.dnsKey != nil {
		return k.dnsKey, nil
	}
	key, err := dns.DeriveKey(ident.Mnemonic())
	if err != nil {
		return nil, ErrNoIdentity
	}
	k.dnsFor, k.dnsKey = ident.ID(), key
	return key, nil
}

func (k *Keeper) open(ctx context.Context, row db.LinkIdentity) (*id.Identity, error) {
	phrase, err := k.sec.Value(ctx, row.SecretID, keeperReader)
	if errors.Is(err, secrets.ErrNotFound) {
		return nil, errDamaged
	}
	if err != nil {
		return nil, ErrNoIdentity
	}
	ident, err := id.FromMnemonic(phrase)
	if err != nil || ident.ID() != row.PopID {
		return nil, errDamaged
	}
	return ident, nil
}

func (k *Keeper) Create(ctx context.Context, replace bool) (string, string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := k.vacant(ctx, replace); err != nil {
		return "", "", err
	}
	ident, err := id.Generate(k.rand)
	if err != nil {
		return "", "", ErrFetch
	}
	if err := k.keep(ctx, ident); err != nil {
		return "", "", err
	}
	return ident.Mnemonic(), ident.ID(), nil
}

func (k *Keeper) Restore(ctx context.Context, phrase string, replace bool) (string, error) {
	if len(phrase) > id.MaxPhrase {
		return "", &PhraseError{Reason: PhraseWordCount}
	}
	ident, err := id.FromMnemonic(phrase)
	if err != nil {
		return "", phraseError(err)
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := k.vacant(ctx, replace); err != nil {
		return "", err
	}
	if err := k.keep(ctx, ident); err != nil {
		return "", err
	}
	return ident.ID(), nil
}

func (k *Keeper) Forget(ctx context.Context) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.cached = nil
	row, err := k.q.LinkIdentityGet(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := k.q.LinkIdentityDelete(ctx); err != nil {
		return err
	}
	return k.sec.Delete(ctx, row.SecretID)
}

func (k *Keeper) vacant(ctx context.Context, replace bool) error {
	if replace {
		return nil
	}
	row, err := k.q.LinkIdentityGet(ctx)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil
	case err != nil:
		return err
	}
	switch _, err := k.open(ctx, row); {
	case errors.Is(err, errDamaged):
		return nil
	case err != nil:
		return err
	}
	return ErrHasIdentity
}

func (k *Keeper) keep(ctx context.Context, ident *id.Identity) error {
	old, oldErr := k.q.LinkIdentityGet(ctx)
	secretID, err := k.sec.Put(ctx, "", secrets.Secret{
		Kind:    secrets.KindKey,
		Name:    keeperName,
		Value:   ident.Mnemonic(),
		Note:    "Recovery phrase of this server's popcan.app ID " + id.Short(ident.ID()),
		Private: true,
	})
	if err != nil {
		return err
	}
	if err := k.q.LinkIdentityPut(ctx, db.LinkIdentityPutParams{SecretID: secretID, PopID: ident.ID(), CreatedAt: k.now().Unix()}); err != nil {
		_ = k.sec.Delete(ctx, secretID)
		return err
	}
	k.cached = ident
	if oldErr == nil && old.SecretID != secretID {
		_ = k.sec.Delete(ctx, old.SecretID)
	}
	return nil
}
