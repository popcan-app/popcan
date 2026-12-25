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
	hereAgain     = time.Minute
)

// pagesHere is the address pages have by themselves on a machine whose panel opens at localhost.
type pagesHere struct {
	mu    sync.Mutex
	file  string
	known bool
	at    string
	until time.Time
}

func (a *App) pagesHere(ctx context.Context) string {
	if name := api.NameOf(a.origin(ctx)); name != "" && name != "localhost" {
		return ""
	}
	h := &a.here
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.known || time.Now().Before(h.until) {
		return h.at
	}
	h.at, h.known = a.findPagesHere(context.WithoutCancel(ctx), h.file)
	h.until = time.Now().Add(hereAgain)
	return h.at
}

func (a *App) findPagesHere(ctx context.Context, file string) (at string, known bool) {
	listen, err := a.Config.PagesListen()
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
	return "http://" + net.JoinHostPort(pagesHereName, strconv.Itoa(p.Port)), true
}
