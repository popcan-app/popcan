package app

import (
	"context"
	"strconv"

	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/numbers/homebox"
	"github.com/popcan-app/popcan/internal/numbers/homebox/setup"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/telephony/fritzbox"
)

// homeBox is the setup of a box in the home network and the provider that reads it; joinHomeBox gives them the rest.
func (a *App) homeBox(ctx context.Context, sec secrets.Store) (*setup.Service, *fritzbox.Provider) {
	s := setup.New(context.WithoutCancel(ctx), setup.Options{Store: a.Store, Secrets: sec, Left: a.phonesLeft, Log: a.Log})
	return s, fritzbox.New(fritzbox.Options{Confirmer: s.Confirmer, Keeper: s})
}

func (a *App) joinHomeBox(ctx context.Context, s *setup.Service, box *fritzbox.Provider) {
	s.Join(box, a.Surfaces.Numbers, a.Surfaces.Calls)
	a.Surfaces.Numbers.OnDropBox(s.Drop)
	homebox.Register(a.API, s, a.recentOwner)
	a.background(ctx, s.Run)
	a.background(ctx, a.Surfaces.Numbers.RunHome)
}

func (a *App) phonesLeft(ctx context.Context, box string, left int) {
	what := "A telephone of Popcan stays"
	if left > 1 {
		what = strconv.Itoa(left) + " telephones of Popcan stay"
	}
	if _, err := a.Surfaces.Inbox.Post(ctx, inbox.Message{
		Kind: inbox.KindMessage, Sender: "Numbers", SenderKey: "numbers:box", Title: what + " on " + box,
		Body: "The box did not let Popcan remove it. Remove it on the box under Telephony, Telephony Devices; its name begins with Popcan.",
	}); err != nil {
		a.Log.Warn("notice about telephones on a box not kept")
	}
}
