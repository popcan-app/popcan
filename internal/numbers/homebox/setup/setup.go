package setup

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/calls"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/numbers"
	"github.com/popcan-app/popcan/internal/numbers/homebox"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/telephony"
	"github.com/popcan-app/popcan/internal/telephony/fritzbox"
	"github.com/popcan-app/popcan/internal/textcap"
)

const reader = "Numbers"

// Numbers keeps the lines of a box.
type Numbers interface {
	AddNumbers(ctx context.Context, account string, nums []telephony.Number) error
}

// Calls keeps the SIP accounts of its telephones.
type Calls interface {
	CreateTrunk(ctx context.Context, in calls.SipTrunkInput) (calls.SipTrunk, error)
	UpdateTrunk(ctx context.Context, id string, in calls.SipTrunkInput) (calls.SipTrunk, error)
	DeleteTrunk(ctx context.Context, id string) error
	SipTrunk(ctx context.Context, id string) (calls.SipTrunk, error)
	DialCode(ctx context.Context, trunk, code string) error
}

type Options struct {
	Store   *store.Store
	Secrets secrets.Store
	// Left is told how many telephones stay on a box that was disconnected.
	Left func(ctx context.Context, box string, left int)
	Now  func() time.Time
	Wait func(ctx context.Context, d time.Duration) error
	Log  *slog.Logger
}

type Service struct {
	o       Options
	ctx     context.Context //nolint:containedctx // jobs outlive the request that starts them and end with the server
	stop    context.CancelFunc
	box     *fritzbox.Provider
	numbers Numbers
	calls   Calls
	jobs    sync.WaitGroup
	storing sync.Mutex

	mu    sync.Mutex
	state map[string]*state
	tries map[string]fritzbox.Tries
}

// state is what is known of a box since the server started.
type state struct {
	job     *job
	read    trouble
	phone   trouble
	gone    map[string]bool
	pressBy time.Time
	checked time.Time
	codeAt  time.Time
	// made is when the last telephone was made; the box does not know it at once.
	made time.Time
	// dialled is a code on its way, deaf that the last one confirmed nothing.
	dialled, deaf bool
}

type trouble struct {
	step  homebox.Step
	fault string
	until time.Time
}

var _ homebox.Service = (*Service)(nil)

// New makes the service; jobs end with ctx or with Run. Join has to follow before it is used.
func New(ctx context.Context, o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = store.NopLogger()
	}
	if o.Left == nil {
		o.Left = func(context.Context, string, int) {}
	}
	if o.Wait == nil {
		o.Wait = func(ctx context.Context, d time.Duration) error {
			t := time.NewTimer(d)
			defer t.Stop()
			select {
			case <-t.C:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
	ctx, stop := context.WithCancel(ctx)
	return &Service{o: o, ctx: ctx, stop: stop, state: map[string]*state{}, tries: map[string]fritzbox.Tries{}}
}

func (s *Service) Join(box *fritzbox.Provider, n Numbers, c Calls) {
	s.box, s.numbers, s.calls = box, n, c
}

func (s *Service) q() *db.Queries { return s.o.Store.Q }

// with changes what is known of a box.
func (s *Service) with(id string, f func(*state)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.state[id]
	if st == nil {
		st = &state{gone: map[string]bool{}}
		s.state[id] = st
	}
	f(st)
}

func (s *Service) known(id string) state {
	var out state
	s.with(id, func(st *state) { out = *st })
	return out
}

func faulted(f string) error { return &fritzbox.Error{Fault: fritzbox.Fault(f)} }

func troubleOf(step homebox.Step, err error) trouble {
	if err == nil {
		return trouble{}
	}
	if errors.Is(err, secrets.ErrNotFound) || errors.Is(err, secrets.ErrUnavailable) {
		return trouble{step: step, fault: homebox.FaultSecret}
	}
	f, until := fritzbox.FaultOf(err)
	return trouble{step: step, fault: string(f), until: until}
}

type connected struct {
	acc db.TelAccount
	box db.TelBox
}

func (c connected) numbers() []fritzbox.Number {
	var out []fritzbox.Number
	_ = json.Unmarshal([]byte(c.box.Numbers), &out)
	return out
}

func (s *Service) find(ctx context.Context, id string) (connected, error) {
	var c connected
	var err error
	if c.acc, err = s.q().TelAccountGet(ctx, id); err == nil {
		c.box, err = s.q().TelBoxGet(ctx, id)
	}
	if errors.Is(err, sql.ErrNoRows) {
		err = homebox.ErrNotFound
	}
	return c, err
}

func (s *Service) cred(ctx context.Context, c connected) (telephony.Credentials, error) {
	password, err := s.o.Secrets.Value(ctx, c.acc.SecretID, reader)
	if err != nil {
		return telephony.Credentials{}, err
	}
	return telephony.Credentials{Host: c.box.Address, Account: c.acc.Account, Secret: password, Key: c.box.Certificate, Plain: c.box.Plain == 1}, nil
}

// found is what a sign-in reads.
type found struct {
	numbers       []fritzbox.Number
	sms, confirms bool
}

func look(ctx context.Context, b *fritzbox.Box) (found, homebox.Step, error) {
	var f found
	rights, err := b.Rights(ctx)
	if err != nil {
		return f, homebox.StepSignIn, err
	}
	if rights["Phone"] == 0 {
		return f, homebox.StepSignIn, faulted(string(fritzbox.FaultRights))
	}
	if f.numbers, err = b.Numbers(ctx); err != nil {
		return f, homebox.StepNumbers, err
	}
	if f.sms, f.confirms, err = b.SMS(ctx); err != nil {
		return f, homebox.StepSMS, err
	}
	return f, "", nil
}

func (f found) lines() []telephony.Number {
	var out []telephony.Number
	for _, n := range f.numbers {
		if n.Full != "" {
			out = append(out, telephony.Number{Number: n.Full, RemoteID: n.Raw, Caps: fritzbox.Caps(n, f.sms)})
		}
	}
	return out
}

func (f found) stored() string {
	b, _ := json.Marshal(f.numbers)
	return string(b)
}

func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func passwordSecret(name, user, password string) secrets.Secret {
	return secrets.Secret{Kind: secrets.KindPassword, Name: "Numbers · " + name, Username: user, Value: password, Note: "Used by Popcan Numbers (FRITZ!Box)"}
}

func cleanUser(s string) (string, bool) {
	s = strings.TrimSpace(s)
	return s, s != "" && textcap.Line(s, 64) == s
}

func (s *Service) Create(ctx context.Context, in homebox.NumbersBoxInput) (homebox.NumbersBox, error) {
	var none homebox.NumbersBox
	address, err := fritzbox.CleanAddress(in.Address)
	if err != nil {
		return none, err
	}
	user, ok := cleanUser(in.User)
	if !ok || in.Password == "" {
		return none, homebox.ErrInvalid
	}
	name := cmp.Or(textcap.Line(in.Name, 100), "FRITZ!Box")
	s.storing.Lock()
	defer s.storing.Unlock()
	if n, err := s.q().TelAccountCount(ctx); err != nil {
		return none, err
	} else if n >= numbers.MaxAccounts {
		return none, homebox.ErrFull
	}
	cred := telephony.Credentials{Host: address, Account: user, Secret: in.Password}
	if cred.Key, err = s.box.Box(cred).Certificate(ctx); err != nil {
		return none, err
	}
	if err := s.unknown(ctx, "", address, cred.Key); err != nil {
		return none, err
	}
	if cred.Plain, err = s.box.Box(cred).Plain(ctx); err != nil {
		return none, err
	}
	f, _, err := look(ctx, s.box.Box(cred))
	if err != nil {
		return none, err
	}
	secret, err := s.o.Secrets.Put(ctx, "", passwordSecret(name, user, in.Password))
	if err != nil {
		return none, err
	}
	id, now := ids.New("ta_"), s.o.Now().Unix()
	failed := encodeTries(s.Tries(ctx, address))
	if err := s.o.Store.Tx(ctx, func(q *db.Queries) error {
		return errors.Join(
			q.TelAccountInsert(ctx, db.TelAccountInsertParams{ID: id, Provider: fritzbox.Kind, Name: name, Account: user, SecretID: secret, HookID: ids.New("no_"), CreatedAt: now}),
			q.TelBoxInsert(ctx, db.TelBoxInsertParams{AccountID: id, Address: address, Certificate: cred.Key, Plain: b2i(cred.Plain), Numbers: f.stored(), Sms: b2i(f.sms), Confirms: b2i(f.confirms), CreatedAt: now}),
			q.TelAccountSetError(ctx, db.TelAccountSetErrorParams{CheckedAt: now, ID: id}),
			second(q.TelBoxSetFailed(ctx, db.TelBoxSetFailedParams{Failed: failed, Address: address})),
		)
	}); err != nil {
		_ = s.o.Secrets.Delete(context.WithoutCancel(ctx), secret)
		return none, err
	}
	if err := s.numbers.AddNumbers(ctx, id, f.lines()); err != nil {
		return none, err
	}
	s.o.Log.Info("box connected", "account", id, "numbers", len(f.numbers))
	return s.Get(ctx, id)
}

func second(_ int64, err error) error { return err }

// unknown says that no other account is this box: by its address, or by its certificate under another name.
func (s *Service) unknown(ctx context.Context, id, address, certificate string) error {
	boxes, err := s.q().TelBoxes(ctx)
	if err != nil {
		return err
	}
	for _, b := range boxes {
		if b.AccountID != id && (b.Address == address || b.Certificate == certificate) {
			return homebox.ErrExists
		}
	}
	return nil
}

func (s *Service) Refresh(ctx context.Context, id string) (homebox.NumbersBox, error) {
	c, err := s.find(ctx, id)
	if err != nil {
		return homebox.NumbersBox{}, err
	}
	if cred, err := s.cred(ctx, c); err == nil {
		s.box.Box(cred).Retry()
	}
	s.read(ctx, c)
	return s.Get(ctx, id)
}

// read looks at the box again and keeps what it says, also that it does not answer.
func (s *Service) read(ctx context.Context, c connected) {
	step := homebox.StepSignIn
	var f found
	cred, err := s.cred(ctx, c)
	if err == nil {
		f, step, err = look(ctx, s.box.Box(cred))
	}
	if ctx.Err() != nil {
		return
	}
	t := troubleOf(step, err)
	s.with(c.acc.ID, func(st *state) { st.read = t })
	now := s.o.Now().Unix()
	if err != nil {
		if t.fault == string(fritzbox.FaultCertificate) {
			s.offer(ctx, c, cred)
		}
		_ = s.q().TelAccountSetError(ctx, db.TelAccountSetErrorParams{Error: accountError(err), CheckedAt: now, ID: c.acc.ID})
		return
	}
	_, err = s.q().TelBoxSetRead(ctx, db.TelBoxSetReadParams{Numbers: f.stored(), Sms: b2i(f.sms), Confirms: b2i(f.confirms), AccountID: c.acc.ID})
	if err == nil {
		err = s.numbers.AddNumbers(ctx, c.acc.ID, append(f.lines(), s.others(ctx, c.acc.ID, f)...))
	}
	if err != nil {
		s.o.Log.Warn("what a box said is not stored", "account", c.acc.ID)
	}
	_ = s.q().TelAccountSetError(ctx, db.TelAccountSetErrorParams{CheckedAt: now, ID: c.acc.ID})
	s.checkPhones(ctx, c, cred)
}

// others are the lines whose number has no country on the box, and those of numbers it has no more, as after another
// SIM card: they get no SMS from now on.
func (s *Service) others(ctx context.Context, id string, f found) []telephony.Number {
	lines, err := s.q().TelLineList(ctx)
	if err != nil {
		return nil
	}
	by := map[string]fritzbox.Number{}
	for _, n := range f.numbers {
		by[n.Raw] = n
	}
	var out []telephony.Number
	for _, l := range lines {
		if l.AccountID != id {
			continue
		}
		switch n, ok := by[l.RemoteID]; {
		case !ok:
			out = append(out, telephony.Number{Number: l.Number, RemoteID: l.RemoteID})
		case n.Full == "":
			out = append(out, telephony.Number{Number: l.Number, RemoteID: l.RemoteID, Caps: fritzbox.Caps(n, f.sms)})
		}
	}
	return out
}

func accountError(err error) string {
	switch {
	case errors.Is(err, telephony.ErrAuth):
		return "auth"
	case errors.Is(err, telephony.ErrConnect):
		return "connect"
	case errors.Is(err, secrets.ErrNotFound), errors.Is(err, secrets.ErrUnavailable):
		return "secret"
	}
	return "provider"
}

// offer keeps the certificate a box shows in place of the accepted one, for the owner to look at.
func (s *Service) offer(ctx context.Context, c connected, cred telephony.Credentials) {
	cred.Key = ""
	if seen, err := s.box.Box(cred).Certificate(ctx); err == nil && seen != c.box.Certificate {
		_, _ = s.q().TelBoxSetOffered(ctx, db.TelBoxSetOfferedParams{Offered: seen, AccountID: c.acc.ID})
	}
}

func (s *Service) Update(ctx context.Context, id string, in homebox.NumbersBoxChange) (homebox.NumbersBox, error) {
	var none homebox.NumbersBox
	s.storing.Lock()
	defer s.storing.Unlock()
	c, err := s.find(ctx, id)
	if err != nil {
		return none, err
	}
	if s.known(id).job != nil {
		return none, homebox.ErrBusy
	}
	address, user := c.box.Address, c.acc.Account
	if in.Address != "" {
		if address, err = fritzbox.CleanAddress(in.Address); err != nil {
			return none, err
		}
	}
	if in.User != "" {
		ok := false
		if user, ok = cleanUser(in.User); !ok {
			return none, homebox.ErrInvalid
		}
	}
	name := cmp.Or(textcap.Line(in.Name, 100), c.acc.Name)
	if address != c.box.Address || user != c.acc.Account || in.Password != "" || in.Certificate != "" {
		if err := s.moved(ctx, c, address, user, in); err != nil {
			return none, err
		}
	}
	if _, err := s.o.Secrets.Put(ctx, c.acc.SecretID, passwordSecret(name, user, in.Password)); err != nil {
		return none, err
	}
	if err := s.q().TelAccountUpdate(ctx, db.TelAccountUpdateParams{Name: name, Account: user, SecretID: c.acc.SecretID, ID: id}); err != nil {
		return none, err
	}
	if c, err = s.find(ctx, id); err != nil {
		return none, err
	}
	s.follow(ctx, c)
	s.read(ctx, c)
	return s.Get(ctx, id)
}

// moved tries another address, sign-in or certificate and stores the first and the last once the box took them.
func (s *Service) moved(ctx context.Context, c connected, address, user string, in homebox.NumbersBoxChange) error {
	cred := telephony.Credentials{Host: address, Account: user, Secret: in.Password}
	if cred.Secret == "" {
		old, err := s.cred(ctx, c)
		if err != nil {
			return faulted(homebox.FaultSecret)
		}
		cred.Secret = old.Secret
	}
	key := c.box.Certificate
	if in.Certificate != "" {
		if in.Certificate != c.box.Offered {
			return homebox.ErrInvalid
		}
		key = in.Certificate
	}
	shown, err := s.box.Box(cred).Certificate(ctx)
	if err != nil {
		return err
	}
	if err := s.unknown(ctx, c.acc.ID, address, shown); err != nil {
		return err
	}
	if shown != key {
		if _, err := s.q().TelBoxSetOffered(ctx, db.TelBoxSetOfferedParams{Offered: shown, AccountID: c.acc.ID}); err != nil {
			return err
		}
		return faulted(string(fritzbox.FaultCertificate))
	}
	cred.Key = key
	// A box that was read over TLS stays so; one that was not may have it by now.
	if c.box.Plain == 1 {
		if cred.Plain, err = s.box.Box(cred).Plain(ctx); err != nil {
			return err
		}
	}
	b := s.box.Box(cred)
	b.Retry()
	if _, _, err := look(ctx, b); err != nil {
		return err
	}
	if address == c.box.Address && key == c.box.Certificate && b2i(cred.Plain) == c.box.Plain {
		return nil
	}
	_, err = s.q().TelBoxSetAddress(ctx, db.TelBoxSetAddressParams{Address: address, Certificate: key, Plain: b2i(cred.Plain), AccountID: c.acc.ID})
	return err
}

// follow gives the SIP accounts of a box its address.
func (s *Service) follow(ctx context.Context, c connected) {
	phones, err := s.q().TelBoxPhones(ctx, c.acc.ID)
	if err != nil {
		return
	}
	for _, p := range phones {
		if !p.TrunkID.Valid {
			continue
		}
		t, err := s.calls.SipTrunk(ctx, p.TrunkID.String)
		if err != nil || t.Host == c.box.Address {
			continue
		}
		if _, err := s.calls.UpdateTrunk(ctx, t.ID, trunk(c, p, "", "")); err != nil {
			s.o.Log.Warn("a telephone of a box keeps the old address", "account", c.acc.ID)
		}
	}
}

func trunk(c connected, p db.TelBoxPhone, line, password string) calls.SipTrunkInput {
	return calls.SipTrunkInput{Name: textcap.Line(c.acc.Name+" "+p.Number, 100), Host: c.box.Address, Port: 5060, Transport: "tcp", Username: p.Username, Password: password, Line: line}
}
