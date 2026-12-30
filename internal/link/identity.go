package link

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"slices"
	"time"

	"github.com/popcan-app/contracts/export"
	"github.com/popcan-app/contracts/id"
	"github.com/popcan-app/contracts/paytoken"
	"github.com/popcan-app/contracts/sign"

	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	exportLifetime = export.Lifetime
	seedSize       = 32
	payTTL         = paytoken.MaxTTL
)

func shortID(popID string) string { return id.Short(popID) }

type LinkPayLink struct {
	URL       string   `json:"url"`
	Scope     []string `json:"scope"`
	ExpiresAt int64    `json:"expiresAt"`
}

func (s *Service) PayLink(ctx context.Context, scope []string) (LinkPayLink, error) {
	if !s.opt.Switches(ctx).Enabled {
		return LinkPayLink{}, ErrOff
	}
	if len(scope) == 0 {
		scope = []string{paytoken.ScopeCheckout}
	}
	scope = slices.Clone(scope)
	slices.Sort(scope)
	if len(slices.Compact(scope)) != len(scope) {
		return LinkPayLink{}, ErrInput
	}
	b, _ := s.current(ctx)
	if b == nil || b.Support.SiteURL == "" {
		return LinkPayLink{}, ErrNotFound
	}
	site, err := url.Parse(b.Support.SiteURL)
	if err != nil || site.Scheme != "https" || site.Hostname() == "" || site.User != nil {
		return LinkPayLink{}, ErrNotFound
	}
	signer, err := s.signer(ctx)
	if err != nil {
		return LinkPayLink{}, err
	}
	nonce, err := s.nonce()
	if err != nil {
		return LinkPayLink{}, err
	}
	now := s.opt.Now()
	tok, err := paytoken.Issue(signer, site.Hostname(), scope, now, payTTL, nonce)
	if err != nil {
		return LinkPayLink{}, ErrInput
	}
	site.Fragment, site.RawFragment = "", ""
	return LinkPayLink{URL: site.String() + "#t=" + tok, Scope: scope, ExpiresAt: now.Truncate(time.Second).Add(payTTL).Unix()}, nil
}

func (s *Service) nonce() (string, error) {
	buf := make([]byte, 24)
	if _, err := io.ReadFull(s.opt.Rand, buf); err != nil {
		return "", ErrFetch
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func (s *Service) identityCall(ctx context.Context) (Switches, sign.Signer, error) {
	sw := s.opt.Switches(ctx)
	if !sw.Enabled {
		return sw, nil, ErrOff
	}
	if !s.pinned() {
		return sw, nil, ErrUnpinned
	}
	if s.opt.Fetch == nil {
		return sw, nil, ErrFetch
	}
	signer, err := s.signer(ctx)
	if err != nil {
		return sw, nil, err
	}
	if err := s.gate(); err != nil {
		return sw, nil, err
	}
	return sw, signer, nil
}

func (s *Service) DeleteID(ctx context.Context) error {
	sw, signer, err := s.identityCall(ctx)
	if err != nil {
		return err
	}
	sent := s.remote(s.opt.Fetch.Delete(ctx, sw.Portal, signer))
	if sent != nil && !errors.Is(sent, ErrDeleted) {
		return sent
	}
	if err := s.opt.Q.LinkDeletionAsk(ctx, db.LinkDeletionAskParams{PopID: signer.ID(), At: s.opt.Now().Unix()}); err != nil {
		return err
	}
	if sent != nil {
		// The next turn of internal/tickets hears the same and erases what is left here.
		if err := s.opt.Q.LinkDeletionTried(ctx, db.LinkDeletionTriedParams{PopID: signer.ID()}); err != nil {
			return err
		}
	}
	return errors.Join(sent, s.dropIDData(ctx))
}

func (s *Service) RequestExport(ctx context.Context) (int64, error) {
	sw, signer, err := s.identityCall(ctx)
	if err != nil {
		return 0, err
	}
	seed := make([]byte, seedSize)
	if _, err := io.ReadFull(s.opt.Rand, seed); err != nil {
		return 0, ErrFetch
	}
	priv, err := export.KEM().DeriveKeyPair(seed)
	if err != nil {
		return 0, ErrFetch
	}
	body, err := export.EncodeRequest(priv.PublicKey())
	if err != nil {
		return 0, ErrFetch
	}
	if err := s.remote(s.opt.Fetch.Export(ctx, sw.Portal, signer, body)); err != nil {
		return 0, err
	}
	now := s.opt.Now()
	if err := s.opt.Q.LinkExportPut(ctx, db.LinkExportPutParams{Recipient: export.RecipientHash(priv.PublicKey()), Seed: seed, CreatedAt: now.Unix()}); err != nil {
		return 0, err
	}
	if err := s.opt.Q.LinkExportPrune(ctx, now.Add(-exportLifetime).Unix()); err != nil {
		return 0, err
	}
	return now.Unix(), nil
}

func (s *Service) ReadExport(ctx context.Context) ([]byte, error) {
	sw, signer, err := s.identityCall(ctx)
	if err != nil {
		return nil, err
	}
	now := s.opt.Now()
	if err := s.opt.Q.LinkExportPrune(ctx, now.Add(-exportLifetime).Unix()); err != nil {
		return nil, err
	}
	if _, err := s.opt.Q.LinkExportLatest(ctx); err != nil {
		return nil, ErrNotFound
	}
	raw, err := s.opt.Fetch.ExportRead(ctx, sw.Portal, signer)
	if err != nil {
		return nil, s.remote(err)
	}
	if raw == nil {
		return nil, ErrNotFound
	}
	if len(raw) > export.MaxDocument {
		return nil, ErrDocument
	}
	doc, err := export.Open(s.opt.Root, raw, now, signer.ID())
	if err != nil {
		return nil, ErrDocument
	}
	row, err := s.opt.Q.LinkExportGet(ctx, db.LinkExportGetParams{Recipient: doc.Recipient, CreatedAt: now.Add(-exportLifetime).Unix()})
	if err != nil {
		return nil, ErrNotFound
	}
	priv, err := export.KEM().DeriveKeyPair(row.Seed)
	if err != nil {
		return nil, ErrDocument
	}
	plain, err := export.Decrypt(doc, priv)
	if err != nil {
		return nil, ErrDocument
	}
	return plain, nil
}

func (s *Service) MergeFrom(ctx context.Context, phrase string) error {
	sw, into, err := s.identityCall(ctx)
	if err != nil {
		return err
	}
	if len(phrase) > 1024 {
		return ErrInput
	}
	from, err := id.FromMnemonic(phrase)
	if err != nil || from.ID() == into.ID() {
		return ErrInput
	}
	nonce, err := s.nonce()
	if err != nil {
		return err
	}
	now := s.opt.Now().UTC().Truncate(time.Second)
	body, err := json.Marshal(sign.Merge{V: sign.MergeVersion, From: from.ID(), Into: into.ID(), At: now, Nonce: nonce})
	if err != nil {
		return ErrInput
	}
	return s.remote(s.opt.Fetch.Merge(ctx, sw.Portal, from, into, body))
}

type LinkID struct {
	ID      string `json:"id"`
	ShortID string `json:"shortId"`
}

type LinkCreatedID struct {
	ID      string `json:"id"`
	ShortID string `json:"shortId"`
	Phrase  string `json:"phrase"`
}

func (s *Service) keeper() (IdentityStore, error) {
	k, ok := s.opt.Identity.(IdentityStore)
	if !ok {
		return nil, ErrNoIdentity
	}
	return k, nil
}

func (s *Service) CreateID(ctx context.Context, replace bool) (LinkCreatedID, error) {
	k, err := s.keeper()
	if err != nil {
		return LinkCreatedID{}, err
	}
	phrase, popID, err := k.Create(ctx, replace)
	if err != nil {
		return LinkCreatedID{}, err
	}
	s.dropAfterSwitch(ctx)
	return LinkCreatedID{ID: popID, ShortID: shortID(popID), Phrase: phrase}, nil
}

func (s *Service) RestoreID(ctx context.Context, phrase string, replace bool) (LinkID, error) {
	k, err := s.keeper()
	if err != nil {
		return LinkID{}, err
	}
	popID, err := k.Restore(ctx, phrase, replace)
	if err != nil {
		return LinkID{}, err
	}
	s.dropAfterSwitch(ctx)
	return LinkID{ID: popID, ShortID: shortID(popID)}, nil
}

func (s *Service) ForgetID(ctx context.Context) error {
	k, err := s.keeper()
	if err != nil {
		return err
	}
	if err := k.Forget(ctx); err != nil {
		return err
	}
	return s.dropIDData(ctx)
}

func (s *Service) dropAfterSwitch(ctx context.Context) {
	if err := s.dropIDData(ctx); err != nil {
		s.opt.Log.Warn("popcan.app: the previous ID's cached data was not cleared", "err", err)
	}
}

func (s *Service) dropIDData(ctx context.Context) error {
	if s.opt.IDChanged != nil {
		defer s.opt.IDChanged(ctx)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state = nil
	if err := s.opt.Q.LinkDocumentDelete(ctx, kindState); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err := s.opt.Q.LinkExportsClear(ctx); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	return nil
}
