package app

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/aliases"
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

const (
	maxChoices = 8
	skillKind  = "skill"
	aliasWait  = 45 * time.Second
)

// mailTools gives agents the owner's mail, always through the view of an agent.
type mailTools struct {
	a      *App
	opener linkopen.Opener
	// profile is the Android profile a skill works in, 0 for everybody else.
	profile int
}

func (a *App) mailTools(web agenttools.WebContent) mailTools {
	return mailTools{a: a, opener: a.linkOpener(web)}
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

func (a *App) ownerOpens(ctx context.Context, link string) error {
	o := a.linkOpener(a.Agents.WebContent)
	if l, ok := o.Web.(leasedWeb); ok {
		o.Web = l.inner
	}
	return o.OpenFor(ctx, 0, link)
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
	return toolbox.MailHit{ID: m.ID, Mailbox: m.Account, At: m.At, From: address(m.From), Subject: m.Subject, Text: text, Junk: m.Junk, Lure: m.Lure != ""}
}

func mailFilter(q toolbox.MailQuery) mail.MailFilter {
	return mail.MailFilter{Account: q.Mailbox, Q: q.Query, Limit: q.Limit, Since: q.Since}
}

func (t mailTools) Search(ctx context.Context, c toolbox.Caller, q toolbox.MailQuery) ([]toolbox.MailHit, string, error) {
	l, err := t.a.Surfaces.Mail.MessagesAs(asAgent(ctx, c), mailFilter(q))
	return mailHits(l), t.a.agentPolicy(ctx).Read, err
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

// maxLettersWaiting is how many mails of one caller from outside may wait for the owner.
const maxLettersWaiting = 5

func (t mailTools) Send(ctx context.Context, c toolbox.Caller, l toolbox.Letter) (toolbox.LetterState, error) {
	m := t.a.Surfaces.Mail
	ctx = asAgent(ctx, c)
	in := mail.MailSendInput{Account: l.Mailbox, To: l.To, Cc: l.Cc, Subject: l.Subject, Body: l.Text, ReplyTo: l.Reply}
	if l.Reply != "" {
		orig, err := m.MessageAs(ctx, l.Reply)
		if err != nil {
			return toolbox.LetterState{}, err
		}
		in = answering(orig, in)
	}
	from, err := m.SendersAs(ctx)
	if err != nil {
		return toolbox.LetterState{}, err
	}
	i := slices.IndexFunc(from, func(a mail.MailAccount) bool { return in.Account == "" || a.ID == in.Account })
	if i < 0 {
		if seen, err := m.AccountsAs(ctx); err == nil && slices.ContainsFunc(seen.Items, func(a mail.MailAccount) bool { return a.ID == in.Account }) {
			return toolbox.LetterState{}, mail.ErrNoSMTP
		}
		return toolbox.LetterState{}, mail.ErrNoSender
	}
	in.Account = from[i].ID
	label := c.Label
	if c.Kind == "token" {
		label = ""
	}
	if c.List != "" {
		n, err := t.a.Store.Q.MailOutboxPendingOf(ctx, c.ID)
		if err != nil {
			return toolbox.LetterState{}, err
		}
		if n >= maxLettersWaiting {
			return toolbox.LetterState{}, asks.ErrFull
		}
		ctx = context.WithValue(ctx, outsideKey{}, c)
	}
	r, err := m.RequestSendAs(ctx, label, in)
	if errors.Is(err, mail.ErrFull) {
		err = asks.ErrFull
	}
	return toolbox.LetterState{ID: r.ID, Status: r.Status, Note: r.Note}, err
}

func answering(orig mail.MailMessage, in mail.MailSendInput) mail.MailSendInput {
	in.Account, in.ReplyTo = orig.Account, orig.ID
	if len(in.To) == 0 {
		in.To = []string{cmp.Or(orig.ReplyTo, orig.From.Address)}
	}
	if in.Subject == "" {
		in.Subject = orig.Subject
		if !strings.HasPrefix(strings.ToLower(in.Subject), "re:") {
			in.Subject = "Re: " + in.Subject
		}
	}
	return in
}

type outsideKey struct{}

// outsideCaller is the caller with a closed list that sends without a run of its own.
func outsideCaller(ctx context.Context) (toolbox.Caller, bool) {
	c, ok := ctx.Value(outsideKey{}).(toolbox.Caller)
	return c, ok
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
		if !slices.ContainsFunc(r.Sites, func(s string) bool {
			host, err := signin.CleanSite(s)
			return err == nil && msgscan.Site(host) == site
		}) {
			continue
		}
		at := strings.ToLower(strings.TrimSpace(r.Username))
		if (r.Access != vault.AccessAll || r.NoClients && byClient(c) || !r.For("", t.profile)) && c.Kind != "owner" || strings.Count(at, "@") != 1 {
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
	saved, err := t.logins(ctx, c, out.Site)
	if err == nil && len(saved.addresses) == 0 && !saved.kept {
		t.a.addresses.Lock()
		defer t.a.addresses.Unlock()
		saved, err = t.logins(ctx, c, out.Site)
	}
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
	given := false
	if out.Address == "" {
		if saved.kept {
			t.a.Signals.Visits(ctx, w.ID, host)
			out.Next = "The owner has a login for this site and does not show its address to you. Sign in with credentials_request."
			return out, nil
		}
		if out, err = t.alias(ctx, c, out, host); err != nil || out.Address == "" {
			return out, err
		}
		given = true
	} else if given, err = t.a.aliases.Made(ctx, out.Site, out.Address); err != nil {
		return out, err
	}
	t.a.Signals.Visits(ctx, w.ID, host)
	if given {
		t.a.Signals.Given(ctx, w.ID, out.Address)
	}
	return out, nil
}

const ownAddress = " Tell the owner and let them choose an address. Do not use one of theirs by yourself."

var noAlias = map[error]string{
	aliases.ErrNone:        "no alias service is connected",
	aliases.ErrKey:         "the alias service does not take the owner's key any more",
	aliases.ErrRefused:     "the alias service refused",
	aliases.ErrLimit:       "the alias service makes no more aliases now: the account may have reached its limit",
	aliases.ErrDomain:      "the alias service has no longer the domain the owner chose",
	aliases.ErrUnreachable: "the alias service does not answer",
	aliases.ErrService:     "the alias service gave an answer Popcan does not understand",
}

func (t mailTools) alias(ctx context.Context, c toolbox.Caller, out toolbox.SiteAddress, host string) (toolbox.SiteAddress, error) {
	none := func(why string) (toolbox.SiteAddress, error) {
		out.Source, out.Next = toolbox.AddressNone, "No address is saved for this site, and "+why+"."+ownAddress
		return out, nil
	}
	refused := func(err error) (toolbox.SiteAddress, error) {
		for known, why := range noAlias {
			if errors.Is(err, known) {
				return none(why)
			}
		}
		return out, err
	}
	ctx, stop := context.WithTimeout(ctx, aliasWait)
	defer stop()
	have, err := t.a.aliases.Find(ctx, host, out.Site)
	if err != nil {
		return refused(err)
	}
	if have != "" {
		out.Source, out.Address = toolbox.AddressAlias, have
		return out, nil
	}
	if byClient(c) && (c.Can == nil || !c.Can("mail.write")) {
		return none("you may not make one")
	}
	if c.Draft != "" && c.Kind == skillKind {
		return none("a draft makes none")
	}
	made, err := t.a.aliases.Make(ctx, host, out.Site)
	if err != nil {
		return refused(err)
	}
	out.Source, out.Address = toolbox.AddressNew, made
	in := vault.StashInput{Kind: vault.KindLogin, Name: out.Site, Username: made, Sites: []string{host}, Access: vault.AccessAll, NoClients: !byClient(c)}
	by := vault.StashActor{Kind: "agent", Name: cmp.Or(c.Label, c.ID)}
	switch {
	case byClient(c):
		by = vault.StashActor{Kind: "mcp", Name: cmp.Or(c.Client, c.ID)}
	case c.Kind == skillKind:
		by.Kind = "skill"
	}
	if _, err := t.a.Surfaces.Stash.Create(context.WithoutCancel(ctx), in, by); err != nil {
		t.a.Log.Warn("the login of a new alias was not saved", "site", out.Site)
		out.Next = "The alias is kept for this site, but it could not be saved as a login in Stash."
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
