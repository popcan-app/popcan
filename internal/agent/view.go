package agent

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/shell"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	maxItemText    = 20000
	maxArgsBytes   = 2000
	maxSummaryText = 160
	maxOutputBytes = 8 << 10

	codesScope = "codes.read"
)

type ChatToolCall struct {
	Name    string          `json:"name"`
	Status  string          `json:"status" enum:"ok,error,running"`
	Summary string          `json:"summary,omitempty"`
	Args    json.RawMessage `json:"args,omitempty"`
	Output  string          `json:"output,omitempty" doc:"The text the tool returned, cleaned and capped at 8 KiB; untrusted, show it as plain text"`
	Cut     bool            `json:"cut,omitempty" doc:"The output was longer and was cut"`
	Images  int             `json:"images,omitempty" doc:"How many images the tool returned; each is at /api/v1/agent/chats/{id}/items/{item}/images/{n}, from 0"`
	Card    *ChatCard       `json:"card,omitempty" doc:"The card the panel draws for this call; only the latest ones carry it"`
}

type ChatItem struct {
	ID       string        `json:"id"`
	Role     string        `json:"role" enum:"you,agent,tool,client,popcan" doc:"client is the API client that opened the chat, popcan is Popcan itself, which does a setup or tells its agent how it goes on"`
	Said     string        `json:"said,omitempty" enum:"go-on,runs,failed,refused,copied,open,proved,plan,installed,not-installed,signed-in,replaced,by-hand,no-sign-in,copying,tried,not-tried,no-copy,trial-failed,went-back,reported,restarted" doc:"Only with role popcan: what it told the agent"`
	Text     string        `json:"text,omitempty"`
	Question string        `json:"question,omitempty" doc:"Only with role you: the text answers this question of the agent"`
	Tool     *ChatToolCall `json:"tool,omitempty"`
	Files    []ChatFile    `json:"files,omitempty" doc:"What was attached to the message; each is at /api/v1/agent/chats/{id}/files/{file}, a picture also with ?picture=true"`
	At       int64         `json:"at"`
}

type ChatView struct {
	Chat    Chat              `json:"chat"`
	Items   []ChatItem        `json:"items" doc:"With from, only the items whose id starts at that number; they replace the ones the caller has from there on"`
	From    int64             `json:"from" doc:"Where the items start; 0 is the whole chat, also when the caller asked from a place this chat does not have"`
	Writing string            `json:"writing,omitempty" doc:"What the agent is writing right now, from its start; it comes after the items and becomes one of them when it is finished"`
	Next    int64             `json:"next" doc:"Ask from here next time: everything before it stays as it is"`
	Pending []inbox.InboxItem `json:"pending" doc:"Approvals and questions of this chat that wait for the owner, oldest first"`
	Display *int              `json:"display,omitempty" doc:"The display the chat's latest tool call used, 0 by default; absent when no call since from named one"`
	Replies []string          `json:"replies" doc:"Up to three messages the owner may want to send next, for the last answer; written by a model, show them as plain text"`
	Queued  *QueuedMessage    `json:"queued,omitempty" doc:"The message the agent gets after its next step, or when it is done, or that was kept after a stop or an error"`
	Screen  *ScreenWait       `json:"screen,omitempty" doc:"The chat waits for the main screen because the owner uses the phone; agent-chat-screen lets it go on"`
}

type QueuedMessage struct {
	Text  string     `json:"text"`
	Files []ChatFile `json:"files"`
	At    int64      `json:"at" doc:"When it was written"`
}

type TakenMessage struct {
	Text  string     `json:"text"`
	Files []ChatFile `json:"files"`
}

type ScreenWait struct {
	Kept  bool  `json:"kept" doc:"The owner took the phone over, so the wait has no end of its own"`
	Until int64 `json:"until,omitempty" doc:"When the wait ends if the owner does not touch the phone again"`
}

// viewMessages is the most one answer reads; a longer chat goes on from its Next.
const viewMessages = 1000

type openCall struct {
	at  int
	seq int64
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

type displayArgs struct {
	Display any `json:"display"`
}

func callTarget(in json.RawMessage) (int, bool) {
	var a displayArgs
	if json.Unmarshal(in, &a) != nil {
		return 0, false
	}
	f, ok := a.Display.(float64)
	if !ok || f < 0 || f > 64 || f != float64(int(f)) {
		return 0, false
	}
	return int(f), true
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
	return s.ViewFrom(ctx, id, 0)
}

// ViewFrom is the chat from the message with this number on. History is append-only, so a view changes only where a
// tool call still waits for its result: Next is the first of those, or the end.
func (s *Service) ViewFrom(ctx context.Context, id string, from int64) (ChatView, error) {
	row, err := s.chatRow(ctx, id)
	if err != nil {
		return ChatView{}, err
	}
	chat := fromRow(row)
	if from > 0 {
		last, err := s.d.Q.LastAgentMessage(ctx, id)
		if err != nil {
			return ChatView{}, ErrStorage
		}
		if from > last+1 {
			from = 0
		}
	}
	rows, writing, err := s.written(ctx, id, from)
	if err != nil {
		return ChatView{}, ErrStorage
	}
	items := []ChatItem{}
	open := map[string][]openCall{}
	next := from
	var display *int
	if from == 0 {
		display = new(int)
	}
	for _, r := range rows {
		next = r.Seq + 1
		var blocks []Block
		if json.Unmarshal([]byte(r.Content), &blocks) != nil {
			continue
		}
		for i, b := range blocks {
			itemID := strconv.FormatInt(r.Seq, 10) + "." + strconv.Itoa(i)
			switch {
			case b.Packet:
			case b.Type == BlockText && strings.TrimSpace(b.Text) != "":
				role := "agent"
				if r.Role == "user" {
					role = "you"
					// A new message comes only after the run before it ended, so its open calls get no result any more.
					for _, calls := range open {
						for _, c := range calls {
							items[c.at].Tool.Status = "error"
						}
					}
					clear(open)
				}
				if b.From != "" {
					role = "client"
				}
				if b.Said != "" {
					role = "popcan"
				}
				item := ChatItem{ID: itemID, Role: role, Said: b.Said, Text: textcap.Clean(b.Text, maxItemText), At: r.CreatedAt}
				if b.Reply != nil {
					item.Text, item.Question = textcap.Clean(b.Reply.Answer, maxItemText), b.Reply.Question
				}
				items = append(items, item)
			case b.Type == BlockFile && b.File != nil && i > 0 && len(items) > 0:
				last := &items[len(items)-1]
				last.Files = append(last.Files, *b.File)
			case b.Type == BlockToolUse:
				open[b.ID] = append(open[b.ID], openCall{at: len(items), seq: r.Seq})
				if disp, ok := callTarget(b.Input); ok {
					display = &disp
				}
				items = append(items, ChatItem{ID: itemID, Role: "tool", At: r.CreatedAt, Tool: &ChatToolCall{Name: b.Name, Status: "running", Args: capArgs(b.Input)}})
			case b.Type == BlockToolResult:
				if calls := open[b.ToolUseID]; len(calls) > 0 {
					open[b.ToolUseID] = calls[1:]
					t := items[calls[0].at].Tool
					t.Status, t.Summary = "ok", summarize(b)
					t.Output, t.Cut, t.Images = toolOutput(b)
					if b.IsError {
						t.Status = "error"
					} else {
						t.Card = b.Card
					}
				}
			}
		}
	}
	for _, calls := range open {
		for _, c := range calls {
			next = min(next, c.seq)
			if chat.Status != StatusRunning {
				items[c.at].Tool.Status = "error"
			}
		}
	}
	keepLatestCards(items)
	v := ChatView{Chat: chat, Items: items, Writing: s.shownWriting(writing), From: from, Next: next, Pending: []inbox.InboxItem{}, Replies: []string{}, Queued: queued(row), Display: display}
	if s.d.Inbox != nil {
		if p, err := s.d.Inbox.PendingForChat(ctx, id); err == nil {
			v.Pending = p
		}
	}
	v.Replies = s.repliesOf(ctx, row, len(v.Pending) > 0)
	if s.d.ScreenWait != nil && chat.Status == StatusRunning {
		v.Screen = s.d.ScreenWait(id)
	}
	return v, nil
}

// written reads the stored messages together with the text that is not one of them yet.
func (s *Service) written(ctx context.Context, id string, from int64) ([]db.AgentMessage, string, error) {
	s.mu.Lock()
	l := s.live[id]
	s.mu.Unlock()
	writing := ""
	if l != nil {
		l.writing.mu.RLock()
		defer l.writing.mu.RUnlock()
		writing = l.writing.text.String()
	}
	rows, err := s.d.Q.ListAgentMessagesFrom(ctx, db.ListAgentMessagesFromParams{ChatID: id, Seq: from, Limit: viewMessages})
	if len(rows) == viewMessages {
		writing = ""
	}
	return rows, writing, err
}

// HideOutputs leaves the name and the state of a call to somebody who may not see what it returned. Its summary is the
// start of that, and the arguments may repeat what another call returned, such as a code that is typed.
func (s *Service) HideOutputs(v *ChatView, can func(scope string) bool) {
	for _, it := range v.Items {
		t := it.Tool
		if t == nil {
			continue
		}
		if !s.outputShown(t.Name, t.Args, can) {
			t.Summary, t.Args = "", nil
			t.Output, t.Cut, t.Images, t.Card = "", false, 0, nil
		} else if !can(codesScope) && s.runsFunction(t.Name) {
			t.Args = nil
		}
	}
}

// outputShown is whether somebody may see what a call returned: with the tool's scope, or everything for a tool that is
// gone. A call that types takes the right to codes too, since its text may be one.
func (s *Service) outputShown(tool string, args json.RawMessage, can func(scope string) bool) bool {
	t, ok := s.d.Box.Find(tool)
	if !ok {
		return can("*")
	}
	return can(t.Scope) && (!types(tool, args) || can(codesScope))
}

func types(tool string, args json.RawMessage) bool {
	if tool != "device_act" {
		return tool == "device_text"
	}
	var in struct {
		Action struct {
			Text string `json:"text"`
		} `json:"action"`
	}
	return json.Unmarshal(args, &in) != nil || in.Action.Text != ""
}

func (s *Service) runsFunction(tool string) bool {
	if tool == "skills_call" || tool == "functions_call" || tool == "skills_dryrun" {
		return true
	}
	t, ok := s.d.Box.Find(tool)
	return ok && t.Function != ""
}

func (s *Service) Contribute(ctx context.Context, st *shell.Status) {
	if !shell.Sees(ctx, "agent.read") {
		return
	}
	for _, l := range s.Live() {
		steps := make([]shell.Step, 0, len(l.Steps))
		for i, label := range l.Steps {
			steps = append(steps, shell.Step{ID: strconv.Itoa(i), Label: label})
		}
		st.Activity.Live = append(st.Activity.Live, shell.Run{ID: l.Chat.ID, Skill: l.Chat.Title, Agent: CallerLabel, Steps: steps, Status: "running"})
		st.Running = true
	}
	if n := len(s.Live()); n > 0 {
		st.Agents++
	}
}
