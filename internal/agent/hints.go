package agent

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/agentcli"
	"github.com/popcan-app/popcan/internal/agentcli/host"
	"github.com/popcan-app/popcan/internal/ai"
	"github.com/popcan-app/popcan/internal/chathints"
	"github.com/popcan-app/popcan/internal/modelhttp"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	// SourceHints is where the tokens of the small request after an answer are counted.
	SourceHints = "chat-hints"

	hintTimeout = time.Minute
	// repliesFresh is how old an answer may be to get replies when its chat is opened.
	repliesFresh  = 24 * time.Hour
	maxTitleTries = 3
	maxHintFails  = 3
)

// Extract asks a model for JSON of a shape (models.Router.Extract).
type Extract func(ctx context.Context, c ai.Caller, r ai.ExtractCall) (json.RawMessage, int64, error)

// hinting is a small request that goes on for a chat.
type hinting struct {
	cancel context.CancelFunc
	conn   string
	// external: it holds an agent app, which a chat that needs the room takes from it.
	external bool
	done     chan struct{}
}

// hintPlan is one small request. Without cli it goes to the router: to the role for quick work or, with conn, to the
// connection of the chat.
type hintPlan struct {
	chat   string
	want   chathints.Want
	seq    int64
	prompt string
	conn   string
	cli    string
	model  string
	// key is the connection and its model; what it fails is counted under it.
	key string
}

func (s *Service) hide(text string) string {
	if s.d.Hide == nil {
		return text
	}
	return s.d.Hide(text, false)
}

// hint names a chat and suggests replies to its last answer, in the background and without a word when it cannot.
// opened says that the owner opened the chat; else its turn has just ended.
func (s *Service) hint(id string, opened bool) {
	s.wg.Go(func() {
		p, ok := s.planHint(s.base, id, opened)
		if !ok {
			return
		}
		ctx, cancel := context.WithCancel(s.base)
		defer cancel()
		h := &hinting{cancel: cancel, conn: p.conn, done: make(chan struct{})}
		s.mu.Lock()
		if s.live[id] != nil || s.hints[id] != nil {
			s.mu.Unlock()
			return
		}
		s.hints[id] = h
		s.mu.Unlock()
		defer func() {
			s.mu.Lock()
			delete(s.hints, id)
			s.mu.Unlock()
			close(h.done)
		}()
		select {
		case s.hintSlot <- struct{}{}:
			defer func() { <-s.hintSlot }()
		case <-ctx.Done():
			return
		case <-time.After(s.hintTimeout):
			return
		}
		if !s.mayHint(ctx) || p.cli != "" && !s.roomForHint(h) {
			return
		}
		asking, done := context.WithTimeout(ctx, s.hintTimeout)
		defer done()
		got, err := s.askHint(asking, p)
		if errors.Is(ctx.Err(), context.Canceled) {
			return
		}
		s.keepHint(context.WithoutCancel(ctx), p, got, err)
	})
}

// roomForHint lets a small run of an agent app start only where a chat could.
func (s *Service) roomForHint(h *hinting) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	h.external = s.fits(Chat{}, false, true)
	return h.external
}

// dropHint ends the small request of a chat. The caller holds s.mu.
func (s *Service) dropHint(id string) {
	if h := s.hints[id]; h != nil {
		h.cancel()
	}
}

// makeRoom ends the small run of an agent app when a chat would not fit beside it. The caller holds s.mu.
func (s *Service) makeRoom(c Chat, owner, external bool) {
	for _, h := range s.hints {
		if h.external && !s.fitsBeside(c, owner, external, weight(true)) {
			h.cancel()
		}
	}
}

func (s *Service) planHint(ctx context.Context, id string, opened bool) (hintPlan, bool) {
	p := hintPlan{chat: id}
	st := s.d.Settings(ctx)
	if !st.Enabled || !st.Consent || !st.Hints || s.overBudget(ctx, st) {
		return p, false
	}
	r, err := s.chatRow(ctx, id)
	if err != nil || r.Source != SourceChat || r.Status != StatusIdle || r.Error != "" || r.NextMessage != "" || s.asksOwner(ctx, id) {
		return p, false
	}
	last, err := s.d.Q.LastAgentMessage(ctx, id)
	if err != nil {
		return p, false
	}
	p.want.Title = r.TitleBy == TitleFirst && r.TitleTries < maxTitleTries
	p.want.Replies = r.RepliesSeq != last && (opened || s.bells.Listens(id))
	if !p.want.Title && !p.want.Replies || !s.routeHint(ctx, r, &p) || !p.want.Title && !p.want.Replies {
		return p, false
	}
	s.mu.Lock()
	tired := s.hintFails[p.key] >= maxHintFails
	s.mu.Unlock()
	if tired {
		return p, false
	}
	rows, err := s.d.Q.ListAgentMessages(ctx, id)
	if err != nil {
		return p, false
	}
	message, answer, at := lastWords(rows)
	if message == "" || answer == "" || opened && s.d.Now().Sub(at) > repliesFresh {
		return p, false
	}
	p.seq, p.prompt = rows[len(rows)-1].Seq, chathints.Material(s.hide(message), s.hide(answer))
	return p, true
}

// routeHint picks who is asked: the owner's model for quick work, else what the chat itself runs on. It takes away what
// that one is not asked for.
func (s *Service) routeHint(ctx context.Context, r db.AgentChat, p *hintPlan) bool {
	role, err := s.d.Q.GetModelRole(ctx, string(ai.Fast))
	if err == nil {
		c, err := s.connectionRow(ctx, role.Connection)
		if err != nil {
			return false
		}
		p.key = c.ID + "\n" + role.Model + "\n" + c.Model
		return s.d.Extract != nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false
	}
	c, err := s.pick(ctx, r.Connection)
	if err != nil {
		return false
	}
	p.conn, p.model = c.ID, c.Model
	if c.Kind != KindExternal {
		// A server of the owner may keep one prompt in memory: a small request would make it read the chat again.
		p.want.Replies = p.want.Replies && (c.BaseUrl == "" || !modelhttp.Local(c.BaseUrl))
		p.key = c.ID + "\n" + c.Model
		return s.d.Extract != nil
	}
	if s.d.External == nil {
		return false
	}
	a, ok := s.d.External.Registry().Find(c.Provider)
	if !ok {
		return false
	}
	if st := s.d.External.Status(ctx, c.Provider); st.State != host.StateReady || st.LimitUntil > s.d.Now().Unix() {
		return false
	}
	i := a.Info()
	if i.OwnerOnly {
		return false
	}
	if !i.QuickReplies {
		p.want.Title, p.want.Replies = p.want.Title && r.TitleTries == 0, false
	}
	if i.Quick != "" {
		p.model = i.Quick
	}
	p.cli, p.key = c.Provider, c.ID+"\n"+p.model
	return true
}

// lastWords are the owner's last message and the answer a turn ended with. Both are empty when it ended otherwise.
func lastWords(rows []db.AgentMessage) (message, answer string, at time.Time) {
	for i, r := range slices.Backward(rows) {
		var said []string
		for _, b := range decodeBlocks(r.Content) {
			if b.Type != BlockText || strings.TrimSpace(b.Text) == "" {
				continue
			}
			if b.Reply != nil {
				b.Text = b.Reply.Question + "\n" + b.Reply.Answer
			}
			said = append(said, b.Text)
		}
		switch text := strings.Join(said, "\n"); {
		case i == len(rows)-1:
			if r.Role != "assistant" || text == "" {
				return "", "", time.Time{}
			}
			answer, at = text, time.Unix(r.CreatedAt, 0)
		case r.Role == "user" && text != "":
			return text, answer, at
		}
	}
	return "", "", time.Time{}
}

func (s *Service) mayHint(ctx context.Context) bool {
	st := s.d.Settings(ctx)
	return st.Enabled && st.Consent && st.Hints
}

func (s *Service) askHint(ctx context.Context, p hintPlan) (chathints.Hints, error) {
	raw, err := []byte(nil), error(nil)
	if p.cli != "" {
		raw, err = s.hintByCLI(ctx, p)
	} else {
		raw, _, err = s.d.Extract(ctx, ai.Caller{
			Popcan: SourceHints, Connection: p.conn,
			Consent: func(ctx context.Context, _ bool) bool { return s.mayHint(ctx) },
		}, ai.ExtractCall{
			Role: ai.Fast, System: chathints.Instructions(p.want), Prompt: p.prompt, MaxTokens: chathints.MaxTokens,
			Schema: chathints.Schema(p.want),
		})
	}
	if err != nil {
		return chathints.Hints{}, err
	}
	return chathints.Read(raw, p.want, s.hide)
}

// hintByCLI is one small run of the agent app: no tools, no conversation, nothing of the chat but the prompt.
func (s *Service) hintByCLI(ctx context.Context, p hintPlan) ([]byte, error) {
	var out strings.Builder
	turn := host.Turn{Quick: true, System: chathints.InText(p.want), Model: p.model, Prompt: p.prompt}
	err := s.d.External.Run(ctx, p.cli, turn, noTools{}, func(ev agentcli.Event) error {
		switch e := ev.(type) {
		case agentcli.Text:
			if out.Len()+len(e.Text) > chathints.MaxAnswer {
				return chathints.ErrShape
			}
			out.WriteString(e.Text)
		case agentcli.ToolUse:
			return chathints.ErrShape
		case agentcli.Usage:
			if s.d.Usage != nil {
				t := planTokens(p.cli, p.model, e)
				t.Source, t.SourceID = SourceHints, SourceHints
				_ = s.d.Usage.RecordTokens(context.WithoutCancel(ctx), t)
			}
		}
		return nil
	})
	return []byte(out.String()), err
}

// passing are errors that say nothing about the model and cost nothing, so the next answer asks again.
var passing = []error{ai.ErrBudget, ai.ErrBusy, ai.ErrConsent, ai.ErrUnset, ai.ErrExternal, ai.ErrKey, ai.ErrStorage, host.ErrLimited, host.ErrNotReady, host.ErrSignedOut, host.ErrUnavailable}

func (s *Service) keepHint(ctx context.Context, p hintPlan, got chathints.Hints, err error) {
	if slices.ContainsFunc(passing, func(e error) bool { return errors.Is(err, e) }) {
		return
	}
	s.mu.Lock()
	if err != nil {
		s.hintFails[p.key]++
	} else {
		delete(s.hintFails, p.key)
	}
	s.mu.Unlock()
	if p.want.Title {
		named := false
		if got.Title != "" {
			named, _ = s.name(ctx, p.chat, got.Title, TitleModel)
		}
		if !named {
			_ = s.d.Q.AddAgentChatTitleTry(ctx, p.chat)
		}
	}
	if p.want.Replies {
		// Also without any, so that the same answer is not asked about again.
		raw, _ := json.Marshal(append([]string{}, got.Replies...))
		n, err := s.d.Q.SetAgentChatReplies(ctx, db.SetAgentChatRepliesParams{Replies: string(raw), Seq: p.seq, ID: p.chat})
		if err == nil && n > 0 && len(got.Replies) > 0 {
			s.Ring(p.chat)
		}
	}
}

// repliesOf are the suggested replies of a chat, while they are of use.
func (s *Service) repliesOf(ctx context.Context, r db.AgentChat, waits bool) []string {
	out := []string{}
	if r.Replies == "[]" || r.Source != SourceChat || r.Status != StatusIdle || r.Error != "" || r.NextMessage != "" || waits || !s.d.Settings(ctx).Hints {
		return out
	}
	if last, err := s.d.Q.LastAgentMessage(ctx, r.ID); err != nil || last != r.RepliesSeq {
		return out
	}
	_ = json.Unmarshal([]byte(r.Replies), &out)
	return out
}
