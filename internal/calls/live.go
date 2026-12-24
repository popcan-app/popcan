package calls

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	wire "github.com/popcan-app/contracts/calls"

	"github.com/popcan-app/popcan/internal/audio"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/telephony"
	"github.com/popcan-app/popcan/internal/voice"
)

type LiveCall struct {
	ID        string `json:"id"`
	Line      string `json:"line"`
	Peer      string `json:"peer"`
	Name      string `json:"name,omitempty"`
	Direction string `json:"direction" enum:"in,out"`
	Status    string `json:"status" enum:"ringing,connecting,active,held,ended"`
	Started   int64  `json:"started"`
	Answered  int64  `json:"answered,omitempty"`
	Mine      bool   `json:"mine"`
	By        string `json:"by,omitempty"`
}

// claim is a panel or a device that wants to answer a ringing call.
type claim struct {
	panel *Panel
	conn  *deviceConn
	req   int64
	end   string
	sound *sounding
	sdp   string
	reply chan error
}

func (cl claim) host() string {
	if cl.conn != nil {
		return cl.conn.host
	}
	return cl.panel.host
}

func (cl claim) failed(call string, code wire.ErrorCode) {
	if cl.conn != nil {
		cl.conn.fail(cl.req, code)
		return
	}
	cl.panel.send(PanelOut{Type: "error", Call: call, Code: "media"})
}

// holder is who has a call besides the older panel: the zero holder is nobody or a panel.
type holder struct {
	kind       wire.HolderKind
	device     string
	name       string
	task, site string
}

type liveCall struct {
	id, line, peer, name, dir string
	wait                      string
	key                       string

	// Guarded by Service.mu.
	status                          string
	by                              string
	reason                          wire.EndReason
	holder                          holder
	started, answered, until, ended time.Time
	panel                           *Panel
	joining                         voice.PanelLeg
	soundings                       int
	closing                         bool

	claims      chan claim
	declined    chan struct{}
	declineOnce sync.Once
	sounded     chan struct{}
	soundedOnce sync.Once
	over        chan struct{}
	overOnce    sync.Once
	turn        chan struct{}

	held, muted, recording atomic.Bool
	hangup                 chan struct{}
	hangOnce               sync.Once
	why                    wire.EndReason
	dtmf                   chan rune
	said                   said

	legMu         sync.Mutex
	near, far     voice.Leg
	ears          map[string]voice.PanelLeg
	rec           *recorder
	farMu         sync.Mutex
	nearAt, farAt atomic.Int64
}

func (s *Service) newCall(line, peer, dir, status string) *liveCall {
	return &liveCall{
		id: ids.New("tc_"), line: line, peer: peer, dir: dir, status: status, started: s.now(),
		claims: make(chan claim), declined: make(chan struct{}), sounded: make(chan struct{}), over: make(chan struct{}),
		turn: make(chan struct{}, 1), hangup: make(chan struct{}), dtmf: make(chan rune, 2*wire.MaxKeys), ears: map[string]voice.PanelLeg{},
	}
}

func (c *liveCall) end() { c.endAs(wire.EndHangup) }

func (c *liveCall) endAs(why wire.EndReason) {
	c.hangOnce.Do(func() {
		c.why = why
		close(c.hangup)
	})
}

func (c *liveCall) decline() { c.declineOnce.Do(func() { close(c.declined) }) }

func (c *liveCall) isOver() bool { return c.closing || c.status == "ended" }

// add lists a call unless the lines already carry as many as they may.
func (s *Service) add(c *liveCall) bool {
	s.mu.Lock()
	n := 0
	for _, o := range s.live {
		if !o.isOver() {
			n++
		}
	}
	ok := n < wire.MaxCalls
	if ok {
		s.live[c.id] = c
	}
	s.mu.Unlock()
	if ok {
		s.broadcast()
	}
	return ok
}

// remove takes a call off the list of live ones and shows it as ended for a while, unless it was dropped before.
func (s *Service) remove(c *liveCall) {
	s.mu.Lock()
	if s.live[c.id] == c {
		delete(s.live, c.id)
		if c.ended.IsZero() {
			c.ended, c.reason = s.now(), wire.EndFailed
		}
		c.status, c.closing = "ended", true
		s.past = append(s.past, c)
		if n := len(s.past) - wire.MaxListed; n > 0 {
			s.past = slices.Delete(s.past, 0, n)
		}
		time.AfterFunc(s.endedKeep, func() { s.forget(c) })
	}
	s.mu.Unlock()
	c.overOnce.Do(func() { close(c.over) })
	s.broadcast()
}

func (s *Service) forget(c *liveCall) {
	s.mu.Lock()
	s.past = slices.DeleteFunc(s.past, func(o *liveCall) bool { return o == c })
	s.mu.Unlock()
	s.broadcast()
}

func (s *Service) update(c *liveCall, f func()) {
	s.mu.Lock()
	f()
	s.mu.Unlock()
	s.broadcast()
}

func (s *Service) Live(p *Panel) []LiveCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]LiveCall, 0, len(s.live))
	for _, c := range s.live {
		if c.isOver() {
			continue
		}
		l := LiveCall{ID: c.id, Line: c.line, Peer: c.peer, Name: c.name, Direction: c.dir, Status: c.status, Started: c.started.Unix(), Mine: p != nil && c.panel == p, By: c.by}
		if c.wait != "" {
			l.Peer, l.Name = "", ""
		}
		if c.status == string(wire.Reconnecting) {
			l.Status = "active"
		}
		if l.Status == "active" && c.held.Load() {
			l.Status = "held"
		}
		if !c.answered.IsZero() {
			l.Answered = c.answered.Unix()
		}
		out = append(out, l)
	}
	sortLive(out)
	return out
}

func (s *Service) find(id string) *liveCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.live[id]
}

func (s *Service) hangupAll() {
	s.mu.Lock()
	cs := make([]*liveCall, 0, len(s.live))
	for _, c := range s.live {
		cs = append(cs, c)
	}
	s.mu.Unlock()
	for _, c := range cs {
		c.endAs(wire.EndFailed)
	}
}

func peerOf(p voice.Party) string {
	if p.Anonymous {
		return ""
	}
	n := strings.TrimPrefix(telephony.Normalize(p.Number), "+")
	if n == "" || strings.IndexFunc(n, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
		return ""
	}
	return telephony.Normalize(p.Number)
}

func (s *Service) logCall(ctx context.Context, id, line, peer, dir, status, by, blocked string) {
	if peer == "" {
		peer = "anonymous"
	}
	if err := s.st.Q.CallLogInsert(ctx, db.CallLogInsertParams{ID: id, LineID: line, Peer: peer, Direction: dir, Status: status, At: s.now().Unix(), HandledBy: by, BlockedReason: blocked}); err != nil {
		s.log.Warn("call log failed", "call", id)
	}
}

func (s *Service) finish(ctx context.Context, c *liveCall, status string, why wire.EndReason) {
	s.mu.Lock()
	c.closing = true
	answered, by := c.answered, c.by
	s.mu.Unlock()
	var dur int64
	if !answered.IsZero() {
		dur = int64(s.now().Sub(answered) / time.Second)
	}
	why = fitReason(why, c.dir, !answered.IsZero())
	if err := s.st.Q.CallLogFinish(ctx, db.CallLogFinishParams{Status: status, Duration: max(dur, 0), HandledBy: by, Reason: string(why), ID: c.id}); err != nil {
		s.log.Warn("call log failed", "call", c.id)
	}
	s.update(c, func() { c.status, c.reason, c.ended = "ended", why, s.now() })
	if c.dir == "in" && (status == "missed" || status == "voicemail") {
		s.notify(ctx, Notice{Kind: status, Call: c.id, Line: c.line})
	}
}

// fitReason keeps a reason that a call of this kind can end with and finds the nearest one otherwise.
func fitReason(why wire.EndReason, dir string, answered bool) wire.EndReason {
	switch why {
	case wire.EndHangup, wire.EndRemote, wire.EndSilent:
		if answered {
			return why
		}
		if dir == "in" {
			return wire.EndMissed
		}
		return wire.EndCancelled
	case wire.EndCancelled, wire.EndBusy, wire.EndRejected, wire.EndUnanswered:
		if answered {
			return wire.EndHangup
		}
	case "":
		return wire.EndFailed
	}
	return why
}

func (s *Service) isBlocked(ctx context.Context, peer string) bool {
	if peer == "" {
		return false
	}
	n, err := s.st.Q.TelIsBlocked(ctx, peer)
	return err == nil && n > 0
}

func (s *Service) recovered(what, call string) {
	if r := recover(); r != nil {
		s.log.Error(what, "call", call)
	}
}

func (s *Service) handleOffer(ctx context.Context, o voice.Offer) {
	defer func() {
		if r := recover(); r != nil {
			s.log.Error("incoming call handler crashed")
			_ = o.Reject(context.WithoutCancel(ctx), voice.RejectUnavailable)
		}
	}()
	tr, err := s.st.Q.CallTrunkGet(ctx, o.Account())
	if err != nil || !tr.LineID.Valid {
		_ = o.Reject(ctx, voice.RejectUnavailable)
		return
	}
	line, err := s.st.Q.TelLineGet(ctx, tr.LineID.String)
	if err != nil {
		_ = o.Reject(ctx, voice.RejectUnavailable)
		return
	}
	from := o.From()
	peer := peerOf(from)
	id := ids.New("tc_")
	switch {
	case s.isBlocked(ctx, peer):
		_ = o.Reject(ctx, voice.RejectDecline)
		s.logCall(ctx, id, line.ID, peer, "in", "blocked", "", "blocked")
		s.log.Info("call blocked", "call", id, "reason", "blocked")
		return
	case s.on(ctx, KeyBlockSpam) && (peer == "" || from.Verified == voice.Failed):
		_ = o.Reject(ctx, voice.RejectDecline)
		s.logCall(ctx, id, line.ID, peer, "in", "blocked", "", "spam")
		s.log.Info("call blocked", "call", id, "reason", "spam")
		return
	case line.Enabled != 1:
		_ = o.Reject(ctx, voice.RejectUnavailable)
		s.logCall(ctx, id, line.ID, peer, "in", "missed", "", "")
		return
	}
	c := s.newCall(line.ID, peer, "in", "ringing")
	c.id, c.name = id, s.names(ctx)[peer]
	if !s.add(c) {
		_ = o.Reject(ctx, voice.RejectBusy)
		s.logCall(ctx, id, line.ID, peer, "in", "missed", "", "")
		return
	}
	s.logCall(ctx, id, line.ID, peer, "in", "ringing", "", "")
	defer s.remove(c)
	_ = o.Ring(ctx)

	ring := wire.RingTime
	if d := time.Duration(s.ringFor.Load()); d > 0 {
		ring = d
	}
	ringCtx, cancelRing := context.WithTimeout(ctx, ring)
	defer cancelRing()
	route := s.route(ctx, line.ID)

	var who claim
	var joining voice.PanelLeg
	joined := false
	drop := func() {
		if joining == nil || joined {
			return
		}
		_ = joining.Hangup(context.WithoutCancel(ctx))
		if who.conn != nil {
			who.conn.fail(who.req, wire.CodeGone)
			s.soundDone(who.conn.key, who.sound)
		}
		joining = nil
	}
	defer drop()
wait:
	for {
		var ready, lost, superseded <-chan struct{}
		var late <-chan time.Time
		over := ringCtx.Done()
		if joining != nil {
			ready, lost, over = joining.Ready(), joining.Done(), ctx.Done()
			if who.sound != nil {
				superseded, late = who.sound.cancel, who.sound.late
			}
		}
		again := func() {
			_ = joining.Hangup(context.WithoutCancel(ctx))
			who.failed(c.id, wire.CodeSound)
			if who.conn != nil {
				s.soundDone(who.conn.key, who.sound)
			}
			joining, who = nil, claim{}
			s.update(c, func() { c.status, c.panel, c.joining, c.holder = "ringing", nil, nil, holder{} })
			c.muted.Store(false)
		}
		select {
		case <-ready:
			if isDone(lost) || isDone(superseded) {
				again()
				continue
			}
			joined = true
			break wait
		case <-lost:
			again()
		case <-superseded:
			again()
		case <-late:
			again()
		case cl := <-c.claims:
			if joining != nil {
				cl.reply <- ErrBusy
				continue
			}
			ans, leg, err := s.soft.Accept(ctx, cl.sdp, voice.PCMU, s.reachFrom(ctx, cl.host()))
			if err != nil {
				cl.reply <- ErrDial
				continue
			}
			if !s.join(c, cl, leg) {
				_ = leg.Hangup(ctx)
				cl.reply <- ErrDial
				continue
			}
			joining, who = leg, cl
			if cl.conn != nil {
				cl.conn.send(wire.Sound{Req: cl.req, Call: c.id, SDP: ans})
			} else {
				cl.panel.sendAnswer(c.id, ans)
			}
			s.broadcast()
			cl.reply <- nil
		case <-c.declined:
			drop()
			if route.Voicemail && s.on(ctx, KeyVoicemail) {
				s.voicemail(ctx, c, o, wire.EndDeclined)
				return
			}
			_ = o.Reject(ctx, voice.RejectBusy)
			s.finish(ctx, c, "missed", wire.EndDeclined)
			return
		case <-c.hangup:
			_ = o.Reject(ctx, voice.RejectBusy)
			why := wire.EndMissed
			if c.why == wire.EndHangup {
				why = wire.EndDeclined
			}
			s.finish(ctx, c, "missed", why)
			return
		case <-o.Gone():
			s.finish(ctx, c, "missed", wire.EndMissed)
			return
		case <-over:
			if ctx.Err() != nil {
				_ = o.Reject(context.WithoutCancel(ctx), voice.RejectUnavailable)
				s.finish(context.WithoutCancel(ctx), c, "missed", wire.EndMissed)
				return
			}
			if route.Voicemail && s.on(ctx, KeyVoicemail) {
				s.voicemail(ctx, c, o, wire.EndMissed)
				return
			}
			_ = o.Reject(ctx, voice.RejectUnavailable)
			s.finish(ctx, c, "missed", wire.EndMissed)
			return
		}
	}
	if who.conn != nil {
		s.answeredBy(c, who)
	}
	near := joining
	defer func() { _ = near.Hangup(context.WithoutCancel(ctx)) }()
	cancelRing()
	far, err := o.Answer(ctx)
	if err != nil {
		_ = near.Hangup(ctx)
		s.finish(ctx, c, "missed", wire.EndMissed)
		return
	}
	defer func() { _ = far.Hangup(context.WithoutCancel(ctx)) }()
	s.update(c, func() {
		c.status, c.by, c.answered, c.joining = "active", "panel", s.now(), nil
	})
	if isDone(c.declined) {
		c.end()
	}
	s.bridge(ctx, c, far, near)
}

// join gives a ringing call to the one whose sound is being set up, unless it is gone.
func (s *Service) join(c *liveCall, cl claim, leg voice.PanelLeg) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cl.conn != nil {
		c.status, c.holder, c.joining = "connecting", cl.conn.holder(), leg
		return true
	}
	_, here := s.panels[cl.panel]
	if here {
		c.status, c.panel, c.joining = "connecting", cl.panel, leg
	}
	return here
}

func atoiDefault(s string, d int) int {
	n := 0
	if s == "" || len(s) > 6 {
		return d
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return d
		}
		n = n*10 + int(r-'0')
	}
	return n
}

func (s *Service) Claim(ctx context.Context, p *Panel, id, sdp string) error {
	c := s.find(id)
	if c == nil || c.dir != "in" {
		return ErrNotFound
	}
	return s.claim(ctx, c, claim{panel: p, sdp: sdp})
}

func (s *Service) claim(ctx context.Context, c *liveCall, cl claim) error {
	s.mu.Lock()
	status := c.status
	s.mu.Unlock()
	if status != "ringing" {
		return ErrBusy
	}
	reply := make(chan error, 1)
	cl.reply = reply
	select {
	case c.claims <- cl:
	case <-ctx.Done():
		return ctx.Err()
	case <-c.hangup:
		return ErrNotFound
	case <-c.over:
		return ErrNotFound
	case <-time.After(5 * time.Second):
		return ErrBusy
	}
	select {
	case err := <-reply:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Service) Hangup(p *Panel, id string) error {
	c := s.find(id)
	if c == nil {
		return ErrNotFound
	}
	s.mu.Lock()
	ok := c.panel == p || (c.dir == "in" && c.status == "ringing")
	s.mu.Unlock()
	if !ok {
		return ErrBusy
	}
	c.end()
	return nil
}

func (s *Service) Hold(p *Panel, id string, held bool) error {
	c := s.find(id)
	if c == nil || c.panel != p {
		return ErrNotFound
	}
	c.held.Store(held)
	s.broadcast()
	return nil
}

func (s *Service) Digit(p *Panel, id string, d rune) error {
	c := s.find(id)
	if c == nil || c.panel != p || !voice.ValidDigit(d) {
		return ErrInvalid
	}
	select {
	case c.dtmf <- d:
	default:
	}
	return nil
}

func (s *Service) lineTrunk(ctx context.Context, lineID string) (db.TelLine, db.CallTrunk, error) {
	line, err := s.st.Q.TelLineGet(ctx, lineID)
	if errors.Is(err, sql.ErrNoRows) {
		return line, db.CallTrunk{}, ErrNotFound
	}
	if err != nil {
		return line, db.CallTrunk{}, err
	}
	tr, err := s.st.Q.CallTrunkByLine(ctx, sql.NullString{String: lineID, Valid: true})
	if err != nil {
		return line, tr, ErrNoVoice
	}
	if line.Enabled != 1 {
		return line, tr, ErrPaused
	}
	return line, tr, nil
}

func (s *Service) Dial(ctx context.Context, p *Panel, lineID, to, sdp string) (string, error) {
	line, tr, err := s.lineTrunk(ctx, lineID)
	if err != nil {
		return "", err
	}
	peer := checkNumber(to, line.Number).to
	if peer == "" {
		return "", ErrInvalid
	}
	ans, near, err := s.soft.Accept(ctx, sdp, voice.PCMU, s.reach(ctx, p))
	if err != nil {
		return "", ErrDial
	}
	c := s.newCall(line.ID, peer, "out", "connecting")
	c.name, c.panel, c.by = s.names(ctx)[peer], p, "panel"
	if !s.add(c) {
		_ = near.Hangup(ctx)
		return "", ErrFull
	}
	p.sendAnswer(c.id, ans)
	s.logCall(ctx, c.id, line.ID, peer, "out", "ringing", "panel", "")
	go s.outbound(context.WithoutCancel(ctx), c, near, voice.DialRequest{Account: tr.AccountID, To: peer, From: line.Number})
	return c.id, nil
}

func (s *Service) outbound(ctx context.Context, c *liveCall, near voice.PanelLeg, req voice.DialRequest) {
	defer s.remove(c)
	defer func() {
		if r := recover(); r != nil {
			s.log.Error("outgoing call crashed", "call", c.id)
			_ = near.Hangup(ctx)
		}
	}()
	select {
	case <-near.Ready():
	case <-near.Done():
		c.panel.send(PanelOut{Type: "error", Call: c.id, Code: "media"})
		s.finish(ctx, c, "failed", wire.EndFailed)
		return
	case <-c.hangup:
		_ = near.Hangup(ctx)
		s.finish(ctx, c, "missed", wire.EndCancelled)
		return
	}
	dctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		select {
		case <-c.hangup:
		case <-near.Done():
		case <-dctx.Done():
		}
		cancel()
	}()
	far, err := s.phone.Dial(dctx, req)
	if err != nil {
		_ = near.Hangup(ctx)
		s.finish(ctx, c, dialStatus(err), dialReason(err))
		return
	}
	defer func() { _ = far.Hangup(ctx) }()
	s.update(c, func() { c.status, c.answered = "active", s.now() })
	s.bridge(ctx, c, far, near)
}

func dialReason(err error) wire.EndReason {
	switch {
	case errors.Is(err, voice.ErrBusy):
		return wire.EndBusy
	case errors.Is(err, voice.ErrDeclined):
		return wire.EndRejected
	case errors.Is(err, voice.ErrNoAnswer):
		return wire.EndUnanswered
	case errors.Is(err, context.Canceled):
		return wire.EndCancelled
	}
	return wire.EndFailed
}

func dialStatus(err error) string {
	switch {
	case errors.Is(err, voice.ErrBusy):
		return "busy"
	case errors.Is(err, voice.ErrNoAnswer), errors.Is(err, voice.ErrDeclined), errors.Is(err, context.Canceled):
		return "missed"
	}
	return "failed"
}

func (s *Service) voicemail(ctx context.Context, c *liveCall, o voice.Offer, unheard wire.EndReason) {
	far, err := o.Answer(ctx)
	if err != nil {
		s.finish(ctx, c, "missed", unheard)
		return
	}
	defer func() { _ = far.Hangup(context.WithoutCancel(ctx)) }()
	s.update(c, func() {
		c.status, c.by, c.answered, c.holder = "active", "voicemail", s.now(), holder{kind: wire.ByVoicemail}
	})
	codec := audio.Codec(far.Codec())
	rec := s.newRecorder(c.id, "voicemail", MaxVoicemail, false)
	rctx, cancel := context.WithTimeout(ctx, MaxVoicemail+5*time.Second)
	defer cancel()
	var recording atomic.Bool
	read := make(chan struct{})
	go func() {
		defer close(read)
		defer s.recovered("voicemail crashed", c.id)
		for {
			f, err := far.ReadFrame(rctx)
			if err != nil {
				return
			}
			if recording.Load() {
				rec.add(0, audio.Decode(codec, f, nil))
			}
		}
	}()
	t := time.NewTicker(voice.FrameDuration)
	defer t.Stop()
	frames := greeting(codec)
	silence := audio.Silence(codec, voice.FrameSamples)
	for i := 0; ; i++ {
		select {
		case <-t.C:
		case <-read:
		case <-far.Done():
		case <-c.hangup:
		case <-rctx.Done():
		}
		if rctx.Err() != nil || isDone(c.hangup) || isDone(read) || isDone(far.Done()) || rec.full() {
			break
		}
		if i < len(frames) {
			_ = far.WriteFrame(frames[i])
			continue
		}
		recording.Store(true)
		_ = far.WriteFrame(silence)
	}
	end := context.WithoutCancel(ctx)
	_ = far.Hangup(end)
	cancel()
	<-read
	if rec.samples() < voice.SampleRate {
		rec.discard()
		if isDone(c.hangup) {
			unheard = c.why
		}
		s.finish(end, c, "missed", unheard)
		return
	}
	s.finish(end, c, "voicemail", wire.EndVoicemail)
	s.saveMedia(end, c.id, rec)
}

func isDone(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

func greeting(c audio.Codec) [][]byte {
	var frames [][]byte
	silent := audio.Silence(c, voice.FrameSamples)
	for range 15 {
		frames = append(frames, silent)
	}
	for i := range 20 {
		frames = append(frames, audio.Encode(c, audio.Tone(1000, voice.FrameSamples, 0.3, i*voice.FrameSamples), nil))
	}
	return frames
}
