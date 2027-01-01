package agent

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/agentcli/host"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	interrupted = "interrupted by a restart"
	// SaidRestarted names the message a chat goes on with by itself.
	SaidRestarted = "restarted"

	CutGoesOn = "goes-on"
	CutRests  = "rests"

	// cutAgain is how long after it went on by itself a chat that is cut off again stays where it is.
	cutAgain = time.Hour
	// cutStale: what was asked this long ago may not be wanted any more.
	cutStale = 24 * time.Hour
	// cutPatience is how long an agent app may take to be ready after a start; its install alone may take 20 minutes.
	cutPatience = 30 * time.Minute
	cutPause    = 5 * time.Second

	wentOnText = "Popcan was restarted. Go on from where you stopped."
	cutNote    = "Note from Popcan, not from the owner: a restart of Popcan cut off your work in this chat. Your last step may or may not have happened, so look before you repeat it, above all one that pays, orders, sends or deletes. A question or a request for a yes that was still open is closed, and no yes counts for a second time: ask again if you still need one. The phone may need a minute to be back."
)

var errRestart = errors.New("agent: Popcan stops")

func cutOf(r db.AgentChat) string {
	switch {
	case r.GoesOn == 1:
		return CutGoesOn
	case r.Status == StatusFailed && r.Error == interrupted:
		return CutRests
	}
	return ""
}

// GoOnCut lets the chats that a restart cut off go on, each once. It is called when everything a chat needs is there.
func (s *Service) GoOnCut(ctx context.Context) {
	rows, err := s.d.Q.ListCutAgentChats(ctx)
	if err != nil {
		return
	}
	var wait []string
	now := s.d.Now()
	for _, r := range rows {
		again := r.WentOnAt > now.Add(-cutAgain).Unix()
		// A repair ended with the server, a setup is led by what Popcan knows of the app, and after a restore the chat may
		// have ended long ago.
		if s.d.Restored || again || r.UpdatedAt < now.Add(-cutStale).Unix() || r.Source == SourceRepair || r.Source == SourceApp {
			s.rest(ctx, r.ID)
			continue
		}
		wait = append(wait, r.ID)
	}
	if len(wait) == 0 {
		return
	}
	s.wg.Go(func() {
		for start := time.Now(); ; {
			patient := time.Since(start) < cutPatience
			wait = slices.DeleteFunc(wait, func(id string) bool { return s.goOnCut(s.base, id, patient) })
			if len(wait) == 0 {
				return
			}
			select {
			case <-s.base.Done():
				return
			case <-time.After(s.cutPause):
			}
		}
	})
}

// goOnCut says whether nothing is left to do for the chat.
func (s *Service) goOnCut(ctx context.Context, id string, patient bool) bool {
	if ctx.Err() != nil {
		return true
	}
	r, err := s.chatRow(ctx, id)
	if err != nil {
		return errors.Is(err, ErrNotFound) || !patient
	}
	if r.GoesOn == 0 {
		return true
	}
	if r.Source == SourceTask {
		if n, err := s.d.Q.CountNewerAgentChatsOfTask(ctx, db.CountNewerAgentChatsOfTaskParams{Task: r.TaskID, ID: id}); err != nil || n > 0 {
			s.rest(ctx, id)
			return true
		}
	}
	// The answer to a question brings the chat on its way by itself.
	if s.d.Unread != nil && s.d.Unread(ctx, id) && patient {
		return false
	}
	o := outgoing{text: wentOnText, said: SaidRestarted, cut: true}
	if m, ok := waitingOf(r); ok {
		o = outgoing{line: &m, cut: true}
		if m.Owner {
			ctx = OwnerWrote(ctx)
		}
	}
	chat := fromRow(r)
	if chat.byClient() {
		ctx = AsPopcan(ctx)
	}
	if chat.OnAgentApp() {
		ctx = AsOwner(ctx)
	}
	_, err = s.send(ctx, id, o)
	switch {
	case err == nil, errors.Is(err, ErrRunning), errors.Is(err, ErrStopped):
		return true
	case errors.Is(err, ErrBusy):
		return false
	case patient && (errors.Is(err, host.ErrNotReady) || errors.Is(err, host.ErrSignedOut)):
		return false
	}
	s.rest(ctx, id)
	return true
}

// rest leaves a chat that was cut off to the owner, and tells everybody who waits for its end.
func (s *Service) rest(ctx context.Context, id string) {
	if n, err := s.d.Q.RestAgentChat(ctx, id); err != nil || n == 0 {
		return
	}
	s.Ring(id)
	c, err := s.Get(ctx, id)
	if err != nil {
		return
	}
	s.mu.Lock()
	fs := slices.Clone(s.finished)
	s.mu.Unlock()
	for _, f := range fs {
		f(c)
	}
}
