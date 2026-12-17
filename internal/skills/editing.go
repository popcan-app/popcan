package skills

import (
	"context"

	"github.com/popcan-app/popcan/internal/workspace"
)

// Editing is who holds a skill's authoring lease.
type Editing struct {
	Actor      string `json:"actor" doc:"owner, or the token or chat that edits"`
	By         string `json:"by"`
	Background bool   `json:"background" doc:"A repair or a scheduled chat, which gives way to a live editor"`
	Since      int64  `json:"since"`
	Until      int64  `json:"until" doc:"When the lease ends unless the editor goes on"`
}

type backgroundKey struct{}

// AsBackground marks the work of a repair or a scheduled chat: its edits give way to a live editor's.
func AsBackground(ctx context.Context) context.Context {
	return context.WithValue(ctx, backgroundKey{}, true)
}

func inBackground(ctx context.Context) bool {
	bg, _ := ctx.Value(backgroundKey{}).(bool)
	return bg
}

func (s *Service) hold(ctx context.Context, c Caller, label, slug string, force bool) error {
	if label == "" {
		label = "Agent"
	}
	return s.leases.Take(slug, workspace.Editor{Actor: ActorOf(c), Label: truncate(label, 80), Background: inBackground(ctx)}, force)
}

// Hold takes or renews the authoring lease of a skill for the caller. It fails with
// workspace.EditingError while another live editor has it.
func (s *Service) Hold(ctx context.Context, c Caller, label, slug string) error {
	return s.hold(ctx, c, label, slug, false)
}

// TakeOver gives the owner the lease whoever has it. The other editor's draft stays.
func (s *Service) TakeOver(ctx context.Context, slug string) (Skill, error) {
	sk, err := s.Get(ctx, slug)
	if err != nil {
		return Skill{}, err
	}
	if err := s.hold(ctx, Caller{Kind: "owner"}, "Owner", slug, true); err != nil {
		return Skill{}, err
	}
	sk.Editing = s.editing(slug)
	return sk, nil
}

// EndEditing frees a skill whoever edits it.
func (s *Service) EndEditing(ctx context.Context, slug string) (Skill, error) {
	s.leases.End(slug, "")
	return s.Get(ctx, slug)
}

// Release ends the caller's own lease.
func (s *Service) Release(c Caller, slug string) { s.leases.End(slug, ActorOf(c)) }

// ReleaseBackground ends the caller's lease unless a live editor took it over.
func (s *Service) ReleaseBackground(c Caller, slug string) {
	s.leases.EndBackground(slug, ActorOf(c))
}

// OnYield is called when a background editor loses a skill to a live one or to the owner.
func (s *Service) OnYield(f func(slug string)) { s.leases.OnYield(f) }

// EditedBy says who edits a skill now.
func (s *Service) EditedBy(slug string) (workspace.Lease, bool) { return s.leases.Of(slug) }

func (s *Service) editing(slug string) *Editing {
	l, ok := s.leases.Of(slug)
	if !ok {
		return nil
	}
	return &Editing{Actor: l.Actor, By: l.Label, Background: l.Background, Since: l.Since.Unix(), Until: l.Until.Unix()}
}

func (s *Service) kind(slug string) string {
	m, ok := s.repo.ModuleOf(slug)
	if !ok {
		return string(workspace.Workflow)
	}
	return string(m.Kind)
}
