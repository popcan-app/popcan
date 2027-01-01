// Package oidc is Popcan as the sign-in of server apps: a small OpenID provider that each app asks over a socket of its own.
package oidc

import (
	"context"
	"errors"
	"net"
	"net/url"
)

const (
	Port = 9001
	// Issuer is the same for all apps and for ever: apps bind accounts to it.
	Issuer = "http://popcan.internal:9001"
)

var (
	// ErrAsk: this is no question Popcan answers.
	ErrAsk = errors.New("oidc: not a question of a sign-in")
	// ErrBack: the address to go back to is not one of this app.
	ErrBack = errors.New("oidc: this address is not one of the app")
	// ErrClosed: this person may not open this app.
	ErrClosed = errors.New("oidc: not for this person")
	// ErrCircle: the app sends the browser back again and again.
	ErrCircle = errors.New("oidc: the app did not take the sign-in")
	// ErrOff: nobody is signed in to this app by Popcan now.
	ErrOff = errors.New("oidc: off for this app")
	// ErrNotJoined: this person has an account in the app that Popcan has not joined with them.
	ErrNotJoined = errors.New("oidc: the account of this person is not joined")
)

// Who is somebody at an app. Person is empty for the owner, Session is the hash of their session of the panel.
type Who struct{ Person, Session string }

// Claims are what an app hears of a person. Mail is never the real one, and Login never one of somebody else in this app.
type Claims struct{ Sub, Name, Login, UID, Mail string }

type People interface {
	// Claims answers ErrClosed or ErrNotJoined for somebody who gets nothing. joining is the arrangement of the app: a login
	// that is kept counts as joined then, and Who has no session.
	Claims(ctx context.Context, app string, w Who, joining bool) (Claims, error)
	// May is asked again for each token and for each look at the claims.
	May(ctx context.Context, app string, w Who) error
}

// Place is where an app is opened, which paths of it a sign-in may come back to, and its own form for a password. On is false
// while only the arrangement may sign in this way.
type Place struct {
	Address, Form string
	Back          []string
	On            bool
	// Fixed says that the app knows one way back alone, so a visit at another address of it goes to Address first.
	Fixed bool
}

type Apps interface {
	// SignInOf answers ErrOff for an app without such a sign-in.
	SignInOf(ctx context.Context, app string) (Place, error)
}

type From int

const (
	// Browser is somebody who comes from the app. Too many of these in a short time are ErrCircle.
	Browser From = iota
	// Opening comes from the panel. It counts for no circle and needs On.
	Opening
	// Arrangement counts for none either, and is the only one answered while On is false.
	Arrangement
)

// Asked is a question of an app. At is scheme, host and port the browser is at.
type Asked struct {
	Query url.Values
	At    string
	From  From
}

type Service interface {
	// Take serves a connection the app opened to Issuer. The connection alone says which app it is.
	Take(ctx context.Context, app, service string, c net.Conn)
	// Answer is the address the browser goes back to, or one of the errors of this package.
	Answer(ctx context.Context, app string, w Who, q Asked) (string, error)
	// End drops every code and token of an app.
	End(app string)
	Client(app string) (id, secret string)
	// Derived are the values made for one person at one app. No two apps get the same.
	Derived(app string, w Who) (sub, uid, mail string)
}
