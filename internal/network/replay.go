package network

import (
	"context"
	"net/http"
	"time"

	"github.com/popcan-app/popcan/internal/traffic"
)

// ReplaySender sends a planned replay through a device's sidecar.
type ReplaySender func(ctx context.Context, device string, req traffic.ReplayRequest) (traffic.Flow, error)

// AddFlow stores a flow a sidecar reported and keeps what a replay of it needs.
func (s *Service) AddFlow(device string, f traffic.Flow) uint64 {
	f.Replay = false
	id := s.Ring.Add(f)
	s.Replays.Keep(id, f)
	s.RecordFlow(device, f)
	return id
}

// ClearFlows drops a device's flows, or every device's for "", and what their replays needed.
func (s *Service) ClearFlows(device string) {
	s.Ring.Clear(device)
	s.Replays.Forget(device)
}

// Replay sends again, through the device and the route the app used, a GET or HEAD request
// the app made in work, with another path or query, carrying the app's own headers. The
// response is stored as a flow of the work marked replay and returned with its bodies.
func (s *Service) Replay(ctx context.Context, work string, id uint64, ch traffic.ReplayChange) (traffic.Flow, error) {
	orig, ok := s.Ring.Get(id)
	if !ok || work == "" || orig.Work != work || orig.Replay {
		return traffic.Flow{}, traffic.ErrReplayNoFlow
	}
	if !orig.Decrypted {
		return traffic.Flow{}, traffic.ErrReplayNotSaved
	}
	if orig.Method != http.MethodGet && orig.Method != http.MethodHead {
		return traffic.Flow{}, traffic.ErrReplayMethod
	}
	if st := s.Capture(ctx, orig.Device, orig.Package).State; st != CaptureOn && st != CaptureWindow {
		return traffic.Flow{}, traffic.ErrReplayPrivate
	}
	if s.Holds == nil || !s.Holds(orig.Device, orig.Package, work) {
		return traffic.Flow{}, traffic.ErrReplayLease
	}
	s.mu.Lock()
	send := s.sendReplay
	s.mu.Unlock()
	if send == nil {
		return traffic.Flow{}, traffic.ErrReplayOff
	}
	p, err := s.Replays.Plan(work, id, ch)
	if err != nil {
		return traffic.Flow{}, err
	}
	if p.Wait > 0 {
		t := time.NewTimer(p.Wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return traffic.Flow{}, ctx.Err()
		case <-t.C:
		}
	}
	ctx, cancel := context.WithTimeout(ctx, traffic.ReplayTimeout+5*time.Second)
	defer cancel()
	start := s.now()
	f, err := send(ctx, p.Device, p.Request)
	if err != nil {
		return traffic.Flow{}, err
	}
	f.Device, f.Package, f.Work, f.UID = p.Device, orig.Package, work, p.Request.UID
	f.Host, f.Method, f.URL, f.Decrypted, f.Replay = p.Request.Host, p.Request.Method, p.Request.URL, true, true
	if f.Start.IsZero() {
		f.Start = start
	}
	id = s.Ring.Add(f)
	s.RecordFlow(p.Device, f)
	if stored, ok := s.Ring.Get(id); ok {
		return stored, nil
	}
	f.ID, f.ReqHead, f.RespHead = id, nil, nil
	return f, nil
}

// SetReplaySender is wired once the fleet can reach sidecars.
func (s *Service) SetReplaySender(f ReplaySender) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sendReplay = f
}
