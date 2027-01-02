package work

import (
	"context"
	"fmt"
	"time"

	"github.com/popcan-app/popcan/internal/slots"
)

const askAgain = "Ask again later with the same work: your place is kept."

func (s *Service) explain(ctx context.Context, q *Queued, need Need, pl place) {
	q.Reason, q.Next = pl.reason, askAgain
	if pl.why.Owner {
		q.Reason = "The owner took over the main screen and keeps it until they give it back."
		if !pl.why.Pinned {
			left := max(pl.why.Until.Sub(s.o.Now()), time.Second).Round(time.Second)
			q.FreeInMs = left.Milliseconds()
			q.Reason = fmt.Sprintf("The owner is using the main screen. It is free in %d s at most, unless they touch it again.", int(left.Seconds()))
		}
	}
	if !pl.why.Own {
		return
	}
	if app, shown := s.o.Slots.Shows(ctx, need.Apps); shown {
		q.Next = app + " is open on the main screen, and opening it on another display may take it away from there. " + askAgain
		return
	}
	q.own = true
	q.Next = "To go on now, call lease_request with own: true and the same apps and resources: a display of your own is free. " + askAgain
}

// Once is for a call whose work ends with it: there is no place in the queue to come back to.
func (q *Queued) Once() {
	q.Work, q.Next = "", "Call again later: this call kept no place."
	if q.own {
		q.Next += " To go on now, call lease_request with own: true and the apps you need, then this again with its work."
	}
}

// ForChat says which chat a work is for and when the owner last wrote there; zero when it was not the owner.
func (s *Service) ForChat(w *Work, chat string, asked time.Time) {
	w.mu.Lock()
	w.chat, w.asked = chat, asked
	w.mu.Unlock()
}

// SetChain says which automation a work belongs to (internal/opened), and the chat that does it, if one does. Without
// one somebody asked for it live.
func (w *Work) SetChain(chain, chat string) {
	w.mu.Lock()
	w.chain, w.chainChat = chain, chat
	w.mu.Unlock()
}

func (w *Work) Chain() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.chain
}

// ChainChat is the chat of the work's automation, also for a run that the chat started.
func (w *Work) ChainChat() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.chainChat
}

// Chat is the chat a work is for, if it is for one.
func (w *Work) Chat() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.chat
}

// InChain says whether a live work belongs to the automation.
func (s *Service) InChain(chain string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, w := range s.works {
		if w.Chain() == chain {
			return true
		}
	}
	return false
}

func (s *Service) waitsChanged(w *Work) {
	w.mu.Lock()
	chat := w.chat
	w.mu.Unlock()
	if chat != "" && s.o.Waits != nil {
		s.o.Waits(chat)
	}
}

// OwnerWait is a chat that waits because the owner uses the main screen: until Until, or until the owner gives it back.
type OwnerWait struct {
	Kept  bool
	Until time.Time
}

func (s *Service) chatWorks(chat string) []*Work {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*Work
	for _, id := range sortedKeys(s.works) {
		w := s.works[id]
		w.mu.Lock()
		if chat != "" && w.chat == chat {
			out = append(out, w)
		}
		w.mu.Unlock()
	}
	return out
}

func (s *Service) OwnerWait(chat string) (OwnerWait, bool) {
	for _, w := range s.chatWorks(chat) {
		s.mu.Lock()
		p := s.waits[w.ID]
		s.mu.Unlock()
		if p != nil {
			if why := s.place(p).why; why.Owner {
				return OwnerWait{Kept: why.Pinned, Until: why.Until}, true
			}
			continue
		}
		w.mu.Lock()
		h := w.lease
		w.mu.Unlock()
		if h == nil {
			continue
		}
		if l, ok := h.Lease(); ok && l.Paused && l.Display == slots.MainDisplay {
			return OwnerWait{Kept: true}, true
		}
	}
	return OwnerWait{}, false
}

// Give lets the work of a chat have the main screen the owner uses.
func (s *Service) Give(chat string) error {
	for _, w := range s.chatWorks(chat) {
		if s.o.Slots.Give(w.ID) != nil {
			continue
		}
		w.mu.Lock()
		w.asked = s.o.Now()
		w.mu.Unlock()
		return nil
	}
	return ErrNotFound
}
