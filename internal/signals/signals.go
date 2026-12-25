package signals

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/chatref"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/msgscan"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/work"
)

var (
	ErrTimeout = errors.New("signals: nothing arrived in time")
	// ErrStopped means that the owner stopped the wait for a phone call the work asked for.
	ErrStopped = errors.New("signals: the owner stopped the wait for the call")
	ErrDenied  = errors.New("signals: the owner does not let this caller use codes")
	ErrInvalid = errors.New("signals: invalid request")
)

const (
	KindOTP  = "otp"
	KindLink = "link"

	ChannelMail         = "mail"
	ChannelSMS          = "sms"
	ChannelNotification = "notification"
	// ChannelCall is a phone call the work asked to wait for. It never goes to another work.
	ChannelCall = "call"

	Visible     = 10 * time.Minute
	Keep        = 24 * time.Hour
	MaxWait     = 3 * time.Minute
	PollEvery   = 10 * time.Second
	MaxList     = 50
	maxStored   = 5000
	maxScan     = 200
	maxExcerpt  = 160
	maxInterest = 256
	maxExpects  = 8
	maxTyped    = 16
	maxAddress  = 254
	maxFlows    = 200
	// A mail is often seen minutes after it came. The time the owner's mail server took it counts then, however long ago.
	// Without one the mail's own date does, unless it is so far off that the clock or the time zone of the sender is wrong.
	sentSkew  = 2 * time.Minute
	sentWrong = 29 * time.Minute
	sentMost  = 5 * time.Minute
)

// Access is what the owner's settings let one caller read: mail codes (from the listed
// mailboxes, all when empty), SMS codes and notifications of any app.
type Access struct {
	Mail          bool
	Mailboxes     []string
	SMS           bool
	Notifications bool
}

// Any says whether the caller may use codes at all.
func (a Access) Any() bool { return a.Mail || a.SMS || a.Notifications }

// Query narrows what a work waits for. Every field is optional.
type Query struct {
	Kind    string `json:"kind,omitempty"`
	Channel string `json:"channel,omitempty"`
	From    string `json:"from,omitempty"`
	App     string `json:"app,omitempty"`
}

func (q Query) Valid() bool {
	return slices.Contains([]string{"", KindOTP, KindLink}, q.Kind) &&
		slices.Contains([]string{"", ChannelMail, ChannelSMS, ChannelNotification, ChannelCall}, q.Channel) &&
		textcap.Valid(q.From, 100) && len(q.App) <= deviceapi.MaxAppTarget
}

// Flow is a request a work's apps made, for scoring.
type Flow struct {
	Host   string
	Method string
	Path   string
	At     time.Time
}

// Link says where a link leads. Its address stays here: OpenLink gives it to who opens it.
type Link struct {
	Site string `json:"site"`
	Kind string `json:"kind" enum:"confirm,magic,reset,other"`
}

type Match struct {
	Work  string   `json:"work"`
	Score float64  `json:"score"`
	Why   []string `json:"why"`
}

// Signal is what an agent or a script sees. Code is set only for the work that claimed it.
type Signal struct {
	ID         string `json:"id"`
	Kind       string `json:"kind" enum:"otp,link"`
	Channel    string `json:"channel" enum:"mail,sms,notification,call"`
	At         int64  `json:"at"`
	From       string `json:"from"`
	To         string `json:"to"`
	App        string `json:"app,omitempty"`
	Code       string `json:"code,omitempty"`
	CodeLength int    `json:"codeLength,omitempty"`
	Link       *Link  `json:"link,omitempty"`
	Excerpt    string `json:"excerpt"`
	Lure       bool   `json:"lure"`
	ExpiresIn  int    `json:"expiresIn"`
	Match      *Match `json:"match,omitempty"`
	Claimed    bool   `json:"claimed"`
}

type Works interface {
	List() []work.View
}

type Options struct {
	Store  *store.Store
	Works  Works
	Flows  func(work string) []Flow
	Poll   func(ctx context.Context, mailboxes []string)
	Record func(ctx context.Context, work, kind string, data any)
	// Copies says that a notification without a profile is the main app's, and not of a copy the phone does not tell.
	Copies    func() bool
	Now       func() time.Time
	PollEvery time.Duration
	Log       *slog.Logger
}

type interest struct {
	access    Access
	hasAccess bool
	expects   []expect
	typed     []typed
	// started is the signal that started the work, as channel:ref.
	started string
	// given are the addresses made for this work alone.
	given   []learned
	touched time.Time
	// noCall means that the owner stopped the wait for a call, tell that the next wait for anything still has to hear it.
	noCall, tell bool
}

type Service struct {
	o Options
	q *db.Queries

	mu        sync.Mutex
	wake      chan struct{}
	interests map[string]*interest
	known     map[string]*known
}

// Attach sets the works and the trace recorder once they exist; signals that arrive before
// are stored and routed later.
func (s *Service) Attach(w Works, record func(ctx context.Context, work, kind string, data any)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.o.Works, s.o.Record = w, record
}

func (s *Service) deps() (Works, func(ctx context.Context, work, kind string, data any)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.o.Works, s.o.Record
}

func (s *Service) views() []work.View {
	if w, _ := s.deps(); w != nil {
		return w.List()
	}
	return nil
}

func New(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = store.NopLogger()
	}
	if o.PollEvery <= 0 {
		o.PollEvery = PollEvery
	}
	return &Service{o: o, q: o.Store.Q, wake: make(chan struct{}), interests: map[string]*interest{}, known: map[string]*known{}}
}

type Mail struct {
	ID       string
	Mailbox  string
	From     string
	FromName string
	To       []string
	Subject  string
	Text     string
	Code     string
	Lure     bool
	Anchors  []msgscan.Anchor
	// Sent is what the mail itself says, zero when unknown.
	Sent time.Time
	// Received is when the owner's mail server took it, zero when unknown. It counts before Sent.
	Received time.Time
}

type SMS struct {
	ID     string
	Line   string
	Number string
	From   string
	Text   string
	Code   string
	Lure   bool
}

type Notification struct {
	App      string
	AppLabel string
	Key      string
	Title    string
	Body     string
}

type incoming struct {
	p        db.SignalInsertParams
	r        rec
	sent     time.Time
	received time.Time
}

func arrived(received, sent, now time.Time) time.Time {
	if !received.IsZero() {
		if at := received.Add(sentSkew); at.Before(now) {
			return at
		}
		return now
	}
	if age := now.Sub(sent); !sent.IsZero() && age > sentSkew && age < sentWrong {
		return now.Add(-min(age-sentSkew, sentMost))
	}
	return now
}

func (s *Service) FromMail(ctx context.Context, m Mail) {
	from := textcap.Line(m.FromName, 100)
	if from == "" {
		from = textcap.Line(m.From, 320)
	}
	addrs := textcap.List(m.To, 20, 320)
	to := m.Mailbox
	if len(addrs) > 0 {
		to = addrs[0]
	}
	var hosts []string
	if _, d, ok := strings.Cut(m.From, "@"); ok {
		hosts = append(hosts, strings.ToLower(textcap.Line(d, 253)))
	}
	text := m.Subject + "\n" + m.Text
	s.add(ctx, incoming{
		p: db.SignalInsertParams{Channel: ChannelMail, Ref: m.ID, Sender: from, Recipient: to, Mailbox: m.Mailbox, Code: m.Code},
		r: rec{channel: ChannelMail, sender: from, mailbox: m.Mailbox, addresses: addrs, hosts: hosts}, sent: m.Sent, received: m.Received,
	}, text, m.Anchors, m.Lure)
}

func (s *Service) FromSMS(ctx context.Context, m SMS) {
	from := textcap.Line(m.From, 64)
	s.add(ctx, incoming{
		p: db.SignalInsertParams{Channel: ChannelSMS, Ref: m.ID, Sender: from, Recipient: "line:" + textcap.Line(m.Number, 64), Line: m.Line, Code: m.Code},
		r: rec{channel: ChannelSMS, sender: from, line: m.Line, number: m.Number, addresses: []string{m.Number}},
	}, m.Text, nil, m.Lure)
}

// NotificationRef names a notification with its text: the same key with another text is another message.
func NotificationRef(key, title, body string) string {
	h := sha256.Sum256([]byte(textcap.Clean(title+"\n"+body, 4000)))
	return textcap.Line(key, 200) + ":" + hex.EncodeToString(h[:8])
}

func (s *Service) FromNotification(ctx context.Context, n Notification) {
	text := textcap.Clean(n.Title+"\n"+n.Body, 4000)
	code := msgscan.Code(text)
	label := textcap.Line(n.AppLabel, 100)
	if label == "" {
		label = textcap.Line(n.App, 100)
	}
	ref := NotificationRef(n.Key, n.Title, n.Body)
	app := textcap.Line(n.App, deviceapi.MaxAppTarget)
	if p, u, ok := deviceapi.ParseAppTarget(app); ok {
		app = deviceapi.FormatAppTarget(p, u)
	}
	s.add(ctx, incoming{
		p: db.SignalInsertParams{Channel: ChannelNotification, Ref: ref, Sender: label, Recipient: "", App: app, Device: "", Code: code},
		r: rec{channel: ChannelNotification, sender: label, app: app},
	}, text, nil, msgscan.Lure(text))
}

// Call is a code from a phone call a work waits for: the digits of the number that called, or what the owner heard.
type Call struct {
	Work, Ref, Line, App, Code string
}

// FromCall gives the code to the work that waits for the call, and to nobody else.
func (s *Service) FromCall(ctx context.Context, c Call) {
	code := textcap.Line(c.Code, 32)
	if code == "" || !validWork(c.Work) || !slices.ContainsFunc(s.views(), func(v work.View) bool { return v.ID == c.Work }) {
		return
	}
	id := ids.New("sg_")
	p := db.SignalInsertParams{
		ID: id, Kind: KindOTP, Channel: ChannelCall, Ref: textcap.Line(c.Ref, 100), At: s.o.Now().Unix(), Sender: "Phone call", Recipient: "line:" + textcap.Line(c.Line, 64),
		Line: c.Line, App: textcap.Line(c.App, 255), Code: code, Excerpt: "A phone call you waited for", Addresses: "[]", Hosts: "[]",
	}
	if n, err := s.q.SignalInsert(ctx, p); err != nil || n == 0 {
		return
	}
	why := []string{"it waits for this call"}
	if n, err := s.q.SignalAssign(ctx, db.SignalAssignParams{Work: c.Work, Score: Exact, Why: jsonOf(why), ID: id}); err != nil || n == 0 {
		return
	}
	s.record(ctx, c.Work, map[string]any{"event": "matched", "id": id, "kind": KindOTP, "channel": ChannelCall, "score": Exact, "why": why})
	s.o.Log.Info("signal received", "id", id, "channel", ChannelCall, "matched", true)
	s.broadcast()
}

// CallStopped tells a work that no call will come: every wait for a call ends at once from then on, and with tell also the
// one under way, or the next one, for whatever may come.
func (s *Service) CallStopped(wk string, tell bool) {
	if !validWork(wk) {
		return
	}
	s.touch(wk, func(i *interest) { i.noCall, i.tell = true, tell })
	s.broadcast()
}

// CallAwaited says that the work waits for a call again.
func (s *Service) CallAwaited(wk string) {
	if validWork(wk) {
		s.touch(wk, func(i *interest) { i.noCall, i.tell = false, false })
	}
}

func (s *Service) stopped(wk string, q Query) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.interests[wk]
	if i == nil {
		return false
	}
	told := q.Channel == ChannelCall && i.noCall || q.Channel == "" && q.Kind != KindLink && i.tell
	if told {
		i.tell = false
	}
	return told
}

func (s *Service) add(ctx context.Context, in incoming, text string, anchors []msgscan.Anchor, lure bool) {
	p := in.p
	p.Code = textcap.Line(p.Code, 32)
	if l, ok := msgscan.BestLink(text, anchors); ok {
		p.LinkUrl, p.LinkHost, p.LinkKind = l.URL, l.Host, l.Kind
		words := []string{text}
		for _, a := range anchors {
			words = append(words, textcap.Line(a.Text, 200))
		}
		p.LinkRisk = msgscan.Risk(strings.Join(words, "\n"), l)
		in.r.hosts = append(in.r.hosts, l.Host)
	}
	if p.Code == "" && p.LinkUrl == "" {
		return
	}
	now := s.o.Now()
	if c, _ := s.q.SignalCount(ctx); c >= maxStored {
		_ = s.q.SignalsPrune(ctx, now.Add(-Visible).Unix())
		if c, _ := s.q.SignalCount(ctx); c >= maxStored {
			return
		}
	}
	at := arrived(in.received, in.sent, now)
	p.ID, p.At, p.Lure = ids.New("sg_"), at.Unix(), b2i(lure)
	p.Kind = KindLink
	if p.Code != "" {
		p.Kind = KindOTP
	}
	p.Excerpt = excerpt(text, p.Code)
	p.Addresses, p.Hosts = jsonOf(nonNil(in.r.addresses)), jsonOf(nonNil(in.r.hosts))
	if n, err := s.q.SignalInsert(ctx, p); err != nil || n == 0 {
		return
	}
	in.r.kind, in.r.ref, in.r.at, in.r.hasCode, in.r.hasLink = p.Kind, p.Ref, at, p.Code != "", p.LinkUrl != ""
	got := s.assign(ctx, p.ID, in.r, p.Code)
	s.o.Log.Info("signal received", "id", p.ID, "channel", p.Channel, "matched", got != "")
	s.broadcast()
}

func (s *Service) assign(ctx context.Context, id string, r rec, code string) string {
	r.told = s.told()
	holders, cands := s.candidates(r)
	m := route(r, holders, cands)
	if m.work == "" {
		return ""
	}
	if n, err := s.q.SignalAssign(ctx, db.SignalAssignParams{Work: m.work, Score: m.score, Why: jsonOf(nonNil(m.why)), ID: id}); err != nil || n == 0 {
		return ""
	}
	data := map[string]any{"event": "matched", "id": id, "kind": r.kind, "channel": r.channel, "from": r.sender, "score": m.score, "why": m.why}
	if code != "" {
		data["code"] = "<code " + strconv.Itoa(len(strings.ReplaceAll(code, " ", ""))) + ">"
	}
	s.record(ctx, m.work, data)
	return m.work
}

func (s *Service) told() bool { return s.o.Copies != nil && s.o.Copies() }

func (s *Service) record(ctx context.Context, wk string, data any) {
	if _, rec := s.deps(); rec != nil {
		rec(context.WithoutCancel(ctx), wk, "signal", data)
	}
}

func (s *Service) broadcast() {
	s.mu.Lock()
	close(s.wake)
	s.wake = make(chan struct{})
	s.mu.Unlock()
}

func (s *Service) wakeup() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.wake
}

// candidates: who holds each server-level key among live works, and every live work that
// told its access (by waiting or listing) with what it holds and did. A message from before a work asked for one is
// not for it.
func (s *Service) candidates(r rec) (map[string]string, []candidate) {
	holders := map[string]string{}
	views := s.views()
	s.mu.Lock()
	in := make(map[string]interest, len(s.interests))
	for k, v := range s.interests {
		in[k] = *v
	}
	s.mu.Unlock()
	var cands []candidate
	for _, v := range views {
		i, ok := in[v.ID]
		c := candidateOf(v, i)
		if !c.awaits(r) {
			continue
		}
		for _, k := range v.Named {
			if _, ok := holders[k]; !ok {
				holders[k] = v.ID
			}
		}
		if !ok || !i.hasAccess {
			continue
		}
		if s.o.Flows != nil {
			c.flows = s.o.Flows(v.ID)
			if len(c.flows) > maxFlows {
				c.flows = c.flows[len(c.flows)-maxFlows:]
			}
		}
		cands = append(cands, c)
	}
	return holders, cands
}

func candidateOf(v work.View, i interest) candidate {
	c := candidate{work: v.ID, access: i.access, expects: i.expects, typed: i.typed, started: i.started, given: i.given, began: time.Unix(v.Started, 0)}
	for _, l := range v.Leases {
		c.apps = append(c.apps, l.Apps...)
	}
	return c
}

// self is the work as a candidate with the access its caller has now.
func (s *Service) self(wk string, acc Access) candidate {
	var i interest
	s.mu.Lock()
	if x, ok := s.interests[wk]; ok {
		i = *x
	}
	s.mu.Unlock()
	v := work.View{ID: wk}
	for _, x := range s.views() {
		if x.ID == wk {
			v = x
		}
	}
	c := candidateOf(v, i)
	c.access = acc
	return c
}

func (s *Service) touch(wk string, f func(i *interest)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i, ok := s.interests[wk]
	if !ok {
		if len(s.interests) >= maxInterest {
			oldest := ""
			for k, v := range s.interests {
				if oldest == "" || v.touched.Before(s.interests[oldest].touched) || v.touched.Equal(s.interests[oldest].touched) && k < oldest {
					oldest = k
				}
			}
			delete(s.interests, oldest)
		}
		i = &interest{}
		s.interests[wk] = i
	}
	i.touched = s.o.Now()
	f(i)
}

func (s *Service) register(wk string, acc Access, q *Query, within time.Duration) {
	now := s.o.Now()
	s.touch(wk, func(i *interest) {
		i.access, i.hasAccess = acc, true
		if q == nil {
			return
		}
		i.expects = append(i.expects, expect{q: *q, at: now, until: now.Add(within)})
		i.expects = slices.DeleteFunc(i.expects, func(e expect) bool { return e.until.Before(now.Add(-Visible)) })
		if len(i.expects) > maxExpects {
			i.expects = i.expects[len(i.expects)-maxExpects:]
		}
	})
}

// Started notes the message a work was started for, as channel:ref, so a code in it is the work's to take.
func (s *Service) Started(wk, ref string) {
	if ref != "" {
		s.touch(wk, func(i *interest) { i.started = ref })
	}
}

// Typed notes a phone number or an email address the work in ctx typed on a device, so a
// code later sent there can be matched to it. Anything else typed is ignored.
func (s *Service) Typed(ctx context.Context, text string) {
	w, ok := work.From(ctx)
	if !ok {
		return
	}
	v := address(text)
	if v == "" {
		return
	}
	now := s.o.Now()
	s.learn(ctx, w.ID, func(k *known) {
		k.typed = append(k.typed, typed{value: v, at: now})
		k.typed = k.typed[max(0, len(k.typed)-maxTyped):]
	})
	s.adopt(ctx, w.ID)
}

func address(text string) string {
	text = strings.TrimSpace(text)
	if len(text) > maxAddress || text == "" || strings.ContainsAny(text, " \t\n") && !phoneish(text) {
		return ""
	}
	if at := strings.IndexByte(text, '@'); at > 0 && at < len(text)-1 && strings.Count(text, "@") == 1 {
		if low := strings.ToLower(text); len(low) <= maxAddress {
			return low
		}
		return ""
	}
	if phoneish(text) {
		if d := digits(text); len(d) >= 7 && len(d) <= 15 {
			return d
		}
	}
	return ""
}

func phoneish(s string) bool {
	return strings.Trim(s, "+-() 0123456789") == ""
}

// Expect registers what the work waits for, so a signal that arrives matching it scores
// higher; scripts call it before the step that sends the code.
func (s *Service) Expect(wk string, acc Access, q Query, within time.Duration) error {
	if !q.Valid() || !validWork(wk) {
		return ErrInvalid
	}
	if !acc.Any() {
		return ErrDenied
	}
	s.register(wk, acc, &q, min(max(within, 0), MaxWait)+Visible)
	return nil
}

func validWork(wk string) bool { return wk != "" && len(wk) <= 80 }

// Wait claims the newest signal for the work matching q, waiting up to timeout for one.
// The claim is once: the value is handed to this work and to nobody else. While it waits
// for mail the mailboxes it may read are checked every PollEvery.
func (s *Service) Wait(ctx context.Context, wk string, acc Access, q Query, timeout time.Duration) (Signal, error) {
	if !q.Valid() || !validWork(wk) {
		return Signal{}, ErrInvalid
	}
	if !acc.Any() {
		return Signal{}, ErrDenied
	}
	timeout = min(max(timeout, 0), MaxWait)
	s.register(wk, acc, &q, timeout)
	s.adopt(ctx, wk)
	deadline, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if acc.Mail && (q.Channel == "" || q.Channel == ChannelMail) && s.o.Poll != nil && timeout > 0 {
		go s.poll(deadline, acc.Mailboxes)
	}
	for {
		ch := s.wakeup()
		s.rescore(ctx)
		if sig, ok := s.claim(ctx, wk, acc, q); ok {
			return sig, nil
		}
		if s.stopped(wk, q) {
			return Signal{}, ErrStopped
		}
		select {
		case <-ch:
		case <-ctx.Done():
			return Signal{}, ctx.Err()
		case <-deadline.Done():
			s.rescore(ctx)
			if sig, ok := s.claim(ctx, wk, acc, q); ok {
				return sig, nil
			}
			return Signal{}, ErrTimeout
		}
	}
}

func (s *Service) poll(ctx context.Context, mailboxes []string) {
	defer func() { _ = recover() }()
	t := time.NewTicker(s.o.PollEvery)
	defer t.Stop()
	for {
		s.o.Poll(ctx, mailboxes)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// rescore routes the visible signals nobody got yet again, with what works hold and wait
// for now.
func (s *Service) rescore(ctx context.Context) {
	rows, err := s.q.SignalsUnassigned(ctx, db.SignalsUnassignedParams{Since: s.o.Now().Add(-Visible).Unix(), Lim: maxScan})
	if err != nil {
		return
	}
	for _, r := range rows {
		s.assign(ctx, r.ID, recOf(r), r.Code)
	}
}

func (s *Service) appsOf(wk string) []string {
	var out []string
	for _, v := range s.views() {
		if v.ID != wk {
			continue
		}
		for _, l := range v.Leases {
			out = append(out, l.Apps...)
		}
	}
	return out
}

func (s *Service) claim(ctx context.Context, wk string, acc Access, q Query) (Signal, bool) {
	now := s.o.Now()
	rows, err := s.q.SignalsSince(ctx, db.SignalsSinceParams{Since: now.Add(-Visible).Unix(), Lim: maxScan})
	if err != nil {
		return Signal{}, false
	}
	c, told := s.self(wk, acc), s.told()
	for _, r := range rows {
		rc := recOf(r)
		rc.told = told
		if r.Work != wk || r.ConsumedBy != "" || !q.matches(rc) || !eligible(c, rc) || !c.awaits(rc) {
			continue
		}
		n, err := s.q.SignalClaim(ctx, db.SignalClaimParams{Work: wk, Chat: chatref.Chat(ctx), At: now.Unix(), ID: r.ID})
		if err != nil || n == 0 {
			continue
		}
		s.record(ctx, wk, map[string]any{"event": "claimed", "id": r.ID})
		s.o.Log.Info("signal claimed", "id", r.ID, "work", wk)
		r.ConsumedBy = wk
		return view(r, now), true
	}
	return Signal{}, false
}

// List shows the visible signals routed to the work, newest first; only those it claimed carry the code.
func (s *Service) List(ctx context.Context, wk string, acc Access) ([]Signal, error) {
	if !validWork(wk) {
		return nil, ErrInvalid
	}
	if !acc.Any() {
		return nil, ErrDenied
	}
	s.register(wk, acc, nil, 0)
	s.adopt(ctx, wk)
	s.rescore(ctx)
	now := s.o.Now()
	rows, err := s.q.SignalsSince(ctx, db.SignalsSinceParams{Since: now.Add(-Visible).Unix(), Lim: maxScan})
	if err != nil {
		return nil, err
	}
	c, told := s.self(wk, acc), s.told()
	out := []Signal{}
	for _, r := range rows {
		if len(out) == MaxList {
			break
		}
		rc := recOf(r)
		rc.told = told
		if r.Work == wk && eligible(c, rc) && (r.ConsumedBy != "" || c.awaits(rc)) {
			out = append(out, view(r, now))
		}
	}
	return out, nil
}

// Sweep drops what is known about works that ended, and stored signals older than Keep.
func (s *Service) Sweep(ctx context.Context) {
	now := s.o.Now()
	_ = s.q.SignalsPrune(ctx, now.Add(-Keep).Unix())
	live := map[string]bool{}
	for _, v := range s.views() {
		live[v.ID] = true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, v := range s.known {
		if now.Sub(v.touched) > Keep {
			delete(s.known, k)
		}
	}
	for k, v := range s.interests {
		if !live[k] && now.Sub(v.touched) > Visible {
			delete(s.interests, k)
		}
	}
}

func (s *Service) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		s.Sweep(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func recOf(r db.Signal) rec {
	out := rec{ref: r.Ref, kind: r.Kind, channel: r.Channel, at: time.Unix(r.At, 0), sender: r.Sender, mailbox: r.Mailbox, line: r.Line, app: r.App, hasCode: r.Code != "", hasLink: r.LinkUrl != ""}
	_ = json.Unmarshal([]byte(r.Addresses), &out.addresses)
	_ = json.Unmarshal([]byte(r.Hosts), &out.hosts)
	if r.Channel == ChannelSMS {
		out.number = strings.TrimPrefix(r.Recipient, "line:")
	}
	return out
}

func view(r db.Signal, now time.Time) Signal {
	claimed := r.ConsumedBy != "" && r.ConsumedBy == r.Work
	v := Signal{
		ID: r.ID, Kind: r.Kind, Channel: r.Channel, At: r.At, From: r.Sender, To: r.Recipient, App: r.App,
		Excerpt: r.Excerpt, Lure: r.Lure == 1, ExpiresIn: int(max(0, r.At+int64(Visible/time.Second)-now.Unix())), Claimed: claimed,
	}
	if r.Code != "" {
		if claimed {
			v.Code = r.Code
		} else {
			v.CodeLength = len(strings.ReplaceAll(r.Code, " ", ""))
		}
	}
	if r.LinkUrl != "" {
		v.Link = &Link{Site: msgscan.Site(r.LinkHost), Kind: r.LinkKind}
	}
	if r.Work != "" {
		m := &Match{Work: r.Work, Score: r.Score, Why: []string{}}
		_ = json.Unmarshal([]byte(r.Why), &m.Why)
		v.Match = m
	}
	return v
}

// excerpt is the start of the message with the code and links taken out.
func excerpt(text, code string) string {
	text = textcap.Line(text, 2000)
	if code == "" {
		code = msgscan.Suspect(text)
	}
	fields := strings.Fields(text)
	for i, f := range fields {
		if msgscan.HideLinks(f) != f {
			fields[i] = "<link>"
		}
	}
	text = strings.Join(fields, " ")
	if code != "" {
		text = msgscan.Cut(text, code, "<code "+strconv.Itoa(len(strings.ReplaceAll(code, " ", "")))+">")
	}
	return textcap.Line(text, maxExcerpt)
}

func jsonOf(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}
