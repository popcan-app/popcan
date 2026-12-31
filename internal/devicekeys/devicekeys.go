// Package devicekeys is the keys of devices and programs that cannot sign in like a browser.
package devicekeys

import (
	"context"
	"errors"
)

const (
	// Prefix starts a key. auth.Authenticate knows no such prefix, so a key is nobody in the panel and its API.
	Prefix = "pcd_"
	// Header is the head a device sends its key in.
	Header = "X-Popcan-Key"
	// MaxKeys is how many one person has for one thing.
	MaxKeys = 20
)

// Purpose is what a key opens, and it opens nothing else.
type Purpose string

// ForApp opens the page of one server app.
const ForApp Purpose = "app"

var (
	ErrNotFound = errors.New("devicekeys: no such app or key")
	ErrInvalid  = errors.New("devicekeys: a key needs a name")
	ErrLimit    = errors.New("devicekeys: too many keys")
	// ErrWrong is the same for a key that never was, one that was ended and one of another app.
	ErrWrong = errors.New("devicekeys: this key opens nothing here")
	// ErrOld is a sign-in too long ago for a new key.
	ErrOld = errors.New("devicekeys: this sign-in is too old")
)

type DeviceKey struct {
	ID      string `json:"id"`
	Name    string `json:"name" doc:"The device or program it was made for"`
	Person  string `json:"person" doc:"The name of the person it belongs to, empty for the owner"`
	Created int64  `json:"created"`
	Used    int64  `json:"used" doc:"To the minute, 0 before the first time"`
}

type DeviceKeys struct {
	Keys    []DeviceKey `json:"keys"`
	Address string      `json:"address" doc:"What the device takes as the address of the app, empty while it has none"`
	Header  string      `json:"header" doc:"The name of the header the device sends the key in"`
	Phones  string      `json:"phones" doc:"What the pack says about apps for phones, or nothing"`
}

type NewDeviceKey struct {
	Key   DeviceKey `json:"key"`
	Value string    `json:"value" doc:"What the header holds. It is shown only here"`
}

// Holder is whose key a device brought. Person is empty for the owner.
type Holder struct {
	ID     string
	Person string
}

// AppFacts is what the apps say of one of them.
type AppFacts struct {
	Address string
	Phones  string
}

// Apps answers ErrNotFound for an app that is gone or has no page.
type Apps interface {
	ForKeys(ctx context.Context, app string) (AppFacts, error)
}

// Service is for the owner when person is empty, and for that member otherwise, who reaches only their own keys of apps they may
// open.
type Service interface {
	List(ctx context.Context, person, app string) (DeviceKeys, error)
	// Create asks a member for the session again: a request is let in by its head, and its body can come after the sign-out.
	Create(ctx context.Context, person, session, app, name string) (NewDeviceKey, error)
	End(ctx context.Context, person, app, id string) error
}
