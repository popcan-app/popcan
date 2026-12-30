package link

import (
	"context"
	"crypto/hpke"
	"crypto/rand"
	"database/sql"
	"errors"
	"io"
	"sync"
	"time"

	"github.com/popcan-app/contracts/id"
	"github.com/popcan-app/contracts/sign"
	"github.com/popcan-app/contracts/tickets"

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
	// Begin makes an ID on a server that has none, and leaves one alone that cannot be opened.
	Begin(ctx context.Context) error
	Words(ctx context.Context) (phrase string, popID string, err error)
	KeepWords(ctx context.Context) error
	Forget(ctx context.Context) error
	// Former signs for an ID this server had before, while something is owed under it.
	Former(ctx context.Context, popID string) (sign.Signer, error)
	// TicketKey opens the boxes of support for the present ID.
	TicketKey(ctx context.Context) (popID string, key hpke.PrivateKey, err error)
	// Settle forgets the words of earlier IDs under which nothing is owed any more.
	Settle(ctx context.Context) error
}

type Keeper struct {
	q    *db.Queries
	sec  secrets.Store
	rand io.Reader
	now  func() time.Time
	// Owed says that something has to be signed by an ID after it left. Its words stay in Stash until then.
	Owed func(ctx context.Context, popID string) bool

	mu     sync.Mutex
	cached *id.Identity
	// ticketKey belongs to ticketID.
	ticketKey hpke.PrivateKey
	ticketID  string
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
	ident, err := k.present(ctx)
	if err != nil {
		return nil, err
	}
	return ident, nil
}

func (k *Keeper) TicketKey(ctx context.Context) (string, hpke.PrivateKey, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	ident, err := k.present(ctx)
	if err != nil {
		return "", nil, err
	}
	if k.ticketKey == nil || k.ticketID != ident.ID() {
		key, err := tickets.ServerKey(ident.Mnemonic())
		if err != nil {
			return "", nil, ErrNoIdentity
		}
		k.ticketKey, k.ticketID = key, ident.ID()
	}
	return k.ticketID, k.ticketKey, nil
}

func (k *Keeper) present(ctx context.Context) (*id.Identity, error) {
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
	return ident.ID(), k.KeepWords(ctx)
}

func (k *Keeper) Begin(ctx context.Context) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, err := k.q.LinkIdentityGet(ctx); !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	ident, err := id.Generate(k.rand)
	if err != nil {
		return err
	}
	return k.keep(ctx, ident)
}

func (k *Keeper) Words(ctx context.Context) (string, string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	row, err := k.q.LinkIdentityGet(ctx)
	if err != nil {
		return "", "", ErrNoIdentity
	}
	ident, err := k.open(ctx, row)
	if err != nil {
		return "", "", ErrNoIdentity
	}
	return ident.Mnemonic(), ident.ID(), nil
}

func (k *Keeper) KeepWords(ctx context.Context) error {
	n, err := k.q.LinkIdentityKeepWords(ctx, k.now().Unix())
	if err == nil && n == 0 {
		return ErrNoIdentity
	}
	return err
}

func (k *Keeper) Forget(ctx context.Context) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.cached, k.ticketKey, k.ticketID = nil, nil, ""
	row, err := k.q.LinkIdentityGet(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := k.leave(ctx, row); err != nil {
		return err
	}
	if err := k.q.LinkIdentityDelete(ctx); err != nil {
		return err
	}
	return k.settle(ctx)
}

func (k *Keeper) leave(ctx context.Context, row db.LinkIdentity) error {
	return k.q.LinkFormerPut(ctx, db.LinkFormerPutParams{PopID: row.PopID, SecretID: row.SecretID})
}

func (k *Keeper) Former(ctx context.Context, popID string) (sign.Signer, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	row, err := k.q.LinkFormerGet(ctx, popID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoIdentity
	}
	if err != nil {
		return nil, err
	}
	phrase, err := k.sec.Value(ctx, row.SecretID, keeperReader)
	if errors.Is(err, secrets.ErrNotFound) {
		return nil, ErrNoIdentity
	}
	if err != nil {
		return nil, err
	}
	ident, err := id.FromMnemonic(phrase)
	if err != nil || ident.ID() != popID {
		return nil, ErrNoIdentity
	}
	return ident, nil
}

func (k *Keeper) Settle(ctx context.Context) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.settle(ctx)
}

func (k *Keeper) settle(ctx context.Context) error {
	rows, err := k.q.LinkFormerList(ctx)
	if err != nil || len(rows) == 0 {
		return err
	}
	now, err := k.q.LinkIdentityGet(ctx)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	var errs []error
	for _, f := range rows {
		if f.PopID != now.PopID {
			if k.Owed != nil && k.Owed(ctx, f.PopID) {
				continue
			}
			if _, err := k.q.LinkDeletionGet(ctx, f.PopID); !errors.Is(err, sql.ErrNoRows) {
				continue
			}
		}
		if f.SecretID != now.SecretID {
			if err := k.sec.Delete(ctx, f.SecretID); err != nil && !errors.Is(err, secrets.ErrNotFound) {
				errs = append(errs, err)
				continue
			}
		}
		errs = append(errs, k.q.LinkFormerDelete(ctx, f.PopID))
	}
	return errors.Join(errs...)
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
	old, err := k.q.LinkIdentityGet(ctx)
	replaces := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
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
	if replaces {
		if err := k.leave(ctx, old); err != nil {
			_ = k.sec.Delete(ctx, secretID)
			return err
		}
	}
	if err := k.q.LinkIdentityPut(ctx, db.LinkIdentityPutParams{SecretID: secretID, PopID: ident.ID(), CreatedAt: k.now().Unix()}); err != nil {
		_ = k.sec.Delete(ctx, secretID)
		return err
	}
	k.cached = ident
	_ = k.settle(ctx)
	return nil
}
