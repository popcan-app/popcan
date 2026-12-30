package backup

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/popcan-app/popcan/internal/api"
)

// ErrNotBuilt is what this version cannot do yet.
var ErrNotBuilt = errors.New("backup: not built yet")

type BackupClouds struct {
	Items []string `json:"items" enum:"google,dropbox,onedrive" doc:"The clouds Popcan is registered at"`
	Own   bool     `json:"own" doc:"The owner can use a registration of their own, at every cloud"`
}

type BackupSignInStart struct {
	Cloud        string `json:"cloud" enum:"google,dropbox,onedrive"`
	Client       string `json:"client,omitempty" maxLength:"256" doc:"The owner's own registration; absent for Popcan's"`
	ClientSecret string `json:"clientSecret,omitempty" maxLength:"1024" doc:"Only with client, where the cloud wants one"`
	Place        string `json:"place,omitempty" maxLength:"40" doc:"A place that was signed out; its account and registration stay"`
}

// BackupSignIn is a sign-in at the page of a cloud. What the owner allowed there is never part of it.
type BackupSignIn struct {
	ID      string        `json:"id"`
	Cloud   string        `json:"cloud" enum:"google,dropbox,onedrive"`
	State   string        `json:"state" enum:"waiting,ready,denied,expired,failed" doc:"waiting: the owner has not finished at the page. ready: a place can use it, once and for 30 minutes"`
	Page    string        `json:"page" doc:"The page of the cloud, to open in the owner's browser"`
	Code    string        `json:"code,omitempty" doc:"To type at that page"`
	Paste   bool          `json:"paste,omitempty" doc:"The page shows a code to give to backups-places-sign-in-code"`
	Wrong   bool          `json:"wrong,omitempty" doc:"The cloud did not take the last code"`
	Until   int64         `json:"until"`
	Account string        `json:"account,omitempty" doc:"Whose cloud it is, once it is ready"`
	Error   BackupTrouble `json:"error,omitempty"`
}

// SignIns are the sign-ins to clouds, kept in memory alone.
type SignIns interface {
	Clouds(ctx context.Context) (BackupClouds, error)
	StartSignIn(ctx context.Context, in BackupSignInStart) (BackupSignIn, error)
	SignIn(ctx context.Context, id string) (BackupSignIn, error)
	SignInCode(ctx context.Context, id, code string) (BackupSignIn, error)
	DropSignIn(ctx context.Context, id string) error
}

// RegisterSignIns has the operations for the places at a cloud.
func RegisterSignIns(s *api.Server, own SignIns, signIns api.SignIns, window func(context.Context) time.Duration, now func() time.Time) {
	recent := func(ctx context.Context) error { return api.RecentOwner(ctx, signIns, window(ctx), now()) }
	const read, write, path = "backups.read", "backups.write", "/api/v1/backups-places-sign-in"
	route(s, op("backups-places-clouds", http.MethodGet, "/api/v1/backups-places-clouds", "The clouds a place can be at (owner session)", read), api.OwnerOnly,
		func(ctx context.Context, _ *none) (*ownBody[BackupClouds], error) { return answer(own.Clouds(ctx)) })
	route(s, op("backups-places-sign-in", http.MethodPost, path, "Begin to sign in to a cloud, at its own page (owner session signed in recently)", write), recent,
		func(ctx context.Context, in *struct{ Body BackupSignInStart }) (*ownBody[BackupSignIn], error) {
			return answer(own.StartSignIn(ctx, in.Body))
		})
	route(s, op("backups-places-sign-in-get", http.MethodGet, path+"/{id}", "How a sign-in to a cloud stands (owner session)", read), api.OwnerOnly,
		func(ctx context.Context, in *idIn) (*ownBody[BackupSignIn], error) {
			return answer(own.SignIn(ctx, in.ID))
		})
	route(s, op("backups-places-sign-in-code", http.MethodPost, path+"/{id}/code", "Give the code the cloud showed (owner session)", write), api.OwnerOnly,
		func(ctx context.Context, in *struct {
			ID   string `path:"id" maxLength:"40"`
			Body struct {
				Code string `json:"code" maxLength:"2048"`
			}
		},
		) (*ownBody[BackupSignIn], error) {
			return answer(own.SignInCode(ctx, in.ID, in.Body.Code))
		})
	route(s, op("backups-places-sign-in-drop", http.MethodDelete, path+"/{id}", "Forget a sign-in no place uses (owner session)", write), api.OwnerOnly,
		func(ctx context.Context, in *idIn) (*none, error) { return &none{}, ownErr(own.DropSignIn(ctx, in.ID)) })
}

func (p *Popcan) Clouds(context.Context) (BackupClouds, error) {
	return BackupClouds{Items: []string{}}, nil
}

func (p *Popcan) StartSignIn(context.Context, BackupSignInStart) (BackupSignIn, error) {
	return BackupSignIn{}, ErrNotBuilt
}

func (p *Popcan) SignIn(context.Context, string) (BackupSignIn, error) {
	return BackupSignIn{}, ErrNotFound
}

func (p *Popcan) SignInCode(context.Context, string, string) (BackupSignIn, error) {
	return BackupSignIn{}, ErrNotFound
}
func (p *Popcan) DropSignIn(context.Context, string) error { return ErrNotFound }
