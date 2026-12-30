package calls

import (
	"context"
	"sync"
	"time"

	wire "github.com/popcan-app/contracts/calls"

	"github.com/popcan-app/popcan/internal/audio"
	"github.com/popcan-app/popcan/internal/voice"
)

// bridge carries the sound of a call until it ends. The owner's side may change or be away for a while; near is nil
// when it was attached before.
func (s *Service) bridge(ctx context.Context, c *liveCall, far, near voice.Leg) {
	end := context.WithoutCancel(ctx)
	defer func() {
		_ = far.Hangup(end)
		c.hangupNear(end)
		if near != nil {
			_ = near.Hangup(end)
		}
	}()
	begun := time.Now().UnixNano()
	c.nearAt.Store(begun)
	c.farAt.Store(begun)
	captioned := s.on(ctx, KeyCaptions)
	c.captioned.Store(captioned && s.transcribing(ctx))
	c.asked.Store(true)
	if !captioned {
		s.refuseEars(ctx, c)
	}
	if c.captioned.Load() && s.tells(ctx, c.wait) {
		phrase := s.phrase(ctx)
		c.unheard.Store(s.setting(ctx, KeyRecordStart) != StartOnce)
		s.update(c, func() { s.announce(c, phrase) })
	}
	if s.recordsBySelf(ctx, c) {
		_ = s.startRecording(ctx, c)
		s.broadcast()
	}
	done := make(chan struct{})
	var once sync.Once
	stop := func() { once.Do(func() { close(done) }) }
	defer stop()
	var heard chan []int16
	if captioned {
		heard = make(chan []int16, heardLag)
		go s.captions(ctx, c, heard, done)
	}
	c.legMu.Lock()
	c.far = far
	c.legMu.Unlock()
	if near != nil {
		s.mu.Lock()
		s.attach(ctx, c, near)
		s.mu.Unlock()
	}
	go func() {
		defer stop()
		s.farPump(ctx, c, far, heard)
	}()
	go s.fillGaps(c, far, done)
	go func() {
		defer s.recovered("call digits crashed", c.id)
		for {
			select {
			case d := <-c.dtmf:
				_ = far.SendDTMF(ctx, d)
			case <-done:
				return
			}
		}
	}()
	why := s.untilOver(ctx, c, far, done)
	s.mu.Lock()
	c.closing = true
	s.mu.Unlock()
	stop()
	_ = far.Hangup(end)
	c.hangupNear(end)
	s.finish(end, c, "completed", why)
	c.legMu.Lock()
	rec := c.rec
	c.legMu.Unlock()
	if rec != nil {
		s.saveMedia(end, c.id, rec)
	}
}

func (s *Service) untilOver(ctx context.Context, c *liveCall, far voice.Leg, done <-chan struct{}) wire.EndReason {
	longest := time.NewTimer(s.maxCall)
	defer longest.Stop()
	look := time.NewTicker(s.idleCall / 10)
	defer look.Stop()
	var away, unheard <-chan time.Time
	if s.heldByWait(c) {
		unheard = time.After(s.waitCall)
	}
	for {
		select {
		case <-c.hangup:
			return c.why
		case <-done:
			return wire.EndRemote
		case <-far.Done():
			return wire.EndRemote
		case <-ctx.Done():
			return wire.EndFailed
		case <-longest.C:
			s.log.Info("call ended", "call", c.id, "reason", "length")
			return wire.EndLimit
		case <-c.turn:
			away = nil
			if s.isAway(c, false) {
				away = time.After(s.returnWait)
			}
		case <-away:
			away = nil
			if s.isAway(c, true) {
				return wire.EndLost
			}
		case <-unheard:
			if s.heldByWait(c) {
				return wire.EndLimit
			}
		case <-look.C:
			last := min(c.nearAt.Load(), c.farAt.Load())
			if time.Since(time.Unix(0, last)) >= s.idleCall {
				s.log.Info("call ended", "call", c.id, "reason", "no sound")
				return wire.EndSilent
			}
		}
	}
}

// isAway says whether the device of a call has lost its sound; with over the call then ends for good.
func (s *Service) isAway(c *liveCall, over bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	away := c.status == string(wire.Reconnecting)
	if away && over {
		c.closing = true
	}
	return away
}

// attach makes leg the owner's side of the call and hangs up the one before. The caller holds Service.mu.
func (s *Service) attach(ctx context.Context, c *liveCall, leg voice.Leg) {
	c.legMu.Lock()
	old := c.near
	c.near = leg
	c.legMu.Unlock()
	c.nearAt.Store(time.Now().UnixNano())
	if old != nil {
		go func() { _ = old.Hangup(context.WithoutCancel(ctx)) }()
	}
	go s.nearPump(ctx, c, leg)
}

func (c *liveCall) hangupNear(ctx context.Context) {
	c.legMu.Lock()
	legs := make([]voice.Leg, 0, 1+len(c.ears))
	if c.near != nil {
		legs = append(legs, c.near)
	}
	for _, l := range c.ears {
		legs = append(legs, l)
	}
	c.near = nil
	clear(c.ears)
	c.legMu.Unlock()
	for _, l := range legs {
		_ = l.Hangup(ctx)
	}
}

func (c *liveCall) hears(device string) bool {
	c.legMu.Lock()
	defer c.legMu.Unlock()
	return c.ears[device] != nil
}

func (c *liveCall) setEar(device string, leg voice.PanelLeg) (old voice.PanelLeg) {
	c.legMu.Lock()
	defer c.legMu.Unlock()
	old = c.ears[device]
	if leg == nil {
		delete(c.ears, device)
	} else {
		c.ears[device] = leg
	}
	return old
}

// nearLost runs when the sound of the owner's side ends by itself: its device may come back.
func (s *Service) nearLost(ctx context.Context, c *liveCall, leg voice.Leg) {
	_ = leg.Hangup(context.WithoutCancel(ctx))
	s.mu.Lock()
	c.legMu.Lock()
	current := c.near == leg
	if current {
		c.near = nil
	}
	c.legMu.Unlock()
	switch {
	case !current || c.isOver():
		s.mu.Unlock()
		return
	case c.status != "active":
		s.mu.Unlock()
		c.endAs(wire.EndLost)
		return
	}
	c.status, c.until = string(wire.Reconnecting), s.now().Add(s.returnWait)
	s.mu.Unlock()
	c.turned()
	s.broadcast()
}

func (c *liveCall) turned() {
	select {
	case c.turn <- struct{}{}:
	default:
	}
}

func (s *Service) nearPump(ctx context.Context, c *liveCall, leg voice.Leg) {
	defer s.nearLost(ctx, c, leg)
	defer s.recovered("call sound crashed", c.id)
	go func() {
		defer s.recovered("call digits crashed", c.id)
		for {
			select {
			case d, ok := <-leg.DTMF():
				if !ok {
					return
				}
				select {
				case c.dtmf <- d:
				default:
				}
			case <-leg.Done():
				return
			}
		}
	}()
	codec := audio.Codec(leg.Codec())
	for {
		f, err := leg.ReadFrame(ctx)
		if err != nil {
			return
		}
		c.legMu.Lock()
		far, current := c.far, c.near == leg
		c.legMu.Unlock()
		if !current {
			return
		}
		c.nearAt.Store(time.Now().UnixNano())
		if far != nil {
			s.speak(c, far, codec, f)
		}
	}
}

// nearLag is how long the owner's side may be quiet before the notice goes on without it.
const nearLag = 200 * time.Millisecond

// fillGaps keeps silence, typed speech and the notice going to the other side while nobody is on the owner's side.
func (s *Service) fillGaps(c *liveCall, far voice.Leg, done <-chan struct{}) {
	defer s.recovered("call sound crashed", c.id)
	t := time.NewTicker(voice.FrameDuration)
	defer t.Stop()
	codec := audio.Codec(far.Codec())
	silence := audio.Silence(codec, voice.FrameSamples)
	for {
		select {
		case <-done:
			return
		case <-t.C:
		}
		c.legMu.Lock()
		empty := c.near == nil
		c.legMu.Unlock()
		switch {
		case empty:
			c.nearAt.Store(time.Now().UnixNano())
			s.speak(c, far, codec, silence)
		case !c.phrase.empty() && time.Since(time.Unix(0, c.nearAt.Load())) > nearLag:
			s.speak(c, far, codec, silence)
		}
	}
}

// speak sends one frame of the owner's side, with typed speech in it, and records it.
func (s *Service) speak(c *liveCall, far voice.Leg, codec audio.Codec, f []byte) {
	c.farMu.Lock()
	defer c.farMu.Unlock()
	to := audio.Codec(far.Codec())
	if c.held.Load() {
		_ = far.WriteFrame(audio.Silence(to, voice.FrameSamples))
		return
	}
	if s.sayPhrase(c, far) {
		return
	}
	if c.muted.Load() {
		f = audio.Silence(codec, voice.FrameSamples)
	}
	out := audio.Convert(codec, to, f)
	rec := c.recorder()
	typed := c.said.take(len(f))
	if rec != nil || typed != nil {
		pcm := audio.Decode(codec, f, nil)
		if typed != nil {
			pcm = audio.Mix(pcm, typed)
			out = audio.Encode(to, pcm, nil)
		}
		if rec != nil {
			rec.add(1, pcm)
		}
	}
	_ = far.WriteFrame(out)
}

func (s *Service) farPump(ctx context.Context, c *liveCall, far voice.Leg, heard chan<- []int16) {
	defer s.recovered("call sound crashed", c.id)
	codec := audio.Codec(far.Codec())
	var to []voice.Leg
	for {
		f, err := far.ReadFrame(ctx)
		if err != nil {
			return
		}
		c.farAt.Store(time.Now().UnixNano())
		held := c.held.Load()
		var rec *recorder
		if !held {
			rec = c.recorder()
		}
		if rec != nil || heard != nil || c.waiting.Load() {
			pcm := audio.Decode(codec, f, nil)
			if !held {
				c.early(pcm)
			}
			if !held && !c.unheard.Load() {
				select {
				case heard <- pcm:
				default:
				}
			}
			if rec != nil {
				rec.add(0, pcm)
			}
		}
		c.legMu.Lock()
		to = to[:0]
		if c.near != nil {
			to = append(to, c.near)
		}
		for _, l := range c.ears {
			to = append(to, l)
		}
		c.legMu.Unlock()
		for _, l := range to {
			its := audio.Codec(l.Codec())
			if held {
				_ = l.WriteFrame(audio.Silence(its, voice.FrameSamples))
			} else {
				_ = l.WriteFrame(audio.Convert(codec, its, f))
			}
		}
	}
}

func (c *liveCall) recorder() *recorder {
	if !c.recording.Load() {
		return nil
	}
	c.legMu.Lock()
	defer c.legMu.Unlock()
	return c.rec
}
