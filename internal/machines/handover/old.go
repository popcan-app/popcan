package handover

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/helper"
	"github.com/popcan-app/popcan/internal/machines/link"
	"github.com/popcan-app/popcan/internal/machines/remote"
	"github.com/popcan-app/popcan/internal/machines/role"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

const (
	planFile  = "move.json"
	otherFile = "other.json"

	codeLate        = "late"
	codeInterrupted = "interrupted"
	codeDiffers     = "differs"

	oldPause = 2 * time.Second
)

var (
	errNoKey = errors.New("machines: the main key of this server is not there")
	// ErrNothing is for a server that has nothing to take back.
	ErrNothing = errors.New("machines: this server is not one that gave its role away, or its data is gone")
)

// plan is all the old server knows of a move while its database is closed.
type plan struct {
	Job  string `json:"job"`
	Data Data   `json:"data"`
	// Peer is the key of the machine that takes the place, Own the one this server has as a helper afterwards.
	Peer wire.Key `json:"peer,omitzero"`
	Own  string   `json:"own"`
	// Name is what the owner calls this server, and To the other one.
	Name string `json:"name"`
	To   string `json:"to"`
	// Phone is there when the phone is on this machine.
	Phone     string `json:"phone,omitempty"`
	Placement int64  `json:"placement,omitempty"`
	// Code says why the move ended here. The server reads it once it has its database again.
	Code string `json:"code,omitempty"`
	// Asked is on the disk before the order to begin leaves this server for the first time. Without it nobody can have
	// begun, since nobody else can make the new term.
	Asked bool `json:"asked,omitempty"`
}

func readPlan(dir string) (plan, error) {
	var p plan
	err := readNote(filepath.Join(dir, planFile), &p)
	return p, err
}

func writePlan(dir string, p plan) error { return writeNote(filepath.Join(dir, planFile), p) }

func newOwn() (string, error) {
	k, err := wire.NewPrivateKey(rand.Reader)
	return k.Open(), err
}

func mainKey(dir string) (wire.PrivateKey, error) {
	b, err := os.ReadFile(filepath.Join(dir, "main.key"))
	if err != nil {
		return wire.PrivateKey{}, errNoKey
	}
	k, err := wire.ParsePrivateKey(strings.TrimSpace(string(b)))
	if err != nil {
		return wire.PrivateKey{}, errNoKey
	}
	return k, nil
}

// Old is a server that stands still for the last copy, and tells the other one to begin once it gave its role away. It
// opens no database.
type Old struct {
	Data, Dir string
	// Link has what the tunnel needs besides keys and peers.
	Link link.MainOptions
	// Off ends what the server left running that must not run on two servers, such as the end of its tunnel. The role is
	// not given away before that is done.
	Off func(ctx context.Context) error
	Now func() time.Time
	Log *slog.Logger

	pause time.Duration
	// gives is GivesFor, and gave when this process first gave the role away: a server that was off itself waits anew.
	gives time.Duration
	gave  time.Time
	waits atomic.Pointer[Waiting]
	at    func(point string)
	line  atomic.Pointer[link.Main]
	open  func(p plan) (standing, error)
}

// Waiting is what a server that gave its role away knows of the one that has to begin.
type Waiting struct {
	// Asked says that the other one may have begun, so that only the owner can say who is the main one while it is silent.
	Asked bool
	// Heard is when it answered last, or when the wait began.
	Heard time.Time
	// Back is when this server takes the role back if the other one says nothing until then. It is zero once that was asked.
	Back time.Time
}

// Waits is nil until the role is given, and right after a start.
func (o *Old) Waits() *Waiting { return o.waits.Load() }

func (o *Old) waiting(p plan, heard bool) {
	w := Waiting{Asked: p.Asked, Heard: o.gave}
	if was := o.waits.Load(); was != nil {
		w.Heard = was.Heard
	}
	if heard {
		w.Heard = time.Now()
	}
	if !w.Asked {
		w.Back = o.gave.Add(o.asksFor())
	}
	o.waits.Store(&w)
}

// standing is the way to the other server while this one has no database.
type standing interface {
	Orders
	Listen(at netip.AddrPort) (net.Listener, error)
	Close() error
}

func (o *Old) hook(point string) {
	if o.at != nil {
		o.at(point)
	}
}

func (o *Old) now() time.Time {
	if o.Now == nil {
		return time.Now()
	}
	return o.Now()
}

func (o *Old) log() *slog.Logger {
	if o.Log == nil {
		return slog.New(slog.DiscardHandler)
	}
	return o.Log
}

// ServeHTTP is for wire.LinkPath at the address of the panel.
func (o *Old) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if l := o.line.Load(); l != nil {
		l.ServeHTTP(w, r)
		return
	}
	http.NotFound(w, r)
}

// one lets in the machine that takes the place, and nobody else.
type one struct{ peer wire.Peer }

func (one) Hello(context.Context) (wire.Hello, error) { return wire.Hello{}, wire.ErrClosed }
func (one) Join(context.Context, wire.Key, wire.Join) (wire.Joined, error) {
	return wire.Joined{}, wire.ErrClosed
}
func (d one) Peers(context.Context) ([]wire.Peer, error) { return []wire.Peer{d.peer}, nil }
func (one) Changed() <-chan struct{}                     { return nil }

type tunnel struct {
	o *Old
	*link.Main
	*remote.Provider
}

func (t *tunnel) Listen(at netip.AddrPort) (net.Listener, error) { return t.Main.Listen(at) }

func (t *tunnel) Close() error {
	t.o.line.Store(nil)
	return errors.Join(t.Provider.Close(), t.Main.Close())
}

func (o *Old) way(p plan) (standing, error) {
	if o.open != nil {
		return o.open(p)
	}
	key, err := mainKey(o.Dir)
	if err != nil {
		return nil, err
	}
	at, err := netip.ParseAddr(p.Data.Address)
	if err != nil {
		return nil, err
	}
	l := o.Link
	l.Key, l.Desk, l.Log = key, one{wire.Peer{Key: p.Peer, Address: at, Machine: p.Data.To}}, o.log()
	l.Allow = func(machine string, port uint16) bool { return port == wire.PortMain && machine == p.Data.To }
	m, err := link.Serve(l)
	if err != nil {
		return nil, err
	}
	o.line.Store(m)
	return &tunnel{o, m, remote.New(remote.Options{
		Net: m, Address: at, Term: func() wire.Term { return p.Data.Term }, Placement: func() int64 { return 0 }, Log: o.log(),
		Settings: func(context.Context, string) wire.PhoneSettings { return wire.PhoneSettings{} },
	})}, nil
}

func (o *Old) rest(ctx context.Context) error {
	pause := o.pause
	if pause == 0 {
		pause = oldPause
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(pause):
		return nil
	}
}

// Freeze does the last copy and gives the role away. It returns once the role on the disk is another one: role.Given, or
// role.Main when nothing came of it. An error leaves role.Frozen, and it can be called again.
func (o *Old) Freeze(ctx context.Context) error {
	r, err := role.Read(o.Dir)
	if err != nil || r.State != role.Frozen {
		return errors.Join(err, role.Next(r.State, role.Given, false))
	}
	p, err := readPlan(o.Dir)
	if err != nil || p.Job != r.Job {
		return o.goOn(plan{Job: r.Job}, codeInterrupted)
	}
	stood := max(o.now().Sub(time.Unix(r.Since, 0)), 0)
	if stood >= StandsFor {
		return o.goOn(p, codeLate)
	}
	left, stop := context.WithTimeout(ctx, StandsFor-stood)
	defer stop()
	for o.Off != nil {
		err := o.Off(left)
		if err == nil {
			break
		}
		o.log().Warn("something of this server still runs", "error", err)
		if o.rest(left) != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return o.goOn(p, codeLate)
		}
	}
	s, err := o.way(p)
	if err != nil {
		o.log().Error("the tunnel for the last copy does not open", "error", err)
		return o.goOn(p, codeInterrupted)
	}
	defer func() { _ = s.Close() }()
	in, err := s.Listen(netip.AddrPortFrom(wire.Main, wire.PortMain))
	if err != nil {
		return o.goOn(p, codeInterrupted)
	}
	g := newGiver(o.Data, p.Job, true)
	srv := &http.Server{Handler: g.Handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: time.Minute, MaxHeaderBytes: 8 << 10}
	defer func() { _ = srv.Close() }()
	go func(l net.Listener) { _ = srv.Serve(l) }(in)

	for {
		o.hook("last")
		got, err := s.MainFetch(left, wire.MainFetches{Job: p.Job, Last: true}, nil)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		switch {
		case left.Err() != nil:
			return o.goOn(p, codeLate)
		case err == nil && got.Sum == g.sum():
			return o.give(p, got)
		case err == nil:
			return o.goOn(p, codeDiffers)
		case errors.Is(err, devices.ErrUnavailable), errors.Is(err, wire.ErrUnknown):
		default:
			return o.goOn(p, wire.Refuse(err).Code)
		}
		if err := o.rest(left); err != nil && ctx.Err() == nil {
			return o.goOn(p, codeLate)
		}
	}
}

// goOn makes this server the main one again. Nothing was given, so it asks nobody.
func (o *Old) goOn(p plan, code string) error {
	p.Code = code
	// A full disk must not keep this server still: its code is only for the owner to read.
	if err := writePlan(o.Dir, p); err != nil {
		o.log().Warn("why the move ended is not written down", "code", code, "error", err)
	}
	if err := drop(o.Dir, "main.json", "placed.json"); err != nil {
		return err
	}
	o.hook("go on")
	return role.Change(o.Dir, role.Role{}, false, o.now())
}

// bond and placed have the form of the files of internal/machines/helper.
type bond struct {
	Key    string         `json:"key"`
	Joined wire.Joined    `json:"joined"`
	Last   wire.Addresses `json:"last"`
}

type placed struct {
	Phone     string `json:"phone"`
	Placement int64  `json:"placement"`
}

// Self is the name this machine has as one that helps, or nothing.
func Self(dir string) string {
	var b bond
	_ = readNote(filepath.Join(dir, "main.json"), &b)
	return b.Joined.Machine
}

// give is the switch. What this server needs as a helper is written first, since nothing may fail after it.
func (o *Old) give(p plan, got wire.MainCopied) error {
	key, err := mainKey(o.Dir)
	if err != nil {
		return err
	}
	at, err := netip.ParseAddr(p.Data.Address)
	if err != nil {
		return err
	}
	p.Code, p.Asked = "", false
	p.Data.Sum, p.Data.UDP = got.Sum, got.Addresses.UDP
	if p.Data.Panel == "" {
		p.Data.Panel = got.Addresses.Panel
	}
	term := key.Prove(wire.NextTerm(p.Data.Term.Number, o.now()), p.Data.To)
	b := bond{Key: p.Own, Joined: wire.Joined{
		Machine: p.Data.Was, Name: p.Name, Address: at, Main: key.Public(), Term: p.Data.Term, UDP: append([]string{}, got.Addresses.UDP...), Panel: p.Data.Panel,
	}, Last: got.Addresses}
	if err := errors.Join(
		writePlan(o.Dir, p), drop(o.Dir, "orders.json", "heard.json", "removed.json"), writeNote(filepath.Join(o.Dir, "main.json"), b),
		writeNote(filepath.Join(o.Dir, "placed.json"), placed{p.Phone, p.Placement}),
	); err != nil {
		return err
	}
	o.hook("give")
	return role.Change(o.Dir, role.Role{State: role.Given, Job: p.Job, Term: term, To: p.Data.To, Name: p.To, Panel: p.Data.Panel}, false, o.now())
}

// Give tells the other server to begin until this one is no longer role.Given. It takes the role back only
// when the other one promised never to begin, or was never asked to and says nothing for AsksFor.
func (o *Old) Give(ctx context.Context) error {
	r, err := role.Read(o.Dir)
	if err != nil {
		return err
	}
	if r.State != role.Given {
		return nil
	}
	// The switch has to be on the disk before the other server hears of it.
	if err := role.Settle(o.Dir); err != nil {
		return err
	}
	p, err := readPlan(o.Dir)
	if err != nil {
		return err
	}
	own, err := wire.ParsePrivateKey(p.Own)
	if err != nil {
		return err
	}
	if o.gave.IsZero() {
		o.gave = time.Now()
	}
	o.waiting(p, false)
	s, err := o.way(p)
	if err != nil && o.unasked(p) {
		return o.back(p, r, codeAway)
	}
	if err != nil {
		return err
	}
	defer func() { _ = s.Close() }()
	begins := wire.MainBegins{Job: p.Job, Sum: p.Data.Sum, Term: r.Term, Was: p.Data.Was, Key: own.Public(), Keep: p.Data.Keep}
	if begins.Address, err = netip.ParseAddr(p.Data.Address); err != nil {
		return err
	}
	for ctx.Err() == nil {
		if now, err := role.Read(o.Dir); err != nil || now.State != role.Given {
			return err
		}
		// A machine that is anything else may have been the main one meanwhile. Only the owner can say then who is it.
		side, err := s.MainSide(ctx)
		late := o.late()
		o.waiting(p, err == nil)
		switch {
		case err == nil && side != nil && side.Job == p.Job && side.State == string(role.Waits):
			if side.Code != "" || late {
				if err := s.MainDrop(ctx, p.Job); err == nil {
					return o.back(p, r, cmp.Or(side.Code, codeLate))
				}
				break
			}
			if !p.Asked {
				p.Asked = true
				if err := writePlan(o.Dir, p); err != nil {
					return err
				}
				o.waiting(p, true)
				o.hook("asks")
			}
			if err := s.MainBegin(ctx, begins); err != nil {
				o.log().Info("the other server did not begin yet", "error", err)
			}
		case o.unasked(p) && ctx.Err() == nil && (err != nil || side == nil || side.State == string(role.Waits)):
			return o.back(p, r, codeAway)
		}
		o.hook("told")
		if err := o.rest(ctx); err != nil {
			return err
		}
	}
	return ctx.Err()
}

func (o *Old) late() bool { return time.Since(o.gave) >= cmp.Or(o.gives, GivesFor) }

func (o *Old) asksFor() time.Duration { return min(cmp.Or(o.gives, GivesFor), AsksFor) }

// unasked says that the wait is over for a server that was never asked to begin. The plan on the disk says so: Asked is
// there before the first order leaves, so no answer can have been lost.
func (o *Old) unasked(p plan) bool { return !p.Asked && time.Since(o.gave) >= o.asksFor() }

func (o *Old) back(p plan, r role.Role, code string) error {
	key, err := mainKey(o.Dir)
	if err != nil {
		return err
	}
	p.Code = code
	if err := writePlan(o.Dir, p); err != nil {
		return err
	}
	return takeBack(o.Dir, key, p.Data.Was, r, false, o.now(), o.hook)
}

func takeBack(dir string, key wire.PrivateKey, was string, r role.Role, owner bool, now time.Time, hook func(string)) error {
	last := r.Term.Number
	var b bond
	if readNote(filepath.Join(dir, "main.json"), &b) == nil {
		last = max(last, b.Joined.Term.Number)
	}
	if err := writeNote(filepath.Join(dir, "term.json"), key.Prove(wire.NextTerm(last, now), was)); err != nil {
		return err
	}
	hook("take back")
	if err := role.Change(dir, role.Role{}, owner, now); err != nil {
		return err
	}
	if !owner {
		return drop(dir, append([]string{"main.json"}, ofHelper...)...)
	}
	return errors.Join(keepBond(dir), drop(dir, ofHelper...))
}

// keepBond lets this machine join again as itself when it is replaced later.
func keepBond(dir string) error {
	err := os.Rename(filepath.Join(dir, "main.json"), filepath.Join(dir, helper.EarlierFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// TakeBack is the owner's word on this machine that the other server is off.
func TakeBack(dir, data string, now time.Time) error {
	r, err := role.Read(dir)
	if err != nil {
		return err
	}
	can := slices.Contains([]role.State{role.Given, role.Helps, role.Replaced, role.Waits}, r.State) && r.Code != codeCleared
	if _, err := os.Stat(filepath.Join(data, database)); err != nil || !can {
		return ErrNothing
	}
	key, err := mainKey(dir)
	if err != nil {
		return err
	}
	b, err := os.ReadFile(filepath.Join(dir, "term.json"))
	var term wire.Term
	if err != nil || json.Unmarshal(b, &term) != nil || !key.Proves(term) {
		return errNoKey
	}
	was, _, _ := strings.Cut(term.Proof, ".")
	if err := noteOther(dir, r, now); err != nil {
		return err
	}
	return takeBack(dir, key, was, r, true, now, func(string) {})
}

// Other is the server this one took the role back from on the owner's word. It may come to life again and still take
// itself for the main one, so it is told where it can be, until it heard.
type Other struct {
	Machine string   `json:"machine"`
	Panels  []string `json:"panels"`
	Until   int64    `json:"until"`
}

func noteOther(dir string, r role.Role, now time.Time) error {
	var b bond
	var p plan
	_ = readNote(filepath.Join(dir, "main.json"), &b)
	x := Other{Machine: cmp.Or(r.To, r.Term.Machine()), Until: now.Add(TellsFor).Unix()}
	at := []string{r.Panel, b.Last.Panel, b.Joined.Panel}
	if readNote(filepath.Join(dir, planFile), &p) == nil && p.Data.To == x.Machine {
		at = append(at, p.Data.At)
	}
	for _, a := range at {
		if a = strings.TrimRight(a, "/"); a != "" && !slices.Contains(x.Panels, a) {
			x.Panels = append(x.Panels, a)
		}
	}
	return writeNote(filepath.Join(dir, otherFile), x)
}

// TellOther is false when nobody is left to be told.
func TellOther(dir string, now time.Time) (Other, bool) {
	var x Other
	err := readNote(filepath.Join(dir, otherFile), &x)
	return x, err == nil && now.Unix() < x.Until
}

// ToldOther ends that.
func ToldOther(dir string) error { return drop(dir, otherFile) }

// HearNewer answers a new main server that asks a replaced one again, because the first answer was lost.
func HearNewer(dir string, n wire.Newer) (wire.HeardNewer, error) {
	r, err := role.Read(dir)
	if err != nil || r.State != role.Replaced {
		return wire.HeardNewer{}, errors.Join(err, role.ErrNext)
	}
	key, err := mainKey(dir)
	if err != nil || !key.ProvesNewer(n, r.Term.Number-1) {
		return wire.HeardNewer{}, errors.Join(err, wire.ErrTerm)
	}
	return key.HearNewer(n), nil
}

// Heard is told of the term of every order to this machine. The first one of the new main server ends the wait.
func Heard(dir string, t wire.Term, now time.Time) error {
	r, err := role.Read(dir)
	if err != nil || r.State != role.Given {
		return err
	}
	if key, err := mainKey(dir); err != nil || !key.Proves(t) || t.Number < r.Term.Number {
		return errors.Join(err, wire.ErrTerm)
	}
	r.State, r.Term = role.Helps, t
	return role.Change(dir, r, false, now)
}
