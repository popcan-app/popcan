// Package clouds signs in to the clouds that keep backups and leads to their files.
package clouds

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/rest"
)

// Cloud is also the kind of a place there.
type Cloud string

const (
	Google   Cloud = "google"
	Dropbox  Cloud = "dropbox"
	OneDrive Cloud = "onedrive"
)

var All = []Cloud{Google, Dropbox, OneDrive}

var (
	ErrNotBuilt = errors.New("clouds: not built yet")
	// ErrNoClient is a cloud this build has no client for, without one of the owner.
	ErrNoClient = errors.New("clouds: Popcan is not registered there")
	// ErrDenied is an owner who said no at the cloud.
	ErrDenied = errors.New("clouds: the owner did not allow it")
	// ErrExpired is a sign-in that took too long.
	ErrExpired = errors.New("clouds: the sign-in took too long")
	// ErrCode is a pasted code the cloud does not take.
	ErrCode = errors.New("clouds: this is not the code")
	// ErrPending is a sign-in the owner has not finished.
	ErrPending = errors.New("clouds: the owner has not signed in yet")
)

// Client is how Popcan, or the owner's own registration, is known at a cloud. ID is public.
type Client struct {
	ID     string
	Secret engine.Secret
}

//go:embed clients.json
var clients []byte

// Clients are those of this build. A cloud without one is left out.
func Clients() map[Cloud]Client { return read(clients) }

func read(raw []byte) map[Cloud]Client {
	var in map[Cloud]struct{ ID, Secret string }
	out := map[Cloud]Client{}
	if json.Unmarshal(raw, &in) != nil {
		return out
	}
	for _, c := range All {
		if x := in[c]; x.ID != "" {
			out[c] = Client{ID: x.ID, Secret: engine.NewSecret(x.Secret)}
		}
	}
	return out
}

// Grant is what the owner allowed.
type Grant struct {
	Refresh engine.Secret
	// Account is the lasting id of the account, Name what the owner knows it by.
	Account string
	Name    string
}

// Asked is a sign-in that waits for the owner.
type Asked struct {
	// Page is opened in the owner's browser. The owner types Code there, or pastes here what it shows when Paste is set.
	Page  string
	Code  string
	Paste bool
	Until time.Time
	Every time.Duration
	// Proof is kept in memory for Finish.
	Proof engine.Secret
}

// Provider is one cloud. It holds nothing between calls.
type Provider interface {
	Ask(ctx context.Context, c Client) (Asked, error)
	// Finish is asked every Asked.Every, or once with the pasted code. ErrPending asks to come again.
	Finish(ctx context.Context, c Client, a Asked, code string) (Grant, error)
	// End takes the grant back at the cloud, where that is possible.
	End(ctx context.Context, c Client, g Grant) error
	Open(c Client, g Grant, o Options) Drive
}

type Options struct {
	// HTTP dials by dialguard and follows no redirect.
	HTTP *http.Client
	// Renewed keeps another refresh token before the first use of what came with it.
	Renewed func(ctx context.Context, refresh engine.Secret) error
	Now     func() time.Time
}

// Drive is Popcan's own folder in the cloud of one account.
type Drive interface {
	// Knock renews the sign-in and asks for the account and the room.
	Knock(ctx context.Context) (Room, error)
	// Folders are the names of the folders directly in folder, empty for Popcan's own.
	Folders(ctx context.Context, folder string) ([]string, error)
	// Note reads a small file beside the folders of the servers, nil without one.
	Note(ctx context.Context, name string) ([]byte, error)
	PutNote(ctx context.Context, name string, raw []byte) error
	// Area are the files of one area; its folder is made with the first file.
	Area(ctx context.Context, folder string) (rest.Files, error)
}

// Room is what the account has. Total is 0 where the cloud does not say.
type Room struct{ Used, Total int64 }

// Unbuilt stands where a cloud is not built yet.
type Unbuilt struct{}

func (Unbuilt) Ask(context.Context, Client) (Asked, error) { return Asked{}, ErrNotBuilt }

func (Unbuilt) Finish(context.Context, Client, Asked, string) (Grant, error) {
	return Grant{}, ErrNotBuilt
}
func (Unbuilt) End(context.Context, Client, Grant) error { return ErrNotBuilt }
func (Unbuilt) Open(Client, Grant, Options) Drive        { return UnbuiltDrive{} }

// UnbuiltDrive is a drive that is not built yet.
type UnbuiltDrive struct{}

func (UnbuiltDrive) Knock(context.Context) (Room, error)               { return Room{}, ErrNotBuilt }
func (UnbuiltDrive) Folders(context.Context, string) ([]string, error) { return nil, ErrNotBuilt }
func (UnbuiltDrive) Note(context.Context, string) ([]byte, error)      { return nil, ErrNotBuilt }
func (UnbuiltDrive) PutNote(context.Context, string, []byte) error     { return ErrNotBuilt }
func (UnbuiltDrive) Area(context.Context, string) (rest.Files, error)  { return nil, ErrNotBuilt }
