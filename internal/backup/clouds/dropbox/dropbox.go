// Package dropbox keeps backups in Popcan's own folder at Dropbox.
package dropbox

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/backup/clouds"
	"github.com/popcan-app/popcan/internal/backup/clouds/call"
	"github.com/popcan-app/popcan/internal/backup/engine"
)

const (
	pageAt    = "https://www.dropbox.com/oauth2/authorize"
	tokenAt   = "https://api.dropboxapi.com/oauth2/token"
	apiAt     = "https://api.dropboxapi.com/2/"
	contentAt = "https://content.dropboxapi.com/2/"

	scope   = "account_info.read files.metadata.read files.content.read files.content.write"
	signFor = 30 * time.Minute
)

type provider struct{ http *http.Client }

func New(h *http.Client) clouds.Provider { return provider{h} }

// Ask asks nobody: Dropbox shows its code to whoever opens the page, and only Proof makes a token of it.
func (provider) Ask(_ context.Context, c clouds.Client) (clouds.Asked, error) {
	proof := rand.Text() + rand.Text()
	sum := sha256.Sum256([]byte(proof))
	return clouds.Asked{
		Page: pageAt + "?" + url.Values{
			"client_id": {c.ID}, "response_type": {"code"}, "token_access_type": {"offline"}, "scope": {scope},
			"code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"},
		}.Encode(),
		Paste: true, Until: time.Now().Add(signFor), Proof: engine.NewSecret(proof),
	}, nil
}

func (p provider) Finish(ctx context.Context, c clouds.Client, a clouds.Asked, code string) (clouds.Grant, error) {
	if code == "" {
		return clouds.Grant{}, clouds.ErrPending
	}
	form := url.Values{"grant_type": {"authorization_code"}, "code": {strings.TrimSpace(code)}, "client_id": {c.ID}, "code_verifier": {a.Proof.Open()}}
	got, err := clouds.Granted(ctx, p.http, tokenAt, withSecret(form, c))
	if err != nil {
		return clouds.Grant{}, err
	}
	d := newDrive(call.Caller{HTTP: p.http, Judge: judge, Sign: clouds.Bearer(got.Access)})
	who, err := d.who(ctx)
	if err != nil {
		return clouds.Grant{}, err
	}
	return clouds.Grant{Refresh: engine.NewSecret(got.Refresh), Account: who.ID, Name: who.Mail}, nil
}

func withSecret(form url.Values, c clouds.Client) url.Values {
	if !c.Secret.Empty() {
		form.Set("client_secret", c.Secret.Open())
	}
	return form
}

func (p provider) tokens(c clouds.Client, g clouds.Grant, o clouds.Options) *call.Tokens {
	return call.NewTokens(&call.Tokens{HTTP: o.HTTP, At: tokenAt, Form: withSecret(url.Values{"client_id": {c.ID}}, c), Keep: o.Renewed, Now: o.Now}, g.Refresh)
}

// End takes back the grant of an access token, and the refresh token with it.
func (p provider) End(ctx context.Context, c clouds.Client, g clouds.Grant) error {
	d := p.Open(c, g, clouds.Options{HTTP: p.http, Now: time.Now}).(*drive) //nolint:forcetypeassert // it is this package's own
	err := d.api(ctx, "auth/token/revoke", nil, nil)
	if errors.Is(err, engine.ErrSignedOut) {
		return nil
	}
	return err
}

func (p provider) Open(c clouds.Client, g clouds.Grant, o clouds.Options) clouds.Drive {
	d := newDrive(call.Caller{HTTP: o.HTTP, Judge: judge, Sign: p.tokens(c, g, o).Sign})
	d.account = g.Account
	return d
}

var errThere = errors.New("dropbox: something is there already")

func judge(status int, _ http.Header, body []byte) (bool, error) {
	var said struct {
		Sum string `json:"error_summary"`
	}
	_ = json.Unmarshal(body, &said)
	switch {
	case status == http.StatusConflict && strings.Contains(said.Sum, "insufficient_space"), status == http.StatusInsufficientStorage:
		return false, engine.ErrNoSpace
	case status == http.StatusConflict && strings.Contains(said.Sum, "not_found"):
		return false, engine.ErrNotFound
	case status == http.StatusConflict && strings.Contains(said.Sum, "incorrect_offset"):
		return false, offset(body)
	case status == http.StatusConflict && strings.Contains(said.Sum, "lookup_failed/closed"):
		// The answer to the end of an upload was lost. The next try finds the object.
		return false, engine.ErrPlaceGone
	case status == http.StatusConflict && strings.Contains(said.Sum, "conflict"):
		return false, errThere
	case status == http.StatusConflict && strings.Contains(said.Sum, "too_many_write_operations"), status == http.StatusTooManyRequests:
		return false, call.ErrBusy
	case status == http.StatusUnauthorized && strings.HasPrefix(said.Sum, "missing_scope"):
		return false, engine.ErrRefused
	case status == http.StatusUnauthorized:
		return false, call.ErrStale
	case status == http.StatusRequestedRangeNotSatisfiable:
		return false, engine.ErrDamaged
	case status >= 500:
		return false, call.ErrAgain
	}
	return false, engine.ErrRefused
}

// behind is a piece that does not begin where the upload ends.
type behind struct{ has int64 }

func (*behind) Error() string { return "dropbox: the upload is at another place" }

func offset(body []byte) error {
	var said struct {
		Error struct {
			Has    *int64 `json:"correct_offset"`
			Lookup struct {
				Has *int64 `json:"correct_offset"`
			} `json:"lookup_failed"`
		} `json:"error"`
	}
	_ = json.Unmarshal(body, &said)
	for _, has := range []*int64{said.Error.Has, said.Error.Lookup.Has} {
		if has != nil && *has >= 0 {
			return &behind{*has}
		}
	}
	return engine.ErrPlaceGone
}
