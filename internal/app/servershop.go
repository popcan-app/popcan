package app

import (
	"context"
	"path/filepath"
	"strconv"
	"time"

	"github.com/popcan-app/popcan/internal/packs"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/storepics"
)

// shopSide is what the shop of server apps gets from the rest of the server. pics is nil when the folder cannot be used.
type shopSide struct {
	a    *App
	pics *storepics.Service
}

func (a *App) shopSide() shopSide {
	pics, err := storepics.New(filepath.Join(a.Config.DataDir, "shelfpics"), time.Now)
	if err != nil {
		a.Log.Error("the shop of server apps goes without pictures", "error", err)
	}
	return shopSide{a: a, pics: pics}
}

// agreed counts the notice of packs too: it says all of what this one says.
func (s shopSide) agreed(ctx context.Context) int {
	if s.a.Settings.Get(ctx, packs.SettingNotice) == strconv.Itoa(packs.NoticeVersion) {
		return serverapps.ShopNoticeVersion
	}
	n, _ := strconv.Atoi(s.a.Settings.Get(ctx, serverapps.SettingShopNotice))
	return n
}

func (s shopSide) agree(ctx context.Context, version int) error {
	return s.a.Settings.Set(ctx, serverapps.SettingShopNotice, strconv.Itoa(version))
}

func (s shopSide) picture(ctx context.Context, address, sum string) ([]byte, string, error) {
	if s.pics == nil {
		return nil, "", storepics.ErrUnavailable
	}
	p, err := s.pics.Pinned(ctx, address, sum)
	return p.Data, p.Type, err
}
