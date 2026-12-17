// Package missing stands for a catalogue that cannot be used yet and says why.
package missing

import (
	"context"

	"github.com/popcan-app/popcan/internal/catalogue"
)

type Source struct {
	info   catalogue.Info
	reason func(ctx context.Context) catalogue.Reason
}

// New keeps what the source can do in general and answers every request with the reason.
func New(info catalogue.Info, reason func(ctx context.Context) catalogue.Reason) *Source {
	return &Source{info: info, reason: reason}
}

func (s *Source) Info(ctx context.Context) catalogue.Info {
	in := s.info
	in.Available, in.Reason = false, s.reason(ctx)
	return in
}

func (s *Source) err(ctx context.Context) error { return catalogue.Unavailable(s.reason(ctx)) }

func (s *Source) Search(ctx context.Context, _ catalogue.Query) (catalogue.Page, error) {
	return catalogue.Page{}, s.err(ctx)
}

func (s *Source) App(ctx context.Context, _ string) (catalogue.App, error) {
	return catalogue.App{}, s.err(ctx)
}

func (s *Source) Reviews(ctx context.Context, _, _ string) (catalogue.ReviewPage, error) {
	return catalogue.ReviewPage{}, s.err(ctx)
}

func (s *Source) Install(ctx context.Context, _ string) error { return s.err(ctx) }
