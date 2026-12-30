package network

import (
	"context"
	"net/http"
	"time"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/traffic"
)

type ReplaySender func(ctx context.Context, req traffic.ReplayRequest) (traffic.Flow, error)

func (s *Service) AddFlow(f traffic.Flow) uint64 {
	f.Replay = false
	id, _ := s.keep(f)
	s.RecordFlow(f)
	return id
}

// keep stores a flow, and of an app the owner keeps private only its outline: he may have said so while it was under way.
func (s *Service) keep(f traffic.Flow) (id uint64, read bool) {
	s.flowMu.Lock()
	defer s.flowMu.Unlock()
	if f.Decrypted && s.private(f.Package, f.UID) {
		return s.Ring.Add(f.Outline()), false
	}
	id = s.Ring.Add(f)
	if !f.Replay {
		s.Replays.Keep(id, f)
	}
	return id, true
}

func (s *Service) private(pkg string, uid int) bool {
	return s.Pol.Get(deviceapi.FormatAppTarget(pkg, uid/100000)).Mode == traffic.Never
}

// choose changes what may be read and forgets what was read of the apps that are private now.
func (s *Service) choose(change func() error) error {
	s.flowMu.Lock()
	defer s.flowMu.Unlock()
	if err := change(); err != nil {
		return err
	}
	s.Ring.Outline(s.private)
	s.Replays.ForgetApps(s.private)
	return nil
}

func (s *Service) ClearFlows() {
	s.Ring.Clear()
	s.Replays.Forget()
}

// Replay sends again, through the phone and the route the app used, a GET or HEAD request
// the app made in work, with another path or query, carrying the app's own headers. The
// response is stored as a flow of the work marked replay and returned with its bodies.
func (s *Service) Replay(ctx context.Context, work string, id uint64, ch traffic.ReplayChange) (traffic.Flow, error) {
	orig, ok := s.Ring.Get(id)
	if !ok || work == "" || orig.Work != work || orig.Replay {
		return traffic.Flow{}, traffic.ErrReplayNoFlow
	}
	if !orig.Decrypted {
		if s.private(orig.Package, orig.UID) {
			return traffic.Flow{}, traffic.ErrReplayPrivate
		}
		return traffic.Flow{}, traffic.ErrReplayNotSaved
	}
	if orig.Method != http.MethodGet && orig.Method != http.MethodHead {
		return traffic.Flow{}, traffic.ErrReplayMethod
	}
	if st := s.Capture(ctx, orig.Package).State; st != CaptureOn && st != CaptureWindow {
		return traffic.Flow{}, traffic.ErrReplayPrivate
	}
	if s.Holds == nil || !s.Holds(orig.Package, work) {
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
	f, err := send(ctx, p.Request)
	if err != nil {
		return traffic.Flow{}, err
	}
	f.Package, f.Work, f.UID = orig.Package, work, p.Request.UID
	f.Host, f.Method, f.URL, f.Decrypted, f.Replay = p.Request.Host, p.Request.Method, p.Request.URL, true, true
	if f.Start.IsZero() {
		f.Start = start
	}
	id, read := s.keep(f)
	s.RecordFlow(f)
	if !read {
		return traffic.Flow{}, traffic.ErrReplayPrivate
	}
	if stored, ok := s.Ring.View(id); ok {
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
