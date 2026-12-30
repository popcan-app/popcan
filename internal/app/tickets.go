package app

import (
	"context"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/doctor"
	"github.com/popcan-app/popcan/internal/reach"
	"github.com/popcan-app/popcan/internal/shell"
	"github.com/popcan-app/popcan/internal/tickets"
	"github.com/popcan-app/popcan/internal/tunnel"
)

// heldBack is true while a server made from a backup waits for the owner's word whether it is the main one.
func (a *App) heldBack(context.Context) bool {
	return a.machines.service != nil && a.machines.service.Asking()
}

// supportUnseen keeps the entry in the Inbox. The answer itself stays in Help, where only the owner reads.
func (a *App) supportUnseen(ctx context.Context, ticket string, came bool) {
	if err := a.Surfaces.Inbox.Support(ctx, ticket, came); err != nil {
		a.Log.Warn("the entry about an answer of support is not right", "err", err)
	}
}

// helpCount is the mark at Help in the menu. No token is told, whatever it may read.
func (a *App) helpCount(ctx context.Context, s *shell.Status) {
	if api.OwnerOnly(ctx) == nil {
		s.Counts["help"] = a.Surfaces.Tickets.Unread(ctx)
	}
}

func (a *App) topicChecks(ctx context.Context, topic string) []tickets.TicketFinding {
	found := doctor.ForTopic(ctx, doctor.Host(), topic, doctor.Looks{
		Phone:   []doctor.Look{a.phoneCheck},
		Address: []doctor.Look{a.addressCheck(reach.Panel), a.addressCheck(reach.Pages), a.tunnelCheck},
		Backups: []doctor.Look{a.noBackupCheck, a.phoneBackupCheck, a.appCopyCheck},
	})
	out := make([]tickets.TicketFinding, 0, len(found))
	for _, r := range found {
		out = append(out, tickets.TicketFinding{ID: r.ID, Result: string(r.Status), Detail: r.Detail})
	}
	return out
}

var addressProblems = map[string]struct {
	status doctor.Status
	say    string
}{
	reach.Unreachable: {doctor.Fail, "the browser did not reach this server there"},
	reach.OtherPort:   {doctor.Fail, "it leads to another port of this server"},
	reach.OtherHost:   {doctor.Fail, "the proxy passes on another host name"},
	reach.NoTLS:       {doctor.Warn, "it has no https"},
	reach.NoLive:      {doctor.Warn, "live connections (WebSocket) do not get through"},
	reach.ProxyUnset:  {doctor.Warn, "the proxy in front of it is not set in Settings"},
	reach.ProxySilent: {doctor.Warn, "the proxy in front of it does not name its visitors"},
}

// addressCheck repeats what the last check from the owner's browser found; the server cannot see its address from outside.
func (a *App) addressCheck(kind string) doctor.Look {
	return func(ctx context.Context) doctor.Result {
		what, key := "the address of the panel", "server.origin"
		if kind == reach.Pages {
			what, key = "the address of published pages", "server.pagesOrigin"
		}
		if a.reach == nil || a.Settings.Get(ctx, key) == "" {
			return doctor.Result{}
		}
		r := doctor.Result{ID: kind + "-address", Status: doctor.OK, Detail: what + " worked at its last check"}
		last := a.reach.Last(ctx, kind)
		if last == nil {
			r.Status, r.Detail = doctor.Warn, what+" was not checked since it was set; check it in Settings"
			return r
		}
		if len(last.Problems) == 0 {
			return r
		}
		first := addressProblems[last.Problems[0]]
		if first.say == "" {
			first.status, first.say = doctor.Warn, "something is wrong"
		}
		r.Status, r.Detail = first.status, what+" at its last check: "+first.say
		return r
	}
}

func (a *App) tunnelCheck(ctx context.Context) doctor.Result {
	if a.tunnel == nil {
		return doctor.Result{}
	}
	st, err := a.tunnel.Status(ctx)
	if err != nil {
		return doctor.Result{}
	}
	return tunnelFound(st, a.tunnel.On(ctx))
}

func tunnelFound(st tunnel.Status, on bool) doctor.Result {
	r := doctor.Result{ID: "tunnel", Status: doctor.Warn}
	switch {
	case !on && st.Failed != nil:
		r.Status, r.Detail = doctor.Fail, "the last try to set up the Cloudflare tunnel did not work"
	case !on:
		return doctor.Result{}
	case st.State == tunnel.StateConnected:
		r.Status, r.Detail = doctor.OK, "the Cloudflare tunnel is connected"
	case st.State == tunnel.StateUnavailable:
		r.Status, r.Detail = doctor.Fail, "there is a Cloudflare tunnel, and this server cannot run containers for it"
	case st.State == tunnel.StateUnfinished:
		r.Status, r.Detail = doctor.Fail, "the Cloudflare tunnel was not set up or taken back to the end"
	case st.Problem != "":
		r.Status, r.Detail = doctor.Fail, "the helper of the Cloudflare tunnel does not start"
	case st.State == tunnel.StateWorking:
		r.Detail = "the Cloudflare tunnel is being set up or taken back now"
	default:
		r.Detail = "the Cloudflare tunnel is not connected yet"
	}
	return r
}
