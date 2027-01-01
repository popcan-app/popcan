package app

import (
	"context"
	"sync/atomic"

	"github.com/popcan-app/popcan/internal/appmail"
	"github.com/popcan-app/popcan/internal/appmsg"
	"github.com/popcan-app/popcan/internal/appposts"
	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

// postWays takes what apps write. The engine wants its ways before there is a store, and nothing is kept until then.
type postWays struct {
	keeps    atomic.Pointer[appposts.Taker]
	messages *appmsg.Server
	mail     *appmail.Server
}

func (a *App) openPostWays() {
	w := &a.serverSide.posts
	w.messages, w.mail = appmsg.New(w, a.Log), appmail.New(w, a.Log)
	a.closers = append(a.closers, w.messages.Close, w.mail.Close)
}

func (w *postWays) keepWith(to appposts.Taker) { w.keeps.Store(&to) }

func (w *postWays) Take(ctx context.Context, p appposts.Post) error {
	to := w.keeps.Load()
	if to == nil {
		return appposts.ErrUnavailable
	}
	return (*to).Take(ctx, p)
}

func (w *postWays) inwards(out objects.Inwards) {
	if w.messages != nil {
		out[spec.WayMessages], out[spec.WayMail] = w.messages, w.mail
	}
}
