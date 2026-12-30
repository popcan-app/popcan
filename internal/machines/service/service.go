// Package service is the machines of one Popcan on the main one: who they are, how they come and go, where the phone is.
package service

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.zx2c4.com/wireguard/conn"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/link"
	"github.com/popcan-app/popcan/internal/machines/remote"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/serverapps/carry"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

var errNoKey = errors.New("machines: the main key is not the one of this Popcan")

const (
	// Port is the UDP port of the tunnel.
	Port = 20001

	tick   = 5 * time.Second
	reader = "machines"
)

type Options struct {
	Store   *store.Store
	Secrets secrets.Store
	// Dir holds what is this machine's own and in no backup: the term, and the main key for a Stash that lost it.
	Dir string
	// Phone is the id of the phone, Here the one of this machine.
	Phone string
	Here  remote.Place
	// Facts are those of this machine.
	Facts    func(ctx context.Context) wire.Facts
	Settings func(ctx context.Context, device string) wire.PhoneSettings
	On       func(ctx context.Context) bool
	// AppsOn is the switch of server apps.
	AppsOn func(ctx context.Context) bool
	// Name is what this machine is called at first.
	Name func(ctx context.Context) string
	// Addresses are where another machine finds this one. Panel is empty when none can.
	Addresses func(ctx context.Context) wire.Addresses
	Version   string
	// Digest names the image of this Popcan. Without it no other machine is updated.
	Digest func(ctx context.Context) (string, error)
	// Title is the name of an entry in Stash.
	Title func(ctx context.Context, entry string) string
	// Tell puts a line into the Inbox, Ask a question about a login. The answer comes through AnswerLogin.
	Tell func(ctx context.Context, title, body string)
	Ask  func(ctx context.Context, l Login) error
	// Room is how many more exits there may be.
	Room func(ctx context.Context) (int, error)
	// DeletePhone deletes the phone with its data, wherever it is.
	DeletePhone func(ctx context.Context) error
	// Exit opens a public address from another machine, or from this one when machine is not valid. Without it there are no
	// exits.
	Exit func(ctx context.Context, tun wire.Net, machine netip.Addr, to netip.AddrPort) (net.Conn, error)
	From func(*http.Request) netip.Addr
	// Copies says whether a machine has a run on the backups now. Only then, or with the phone on it, may it come to them.
	Copies func(machine netip.Addr) bool
	// HTTP reaches the lost server at its old address. Without it nobody is told.
	HTTP *http.Client
	// Notes are the backup places that another server of this Popcan may share.
	Notes func() []NotePlace
	// Settled is told whenever phones and apps that were held may go on. The place of the phone may be another one.
	Settled func()
	// Takes comes before the first order of a taking server: the panel's address of the backup may be that of the lost one.
	Takes func(ctx context.Context) error
	// Comes is the panel's address that Takes will set, empty when the one of the backup stays.
	Comes func(ctx context.Context) string
	// Taken comes after the owner's word, once in each run of the server.
	Taken func(ctx context.Context)
	// BackupAt is when the backup was made that this server began with, 0 when nobody knows.
	BackupAt int64
	// AppsTurnOn turns server apps on when a machine that was taken over has some.
	AppsTurnOn func(ctx context.Context) error
	// Stores are the places of the lost server's backups that are not used yet, and CopyOf says what is known of the copies of
	// an app: has, looks, waits (for a place) or none.
	Stores func(ctx context.Context) ([]machines.MainStore, error)
	// at is when the newest one was made.
	CopyOf func(ctx context.Context, app string) (is string, at int64, err error)
	// CopiesRead says that no newer copy of an app than the known one can come to light any more.
	CopiesRead func(ctx context.Context, app string) (bool, error)
	// Bring goes on with the way back of an app from its newest copy and says how far it is: waits, comes, back, failed with
	// a code, or none without a copy. ordered says that it was under way before.
	Bring func(ctx context.Context, app string, ordered bool) (state, code string, err error)
	// Home is where this machine itself is found at home, whatever the address of the panel is.
	Home func(ctx context.Context) string
	// Restored says that this run of the server began with a backup. Its owner was asked before whether the old one is off.
	Restored bool
	// Adopt gives an app the rows for what a machine has of it.
	Adopt func(ctx context.Context, a Adoption) error
	// Missing brings a phone or an app back that no machine has, or keeps it from coming back by itself.
	Missing func(ctx context.Context, kind, id string, back bool) error
	// Returned is told of a machine that joined again as itself.
	Returned func(machine string)
	// Replaced ends what this server does: another one took over.
	Replaced func(ctx context.Context)
	Port     uint16
	Bind     conn.Bind
	Now      func() time.Time
	Log      *slog.Logger

	tick, away time.Duration
	// loopback is for tests, whose servers have no other address.
	loopback bool
}

type Service struct {
	o     Options
	here  *maker
	users []machines.Users

	// peers is fired when others may enter, lines when the network of the phone has something new.
	peers, lines signal
	wake         chan struct{}
	ctx          context.Context
	cancel       context.CancelFunc
	works        sync.WaitGroup

	// making is held by whoever makes a phone, so that its place does not change meanwhile.
	making sync.RWMutex
	join   sync.Mutex
	raise  sync.Mutex
	rounds sync.Mutex
	place  sync.Mutex
	line   atomic.Pointer[line]
	// copies takes the connections other machines lend to a copy between two of them.
	copies carry.Hub
	// carrier copies the phone of this machine, nil when its engine cannot.
	carrier devices.DataCarrier
	// moves says that a phone can come here and go: carrier is there, and the engine starts one on trial.
	moves bool
	// newer is true once another main machine proved itself, and that is on the disk.
	newer atomic.Bool
	taken atomic.Bool
	// bringing says that somebody looks after the apps that come back.
	bringing atomic.Bool
	// keeping says the same of the answers that wait for their turn.
	keeping atomic.Bool
	// telling says it of the apps the owner has to choose about: their backup places may take long.
	telling atomic.Bool
	// alone is meetAlone.
	alone time.Duration
	// takes is held while the state of taking over changes, answers while an answer is carried out, places while the role does.
	takes, answers, places sync.Mutex
	// lostTold is when the lost server was looked for last.
	lostTold time.Time
	// otherTold is the same for the server this one took the role back from.
	otherTold time.Time
	notes
	// heir is the machine that may fetch the data of this one.
	heir atomic.Pointer[string]
	// next is where that machine will be as the main one, for the others.
	next atomic.Pointer[wire.Addresses]

	mu     sync.Mutex
	self   self
	placed db.PhonePlacedRow
	// taking is nil on a server that was never made from a backup, asks true until its owner says that it takes over.
	taking *taking
	asks   bool
	// read are the apps whose copies were all known at the last look.
	read   map[string]bool
	far    map[string]*far
	mine   said
	denied map[Login]time.Time
}

type self struct {
	id   string
	key  wire.PrivateKey
	term wire.Term
}

// line is this machine's end of the tunnel while it is open.
type line struct {
	*link.Main
	orders *http.Server
	since  time.Time
}

var (
	_ machines.Service = (*Service)(nil)
	_ machines.Lines   = (*Service)(nil)
	_ wire.Desk        = desk{}
)

// New reads where the phone is and opens nothing.
func New(ctx context.Context, o Options) (*Service, error) {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.Port == 0 {
		o.Port = Port
	}
	if o.tick == 0 {
		o.tick = tick
	}
	if o.away == 0 {
		o.away = link.Away
	}
	if o.AppsOn == nil {
		o.AppsOn = func(context.Context) bool { return false }
	}
	if o.Tell == nil {
		o.Tell = func(context.Context, string, string) {}
	}
	if o.Ask == nil {
		o.Ask = func(context.Context, Login) error { return nil }
	}
	if o.Title == nil {
		o.Title = func(context.Context, string) string { return "" }
	}
	s := &Service{o: o, wake: make(chan struct{}, 1), far: map[string]*far{}, denied: map[Login]time.Time{}, alone: meetAlone}
	s.here = &maker{Full: devices.Fill(o.Here.Phone), s: s}
	s.o.Here.Volumes, _ = o.Here.Phone.(devices.VolumeKeeper)
	s.carrier, _ = devices.As[devices.DataCarrier](o.Here.Phone)
	_, tries := devices.As[devices.Trier](o.Here.Phone)
	_, marks := devices.As[devices.CopyMarker](o.Here.Phone)
	s.moves = s.carrier != nil && tries && marks
	s.o.Here.Phone = s.here
	s.ctx, s.cancel = context.WithCancel(context.WithoutCancel(ctx))
	if err := s.readTaking(ctx); err != nil {
		return s, err
	}
	return s, s.readPlace(ctx)
}

// UsedBy adds a part that puts something on machines or needs them. It is for the start alone.
func (s *Service) UsedBy(u machines.Users) { s.users = append(s.users, u) }

// Kick is for a change of the switch or of the addresses.
func (s *Service) Kick() {
	s.peers.fire()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Service) Close() error {
	s.cancel()
	s.down()
	s.works.Wait()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, f := range s.far {
		_ = f.phone.Close()
	}
	return nil
}

// Forget is for a Popcan that begins anew: the rows are gone, and the next main key is another one.
func (s *Service) Forget(ctx context.Context) error {
	s.down()
	s.mu.Lock()
	for _, f := range s.far {
		_ = f.phone.Close()
	}
	s.self, s.far, s.mine, s.denied = self{}, map[string]*far{}, said{}, map[Login]time.Time{}
	s.taking, s.asks = nil, false
	s.mu.Unlock()
	var errs []error
	for _, f := range []string{s.termFile(), s.keyFile(), s.takingFile(), s.phoneFile()} {
		if err := os.Remove(f); !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	s.Kick()
	return errors.Join(append(errs, s.readPlace(ctx))...)
}

func (s *Service) down() {
	s.raise.Lock()
	defer s.raise.Unlock()
	if l := s.line.Swap(nil); l != nil {
		_, _ = l.orders.Close(), l.Close()
		s.lines.fire()
	}
}

// up opens the tunnel. The first time it makes the key and the row of this machine.
func (s *Service) up(ctx context.Context) (*line, error) {
	if l := s.line.Load(); l != nil {
		return l, nil
	}
	s.raise.Lock()
	defer s.raise.Unlock()
	if l := s.line.Load(); l != nil {
		return l, nil
	}
	if s.ctx.Err() != nil {
		return nil, s.ctx.Err()
	}
	me, err := s.load(ctx)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.self = me
	s.mu.Unlock()
	m, err := link.Serve(link.MainOptions{Key: me.key, Desk: desk{s}, Port: s.o.Port, Bind: s.o.Bind, Allow: s.allow, From: s.o.From, Now: s.o.Now, Log: s.o.Log})
	if err != nil {
		return nil, err
	}
	at, err := m.Listen(netip.AddrPortFrom(wire.Main, wire.PortOrders))
	if err != nil {
		_ = m.Close()
		return nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+wire.JoinPath, s.serveJoin)
	l := &line{Main: m, since: s.o.Now(), orders: &http.Server{Handler: m.Orders(mux), ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: time.Minute, MaxHeaderBytes: 8 << 10}}
	s.works.Go(func() { _ = l.orders.Serve(at) })
	s.line.Store(l)
	s.lines.fire()
	return l, nil
}

func (s *Service) load(ctx context.Context) (self, error) {
	row, err := s.o.Store.Q.MachineSelf(ctx)
	var me self
	switch {
	case err == nil:
		if me.key, err = s.mainKey(ctx, row); err != nil {
			return self{}, err
		}
		me.id = row.Machine
	case errors.Is(err, sql.ErrNoRows):
		if me, err = s.first(ctx); err != nil {
			return self{}, err
		}
	default:
		return self{}, err
	}
	if err := put(s.keyFile(), []byte(me.key.Open())); err != nil {
		return self{}, err
	}
	if me.term, err = s.term(ctx, me); err != nil {
		return self{}, err
	}
	if t, asks := s.took(); !asks {
		err = s.noteLoss(ctx, me, t)
	}
	return me, err
}

// mainKey is the one the other machines know. After a restore of an older backup Stash may not have it; the copy beside
// the term does, and goes back into Stash.
func (s *Service) mainKey(ctx context.Context, row db.MachineSelfRow) (wire.PrivateKey, error) {
	m, err := s.o.Store.Q.MachineGet(ctx, row.Machine)
	if err != nil {
		return wire.PrivateKey{}, err
	}
	fits := func(text string) (wire.PrivateKey, bool) {
		k, err := wire.ParsePrivateKey(text)
		return k, err == nil && k.Public().String() == m.PublicKey
	}
	text, err := s.o.Secrets.Value(ctx, row.KeySecret, reader)
	if err == nil {
		if k, ok := fits(text); ok {
			return k, nil
		}
		err = errNoKey
	}
	b, rerr := os.ReadFile(s.keyFile())
	k, ok := fits(strings.TrimSpace(string(b)))
	if rerr != nil || !ok {
		return wire.PrivateKey{}, err
	}
	secret, err := s.keep(ctx, k)
	if err != nil {
		return wire.PrivateKey{}, err
	}
	return k, s.o.Store.Q.MachineSelfPut(ctx, db.MachineSelfPutParams{Machine: row.Machine, KeySecret: secret})
}

func (s *Service) keep(ctx context.Context, k wire.PrivateKey) (string, error) {
	return s.o.Secrets.Put(ctx, "", secrets.Secret{Kind: secrets.KindKey, Name: "Key of this Popcan for its servers", Value: k.Open(), Note: "Used by Popcan to be known by your other servers"})
}

func (s *Service) first(ctx context.Context) (self, error) {
	key, err := wire.NewPrivateKey(rand.Reader)
	if err != nil {
		return self{}, err
	}
	secret, err := s.keep(ctx, key)
	if err != nil {
		return self{}, err
	}
	me := self{id: ids.New(wire.MachineID), key: key}
	name := s.o.Name(ctx)
	err = s.o.Store.Tx(ctx, func(q *db.Queries) error {
		if err := q.MachineAdd(ctx, db.MachineAddParams{ID: me.id, Name: name, PublicKey: key.Public().String(), Address: wire.Main.String(), Now: s.o.Now().Unix()}); err != nil {
			return err
		}
		return q.MachineSelfPut(ctx, db.MachineSelfPutParams{Machine: me.id, KeySecret: secret})
	})
	if err != nil {
		_ = s.o.Secrets.Delete(context.WithoutCancel(ctx), secret)
	}
	return me, err
}

func (s *Service) termFile() string { return filepath.Join(s.o.Dir, "term.json") }
func (s *Service) keyFile() string  { return filepath.Join(s.o.Dir, "main.key") }

// term is made when this machine becomes the main one. It is not in the database: a restore here must not turn it back,
// and one elsewhere must bring a higher one. That one is zero until the owner says that this server takes over: what
// others joined may still be the main one.
func (s *Service) term(ctx context.Context, me self) (wire.Term, error) {
	var t wire.Term
	b, err := os.ReadFile(s.termFile())
	if err == nil && json.Unmarshal(b, &t) == nil && me.key.Proves(t) {
		return t, nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return wire.Term{}, err
	}
	if others, err := s.fromBackup(ctx); err != nil || others {
		return wire.Term{}, errors.Join(err, s.beginToAsk(ctx))
	}
	if err := s.aloneAfterLoss(ctx); err != nil {
		return wire.Term{}, err
	}
	last := int64(0)
	if lost, _ := s.took(); lost != nil {
		last = lost.BackupAt
	}
	t = me.key.Prove(wire.NextTerm(last, s.o.Now()), me.id)
	if b, err = json.Marshal(t); err != nil {
		return wire.Term{}, err
	}
	return t, put(s.termFile(), b)
}

// put is on the disk when it returns, whole or not at all.
func put(name string, b []byte) error {
	dir := filepath.Dir(name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "term.*.tmp")
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err = errors.Join(err, f.Sync(), f.Close()); err == nil {
		err = os.Rename(f.Name(), name)
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return err
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}

func (s *Service) me() self {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.self
}

func (s *Service) ServeLink(w http.ResponseWriter, r *http.Request) {
	l := s.line.Load()
	if l == nil || !s.o.On(r.Context()) {
		http.NotFound(w, r)
		return
	}
	l.ServeHTTP(w, r)
}

// Dial makes the service the wire.Net of the providers, whether the tunnel is open or not.
func (s *Service) Dial(ctx context.Context, to netip.AddrPort) (net.Conn, error) {
	l := s.line.Load()
	if l == nil {
		return nil, wire.ErrAway
	}
	return l.Dial(ctx, to)
}

func (s *Service) Listen(at netip.AddrPort) (net.Listener, error) {
	l := s.line.Load()
	if l == nil {
		return nil, wire.ErrAway
	}
	return l.Listen(at)
}

// signal closes its channel for everybody who waits.
type signal struct {
	mu sync.Mutex
	ch chan struct{}
}

func (s *signal) wait() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ch == nil {
		s.ch = make(chan struct{})
	}
	return s.ch
}

func (s *signal) fire() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ch != nil {
		close(s.ch)
	}
	s.ch = nil
}
