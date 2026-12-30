package clouds

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/backup/clouds/call"
	"github.com/popcan-app/popcan/internal/backup/engine"
)

// ErrSlower comes with ErrPending: the cloud wants to be asked less often.
var ErrSlower = errors.New("clouds: ask less often")

const deviceGrant = "urn:ietf:params:oauth:grant-type:device_code"

// AskDevice begins a sign-in with a code the owner types at the cloud's page (RFC 8628).
func AskDevice(ctx context.Context, h *http.Client, at string, form url.Values) (Asked, error) {
	var got struct {
		Device   string `json:"device_code"`
		User     string `json:"user_code"`
		Page     string `json:"verification_uri"`
		Google   string `json:"verification_url"`
		Expires  int64  `json:"expires_in"`
		Interval int64  `json:"interval"`
	}
	if err := refused(call.Ask(ctx, h, at, form, &got)); err != nil {
		return Asked{}, err
	}
	if got.Page == "" {
		got.Page = got.Google
	}
	u, err := url.Parse(got.Page)
	if err != nil || u.Scheme != "https" || got.Device == "" || got.User == "" || len(got.User) > 64 || len(got.Page) > 512 {
		return Asked{}, engine.ErrPlaceGone
	}
	return Asked{
		Page: got.Page, Code: got.User, Proof: engine.NewSecret(got.Device),
		Until: time.Now().Add(time.Duration(min(max(got.Expires, 60), 3600)) * time.Second),
		Every: time.Duration(min(max(got.Interval, 5), 60)) * time.Second,
	}, nil
}

// FinishDevice asks once whether the owner has signed in.
func FinishDevice(ctx context.Context, h *http.Client, at string, form url.Values, a Asked) (call.Token, error) {
	form.Set("grant_type", deviceGrant)
	form.Set("device_code", a.Proof.Open())
	return Granted(ctx, h, at, form)
}

// Granted asks for the first tokens of a sign-in. An answer without a refresh token is no sign-in that lasts.
func Granted(ctx context.Context, h *http.Client, at string, form url.Values) (call.Token, error) {
	var got call.Token
	if err := refused(call.Ask(ctx, h, at, form, &got)); err != nil {
		return got, err
	}
	if got.Access == "" || got.Refresh == "" {
		return got, engine.ErrRefused
	}
	return got, nil
}

func refused(err error) error {
	no, ok := errors.AsType[*call.Refusal](err)
	if !ok {
		return err
	}
	switch no.Word {
	case "authorization_pending":
		return ErrPending
	case "slow_down":
		return errors.Join(ErrPending, ErrSlower)
	case "access_denied", "authorization_declined":
		return ErrDenied
	case "expired_token", "code_expired":
		return ErrExpired
	case "invalid_grant", "bad_verification_code":
		return ErrCode
	case "invalid_client", "unauthorized_client", "deleted_client":
		return ErrNoClient
	}
	return engine.ErrRefused
}

// Bearer signs with an access token that is not renewed.
func Bearer(token string) func(*http.Request, string) (string, error) {
	return func(r *http.Request, not string) (string, error) {
		if token == not {
			return "", engine.ErrRefused
		}
		r.Header.Set("Authorization", "Bearer "+token)
		return token, nil
	}
}

// Ends says whether host is one of these names or below one that begins with a dot.
func Ends(host string, names ...string) bool {
	host = strings.ToLower(host)
	for _, n := range names {
		if host == strings.TrimPrefix(n, ".") && !strings.HasPrefix(n, ".") || strings.HasPrefix(n, ".") && strings.HasSuffix(host, n) {
			return true
		}
	}
	return false
}
