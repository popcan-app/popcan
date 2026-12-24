package app

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/linkopen"
	"github.com/popcan-app/popcan/internal/mail"
	"github.com/popcan-app/popcan/internal/msgscan"
	"github.com/popcan-app/popcan/internal/signals"
	"github.com/popcan-app/popcan/internal/signin"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/vault"
	"github.com/popcan-app/popcan/internal/work"
)

const maxChoices = 8

// mailTools gives agents the owner's mail, always through the view of an agent.
type mailTools struct {
	a      *App
	opener linkopen.Opener
	making *sync.Mutex
}

func (a *App) mailTools(web agenttools.WebContent) mailTools {
	return mailTools{a: a, opener: a.linkOpener(web), making: &sync.Mutex{}}
}

func (a *App) linkOpener(web agenttools.WebContent) linkopen.Opener {
	if l, ok := web.(leasedWeb); ok {
		l.dev.mask = nil
		web = l
	}
	return linkopen.Opener{Links: a.Signals, Web: web, Hide: func(values []string) {
		for _, v := range values {
			a.Surfaces.Secrets.Add(v, time.Now().Add(signals.Keep))
		}
	}}
}

func asAgent(ctx context.Context, c toolbox.Caller) context.Context {
	return asPrincipal(ctx, skills.CommCaller{ID: c.ID})
}

func mailHits(l mail.MailMessageList) []toolbox.MailHit {
	out := make([]toolbox.MailHit, 0, len(l.Items))
	for _, m := range l.Items {
		out = append(out, mailHit(m, m.Preview))
	}
	return out
}

func mailHit(m mail.MailMessageSummary, text string) toolbox.MailHit {
	folder := m.Folder
	if folder == mail.FolderInbox {
		folder = ""
	}
	return toolbox.MailHit{ID: m.ID, At: m.At, From: address(m.From), Subject: m.Subject, Text: text, Folder: folder, Lure: m.Lure}
}

func mailFilter(q toolbox.MailQuery) mail.MailFilter {
	return mail.MailFilter{Account: q.Mailbox, Q: q.Query, Limit: q.Limit, Since: q.Since}
}

func (t mailTools) Search(ctx context.Context, c toolbox.Caller, q toolbox.MailQuery) ([]toolbox.MailHit, string, error) {
	l, err := t.a.Surfaces.Mail.MessagesAs(asAgent(ctx, c), mailFilter(q))
	return mailHits(l), t.a.Settings.Get(ctx, mail.KeyAgentRead), err
}

func (t mailTools) Read(ctx context.Context, c toolbox.Caller, id string) (toolbox.MailText, error) {
	m, err := t.a.Surfaces.Mail.MessageAs(asAgent(ctx, c), id)
	if err != nil {
		return toolbox.MailText{}, err
	}
	out := toolbox.MailText{MailHit: mailHit(m.MailMessageSummary, m.Body), To: []string{}}
	for _, a := range m.To {
		out.To = append(out.To, address(a))
	}
	return out, nil
}

func (t mailTools) Wait(ctx context.Context, c toolbox.Caller, q toolbox.MailQuery, timeout time.Duration) ([]toolbox.MailHit, error) {
	l, err := t.a.Surfaces.Mail.WaitAs(asAgent(ctx, c), mailFilter(q), timeout)
	return mailHits(l), err
}

// byClient: a token, or an agent that acts on the words of one.
func byClient(c toolbox.Caller) bool { return c.Kind == "token" || c.Client != "" }

type savedLogins struct {
	addresses []string
	// kept are logins whose address the caller does not get.
	kept bool
}

func (t mailTools) logins(ctx context.Context, c toolbox.Caller, site string) (savedLogins, error) {
	var out savedLogins
	recs, err := t.a.Surfaces.Stash.AutofillRecords(ctx)
	if err != nil {
		return out, err
	}
	for _, r := range recs {
		if r.Kind != vault.KindPassword || !slices.ContainsFunc(r.Sites, func(s string) bool {
			host, err := signin.CleanSite(s)
			return err == nil && msgscan.Site(host) == site
		}) {
			continue
		}
		reader := r.Readers.Agents
		if byClient(c) {
			reader = r.Readers.MCP
		}
		at := strings.ToLower(strings.TrimSpace(r.Username))
		if reader == "never" && c.Kind != "owner" || strings.Count(at, "@") != 1 {
			out.kept = true
			continue
		}
		if !slices.Contains(out.addresses, at) {
			out.addresses = append(out.addresses, at)
		}
	}
	slices.Sort(out.addresses)
	return out, nil
}

func (t mailTools) Address(ctx context.Context, c toolbox.Caller, w *work.Work, site, picked string) (toolbox.SiteAddress, error) {
	host, err := signin.CleanSite(site)
	if err != nil {
		return toolbox.SiteAddress{}, err
	}
	out := toolbox.SiteAddress{Site: msgscan.Site(host)}
	t.making.Lock()
	defer t.making.Unlock()
	saved, err := t.logins(ctx, c, out.Site)
	if err != nil {
		return out, err
	}
	list, err := t.a.Surfaces.Mail.Aliases(ctx)
	if err != nil {
		return out, err
	}
	switch {
	case picked != "" && slices.Contains(saved.addresses, picked):
		out.Address = picked
	case len(saved.addresses) == 1:
		out.Address = saved.addresses[0]
	case len(saved.addresses) > 1:
		out.Choose = saved.addresses[:min(len(saved.addresses), maxChoices)]
		return out, nil
	}
	out.Source = toolbox.AddressSaved
	if out.Address == "" {
		if saved.kept {
			t.a.Signals.Visits(ctx, w.ID, host)
			out.Next = "The owner has a login for this site and does not show its address to you. Sign in with credentials_request."
			return out, nil
		}
		if out, err = t.alias(ctx, c, out, host, list.Items); err != nil || out.Address == "" {
			return out, err
		}
	}
	t.a.Signals.Visits(ctx, w.ID, host)
	if out.Source == toolbox.AddressNew || slices.ContainsFunc(list.Items, func(a mail.MailAlias) bool { return a.Address == out.Address && aliasFor(a, out.Site) }) {
		t.a.Signals.Given(ctx, w.ID, out.Address)
	}
	return out, nil
}

func aliasFor(a mail.MailAlias, site string) bool {
	return a.Enabled && a.SiteDomain != "" && msgscan.Site(a.SiteDomain) == site
}

func (t mailTools) alias(ctx context.Context, c toolbox.Caller, out toolbox.SiteAddress, host string, have []mail.MailAlias) (toolbox.SiteAddress, error) {
	if i := slices.IndexFunc(have, func(a mail.MailAlias) bool { return aliasFor(a, out.Site) }); i >= 0 {
		out.Source, out.Address = toolbox.AddressAlias, have[i].Address
		return out, nil
	}
	none := func(why string) (toolbox.SiteAddress, error) {
		out.Source, out.Next = toolbox.AddressNone, why+" Tell the owner and let them choose an address. Do not use one of theirs by yourself."
		return out, nil
	}
	if t.a.Settings.Get(ctx, mail.KeyAliasPerSignup) == "false" || c.Kind == "token" && (c.Can == nil || !c.Can("mail.write")) {
		return none("No address is saved for this site, and you may not make one.")
	}
	made, err := t.a.Surfaces.Mail.CreateAlias(asAgent(ctx, c), mail.MailAliasInput{Site: out.Site})
	switch {
	case errors.Is(err, mail.ErrNoDomain):
		return none("No address is saved for this site, and no domain for aliases is set up.")
	case errors.Is(err, mail.ErrFull), errors.Is(err, mail.ErrExists):
		return none("No address is saved for this site, and no new alias could be made.")
	case err != nil:
		return out, err
	}
	out.Source, out.Address = toolbox.AddressNew, made.Address
	in := vault.StashInput{Kind: vault.KindPassword, Name: out.Site, Username: made.Address, Sites: []string{host}, Meta: &vault.StashMeta{}}
	by := vault.StashActor{Kind: "agent", Name: cmp.Or(c.Label, c.ID)}
	if byClient(c) {
		by, in.Meta.Readers.MCP = vault.StashActor{Kind: "mcp", Name: cmp.Or(c.Client, c.ID)}, "always"
	}
	if _, err := t.a.Surfaces.Stash.Create(ctx, in, by); err != nil {
		t.a.Log.Warn("the login of a new alias was not saved", "alias", made.ID)
		out.Next = "The alias is kept, but it could not be saved as a login in Stash."
	}
	return out, nil
}

// linkAsker asks the owner about a link in the name of the caller. No setting answers for them.
type linkAsker struct {
	asks *asks.Service
	c    asks.Caller
}

func (l linkAsker) Ask(ctx context.Context, key, title, body string) (asks.Ask, error) {
	return l.asks.Request(ctx, l.c, asks.Request{Kind: asks.KindConfirm, Key: key, Title: title, Body: body, Once: true})
}

func (l linkAsker) Get(ctx context.Context, id string) (asks.Ask, error) { return l.asks.Get(ctx, id) }

func (t mailTools) OpenLink(ctx context.Context, c toolbox.Caller, w *work.Work, display int, id string) (linkopen.Answer, error) {
	r := linkopen.Request{Work: w.ID, Access: t.a.toolCodeAccess(ctx, c), ID: id, Display: display}
	if t.a.Surfaces.Asks != nil {
		who := asker(ctx, c)
		who.OnlyOwner = true
		r.Asker = linkAsker{asks: t.a.Surfaces.Asks, c: who}
	}
	return t.opener.Open(ctx, r)
}
