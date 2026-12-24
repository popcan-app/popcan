package agent

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/popcan-app/popcan/internal/chatref"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/toolbox"
)

var ErrCardTool = errors.New("agent: this card may not call that tool")

const (
	maxViewCards = 10
	maxOpenCards = 32
)

// ChatCard is what the panel draws for a tool call instead of its text.
type ChatCard struct {
	Name string          `json:"name"`
	Data json.RawMessage `json:"data" doc:"The card's data, as MCP clients get it in structuredContent; untrusted"`
}

func cardOf(res toolbox.Result) *ChatCard {
	if res.Card == nil {
		return nil
	}
	return &ChatCard{Name: res.Card.Name, Data: res.Card.Data}
}

func keepLatestCards(items []ChatItem) {
	n := 0
	for _, it := range slices.Backward(items) {
		if it.Tool == nil || it.Tool.Card == nil {
			continue
		}
		if n++; n > maxViewCards {
			it.Tool.Card = nil
		}
	}
}

// cardLog holds the cards of an external agent's calls until its output names the call. The card comes from
// the call Popcan ran, never from what the agent says about it.
type cardLog struct {
	mu  sync.Mutex
	log []loggedCard
}

type loggedCard struct {
	name string
	args json.RawMessage
	card *ChatCard
}

func (l *cardLog) add(name string, args json.RawMessage, c *ChatCard) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.log) == maxOpenCards {
		l.log = l.log[1:]
	}
	l.log = append(l.log, loggedCard{name, slices.Clone(args), c})
}

func (l *cardLog) take(name string, args json.RawMessage) *ChatCard {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i, c := range l.log {
		if c.name == name && sameJSON(c.args, args) {
			l.log = slices.Delete(l.log, i, i+1)
			return c.card
		}
	}
	return nil
}

func sameJSON(a, b json.RawMessage) bool {
	var x, y any
	return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && reflect.DeepEqual(x, y)
}

// reads is whether a tool changes nothing.
func (s *Service) reads(tool string) bool {
	t, ok := s.d.Box.Find(tool)
	return ok && !t.Mutates
}

// CardCall runs a tool for a card of this chat: only one the card names, with the scopes that both the agent
// and whoever pressed the button hold.
func (s *Service) CardCall(ctx context.Context, can func(scope string) bool, chat, item, tool string, args json.RawMessage) (toolbox.Result, error) {
	c, err := s.Get(ctx, chat)
	if err != nil {
		return toolbox.Result{}, err
	}
	shown, err := s.cardTool(ctx, chat, item)
	if err != nil {
		return toolbox.Result{}, err
	}
	if !slices.Contains(shown.Calls, tool) {
		return toolbox.Result{}, ErrCardTool
	}
	conn, err := s.pick(ctx, c.Connection)
	caller := s.callerOf(ctx, s.d.Settings(ctx), c, err == nil && conn.Kind == KindExternal)
	caller.Unattended = false
	agentCan := caller.Can
	caller.Can = func(scope string) bool { return agentCan(scope) && can(scope) }
	ctx, cancel := context.WithTimeout(ctx, ToolTimeout)
	defer cancel()
	return s.d.Box.Call(chatref.With(ctx, chatref.Ref{Chat: c.ID, Agent: caller.Label, Client: caller.Client}), caller, tool, args)
}

// cardTool finds the card of the tool call with this item id.
func (s *Service) cardTool(ctx context.Context, chat, item string) (toolbox.CardSpec, error) {
	use, res, err := s.callOf(ctx, chat, item)
	if err != nil {
		return toolbox.CardSpec{}, err
	}
	t, ok := s.d.Box.Find(use.Name)
	if res.Card == nil || res.IsError || !ok || t.Card == nil {
		return toolbox.CardSpec{}, ErrNotFound
	}
	return *t.Card, nil
}

// callOf finds a tool call by its item id ("seq.index", as in View) and what the tool returned.
func (s *Service) callOf(ctx context.Context, chat, item string) (use, result Block, err error) {
	seqText, at, _ := strings.Cut(item, ".")
	seq, err := strconv.ParseInt(seqText, 10, 64)
	if err != nil {
		return use, result, ErrNotFound
	}
	index, err := strconv.Atoi(at)
	if err != nil {
		return use, result, ErrNotFound
	}
	rows, err := s.messagesFrom(ctx, chat, seq)
	if err != nil {
		return use, result, err
	}
	if len(rows) == 0 || rows[0].Seq != seq {
		return use, result, ErrNotFound
	}
	blocks := decodeBlocks(rows[0].Content)
	if index < 0 || index >= len(blocks) || blocks[index].Type != BlockToolUse || blocks[index].ID == "" {
		return use, result, ErrNotFound
	}
	use = blocks[index]
	// Some models give calls of one message the same id; their results come in the order of the calls.
	before := 0
	for _, b := range blocks[:index] {
		if b.Type == BlockToolUse && b.ID == use.ID {
			before++
		}
	}
	for rows = rows[1:]; ; {
		for _, r := range rows {
			seq = r.Seq
			for _, b := range decodeBlocks(r.Content) {
				switch {
				case r.Role == "user" && b.Type == BlockText && strings.TrimSpace(b.Text) != "":
					return use, result, ErrNotFound
				case b.Type != BlockToolResult || b.ToolUseID != use.ID:
				case before > 0:
					before--
				default:
					return use, b, nil
				}
			}
		}
		if rows, err = s.messagesFrom(ctx, chat, seq+1); err != nil {
			return use, result, err
		}
		if len(rows) == 0 {
			return use, result, ErrNotFound
		}
	}
}

// messagesFrom reads a few messages: a result comes soon after its call, and those behind it may hold large images.
func (s *Service) messagesFrom(ctx context.Context, chat string, seq int64) ([]db.AgentMessage, error) {
	rows, err := s.d.Q.ListAgentMessagesFrom(ctx, db.ListAgentMessagesFromParams{ChatID: chat, Seq: seq, Limit: 4})
	if err != nil {
		return nil, ErrStorage
	}
	return rows, nil
}
