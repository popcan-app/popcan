package asks

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"time"

	"github.com/popcan-app/popcan/internal/askform"
	"github.com/popcan-app/popcan/internal/inbox"
)

// CodeTTL is how long a card may be answered after it was shown.
const CodeTTL = 15 * time.Minute

type code struct {
	sum    [sha256.Size]byte
	holder string
	until  time.Time
}

// Code makes the one code with which a card of holder's client answers this request. Showing the card again replaces it.
func (s *Service) Code(ctx context.Context, holder, id string) string {
	a, err := s.get(ctx, id)
	if err != nil || a.Status != StatusPending || holder == "" {
		return ""
	}
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return ""
	}
	v := base64.RawURLEncoding.EncodeToString(b)
	now := s.d.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, c := range s.codes {
		if !c.until.After(now) {
			delete(s.codes, k)
		}
	}
	s.codes[id] = code{sum: sha256.Sum256([]byte(v)), holder: holder, until: now.Add(CodeTTL)}
	return v
}

// take spends the code of a request: one attempt by the client it was given to, right or wrong.
func (s *Service) take(holder, id, given string) bool {
	sum := sha256.Sum256([]byte(given))
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.codes[id]
	if !ok || c.holder != holder {
		return false
	}
	delete(s.codes, id)
	return subtle.ConstantTimeCompare(sum[:], c.sum[:]) == 1 && c.until.After(s.d.Now())
}

// Reply is what the owner pressed on a card.
type Reply struct {
	Deny   bool
	Answer string
}

// Answer gives the owner's answer from a card in holder's client. It can only answer this one request.
func (s *Service) Answer(ctx context.Context, holder, id, given string, r Reply) (Ask, error) {
	a, err := s.get(ctx, id)
	if err != nil {
		return Ask{}, err
	}
	if a.Status != StatusPending {
		return Ask{}, ErrClosed
	}
	if a.Kind == KindQuestion {
		if !r.Deny && len(a.Fields) > 0 {
			if _, err := askform.Decode(a.Fields, []byte(r.Answer)); err != nil {
				return Ask{}, err
			}
		}
	} else if r.Answer != "" {
		return Ask{}, ErrInvalid
	}
	if !s.take(holder, id, given) {
		return Ask{}, ErrCode
	}
	it, err := s.d.Inbox.Get(ctx, a.Item)
	if err != nil || it.Status != inbox.StatusPending {
		return Ask{}, ErrClosed
	}
	ctx = inbox.In(ctx, inbox.InClient)
	action := "ask-answer"
	switch {
	case r.Deny:
		action, err = "ask-deny", s.d.Inbox.Decide(ctx, a.Item, it.Nonce, inbox.Deny)
	case a.Kind == KindQuestion:
		err = s.d.Inbox.Answer(ctx, a.Item, it.Nonce, r.Answer)
	default:
		action, err = "ask-allow", s.d.Inbox.Decide(ctx, a.Item, it.Nonce, inbox.AllowOnce)
	}
	switch {
	case errors.Is(err, inbox.ErrInvalid):
		return Ask{}, ErrInvalid
	case errors.Is(err, inbox.ErrNotPending), errors.Is(err, inbox.ErrNotFound), errors.Is(err, inbox.ErrNoEffect):
		return Ask{}, ErrClosed
	case err != nil:
		return Ask{}, ErrStorage
	}
	s.audit(context.WithoutCancel(ctx), holder, action, auditTarget(a.ID, a.Payment))
	return s.get(ctx, id)
}
