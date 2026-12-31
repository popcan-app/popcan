package calls

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	wire "github.com/popcan-app/contracts/calls"

	"github.com/popcan-app/popcan/internal/calls/notice"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/telephony"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/voice"
)

var (
	ErrInvalid  = errors.New("calls: invalid input")
	ErrFrom     = fmt.Errorf("%w: a caller shows a number of 3 to 15 digits, on an extension of the owner's own server also a shorter one or a name", ErrInvalid)
	ErrNotFound = errors.New("calls: not found")
	ErrFull     = errors.New("calls: limit reached")
	ErrNoVoice  = errors.New("calls: this line has no SIP account")
	ErrPaused   = errors.New("calls: this line is paused")
	ErrBusy     = errors.New("calls: the call is already taken")
	ErrDial     = errors.New("calls: the call did not connect")
	ErrOff      = errors.New("calls: turning calls into text is off")
	ErrDenied   = errors.New("calls: the owner does not let agents read calls")
	ErrTaskOver = errors.New("calls: the task that waited is over")
	ErrNotTold  = errors.New("calls: the other side could not be told")
)

const (
	Provider      = "sip"
	KeyRecord     = "calls.record"
	KeyOutgoing   = "calls.outgoingLine"
	KeySoundPort  = "calls.soundPort"
	KeyPublic     = "calls.publicAddress"
	KeyKeepDays   = "calls.keepDays"
	KeyTranscribe = "calls.transcribe"
	KeyBlockSpam  = "numbers.blockSpam"

	MaxVoicemail = 3 * time.Minute
	MaxRecording = 2 * time.Hour
	// MaxStorage is what the sound of all calls may take; the oldest goes first.
	MaxStorage = 2 << 30
	// waitedKeep is how long the sound and the text of a call with a code stay.
	waitedKeep = 24 * time.Hour
	// MaxCall is how long one call may last.
	MaxCall = wire.MaxCall
	// MaxIdle is how long one side of a call may send no sound at all; a quiet or muted side still sends silence.
	MaxIdle    = 5 * time.Minute
	lookupWait = 2 * time.Second
	keyOrigin  = "server.origin"
)

type Settings interface {
	Get(ctx context.Context, key string) string
}

type Softphone interface {
	Accept(ctx context.Context, offerSDP string, prefer voice.Codec, at []netip.Addr) (string, voice.PanelLeg, error)
}

type Notice struct {
	Kind string
	Call string
	Line string
	// Peer is the number or the extension's name, empty for a hidden one, and Name whose it is among the contacts.
	Peer, Name string
}

type Options struct {
	Store     *store.Store
	Secrets   secrets.Store
	Phone     voice.Phone
	Softphone Softphone
	Settings  Settings
	Names     func(ctx context.Context) map[string]string
	Notify    func(ctx context.Context, n Notice)
	// Rings hears of a call the owner may take now, RingOver that it was taken, given up or refused.
	Rings    func(ctx context.Context, n Notice)
	RingOver func(ctx context.Context, call string)
	// Written hears of every new transcript, at least once, without its text.
	Written func(ctx context.Context, w Written)
	// AgentsMay says whether the owner lets agents and skills read calls.
	AgentsMay func(ctx context.Context) bool
	// WaitCode gets the codes of waits that a task opened.
	WaitCode func(ctx context.Context, c WaitCode)
	// WaitStopped hears that the owner stopped the last wait of a task, or that the task has one again.
	WaitStopped func(w WaitStop)
	Dir         string
	Now         func() time.Time
	Log         *slog.Logger
}

type Service struct {
	st       *store.Store
	secrets  secrets.Store
	phone    voice.Phone
	soft     Softphone
	settings Settings
	names    func(ctx context.Context) map[string]string
	notify   func(ctx context.Context, n Notice)
	rings    func(ctx context.Context, n Notice)
	ringOver func(ctx context.Context, call string)
	dir      string
	now      func() time.Time
	log      *slog.Logger

	ringFor           atomic.Int64
	maxCall, idleCall time.Duration

	cfgMu   sync.Mutex
	lastCfg string
	public  publicIP
	lookup  func(ctx context.Context, host string) ([]netip.Addr, error)

	written     func(ctx context.Context, w Written)
	agentsMay   func(ctx context.Context) bool
	waitCode    func(ctx context.Context, c WaitCode)
	waitStopped func(w WaitStop)
	telling     sync.Mutex
	kick        chan struct{}
	job         job

	mu   sync.Mutex
	live map[string]*liveCall
	// past are ended calls devices still see, waits the open waits for a code.
	past  []*liveCall
	waits []*openWait
	// ranOut are waits whose time is up; the owner still sees them for a while.
	ranOut  []*openWait
	devices map[string]*deviceConn
	sounds  map[string]*sounding
	// check is the sound check under way, checked how the last one ended.
	check   *soundCheck
	checked *SoundResult
	// backs are the names that can be called back, under the digits a device dials for them.
	backs map[string]callBack

	dialMu                           sync.Mutex
	soundWait, returnWait, endedKeep time.Duration
	waitRing, waitCall               time.Duration

	phrases    func(language string, kind notice.Kind) []int16
	maxStorage int64

	speakMu sync.Mutex
	speaker Speaker
}

func lookupHost(ctx context.Context, host string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}

func New(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = store.NopLogger()
	}
	if o.Names == nil {
		o.Names = func(context.Context) map[string]string { return map[string]string{} }
	}
	if o.Notify == nil {
		o.Notify = func(context.Context, Notice) {}
	}
	if o.Rings == nil {
		o.Rings = func(context.Context, Notice) {}
	}
	if o.RingOver == nil {
		o.RingOver = func(context.Context, string) {}
	}
	if o.Written == nil {
		o.Written = func(context.Context, Written) {}
	}
	if o.AgentsMay == nil {
		o.AgentsMay = func(context.Context) bool { return false }
	}
	if o.WaitCode == nil {
		o.WaitCode = func(context.Context, WaitCode) {}
	}
	if o.WaitStopped == nil {
		o.WaitStopped = func(WaitStop) {}
	}
	return &Service{
		waitCode: o.WaitCode, waitStopped: o.WaitStopped, waitRing: wire.WaitRing, waitCall: wire.MaxWaitCall,
		written: o.Written, agentsMay: o.AgentsMay, kick: make(chan struct{}, 1),
		st: o.Store, secrets: o.Secrets, phone: o.Phone, soft: o.Softphone, settings: o.Settings, names: o.Names, notify: o.Notify, rings: o.Rings, ringOver: o.RingOver,
		lookup: lookupHost, maxCall: MaxCall, idleCall: MaxIdle,
		phrases: notice.Sound, maxStorage: MaxStorage,
		dir: o.Dir, now: o.Now, log: o.Log, live: map[string]*liveCall{}, devices: map[string]*deviceConn{}, backs: map[string]callBack{}, sounds: map[string]*sounding{},
		soundWait: wire.SoundWait, returnWait: wire.ReturnWait, endedKeep: wire.EndedKeep,
	}
}

func (s *Service) setting(ctx context.Context, key string) string {
	if s.settings == nil {
		return ""
	}
	return s.settings.Get(ctx, key)
}

func (s *Service) on(ctx context.Context, key string) bool { return s.setting(ctx, key) == "true" }

type SipTrunkInput struct {
	Name      string `json:"name" maxLength:"100"`
	Host      string `json:"host" maxLength:"253"`
	Port      int    `json:"port,omitempty" minimum:"0" maximum:"65535"`
	Transport string `json:"transport,omitempty" enum:"udp,tcp,tls"`
	SRTP      bool   `json:"srtp,omitempty" doc:"Encrypt the sound; needs the transport tls, and calls without it fail"`
	Domain    string `json:"domain,omitempty" maxLength:"253"`
	Username  string `json:"username" maxLength:"128"`
	AuthUser  string `json:"authUser,omitempty" maxLength:"128"`
	Password  string `json:"password,omitempty" maxLength:"256"`
	Number    string `json:"number,omitempty" maxLength:"64"`
	Line      string `json:"line,omitempty" maxLength:"40"`
}

type SipTrunk struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Host           string `json:"host"`
	Port           int    `json:"port"`
	Transport      string `json:"transport" enum:"udp,tcp,tls"`
	SRTP           bool   `json:"srtp"`
	Domain         string `json:"domain,omitempty"`
	Username       string `json:"username"`
	AuthUser       string `json:"authUser,omitempty"`
	HasPassword    bool   `json:"hasPassword"`
	Line           string `json:"line,omitempty"`
	State          string `json:"state" enum:"off,registering,registered,failed"`
	Error          string `json:"error,omitempty" enum:"auth,unknown,host,timeout,certificate,connect,provider"`
	RegisteredAt   int64  `json:"registeredAt,omitempty"`
	Certificate    string `json:"certificate,omitempty" doc:"SHA-256 of the certificate the server showed and Popcan does not trust, in hex"`
	AddressUnknown bool   `json:"addressUnknown,omitempty" doc:"The server is reached over TCP or TLS and did not say by which address it sees this line: calls arrive only when it sends them over the connection that is open"`
	Accepted       string `json:"accepted,omitempty" doc:"SHA-256 of the one certificate the owner accepted, in hex"`
	Created        int64  `json:"created"`
}

func cleanTrunk(in SipTrunkInput) (SipTrunkInput, error) {
	in.Name = textcap.Line(in.Name, 100)
	in.Host = strings.ToLower(strings.TrimSpace(in.Host))
	in.Domain = strings.ToLower(strings.TrimSpace(in.Domain))
	in.Username = strings.TrimSpace(in.Username)
	in.AuthUser = strings.TrimSpace(in.AuthUser)
	if in.Transport == "" {
		in.Transport = string(voice.UDP)
	}
	a := voice.Account{ID: "check", Host: in.Host, Port: in.Port, Transport: voice.Transport(in.Transport), Domain: in.Domain, Username: in.Username, AuthUser: in.AuthUser, Password: in.Password, Secure: in.SRTP}
	if in.Name == "" || a.Validate() != nil {
		return in, ErrInvalid
	}
	return in, nil
}

func randomToken(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func (s *Service) toTrunk(r db.CallTrunk, a db.TelAccount, regs map[string]voice.Registration) SipTrunk {
	t := SipTrunk{
		ID: r.AccountID, Name: a.Name, Host: r.Host, Port: int(r.Port), Transport: r.Transport, SRTP: r.Srtp == 1, Domain: r.Domain, Username: r.Username,
		AuthUser: r.AuthUser, HasPassword: a.SecretID != "", Line: r.LineID.String, State: string(voice.RegOff), Created: r.CreatedAt, Accepted: r.Certificate,
	}
	if reg, ok := regs[r.AccountID]; ok {
		t.State = string(reg.State)
		t.Error = string(reg.Error)
		t.Certificate, t.AddressUnknown = reg.Certificate, reg.Unseen
		if reg.State == voice.RegRegistered && !reg.At.IsZero() {
			t.RegisteredAt = reg.At.Unix()
		}
	}
	return t
}

func (s *Service) registrations() map[string]voice.Registration {
	out := map[string]voice.Registration{}
	if s.phone == nil {
		return out
	}
	for _, r := range s.phone.Registrations() {
		out[r.Account] = r
	}
	return out
}

func (s *Service) Trunks(ctx context.Context) ([]SipTrunk, error) {
	rows, err := s.st.Q.CallTrunkList(ctx)
	if err != nil {
		return nil, err
	}
	regs := s.registrations()
	out := make([]SipTrunk, 0, len(rows))
	for _, r := range rows {
		a, err := s.st.Q.TelAccountGet(ctx, r.AccountID)
		if err != nil {
			continue
		}
		out = append(out, s.toTrunk(r, a, regs))
	}
	return out, nil
}

func (s *Service) SipTrunk(ctx context.Context, id string) (SipTrunk, error) {
	r, err := s.st.Q.CallTrunkGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return SipTrunk{}, ErrNotFound
	}
	if err != nil {
		return SipTrunk{}, err
	}
	a, err := s.st.Q.TelAccountGet(ctx, id)
	if err != nil {
		return SipTrunk{}, err
	}
	return s.toTrunk(r, a, s.registrations()), nil
}

func lineNumber(in SipTrunkInput) string {
	if n := telephony.Normalize(in.Number); strings.HasPrefix(n, "+") {
		return n
	}
	return extensionName(in)
}

func extensionName(in SipTrunkInput) string {
	host := in.Domain
	if host == "" {
		host = in.Host
	}
	return in.Username + "@" + host
}

func (s *Service) CreateTrunk(ctx context.Context, in SipTrunkInput) (SipTrunk, error) {
	in, err := cleanTrunk(in)
	if err != nil || in.Password == "" {
		return SipTrunk{}, ErrInvalid
	}
	if n, _ := s.st.Q.CallTrunkCount(ctx); n >= voice.MaxTrunks {
		return SipTrunk{}, ErrFull
	}
	if in.Line != "" {
		l, err := s.st.Q.TelLineGet(ctx, in.Line)
		if err != nil {
			return SipTrunk{}, ErrNotFound
		}
		if n, _ := s.st.Q.CallLineHasTrunk(ctx, sql.NullString{String: l.ID, Valid: true}); n > 0 {
			return SipTrunk{}, ErrInvalid
		}
	} else if n, _ := s.st.Q.TelLineCount(ctx); n >= 200 {
		return SipTrunk{}, ErrFull
	}
	secID, err := s.secrets.Put(ctx, "", secrets.Secret{Kind: secrets.KindPassword, Name: "Calls · " + in.Name, Username: in.Username, Value: in.Password, Note: "Used by Popcan calls (SIP)"})
	if err != nil {
		return SipTrunk{}, err
	}
	id := ids.New("ta_")
	now := s.now().Unix()
	err = s.st.Tx(ctx, func(q *db.Queries) error {
		if err := q.TelAccountInsert(ctx, db.TelAccountInsertParams{ID: id, Provider: Provider, Name: in.Name, Account: in.Username, SecretID: secID, HookID: randomToken(32), CreatedAt: now}); err != nil {
			return err
		}
		line := in.Line
		if line == "" {
			line = ids.New("tl_")
			caps, _ := json.Marshal([]string{string(telephony.CapVoice)})
			if err := q.TelLineUpsert(ctx, db.TelLineUpsertParams{ID: line, AccountID: id, Number: lineNumber(in), Label: in.Name, Accent: "ok", Caps: string(caps), CreatedAt: now}); err != nil {
				return err
			}
			if _, err := q.TelLineSetSMS(ctx, db.TelLineSetSMSParams{Sms: 0, ID: line}); err != nil {
				return err
			}
		}
		return q.CallTrunkInsert(ctx, db.CallTrunkInsertParams{
			AccountID: id, LineID: sql.NullString{String: line, Valid: true}, Host: in.Host, Port: int64(in.Port), Transport: in.Transport, Srtp: b2i(in.SRTP),
			Domain: in.Domain, Username: in.Username, AuthUser: in.AuthUser, CreatedAt: now,
		})
	})
	if err != nil {
		_ = s.secrets.Delete(ctx, secID)
		return SipTrunk{}, err
	}
	s.log.Info("sip account added", "account", id)
	s.Apply(ctx)
	return s.SipTrunk(ctx, id)
}

func (s *Service) UpdateTrunk(ctx context.Context, id string, in SipTrunkInput) (SipTrunk, error) {
	r, err := s.st.Q.CallTrunkGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return SipTrunk{}, ErrNotFound
	}
	if err != nil {
		return SipTrunk{}, err
	}
	a, err := s.st.Q.TelAccountGet(ctx, id)
	if err != nil {
		return SipTrunk{}, err
	}
	if in, err = cleanTrunk(in); err != nil {
		return SipTrunk{}, err
	}
	if in.Password != "" {
		if _, err := s.secrets.Put(ctx, a.SecretID, secrets.Secret{Kind: secrets.KindPassword, Name: "Calls · " + in.Name, Username: in.Username, Value: in.Password, Note: "Used by Popcan calls (SIP)"}); err != nil {
			return SipTrunk{}, err
		}
	}
	if err := s.st.Q.TelAccountUpdate(ctx, db.TelAccountUpdateParams{Name: in.Name, Account: in.Username, SecretID: a.SecretID, PublicKey: a.PublicKey, ID: id}); err != nil {
		return SipTrunk{}, err
	}
	accepted := r.Certificate
	if in.Host != r.Host || int64(in.Port) != r.Port || in.Transport != r.Transport {
		accepted = ""
	}
	if _, err := s.st.Q.CallTrunkUpdate(ctx, db.CallTrunkUpdateParams{Host: in.Host, Port: int64(in.Port), Transport: in.Transport, Srtp: b2i(in.SRTP), Domain: in.Domain, Username: in.Username, AuthUser: in.AuthUser, Certificate: accepted, AccountID: r.AccountID}); err != nil {
		return SipTrunk{}, err
	}
	if err := s.st.Q.CallTrunkRenameLine(ctx, db.CallTrunkRenameLineParams{Number: extensionName(in), AccountID: id}); err != nil {
		return SipTrunk{}, err
	}
	s.Apply(ctx)
	return s.SipTrunk(ctx, id)
}

func (s *Service) DeleteTrunk(ctx context.Context, id string) error {
	if _, err := s.st.Q.CallTrunkGet(ctx, id); errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	a, err := s.st.Q.TelAccountGet(ctx, id)
	if err != nil {
		return err
	}
	if err := s.st.Tx(ctx, func(q *db.Queries) error {
		if _, err := q.TelAccountDelete(ctx, id); err != nil {
			return err
		}
		return s.forgetTraces(ctx, q)
	}); err != nil {
		return err
	}
	if a.SecretID != "" {
		_ = s.secrets.Delete(ctx, a.SecretID)
	}
	s.Sweep(context.WithoutCancel(ctx))
	s.log.Info("sip account removed", "account", id)
	s.Apply(ctx)
	return nil
}

// AcceptCertificate trusts one certificate of a server from now on, and only the one its connection was just refused for.
func (s *Service) AcceptCertificate(ctx context.Context, id, fingerprint string) (SipTrunk, error) {
	r, err := s.st.Q.CallTrunkGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return SipTrunk{}, ErrNotFound
	}
	if err != nil {
		return SipTrunk{}, err
	}
	reg := s.registrations()[id]
	if fingerprint == "" || reg.Error != voice.RegCertificate || reg.Certificate != fingerprint {
		return SipTrunk{}, ErrInvalid
	}
	n, err := s.st.Q.CallTrunkSetCertificate(ctx, db.CallTrunkSetCertificateParams{Certificate: fingerprint, AccountID: id, Host: r.Host, Port: r.Port})
	if err != nil {
		return SipTrunk{}, err
	}
	if n == 0 {
		return SipTrunk{}, ErrInvalid
	}
	s.log.Info("sip certificate accepted", "account", id)
	s.Apply(ctx)
	return s.SipTrunk(ctx, id)
}

type CallRoute struct {
	Line      string `json:"line"`
	Voicemail bool   `json:"voicemail"`
	Voice     bool   `json:"voice"`
}

type CallRouteInput struct {
	Voicemail bool `json:"voicemail"`
}

func (s *Service) route(ctx context.Context, line string) CallRoute {
	r, err := s.st.Q.CallRouteGet(ctx, line)
	if err != nil {
		return CallRoute{Line: line, Voicemail: true}
	}
	return CallRoute{Line: line, Voicemail: r.Voicemail == 1}
}

func (s *Service) Routes(ctx context.Context) ([]CallRoute, error) {
	lines, err := s.st.Q.TelLineList(ctx)
	if err != nil {
		return nil, err
	}
	trunks, err := s.st.Q.CallTrunkList(ctx)
	if err != nil {
		return nil, err
	}
	voiced := map[string]bool{}
	for _, t := range trunks {
		if t.LineID.Valid {
			voiced[t.LineID.String] = true
		}
	}
	out := make([]CallRoute, 0, len(lines))
	for _, l := range lines {
		r := s.route(ctx, l.ID)
		r.Voice = voiced[l.ID]
		out = append(out, r)
	}
	return out, nil
}

func (s *Service) SetRoute(ctx context.Context, line string, in CallRouteInput) (CallRoute, error) {
	if _, err := s.st.Q.TelLineGet(ctx, line); errors.Is(err, sql.ErrNoRows) {
		return CallRoute{}, ErrNotFound
	} else if err != nil {
		return CallRoute{}, err
	}
	if err := s.st.Q.CallRouteUpsert(ctx, db.CallRouteUpsertParams{LineID: line, Voicemail: b2i(in.Voicemail), UpdatedAt: s.now().Unix()}); err != nil {
		return CallRoute{}, err
	}
	r := s.route(ctx, line)
	n, _ := s.st.Q.CallLineHasTrunk(ctx, sql.NullString{String: line, Valid: true})
	r.Voice = n > 0
	return r, nil
}

func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func (s *Service) Config(ctx context.Context) (voice.Config, error) {
	var c voice.Config
	trunks, err := s.st.Q.CallTrunkList(ctx)
	if err != nil {
		return c, err
	}
	for _, t := range trunks {
		a, err := s.st.Q.TelAccountGet(ctx, t.AccountID)
		if err != nil {
			continue
		}
		sec, err := s.secrets.Value(ctx, a.SecretID, "calls")
		if err != nil {
			continue
		}
		acc := voice.Account{
			ID: t.AccountID, Host: t.Host, Port: int(t.Port), Transport: voice.Transport(t.Transport), Domain: t.Domain,
			Username: t.Username, AuthUser: t.AuthUser, Password: sec, Secure: t.Srtp == 1, Certificate: t.Certificate,
		}
		if acc.Validate() == nil {
			c.Trunks = append(c.Trunks, acc)
		}
	}
	c.Media = s.media(ctx)
	return c, c.Validate()
}

func (s *Service) media(ctx context.Context) voice.Media {
	host := strings.TrimSpace(s.setting(ctx, KeyPublic))
	if host == "" {
		return voice.Media{}
	}
	s.cfgMu.Lock()
	last := s.public
	s.cfgMu.Unlock()
	if at := s.resolve(ctx, host); len(at) > 0 {
		if last.host != host || !slices.Contains(at, last.ip) {
			last = publicIP{host, at[0]}
		}
		s.cfgMu.Lock()
		s.public = last
		s.cfgMu.Unlock()
	}
	if last.host != host {
		return voice.Media{}
	}
	return voice.Media{PublicIP: last.ip}
}

type publicIP struct {
	host string
	ip   netip.Addr
}

// resolve answers IPv4 first.
func (s *Service) resolve(ctx context.Context, host string) []netip.Addr {
	if ip, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{ip.Unmap()}
	}
	if !voice.ValidHost(host) {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, lookupWait)
	defer cancel()
	at, err := s.lookup(ctx, host)
	if err != nil {
		return nil
	}
	for i := range at {
		at[i] = at[i].Unmap()
	}
	slices.SortStableFunc(at, func(a, b netip.Addr) int { return a.BitLen() - b.BitLen() })
	return at[:min(len(at), 4)]
}

// reachFrom is where a browser may find the sound port: the address the owner set, else where the panel is opened.
func (s *Service) reachFrom(ctx context.Context, panel string) []netip.Addr {
	if host := strings.TrimSpace(s.setting(ctx, KeyPublic)); host != "" {
		return s.resolve(ctx, host)
	}
	at := s.resolve(ctx, panel)
	if u, err := url.Parse(s.setting(ctx, keyOrigin)); err == nil && u.Hostname() != "" && u.Hostname() != panel {
		at = append(at, s.resolve(ctx, u.Hostname())...)
	}
	return at
}

func (s *Service) Apply(ctx context.Context) {
	if s.phone == nil {
		return
	}
	c, err := s.Config(ctx)
	if err != nil {
		s.log.Warn("calls config refused")
		return
	}
	key, _ := json.Marshal(c)
	s.cfgMu.Lock()
	defer s.cfgMu.Unlock()
	if string(key) == s.lastCfg {
		return
	}
	if err := s.phone.Configure(ctx, c); err != nil {
		s.log.Warn("sip configuration failed")
		return
	}
	s.lastCfg = string(key)
	s.log.Info("sip configured", "trunks", len(c.Trunks))
}

type CallsOverview struct {
	Trunks  []SipTrunk  `json:"trunks"`
	Routes  []CallRoute `json:"routes"`
	Missed  int         `json:"missed"`
	Unheard int         `json:"unheard"`
	ToText  bool        `json:"toText" doc:"Recordings are turned into text"`

	Sound *SoundResult `json:"sound,omitempty" doc:"The last check of the sound; missing until one was made since the server started or the sound port changed"`
}

// Going says that a call rings or goes on.
func (s *Service) Going() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.live) > 0
}

func (s *Service) CallsOverview(ctx context.Context) (CallsOverview, error) {
	var out CallsOverview
	var err error
	if out.Trunks, err = s.Trunks(ctx); err != nil {
		return out, err
	}
	if out.Routes, err = s.Routes(ctx); err != nil {
		return out, err
	}
	out.ToText = s.transcribing(ctx)
	out.Sound = s.soundResult(ctx)
	day := s.now().Add(-24 * time.Hour).Unix()
	if n, err := s.st.Q.CallLogMissedSince(ctx, day); err == nil {
		out.Missed = int(n)
	}
	if n, err := s.st.Q.CallLogUnheard(ctx); err == nil {
		out.Unheard = int(n)
	}
	return out, nil
}

func (s *Service) Run(ctx context.Context, every time.Duration) {
	s.Apply(ctx)
	s.Prune(ctx)
	s.Sweep(ctx)
	if s.phone != nil {
		go s.serve(ctx)
	}
	go s.runTranscripts(ctx)
	t := time.NewTicker(every)
	defer t.Stop()
	n := 0
	for {
		select {
		case <-ctx.Done():
			s.hangupAll()
			return
		case <-t.C:
			s.Apply(ctx)
			if n++; n%120 == 0 {
				s.Prune(ctx)
				s.Sweep(ctx)
			}
		}
	}
}

func (s *Service) serve(ctx context.Context) {
	go s.watchSignIns(ctx)
	in := s.phone.Incoming()
	for {
		select {
		case <-ctx.Done():
			return
		case o, ok := <-in:
			if !ok {
				return
			}
			go s.handleOffer(ctx, o)
		}
	}
}
