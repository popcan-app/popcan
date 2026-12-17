package app

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/calls"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/hooks"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/mail"
	"github.com/popcan-app/popcan/internal/numbers"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/signals"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/tasks"
	"github.com/popcan-app/popcan/internal/telephony"
	"github.com/popcan-app/popcan/internal/toolbox"
	"github.com/popcan-app/popcan/internal/work"
)

const (
	updatesEvery = 10 * time.Minute
	// maxWaits leaves most workers of the run queue to runs that do something.
	maxWaits = runs.DefaultWorkers / 2
	maxEarly = 200
)

var hookNames = map[string]string{
	hooks.Notification: "a notification", hooks.Mail: "a mail", hooks.SMS: "an SMS", hooks.Call: "a call", hooks.AppUpdated: "an app update",
}

func hookName(kind string) string { return cmp.Or(hookNames[kind], "an event") }

// arrived gives an event to the runs that wait for it and to the hooks it starts. readable is false while a setting of
// the owner keeps such content from skills and agents.
func (a *App) arrived(ctx context.Context, e hooks.Event, code string, readable bool) {
	for _, v := range []*string{&e.Title, &e.Text} {
		*v = string(a.hide([]byte(*v)))
	}
	if e = e.Clean(code); readable {
		a.hooks.Add(e)
	}
	a.gate.do(func() { a.Agents.Tasks.Event(context.WithoutCancel(ctx), e, readable) })
}

// hookGate keeps what comes before the tasks are ready: mail is fetched as soon as the server starts.
type hookGate struct {
	mu   sync.Mutex
	open bool
	held []func()
}

func (g *hookGate) do(f func()) {
	g.mu.Lock()
	if !g.open {
		if len(g.held) < maxEarly {
			g.held = append(g.held, f)
		}
		g.mu.Unlock()
		return
	}
	g.mu.Unlock()
	f()
}

func (g *hookGate) start() {
	g.mu.Lock()
	held := g.held
	g.open, g.held = true, nil
	g.mu.Unlock()
	for _, f := range held {
		f()
	}
}

func (a *App) hookNotification(ctx context.Context, n deviceapi.Notification, body string, readable bool) {
	app, user, ok := deviceapi.ParseAppTarget(n.Package)
	if !ok || user != 0 {
		return
	}
	e := hooks.Event{
		Kind: hooks.Notification, ID: signals.NotificationRef(n.Key, n.Title, body), At: time.Now().UnixMilli(),
		App: app, Name: n.AppLabel, Title: n.Title, Text: body,
	}
	for _, m := range n.Messages {
		if m.Sender != "" {
			e.From = m.Sender
			e.Senders = append(e.Senders, m.Sender)
		}
	}
	a.arrived(ctx, e, "", readable)
}

func (a *App) hookMail(ctx context.Context, m mail.NewMail) {
	svc := a.Surfaces.Mail
	if svc == nil || m.Trash {
		return
	}
	// A mail from one of the owner's own mailboxes may be one a hook sent.
	own, err := svc.Accounts(ctx)
	if err != nil || slices.ContainsFunc(own.Items, func(x mail.MailAccount) bool { return strings.EqualFold(x.Address, m.From) }) {
		return
	}
	boxes := svc.AgentMailboxes(ctx)
	a.arrived(ctx, hooks.Event{
		Kind: hooks.Mail, ID: m.ID, At: m.At.UnixMilli(), From: m.From, Name: m.FromName, To: strings.Join(m.To, ", "), Title: m.Subject, Text: m.Text, Mailbox: m.Account,
	}, m.Code, len(boxes) == 0 || slices.Contains(boxes, m.Account))
}

func (a *App) ownNumber(ctx context.Context, n string) bool {
	lines, err := a.Store.Q.TelLineList(ctx)
	if err != nil {
		return true
	}
	for _, l := range lines {
		if telephony.Normalize(l.Number) == telephony.Normalize(n) {
			return true
		}
	}
	return false
}

func (a *App) hookSMS(ctx context.Context, m numbers.NewSMS) {
	svc := a.Surfaces.Numbers
	if svc == nil || a.ownNumber(ctx, m.From) {
		return
	}
	a.arrived(ctx, hooks.Event{Kind: hooks.SMS, ID: m.ID, At: m.At.UnixMilli(), From: m.From, To: m.Number, Text: m.Text}, m.Code, svc.AgentsMayReadEverything(ctx))
}

func (a *App) hookCall(ctx context.Context, w calls.Written) {
	svc := a.Surfaces.Calls
	if svc == nil {
		return
	}
	c, err := a.Store.Q.CallLogGet(ctx, w.Call)
	if err != nil || c.Direction != string(telephony.In) || a.ownNumber(ctx, c.Peer) {
		return
	}
	t, err := svc.Transcript(ctx, w.Call)
	if err != nil {
		return
	}
	var text strings.Builder
	for _, p := range t.Parts {
		if p.Text == "" || text.Len() > hooks.MaxText {
			continue
		}
		fmt.Fprintf(&text, "%s: %s\n", p.Side, p.Text)
	}
	e := hooks.Event{Kind: hooks.Call, ID: c.ID, At: time.Now().UnixMilli(), From: c.Peer, Text: text.String(), Seconds: int(c.Duration)}
	if l, err := a.Store.Q.TelLineGet(ctx, c.LineID); err == nil {
		e.To = l.Number
	}
	a.arrived(ctx, e, "", svc.MayRead(ctx, false) == nil)
}

func (a *App) hookUpdated(ctx context.Context, pk deviceapi.Package, was string, code int64) {
	a.arrived(ctx, hooks.Event{
		Kind: hooks.AppUpdated, ID: pk.Package + ":" + strconv.FormatInt(pk.VersionCode, 10) + ":" + strconv.FormatInt(pk.LastUpdate, 10), At: time.Now().UnixMilli(),
		App: pk.Package, Version: pk.VersionName, VersionCode: pk.VersionCode, PreviousVersion: was, PreviousCode: code,
	}, "", true)
}

type told struct {
	mu   sync.Mutex
	days map[string]string
}

// first is true once a day for a key.
func (t *told) first(key string) bool {
	day := time.Now().Format(time.DateOnly)
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.days[key] == day {
		return false
	}
	if t.days == nil || len(t.days) > tasks.MaxTasks*4 {
		t.days = map[string]string{}
	}
	t.days[key] = day
	return true
}

// hookNotice says in the audit log and the Inbox which hook did what on which kind of event, and never what the event says.
func (a *App) hookNotice(ctx context.Context, told *told) func(tasks.Task, tasks.Notice) {
	return func(t tasks.Task, n tasks.Notice) {
		if a.Audit != nil {
			_ = a.Audit.Record(ctx, "hook", "hook."+n.What, n.Kind+":"+t.ID, http.StatusOK)
		}
		if a.Surfaces.Inbox == nil || !told.first(t.ID+n.What) {
			return
		}
		m := inbox.Message{Kind: inbox.KindInfo, Source: "agent", Sender: "Tasks", SenderKey: "tasks:hooks", Task: t.Name, TaskID: t.ID}
		on := hookName(n.Kind)
		switch n.What {
		case tasks.NoticeStarted:
			m.Title, m.Body = "A hook ran: "+t.Name, "It was started by "+on+". Later runs of today are only in Tasks."
		case tasks.NoticeLoop:
			m.Title, m.Body = "A hook rests for an hour: "+t.Name, "It ran "+strconv.Itoa(tasks.MaxChain)+" times in a row on "+on+" that came while it ran, as if its own runs caused them. Turn it off and on in Tasks to go on now."
		case tasks.NoticeFull:
			m.Title, m.Body = "A hook gets too much: "+t.Name, strconv.Itoa(tasks.MaxQueuedEvents)+" events wait for it already, so it skipped "+on+". Narrow its filter."
		default:
			return
		}
		_, _ = a.Surfaces.Inbox.Post(ctx, m)
	}
}

// wireHooks connects tasks with their files and with what happens outside.
func (a *App) wireHooks(ctx context.Context) {
	ag := &a.Agents
	bg := context.WithoutCancel(ctx)
	ag.Tasks.SetFiles(ag.Skills)
	ag.Tasks.OnEvent(a.hookNotice(bg, &told{}))
	ag.Tasks.OnDeleted(func(ctx context.Context, id string) { _ = ag.Data.DeleteOwner(ctx, toolbox.TaskOwner(id)) })
	ag.Skills.OnTasksLanded(func(ctx context.Context, l skills.Landed) {
		var by *tasks.Author
		if l.By.Kind != "" {
			by = &tasks.Author{Kind: l.By.Kind, ID: l.By.ID, Label: l.By.Label, Accepted: l.Accepted, Slugs: l.Tasks}
		}
		if err := ag.Tasks.SyncFiles(ctx, by); err != nil {
			a.Log.Warn("the tasks could not follow their files", "err", err)
		}
	})
	if err := ag.Tasks.SyncFiles(ctx, nil); err != nil {
		a.Log.Warn("the tasks could not follow their files", "err", err)
	}
	a.background(ctx, func(ctx context.Context) {
		t := time.NewTicker(updatesEvery)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
			if p := a.presence.Load(); p != nil && ag.Tasks.HasHook(ctx, hooks.AppUpdated) {
				p.refresh(ctx)
			}
		}
	})
}

// arrivals lets a run wait for an event. It holds the phone meanwhile only when the run asks for that, or when the run
// is on a display of its own, which would be gone afterwards.
type arrivals struct {
	a     *App
	waits chan struct{}
}

var errPhoneBusy = fmt.Errorf("%w: the event came, but the phone is busy with something else now", scripthost.ErrScript)

func (x arrivals) Await(ctx context.Context, _ skills.CommCaller, w skills.Await) (hooks.Event, error) {
	select {
	case x.waits <- struct{}{}:
		defer func() { <-x.waits }()
	default:
		return hooks.Event{}, skills.ErrTooManyWaits
	}
	if !x.readable(ctx, w.Filter.On) {
		return hooks.Event{}, skills.ErrCommDenied
	}
	if !w.KeepPhone && x.a.Works != nil {
		if cur, ok := work.From(ctx); ok {
			if n, held := x.a.Works.DisplayOf(cur); held && n == 0 {
				if resume, ok := x.a.Works.Pause(cur); ok {
					e, err := x.wait(ctx, w)
					if back := resume(ctx, runLeaseWait); back != nil && ctx.Err() == nil {
						return hooks.Event{}, cmp.Or(err, errPhoneBusy)
					}
					return e, err
				}
			}
		}
	}
	return x.wait(ctx, w)
}

func (x arrivals) readable(ctx context.Context, kind string) bool {
	s := x.a.Surfaces
	switch kind {
	case hooks.Notification:
		return x.a.Notify.AppNotifications(ctx)
	case hooks.Mail:
		return s.Mail != nil
	case hooks.SMS:
		return s.Numbers != nil && s.Numbers.AgentsMayReadEverything(ctx)
	case hooks.Call:
		return s.Calls != nil && s.Calls.MayRead(ctx, false) == nil
	}
	return false
}

func (x arrivals) wait(ctx context.Context, w skills.Await) (hooks.Event, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if m := x.a.Surfaces.Mail; w.Filter.On == hooks.Mail && m != nil && !m.PushOn(ctx) {
		go poll(ctx, func() { m.SyncMailboxes(ctx, m.AgentMailboxes(ctx), signals.PollEvery) })
	}
	return x.a.hooks.Wait(ctx, w.Since, w.Timeout, func(e hooks.Event) bool { return w.Filter.Match(e) && !w.Seen(e.ID) })
}

func poll(ctx context.Context, f func()) {
	t := time.NewTicker(signals.PollEvery)
	defer t.Stop()
	for {
		f()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (a *App) arrivals() skills.Arrivals { return arrivals{a: a, waits: make(chan struct{}, maxWaits)} }

func startedOn(kind string) string {
	if kind == "" {
		return ""
	}
	return " on " + hookName(kind)
}
