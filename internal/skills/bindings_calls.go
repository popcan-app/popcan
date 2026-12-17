package skills

import (
	"cmp"
	"context"
	"encoding/json"
	"strings"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/textcap"
)

const maxCallText = 4000

type PhoneCall struct {
	ID         string `json:"id"`
	At         int64  `json:"at"`
	Line       string `json:"line"`
	Peer       string `json:"peer"`
	Name       string `json:"name,omitempty"`
	Direction  string `json:"direction"`
	Status     string `json:"status"`
	Seconds    int    `json:"seconds"`
	Recorded   string `json:"recorded,omitempty"`
	Transcript string `json:"transcript,omitempty"`
	Excerpt    string `json:"excerpt,omitempty"`
}

type CallPart struct {
	Side    string `json:"side"`
	From    int64  `json:"from"`
	To      int64  `json:"to"`
	Text    string `json:"text"`
	Missing bool   `json:"missing,omitempty"`
}

type CallText struct {
	Call  string     `json:"call"`
	State string     `json:"state"`
	Parts []CallPart `json:"parts"`
	Next  int        `json:"next,omitempty"`
}

// Calls is how the calls module reads the call list and what was said.
type Calls interface {
	List(ctx context.Context, c CommCaller, query string, limit int) ([]PhoneCall, error)
	Transcript(ctx context.Context, c CommCaller, id string, from int) (CallText, error)
}

func callsModule(s Calls, slug string) scripthost.Module {
	return scripthost.Module{
		"list": {Need: "calls", Call: func(ctx context.Context, a []any) (any, error) {
			var in struct {
				Query string `json:"query"`
				Limit int    `json:"limit"`
			}
			if err := optObject(a, 0, &in); err != nil {
				return nil, err
			}
			lim, err := listLimit(in.Limit)
			if err != nil || !textcap.Valid(in.Query, 100) {
				return nil, errArgs
			}
			if s == nil {
				return nil, commErr(ErrCommUnavailable)
			}
			l, err := s.List(ctx, commCaller(ctx, slug), in.Query, lim)
			if err != nil {
				return nil, commErr(err)
			}
			return l[:min(len(l), lim)], nil
		}},
		"transcript": {Need: "calls", Call: func(ctx context.Context, a []any) (any, error) {
			id, err := str(a, 0)
			if err != nil || !textcap.Valid(id, 64) {
				return nil, errArgs
			}
			var in struct {
				From int `json:"from"`
			}
			if err := optObject(a, 1, &in); err != nil || in.From < 0 {
				return nil, errArgs
			}
			if s == nil {
				return nil, commErr(ErrCommUnavailable)
			}
			t, err := s.Transcript(ctx, commCaller(ctx, slug), id, in.From)
			if err != nil {
				return nil, commErr(err)
			}
			return t, nil
		}},
	}
}

// memCalls answers tests from fixtures/calls.json: calls with their parts.
type memCalls []struct {
	PhoneCall
	Parts []CallPart `json:"parts"`
}

func (m memCalls) List(_ context.Context, _ CommCaller, query string, limit int) ([]PhoneCall, error) {
	needle := strings.ToLower(query)
	out := []PhoneCall{}
	for _, c := range m {
		said := []string{c.Peer, c.Name}
		for _, p := range c.Parts {
			said = append(said, p.Text)
		}
		if len(out) < limit && strings.Contains(strings.ToLower(strings.Join(said, "\n")), needle) {
			out = append(out, c.PhoneCall)
		}
	}
	return out, nil
}

func (m memCalls) Transcript(_ context.Context, _ CommCaller, id string, from int) (CallText, error) {
	for _, c := range m {
		if c.ID == id {
			out := CallText{Call: id, State: cmp.Or(c.Transcript, "done"), Parts: []CallPart{}}
			for _, p := range c.Parts[min(from, len(c.Parts)):] {
				p.Text = textcap.Clean(p.Text, maxCallText)
				out.Parts = append(out.Parts, p)
			}
			return out, nil
		}
	}
	return CallText{}, ErrCommNotFound
}

func testCallsModule(files scripthost.Files) scripthost.Module {
	var m memCalls
	if raw, ok := files["fixtures/calls.json"]; ok && json.Unmarshal([]byte(raw), &m) == nil && len(m) > 200 {
		m = m[:200]
	}
	return callsModule(m, "test")
}
