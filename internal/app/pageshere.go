package app

import (
	"context"
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/reach"
)

const (
	pagesHereName = "pages.localhost"
	appsHereName  = "apps.localhost"
	hereAgain     = time.Minute
)

// pagesHere is the address pages, or apps, have by themselves on a machine whose panel opens at localhost.
type pagesHere struct {
	mu    sync.Mutex
	file  string
	known bool
	at    string
	until time.Time
}

func (a *App) pagesHere(ctx context.Context) string {
	return a.addressHere(ctx, &a.here, pagesHereName, a.Config.PagesListen)
}

func (a *App) addressHere(ctx context.Context, h *pagesHere, name string, listen func() (string, error)) string {
	if panel := api.NameOf(a.origin(ctx)); panel != "" && panel != "localhost" {
		return ""
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.known || time.Now().Before(h.until) {
		return h.at
	}
	h.at, h.known = a.findHere(context.WithoutCancel(ctx), a.here.file, name, listen)
	h.until = time.Now().Add(hereAgain)
	return h.at
}

func (a *App) findHere(ctx context.Context, file, name string, port func() (string, error)) (at string, known bool) {
	listen, err := port()
	if err != nil {
		return "", true
	}
	p := a.placeOf(ctx, listen)
	if p.Listens == reach.ListensUnknown || p.Port == 0 {
		return "", false
	}
	if written, _ := writtenAddress(file); p.Listens != reach.ListensServer && api.NameOf(written) != "localhost" {
		return "", true
	}
	return "http://" + net.JoinHostPort(name, strconv.Itoa(p.Port)), true
}
