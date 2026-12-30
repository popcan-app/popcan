package agent

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"slices"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"

	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/hooks"
	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/toolbox"
)

var (
	ErrStepBlocked = errors.New("agent: the owner cannot be asked about this step")
	ErrStepDenied  = errors.New("agent: the owner did not allow this step")
	ErrStepWaits   = errors.New("agent: the owner is asked in the Inbox to allow this step, and nobody waits here: the phone was released. Finish now. This chat goes on by itself after the answer; then make exactly the same call again")
	ErrStepTooLong = errors.New("agent: this step's arguments are too long for the owner to review; split it into smaller steps")
)

const (
	AskInbox        = "inbox"
	AskNever        = "never"
	ApprovalTTL     = 10 * time.Minute
	ApprovalAsker   = "agent"
	maxApprovalArgs = 8000
	approvalRefBase = "apr_"
	// maxGrantKey is what the Inbox keeps of a key: a longer one would be cut and cover something else too.
	maxGrantKey = 200
)

var riskyScopes = []string{"net.fetch"}

type Approval struct {
	Ref      string
	Sender   string
	Title    string
	Body     string
	Details  string
	GrantKey string
	TTL      time.Duration
	Chat     string
	Tool     string
	// Caller is the agent caller the step is for.
	Caller string
	// OnlyOwner steps take no standing grant or automatic approval.
	OnlyOwner bool
}

type StepAnswer int

const (
	StepWaits StepAnswer = iota
	StepAllowed
	StepDenied
)

type Approvals interface {
	// Request posts the approval and returns its Inbox item, or allowedAlready when a standing grant covers it.
	Request(ctx context.Context, a Approval) (item string, allowedAlready bool, err error)
	// Withdraw takes back an approval nobody waits for any more.
	Withdraw(ctx context.Context, item string)
	// Passed records a step that needed no answer, because the owner lets agents work on their own.
	Passed(ctx context.Context, a Approval)
	// Later asks for a step of a chat nobody watches. It is allowed once the owner answered the same request.
	Later(ctx context.Context, a Approval) (StepAnswer, error)
}

type GrantLister interface {
	StandingGrants(ctx context.Context) ([]string, error)
}

func browserReadSite(key, session string) (string, bool) {
	rest, ok := strings.CutPrefix(key, "agent:http_fetch via browser to read ")
	if !ok {
		return "", false
	}
	site := rest
	if session == "" {
		if strings.Contains(rest, " ") {
			return "", false
		}
	} else {
		site, ok = strings.CutSuffix(rest, " in session "+session)
		if !ok || strings.Contains(site, " ") {
			return "", false
		}
	}
	if site == "" || strings.ContainsAny(site, "\t\r\n*") {
		return "", false
	}
	return site, true
}

func browserSitesFor(ctx context.Context, approvals Approvals, ask string, onlyOwner bool, args json.RawMessage) (context.Context, bool) {
	if ask == AskNever {
		return ctx, false
	}
	var a struct{ URL, Via, Method, Session string }
	if json.Unmarshal(args, &a) != nil || a.Via != viaBrowser {
		return ctx, false
	}
	var sites []string
	if u, err := url.Parse(a.URL); err == nil && net.ParseIP(u.Hostname()) == nil {
		if site, err := publicsuffix.EffectiveTLDPlusOne(strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))); err == nil && site != "" {
			sites = append(sites, site)
		}
	}
	if len(sites) > 0 && !onlyOwner && !fetch.Changes(a.Method) {
		if gl, ok := approvals.(GrantLister); ok {
			if keys, err := gl.StandingGrants(ctx); err == nil {
				for _, k := range keys {
					if other, ok := browserReadSite(k, a.Session); ok && !slices.Contains(sites, other) {
						sites = append(sites, other)
					}
				}
			}
		}
	}
	return fetch.WithBrowserSites(ctx, sites), true
}

func Risky(t toolbox.Tool, c toolbox.Caller, args json.RawMessage) bool {
	if c.App != "" && t.Name == "http_fetch" {
		// In the chat of an app it only reads public pages: no headers, no body, no sign-in of the owner.
		return false
	}
	if slices.Contains(riskyScopes, t.Scope) || t.Asks {
		return true
	}
	can := func(scope string) bool { return c.Can != nil && c.Can(scope) }
	switch t.Name {
	case "terminal_run":
		return can("devices.control")
	case "assets_save":
		return can("net.fetch") && (argSet(args, "url") || argSet(args, "urls"))
	case "tasks_schedule":
		return argSet(args, "prompt")
	}
	return false
}

func argSet(args json.RawMessage, name string) bool {
	var m map[string]json.RawMessage
	if json.Unmarshal(args, &m) != nil {
		return true
	}
	for k, v := range m {
		if strings.EqualFold(k, name) && string(v) != "null" && string(v) != `""` && string(v) != "[]" {
			return true
		}
	}
	return false
}

// grantOf is what a standing answer covers, and how the question says it when that is less than the whole tool. A request
// with the owner's sign-in counts for one site, one session and one kind; without a site there is no standing answer.
func grantOf(t toolbox.Tool, args json.RawMessage) (key, covers string) {
	key = "agent:" + t.Name
	if t.Name != "http_fetch" {
		return key, ""
	}
	var a struct{ URL, Via, Method, Session string }
	if json.Unmarshal(args, &a) != nil {
		return "", ""
	}
	if a.Via != viaBrowser {
		return key, ""
	}
	u, err := url.Parse(a.URL)
	if err != nil || net.ParseIP(u.Hostname()) != nil {
		return "", ""
	}
	site, err := publicsuffix.EffectiveTLDPlusOne(strings.ToLower(strings.TrimSuffix(u.Hostname(), ".")))
	if err != nil {
		return "", ""
	}
	kind, does := "read", "reading pages of"
	if fetch.Changes(a.Method) {
		kind, does = "change", "requests that can change something at"
	}
	in, where := "", "your normal sign-in"
	if a.Session != "" {
		in, where = " in session "+a.Session, "the session "+quoted(a.Session)
	}
	if key += " via browser to " + kind + " " + site + in; len(key) > maxGrantKey {
		return "", ""
	}
	return key, "“Always” counts only for " + does + " " + quoted(site) + " and its subdomains with " + where + "."
}

// Resolved gives an answer to the step that waits for it, if one does.
func (s *Service) Resolved(ref string, allowed bool) bool {
	s.mu.Lock()
	ch, ok := s.waits[ref]
	delete(s.waits, ref)
	s.mu.Unlock()
	if ok {
		ch <- allowed
	}
	return ok
}

func eventName(kind string) string {
	switch kind {
	case hooks.Notification:
		return "a notification"
	case hooks.Mail:
		return "a mail"
	case hooks.SMS:
		return "an SMS"
	case hooks.Call:
		return "a call"
	case skills.CallerService:
		return "a program that calls a service"
	}
	return "an app update"
}

func outlives(tool string, args json.RawMessage) bool {
	return tool == "tasks_schedule" || tool == "store_install" || tool == "store_updates" && argSet(args, "install")
}

func (s *Service) approve(ctx context.Context, st Settings, l *live, caller toolbox.Caller, name string, args json.RawMessage) (context.Context, error) {
	chat := l.chat
	chat.Title = s.titleOf(l)
	t, ok := s.d.Box.Find(name)
	if ok && t.Group == toolbox.GroupExternal && !caller.ReachesExternal() {
		return ctx, nil
	}
	// A schedule and an app outlive the chat, so a message may not plant one, nor change something through the owner's MCP servers.
	plants := chat.Event != "" && (outlives(t.Name, args) || t.Group == toolbox.GroupExternal && t.Mutates)
	title, assisted := "", false
	if ok && chat.Source == SourceAssist && caller.Can(t.Scope) {
		title, assisted = s.assistStep(ctx, t, args)
	}
	if !ok || !caller.Can(t.Scope) || !plants && !assisted && !Risky(t, caller, args) {
		return ctx, nil
	}
	does, what := s.words(ctx, t, args)
	grant, covers := grantOf(t, args)
	a := Approval{
		Sender: l.name, Title: l.name + " wants to " + does, Body: chat.Title, Details: string(args), GrantKey: grant, TTL: ApprovalTTL, Chat: chat.ID,
		Tool: t.Name, Caller: caller.ID,
	}
	ask := st.Ask
	if chat.byClient() {
		a.Body, a.GrantKey, a.OnlyOwner = "Asked for by the API client "+clientName(chat.Client)+": "+chat.Title, "", true
		if ask == AskNever {
			ask = AskInbox
		}
	}
	if chat.Source == SourceTask {
		a.Body = "Task: " + chat.Title
	}
	if t.Asks {
		a.GrantKey, a.OnlyOwner = "", true
		if ask == AskNever {
			ask = AskInbox
		}
	}
	if chat.Event != "" {
		// Whoever sent what started this chat had a say in its steps, so no standing answer covers them.
		a.Body, a.GrantKey, a.OnlyOwner = "Task: "+chat.Title+", started by "+eventName(chat.Event), "", true
		if ask == AskNever {
			ask = AskInbox
		}
	}
	if chat.Source == SourceAssist {
		// The owner said this goal aloud and may not see the screen: each risky step is theirs to allow, every time.
		a.Body, a.GrantKey, a.OnlyOwner = "Assist: "+chat.Title, "", true
		if title != "" {
			a.Title = title
		}
		if ask == AskNever {
			ask = AskInbox
		}
	}
	if covers != "" && a.GrantKey != "" {
		what += "\n" + covers
	}
	if what != "" {
		a.Body = what + "\n\n" + a.Body
	}
	if ask == AskNever {
		if s.d.Approvals != nil {
			s.d.Approvals.Passed(ctx, a)
		}
		return ctx, nil
	}
	if s.d.Approvals == nil {
		return ctx, ErrStepBlocked
	}
	if len(args) > maxApprovalArgs {
		return ctx, ErrStepTooLong
	}
	approvedCtx := func() context.Context {
		if name == "http_fetch" {
			if c, ok := browserSitesFor(ctx, s.d.Approvals, ask, a.OnlyOwner, args); ok {
				return c
			}
		}
		return ctx
	}
	if chat.unattended() {
		switch v, err := s.d.Approvals.Later(ctx, a); {
		case err != nil || v == StepDenied:
			return ctx, ErrStepDenied
		case v == StepAllowed:
			return approvedCtx(), nil
		}
		return ctx, ErrStepWaits
	}
	ref := ids.New(approvalRefBase)
	ch := make(chan bool, 1)
	s.mu.Lock()
	s.waits[ref] = ch
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.waits, ref)
		s.mu.Unlock()
	}()
	a.Ref = ref
	item, always, err := s.d.Approvals.Request(ctx, a)
	if err != nil {
		return ctx, ErrStepDenied
	}
	if always {
		return approvedCtx(), nil
	}
	timer := time.NewTimer(ApprovalTTL + time.Minute)
	defer timer.Stop()
	select {
	case ok := <-ch:
		if ok {
			return approvedCtx(), nil
		}
		return ctx, ErrStepDenied
	case <-timer.C:
		return ctx, ErrStepDenied
	case <-ctx.Done():
		s.d.Approvals.Withdraw(context.WithoutCancel(ctx), item)
		return ctx, ctx.Err()
	}
}
