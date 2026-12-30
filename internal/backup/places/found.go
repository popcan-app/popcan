package places

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

// Export is the list for the backup of Popcan, with its secrets; nil when there is none.
func (b *Book) Export() ([]byte, error) {
	if b.broken {
		return nil, ErrFile
	}
	l := b.now()
	if l.Server == "" {
		return nil, nil
	}
	return l.encode()
}

// Suggest keeps the places of a restored backup as suggestions. A server with places of its own takes none.
func (b *Book) Suggest(raw []byte) error {
	b.change.Lock()
	defer b.change.Unlock()
	l, err := decode(raw)
	if err != nil {
		return err
	}
	if b.broken {
		return ErrFile
	}
	if len(b.now().Places) > 0 || len(l.Places) == 0 {
		return nil
	}
	return b.keepFound(l)
}

func (b *Book) keepFound(l list) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	at := filepath.Join(b.o.Keys, fileFound)
	if len(l.Places) == 0 {
		if err := os.Remove(at); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	} else {
		raw, err := l.encode()
		if err != nil {
			return err
		}
		if err := os.MkdirAll(b.o.Keys, 0o700); err != nil {
			return err
		}
		if err := put(at, raw, 0o600); err != nil {
			return err
		}
	}
	b.found = l
	return nil
}

// SuggestAlso adds the place a backup was found in, for a backup that was made before the place was in the list. raw is
// the list of that backup, if it has one.
func (b *Book) SuggestAlso(raw []byte, p Place) error {
	if !p.Kind.Door() {
		return nil
	}
	b.change.Lock()
	defer b.change.Unlock()
	if b.broken {
		return ErrFile
	}
	if len(b.now().Places) > 0 {
		return nil
	}
	b.mu.Lock()
	l := b.found
	b.mu.Unlock()
	if len(l.Places) == 0 {
		var err error
		if l, err = decode(raw); err != nil {
			if err := b.ready(); err != nil {
				return err
			}
			own := b.now()
			l = list{Server: p.Server, Writer: own.Writer, key: own.key}
		}
	}
	if len(l.Places) >= Max || slices.ContainsFunc(l.Places, func(o Place) bool { return o.ID == p.ID || o.spot() == p.spot() }) {
		return nil
	}
	l.Places = append(slices.Clone(l.Places), p)
	return b.keepFound(l)
}

// Regrant gives the suggested places of the account of p its sign-in, which is newer than the one in the backup.
func (b *Book) Regrant(p Place) error {
	if p.Kind == KindWebDAV && !p.Password.Empty() {
		return b.refind(func(q *Place) bool {
			same := q.Kind == p.Kind && q.target() == p.target()
			if same {
				q.Password = p.Password
			}
			return same
		})
	}
	if !p.Kind.Cloud() || p.Grant.Empty() || p.Account == "" {
		return ErrInvalid
	}
	return b.refind(func(q *Place) bool {
		if q.Kind != p.Kind || q.Client != p.Client || q.Account != p.Account {
			return false
		}
		q.Grant, q.AccountName = p.Grant, p.AccountName
		return true
	})
}

// refind changes suggested places. ErrNotFound says that change took none.
func (b *Book) refind(change func(*Place) bool) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	l, hit := b.found, false
	l.Places = slices.Clone(l.Places)
	for i := range l.Places {
		hit = change(&l.Places[i]) || hit
	}
	if !hit {
		return ErrNotFound
	}
	raw, err := l.encode()
	if err != nil {
		return err
	}
	if err := put(filepath.Join(b.o.Keys, fileFound), raw, 0o600); err != nil {
		return err
	}
	b.found = l
	return nil
}

// unfind drops one suggestion with its secrets.
func (b *Book) unfind(id string) error {
	b.mu.Lock()
	l := b.found
	b.mu.Unlock()
	n := len(l.Places)
	l.Places = slices.DeleteFunc(slices.Clone(l.Places), func(p Place) bool { return p.ID == id })
	if len(l.Places) == n {
		return nil
	}
	return b.keepFound(l)
}

// Suggested are places of a restored backup nobody said yes to. They may be read through At and never written.
func (b *Book) Suggested() []Place {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(b.found.Places), func(p Place) bool {
		return slices.ContainsFunc(b.list.Places, func(o Place) bool { return o.ID == p.ID })
	})
}

// Accept goes on where the other server stopped, in its folder. test has to Take every area there.
func (b *Book) Accept(ctx context.Context, id string, test func(context.Context, Place) error) (Place, error) {
	b.change.Lock()
	defer b.change.Unlock()
	if err := b.ready(); err != nil {
		return Place{}, err
	}
	p, err := pick(b.Suggested(), id)
	if err != nil {
		return Place{}, err
	}
	l := b.now()
	if len(l.Places) >= Max {
		return Place{}, ErrLimit
	}
	if slices.ContainsFunc(l.Places, func(o Place) bool { return o.spot() == p.spot() }) {
		return Place{}, ErrDuplicate
	}
	if err := p.allowed(b.o.Allow); err != nil {
		return Place{}, err
	}
	leave, err := b.try(ctx, p, test)
	defer leave()
	if err != nil {
		return Place{}, err
	}
	if p, err = b.enter(p, true); err != nil {
		return Place{}, err
	}
	_ = b.unfind(id)
	return p, nil
}

// Dismiss forgets the suggestions and their secrets.
func (b *Book) Dismiss() error {
	b.change.Lock()
	defer b.change.Unlock()
	return b.keepFound(list{})
}
