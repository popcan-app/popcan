package widgets

import (
	"context"
	"errors"

	"github.com/popcan-app/popcan/internal/widgetdef"
)

var ErrChanged = errors.New("widgets: changed since it was shown")

// Reveal is what the owner sees after tapping a reveal block: block is its place among the shown blocks, shownAt the
// updatedAt of the widget they looked at; a widget saved again in between is refused.
func (s *Service) Reveal(ctx context.Context, id string, block int, shownAt int64, size string) (widgetdef.Secret, error) {
	w, err := s.Size(ctx, id, size)
	if err != nil {
		return widgetdef.Secret{}, err
	}
	if w.UpdatedAt != shownAt {
		return widgetdef.Secret{}, ErrChanged
	}
	if _, from := viewOf(w.withoutSecrets(), "", nil); from != nil {
		if block < 0 || block >= len(from) {
			return widgetdef.Secret{}, ErrNotFound
		}
		block = from[block]
	}
	if block < 0 || block >= len(w.Blocks) {
		return widgetdef.Secret{}, ErrNotFound
	}
	v, ok := w.Blocks[block].(*widgetdef.Reveal)
	if !ok || v.Secret == nil {
		return widgetdef.Secret{}, ErrNotFound
	}
	return widgetdef.RenderSecret(*v.Secret)
}
