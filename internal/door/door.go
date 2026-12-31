// Package door is the way from a browser to the page of a server app: a port of its own that lets in whom the panel let in.
package door

import (
	"context"
	"errors"
	"net"

	"github.com/popcan-app/popcan/internal/devicekeys"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

var (
	// ErrNoApp: there is no such app, or it has no page.
	ErrNoApp = errors.New("door: no such app")
	// ErrClosed: this person may not open this app.
	ErrClosed = errors.New("door: not for this person")
	// ErrSignedOut: the session behind it is over.
	ErrSignedOut = errors.New("door: signed out")
	// ErrAway: the machine of the app does not answer.
	ErrAway = errors.New("door: the machine of the app does not answer")
	// ErrNoAddress: apps have no address yet.
	ErrNoAddress = errors.New("door: no address for apps")
)

// Names knows pages by their key (spec.PageKey): that of the main page is the name of the app alone.
type Names interface {
	// App answers the page behind a host name without a port, in lower case.
	App(ctx context.Context, host string) (key string, ok bool)
	// Address is where a page opens, scheme and host without a slash at the end.
	Address(ctx context.Context, key string) (string, bool)
}

type State string

const (
	Open     State = "open"
	Starting State = "starting"
	// Updating is a job at work on the app. Nobody gets in, so nothing is written that going back would lose.
	Updating State = "updating"
	// Moving is the same while the app goes to another machine.
	Moving  State = "moving"
	Stopped State = "stopped"
	Failing State = "failing"
	Away    State = "away"
)

type Page struct {
	App string
	// Service is empty for the main page.
	Service string
	Title   string
	Web     spec.Web
	State   State
	// Young is an app that began and may not listen yet. Its page is open: who gets no answer is told that it starts.
	Young bool
	// Inner is the host name the app wants to hear when it refuses its own address, or nothing.
	Inner string
	// Frame says that the panel may show the page in a frame.
	Frame bool
}

func (p Page) Key() string { return spec.PageKey(p.App, p.Service) }

// Apps answers a page of the plan that runs by its key, or ErrNoApp.
type Apps interface {
	Page(ctx context.Context, key string) (Page, error)
}

// Visitor is a session of the panel, or the key of a device. Session is the hash of its token, Key the id of the key; one of them is
// empty. Person is empty for the owner.
type Visitor struct {
	Session string
	Key     string
	Person  string
}

// Rights answers nil, ErrNoApp, ErrClosed or ErrSignedOut as it is at this moment. It is asked on every request and again while a
// connection stays open. Whoever may open an app may open all of its pages.
type Rights interface {
	May(ctx context.Context, v Visitor, app string) error
}

// Keys is what the door asks of the keys of devices. devicekeys.ErrWrong: this one opens nothing here.
type Keys interface {
	OpenApp(ctx context.Context, app, value string) (devicekeys.Holder, error)
	StillOpen(ctx context.Context, app, id string) error
}

// Dialer opens a connection to a port of an app. The first byte written goes to the app.
type Dialer interface {
	Dial(ctx context.Context, app, service string, port int) (net.Conn, error)
}

// Service is all the API asks for. It takes the key of a page.
type Service interface {
	// Enter answers the address that lets the browser with the nonce behind this hash in, once and for 30 seconds.
	Enter(ctx context.Context, v Visitor, key, nonce string) (string, error)
	// Open answers the form that opens the app from the panel, once and for 30 seconds. It signs the visitor in there too,
	// unless they do that themselves. once: the owner said yes to this one opening. Without it the owner is signed in only to
	// an app they said every time for.
	Open(ctx context.Context, v Visitor, key string, self, once bool) (Opening, error)
}
