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

// CardCall runs a tool for a card of this chat: only one the card names, with the agent's scopes, and only when
// whoever pressed the button holds the tool's scope too.
func (s *Service) CardCall(ctx context.Context, can func(scope string) bool, chat, item, tool string, args json.RawMessage) (toolbox.Result, error) {
	c, err := s.Get(ctx, chat)
	if err != nil {
		return toolbox.Result{}, err
	}
	shown, err := s.cardTool(ctx, chat, item)
	if err != nil {
		return toolbox.Result{}, err
	}
	t, ok := s.d.Box.Find(tool)
	if !ok || !slices.Contains(shown.Calls, tool) {
		return toolbox.Result{}, ErrCardTool
	}
	if !can(t.Scope) {
		return toolbox.Result{}, toolbox.ErrDenied
	}
	ctx, cancel := context.WithTimeout(ctx, ToolTimeout)
	defer cancel()
	return s.d.Box.Call(chatref.With(ctx, chatref.Ref{Chat: c.ID, Agent: CallerLabel}), s.Caller(s.d.Settings(ctx)), tool, args)
}

// cardTool finds the card of the tool call with this item id ("seq.index", as in View).
func (s *Service) cardTool(ctx context.Context, chat, item string) (toolbox.CardSpec, error) {
	seqText, at, _ := strings.Cut(item, ".")
	seq, err := strconv.ParseInt(seqText, 10, 64)
	if err != nil {
		return toolbox.CardSpec{}, ErrNotFound
	}
	index, err := strconv.Atoi(at)
	if err != nil {
		return toolbox.CardSpec{}, ErrNotFound
	}
	rows, err := s.d.Q.ListAgentMessages(ctx, chat)
	if err != nil {
		return toolbox.CardSpec{}, ErrStorage
	}
	var use Block
	for _, r := range rows {
		if r.Seq < seq {
			continue
		}
		blocks := decodeBlocks(r.Content)
		if r.Seq == seq {
			if index < 0 || index >= len(blocks) || blocks[index].Type != BlockToolUse {
				return toolbox.CardSpec{}, ErrNotFound
			}
			use = blocks[index]
			continue
		}
		for _, b := range blocks {
			if b.Type != BlockToolResult || use.ID == "" || b.ToolUseID != use.ID {
				continue
			}
			t, ok := s.d.Box.Find(use.Name)
			if b.Card == nil || b.IsError || !ok || t.Card == nil {
				return toolbox.CardSpec{}, ErrNotFound
			}
			return *t.Card, nil
		}
	}
	return toolbox.CardSpec{}, ErrNotFound
}
