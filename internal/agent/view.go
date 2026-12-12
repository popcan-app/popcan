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
	maxOutputBytes = 8 << 10
)

type ChatToolCall struct {
	Name    string          `json:"name"`
	Status  string          `json:"status" enum:"ok,error,running"`
	Summary string          `json:"summary,omitempty"`
	Args    json.RawMessage `json:"args,omitempty"`
	Output  string          `json:"output,omitempty" doc:"The text the tool returned, cleaned and capped at 8 KiB; untrusted, show it as plain text"`
	Cut     bool            `json:"cut,omitempty" doc:"The output was longer and was cut"`
	Images  int             `json:"images,omitempty" doc:"How many images the tool returned; they are not part of the view"`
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
	Device  string            `json:"device,omitempty" doc:"The device the chat works with: its picked device, else the device of its latest tool call that named one"`
	Display int               `json:"display" doc:"The display of that device the chat's latest call on it used, 0 by default"`
}

func toolOutput(b Block) (string, bool, int) {
	var parts []string
	images := 0
	for _, c := range b.Content {
		switch c.Type {
		case BlockText:
			parts = append(parts, c.Text)
		case BlockImage:
			images++
		}
	}
	joined := strings.Join(parts, "\n")
	out := textcap.Clean(joined, utf8.RuneCountInString(joined))
	if len(out) <= maxOutputBytes {
		return out, false, images
	}
	out = out[:maxOutputBytes]
	for !utf8.ValidString(out) {
		out = out[:len(out)-1]
	}
	return out, true, images
}

func deviceRef(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, c := range s {
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '-' && c != '_' && c != '.' {
			return false
		}
	}
	return true
}

type deviceArgs struct {
	Device  any `json:"device"`
	Display any `json:"display"`
}

func callTarget(in json.RawMessage) (string, int, bool) {
	var a deviceArgs
	if json.Unmarshal(in, &a) != nil {
		return "", 0, false
	}
	dev, ok := a.Device.(string)
	if !ok || !deviceRef(dev) {
		return "", 0, false
	}
	disp := 0
	if f, ok := a.Display.(float64); ok && f >= 0 && f <= 64 && f == float64(int(f)) {
		disp = int(f)
	}
	return dev, disp, true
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
	device, display := chat.Device, 0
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
				if dev, disp, ok := callTarget(b.Input); ok && (chat.Device == "" || dev == chat.Device) {
					device, display = dev, disp
				}
				items = append(items, ChatItem{ID: itemID, Role: "tool", At: r.CreatedAt, Tool: &ChatToolCall{Name: b.Name, Status: "running", Args: capArgs(b.Input)}})
			case b.Type == BlockToolResult:
				if at, ok := tools[b.ToolUseID]; ok {
					t := items[at].Tool
					t.Status, t.Summary = "ok", summarize(b)
					t.Output, t.Cut, t.Images = toolOutput(b)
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
	v := ChatView{Chat: chat, Items: items, Pending: []inbox.InboxItem{}, Device: device, Display: display}
	if s.d.Inbox != nil {
		if p, err := s.d.Inbox.PendingForChat(ctx, id); err == nil {
			v.Pending = p
		}
	}
	return v, nil
}

func (s *Service) HideOutputs(v *ChatView, can func(scope string) bool) {
	for _, it := range v.Items {
		if it.Tool == nil || (it.Tool.Output == "" && it.Tool.Images == 0) {
			continue
		}
		if t, ok := s.d.Box.Find(it.Tool.Name); (ok && can(t.Scope)) || (!ok && can("*")) {
			continue
		}
		it.Tool.Output, it.Tool.Cut, it.Tool.Images = "", false, 0
	}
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
