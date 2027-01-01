package agent

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	maxReplyQuestion = 1000
	maxWaitingAtOnce = MaxChats
)

// waitingMessage is a message that goes out after the agent's next step, or when it is done. Its files are claimed for the chat.
type waitingMessage struct {
	Text  string     `json:"text"`
	Files []ChatFile `json:"files,omitempty"`
	At    int64      `json:"at"`
	// Owner says that the owner's own session wrote it.
	Owner bool `json:"owner,omitempty"`

	stored string
}

func waitingOf(r db.AgentChat) (waitingMessage, bool) {
	var m waitingMessage
	if r.NextMessage == "" || json.Unmarshal([]byte(r.NextMessage), &m) != nil {
		return waitingMessage{}, false
	}
	m.stored = r.NextMessage
	return m, true
}

func queued(r db.AgentChat) *QueuedMessage {
	m, ok := waitingOf(r)
	if !ok {
		return nil
	}
	return &QueuedMessage{Text: m.Text, Files: append([]ChatFile{}, m.Files...), At: m.At}
}

// putNext lets a message wait. The caller holds s.mu, so the run that it waits for cannot end meanwhile.
func (s *Service) putNext(ctx context.Context, id string, m waitingMessage, att Attached) error {
	raw, err := json.Marshal(m)
	if err != nil {
		return ErrStorage
	}
	if err := s.claimFiles(ctx, id, att, m.Files); err != nil {
		return err
	}
	n, err := s.d.Q.PutAgentChatNext(ctx, db.PutAgentChatNextParams{NextMessage: string(raw), ID: id})
	if err != nil || n == 0 {
		s.releaseFiles(ctx, id, m.Files)
		if err != nil {
			return ErrStorage
		}
		return ErrNextFull
	}
	s.Ring(id)
	return nil
}

// take makes a message this run's own: it claims the files of a new one, or takes the one that waited out of the line.
func (s *Service) take(ctx context.Context, id string, o outgoing, files []ChatFile) error {
	if o.line == nil {
		return s.claimFiles(ctx, id, o.att, files)
	}
	return s.takeLine(ctx, id, *o.line)
}

func (s *Service) takeLine(ctx context.Context, id string, m waitingMessage) error {
	n, err := s.d.Q.TakeAgentChatNext(ctx, db.TakeAgentChatNextParams{ID: id, Message: m.stored})
	if err != nil {
		return ErrStorage
	}
	if n == 0 {
		return ErrNoNext
	}
	return nil
}

func (s *Service) giveBack(ctx context.Context, id string, o outgoing, files []ChatFile) {
	if o.line == nil {
		s.releaseFiles(ctx, id, files)
		return
	}
	_, _ = s.d.Q.PutAgentChatNext(context.WithoutCancel(ctx), db.PutAgentChatNextParams{NextMessage: o.line.stored, ID: id})
}

// TakeNext gives the message that waits in line back to whoever wrote it.
func (s *Service) TakeNext(ctx context.Context, id string) (TakenMessage, error) {
	r, err := s.chatRow(ctx, id)
	if err != nil {
		return TakenMessage{}, err
	}
	if _, err := mayWrite(ctx, fromRow(r)); err != nil {
		return TakenMessage{}, err
	}
	m, ok := waitingOf(r)
	if !ok {
		return TakenMessage{}, ErrNoNext
	}
	s.mu.Lock()
	err = ErrNoNext
	if l := s.live[id]; l == nil || l.given == nil {
		err = s.takeLine(ctx, id, m)
	}
	s.mu.Unlock()
	if err != nil {
		return TakenMessage{}, err
	}
	s.releaseFiles(ctx, id, m.Files)
	s.Ring(id)
	return TakenMessage{Text: m.Text, Files: append([]ChatFile{}, m.Files...)}, nil
}

// SendNext stops the run of a chat and sends the message that waits in line.
func (s *Service) SendNext(ctx context.Context, id string) (Chat, error) {
	r, err := s.chatRow(ctx, id)
	if err != nil {
		return Chat{}, err
	}
	chat := fromRow(r)
	if _, err := mayWrite(ctx, chat); err != nil {
		return Chat{}, err
	}
	if _, ok := waitingOf(r); !ok {
		return Chat{}, ErrNoNext
	}
	if err := s.Check(ctx, chat.Connection); err != nil {
		return Chat{}, err
	}
	s.mu.Lock()
	l := s.live[id]
	if l != nil {
		if now, err := s.d.Q.GetAgentChat(ctx, id); err != nil || now.NextMessage == "" || l.given != nil {
			// The agent got it just now.
			s.mu.Unlock()
			return s.Get(ctx, id)
		}
		l.cancel()
	}
	s.mu.Unlock()
	s.Stop(ctx, id)
	if l != nil {
		select {
		case <-l.settled:
		case <-ctx.Done():
			return Chat{}, ctx.Err()
		}
	}
	c, err := s.sendLine(context.WithoutCancel(ctx), id)
	if errors.Is(err, ErrNoNext) || errors.Is(err, ErrRunning) {
		// The run ended by itself just now, so the message went out without this call.
		return s.Get(ctx, id)
	}
	return c, err
}

// sendLine sends the message that waits in a chat that does nothing.
func (s *Service) sendLine(ctx context.Context, id string) (Chat, error) {
	r, err := s.chatRow(ctx, id)
	if err != nil {
		return Chat{}, err
	}
	m, ok := waitingOf(r)
	if !ok {
		return Chat{}, ErrNoNext
	}
	if m.Owner {
		ctx = OwnerWrote(ctx)
	}
	c, err := s.send(ctx, id, outgoing{line: &m})
	s.mu.Lock()
	if errors.Is(err, ErrBusy) {
		s.held[id] = true
	} else {
		delete(s.held, id)
	}
	s.mu.Unlock()
	return c, err
}

// goesOn says whether the message that waits in a chat may go out by itself: the last turn ended without a stop or an
// error, and the agent waits for no answer and has none to go on with.
func (s *Service) goesOn(ctx context.Context, r db.AgentChat) bool {
	if _, ok := waitingOf(r); !ok || r.Status != StatusIdle || r.Error != "" {
		return false
	}
	return !s.asksOwner(ctx, r.ID)
}

func (s *Service) asksOwner(ctx context.Context, id string) bool {
	if s.d.Unread != nil && s.d.Unread(ctx, id) {
		return true
	}
	if s.d.Inbox == nil {
		return false
	}
	p, err := s.d.Inbox.PendingForChat(ctx, id)
	return err != nil || len(p) > 0
}

// ended goes on after a run: with the message that waits in the chat, and with those of others that found no room.
func (s *Service) ended(c Chat) {
	s.mu.Lock()
	ids := []string{c.ID}
	for id := range s.held {
		if id != c.ID {
			ids = append(ids, id)
		}
	}
	s.mu.Unlock()
	for _, id := range ids {
		s.sendIfDone(s.base, id)
	}
	if c.Status == StatusIdle && c.Error == "" {
		s.hint(c.ID, false)
	}
}

func (s *Service) sendIfDone(ctx context.Context, id string) {
	if ctx.Err() != nil {
		return
	}
	r, err := s.chatRow(ctx, id)
	if err != nil || !s.goesOn(ctx, r) {
		s.mu.Lock()
		delete(s.held, id)
		s.mu.Unlock()
		return
	}
	_, _ = s.sendLine(ctx, id)
}

// sendWaiting sends what the server went down before it could.
func (s *Service) sendWaiting(ctx context.Context) {
	ids, err := s.d.Q.ListAgentChatsWithNext(ctx, maxWaitingAtOnce)
	if err != nil {
		return
	}
	for _, id := range ids {
		s.sendIfDone(ctx, id)
	}
}
