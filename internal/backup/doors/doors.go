// Package doors leads to the places the backup program does not reach by itself.
package doors

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/backup/clouds"
	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/backup/rest"
	"github.com/popcan-app/popcan/internal/backup/webdav"
)

const (
	packMiB = 64
	readme  = "READ ME.txt"
	words   = "Encrypted backups of Popcan. Do not change or delete anything here.\nYou need your backup key to open them.\n"
	// stays is how long a drive is kept that nobody asks for.
	stays = 12 * time.Hour
	// roomEvery is how often work on a place asks for the room of its account.
	roomEvery = time.Hour
	// roomWait is short, since the work on the place waits for it.
	roomWait = 15 * time.Second
)

type Options struct {
	Door      *rest.Door
	Providers map[clouds.Cloud]clouds.Provider
	// Clients are the registrations of this build.
	Clients map[clouds.Cloud]clouds.Client
	// Cloud reaches the clouds, see PublicClient.
	Cloud *http.Client
	// WebDAV makes the client for an address, by default one that dials what Allow lets in.
	WebDAV func(address string) *http.Client
	Allow  func(netip.Addr) bool
	// Machine opens the shelf of another machine.
	Machine func(id string) clouds.Drive
	// Renew keeps a refresh token for a place, see places.Book.
	Renew func(id string, was, now engine.Secret) error
	Now   func() time.Time
}

type Doors struct {
	o  Options
	mu sync.Mutex
	at map[string]*held
}

var _ places.Doors = (*Doors)(nil)

func New(o Options) *Doors {
	if o.WebDAV == nil {
		o.WebDAV = func(address string) *http.Client { return homeClient(address, o.Allow) }
	}
	return &Doors{o: o, at: map[string]*held{}}
}

type sum [sha256.Size]byte

// held is one account with whoever uses it.
type held struct {
	drive clouds.Drive

	mu sync.Mutex
	// was are all refresh tokens this drive had, now is the last one, ids the places that have it.
	was  map[sum]bool
	now  engine.Secret
	ids  map[string]bool
	room clouds.Room
	// asked is when it was asked for the room, last when anybody used it.
	asked, last time.Time
}

func of(s engine.Secret) sum { return sha256.Sum256([]byte(s.Open())) }

func (d *Doors) client(p places.Place) (clouds.Client, error) {
	if p.Client != "" {
		return clouds.Client{ID: p.Client, Secret: p.ClientSecret}, nil
	}
	c, ok := d.o.Clients[clouds.Cloud(p.Kind)]
	if !ok {
		return c, engine.ErrRefused
	}
	return c, nil
}

func (d *Doors) held(p places.Place) (*held, error) {
	key := strings.Join([]string{string(p.Kind), p.Client, p.Account, p.Address, p.User, p.Folder, p.Machine}, "\n")
	secret := p.Grant
	if p.Kind == places.KindWebDAV {
		secret = p.Password
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for at, h := range d.at {
		if h.idle(d.o.Now()) {
			delete(d.at, at)
		}
	}
	h := d.at[key]
	if h != nil && h.knows(secret, p.ID, d.o.Now()) {
		return h, nil
	}
	next := &held{was: map[sum]bool{of(secret): true}, now: secret, ids: map[string]bool{p.ID: true}, last: d.o.Now()}
	switch {
	case p.Kind.Cloud():
		c, err := d.client(p)
		if err != nil {
			return nil, err
		}
		provider := d.o.Providers[clouds.Cloud(p.Kind)]
		if provider == nil {
			return nil, places.ErrNotBuilt
		}
		if h != nil {
			// Whoever still has a token from before the last sign-in means the same account.
			next.inherit(h)
		}
		next.drive = provider.Open(c, clouds.Grant{Refresh: p.Grant, Account: p.Account, Name: p.AccountName}, clouds.Options{
			HTTP: d.o.Cloud, Now: d.o.Now, Renewed: func(_ context.Context, now engine.Secret) error { return next.renewed(now, d.o.Renew) },
		})
	case p.Kind == places.KindWebDAV:
		next.drive = webdav.Open(webdav.Server{Address: p.Address, User: p.User, Password: p.Password, Folder: p.Folder}, d.o.WebDAV(p.Address))
	case p.Kind == places.KindMachine && d.o.Machine != nil:
		next.drive = d.o.Machine(p.Machine)
	default:
		return nil, places.ErrNotBuilt
	}
	d.at[key] = next
	return next, nil
}

func (h *held) knows(s engine.Secret, id string, now time.Time) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.was[of(s)] {
		return false
	}
	h.last = now
	h.ids[id] = true
	return true
}

func (h *held) idle(now time.Time) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return now.Sub(h.last) > stays
}

func (h *held) inherit(old *held) {
	old.mu.Lock()
	defer old.mu.Unlock()
	for s := range old.was {
		h.was[s] = true
	}
	h.room = old.room
}

func (h *held) renewed(now engine.Secret, keep func(string, engine.Secret, engine.Secret) error) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	for id := range h.ids {
		err := keep(id, h.now, now)
		if errors.Is(err, places.ErrNotFound) {
			delete(h.ids, id)
			continue
		}
		if err != nil {
			return err
		}
	}
	h.was[of(now)], h.now = true, now
	return nil
}

func (d *Doors) Knock(ctx context.Context, p places.Place) error {
	h, err := d.held(p)
	if err != nil {
		return err
	}
	room, err := h.drive.Knock(ctx)
	if err != nil {
		return told(err)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.room, h.asked = room, d.o.Now()
	return nil
}

// askRoom keeps the room of an account fresh while there is work on it. The work itself finds out what is wrong.
func (d *Doors) askRoom(ctx context.Context, h *held) {
	h.mu.Lock()
	now := d.o.Now()
	due := now.Sub(h.asked) >= roomEvery
	if due {
		h.asked = now
	}
	h.mu.Unlock()
	if !due {
		return
	}
	ctx, stop := context.WithTimeout(ctx, roomWait)
	defer stop()
	if room, err := h.drive.Knock(ctx); err == nil {
		h.mu.Lock()
		h.room = room
		h.mu.Unlock()
	}
}

// Room is what the account had when it was last asked, zero when it does not say.
func (d *Doors) Room(p places.Place) (used, total int64) {
	h, err := d.held(p)
	if err != nil {
		return 0, 0
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.room.Used, h.room.Total
}

func (d *Doors) Leave(ctx context.Context, p places.Place) error {
	if !p.Kind.Cloud() {
		return nil
	}
	h, err := d.held(p)
	if err != nil {
		return err
	}
	c, err := d.client(p)
	if err != nil {
		return err
	}
	h.mu.Lock()
	g := clouds.Grant{Refresh: h.now, Account: p.Account, Name: p.AccountName}
	h.mu.Unlock()
	return d.o.Providers[clouds.Cloud(p.Kind)].End(ctx, c, g)
}

// told gives an error of a way the word places have for it.
func told(err error) error {
	switch {
	case errors.Is(err, webdav.ErrSignIn):
		return errors.Join(places.ErrSignIn, engine.ErrRefused)
	case errors.Is(err, webdav.ErrProtocol):
		return errors.Join(places.ErrProtocol, engine.ErrPlaceGone)
	}
	return err
}

func inPlace(p places.Place, folder string) string {
	if p.Kind != places.KindWebDAV || p.Folder == "" {
		return folder
	}
	return strings.Trim(strings.TrimPrefix(folder, p.Folder), "/")
}

func (d *Doors) Folders(ctx context.Context, p places.Place, folder string) ([]string, error) {
	h, err := d.held(p)
	if err != nil {
		return nil, err
	}
	got, err := h.drive.Folders(ctx, inPlace(p, folder))
	return got, told(err)
}

func (d *Doors) ReadNote(ctx context.Context, p places.Place, name string) ([]byte, error) {
	h, err := d.held(p)
	if err != nil {
		return nil, err
	}
	raw, err := h.drive.Note(ctx, name)
	if err == nil && len(raw) > places.MaxNote {
		return nil, places.ErrFile
	}
	return raw, told(err)
}

func (d *Doors) WriteNote(ctx context.Context, p places.Place, name string, raw []byte) error {
	h, err := d.held(p)
	if err != nil {
		return err
	}
	return told(h.drive.PutNote(ctx, name, raw))
}

func (d *Doors) Reach(ctx context.Context, p places.Place, thing string) (engine.Reach, error) {
	h, err := d.held(p)
	if err != nil {
		return engine.Reach{}, err
	}
	files, err := h.drive.Area(ctx, path.Join("popcan-"+p.Server, thing))
	if err != nil {
		return engine.Reach{}, told(err)
	}
	d.askRoom(ctx, h)
	r := d.o.Door.Open(way{Files: files, drive: h.drive, silent: p.Kind == places.KindMachine})
	return engine.Reach{
		URL: r.URL(), Options: []engine.Word{engine.Text("rest.connections=2")},
		Ends: []engine.End{{Host: rest.Host, Port: rest.Port}}, Pack: packMiB, Why: r.Why,
	}, nil
}

// way tells what a place says in the words of places, and leaves a note for the owner beside the first area.
type way struct {
	rest.Files
	drive  clouds.Drive
	silent bool
}

func (w way) List(ctx context.Context, folder string) ([]rest.File, error) {
	got, err := w.Files.List(ctx, folder)
	return got, told(err)
}

func (w way) Stat(ctx context.Context, name string) (rest.File, error) {
	got, err := w.Files.Stat(ctx, name)
	return got, told(err)
}

func (w way) Open(ctx context.Context, name string, offset, length int64) (io.ReadCloser, error) {
	got, err := w.Files.Open(ctx, name, offset, length)
	return got, told(err)
}

func (w way) Put(ctx context.Context, name string, size int64, from io.Reader) error {
	if err := w.Files.Put(ctx, name, size, from); err != nil {
		return told(err)
	}
	if name == "config" && !w.silent {
		if was, err := w.drive.Note(ctx, readme); err == nil && was == nil {
			_ = w.drive.PutNote(ctx, readme, []byte(words))
		}
	}
	return nil
}

func (w way) Remove(ctx context.Context, name string) error { return told(w.Files.Remove(ctx, name)) }

func plain(address string) bool {
	u, err := url.Parse(address)
	return err != nil || u.Scheme != "https"
}
