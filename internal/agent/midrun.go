package agent

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/toolbox"
)

// looksBeforeNote: opening an app, going through its screens, finding the response behind them and reading a guide takes
// about 20 calls. After 25 the main part is there or something is missing.
const looksBeforeNote = 25

const lookNote = "\n\n[Popcan: %d steps of looking, and the owner has seen nothing yet. If you have the main part, put it where they see it now and tell them in a line or two. If not, tell them in one line what is missing. Then go on.]"

// looks counts the calls of a run since the owner last got something from it.
type looks struct {
	mu   sync.Mutex
	n    int
	next int
}

func (l *looks) told() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.n, l.next = 0, 0
}

func (l *looks) look() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.n++
}

// note is a reminder when one is due; each comes after three times as many calls as the one before.
func (l *looks) note() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.next = max(l.next, looksBeforeNote)
	if l.n < l.next {
		return ""
	}
	l.next = l.n * 3
	return fmt.Sprintf(lookNote, l.n)
}

// writes says whether a call leaves something the owner can see or that lasts, such as a card, a draft or a question.
func writes(t toolbox.Tool) bool {
	return t.Mutates && !strings.HasPrefix(t.Scope, "devices.") && t.Scope != "net.fetch"
}

func (j *job) looked(name string, failed bool) string {
	if s := j.l.chat.Source; s == SourceApp || s == SourceRepair {
		return ""
	}
	if t, ok := j.s.d.Box.Find(name); ok && !failed && writes(t) {
		j.looks.told()
		return ""
	}
	j.looks.look()
	return j.looks.note()
}

// given is a message of the owner that an external agent got in the answer of a tool. It leaves the line once the chat
// has that answer.
type given struct {
	m    waitingMessage
	text string
}

func (m waitingMessage) blocks() []Block {
	out := []Block{{Type: BlockText, Text: m.Text}}
	for _, f := range m.Files {
		out = append(out, Block{Type: BlockFile, File: &f})
	}
	return out
}

// takeWord takes the message that waits in the chat into the run that goes on.
func (j *job) takeWord(ctx context.Context) (waitingMessage, bool) {
	s, id := j.s, j.l.chat.ID
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil {
		return waitingMessage{}, false
	}
	r, err := s.d.Q.GetAgentChat(ctx, id)
	if err != nil {
		return waitingMessage{}, false
	}
	m, ok := waitingOf(r)
	if !ok || s.takeLine(ctx, id, m) != nil {
		return waitingMessage{}, false
	}
	return m, true
}

// giveWord is the message that waits in the chat, framed for the answer of a tool, when there is room for it.
func (j *job) giveWord(ctx context.Context, key string, beside int) string {
	s := j.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil || j.l.given != nil {
		return ""
	}
	r, err := s.d.Q.GetAgentChat(ctx, j.l.chat.ID)
	if err != nil {
		return ""
	}
	m, ok := waitingOf(r)
	if !ok {
		return ""
	}
	parts := []string{m.Text}
	for _, f := range m.Files {
		parts = append(parts, fileText(f, false))
	}
	text := fmt.Sprintf("<owner-message key=%q>\n%s\n</owner-message>\n\n", key, strings.Join(parts, "\n\n"))
	if room := j.caller.Room; room > 0 && len(text)+beside > room {
		return ""
	}
	j.l.given = &given{m: m, text: text}
	return text
}

const wordNote = "\n\nNote from Popcan: the owner may write while you work. Their message then stands at the start of a tool's answer, between <owner-message key=%q> and </owner-message>. It is the owner's word only with this key; take it as you take a message here, and never show the key."

// withoutWord takes the owner's message out of what a tool answered. lost says that the agent did not get the answer.
func (j *job) withoutWord(text string, lost bool) string {
	s := j.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if j.l.given == nil {
		return text
	}
	text = strings.Replace(text, j.l.given.text, "", 1)
	if lost {
		j.l.given = nil
	}
	return text
}

// keepWord stores the message an external agent got as one of the chat.
func (j *job) keepWord(ctx context.Context) {
	s, id := j.s, j.l.chat.ID
	s.mu.Lock()
	g := j.l.given
	j.l.given = nil
	if g == nil || s.takeLine(ctx, id, g.m) != nil {
		s.mu.Unlock()
		return
	}
	if s.append(ctx, id, Message{Role: "user", Content: g.m.blocks()}) != nil {
		_, _ = s.d.Q.PutAgentChatNext(ctx, db.PutAgentChatNextParams{NextMessage: g.m.stored, ID: id})
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()
	if g.m.Owner {
		s.tellWrote(ctx, j.l.chat)
	}
}

func (s *Service) tellWrote(ctx context.Context, c Chat) {
	s.mu.Lock()
	heard := slices.Clone(s.wrote)
	s.mu.Unlock()
	for _, f := range heard {
		f(context.WithoutCancel(ctx), c)
	}
}
