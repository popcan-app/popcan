package serverapps

import (
	"context"
	"errors"
	"strconv"

	"github.com/popcan-app/popcan/internal/serverapps/shelf"
)

// CodeNotice says that the owner did not agree to the notice about what other people made. That notice is of internal/packs.
const CodeNotice = "notice"

// ErrNotice: until the owner agreed, no picture is fetched for the shop and nothing is installed from it.
var ErrNotice = errors.New("serverapps: the owner has to read and accept the notice about packs in the panel first")

func (m *Manager) source() ServerShelfSource {
	src := m.o.Shelf.Source()
	return ServerShelfSource{Name: src.Name, Page: src.Page, Licence: src.Licence, LicenceAt: src.Page + "/blob/" + src.Commit + "/LICENSE"}
}

func (m *Manager) agreed(ctx context.Context) bool {
	return m.o.Agreed == nil || m.o.Agreed(ctx)
}

// mayTake holds a file of the shop back until the owner agreed. An app that is here already goes on with its updates.
func (m *Manager) mayTake(ctx context.Context, r record, f ServerAppFiles) error {
	if r.isNew() && !m.agreed(ctx) && m.ships(ctx, f.Compose) {
		return ErrNotice
	}
	return nil
}

func (m *Manager) pictures(ctx context.Context, app string, most int) []ServerAppPicture {
	out := []ServerAppPicture{}
	if !m.agreed(ctx) {
		return out
	}
	for i, p := range m.factsOf(ctx, app).Pictures {
		if i < most {
			out = append(out, ServerAppPicture{Path: shelfPath + "/pictures/" + app + "/" + strconv.Itoa(i+1), Width: p.Width, Height: p.Height})
		}
	}
	return out
}

// Picture answers one of an app, counted from 1, and its type. A picture that cannot be had is not there.
func (m *Manager) Picture(ctx context.Context, app string, n int) ([]byte, string, error) {
	all := m.factsOf(ctx, app).Pictures
	if n < 1 || n > min(len(all), shelf.MaxPictures) || m.o.Picture == nil {
		return nil, "", ErrNotFound
	}
	if !m.agreed(ctx) {
		return nil, "", ErrNotice
	}
	b, kind, err := m.o.Picture(ctx, all[n-1].Address(m.o.Shelf.Source()), all[n-1].Sum)
	if err != nil {
		return nil, "", ErrNotFound
	}
	return b, kind, nil
}
