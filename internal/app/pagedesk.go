package app

import (
	"context"

	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/publish"
)

// sharedPageSender starts the sender key of Popcan's own notices about a page for visitors; the page's name follows.
const sharedPageSender = "shared-page:"

// pageDesk says in the Inbox that a version of a published page waits. The answer is given on the page itself, beside its preview.
type pageDesk struct{ a *App }

func (d pageDesk) Ask(ctx context.Context, page, title, waits string) (string, error) {
	in := d.a.Surfaces.Inbox
	if in == nil {
		return "", nil
	}
	head, body := "An update of a shared page is ready: "+title, "You asked to see each update first. Visitors keep the version you published until you put this one online."
	if waits == publish.WaitsRights {
		head, body = "A shared page wants more rights: "+title, "Its new version may do more than you accepted, or asks visitors for a password or a card number. Visitors keep the version you published until you decide."
	}
	return in.Post(context.WithoutCancel(ctx), inbox.Message{Kind: inbox.KindMessage, Source: "system", Sender: "Shared pages", SenderKey: sharedPageSender + page, Title: head, Body: body})
}

func (d pageDesk) Settle(ctx context.Context, item string) {
	if in := d.a.Surfaces.Inbox; in != nil {
		_ = in.MarkDone(context.WithoutCancel(ctx), item)
	}
}
