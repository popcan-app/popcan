package calls

import "context"

const (
	MaxAgentCalls = 50
	agentCalls    = 20
	// transcriptPage is the text one answer to an agent or a skill holds at most.
	transcriptPage = 48 << 10
)

// AgentCall is a call as agents and skills see it. The name, the number and the text come from outside.
type AgentCall struct {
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

// AgentTranscript is one page of a transcript.
type AgentTranscript struct {
	Call  string           `json:"call"`
	State string           `json:"state"`
	Parts []TranscriptPart `json:"parts"`
	// Next is where the next page starts; 0 when this is the last one.
	Next int `json:"next,omitempty"`
}

func (s *Service) AgentCalls(ctx context.Context, owner bool, query string, limit int) ([]AgentCall, error) {
	if err := s.MayRead(ctx, owner); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = agentCalls
	}
	p, err := s.List(ctx, ListInput{Query: query, Limit: min(limit, MaxAgentCalls), Waited: owner})
	if err != nil {
		return nil, err
	}
	out := make([]AgentCall, 0, len(p.Items))
	for _, c := range p.Items {
		a := AgentCall{ID: c.ID, At: c.At, Line: c.Line, Peer: c.Peer, Name: c.Name, Direction: c.Direction, Status: c.Status, Seconds: c.Duration}
		if c.Media != nil {
			a.Recorded = c.Media.Kind
		}
		if c.Transcript != nil {
			a.Transcript, a.Excerpt = c.Transcript.State, c.Transcript.Excerpt
		}
		out = append(out, a)
	}
	return out, nil
}

func (s *Service) AgentTranscript(ctx context.Context, owner bool, id string, from int) (AgentTranscript, error) {
	if err := s.MayRead(ctx, owner); err != nil {
		return AgentTranscript{}, err
	}
	if from < 0 {
		return AgentTranscript{}, ErrInvalid
	}
	t, err := s.TranscriptFor(ctx, owner, id)
	if err != nil {
		return AgentTranscript{}, err
	}
	out := AgentTranscript{Call: id, State: t.State, Parts: []TranscriptPart{}}
	size := 0
	for i := from; i < len(t.Parts); i++ {
		if size += len(t.Parts[i].Text) + 100; size > transcriptPage && i > from {
			out.Next = i
			break
		}
		out.Parts = append(out.Parts, t.Parts[i])
	}
	return out, nil
}
