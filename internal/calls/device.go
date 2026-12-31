package calls

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	wire "github.com/popcan-app/contracts/calls"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/speech/hear"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/voice"
)

const (
	maxDevices = 8
	// MaxLegs is how much sound devices have at once: every call may be moving to new sound.
	MaxLegs      = 2 * wire.MaxCalls
	deviceQueue  = 64
	deviceWrite  = 10 * time.Second
	signInsEvery = time.Second
)

// deviceConn is one connection of a device. Its calls belong to key, which stays the same when it comes back.
type deviceConn struct {
	s         *Service
	key, name string
	host      string
	out       chan []byte
	dirty     chan struct{}
	shut      func(code int)
}

// sounding is new sound of a device on its way; the next one of the same device replaces it.
type sounding struct {
	cancel chan struct{}
	late   <-chan time.Time
}

func (k *deviceConn) holder() holder {
	return holder{kind: wire.ByDevice, device: k.key, name: k.name}
}

func (k *deviceConn) send(m wire.Message) {
	b, err := wire.Encode(m)
	if err != nil {
		k.s.log.Warn("call message refused", "type", m.Type())
		k.shut(int(websocket.StatusInternalError))
		return
	}
	select {
	case k.out <- b:
	default:
		k.shut(wire.CloseSlow)
	}
}

func (k *deviceConn) ok(req int64) { k.send(wire.OK{Req: req}) }

func (k *deviceConn) fail(req int64, code wire.ErrorCode) { k.send(wire.Error{Req: req, Code: code}) }

func (s *Service) broadcast() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, k := range s.devices {
		k.changed()
	}
}

func (k *deviceConn) changed() {
	select {
	case k.dirty <- struct{}{}:
	default:
	}
}

// deviceName is what other devices are told about one, from what its browser says about itself.
func deviceName(agent string) string {
	pick := func(names ...string) string {
		for i := 0; i < len(names); i += 2 {
			if strings.Contains(agent, names[i]) {
				return names[i+1]
			}
		}
		return ""
	}
	browser := pick("Edg", "Edge", "OPR/", "Opera", "Firefox/", "Firefox", "FxiOS/", "Firefox", "Chrome/", "Chrome", "CriOS/", "Chrome", "Safari/", "Safari")
	system := pick("iPhone", "iPhone", "iPad", "iPad", "Android", "Android", "CrOS", "ChromeOS", "Mac OS X", "macOS", "Windows", "Windows", "Linux", "Linux")
	switch {
	case browser == "":
		return system
	case system == "":
		return browser
	}
	return browser + " on " + system
}

func hostOf(address string) string {
	if host, _, err := net.SplitHostPort(address); err == nil {
		return host
	}
	return strings.Trim(address, "[]")
}

func (s *Service) serveDevice(w http.ResponseWriter, r *http.Request) {
	if !ownerRequest(r) {
		http.Error(w, "only the owner's own session can do this", http.StatusForbidden)
		return
	}
	session := api.RequestFrom(r.Context()).Session
	if session == "" {
		session = strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	}
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer func() { _ = ws.CloseNow() }()
	ws.SetReadLimit(-1)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	k := &deviceConn{s: s, name: deviceName(r.UserAgent()), host: hostOf(r.Host), out: make(chan []byte, deviceQueue), dirty: make(chan struct{}, 1)}
	var once sync.Once
	closed := make(chan struct{})
	k.shut = func(code int) {
		once.Do(func() {
			go func() {
				defer close(closed)
				_ = ws.Close(websocket.StatusCode(code), "")
				cancel()
			}()
		})
	}
	stop := func(code int) {
		k.shut(code)
		<-closed
	}
	hello := time.AfterFunc(wire.HelloWait, func() { k.shut(wire.CloseInvalid) })
	raw, err := readDevice(ctx, ws)
	if !hello.Stop() || errors.Is(err, errUnreadable) {
		stop(wire.CloseInvalid)
		return
	}
	if err != nil {
		return
	}
	m, err := wire.DecodeDevice(raw)
	h, ok := m.(wire.Hello)
	switch {
	case errors.Is(err, wire.ErrVersion):
		stop(wire.CloseVersion)
		return
	case err != nil || !ok:
		stop(wire.CloseInvalid)
		return
	}
	k.key = auth.HashToken(session) + "/" + h.ID
	k.send(wire.Welcome{V: wire.Version, Time: s.now().UnixMilli(), Limits: wire.DefaultLimits(), Rights: wire.Rights()})
	k.changed()
	if !s.attachDevice(k) {
		stop(wire.CloseFull)
		return
	}
	defer s.detachDevice(k)
	go func() {
		defer cancel()
		k.write(ctx, ws)
	}()
	for {
		raw, err := readDevice(ctx, ws)
		if errors.Is(err, errUnreadable) {
			stop(wire.CloseInvalid)
			return
		}
		if err != nil {
			return
		}
		m, err := wire.DecodeDevice(raw)
		if err != nil {
			req := wire.RequestOf(raw)
			if req == 0 {
				stop(wire.CloseInvalid)
				return
			}
			k.fail(req, wire.CodeInvalid)
			continue
		}
		if _, again := m.(wire.Hello); again {
			stop(wire.CloseInvalid)
			return
		}
		s.handleDevice(context.WithoutCancel(ctx), k, m)
	}
}

var errUnreadable = errors.New("calls: unreadable message")

func readDevice(ctx context.Context, ws *websocket.Conn) ([]byte, error) {
	typ, r, err := ws.Reader(ctx)
	if err != nil {
		return nil, err
	}
	b, err := io.ReadAll(io.LimitReader(r, wire.MaxDeviceMessage+1))
	if err != nil {
		return nil, err
	}
	if typ != websocket.MessageText || len(b) > wire.MaxDeviceMessage {
		return nil, errUnreadable
	}
	return b, nil
}

// write sends of the states only the newest.
func (k *deviceConn) write(ctx context.Context, ws *websocket.Conn) {
	put := func(b []byte) bool {
		wctx, cancel := context.WithTimeout(ctx, deviceWrite)
		defer cancel()
		return ws.Write(wctx, websocket.MessageText, b) == nil
	}
	for {
		select {
		case <-ctx.Done():
			return
		case b := <-k.out:
			if !put(b) {
				return
			}
		case <-k.dirty:
			state, err, ok := k.newest(put)
			if !ok {
				return
			}
			if err != nil {
				k.s.log.Warn("call state refused")
				continue
			}
			if !put(state) {
				return
			}
		}
	}
}

// newest is the state after the answers that wait. An answer that came while the state was read is sent first and the
// state is read again, so that no state from before an answer follows it.
func (k *deviceConn) newest(put func([]byte) bool) (state []byte, err error, ok bool) {
	for {
		state, err = wire.Encode(k.s.stateFor(k.key))
		sent := false
		for len(k.out) > 0 {
			if sent = true; !put(<-k.out) {
				return nil, nil, false
			}
		}
		if !sent {
			return state, err, true
		}
	}
}

func (s *Service) attachDevice(k *deviceConn) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	old := s.devices[k.key]
	if old == nil && len(s.devices) >= maxDevices {
		return false
	}
	s.devices[k.key] = k
	if old != nil {
		old.shut(wire.CloseReplaced)
	}
	return true
}

func (s *Service) detachDevice(k *deviceConn) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.devices[k.key] == k {
		delete(s.devices, k.key)
	}
}

func sessionOfKey(key string) string {
	session, _, _ := strings.Cut(key, "/")
	return session
}

// watchSignIns ends what belongs to a sign-in soon after it is gone, whoever ended it.
func (s *Service) watchSignIns(ctx context.Context) {
	t := time.NewTicker(signInsEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		sessions := map[string]bool{}
		s.mu.Lock()
		for key := range s.devices {
			sessions[sessionOfKey(key)] = true
		}
		for _, c := range s.live {
			if c.holder.device != "" {
				sessions[sessionOfKey(c.holder.device)] = true
			}
			c.legMu.Lock()
			for key := range c.ears {
				sessions[sessionOfKey(key)] = true
			}
			c.legMu.Unlock()
		}
		s.mu.Unlock()
		for session := range sessions {
			row, err := s.st.Q.GetSession(ctx, session)
			if errors.Is(err, sql.ErrNoRows) || err == nil && row.ExpiresAt <= s.now().Unix() {
				s.signedOut(ctx, session)
			}
		}
	}
}

func (s *Service) signedOut(ctx context.Context, session string) {
	var legs []voice.Leg
	s.mu.Lock()
	for key, sg := range s.sounds {
		if sessionOfKey(key) == session {
			delete(s.sounds, key)
			close(sg.cancel)
		}
	}
	for key, k := range s.devices {
		if sessionOfKey(key) == session {
			delete(s.devices, key)
			k.shut(wire.CloseSignedOut)
		}
	}
	for _, c := range s.live {
		c.legMu.Lock()
		for key, l := range c.ears {
			if sessionOfKey(key) == session {
				legs = append(legs, l)
			}
		}
		c.legMu.Unlock()
		if sessionOfKey(c.holder.device) == session && (c.dir == "out" || c.status != "connecting") {
			c.endAs(wire.EndSignedOut)
		}
	}
	s.mu.Unlock()
	for _, l := range legs {
		_ = l.Hangup(context.WithoutCancel(ctx))
	}
}

func (s *Service) handleDevice(ctx context.Context, k *deviceConn, m wire.Message) {
	switch m := m.(type) {
	case wire.Dial:
		s.dialFrom(ctx, k, m)
	case wire.Answer:
		s.answerFrom(ctx, k, m)
	case wire.Decline:
		s.on1(k, m.Req, m.Call, wire.DoDecline, func(c *liveCall) { c.decline() })
	case wire.Hangup:
		s.on1(k, m.Req, m.Call, wire.DoHangup, func(c *liveCall) {
			switch {
			case c.status == "connecting" && c.dir == "in":
				c.decline()
			case c.status == "connecting":
				c.endAs(wire.EndCancelled)
			default:
				c.end()
			}
		})
	case wire.Listen:
		s.soundFrom(ctx, k, m.Req, m.Call, m.SDP, wire.DoListen, "")
	case wire.Take:
		s.soundFrom(ctx, k, m.Req, m.Call, m.SDP, wire.DoTake, m.Captions)
	case wire.Media:
		s.soundFrom(ctx, k, m.Req, m.Call, m.SDP, wire.DoMedia, m.Captions)
	case wire.Hold:
		s.on1(k, m.Req, m.Call, wire.DoHold, func(c *liveCall) { c.held.Store(*m.On) })
		s.broadcast()
	case wire.Mute:
		s.on1(k, m.Req, m.Call, wire.DoMute, func(c *liveCall) { c.muted.Store(*m.On) })
		s.broadcast()
	case wire.Record:
		s.recordFrom(ctx, k, m)
	case wire.Keys:
		s.keysFrom(k, m)
	case wire.Say:
		go s.sayFrom(ctx, k, m)
	default:
		k.shut(wire.CloseInvalid)
	}
}

// may says why a device cannot do something with a call, or nothing. The caller holds Service.mu.
func (s *Service) may(key string, c *liveCall, act wire.Action) wire.ErrorCode {
	if c == nil || c.isOver() {
		return wire.CodeGone
	}
	seen := s.seenBy(c, key)
	if slices.Contains(seen.May, act) {
		return ""
	}
	if seen.By != nil && !seen.By.You && (seen.By.Kind == wire.ByDevice || act != wire.DoListen && act != wire.DoTake) {
		return wire.CodeTaken
	}
	return wire.CodeRefused
}

// on1 does something with one call at once. The answer says that it is done, and goes before the state that shows it.
func (s *Service) on1(k *deviceConn, req int64, call string, act wire.Action, do func(*liveCall)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.live[call]
	if code := s.may(k.key, c, act); code != "" {
		k.fail(req, code)
		return
	}
	do(c)
	k.ok(req)
}

func (s *Service) recordFrom(ctx context.Context, k *deviceConn, m wire.Record) {
	s.mu.Lock()
	c := s.live[m.Call]
	code := s.may(k.key, c, wire.DoRecord)
	s.mu.Unlock()
	if code != "" {
		k.fail(m.Req, code)
		return
	}
	if !*m.On {
		s.stopRecording(c)
	} else if err := s.startRecording(ctx, c); err != nil {
		code = wire.CodeFailed
		if errors.Is(err, ErrNotFound) {
			code = wire.CodeGone
		}
		k.fail(m.Req, code)
		s.broadcast()
		return
	}
	k.ok(m.Req)
	s.broadcast()
}

func (s *Service) keysFrom(k *deviceConn, m wire.Keys) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.live[m.Call]
	code := s.may(k.key, c, wire.DoKeys)
	if code == "" && cap(c.dtmf)-len(c.dtmf) < len(m.Keys) {
		code = wire.CodeFailed
	}
	if code != "" {
		k.fail(m.Req, code)
		return
	}
	for _, d := range m.Keys {
		select {
		case c.dtmf <- d:
		default:
		}
	}
	k.ok(m.Req)
}

func (s *Service) sayFrom(ctx context.Context, k *deviceConn, m wire.Say) {
	defer s.recovered("typed speech crashed", m.Call)
	s.mu.Lock()
	code := s.may(k.key, s.live[m.Call], wire.DoSay)
	s.mu.Unlock()
	if code == "" {
		switch err := s.say(ctx, m.Call, m.Text, k.key); {
		case err == nil:
			k.ok(m.Req)
			return
		case errors.Is(err, ErrNoSpeaker), errors.Is(err, hear.ErrUnset):
			code = wire.CodeUnset
		case errors.Is(err, hear.ErrCloud):
			code = wire.CodeConsent
		case errors.Is(err, ErrNotFound):
			code = wire.CodeGone
		case errors.Is(err, ErrBusy):
			code = wire.CodeTaken
		default:
			code = wire.CodeFailed
		}
	}
	k.fail(m.Req, code)
}

// occupied says whether a device has or hears a call besides the ones named. The caller holds Service.mu.
func (s *Service) occupied(key string, besides ...string) bool {
	for _, c := range s.live {
		named := false
		for _, id := range besides {
			named = named || c.id == id
		}
		if !named && !c.isOver() && (c.holder.device == key || c.hears(key)) {
			return true
		}
	}
	return false
}

func (s *Service) beginSound(key string) *sounding {
	sg := &sounding{cancel: make(chan struct{}), late: time.After(s.soundWait)}
	s.mu.Lock()
	defer s.mu.Unlock()
	if old := s.sounds[key]; old != nil {
		close(old.cancel)
	}
	s.sounds[key] = sg
	return sg
}

func (s *Service) soundDone(key string, sg *sounding) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sounds[key] == sg {
		delete(s.sounds, key)
	}
}

func (s *Service) answerFrom(ctx context.Context, k *deviceConn, m wire.Answer) {
	s.mu.Lock()
	c := s.live[m.Call]
	code := s.may(k.key, c, wire.DoAnswer)
	if code == wire.CodeRefused {
		code = wire.CodeTaken
	}
	if code == "" && s.occupied(k.key, m.End) {
		code = wire.CodeBusy
	}
	s.mu.Unlock()
	if code != "" {
		k.fail(m.Req, code)
		return
	}
	sg := s.beginSound(k.key)
	err := s.claim(ctx, c, claim{conn: k, req: m.Req, end: m.End, sound: sg, sdp: m.SDP, captions: m.Captions})
	if err == nil {
		return
	}
	s.soundDone(k.key, sg)
	switch {
	case errors.Is(err, ErrNotFound):
		code = wire.CodeGone
	case errors.Is(err, ErrBusy):
		code = wire.CodeTaken
	default:
		code = wire.CodeSound
	}
	k.fail(m.Req, code)
}

// answeredBy tells a device that its sound works and ends the call it gave up for this one.
func (s *Service) answeredBy(c *liveCall, who claim) {
	s.mu.Lock()
	who.conn.ok(who.req)
	old := s.live[who.end]
	var ear voice.PanelLeg
	if old != nil && old != c && !old.isOver() {
		switch {
		case old.holder.device == who.conn.key:
			old.end()
		case old.hears(who.conn.key):
			ear = old.setEar(who.conn.key, nil)
		}
	}
	s.mu.Unlock()
	s.soundDone(who.conn.key, who.sound)
	if ear != nil {
		_ = ear.Hangup(context.Background())
	}
}

// soundFrom connects new sound of a device to a call that goes on: to hear it, to take it or to come back to it.
func (s *Service) soundFrom(ctx context.Context, k *deviceConn, req int64, call, sdp string, act wire.Action, captions wire.CaptionPlace) {
	s.mu.Lock()
	c := s.live[call]
	code := s.mayConnect(k.key, c, act)
	if code == "" && s.occupied(k.key, call) {
		code = wire.CodeBusy
	}
	s.mu.Unlock()
	if code != "" {
		k.fail(req, code)
		return
	}
	s.connect(ctx, k, req, c, sdp, act, captions)
}

const doDial wire.Action = "dial"

// mayConnect is may, and lets a device repeat the dial of its own call.
func (s *Service) mayConnect(key string, c *liveCall, act wire.Action) wire.ErrorCode {
	if act != doDial {
		return s.may(key, c, act)
	}
	switch {
	case c == nil || c.isOver():
		return wire.CodeGone
	case c.holder.device != key:
		return wire.CodeTaken
	}
	return ""
}

// connect answers an offer, waits until its sound works and gives the call to it. Until then nothing of the call changes.
func (s *Service) connect(ctx context.Context, k *deviceConn, req int64, c *liveCall, sdp string, act wire.Action, captions wire.CaptionPlace) {
	sg := s.beginSound(k.key)
	ans, leg, err := s.soft.Accept(ctx, sdp, voice.PCMU, s.reachFrom(ctx, k.host))
	if err != nil {
		s.soundDone(k.key, sg)
		code := wire.CodeSound
		if errors.Is(err, voice.ErrTooMany) {
			code = wire.CodeFull
		}
		s.notConnected(ctx, k, req, c, act, code)
		return
	}
	k.send(wire.Sound{Req: req, Call: c.id, SDP: ans})
	s.broadcast()
	go func() {
		defer s.recovered("call sound crashed", c.id)
		code := wire.CodeSound
		select {
		case <-leg.Ready():
			if !isDone(leg.Done()) && !isDone(sg.cancel) {
				code = s.connected(ctx, k, req, c, leg, act, sg, captions)
			}
		case <-leg.Done():
		case <-sg.late:
		case <-sg.cancel:
		case <-c.over:
			code = wire.CodeGone
		}
		s.soundDone(k.key, sg)
		if code != "" {
			_ = leg.Hangup(ctx)
			s.notConnected(ctx, k, req, c, act, code)
		}
	}()
}

func (s *Service) connected(ctx context.Context, k *deviceConn, req int64, c *liveCall, leg voice.PanelLeg, act wire.Action, sg *sounding, captions wire.CaptionPlace) wire.ErrorCode {
	s.mu.Lock()
	if s.sounds[k.key] != sg {
		s.mu.Unlock()
		return wire.CodeSound
	}
	if code := s.mayConnect(k.key, c, act); code != "" {
		s.mu.Unlock()
		return code
	}
	if s.occupied(k.key, c.id) {
		s.mu.Unlock()
		return wire.CodeBusy
	}
	k.ok(req)
	if act == wire.DoListen {
		old := c.setEar(k.key, leg)
		s.mu.Unlock()
		if old != nil {
			_ = old.Hangup(ctx)
		}
		go s.listen(ctx, c, k.key, leg)
		return ""
	}
	c.elsewhere.Store(captions == wire.CaptionsDevice)
	c.holder, c.by, c.until = k.holder(), "panel", time.Time{}
	if c.status == string(wire.Reconnecting) {
		c.status = "active"
	}
	s.attach(ctx, c, leg)
	ear := c.setEar(k.key, nil)
	s.mu.Unlock()
	if ear != nil {
		_ = ear.Hangup(ctx)
	}
	c.soundedOnce.Do(func() { close(c.sounded) })
	c.turned()
	s.broadcast()
	s.refuseEars(ctx, c)
	return ""
}

// listen throws away what a listening device sends, until it closes its sound.
func (s *Service) listen(ctx context.Context, c *liveCall, key string, leg voice.PanelLeg) {
	defer s.recovered("call sound crashed", c.id)
	for {
		if _, err := leg.ReadFrame(ctx); err != nil {
			break
		}
	}
	_ = leg.Hangup(ctx)
	c.legMu.Lock()
	if c.ears[key] == leg {
		delete(c.ears, key)
	}
	c.legMu.Unlock()
}

// notConnected refuses a request for sound. A call that was dialled for it alone never happened.
func (s *Service) notConnected(ctx context.Context, k *deviceConn, req int64, c *liveCall, act wire.Action, code wire.ErrorCode) {
	if act == doDial {
		s.mu.Lock()
		c.soundings--
		drop := c.soundings <= 0 && !isDone(c.sounded) && !isDone(c.hangup) && s.live[c.id] == c
		if drop {
			c.closing = true
			delete(s.live, c.id)
		}
		s.mu.Unlock()
		if drop {
			_ = s.st.Q.CallDialForget(ctx, c.key)
			c.overOnce.Do(func() { close(c.over) })
		}
	}
	k.fail(req, code)
	s.broadcast()
}

func (s *Service) dialFrom(ctx context.Context, k *deviceConn, m wire.Dial) {
	s.dialMu.Lock()
	defer s.dialMu.Unlock()
	line, tr, lineErr := s.lineTrunk(ctx, m.Line)
	n := s.toDial(m.To, line)
	if n.code == wire.CodeEmergency {
		k.fail(m.Req, n.code)
		return
	}
	s.mu.Lock()
	for _, c := range s.live {
		if c.key != m.Key || c.isOver() {
			continue
		}
		code := s.mayConnect(k.key, c, doDial)
		if code == "" {
			c.soundings++
		}
		s.mu.Unlock()
		if code != "" {
			k.fail(m.Req, code)
			return
		}
		s.connect(ctx, k, m.Req, c, m.SDP, doDial, m.Captions)
		return
	}
	busy := s.occupied(k.key)
	s.mu.Unlock()
	now := s.now()
	_ = s.st.Q.CallDialPrune(ctx, now.Add(-wire.DialMemory).Unix())
	if _, err := s.st.Q.CallDialKnown(ctx, m.Key); !errors.Is(err, sql.ErrNoRows) {
		code := wire.CodeGone
		if err != nil {
			code = wire.CodeFailed
		}
		k.fail(m.Req, code)
		return
	}
	switch {
	case errors.Is(lineErr, ErrPaused):
		k.fail(m.Req, wire.CodePaused)
		return
	case lineErr != nil:
		k.fail(m.Req, wire.CodeNoVoice)
		return
	case n.code == wire.CodeConfirm && m.Confirmed != n.reason:
		k.send(wire.Error{Req: m.Req, Code: wire.CodeConfirm, Reason: n.reason})
		return
	case n.to == "":
		k.fail(m.Req, wire.CodeInvalid)
		return
	case busy:
		k.fail(m.Req, wire.CodeBusy)
		return
	}
	c := s.newCall(line.ID, n.to, "out", "connecting")
	c.key, c.by, c.holder, c.soundings = m.Key, "panel", k.holder(), 1
	c.name, _ = nameOf(s.names(ctx), n.to)
	if kept, err := s.st.Q.CallDialRemember(ctx, db.CallDialRememberParams{Key: m.Key, At: now.Unix()}); err != nil || kept == 0 {
		k.fail(m.Req, wire.CodeFailed)
		return
	}
	if !s.add(c) {
		_ = s.st.Q.CallDialForget(ctx, m.Key)
		k.fail(m.Req, wire.CodeFull)
		return
	}
	from := line.Number
	if extension(from) {
		from = ""
	}
	req := voice.DialRequest{Account: tr.AccountID, To: n.to, From: from}
	if l := s.atBox(ctx, tr.AccountID); l != nil {
		req = l.dial(req)
	}
	go s.outbound(ctx, c, req)
	s.connect(ctx, k, m.Req, c, m.SDP, doDial, m.Captions)
}

// outbound dials for a device once its sound works. The device may change its sound while the number rings.
func (s *Service) outbound(ctx context.Context, c *liveCall, req voice.DialRequest) {
	defer s.remove(c)
	defer c.hangupNear(ctx)
	defer s.recovered("outgoing call crashed", c.id)
	select {
	case <-c.sounded:
	case <-c.over:
		return
	case <-c.hangup:
		s.logCall(ctx, c.id, c.line, c.peer, "out", "missed", "panel", "")
		s.finish(ctx, c, "missed", c.why)
		return
	}
	s.logCall(ctx, c.id, c.line, c.peer, "out", "ringing", "panel", "")
	dctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		select {
		case <-c.hangup:
		case <-dctx.Done():
		}
		cancel()
	}()
	far, err := s.phone.Dial(dctx, req)
	if err != nil {
		why := dialReason(err)
		if isDone(c.hangup) {
			why = c.why
		}
		s.finish(ctx, c, dialStatus(err), why)
		return
	}
	defer func() { _ = far.Hangup(ctx) }()
	s.update(c, func() { c.status, c.answered = "active", s.now() })
	s.bridge(ctx, c, far, nil)
}
