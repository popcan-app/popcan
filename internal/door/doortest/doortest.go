// Package doortest has fakes of what the door stands on.
package doortest

import (
	"context"
	"net"
	"strconv"
	"strings"
	"sync"

	"github.com/popcan-app/popcan/internal/door"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// Names gives every page a name below Zone. Pages are known by their key, as at the door.
type Names struct{ Zone string }

func (n Names) App(_ context.Context, host string) (string, bool) {
	label, ok := strings.CutSuffix(host, "."+n.Zone)
	app, service, _ := strings.Cut(label, "--")
	return spec.PageKey(app, service), ok && n.Zone != "" && app != "" && !strings.Contains(label, ".")
}

func (n Names) Address(_ context.Context, key string) (string, bool) {
	if n.Zone == "" {
		return "", false
	}
	return "https://" + strings.Replace(key, "/", "--", 1) + "." + n.Zone, true
}

// Apps has each page by its key.
type Apps struct {
	mu    sync.Mutex
	pages map[string]door.Page
}

func (a *Apps) Set(p door.Page) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.pages == nil {
		a.pages = map[string]door.Page{}
	}
	a.pages[p.Key()] = p
}

func (a *Apps) Page(_ context.Context, key string) (door.Page, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	p, ok := a.pages[key]
	if !ok {
		return door.Page{}, door.ErrNoApp
	}
	return p, nil
}

// Rights lets the owner everywhere and a person where Allow said so, until their session ends.
type Rights struct {
	mu    sync.Mutex
	may   map[string]bool
	ended map[string]bool
}

func (r *Rights) Allow(person, app string, may bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.may == nil {
		r.may = map[string]bool{}
	}
	r.may[person+"\n"+app] = may
}

func (r *Rights) End(session string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ended == nil {
		r.ended = map[string]bool{}
	}
	r.ended[session] = true
}

func (r *Rights) May(_ context.Context, v door.Visitor, app string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case v.Session == "" || r.ended[v.Session]:
		return door.ErrSignedOut
	case v.Person != "" && !r.may[v.Person+"\n"+app]:
		return door.ErrClosed
	}
	return nil
}

// Dialer leads "app/service:port" to an address of the test. An app without one is away.
type Dialer map[string]string

func (d Dialer) Dial(ctx context.Context, app, service string, port int) (net.Conn, error) {
	at, ok := d[app+"/"+service+":"+strconv.Itoa(port)]
	if !ok {
		return nil, door.ErrAway
	}
	return (&net.Dialer{}).DialContext(ctx, "tcp", at)
}

var (
	_ door.Names  = Names{}
	_ door.Apps   = (*Apps)(nil)
	_ door.Rights = (*Rights)(nil)
	_ door.Dialer = Dialer{}
)
