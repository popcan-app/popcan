package call

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
)

const early = 5 * time.Minute

// Token is the answer of a cloud's token address.
type Token struct {
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
	Expires int64  `json:"expires_in"`
	Account string `json:"account_id"`
}

// Refusal is what that address says instead of a token, one of its short words.
type Refusal struct{ Word string }

func (r *Refusal) Error() string { return "call: no token" }

// Ask sends a form to a token address. A Refusal is an answer; anything that is none is engine.ErrPlaceGone.
func Ask(ctx context.Context, h *http.Client, at string, form url.Values, v any) error {
	c := Caller{HTTP: h, Judge: func(status int, _ http.Header, body []byte) (bool, error) {
		var said struct {
			Error string `json:"error"`
		}
		switch {
		case Read(strings.NewReader(string(body)), &said) == nil && said.Error != "" && status < 500:
			return false, &Refusal{said.Error}
		case status == http.StatusTooManyRequests:
			return false, ErrBusy
		case status >= 500:
			return false, ErrAgain
		}
		return false, engine.ErrPlaceGone
	}}
	return c.JSON(ctx, func(ctx context.Context) (*http.Request, error) {
		r, err := http.NewRequestWithContext(ctx, http.MethodPost, at, strings.NewReader(form.Encode()))
		if err != nil {
			return nil, engine.ErrInvalid
		}
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		return r, nil
	}, v)
}

// gone are the words for a grant that only a new sign-in brings back.
var gone = map[string]bool{"invalid_grant": true, "interaction_required": true, "consent_required": true, "login_required": true}

// Tokens are the access tokens of one grant.
type Tokens struct {
	HTTP *http.Client
	// At and Form are where and what to ask besides the refresh token.
	At   string
	Form url.Values
	// Keep holds another refresh token before anything uses what came with it.
	Keep func(ctx context.Context, refresh engine.Secret) error
	Now  func() time.Time

	turn    sync.Mutex
	refresh engine.Secret
	unkept  bool
	access  string
	until   time.Time
	over    error
}

func NewTokens(t *Tokens, refresh engine.Secret) *Tokens {
	t.refresh = refresh
	return t
}

// Get answers an access token other than the one in not.
func (t *Tokens) Get(ctx context.Context, not string) (string, error) {
	t.turn.Lock()
	defer t.turn.Unlock()
	if t.over != nil {
		return "", t.over
	}
	if t.unkept {
		if err := t.keep(ctx); err != nil {
			return "", err
		}
	}
	if t.access != "" && t.access != not && t.Now().Before(t.until.Add(-early)) {
		return t.access, nil
	}
	form := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {t.refresh.Open()}}
	for k, v := range t.Form {
		form[k] = v
	}
	// A renewal that is cut could lose the only token that is still good.
	ask, end := context.WithTimeout(context.WithoutCancel(ctx), MaxWait)
	defer end()
	var got Token
	err := Ask(ask, t.HTTP, t.At, form, &got)
	if no, ok := errors.AsType[*Refusal](err); ok {
		if gone[no.Word] {
			t.over = engine.ErrSignedOut
			return "", t.over
		}
		return "", engine.ErrRefused
	}
	if err != nil {
		return "", err
	}
	if got.Access == "" {
		return "", engine.ErrPlaceGone
	}
	t.access, t.until = got.Access, t.Now().Add(max(time.Duration(got.Expires)*time.Second, 2*early))
	if got.Refresh != "" && got.Refresh != t.refresh.Open() {
		t.refresh, t.unkept = engine.NewSecret(got.Refresh), true
		if err := t.keep(ask); err != nil {
			return "", err
		}
	}
	return t.access, nil
}

func (t *Tokens) keep(ctx context.Context) error {
	if t.Keep != nil {
		if err := t.Keep(ctx, t.refresh); err != nil {
			return errors.Join(engine.ErrFailed, err)
		}
	}
	t.unkept = false
	return nil
}

// Sign is for Caller.Sign.
func (t *Tokens) Sign(r *http.Request, not string) (string, error) {
	got, err := t.Get(r.Context(), not)
	if err == nil {
		r.Header.Set("Authorization", "Bearer "+got)
	}
	return got, err
}
