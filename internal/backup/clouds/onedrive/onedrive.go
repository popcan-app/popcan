// Package onedrive keeps backups in Popcan's own folder at OneDrive.
package onedrive

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"

	"github.com/popcan-app/popcan/internal/backup/clouds"
	"github.com/popcan-app/popcan/internal/backup/clouds/call"
	"github.com/popcan-app/popcan/internal/backup/engine"
)

const (
	codeAt  = "https://login.microsoftonline.com/common/oauth2/v2.0/devicecode"
	tokenAt = "https://login.microsoftonline.com/common/oauth2/v2.0/token"
	graphAt = "https://graph.microsoft.com/v1.0/me/drive"

	scope = "Files.ReadWrite.AppFolder offline_access"
)

// elsewhere are the endings of the hosts Microsoft names for uploads and downloads. No token goes there: the address itself
// is the permission.
var elsewhere = []string{".sharepoint.com", ".sharepoint.cn", ".onedrive.com", ".onedrive.live.com", ".storage.live.com", ".1drv.com", ".microsoftpersonalcontent.com"}

type provider struct{ http *http.Client }

func New(h *http.Client) clouds.Provider { return provider{h} }

func (p provider) Ask(ctx context.Context, c clouds.Client) (clouds.Asked, error) {
	return clouds.AskDevice(ctx, p.http, codeAt, url.Values{"client_id": {c.ID}, "scope": {scope}})
}

func (p provider) Finish(ctx context.Context, c clouds.Client, a clouds.Asked, _ string) (clouds.Grant, error) {
	got, err := clouds.FinishDevice(ctx, p.http, tokenAt, form(c), a)
	if err != nil {
		return clouds.Grant{}, err
	}
	d := newDrive(call.Caller{HTTP: p.http, Judge: judge, Sign: clouds.Bearer(got.Access)})
	id, err := d.top(ctx)
	if err != nil {
		return clouds.Grant{}, err
	}
	// The name and the room are more than the right to the own folder may show.
	about, err := d.about(ctx)
	if err != nil && !errors.Is(err, engine.ErrRefused) && !errors.Is(err, engine.ErrNotFound) {
		return clouds.Grant{}, err
	}
	name := about.Owner.User.Mail
	if name == "" {
		name = about.Owner.User.Name
	}
	return clouds.Grant{Refresh: engine.NewSecret(got.Refresh), Account: id, Name: name}, nil
}

func form(c clouds.Client) url.Values {
	v := url.Values{"client_id": {c.ID}}
	if !c.Secret.Empty() {
		v.Set("client_secret", c.Secret.Open())
	}
	return v
}

// End does nothing: Microsoft lets only the owner take a grant back, at the page of the account.
func (provider) End(context.Context, clouds.Client, clouds.Grant) error { return nil }

func (p provider) Open(c clouds.Client, g clouds.Grant, o clouds.Options) clouds.Drive {
	f := form(c)
	f.Set("scope", scope)
	t := call.NewTokens(&call.Tokens{HTTP: o.HTTP, At: tokenAt, Form: f, Keep: o.Renewed, Now: o.Now}, g.Refresh)
	d := newDrive(call.Caller{HTTP: o.HTTP, Judge: judge, Sign: t.Sign})
	d.account = g.Account
	return d
}

var errThere = errors.New("onedrive: something is there already")

func judge(status int, _ http.Header, body []byte) (bool, error) {
	var said struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(body, &said)
	switch code := said.Error.Code; {
	case status == http.StatusFound:
		return true, nil
	case status == http.StatusInsufficientStorage, code == "quotaLimitReached":
		return false, engine.ErrNoSpace
	case status == http.StatusUnauthorized:
		return false, call.ErrStale
	case status == http.StatusTooManyRequests, status == http.StatusServiceUnavailable, code == "activityLimitReached", code == "throttledRequest":
		return false, call.ErrBusy
	case status == http.StatusNotFound, status == http.StatusGone:
		return false, engine.ErrNotFound
	case status == http.StatusConflict, status == http.StatusPreconditionFailed:
		return false, errThere
	case status == http.StatusRequestedRangeNotSatisfiable:
		return false, engine.ErrDamaged
	case status >= 500, status == http.StatusLocked, status == http.StatusRequestTimeout:
		return false, call.ErrAgain
	}
	return false, engine.ErrRefused
}
