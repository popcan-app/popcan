// Package google keeps backups in Google Drive.
package google

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/popcan-app/popcan/internal/backup/clouds"
	"github.com/popcan-app/popcan/internal/backup/clouds/call"
	"github.com/popcan-app/popcan/internal/backup/engine"
)

const (
	codeAt   = "https://oauth2.googleapis.com/device/code"
	tokenAt  = "https://oauth2.googleapis.com/token"
	revokeAt = "https://oauth2.googleapis.com/revoke"
	filesAt  = "https://www.googleapis.com/drive/v3/files"
	aboutAt  = "https://www.googleapis.com/drive/v3/about"
	uploadAt = "https://www.googleapis.com/upload/drive/v3/files"

	// scope shows Popcan nothing but the files it made with the same client.
	scope = "https://www.googleapis.com/auth/drive.file"
)

type provider struct{ http *http.Client }

func New(h *http.Client) clouds.Provider { return provider{h} }

func (p provider) Ask(ctx context.Context, c clouds.Client) (clouds.Asked, error) {
	return clouds.AskDevice(ctx, p.http, codeAt, url.Values{"client_id": {c.ID}, "scope": {scope}})
}

func (p provider) Finish(ctx context.Context, c clouds.Client, a clouds.Asked, _ string) (clouds.Grant, error) {
	got, err := clouds.FinishDevice(ctx, p.http, tokenAt, url.Values{"client_id": {c.ID}, "client_secret": {c.Secret.Open()}}, a)
	if err != nil {
		return clouds.Grant{}, err
	}
	d := newDrive(call.Caller{HTTP: p.http, Judge: judge, Sign: clouds.Bearer(got.Access)})
	who, _, err := d.about(ctx)
	if err != nil {
		return clouds.Grant{}, err
	}
	return clouds.Grant{Refresh: engine.NewSecret(got.Refresh), Account: who.ID, Name: who.Mail}, nil
}

func (p provider) End(ctx context.Context, _ clouds.Client, g clouds.Grant) error {
	err := call.Ask(ctx, p.http, revokeAt, url.Values{"token": {g.Refresh.Open()}}, nil)
	if _, ok := errors.AsType[*call.Refusal](err); ok {
		return nil
	}
	return err
}

func (p provider) Open(c clouds.Client, g clouds.Grant, o clouds.Options) clouds.Drive {
	t := call.NewTokens(&call.Tokens{
		HTTP: o.HTTP, At: tokenAt, Form: url.Values{"client_id": {c.ID}, "client_secret": {c.Secret.Open()}}, Keep: o.Renewed, Now: o.Now,
	}, g.Refresh)
	d := newDrive(call.Caller{HTTP: o.HTTP, Judge: judge, Sign: t.Sign})
	d.account = g.Account
	return d
}

// judge reads Google's reasons: a 403 may be a full account, a limit of speed, one of the day, or a no.
func judge(status int, _ http.Header, body []byte) (bool, error) {
	var said struct {
		Error struct {
			Errors []struct {
				Reason string `json:"reason"`
			} `json:"errors"`
		} `json:"error"`
	}
	_ = json.Unmarshal(body, &said)
	reason := ""
	if len(said.Error.Errors) > 0 {
		reason = said.Error.Errors[0].Reason
	}
	switch {
	case status == http.StatusPermanentRedirect:
		return true, nil
	case status == http.StatusUnauthorized:
		return false, call.ErrStale
	case reason == "storageQuotaExceeded", reason == "teamDriveFileLimitExceeded", status == http.StatusInsufficientStorage:
		return false, engine.ErrNoSpace
	case reason == "dailyLimitExceeded", reason == "quotaExceeded":
		return false, engine.ErrLimited
	case strings.HasSuffix(strings.ToLower(reason), "ratelimitexceeded"), status == http.StatusTooManyRequests:
		return false, call.ErrBusy
	case status == http.StatusForbidden:
		return false, engine.ErrRefused
	case status == http.StatusNotFound, status == http.StatusGone:
		return false, engine.ErrNotFound
	case status == http.StatusConflict:
		return false, errThere
	case status == http.StatusRequestedRangeNotSatisfiable:
		return false, engine.ErrDamaged
	case status >= 500, status == http.StatusRequestTimeout:
		return false, call.ErrAgain
	}
	return false, engine.ErrRefused
}

var errThere = errors.New("google: this id is there already")

type owner struct {
	ID   string `json:"permissionId"`
	Mail string `json:"emailAddress"`
}

func (d *drive) about(ctx context.Context) (owner, clouds.Room, error) {
	var got struct {
		User  owner `json:"user"`
		Quota struct {
			Limit int64 `json:"limit,string"`
			Usage int64 `json:"usage,string"`
		} `json:"storageQuota"`
	}
	err := d.call.JSON(ctx, get(aboutAt+"?fields=user(permissionId,emailAddress),storageQuota(limit,usage)"), &got)
	if err == nil && got.User.ID == "" {
		err = engine.ErrPlaceGone
	}
	return got.User, clouds.Room{Used: got.Quota.Usage, Total: got.Quota.Limit}, err
}

func (d *drive) Knock(ctx context.Context) (clouds.Room, error) {
	who, room, err := d.about(ctx)
	if err == nil && d.account != "" && who.ID != d.account {
		return clouds.Room{}, engine.ErrRefused
	}
	return room, err
}

func get(at string) call.Request {
	return func(ctx context.Context) (*http.Request, error) {
		return http.NewRequestWithContext(ctx, http.MethodGet, at, nil)
	}
}

