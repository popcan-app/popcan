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

// claim is a device that wants to answer a ringing call.
type claim struct {
	conn  *deviceConn
	req   int64
	end   string
	sound *sounding
	sdp   string
	reply chan error
	// captions is who writes the captions, a device or nobody named.
	captions wire.CaptionPlace
}

// holder is who has a call; the zero holder is nobody.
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
	status string
	by     string
	reason wire.EndReason
	// missedAs tells in the history whether a caller hung up or rang until the end. Devices know "missed" only.
	missedAs                        wire.EndReason
	holder                          holder
	notice                          wire.Notice
	started, answered, until, ended time.Time
	// answers is when a wait answers the call if nobody else does.
	answers   time.Time
	soundings int
	closing   bool

	claims      chan claim
	declined    chan struct{}
	declineOnce sync.Once
	sounded     chan struct{}
	soundedOnce sync.Once
	over        chan struct{}
	overOnce    sync.Once
	turn        chan struct{}

	held, muted, recording atomic.Bool
	// waiting is a recording that starts once the notice was played, unheard keeps a model from the call until then.
	waiting, unheard atomic.Bool
	// captioned says that the other side may be written down, asked that this was decided, elsewhere that the device with the
	// call wants to do it itself.
	captioned, asked, elsewhere atomic.Bool
	spokeEarly                  atomic.Int64
	phrase                      said
	hangup                      chan struct{}
	hangOnce                    sync.Once
	why                         wire.EndReason
	dtmf                        chan rune
	said                        said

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

// EndAll hangs up and waits until every call is in the log.
func (s *Service) EndAll(ctx context.Context) error {
	for {
		s.hangupAll()
		s.mu.Lock()
		var c *liveCall
		for _, c = range s.live {
			break
		}
		s.mu.Unlock()
		if c == nil {
			return nil
		}
		select {
		case <-c.over:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// Forget signs off the lines that are gone and drops what is remembered of calls and lines.
func (s *Service) Forget(ctx context.Context) {
	s.Apply(ctx)
	if f, ok := s.phone.(interface{ Forget() }); ok {
		f.Forget()
	}
	s.mu.Lock()
	s.past = nil
	s.mu.Unlock()
	s.broadcast()
}

// extension says that a line has no full number, so its account is an extension of a SIP server: numbers and names on it
// are the server's own and stay as they are.
func extension(line string) bool { return !strings.HasPrefix(line, "+") }

func nameOf(names map[string]string, peer string) (string, bool) {
	if n, ok := names[peer]; ok {
		return n, true
	}
	n, ok := names[telephony.Normalize(peer)]
	return n, ok
}

func samePeer(a, b string) bool {
	n := telephony.Normalize(a)
	return a == b || n != "" && n == telephony.Normalize(b)
}

func peerOf(p voice.Party, line string) string {
	if p.Anonymous {
		return ""
	}
	if extension(line) {
		return p.Number
	}
	n := strings.TrimPrefix(telephony.Normalize(p.Number), "+")
	if n == "" || strings.IndexFunc(n, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
		return ""
	}
	return telephony.Normalize(p.Number)
}

// anonymous is the other number in the call history when a caller hides it.
const anonymous = "anonymous"

func (s *Service) logCall(ctx context.Context, id, line, peer, dir, status, by, blocked string) {
	s.logWaited(ctx, "", id, line, peer, dir, status, by, blocked)
}

func (s *Service) logWaited(ctx context.Context, wait, id, line, peer, dir, status, by, blocked string) {
	if peer == "" {
		peer = anonymous
	}
	if err := s.st.Q.CallLogInsert(ctx, db.CallLogInsertParams{ID: id, LineID: line, Peer: peer, Direction: dir, Status: status, At: s.now().Unix(), HandledBy: by, BlockedReason: blocked, Wait: wait}); err != nil {
		s.log.Warn("call log failed", "call", id)
	}
}

func (s *Service) missed(ctx context.Context, c *liveCall, as wire.EndReason) {
	s.mu.Lock()
	c.missedAs = as
	s.mu.Unlock()
	s.finish(ctx, c, "missed", wire.EndMissed)
}

func (s *Service) finish(ctx context.Context, c *liveCall, status string, why wire.EndReason) {
	s.mu.Lock()
	c.closing = true
	answered, by, missedAs := c.answered, c.by, c.missedAs
	s.mu.Unlock()
	var dur int64
	if !answered.IsZero() {
		dur = int64(s.now().Sub(answered) / time.Second)
	}
	why = fitReason(why, c.dir, !answered.IsZero())
	s.keepNotice(ctx, c)
	kept := why
	if why == wire.EndMissed && missedAs != "" {
		kept = missedAs
	}
	if err := s.st.Q.CallLogFinish(ctx, db.CallLogFinishParams{Status: status, Duration: max(dur, 0), HandledBy: by, Reason: string(kept), ID: c.id}); err != nil {
		s.log.Warn("call log failed", "call", c.id)
	}
	s.update(c, func() { c.status, c.reason, c.ended = "ended", shownReason(why), s.now() })
	if c.dir == "in" && c.wait == "" && (status == "missed" && kept != wire.EndDeclined || status == "voicemail") {
		name, _ := nameOf(s.names(ctx), c.peer)
		s.notify(ctx, Notice{Kind: status, Call: c.id, Line: c.line, Peer: c.peer, Name: name})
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
	for _, p := range []string{peer, telephony.Normalize(peer)} {
		if n, err := s.st.Q.TelIsBlocked(ctx, p); err == nil && n > 0 {
			return true
		}
	}
	return false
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
	if s.atBox(ctx, tr.AccountID) != nil {
		from = boxPeer(from, line)
	}
	peer := peerOf(from, line.Number)
	id := ids.New("tc_")
	name, contact := nameOf(s.names(ctx), peer)
	w, waited := s.waitOf(line.ID, peer, contact)
	switch {
	case s.isBlocked(ctx, peer):
		_ = o.Reject(ctx, voice.RejectDecline)
		s.logCall(ctx, id, line.ID, peer, "in", "blocked", "", "blocked")
		s.log.Info("call blocked", "call", id, "reason", "blocked")
		return
	case s.on(ctx, KeyBlockSpam) && (peer == "" && !waited || from.Verified == voice.Failed):
		_ = o.Reject(ctx, voice.RejectDecline)
		s.logWaited(ctx, w.ID, id, line.ID, peer, "in", "blocked", "", "spam")
		s.log.Info("call blocked", "call", id, "reason", "spam")
		return
	case line.Enabled != 1:
		_ = o.Reject(ctx, voice.RejectUnavailable)
		s.logWaited(ctx, w.ID, id, line.ID, peer, "in", "missed", "", "")
		return
	}
	c := s.newCall(line.ID, peer, "in", "ringing")
	c.id, c.name, c.wait = id, name, w.ID
	if !s.add(c) {
		_ = o.Reject(ctx, voice.RejectBusy)
		s.logWaited(ctx, w.ID, id, line.ID, peer, "in", "missed", "", "")
		return
	}
	s.logWaited(ctx, w.ID, id, line.ID, peer, "in", "ringing", "", "")
	defer s.remove(c)
	answers := waited && w.Mode != wire.WaitNumber && s.mayAnswerWaited(ctx, c)
	if waited {
		s.came(ctx, w, c, w.Mode == wire.WaitNumber)
	}
	if answers && w.Mode == wire.WaitVoice {
		s.answerWaited(ctx, c, o)
		return
	}
	_ = o.Ring(ctx)
	s.rings(ctx, Notice{Kind: string(wire.Ringing), Call: id, Line: line.ID, Peer: peer, Name: name})
	ringOver := sync.OnceFunc(func() { s.ringOver(context.WithoutCancel(ctx), id) })
	defer ringOver()

	ring := wire.RingTime
	if d := time.Duration(s.ringFor.Load()); d > 0 {
		ring = d
	}
	if answers {
		ring = min(ring, s.waitRing)
		s.update(c, func() { c.answers = s.now().Add(ring) })
	}
	ringCtx, cancelRing := context.WithTimeout(ctx, ring)
	defer cancelRing()
	voicemail := !waited && s.route(ctx, line.ID).Voicemail

	var who claim
	var joining voice.PanelLeg
	joined := false
	drop := func() {
		if joining == nil || joined {
			return
		}
		_ = joining.Hangup(context.WithoutCancel(ctx))
		who.conn.fail(who.req, wire.CodeGone)
		s.soundDone(who.conn.key, who.sound)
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
			superseded, late = who.sound.cancel, who.sound.late
		}
		again := func() {
			_ = joining.Hangup(context.WithoutCancel(ctx))
			who.conn.fail(who.req, wire.CodeSound)
			s.soundDone(who.conn.key, who.sound)
			joining, who = nil, claim{}
			s.update(c, func() { c.status, c.holder = "ringing", holder{} })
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
			ans, leg, err := s.soft.Accept(ctx, cl.sdp, voice.PCMU, s.reachFrom(ctx, cl.conn.host))
			if err != nil {
				cl.reply <- ErrDial
				continue
			}
			joining, who = leg, cl
			cl.conn.send(wire.Sound{Req: cl.req, Call: c.id, SDP: ans})
			c.elsewhere.Store(cl.captions == wire.CaptionsDevice)
			s.update(c, func() { c.status, c.holder = "connecting", cl.conn.holder() })
			cl.reply <- nil
		case <-c.declined:
			drop()
			ringOver()
			if voicemail {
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
			s.missed(ctx, c, wire.EndCancelled)
			return
		case <-over:
			if ctx.Err() != nil {
				_ = o.Reject(context.WithoutCancel(ctx), voice.RejectUnavailable)
				s.finish(context.WithoutCancel(ctx), c, "missed", wire.EndMissed)
				return
			}
			ringOver()
			if answers {
				s.answerWaited(ctx, c, o)
				return
			}
			if voicemail {
				s.voicemail(ctx, c, o, wire.EndMissed)
				return
			}
			_ = o.Reject(ctx, voice.RejectUnavailable)
			s.missed(ctx, c, wire.EndUnanswered)
			return
		}
	}
	ringOver()
	s.answeredBy(c, who)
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
		c.status, c.by, c.answered = "active", "panel", s.now()
	})
	if isDone(c.declined) {
		c.end()
	}
	s.bridge(ctx, c, far, near)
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
	case errors.Is(err, voice.ErrCertificate):
		return endCertificate
	case errors.Is(err, voice.ErrInsecure), errors.Is(err, voice.ErrCodec):
		return endEncryption
	case errors.Is(err, voice.ErrAuth):
		return endForbidden
	case errors.Is(err, voice.ErrNotFound):
		return endNotFound
	case errors.Is(err, voice.ErrUnreachable):
		return endUnreachable
	}
	return wire.EndFailed
}

// These reasons are for the call history alone; devices see such a call as failed, since their contract has no word for it.
const (
	endCertificate wire.EndReason = "certificate"
	endEncryption  wire.EndReason = "encryption"
	endForbidden   wire.EndReason = "forbidden"
	endNotFound    wire.EndReason = "notfound"
	endUnreachable wire.EndReason = "unreachable"
)

func shownReason(why wire.EndReason) wire.EndReason {
	if slices.Contains(wire.EndReasons(), why) {
		return why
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
	frames, told := s.greeting(ctx, codec)
	rctx, cancel := context.WithTimeout(ctx, MaxVoicemail+5*time.Second+time.Duration(len(frames))*voice.FrameDuration)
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
		if !recording.Swap(true) && told {
			s.update(c, func() { c.notice = wire.NoticePlayed })
		}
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
