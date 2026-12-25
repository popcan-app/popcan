package calls

import (
	"slices"
	"strings"
	"time"

	wire "github.com/popcan-app/contracts/calls"

	"github.com/popcan-app/popcan/internal/textcap"
)

// stateFor is every call and every open wait as one device sees them.
func (s *Service) stateFor(key string) wire.State {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := wire.State{Calls: []wire.Call{}, Waits: []wire.Wait{}}
	for _, w := range s.waits {
		out.Waits = append(out.Waits, w.Wait)
	}
	all := slices.Clone(s.past)
	for _, c := range s.live {
		all = append(all, c)
	}
	for _, c := range all {
		if seen := s.seenBy(c, key); seen.Validate() == nil {
			out.Calls = append(out.Calls, seen)
		} else {
			s.log.Warn("call not shown", "call", c.id, "status", c.status)
		}
	}
	slices.SortFunc(out.Calls, func(a, b wire.Call) int {
		if (a.Ended == 0) != (b.Ended == 0) {
			if a.Ended != 0 {
				return -1
			}
			return 1
		}
		if a.Started != b.Started {
			return int(a.Started - b.Started)
		}
		return strings.Compare(a.ID, b.ID)
	})
	if n := len(out.Calls) - wire.MaxListed; n > 0 {
		out.Calls = out.Calls[n:]
	}
	return out
}

func millis(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

// seenBy is one call as a device sees it. The caller holds Service.mu.
func (s *Service) seenBy(c *liveCall, key string) wire.Call {
	out := wire.Call{
		ID: c.id, Source: wire.Source{Kind: wire.SourceLine, Line: c.line}, Direction: wire.Direction(c.dir), Wait: c.wait,
		State: wire.CallState(c.status), By: c.seenHolder(key), Started: millis(c.started), Answered: millis(c.answered),
		Recording: wire.RecordingOff, Notice: wire.NoticeNone, May: []wire.Action{},
	}
	if c.wait == "" {
		out.Number, out.Name = c.peer, textcap.Line(c.name, 200)
	}
	if out.Answered != 0 {
		out.Answered = max(out.Answered, out.Started)
	}
	if c.notice != "" {
		out.Notice = c.notice
	}
	switch out.State {
	case wire.Ended:
		out.Ended, out.Reason = max(millis(c.ended), out.Started, out.Answered), c.reason
		return out
	case wire.Reconnecting:
		out.Until = max(millis(c.until), out.Answered)
	}
	if out.State != wire.Ringing {
		out.Muted = c.muted.Load()
	}
	if out.State == wire.Active || out.State == wire.Reconnecting {
		out.Held = c.held.Load()
		switch {
		case c.waiting.Load():
			out.Recording = wire.RecordingWaiting
		case c.recording.Load() && out.Held:
			out.Recording = wire.RecordingPaused
		case c.recording.Load():
			out.Recording = wire.RecordingOn
		}
	}
	if !c.closing {
		out.May = append(out.May, out.State.Possible(out.By)...)
	}
	return out
}

func (c *liveCall) seenHolder(key string) *wire.Holder {
	switch {
	case c.status == "ringing":
		return nil
	case c.holder.kind != "":
		h := c.holder
		return &wire.Holder{Kind: h.kind, You: h.kind == wire.ByDevice && h.device == key, Name: h.name, Task: h.task, Site: h.site}
	}
	return nil
}
