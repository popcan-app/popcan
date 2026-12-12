package agent

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/shell"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	maxItemText    = 20000
	maxArgsBytes   = 2000
	maxSummaryText = 160
)

type ChatToolCall struct {
	Name    string          `json:"name"`
	Status  string          `json:"status" enum:"ok,error,running"`
	Summary string          `json:"summary,omitempty"`
	Args    json.RawMessage `json:"args,omitempty"`
}

type ChatItem struct {
	ID   string        `json:"id"`
	Role string        `json:"role" enum:"you,agent,tool"`
	Text string        `json:"text,omitempty"`
	Tool *ChatToolCall `json:"tool,omitempty"`
	At   int64         `json:"at"`
}

type ChatView struct {
	Chat    Chat              `json:"chat"`
	Items   []ChatItem        `json:"items"`
	Pending []inbox.InboxItem `json:"pending" doc:"Approvals and questions of this chat that wait for the owner, oldest first"`
}

func summarize(b Block) string {
	for _, c := range b.Content {
		switch c.Type {
		case BlockText:
			if t := textcap.Line(c.Text, maxSummaryText); t != "" {
				return t
			}
		case BlockImage:
			return "image"
		}
	}
	return ""
}

func capArgs(in json.RawMessage) json.RawMessage {
	if len(in) == 0 || !json.Valid(in) {
		return nil
	}
	if len(in) <= maxArgsBytes {
		return in
	}
	s := string(in[:maxArgsBytes])
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	b, _ := json.Marshal(s + "…")
	return b
}

func (s *Service) View(ctx context.Context, id string) (ChatView, error) {
	chat, err := s.Get(ctx, id)
	if err != nil {
		return ChatView{}, err
	}
	rows, err := s.d.Q.ListAgentMessages(ctx, id)
	if err != nil {
		return ChatView{}, ErrStorage
	}
	items := []ChatItem{}
	tools := map[string]int{}
	for _, r := range rows {
		var blocks []Block
		if json.Unmarshal([]byte(r.Content), &blocks) != nil {
			continue
		}
		for i, b := range blocks {
			itemID := strconv.FormatInt(r.Seq, 10) + "." + strconv.Itoa(i)
			switch {
			case b.Type == BlockText && strings.TrimSpace(b.Text) != "":
				role := "agent"
				if r.Role == "user" {
					role = "you"
				}
				items = append(items, ChatItem{ID: itemID, Role: role, Text: textcap.Clean(b.Text, maxItemText), At: r.CreatedAt})
			case b.Type == BlockToolUse:
				tools[b.ID] = len(items)
				items = append(items, ChatItem{ID: itemID, Role: "tool", At: r.CreatedAt, Tool: &ChatToolCall{Name: b.Name, Status: "running", Args: capArgs(b.Input)}})
			case b.Type == BlockToolResult:
				if at, ok := tools[b.ToolUseID]; ok {
					t := items[at].Tool
					t.Status, t.Summary = "ok", summarize(b)
					if b.IsError {
						t.Status = "error"
					}
				}
			}
		}
	}
	if chat.Status != StatusRunning {
		for _, it := range items {
			if it.Tool != nil && it.Tool.Status == "running" {
				it.Tool.Status = "error"
			}
		}
	}
	v := ChatView{Chat: chat, Items: items, Pending: []inbox.InboxItem{}}
	if s.d.Inbox != nil {
		if p, err := s.d.Inbox.PendingForChat(ctx, id); err == nil {
			v.Pending = p
		}
	}
	return v, nil
}

func (s *Service) Contribute(_ context.Context, st *shell.Status) {
	for _, l := range s.Live() {
		steps := make([]shell.Step, 0, len(l.Steps))
		for i, label := range l.Steps {
			steps = append(steps, shell.Step{ID: strconv.Itoa(i), Label: label})
		}
		st.Activity.Live = append(st.Activity.Live, shell.Run{ID: l.Chat.ID, Skill: l.Chat.Title, Agent: CallerLabel, Device: l.Chat.Device, DeviceID: l.Chat.Device, Steps: steps, Status: "running"})
		st.Running++
	}
	if n := len(s.Live()); n > 0 {
		st.Agents++
	}
}
