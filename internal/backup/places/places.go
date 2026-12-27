// Package places keeps where backups go: this server, another disk, SFTP and S3, with their secrets, and tells an engine
// the way to an area there.
package places

import (
	"context"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"syscall"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/dialguard"
	"github.com/popcan-app/popcan/internal/ids"
)

type Kind string

const (
	KindHere Kind = "here"
	KindDisk Kind = "disk"
	KindSFTP Kind = "sftp"
	KindS3   Kind = "s3"
)

// Here is the id of the place on this server, which is always there and in no file.
const Here = "here"

// Max is how many places a server has besides itself.
const Max = 20

var (
	ErrInvalid   = errors.New("places: this cannot be used")
	ErrNotFound  = errors.New("places: no such place")
	ErrDuplicate = errors.New("places: this place is already in the list")
	ErrLimit     = errors.New("places: too many places")
	// ErrFile is a list of places that cannot be read. Nothing is written over it.
	ErrFile = errors.New("places: the list of places on this server cannot be read")
)

// Place is what the owner typed and what Popcan added. Secrets are never part of its JSON.
type Place struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind Kind   `json:"kind"`
	// Server names the folder of the server whose areas these are.
	Server string `json:"server,omitempty"`
	// Folder is below the folder for disks, below the bucket, or a path on the SFTP server.
	Folder string `json:"folder,omitempty"`

	Host string `json:"host,omitempty"`
	Port int    `json:"port,omitempty"`
	User string `json:"user,omitempty"`
	// HostKey is the key the owner accepted, as a line of authorized_keys.
	HostKey string `json:"hostKey,omitempty"`
	// ByKey signs in with the key pair Popcan made, else with Password.
	ByKey bool `json:"byKey,omitempty"`

	Address   string `json:"address,omitempty"`
	Region    string `json:"region,omitempty"`
	Bucket    string `json:"bucket,omitempty"`
	AccessKey string `json:"accessKey,omitempty"`

	Key      engine.Secret `json:"-"`
	Password engine.Secret `json:"-"`
	Secret   engine.Secret `json:"-"`
}

type Options struct {
	// Keys is the folder of the lists and of the copies of key files. It is made when it is first needed.
	Keys string
	// Areas is the folder of the areas on this server.
	Areas string
	// Disks is the folder other disks are mounted under.
	Disks string
	// Allow says which addresses a place may have; nil is dialguard.Network.
	Allow func(netip.Addr) bool
}

// Book is the list of places. It is safe for concurrent use.
type Book struct {
	o     Options
	limit time.Duration

	// change is held for a whole change, also while a place is tried, so two never run side by side.
	change sync.Mutex
	mu     sync.Mutex
	list   list
	found  list

	// broken is set by Open alone.
	broken bool
	// hangs has the folders of disks that a note was asked of and that did not answer yet.
	hangs sync.Map
}

// Open reads the lists. With ErrFile the book still knows this server and refuses every change.
func Open(o Options) (*Book, error) {
	if o.Allow == nil {
		o.Allow = dialguard.Network.Allows
	}
	b := &Book{o: o, limit: tryLimit}
	sweep(o.Keys)
	l, err := read(filepath.Join(o.Keys, fileList))
	if err != nil {
		b.broken = true
		return b, err
	}
	b.list = l
	if f, err := read(filepath.Join(o.Keys, fileFound)); err == nil {
		b.found = f
	}
	return b, nil
}

func (b *Book) here() Place { return Place{ID: Here, Kind: KindHere} }

// List has this server first and the others in the order they were added.
func (b *Book) List() []Place {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]Place{b.here()}, b.list.Places...)
}

func (b *Book) Get(id string) (Place, error) { return pick(b.List(), id) }

func pick(all []Place, id string) (Place, error) {
	i := slices.IndexFunc(all, func(p Place) bool { return p.ID == id })
	if i < 0 {
		return Place{}, ErrNotFound
	}
	return all[i], nil
}

// Save adds a place, or changes the one with the id of in. Secrets left empty stay as they were while they go to the
// same address. Before anything is kept, test tries the finished place; its error is the answer.
func (b *Book) Save(ctx context.Context, in Place, test func(context.Context, Place) error) (Place, error) {
	b.change.Lock()
	defer b.change.Unlock()
	if err := b.ready(); err != nil {
		return Place{}, err
	}
	l := b.now()
	at, old := -1, Place{}
	switch {
	case in.ID != "":
		if at = slices.IndexFunc(l.Places, func(p Place) bool { return p.ID == in.ID }); at < 0 {
			return Place{}, ErrNotFound
		}
		old = l.Places[at]
		if in.Kind != old.Kind {
			return Place{}, wrong("kind")
		}
	case len(l.Places) >= Max:
		return Place{}, ErrLimit
	default:
		in.ID, old.Server = ids.New(""), l.Server
	}
	in.Server, in.Key = old.Server, old.Key
	if in.Kind == KindSFTP && in.ByKey && in.Key.Empty() {
		in.Key = l.key
	}
	if err := in.tidy(); err != nil {
		return Place{}, err
	}
	if at >= 0 && in.target() == old.target() {
		if in.Password.Empty() && !in.ByKey {
			in.Password = old.Password
		}
		if in.Secret.Empty() {
			in.Secret = old.Secret
		}
	}
	if err := errors.Join(in.secrets(), in.allowed(b.o.Allow)); err != nil {
		return Place{}, err
	}
	if slices.ContainsFunc(l.Places, func(p Place) bool { return p.ID != in.ID && p.spot() == in.spot() }) {
		return Place{}, ErrDuplicate
	}
	undo := func() {}
	if in.Kind == KindDisk && in.Folder != old.Folder {
		var err error
		if undo, err = b.mark(in); errors.Is(err, ErrInvalid) {
			return Place{}, err
		} else if err != nil {
			return Place{}, &Trouble{Step: StepReach, Err: err}
		}
	}
	if test != nil {
		if err := test(ctx, in); err != nil {
			undo()
			return Place{}, err
		}
	}
	if at < 0 {
		l.Places = append(l.Places, in)
	} else {
		l.Places[at] = in
	}
	if err := b.keep(l); err != nil {
		undo()
		return Place{}, err
	}
	return in, nil
}

// Remove forgets a place and its secrets. What lies there stays.
func (b *Book) Remove(id string) error {
	b.change.Lock()
	defer b.change.Unlock()
	if err := b.ready(); err != nil {
		return err
	}
	l := b.now()
	if _, err := pick(l.Places, id); err != nil {
		return err
	}
	if err := b.unfind(id); err != nil {
		return err
	}
	l.Places = slices.DeleteFunc(l.Places, func(p Place) bool { return p.ID == id })
	return b.keep(l)
}

// PublicKey is the line the owner copies to an SFTP server before the place is added.
func (b *Book) PublicKey() (string, error) {
	l, err := b.self()
	if err != nil {
		return "", err
	}
	return publicLine(l.key)
}

// self is the list with the server's name, writer and key pair. It waits for no change once they are there, because
// what tries a place asks for them too.
func (b *Book) self() (list, error) {
	if l := b.now(); l.Server != "" {
		return l, nil
	}
	b.change.Lock()
	defer b.change.Unlock()
	if err := b.ready(); err != nil {
		return list{}, err
	}
	return b.now(), nil
}

// PublicKey is the line for the SFTP server of a place that signs in by key.
func (p Place) PublicKey() (string, error) {
	if p.Kind != KindSFTP || p.Key.Empty() {
		return "", ErrNotFound
	}
	return publicLine(p.Key)
}

// Fingerprint is that of the accepted host key.
func (p Place) Fingerprint() string {
	k, _, _, _, err := ssh.ParseAuthorizedKey([]byte(p.HostKey))
	if err != nil {
		return ""
	}
	return ssh.FingerprintSHA256(k)
}

// OnThisDisk says whether a place is lost together with the disk of this server. It is true too for a disk that is not mounted now.
func (b *Book) OnThisDisk(p Place) bool {
	if p.Kind == KindHere {
		return true
	}
	if p.Kind != KindDisk {
		return false
	}
	var here, there syscall.Stat_t
	return syscall.Stat(existing(b.o.Areas), &here) == nil && syscall.Stat(filepath.Join(b.o.Disks, p.Folder), &there) == nil && here.Dev == there.Dev
}

func existing(dir string) string {
	for {
		if _, err := os.Stat(dir); err == nil || filepath.Dir(dir) == dir {
			return dir
		}
		dir = filepath.Dir(dir)
	}
}

func (b *Book) now() list {
	b.mu.Lock()
	defer b.mu.Unlock()
	l := b.list
	l.Places = slices.Clone(l.Places)
	return l
}

// ready gives the server its name, its writer and its key pair before the first change.
func (b *Book) ready() error {
	if b.broken {
		return ErrFile
	}
	l := b.now()
	if l.Server != "" {
		return nil
	}
	key, err := newKey()
	if err != nil {
		return err
	}
	l.Server, l.Writer, l.key = ids.New("")[:serverLen], ids.New(""), key
	return b.keep(l)
}

func (b *Book) keep(l list) error {
	raw, err := l.encode()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(b.o.Keys, 0o700); err != nil {
		return err
	}
	if err := put(filepath.Join(b.o.Keys, fileList), raw, 0o600); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.list = l
	return nil
}
