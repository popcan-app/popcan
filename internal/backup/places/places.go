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

	KindGoogle   Kind = "google"
	KindDropbox  Kind = "dropbox"
	KindOneDrive Kind = "onedrive"
	KindWebDAV   Kind = "webdav"
	// KindMachine is another machine of the same Popcan.
	KindMachine Kind = "machine"
)

// Cloud says that the owner signs in to a place at its own page.
func (k Kind) Cloud() bool { return k == KindGoogle || k == KindDropbox || k == KindOneDrive }

// Door says that the program reaches a place through this process.
func (k Kind) Door() bool { return k.Cloud() || k == KindWebDAV || k == KindMachine }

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
	// Disk is the id of a disk of this server.
	Disk string `json:"disk,omitempty"`
	// Folder is below the bucket, or a path on the SFTP server.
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

	// Client is the owner's own registration at a cloud, empty for Popcan's.
	Client string `json:"client,omitempty"`
	// Account is the lasting id of the account at a cloud, AccountName what the owner knows it by.
	Account     string `json:"account,omitempty"`
	AccountName string `json:"accountName,omitempty"`
	Machine     string `json:"machine,omitempty"`

	// Grant is the refresh token of a cloud.
	Grant        engine.Secret `json:"-"`
	ClientSecret engine.Secret `json:"-"`

	Key      engine.Secret `json:"-"`
	Password engine.Secret `json:"-"`
	Secret   engine.Secret `json:"-"`
}

type Options struct {
	// Keys is the folder of the lists and of the copies of key files. It is made when it is first needed.
	Keys string
	// Areas is the folder of the areas on this server.
	Areas string
	// Disks are the further disks of this server; nil has none.
	Disks Disks
	// Free tells how many bytes are free where a folder lies.
	Free func(folder string) (int64, error)
	// Allow says which addresses a place may have; nil is dialguard.Network.
	Allow func(netip.Addr) bool
	// Doors lead to the kinds that are behind a door; nil has none.
	Doors Doors
	// Apps says that a bucket at an address of S3Address belongs to the storages of server apps. No place may have it.
	Apps func(address, bucket string) bool
}

// Disks tells where a disk is open now and which are lost together.
type Disks interface {
	// Ready is asked before anything is read or written on a disk. An error means that it is not there.
	Ready(ctx context.Context, id string) (folder string, err error)
	// SharesDrive has the main disk as an empty id, and this machine as an empty one.
	SharesDrive(ctx context.Context, machine, a, b string) (bool, error)
}

// Doors are the ways to places the program cannot reach by itself.
type Doors interface {
	// Knock asks whether a place answers and takes the sign-in.
	Knock(ctx context.Context, p Place) error
	Reach(ctx context.Context, p Place, thing string) (engine.Reach, error)
	// Folders are the names of the folders directly in folder.
	Folders(ctx context.Context, p Place, folder string) ([]string, error)
	ReadNote(ctx context.Context, p Place, name string) ([]byte, error)
	WriteNote(ctx context.Context, p Place, name string, raw []byte) error
	// Room is what the account of a place had when it last said so; total is 0 when it does not say.
	Room(p Place) (used, total int64)
	// Leave takes back what the owner allowed Popcan there, where the place can do that.
	Leave(ctx context.Context, p Place) error
}

// ErrNotBuilt is a kind of place this version cannot reach yet.
var ErrNotBuilt = errors.New("places: not built yet")

// Closed are doors that lead nowhere yet.
type Closed struct{}

func (Closed) Knock(context.Context, Place) error { return ErrNotBuilt }

func (Closed) Reach(context.Context, Place, string) (engine.Reach, error) {
	return engine.Reach{}, ErrNotBuilt
}
func (Closed) Folders(context.Context, Place, string) ([]string, error) { return nil, ErrNotBuilt }
func (Closed) ReadNote(context.Context, Place, string) ([]byte, error)  { return nil, ErrNotBuilt }
func (Closed) WriteNote(context.Context, Place, string, []byte) error   { return ErrNotBuilt }
func (Closed) Room(Place) (used, total int64)                           { return 0, 0 }
func (Closed) Leave(context.Context, Place) error                       { return ErrNotBuilt }

// Room is what the account of a place behind a door has, 0 and 0 when nobody said.
func (b *Book) Room(p Place) (used, total int64) {
	if !p.Kind.Door() {
		return 0, 0
	}
	return b.o.Doors.Room(p)
}

// Leave takes the grant of a place that was removed back at its cloud.
func (b *Book) Leave(ctx context.Context, p Place) error {
	if !p.Kind.Cloud() {
		return nil
	}
	return b.o.Doors.Leave(ctx, p)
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
	// trying is the place whose test goes on.
	trying *Place

	// broken is set by Open alone.
	broken bool
	// hangs has the disks that a note was asked of and that did not answer yet.
	hangs sync.Map
}

// Open reads the lists. With ErrFile the book still knows this server and refuses every change.
func Open(o Options) (*Book, error) {
	if o.Allow == nil {
		o.Allow = dialguard.Network.Allows
	}
	if o.Doors == nil {
		o.Doors = Closed{}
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

// HasBucket says that a place keeps backups in a bucket, at an address of S3Address.
func (b *Book) HasBucket(address, bucket string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.ContainsFunc(slices.Concat(b.list.Places, b.found.Places), func(p Place) bool {
		return p.Kind == KindS3 && p.Address == address && p.Bucket == bucket
	})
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
	if at >= 0 && in.Kind.Cloud() && in.Grant.Empty() {
		in.Grant, in.Client, in.ClientSecret, in.Account, in.AccountName = old.Grant, old.Client, old.ClientSecret, old.Account, old.AccountName
	}
	if err := in.tidy(); err != nil {
		return Place{}, err
	}
	if at >= 0 && in.Kind.Cloud() && in.target() != old.target() {
		return Place{}, wrong("signIn")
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
	if in.Kind == KindS3 && b.o.Apps != nil && b.o.Apps(in.Address, in.Bucket) {
		return Place{}, wrong("bucket")
	}
	if slices.ContainsFunc(l.Places, func(p Place) bool { return p.ID != in.ID && p.spot() == in.spot() }) {
		return Place{}, ErrDuplicate
	}
	undo := func() {}
	if in.Kind == KindDisk && in.Disk != old.Disk {
		var err error
		if undo, err = b.mark(ctx, in); errors.Is(err, ErrInvalid) {
			return Place{}, err
		} else if err != nil {
			return Place{}, &Trouble{Step: StepReach, Err: err}
		}
	}
	leave, err := b.try(ctx, in, test)
	defer leave()
	if err == nil {
		in, err = b.enter(in, at < 0)
	}
	if err != nil {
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
	return b.edit(func(l *list) error {
		l.Places = slices.DeleteFunc(l.Places, func(p Place) bool { return p.ID == id })
		return nil
	})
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

// OnThisDisk says whether a place is lost together with the disk of this server. It is true too when nobody knows.
func (b *Book) OnThisDisk(ctx context.Context, p Place) bool { return b.OnDisk(ctx, p, "") }

// OnDisk says that of any disk of this server.
func (b *Book) OnDisk(ctx context.Context, p Place, disk string) bool {
	if p.Kind != KindHere && p.Kind != KindDisk {
		return false
	}
	at := p.Disk
	if p.Kind == KindHere {
		at = ""
	}
	if at == disk || b.o.Disks == nil {
		return true
	}
	same, err := b.o.Disks.SharesDrive(ctx, "", disk, at)
	return same || err != nil
}

// Gone says that a place is a disk that is not connected now.
func (b *Book) Gone(ctx context.Context, p Place) bool {
	if p.Kind != KindDisk {
		return false
	}
	_, err := b.base(ctx, p)
	return err != nil
}

// Free is how many bytes are free in a place of this server, 0 when nobody knows.
func (b *Book) Free(ctx context.Context, p Place) int64 {
	if p.Kind != KindDisk || b.o.Free == nil {
		return 0
	}
	at, err := b.base(ctx, p)
	if err != nil {
		return 0
	}
	n, err := b.o.Free(at)
	if err != nil {
		return 0
	}
	return n
}

// base is the folder for backups on a disk that is open now.
func (b *Book) base(ctx context.Context, p Place) (string, error) {
	if b.o.Disks == nil {
		return "", engine.ErrPlaceGone
	}
	at, err := b.o.Disks.Ready(ctx, p.Disk)
	if err != nil || at == "" {
		return "", engine.ErrPlaceGone
	}
	at = filepath.Join(at, backupsDir)
	if st, err := os.Lstat(at); err != nil || !st.IsDir() {
		return "", engine.ErrPlaceGone
	}
	return at, nil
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

// enter keeps a place that passed its test, with the sign-in a cloud renewed meanwhile.
func (b *Book) enter(in Place, add bool) (Place, error) {
	return in, b.edit(func(l *list) error {
		if b.trying != nil {
			in.Grant = b.trying.Grant
		}
		if add {
			l.Places = append(l.Places, in)
			return nil
		}
		at := slices.IndexFunc(l.Places, func(p Place) bool { return p.ID == in.ID })
		if at < 0 {
			return ErrNotFound
		}
		l.Places[at] = in
		return nil
	})
}

// try runs a test of a place that is not in the list yet, or not so. leave ends what Renew may do for it.
func (b *Book) try(ctx context.Context, p Place, test func(context.Context, Place) error) (leave func(), err error) {
	b.mu.Lock()
	b.trying = &p
	b.mu.Unlock()
	leave = func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.trying = nil
	}
	if test == nil {
		return leave, nil
	}
	return leave, test(ctx, p)
}

// Renew keeps the refresh token a cloud gave instead of was, also for a place that is being tried. It waits for no change
// and no test. ErrNotFound is a place that is in neither, or that has another token by now.
func (b *Book) Renew(id string, was, now engine.Secret) error {
	if now.Empty() {
		return ErrInvalid
	}
	is := func(p Place) bool { return p.ID == id && p.Kind.Cloud() && p.Grant.Open() == was.Open() }
	b.mu.Lock()
	tried := b.trying != nil && is(*b.trying)
	if tried {
		b.trying.Grant = now
	}
	b.mu.Unlock()
	err := b.edit(func(l *list) error {
		at := slices.IndexFunc(l.Places, is)
		if at < 0 {
			return ErrNotFound
		}
		l.Places[at].Grant = now
		return nil
	})
	if !errors.Is(err, ErrNotFound) {
		return err
	}
	b.mu.Lock()
	found := slices.IndexFunc(b.found.Places, is) >= 0
	b.mu.Unlock()
	if found {
		return b.refind(func(p *Place) bool {
			if !is(*p) {
				return false
			}
			p.Grant = now
			return true
		})
	}
	if tried {
		return nil
	}
	return ErrNotFound
}

// edit changes the list as it is now and keeps it.
func (b *Book) edit(do func(*list) error) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	l := b.list
	l.Places = slices.Clone(l.Places)
	if err := do(&l); err != nil {
		return err
	}
	return b.write(l)
}

func (b *Book) keep(l list) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.write(l)
}

// write wants mu held.
func (b *Book) write(l list) error {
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
	b.list = l
	return nil
}
