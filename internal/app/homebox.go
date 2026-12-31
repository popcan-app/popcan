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
	s := setup.New(context.WithoutCancel(ctx), setup.Options{Store: a.Store, Secrets: sec, Left: a.leftOnBox, Identity: a.ownID, Log: a.Log})
	return s, fritzbox.New(fritzbox.Options{Confirmer: s.Confirmer, Keeper: s})
}

func (a *App) joinHomeBox(ctx context.Context, s *setup.Service, box *fritzbox.Provider) {
	s.Join(box, a.Surfaces.Numbers, a.Surfaces.Calls)
	a.Surfaces.Numbers.OnDropBox(s.Drop)
	homebox.Register(a.API, s, a.recentOwner)
	a.background(ctx, s.Run)
	a.background(ctx, a.Surfaces.Numbers.RunHome)
}

// ownID is the popcan.app ID, which comes back with its words on another server; empty when there is none.
func (a *App) ownID(ctx context.Context) string {
	row, err := a.Store.Q.LinkIdentityGet(ctx)
	if err != nil {
		return ""
	}
	return row.PopID
}

func (a *App) leftOnBox(ctx context.Context, box string, phones int, user string) {
	what, body := "", ""
	switch phones {
	case 0:
		what = "The user of Popcan stays"
	case 1:
		what = "A telephone of Popcan stays"
	default:
		what = strconv.Itoa(phones) + " telephones of Popcan stay"
	}
	if phones > 0 {
		body = " Remove it on the box under Telephony, Telephony Devices; its name begins with Popcan."
	}
	if user != "" {
		body += " Delete the user " + user + " under System, FRITZ!Box Users."
	}
	if _, err := a.Surfaces.Inbox.Post(ctx, inbox.Message{
		Kind: inbox.KindMessage, Sender: "Numbers", SenderKey: "numbers:box", Title: what + " on " + box,
		Body: "The box did not let Popcan clean up." + body,
	}); err != nil {
		a.Log.Warn("notice about what stays on a box not kept")
	}
}
