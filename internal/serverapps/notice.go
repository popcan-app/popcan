package serverapps

import (
	"context"
	"errors"
	"strconv"

	"github.com/popcan-app/popcan/internal/serverapps/shelf"
)

// ShopNoticeVersion goes up when the notice of the shop says something else than before. Its words are in the panel.
const ShopNoticeVersion = 1

// SettingShopNotice keeps the version the owner agreed to.
const SettingShopNotice = "serverapps.shopNotice"

// CodeShopNotice is a shop whose notice the owner did not agree to yet.
const CodeShopNotice = "shop-notice"

// ErrShopNotice: the owner did not agree to the notice of the shop, so nothing is fetched for it or installed from it.
var ErrShopNotice = errors.New("serverapps: the owner has to read and accept the notice of the shop in the panel first")

// ServerShelfNotice is what the owner agrees to before the first look at the shop.
type ServerShelfNotice struct {
	Version int               `json:"version"`
	Agreed  bool              `json:"agreed" doc:"The owner agreed to this version. Until then the shop shows no picture and installs nothing"`
	Source  ServerShelfSource `json:"source" doc:"The public list"`
}

// ServerShelfAgree names the version that was read.
type ServerShelfAgree struct {
	Version int `json:"version"`
}

func (m *Manager) source() ServerShelfSource {
	src := m.o.Shelf.Source()
	return ServerShelfSource{Name: src.Name, Page: src.Page, Licence: src.Licence, LicenceAt: src.Page + "/blob/" + src.Commit + "/LICENSE"}
}

func (m *Manager) agreed(ctx context.Context) bool {
	return m.o.Agreed == nil || m.o.Agreed(ctx) == ShopNoticeVersion
}

func (m *Manager) ShopNotice(ctx context.Context) ServerShelfNotice {
	return ServerShelfNotice{Version: ShopNoticeVersion, Agreed: m.agreed(ctx), Source: m.source()}
}

func (m *Manager) AgreeShopNotice(ctx context.Context, version int) (ServerShelfNotice, error) {
	if version != ShopNoticeVersion {
		return ServerShelfNotice{}, ErrChanged
	}
	if m.o.Agree != nil {
		if err := m.o.Agree(ctx, version); err != nil {
			return ServerShelfNotice{}, err
		}
	}
	return m.ShopNotice(ctx), nil
}

// mayTake holds a file of the shop back until the owner agreed. An app that is here already goes on with its updates.
func (m *Manager) mayTake(ctx context.Context, r record, f ServerAppFiles) error {
	if r.isNew() && !m.agreed(ctx) && m.o.Shelf.Ships(f.Compose) {
		return ErrShopNotice
	}
	return nil
}

func (m *Manager) pictures(ctx context.Context, app string, most int) []ServerAppPicture {
	out := []ServerAppPicture{}
	if !m.agreed(ctx) {
		return out
	}
	for i, p := range m.o.Shelf.Facts(app).Pictures {
		if i < most {
			out = append(out, ServerAppPicture{Path: shelfPath + "/pictures/" + app + "/" + strconv.Itoa(i+1), Width: p.Width, Height: p.Height})
		}
	}
	return out
}

// Picture answers one of an app, counted from 1, and its type. A picture that cannot be had is not there.
func (m *Manager) Picture(ctx context.Context, app string, n int) ([]byte, string, error) {
	all := m.o.Shelf.Facts(app).Pictures
	if n < 1 || n > min(len(all), shelf.MaxPictures) || m.o.Picture == nil {
		return nil, "", ErrNotFound
	}
	if !m.agreed(ctx) {
		return nil, "", ErrShopNotice
	}
	b, kind, err := m.o.Picture(ctx, all[n-1].Address(m.o.Shelf.Source()), all[n-1].Sum)
	if err != nil {
		return nil, "", ErrNotFound
	}
	return b, kind, nil
}
