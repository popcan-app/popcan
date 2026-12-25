package agent

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"

	"github.com/popcan-app/popcan/internal/textcap"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/usage"
)

// writing is the text of an answer that is not finished. It lives in memory only; the lock makes a reader find the text
// either here or in the stored messages, never in both and never in neither.
type writing struct {
	mu    sync.RWMutex
	text  strings.Builder
	block int
}

func (w *writing) add(block int, piece string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.text.Len() > 0 && block != w.block {
		w.text.WriteString("\n\n")
	}
	w.block = block
	w.text.WriteString(piece)
}

// end forgets the text once store kept the message it became.
func (w *writing) end(store func() error) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.text.Reset()
	return store()
}

func (w *writing) read() string {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.text.String()
}

func (j *job) said(block int, piece string) {
	j.l.writing.add(block, piece)
	j.s.Ring(j.l.chat.ID)
}

// keepWriting stores what an answer that broke off or was stopped had said, as the owner saw it. A call it had begun is
// not part of that. The provider did not say what it cost, so that is estimated.
func (j *job) keepWriting(ctx context.Context, req Request) {
	text := j.l.writing.read()
	if text == "" {
		return
	}
	said := []Block{{Type: BlockText, Text: strings.TrimSpace(text)}}
	u := Response{Content: said}.Spent(req)
	j.used(ctx, usage.Tokens{Provider: j.p.Provider.Name(), Model: j.p.Model, Input: u.Input, Output: u.Output})
	_ = j.l.writing.end(func() error {
		if said[0].Text == "" {
			return nil
		}
		return j.s.append(ctx, j.l.chat.ID, Message{Role: "assistant", Content: j.s.hidden(said, true)})
	})
}

// hidden is blocks without the owner's secrets in their text; cut says that the answer broke off, maybe inside one.
func (s *Service) hidden(blocks []Block, cut bool) []Block {
	if s.d.Hide == nil {
		return blocks
	}
	out := slices.Clone(blocks)
	for i, b := range out {
		if b.Type != BlockText {
			continue
		}
		last := cut && i == len(out)-1
		if t := s.d.Hide(b.Text, last); t != b.Text {
			if last {
				t = cmp.Or(strings.TrimSpace(t), "…")
			}
			out[i].Text, out[i].Raw = t, nil
		}
	}
	return out
}

// shownWriting is what a reader may see of a text that goes on.
func (s *Service) shownWriting(text string) string {
	text = textcap.Clean(text, maxItemText)
	if s.d.Hide != nil {
		text = s.d.Hide(text, true)
	}
	if strings.TrimSpace(text) == "" {
		return ""
	}
	return text
}

func unfinished(id string) Block {
	return toolResult(id, toolbox.Result{Text: "the run ended before this step did"}, true)
}

// answered gives every tool call a result, since models refuse a history with an open one. A call stays open when the
// server went down while it ran; the message after it is the owner's next one.
func answered(history []Message) []Message {
	var open []string
	missing := func() []Block {
		out := make([]Block, 0, len(open))
		for _, id := range open {
			out = append(out, unfinished(id))
		}
		open = nil
		return out
	}
	for i, m := range history {
		said := false
		for _, b := range m.Content {
			switch b.Type {
			case BlockToolUse:
				open = append(open, b.ID)
			case BlockToolResult:
				if at := slices.Index(open, b.ToolUseID); at >= 0 {
					open = slices.Delete(open, at, at+1)
				}
			case BlockText:
				said = said || m.Role == "user"
			}
		}
		if said && len(open) > 0 {
			history[i].Content = append(missing(), m.Content...)
		}
	}
	if len(open) > 0 {
		history = append(history, Message{Role: "user", Content: missing()})
	}
	return history
}
