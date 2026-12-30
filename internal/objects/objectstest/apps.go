package objectstest

import (
	"context"
	"errors"
	"net"
	"sync"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func unclear(err error) bool {
	return errors.Is(err, objects.ErrUnclear) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

// ForApps gives made up values and remembers them.
type ForApps struct {
	mu    sync.Mutex
	given map[string]objects.Values
	// Ended has true for an app whose files went too.
	Ended map[string]bool
	// Err is what the next calls answer.
	Err error
}

var _ objects.ForApps = (*ForApps)(nil)

func (f *ForApps) Give(_ context.Context, app string, want []spec.Storage, _ string) (objects.Values, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return objects.Values{}, f.Err
	}
	if v, ok := f.given[app]; ok {
		return v, nil
	}
	v := objects.Values{
		Address: "http://" + spec.PopcanHost + ":9000", Host: spec.PopcanHost, Port: "9000", Region: objects.Region,
		Key: objects.KeyPrefix + app, Secret: objects.NewSecret("secret-of-" + app), Buckets: map[string]string{},
	}
	for _, s := range want {
		v.Buckets[s.Name] = app + "-" + s.Name
	}
	if f.given == nil {
		f.given = map[string]objects.Values{}
	}
	f.given[app] = v
	return v, nil
}

func (f *ForApps) End(_ context.Context, app string, files bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return f.Err
	}
	if f.Ended == nil {
		f.Ended = map[string]bool{}
	}
	delete(f.given, app)
	f.Ended[app] = files
	return nil
}

// Taken is a connection an app opened.
type Taken struct {
	App, Service string
	Conn         net.Conn
}

// Inward hands every connection to whoever reads it.
type Inward chan Taken

var _ objects.Inward = Inward(nil)

func (i Inward) Take(ctx context.Context, app, service string, c net.Conn) {
	select {
	case i <- Taken{app, service, c}:
	case <-ctx.Done():
		_ = c.Close()
	}
}
