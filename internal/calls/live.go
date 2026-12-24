package calls

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"time"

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

type claim struct {
	panel *Panel
	sdp   string
	reply chan error
}

type liveCall struct {
	id, line, peer, name, dir string
	status                    string
	by                        string
	started, answered         time.Time
	panel                     *Panel
	joining                   voice.PanelLeg
	claims                    chan claim
	held                      atomic.Bool
	hangup                    chan struct{}
	hangOnce                  sync.Once
	dtmf                      chan rune
	said                      said
}

func (c *liveCall) end() { c.hangOnce.Do(func() { close(c.hangup) }) }

func (s *Service) add(c *liveCall) {
	s.mu.Lock()
	s.live[c.id] = c
	s.mu.Unlock()
	s.broadcast()
}

func (s *Service) remove(c *liveCall) {
	s.mu.Lock()
	delete(s.live, c.id)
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
		l := LiveCall{ID: c.id, Line: c.line, Peer: c.peer, Name: c.name, Direction: c.dir, Status: c.status, Started: c.started.Unix(), Mine: p != nil && c.panel == p, By: c.by}
		if c.status == "active" && c.held.Load() {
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
		c.end()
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

func (s *Service) finish(ctx context.Context, c *liveCall, status string) {
	var dur int64
	if !c.answered.IsZero() {
		dur = int64(s.now().Sub(c.answered) / time.Second)
	}
	if err := s.st.Q.CallLogFinish(ctx, db.CallLogFinishParams{Status: status, Duration: max(dur, 0), HandledBy: c.by, ID: c.id}); err != nil {
		s.log.Warn("call log failed", "call", c.id)
	}
	if c.dir == "in" && (status == "missed" || status == "voicemail") {
		s.notify(ctx, Notice{Kind: status, Call: c.id, Line: c.line})
	}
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
	if o.Account() == voice.EndpointAccount {
		s.deskCall(ctx, o)
		return
	}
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
	c := &liveCall{id: id, line: line.ID, peer: peer, name: s.names(ctx)[peer], dir: "in", status: "ringing", started: s.now(), claims: make(chan claim), hangup: make(chan struct{}), dtmf: make(chan rune, 8)}
	s.logCall(ctx, id, line.ID, peer, "in", "ringing", "", "")
	s.add(c)
	defer s.remove(c)
	_ = o.Ring(ctx)

	ring := time.Duration(atoiDefault(s.setting(ctx, KeyRingSeconds), 25)) * time.Second
	if d := time.Duration(s.ringFor.Load()); d > 0 {
		ring = d
	}
	ringCtx, cancelRing := context.WithTimeout(ctx, ring)
	defer cancelRing()
	route := s.route(ctx, line.ID)
	picked := make(chan answered, 1)
	var wg sync.WaitGroup
	for _, t := range s.targets(ctx, route) {
		wg.Go(func() {
			defer s.recovered("ringing crashed", id)
			s.ringTarget(ringCtx, tr.AccountID, line.Number, t, picked)
		})
	}
	settle := func() {
		cancelRing()
		wg.Wait()
		select {
		case a := <-picked:
			_ = a.leg.Hangup(context.WithoutCancel(ctx))
		default:
		}
	}
	defer settle()

	var near voice.Leg
	var by string
	var ownerPanel *Panel
	var joining voice.PanelLeg
	defer func() {
		if joining != nil && near == nil {
			_ = joining.Hangup(context.WithoutCancel(ctx))
		}
	}()
wait:
	for {
		var ready, lost <-chan struct{}
		over := ringCtx.Done()
		if joining != nil {
			ready, lost, over = joining.Ready(), joining.Done(), ctx.Done()
		}
		select {
		case a := <-picked:
			near, by = a.leg, a.by
			if joining != nil {
				_ = joining.Hangup(ctx)
				ownerPanel.send(PanelOut{Type: "error", Call: c.id, Code: "taken"})
				ownerPanel = nil
			}
			break wait
		case <-ready:
			if isDone(lost) {
				continue
			}
			near, by = joining, "panel"
			break wait
		case <-lost:
			ownerPanel.send(PanelOut{Type: "error", Call: c.id, Code: "media"})
			joining, ownerPanel = nil, nil
			s.update(c, func() { c.status, c.panel, c.joining = "ringing", nil, nil })
		case cl := <-c.claims:
			if joining != nil {
				cl.reply <- ErrBusy
				continue
			}
			ans, leg, err := s.soft.Accept(ctx, cl.sdp, voice.PCMU, s.reach(ctx, cl.panel))
			if err != nil {
				cl.reply <- ErrDial
				continue
			}
			if !s.join(c, cl.panel, leg) {
				_ = leg.Hangup(ctx)
				cl.reply <- ErrDial
				continue
			}
			joining, ownerPanel = leg, cl.panel
			cl.panel.sendAnswer(c.id, ans)
			cl.reply <- nil
		case <-c.hangup:
			settle()
			_ = o.Reject(ctx, voice.RejectBusy)
			s.finish(ctx, c, "missed")
			return
		case <-o.Gone():
			settle()
			s.finish(ctx, c, "missed")
			return
		case <-over:
			settle()
			if ctx.Err() != nil {
				_ = o.Reject(context.WithoutCancel(ctx), voice.RejectUnavailable)
				s.finish(context.WithoutCancel(ctx), c, "missed")
				return
			}
			if route.Voicemail && s.on(ctx, KeyVoicemail) {
				s.voicemail(ctx, c, o)
				return
			}
			_ = o.Reject(ctx, voice.RejectUnavailable)
			s.finish(ctx, c, "missed")
			return
		}
	}
	defer func() { _ = near.Hangup(context.WithoutCancel(ctx)) }()
	cancelRing()
	go settle()
	far, err := o.Answer(ctx)
	if err != nil {
		_ = near.Hangup(ctx)
		s.finish(ctx, c, "missed")
		return
	}
	defer func() { _ = far.Hangup(context.WithoutCancel(ctx)) }()
	s.update(c, func() {
		c.status, c.by, c.answered, c.panel, c.joining = "active", by, s.now(), ownerPanel, nil
	})
	s.bridge(ctx, c, far, near)
}

// join gives a ringing call to the panel whose sound is being set up, unless that panel is gone.
func (s *Service) join(c *liveCall, p *Panel, leg voice.PanelLeg) bool {
	s.mu.Lock()
	_, here := s.panels[p]
	if here {
		c.status, c.panel, c.joining = "connecting", p, leg
	}
	s.mu.Unlock()
	if here {
		s.broadcast()
	}
	return here
}

type answered struct {
	leg voice.Leg
	by  string
}

type target struct {
	kind string
	arg  string
}

func (s *Service) targets(ctx context.Context, r CallRoute) []target {
	if r.Forwarding {
		kind, arg, _ := strings.Cut(r.ForwardTo, ":")
		switch kind {
		case "user", "number":
			return []target{{kind, arg}}
		}
		return nil
	}
	users, err := s.st.Q.CallUserList(ctx)
	if err != nil {
		return nil
	}
	online := s.contacts()
	var out []target
	for _, u := range users {
		if len(online[u.Name]) > 0 {
			out = append(out, target{"user", u.Name})
		}
	}
	return out
}

func (s *Service) ringsPanel(ctx context.Context, line string) bool {
	r := s.route(ctx, line)
	return !r.Forwarding || r.ForwardTo == "panel"
}

func (s *Service) ringTarget(ctx context.Context, trunk, from string, t target, picked chan<- answered) {
	var req voice.DialRequest
	switch t.kind {
	case "user":
		req = voice.DialRequest{Account: voice.EndpointAccount, To: t.arg}
	case "number":
		req = voice.DialRequest{Account: trunk, To: t.arg, From: from}
	default:
		return
	}
	leg, err := s.phone.Dial(ctx, req)
	if err != nil {
		return
	}
	select {
	case picked <- answered{leg: leg, by: t.kind}:
	default:
		_ = leg.Hangup(context.WithoutCancel(ctx))
	}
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
	s.mu.Lock()
	status := c.status
	s.mu.Unlock()
	if status != "ringing" || !s.ringsPanel(ctx, c.line) {
		return ErrBusy
	}
	reply := make(chan error, 1)
	select {
	case c.claims <- claim{panel: p, sdp: sdp, reply: reply}:
	case <-ctx.Done():
		return ctx.Err()
	case <-c.hangup:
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
	peer := telephony.Normalize(to)
	if peer == "" || strings.ContainsAny(peer, " &.") {
		return "", ErrInvalid
	}
	line, tr, err := s.lineTrunk(ctx, lineID)
	if err != nil {
		return "", err
	}
	ans, near, err := s.soft.Accept(ctx, sdp, voice.PCMU, s.reach(ctx, p))
	if err != nil {
		return "", ErrDial
	}
	c := &liveCall{id: ids.New("tc_"), line: line.ID, peer: peer, name: s.names(ctx)[peer], dir: "out", status: "connecting", started: s.now(), panel: p, by: "panel", hangup: make(chan struct{}), dtmf: make(chan rune, 8)}
	p.sendAnswer(c.id, ans)
	s.logCall(ctx, c.id, line.ID, peer, "out", "ringing", "panel", "")
	s.add(c)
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
		s.finish(ctx, c, "failed")
		return
	case <-c.hangup:
		_ = near.Hangup(ctx)
		s.finish(ctx, c, "missed")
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
		s.finish(ctx, c, dialStatus(err))
		return
	}
	defer func() { _ = far.Hangup(ctx) }()
	s.update(c, func() { c.status, c.answered = "active", s.now() })
	s.bridge(ctx, c, far, near)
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

func (s *Service) deskCall(ctx context.Context, o voice.Offer) {
	peer := telephony.Normalize(o.To())
	lineID := s.setting(ctx, KeyOutgoing)
	if lineID == "" {
		lineID = s.onlyVoiceLine(ctx)
	}
	line, tr, err := s.lineTrunk(ctx, lineID)
	if err != nil || peer == "" || !strings.HasPrefix(peer, "+") && len(peer) < 3 {
		_ = o.Reject(ctx, voice.RejectUnavailable)
		return
	}
	c := &liveCall{id: ids.New("tc_"), line: line.ID, peer: peer, name: s.names(ctx)[peer], dir: "out", status: "connecting", started: s.now(), by: "user", hangup: make(chan struct{}), dtmf: make(chan rune, 8)}
	s.logCall(ctx, c.id, line.ID, peer, "out", "ringing", "user", "")
	s.add(c)
	defer s.remove(c)
	dctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		select {
		case <-o.Gone():
		case <-c.hangup:
		case <-dctx.Done():
		}
		cancel()
	}()
	_ = o.Ring(ctx)
	far, err := s.phone.Dial(dctx, voice.DialRequest{Account: tr.AccountID, To: peer, From: line.Number})
	if err != nil {
		_ = o.Reject(ctx, voice.RejectBusy)
		s.finish(ctx, c, dialStatus(err))
		return
	}
	defer func() { _ = far.Hangup(context.WithoutCancel(ctx)) }()
	near, err := o.Answer(ctx)
	if err != nil {
		_ = far.Hangup(ctx)
		s.finish(ctx, c, "missed")
		return
	}
	s.update(c, func() { c.status, c.answered = "active", s.now() })
	s.bridge(ctx, c, far, near)
}

func (s *Service) onlyVoiceLine(ctx context.Context) string {
	trunks, err := s.st.Q.CallTrunkList(ctx)
	if err != nil {
		return ""
	}
	var lines []string
	for _, t := range trunks {
		if t.LineID.Valid {
			lines = append(lines, t.LineID.String)
		}
	}
	if len(lines) == 1 {
		return lines[0]
	}
	return ""
}

func (s *Service) bridge(ctx context.Context, c *liveCall, far, near voice.Leg) {
	end := context.WithoutCancel(ctx)
	defer func() {
		_ = far.Hangup(end)
		_ = near.Hangup(end)
	}()
	var rec *recorder
	if s.on(ctx, KeyRecord) {
		rec = s.newRecorder(c.id, "recording", MaxRecording, s.transcribing(ctx))
	}
	done := make(chan struct{})
	var once sync.Once
	stop := func() { once.Do(func() { close(done) }) }
	var heard chan []int16
	if s.on(ctx, KeyCaptions) {
		heard = make(chan []int16, heardLag)
		go s.captions(ctx, c, heard, done)
	}
	var heardAt [2]atomic.Int64
	begun := time.Now()
	pump := func(from, to voice.Leg, side int) {
		defer stop()
		defer s.recovered("call sound crashed", c.id)
		fromC, toC := audio.Codec(from.Codec()), audio.Codec(to.Codec())
		silence := audio.Silence(toC, voice.FrameSamples)
		for {
			f, err := from.ReadFrame(ctx)
			if err != nil {
				return
			}
			heardAt[side].Store(int64(time.Since(begun)))
			held := c.held.Load()
			out := silence
			var pcm []int16
			if (rec != nil && !held) || (side == 0 && heard != nil) {
				pcm = audio.Decode(fromC, f, nil)
			}
			if side == 0 && heard != nil {
				select {
				case heard <- pcm:
				default:
				}
			}
			if !held {
				out = audio.Convert(fromC, toC, f)
				if side == 1 {
					if typed := c.said.take(len(f)); typed != nil {
						pcm = audio.Mix(audio.Decode(fromC, f, nil), typed)
						out = audio.Encode(toC, pcm, nil)
					}
				}
				if rec != nil {
					rec.add(side, pcm)
				}
			}
			_ = to.WriteFrame(out)
		}
	}
	go pump(far, near, 0)
	go pump(near, far, 1)
	go func() {
		defer s.recovered("call digits crashed", c.id)
		for {
			select {
			case d, ok := <-near.DTMF():
				if !ok {
					return
				}
				_ = far.SendDTMF(ctx, d)
			case d := <-c.dtmf:
				_ = far.SendDTMF(ctx, d)
			case <-done:
				return
			}
		}
	}()
	longest := time.NewTimer(s.maxCall)
	defer longest.Stop()
	look := time.NewTicker(s.idleCall / 10)
	defer look.Stop()
	for open := true; open; {
		open = false
		select {
		case <-done:
		case <-far.Done():
		case <-near.Done():
		case <-c.hangup:
		case <-ctx.Done():
		case <-longest.C:
			s.log.Info("call ended", "call", c.id, "reason", "length")
		case <-look.C:
			last := time.Duration(min(heardAt[0].Load(), heardAt[1].Load()))
			if open = time.Since(begun)-last < s.idleCall; !open {
				s.log.Info("call ended", "call", c.id, "reason", "no sound")
			}
		}
	}
	stop()
	_ = far.Hangup(end)
	_ = near.Hangup(end)
	s.finish(end, c, "completed")
	if rec != nil {
		s.saveMedia(end, c.id, rec)
	}
}

func (s *Service) voicemail(ctx context.Context, c *liveCall, o voice.Offer) {
	far, err := o.Answer(ctx)
	if err != nil {
		s.finish(ctx, c, "missed")
		return
	}
	defer func() { _ = far.Hangup(context.WithoutCancel(ctx)) }()
	s.update(c, func() { c.status, c.by, c.answered = "active", "voicemail", s.now() })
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
		case <-rctx.Done():
		}
		if rctx.Err() != nil || isDone(read) || isDone(far.Done()) || rec.full() {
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
		s.finish(end, c, "missed")
		return
	}
	s.finish(end, c, "voicemail")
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
