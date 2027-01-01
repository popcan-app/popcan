// Package push sends the notices of the Inbox to the owner's browsers while the panel is closed.
package push

import (
	"cmp"
	"context"
	"crypto/ecdsa"
	"crypto/sha256"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

var (
	ErrNotFound = errors.New("push: no such device")
	ErrInvalid  = errors.New("push: not a push service of a browser")
	ErrFull     = errors.New("push: too many devices")
	ErrSecret   = errors.New("push: the key is unavailable")
	ErrRefused  = errors.New("push: the push service refused")
	ErrAway     = errors.New("push: the push service did not answer")
	ErrGone     = errors.New("push: the browser ended this")
)

const (
	MaxDevices = 20

	reader     = "Push notifications"
	stateWait  = "wait"
	stateOver  = "over"
	ringPrefix = "ring:"
	testTag    = "test"

	// settling lets the owner answer in an open panel before anything is sent.
	settling = 10 * time.Second
	// follows is how long the end of a ringing waits for a notice of the missed call to take its place.
	follows    = 3 * time.Second
	noticeLife = 24 * time.Hour
	ringLife   = time.Minute
	keepShown  = 7 * 24 * time.Hour
	testLife   = time.Minute

	maxTries  = 8
	firstWait = 5 * time.Second
	perHour   = 60
	// gathers is how long the messages of one app on the server wait for a notice together.
	gathers = 10 * time.Minute

	idle = time.Minute
	look = 15 * time.Second

	troubleRefused = "refused"
	troubleAway    = "unreached"
)

type Items interface {
	Get(ctx context.Context, id string) (inbox.InboxItem, error)
}

type Options struct {
	Q       *db.Queries
	Items   Items
	Secrets secrets.Store
	Client  *http.Client
	Now     func() time.Time
	Log     *slog.Logger
}

type PushDevice struct {
	ID        string `json:"id"`
	UserAgent string `json:"userAgent"`
	Words     bool   `json:"words" doc:"Notices there show what they say, on the locked screen too"`
	Trouble   string `json:"trouble,omitempty" enum:"refused,unreached" doc:"Why the last notice did not get there"`
	LastAt    int64  `json:"lastAt,omitempty" doc:"When its push service last took a notice"`
	CreatedAt int64  `json:"createdAt"`
}

type Service struct {
	o    Options
	wake chan struct{}

	keyMu  sync.Mutex
	key    *ecdsa.PrivateKey
	public string

	mu    sync.Mutex
	rings map[string]string
	sent  map[string][]time.Time
	busy  map[string]bool
	// told is when each app on the server was last told of with a row that gathers a day.
	told map[string]time.Time

	sending sync.WaitGroup
}

func New(o Options) *Service {
	if o.Client == nil {
		o.Client = NewClient()
	}
	return &Service{o: o, wake: make(chan struct{}, 1), rings: map[string]string{}, sent: map[string][]time.Time{}, busy: map[string]bool{}, told: map[string]time.Time{}}
}

func deviceOf(d db.PushDevice) PushDevice {
	return PushDevice{ID: d.ID, UserAgent: d.UserAgent, Words: d.Words == 1, Trouble: d.Trouble, LastAt: d.LastAt, CreatedAt: d.CreatedAt}
}

func (s *Service) Devices(ctx context.Context) ([]PushDevice, error) {
	rows, err := s.o.Q.PushDevices(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]PushDevice, 0, len(rows))
	for _, r := range rows {
		out = append(out, deviceOf(r))
	}
	return out, nil
}

// Key is the public key browsers subscribe with, made on the first call.
func (s *Service) Key(ctx context.Context) (string, error) {
	_, public, err := s.keys(ctx, true)
	return public, err
}

// keys opens the key. One that is gone or no longer fits ends every device, since their push services know no other.
func (s *Service) keys(ctx context.Context, create bool) (*ecdsa.PrivateKey, string, error) {
	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	row, err := s.o.Q.PushKeyGet(ctx)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, "", err
	}
	if err == nil {
		if s.key != nil && s.public == row.PublicKey {
			return s.key, s.public, nil
		}
		text, err := s.o.Secrets.Value(ctx, row.Secret, reader)
		if err != nil && !errors.Is(err, secrets.ErrNotFound) {
			return nil, "", ErrSecret
		}
		if k, err := parseKey(text); err == nil {
			if public, err := publicOf(k); err == nil && public == row.PublicKey {
				s.key, s.public = k, public
				return k, public, nil
			}
		}
		if err := errors.Join(s.o.Q.PushDevicesDrop(ctx), s.o.Q.PushKeyDrop(ctx)); err != nil {
			return nil, "", err
		}
	}
	s.key, s.public = nil, ""
	if !create {
		return nil, "", ErrSecret
	}
	return s.makeKey(ctx)
}

func (s *Service) makeKey(ctx context.Context) (*ecdsa.PrivateKey, string, error) {
	k, err := newKey()
	if err != nil {
		return nil, "", err
	}
	public, err := publicOf(k)
	if err != nil {
		return nil, "", err
	}
	text, err := keyText(k)
	if err != nil {
		return nil, "", err
	}
	id, err := s.o.Secrets.Put(ctx, "", secrets.Secret{
		Kind: secrets.KindKey, Name: reader, Value: text, Private: true,
		Note: "Popcan signs its push notifications with it. Without it they have to be turned on again on each device.",
	})
	if err != nil {
		return nil, "", ErrSecret
	}
	if err := s.o.Q.PushKeyPut(ctx, db.PushKeyPutParams{Secret: id, PublicKey: public}); err != nil {
		_ = s.o.Secrets.Delete(ctx, id)
		return nil, "", err
	}
	s.key, s.public = k, public
	return k, public, nil
}

// SignedIn is the sign-in a browser subscribes under. Ending it ends the notices there; running out of time does not.
type SignedIn struct {
	Session   string
	Ends      time.Time
	UserAgent string
}

func (in SignedIn) hash() string { return auth.HashToken(in.Session) }

// Add starts notices to a browser, or renews one that is known.
func (s *Service) Add(ctx context.Context, sub Subscription, words bool, by SignedIn) (PushDevice, error) {
	if d, err := s.Renew(ctx, "", sub, by); err == nil {
		if err := s.SetWords(ctx, d.ID, words); err != nil {
			return PushDevice{}, err
		}
		d.Words = words
		return d, nil
	} else if !errors.Is(err, ErrNotFound) {
		return PushDevice{}, err
	}
	t, err := parse(sub)
	if err != nil {
		return PushDevice{}, err
	}
	if n, err := s.o.Q.PushDeviceCount(ctx); err != nil {
		return PushDevice{}, err
	} else if n >= MaxDevices {
		return PushDevice{}, ErrFull
	}
	id := ids.New("psh_")
	show := int64(0)
	if words {
		show = 1
	}
	if err := s.o.Q.PushDevicePut(ctx, db.PushDevicePutParams{
		ID: id, Endpoint: t.endpoint, PublicKey: t.key, Secret: t.secret, UserAgent: textcap.Line(by.UserAgent, 200), Words: show,
		Session: by.hash(), SessionEnds: by.Ends.Unix(), CreatedAt: s.o.Now().Unix(),
	}); err != nil {
		return PushDevice{}, err
	}
	d, err := s.o.Q.PushDevice(ctx, id)
	return deviceOf(d), err
}

// Renew keeps a known browser under its present sign-in, and under a new address when its push service gave it one in
// the place of was. It never brings back a device that was ended.
func (s *Service) Renew(ctx context.Context, was string, sub Subscription, by SignedIn) (PushDevice, error) {
	t, err := parse(sub)
	if err != nil {
		return PushDevice{}, err
	}
	d, err := s.o.Q.PushDeviceAt(ctx, t.endpoint)
	if errors.Is(err, sql.ErrNoRows) && was != "" {
		d, err = s.o.Q.PushDeviceAt(ctx, was)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return PushDevice{}, ErrNotFound
	}
	if err != nil {
		return PushDevice{}, err
	}
	ua := textcap.Line(by.UserAgent, 200)
	if _, err := s.o.Q.PushDeviceRenew(ctx, db.PushDeviceRenewParams{
		Endpoint: t.endpoint, PublicKey: t.key, Secret: t.secret, UserAgent: ua, Session: by.hash(), SessionEnds: by.Ends.Unix(), ID: d.ID,
	}); err != nil {
		return PushDevice{}, err
	}
	d.UserAgent = ua
	return deviceOf(d), nil
}

func found(n int64, err error) error {
	if err == nil && n == 0 {
		return ErrNotFound
	}
	return err
}

func (s *Service) SetWords(ctx context.Context, id string, on bool) error {
	words := int64(0)
	if on {
		words = 1
	}
	return found(s.o.Q.PushDeviceWords(ctx, db.PushDeviceWordsParams{Words: words, ID: id}))
}

func (s *Service) Remove(ctx context.Context, id string) error {
	return found(s.o.Q.PushDeviceDelete(ctx, id))
}

// SignedOut ends the devices whose sign-in was ended before its time.
func (s *Service) SignedOut(ctx context.Context) {
	if _, err := s.o.Q.PushDevicesSignedOut(ctx, s.o.Now().Unix()); err != nil {
		s.o.Log.Warn("devices that were signed out may still get push notifications", "err", err)
	}
}

// Test sends one notice now and says what came of it.
func (s *Service) Test(ctx context.Context, id string) error {
	d, err := s.o.Q.PushDevice(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	k, public, err := s.keys(ctx, false)
	if err != nil {
		return err
	}
	p := payload{Tag: testTag, Title: product, Text: "It works. This is how Popcan reaches you here.", Path: "/settings/notifications"}
	o, _ := s.send(ctx, k, public, d, message{body: p.bytes(), topic: topic(testTag), urgent: true, ttl: testLife})
	s.note(ctx, d.ID, o)
	switch o {
	case gone:
		return ErrGone
	case refused:
		return ErrRefused
	case later:
		return ErrAway
	}
	return nil
}

// Ring calls the owner to a call that rings now. RingOver ends that.
func (s *Service) Ring(ctx context.Context, call, who string) {
	s.mu.Lock()
	s.rings[call] = who
	s.mu.Unlock()
	now := s.o.Now()
	s.put(ctx, ringPrefix+call, call, now, now.Add(ringLife), nil)
	s.Wake()
}

func (s *Service) RingOver(ctx context.Context, call string) {
	s.mu.Lock()
	delete(s.rings, call)
	s.mu.Unlock()
	_ = s.o.Q.PushNoteUnsent(ctx, ringPrefix+call)
	if err := s.o.Q.PushNoteOver(ctx, db.PushNoteOverParams{At: s.o.Now().Add(follows).Unix(), Item: ringPrefix + call}); err != nil {
		s.o.Log.Warn("the end of a call was not kept for the devices", "err", err)
	}
	s.Wake()
}

// Changed hears that the Inbox changed. The device whose owner settled something needs no word about that.
func (s *Service) Changed(ctx context.Context, session string) {
	if session != "" {
		if err := s.o.Q.PushNotesSettledHere(ctx, auth.HashToken(session)); err != nil {
			s.o.Log.Warn("what was settled on a device is not kept", "err", err)
		}
	}
	s.Wake()
}

func (s *Service) Wake() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Service) Run(ctx context.Context) {
	defer s.sending.Wait()
	// No call outlives the process it rang in.
	_ = s.o.Q.PushRingsOver(ctx, s.o.Now().Unix())
	t := time.NewTimer(0)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.wake:
		}
		t.Reset(s.step(ctx))
	}
}

// Pass does what is due, waits until it is sent and answers when to come again.
func (s *Service) Pass(ctx context.Context) time.Duration {
	wait := s.step(ctx)
	s.sending.Wait()
	return wait
}

func (s *Service) step(ctx context.Context) time.Duration {
	now := s.o.Now()
	_ = s.o.Q.PushDevicesExtended(ctx)
	s.SignedOut(ctx)
	wait := s.take(ctx, now)
	_ = s.o.Q.PushNotesUnsent(ctx)
	_ = s.o.Q.PushNotesSettled(ctx, now.Unix())
	_ = s.o.Q.PushNotesOld(ctx, db.PushNotesOldParams{Now: now.Unix(), Old: now.Add(-keepShown).Unix()})
	s.deliver(ctx)
	if n, err := s.o.Q.PushNoteCount(ctx); err == nil && n > 0 {
		wait = min(wait, look)
	}
	if next, err := s.o.Q.PushNoteNext(ctx); err == nil && next > 0 {
		wait = min(wait, time.Unix(next, 0).Sub(now))
	}
	return max(wait, time.Second)
}

// take turns what the Inbox marked into one note for each device.
func (s *Service) take(ctx context.Context, now time.Time) time.Duration {
	wait := idle
	devices, err := s.o.Q.PushDevices(ctx)
	if err != nil {
		return wait
	}
	if len(devices) == 0 {
		_ = s.o.Q.PushTakenAll(ctx)
		return wait
	}
	rows, err := s.o.Q.PushFresh(ctx)
	if err != nil {
		return wait
	}
	for _, r := range rows {
		made := time.Unix(r.CreatedAt, 0)
		if d := made.Add(settling).Sub(now); d > 0 && !calls(inbox.PushKind(r.Push)) {
			wait = min(wait, d)
			continue
		}
		it, err := s.o.Items.Get(ctx, r.ID)
		if err != nil && !errors.Is(err, inbox.ErrNotFound) {
			continue
		}
		about := cmp.Or(it.Conversation, r.ID)
		if gathered(it) {
			about = it.SenderKey
			if d := s.toldAt(about).Add(gathers).Sub(now); d > 0 && it.Unread {
				wait = min(wait, d)
				continue
			}
		}
		until := made.Add(noticeLife)
		switch {
		case it.ExpiresAt > 0:
			until = time.Unix(it.ExpiresAt, 0)
		case it.Push() == inbox.PushAppCall:
			until = made.Add(ringLife)
		}
		if err == nil && until.After(now) {
			var may func(string) bool
			if it.Status != inbox.StatusPending && !calls(it.Push()) {
				may = func(device string) bool { return s.may(device, now) }
			}
			s.put(ctx, r.ID, about, now, until, may)
			if gathered(it) && it.Unread {
				s.tell(about, now)
			}
		}
		_ = s.o.Q.PushTaken(ctx, db.PushTakenParams{ID: r.ID, CreatedAt: r.CreatedAt})
	}
	return wait
}

// gathered is a row with the messages of a day. One that stands alone, such as a mail with a code, waits for nobody.
func gathered(it inbox.InboxItem) bool {
	return it.Push() == inbox.PushServerApp && it.Posts != nil && it.Posts.Post == ""
}

func (s *Service) toldAt(app string) time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.told[app]
}

func (s *Service) tell(app string, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for other, at := range s.told {
		if now.Sub(at) >= gathers {
			delete(s.told, other)
		}
	}
	s.told[app] = now
}

func calls(k inbox.PushKind) bool { return k == inbox.PushCall || k == inbox.PushAppCall }

func (s *Service) put(ctx context.Context, item, about string, now, until time.Time, may func(device string) bool) {
	devices, err := s.o.Q.PushDevices(ctx)
	if err != nil {
		return
	}
	for _, d := range devices {
		if may != nil && !may(d.ID) {
			continue
		}
		if err := s.o.Q.PushNotePut(ctx, db.PushNotePutParams{Device: d.ID, Tag: topic(about), Item: item, NextAt: now.Unix(), Until: until.Unix()}); err != nil {
			s.o.Log.Warn("a push notification was not kept", "err", err)
		}
	}
}

// may keeps an app that never stops from filling a locked screen. Questions and calls are not counted.
func (s *Service) may(device string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := s.sent[device][:0]
	for _, at := range s.sent[device] {
		if now.Sub(at) < time.Hour {
			kept = append(kept, at)
		}
	}
	if len(kept) >= perHour {
		s.sent[device] = kept
		return false
	}
	s.sent[device] = append(kept, now)
	return true
}

// topic names a matter towards push services and the device, and says nothing of it.
func topic(about string) string {
	sum := sha256.Sum256([]byte(about))
	return b64.EncodeToString(sum[:24])
}

// deliver sends to each device by itself, so that one push service that does not answer holds up no other.
func (s *Service) deliver(ctx context.Context) {
	due, err := s.o.Q.PushDevicesDue(ctx, s.o.Now().Unix())
	if err != nil {
		return
	}
	for _, device := range due {
		s.mu.Lock()
		busy := s.busy[device]
		s.busy[device] = true
		s.mu.Unlock()
		if busy {
			continue
		}
		s.sending.Go(func() {
			defer func() {
				s.mu.Lock()
				delete(s.busy, device)
				s.mu.Unlock()
			}()
			for s.one(ctx, device) {
			}
		})
	}
}

// one sends what is most urgent for a device and answers whether there may be more. The try is counted before it is made,
// so that what ends meanwhile is known to be on the screen.
func (s *Service) one(ctx context.Context, device string) bool {
	now := s.o.Now()
	r, err := s.o.Q.PushNoteDue(ctx, db.PushNoteDueParams{Device: device, Now: now.Unix()})
	if err != nil {
		return false
	}
	n, d := r.PushNote, r.PushDevice
	if tried, err := s.o.Q.PushNoteTried(ctx, db.PushNoteTriedParams{Device: n.Device, Tag: n.Tag, Turn: n.Turn}); err != nil || tried == 0 {
		return err == nil
	}
	drop := func() bool {
		return s.o.Q.PushNoteDrop(ctx, db.PushNoteDropParams{Device: n.Device, Tag: n.Tag, Turn: n.Turn}) == nil
	}
	if n.Until <= now.Unix() {
		return drop()
	}
	m := message{topic: n.Tag, ttl: time.Unix(n.Until, 0).Sub(now)}
	if n.State == stateOver {
		m.body = payload{Tag: n.Tag, Title: product, Text: "Settled. Nothing is left to do.", Path: "/inbox", Quiet: true}.bytes()
	} else {
		p, urgent, ok := s.payload(ctx, n, d.Words == 1)
		if !ok {
			return drop()
		}
		m.body, m.urgent = p.bytes(), urgent
	}
	k, public, err := s.keys(ctx, false)
	if err != nil {
		return s.again(ctx, n, now, 0) == nil
	}
	o, wait := s.send(ctx, k, public, d, m)
	if ctx.Err() != nil {
		return false
	}
	s.note(ctx, d.ID, o)
	switch {
	case o == gone:
		return false
	case o == later:
		return s.again(ctx, n, now, wait) == nil
	case o == sent && n.State == stateWait:
		return s.o.Q.PushNoteShown(ctx, db.PushNoteShownParams{Device: n.Device, Tag: n.Tag, Turn: n.Turn}) == nil
	}
	return drop()
}

func (s *Service) payload(ctx context.Context, n db.PushNote, whole bool) (p payload, urgent, ok bool) {
	p.Tag = n.Tag
	if call, ring := strings.CutPrefix(n.Item, ringPrefix); ring {
		s.mu.Lock()
		who, live := s.rings[call]
		s.mu.Unlock()
		p.Title, p.Text, p.Path = "Incoming call", "Somebody is calling you.", "/calls"
		if whole && who != "" {
			p.Text = who
		}
		return p, true, live
	}
	it, err := s.o.Items.Get(ctx, n.Item)
	if err != nil {
		return p, false, false
	}
	p.Title, p.Text = words(it, whole)
	if it.Push() == inbox.PushServerApp && it.Posts != nil {
		p.Icon = it.Posts.IconPath
	}
	p.Path = "/inbox/" + it.ID
	return p, it.Status == inbox.StatusPending || calls(it.Push()), true
}

func (s *Service) again(ctx context.Context, n db.PushNote, now time.Time, wait time.Duration) error {
	wait = max(wait, min(firstWait<<(2*min(n.Tries, 6)), maxWait))
	if next := now.Add(wait); n.Tries+1 < maxTries && next.Unix() < n.Until {
		return s.o.Q.PushNoteLater(ctx, db.PushNoteLaterParams{NextAt: next.Unix(), Device: n.Device, Tag: n.Tag, Turn: n.Turn})
	}
	return s.o.Q.PushNoteDrop(ctx, db.PushNoteDropParams{Device: n.Device, Tag: n.Tag, Turn: n.Turn})
}

// note keeps how a device was reached last. A subscription its browser ended goes at once.
func (s *Service) note(ctx context.Context, device string, o outcome) {
	trouble := ""
	switch o {
	case gone:
		_, _ = s.o.Q.PushDeviceDelete(ctx, device)
		return
	case refused:
		trouble = troubleRefused
	case later:
		trouble = troubleAway
	}
	_ = s.o.Q.PushDeviceState(ctx, db.PushDeviceStateParams{Trouble: trouble, Now: s.o.Now().Unix(), ID: device})
}
