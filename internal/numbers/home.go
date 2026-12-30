package numbers

import (
	"context"
	"crypto/sha256"
	"fmt"
	"time"

	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/telephony"
	"github.com/popcan-app/popcan/internal/telephony/fritzbox"
)

const (
	homeEvery = 5 * time.Second
	homeSlow  = time.Minute
	// homeBack is how far back a box is read: an SMS that was on its way for days has the time it was sent. It is less
	// than telephony.Relisted, so that a deleted message does not return.
	homeBack = 7 * 24 * time.Hour
	// homeNotes is how often a poll that found nothing new is noted.
	homeNotes = time.Minute
)

// homeSeen is what the frequent poll of one account remembers, so that a list without news writes nothing.
type homeSeen struct {
	lists map[string][sha256.Size]byte
	said  string
	pause time.Duration

	saidAt, next time.Time
}

func listSum(msgs []telephony.Message) [sha256.Size]byte {
	h := sha256.New()
	for _, m := range msgs {
		_, _ = fmt.Fprintf(h, "%q %q %d\n", m.RemoteID, m.From, m.At.Unix())
	}
	return [sha256.Size]byte(h.Sum(nil))
}

func (h *homeSeen) same(line string, msgs []telephony.Message) bool {
	if h == nil {
		return false
	}
	sum, ok := h.lists[line]
	return ok && sum == listSum(msgs)
}

func (h *homeSeen) keep(line string, msgs []telephony.Message) {
	if h != nil {
		h.lists[line] = listSum(msgs)
	}
}

// pollSaid notes how a poll went; a frequent one only when that changed, or now and then.
func (s *Service) pollSaid(ctx context.Context, a db.TelAccount, code string, seen *homeSeen) {
	now := s.now()
	if seen != nil && a.Error == code && seen.said == code && now.Sub(seen.saidAt) < homeNotes {
		return
	}
	if err := s.st.Q.TelAccountSetError(ctx, db.TelAccountSetErrorParams{Error: code, CheckedAt: now.Unix(), ID: a.ID}); err == nil && seen != nil {
		seen.said, seen.saidAt = code, now
	}
}

// pollHome reads the boxes in the home network whose turn it is. One that does not answer is asked less and less often.
func (s *Service) pollHome(ctx context.Context, boxes map[string]*homeSeen) {
	accs, err := s.st.Q.TelAccountList(ctx)
	if err != nil {
		return
	}
	here := map[string]bool{}
	var lines []db.TelLine
	for _, a := range accs {
		p, ok := s.providers[a.Provider].(telephony.Poller)
		if !ok || a.Provider != fritzbox.Kind {
			continue
		}
		here[a.ID] = true
		seen := boxes[a.ID]
		if seen == nil {
			seen = &homeSeen{lists: map[string][sha256.Size]byte{}}
			boxes[a.ID] = seen
		}
		if s.now().Before(seen.next) {
			continue
		}
		if lines == nil {
			if lines, err = s.st.Q.TelLineList(ctx); err != nil {
				return
			}
		}
		if s.pollAccount(ctx, a, p, lines, seen) == "" {
			seen.pause, seen.next = 0, time.Time{}
			continue
		}
		seen.pause = min(max(2*seen.pause, 2*homeEvery), homeSlow)
		seen.next = s.now().Add(seen.pause)
	}
	for id := range boxes {
		if !here[id] {
			delete(boxes, id)
		}
	}
}

// RunHome polls boxes in the home network every few seconds, because they call nobody when an SMS comes.
func (s *Service) RunHome(ctx context.Context) {
	t := time.NewTicker(homeEvery)
	defer t.Stop()
	boxes := map[string]*homeSeen{}
	for {
		s.pollHome(ctx, boxes)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// AddNumbers gives an account lines for these numbers; one that is there keeps its name.
func (s *Service) AddNumbers(ctx context.Context, account string, nums []telephony.Number) error {
	return s.storeNumbers(ctx, account, nums)
}
