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

	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/calls"
	"github.com/popcan-app/popcan/internal/capacity"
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
	maxEarly     = 200
)

var hookNames = map[string]string{
	hooks.Notification: "a notification", hooks.Mail: "a mail", hooks.SMS: "an SMS", hooks.Call: "a call", hooks.AppUpdated: "an app update", hooks.File: "a new file",
}

func hookName(kind string) string { return cmp.Or(hookNames[kind], "an event") }

// arrived gives an event to the runs that wait for it and to the hooks it starts. readable is false while a setting of
// the owner keeps such content from skills and agents.
func (a *App) arrived(ctx context.Context, e hooks.Event, code string, readable bool) {
	for _, v := range []*string{&e.Title, &e.Text, &e.From, &e.Name} {
		*v = string(a.hide([]byte(*v)))
	}
	if e.Path != "" && string(a.hide([]byte(e.Path))) != e.Path {
		e.Path = ""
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

// notificationID tells a notification from a later one with the same words.
func notificationID(n deviceapi.Notification, body string) string {
	ref := signals.NotificationRef(n.Key, n.Title, body)
	if n.PostTime <= 0 {
		return ref
	}
	return ref + postedAt + strconv.FormatInt(n.PostTime, 10)
}

const postedAt = "@"

// signalOf names what started a run as signals know it.
func signalOf(event string) string {
	if i := strings.LastIndex(event, postedAt); i >= 0 && strings.HasPrefix(event, hooks.Notification+":") {
		if _, err := strconv.ParseInt(event[i+1:], 10, 64); err == nil {
			return event[:i]
		}
	}
	return event
}

func (a *App) hookNotification(ctx context.Context, n deviceapi.Notification, body string, readable bool) {
	app := n.Target()
	if _, _, ok := deviceapi.ParseAppTarget(app); !ok {
		return
	}
	// The last message without a sender is the owner's own, or one a hook sent.
	if l := len(n.Messages); l > 0 && n.Messages[l-1].Sender == "" {
		return
	}
	e := hooks.Event{
		Kind: hooks.Notification, ID: notificationID(n, body), At: time.Now().UnixMilli(),
		App: app, Name: n.AppLabel, Title: n.Title, Text: body,
	}
	for _, m := range n.Messages {
		if m.Sender != "" {
			e.From = m.Sender
			e.Senders = append(e.Senders, m.Sender)
		}
	}
	a.arrived(ctx, e, "", readable && a.readable(ctx, hooks.Notification, e.ID, app))
}

func (a *App) hookMail(ctx context.Context, m mail.NewMail) {
	svc := a.Surfaces.Mail
	if svc == nil || m.Junk {
		return
	}
	// A mail from one of the owner's own mailboxes may be one a hook sent.
	own, err := svc.Accounts(ctx)
	if err != nil || slices.ContainsFunc(own.Items, func(x mail.MailAccount) bool {
		return strings.EqualFold(x.Address, m.From)
	}) {
		return
	}
	a.arrived(ctx, hooks.Event{
		Kind: hooks.Mail, ID: m.ID, At: m.At.UnixMilli(), From: m.From, Name: m.FromName, To: strings.Join(m.To, ", "), Title: m.Subject, Text: m.Text,
	}, m.Code, a.readable(ctx, hooks.Mail, m.ID, ""))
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
	a.arrived(ctx, hooks.Event{Kind: hooks.SMS, ID: m.ID, At: m.At.UnixMilli(), From: m.From, To: m.Number, Text: m.Text}, m.Code, a.readable(ctx, hooks.SMS, m.ID, ""))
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
	a.arrived(ctx, e, "", a.readable(ctx, hooks.Call, c.ID, ""))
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
		first := told.first(t.ID + n.What)
		if a.Audit != nil && (first || n.What != tasks.NoticeFull) {
			_ = a.Audit.Record(ctx, "hook", "hook."+n.What, n.Kind+":"+t.ID, http.StatusOK)
		}
		if a.Surfaces.Inbox == nil || !first {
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
	ag.Tasks.SetReadable(a.readable)
	ag.Tasks.OnEvent(a.hookNotice(bg, &told{}))
	ag.Tasks.OnDeleted(func(ctx context.Context, id string) {
		_ = ag.Data.DeleteOwner(ctx, toolbox.TaskOwner(id))
		a.endAsks(context.WithoutCancel(ctx))
	})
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
// is on a display of its own, which would be gone afterwards. The run lets its unit go meanwhile and takes it back after
// the phone (DECISIONS 200); at most half the runs that may run at once wait.
type arrivals struct {
	a     *App
	waits *capacity.Sem
}

var (
	errPhoneBusy = fmt.Errorf("%w: the event came, but the phone is busy with something else now", scripthost.ErrScript)
	errNoPlace   = fmt.Errorf("%w: the event came, but every place for a run is taken now", scripthost.ErrScript)
)

func (x arrivals) Await(ctx context.Context, c skills.CommCaller, w skills.Await) (hooks.Event, error) {
	w.Filter.App = x.a.ownCopy(ctx, w.Filter.App, c.Profile)
	if !x.waits.TryAcquire() {
		return hooks.Event{}, skills.ErrTooManyWaits
	}
	defer x.waits.Release()
	if !x.a.readable(ctx, w.Filter.On, "", w.Filter.App) {
		return hooks.Event{}, skills.ErrCommDenied
	}
	unit, aside := runs.SetAside(ctx)
	e, err := x.await(ctx, w)
	if aside {
		if back := unit(ctx); back != nil && ctx.Err() == nil {
			return hooks.Event{}, cmp.Or(err, errNoPlace)
		}
	}
	return e, err
}

func (x arrivals) await(ctx context.Context, w skills.Await) (hooks.Event, error) {
	if !w.KeepPhone {
		resume, held := x.pause(ctx)
		if resume != nil {
			e, err := x.wait(ctx, w)
			if back := resume(ctx, runLeaseWait); back != nil && ctx.Err() == nil {
				return hooks.Event{}, cmp.Or(err, errPhoneBusy)
			}
			return e, err
		}
		if held {
			w.Timeout = min(w.Timeout, skills.MaxPhoneWait)
		}
	}
	return x.wait(ctx, w)
}

// agentsMeet says whether agents may know anything of an app at all.
func (a *App) agentsMeet(ctx context.Context, app string) bool {
	if pkg, _, ok := deviceapi.ParseAppTarget(app); !ok || slices.Contains(a.keptApps(ctx), pkg) {
		return false
	}
	l, err := a.appRule(ctx, app, asks.Open)
	return err == nil && l != asks.Never
}

// readable says whether the settings of the owner let skills and agents read a kind of event, or the one with this id. app
// is whose notification it is: an app agents may never use tells them nothing either.
func (a *App) readable(ctx context.Context, kind, id, app string) bool {
	s := a.Surfaces
	switch kind {
	case hooks.Notification:
		if app != "" && !a.agentsMeet(ctx, app) {
			return false
		}
		return a.agentPolicy(ctx).Decide(agentpolicy.ReadPeople) == agentpolicy.Go && a.Notify.AppNotifications(ctx)
	case hooks.Mail:
		if s.Mail == nil {
			return false
		}
		ctx = asPrincipal(ctx, skills.CommCaller{ID: "hooks"})
		var err error
		if id == "" {
			_, err = s.Mail.MessagesAs(ctx, mail.MailFilter{Limit: 1})
		} else {
			_, err = s.Mail.MessageAs(ctx, id)
		}
		return err == nil
	case hooks.SMS:
		if id != "" {
			if _, err := a.Store.Q.TelMessageOnLine(ctx, id); err != nil {
				return false
			}
		}
		return s.Numbers != nil && s.Numbers.AgentsMayReadEverything(ctx)
	case hooks.Call:
		if id != "" {
			if _, err := a.Store.Q.CallLogGet(ctx, id); err != nil {
				return false
			}
		}
		return s.Calls != nil && s.Calls.MayRead(ctx, false) == nil
	case hooks.AppUpdated:
		return true
	case hooks.File:
		return a.readsFiles(ctx, app)
	}
	return false
}

// pause lets the main display go. held says that the run keeps it all the same, because the chat that started it works
// there too.
func (x arrivals) pause(ctx context.Context) (resume func(context.Context, time.Duration) error, held bool) {
	if x.a.Works == nil {
		return nil, false
	}
	cur, ok := work.From(ctx)
	if !ok {
		return nil, false
	}
	if n, on := x.a.Works.DisplayOf(cur); !on || n != 0 {
		return nil, false
	}
	if resume, ok = x.a.Works.Pause(cur); ok {
		return resume, false
	}
	return nil, true
}

func (x arrivals) wait(ctx context.Context, w skills.Await) (hooks.Event, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if m := x.a.Surfaces.Mail; w.Filter.On == hooks.Mail && m != nil {
		go poll(ctx, func() {
			if boxes := m.AgentMailboxes(ctx); len(boxes) > 0 {
				m.SyncMailboxes(ctx, boxes, signals.PollEvery)
			}
		})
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

func (a *App) arrivals() skills.Arrivals { return arrivals{a: a, waits: a.Capacity.Sem(capacity.Half)} }

func startedOn(kind string) string {
	if kind == "" {
		return ""
	}
	return " on " + hookName(kind)
}
