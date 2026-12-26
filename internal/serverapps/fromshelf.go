package serverapps

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// maxShelved is how many files are remembered before all are read again.
const maxShelved = 200

type shelfKey struct{ app, tree, zone string }

// fromShelf is a file of an app that Popcan checked. next is what an update goes to, nil when the file is the newest one or
// nothing newer can be had now.
type fromShelf struct {
	app     shelf.App
	checked Checked
	next    *shelfNext
}

type shelfNext struct {
	files ServerAppFiles
	plan  spec.Plan
	hash  string
}

// shelfOf is nil for a version of an app's file that is not from the shelf. A tree never changes, nor does the shelf while
// the server runs, so each is read once.
func (m *Manager) shelfOf(ctx context.Context, app, tree string) *fromShelf {
	if _, ok := m.o.Shelf.App(app); !ok || tree == "" {
		return nil
	}
	k := shelfKey{app, tree, m.o.Zone(ctx)}
	m.mu.Lock()
	from, ok := m.shelved[k]
	m.mu.Unlock()
	if ok {
		return from
	}
	f, err := m.o.Files.Get(ctx, app, tree)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		// Until it can be read it counts as one of the shelf, so that nothing else is offered for it.
		m.warn(ctx, "a file of a server app was not read", app, err)
		return &fromShelf{}
	}
	if a, newest, ok := m.o.Shelf.Of(f.Compose); ok {
		from = &fromShelf{app: a, checked: m.checkedFile(ctx, app, f)}
		if !newest && !a.Broken {
			from.next = m.nextOnShelf(ctx, a, f)
		}
	}
	m.mu.Lock()
	if len(m.shelved) >= maxShelved {
		clear(m.shelved)
	}
	m.shelved[k] = from
	m.mu.Unlock()
	return from
}

func (m *Manager) runsFromShelf(ctx context.Context, r record) *fromShelf {
	if r.runs == nil {
		return nil
	}
	return m.shelfOf(ctx, r.ID, r.runs.Tree)
}

func (m *Manager) nextOnShelf(ctx context.Context, a shelf.App, f ServerAppFiles) *shelfNext {
	f.Compose = a.Compose
	p, lines := m.parse(ctx, a.Name, f)
	if p.Title == "" {
		p.Title = p.App
	}
	hash, err := spec.Hash(p)
	if p.App == "" || spec.Blocked(lines) || err != nil || slices.ContainsFunc(p.Services, func(s spec.Service) bool { return s.Image.Digest == "" }) {
		m.o.Log.Warn("the newest checked file does not go with what the owner changed", "app", a.Name)
		return nil
	}
	return &shelfNext{files: f, plan: p, hash: hash}
}

// checkedFile holds a file against the shelf. What the owner says about memory and the name of the page changes nothing.
func (m *Manager) checkedFile(ctx context.Context, app string, f ServerAppFiles) Checked {
	if _, _, ok := m.o.Shelf.Of(f.Compose); !ok {
		return ""
	}
	if f.Override == "" {
		return CheckedAsIs
	}
	with, _ := m.parse(ctx, app, f)
	f.Override = ""
	without, _ := m.parse(ctx, app, f)
	a, _ := json.Marshal(besideTheOwner(with))
	b, _ := json.Marshal(besideTheOwner(without))
	if with.App == "" || !bytes.Equal(a, b) {
		return CheckedChanged
	}
	return CheckedAsIs
}

func besideTheOwner(p spec.Plan) spec.Plan {
	p.Services = slices.Clone(p.Services)
	for i := range p.Services {
		l := &p.Services[i].Limits
		l.Memory, l.MemoryAndSwap, l.MemoryFrom, l.Reserved = 0, 0, "", 0
	}
	if p.Web != nil {
		w := *p.Web
		w.Name = ""
		p.Web = &w
	}
	return p
}

// version writes what the next file has for a service.
func (f *fromShelf) version(x *ServerAppVersion, now spec.Service, at time.Time) {
	x.Looked = at.Unix()
	if f.next == nil {
		return
	}
	next, ok := f.next.plan.Service(now.Name)
	if !ok || next.Image == now.Image {
		return
	}
	x.Tag, x.Digest, x.Person, x.Kind = next.Image.Tag, next.Image.Digest, f.app.Person, UpdateBig
	if next.Image.Source == now.Image.Source {
		x.Kind = kindOf(now.Image.Tag, next.Image.Tag)
	}
}

// allowed refuses what is known not to work. An app whose data waits here may come back, whatever its last test said.
func (m *Manager) allowed(ctx context.Context, r record, p spec.Plan, kind JobKind, again bool) error {
	needed := !r.isNew() && r.runs.plan.Web != nil && r.runs.plan.Web.Secure
	if p.Web != nil && p.Web.Secure && !needed && !m.o.Secure(ctx) {
		return ErrSecure
	}
	if kind != Change && !again {
		if from := m.shelfOf(ctx, r.ID, r.newest.Tree); from != nil && from.app.Broken {
			return ErrBroken
		}
	}
	return nil
}
