package app

import (
	"context"
	"errors"

	"github.com/popcan-app/popcan/internal/calls"
	"github.com/popcan-app/popcan/internal/skills"
)

type skillCalls struct{ c *calls.Service }

func (a *App) skillCalls() skills.Calls {
	if a.Surfaces.Calls == nil {
		return nil
	}
	return skillCalls{a.Surfaces.Calls}
}

func skillCallErr(err error) error {
	switch {
	case errors.Is(err, calls.ErrDenied):
		return skills.ErrCommDenied
	case errors.Is(err, calls.ErrNotFound):
		return skills.ErrCommNotFound
	case errors.Is(err, calls.ErrInvalid):
		return skills.ErrCommInvalid
	}
	return err
}

func (s skillCalls) List(ctx context.Context, c skills.CommCaller, query string, limit int) ([]skills.PhoneCall, error) {
	l, err := s.c.AgentCalls(ctx, c.Owner, query, limit)
	if err != nil {
		return nil, skillCallErr(err)
	}
	out := make([]skills.PhoneCall, 0, len(l))
	for _, x := range l {
		out = append(out, skills.PhoneCall(x))
	}
	return out, nil
}

func (s skillCalls) Transcript(ctx context.Context, c skills.CommCaller, id string, from int) (skills.CallText, error) {
	t, err := s.c.AgentTranscript(ctx, c.Owner, id, from)
	if err != nil {
		return skills.CallText{}, skillCallErr(err)
	}
	out := skills.CallText{Call: t.Call, State: t.State, Next: t.Next, Parts: make([]skills.CallPart, 0, len(t.Parts))}
	for _, p := range t.Parts {
		out.Parts = append(out.Parts, skills.CallPart(p))
	}
	return out, nil
}
