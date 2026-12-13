package agent

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/toolbox"
)

var (
	ErrStepBlocked = errors.New("agent: the owner blocks risky steps")
	ErrStepDenied  = errors.New("agent: the owner did not allow this step")
	ErrStepTooLong = errors.New("agent: this step's arguments are too long for the owner to review; split it into smaller steps")
)

const (
	AskInbox        = "inbox"
	AskPush         = "push"
	AskNever        = "never"
	AskBlock        = "block"
	ApprovalTTL     = 10 * time.Minute
	ApprovalAsker   = "agent"
	maxApprovalArgs = 8000
	approvalRefBase = "apr_"
)

var riskyScopes = []string{"net.fetch", "sandbox.exec"}

type Approval struct {
	Ref      string
	Sender   string
	Title    string
	Body     string
	Details  string
	Device   string
	GrantKey string
	TTL      time.Duration
	Chat     string
}

type Approvals interface {
	// Request posts the approval and returns its Inbox item, or allowedAlready when a standing grant covers it.
	Request(ctx context.Context, a Approval) (item string, allowedAlready bool, err error)
	// Withdraw takes back an approval nobody waits for any more.
	Withdraw(ctx context.Context, item string)
}

func Risky(t toolbox.Tool, c toolbox.Caller, args json.RawMessage) bool {
	if slices.Contains(riskyScopes, t.Scope) {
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
	v, ok := m[name]
	return ok && string(v) != "null" && string(v) != `""` && string(v) != "[]"
}

func (s *Service) Resolved(ref string, allowed bool) {
	s.mu.Lock()
	ch, ok := s.waits[ref]
	delete(s.waits, ref)
	s.mu.Unlock()
	if ok {
		ch <- allowed
	}
}

func (s *Service) approve(ctx context.Context, st Settings, l *live, caller toolbox.Caller, name string, args json.RawMessage) error {
	chat := l.chat
	t, ok := s.d.Box.Find(name)
	if !ok || !caller.Can(t.Scope) || !Risky(t, caller, args) {
		return nil
	}
	switch st.Ask {
	case AskNever:
		return nil
	case AskInbox, AskPush:
	default:
		return ErrStepBlocked
	}
	if s.d.Approvals == nil {
		return ErrStepBlocked
	}
	if len(args) > maxApprovalArgs {
		return ErrStepTooLong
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
	body := chat.Title
	if chat.Source == SourceTask {
		body = "Task: " + chat.Title
	}
	item, always, err := s.d.Approvals.Request(ctx, Approval{
		Ref: ref, Sender: l.name, Title: l.name + " wants to use " + t.Name, Body: body, Details: string(args),
		Device: chat.Device, GrantKey: "agent:" + t.Name, TTL: ApprovalTTL, Chat: chat.ID,
	})
	if err != nil {
		return ErrStepDenied
	}
	if always {
		return nil
	}
	timer := time.NewTimer(ApprovalTTL + time.Minute)
	defer timer.Stop()
	select {
	case ok := <-ch:
		if ok {
			return nil
		}
		return ErrStepDenied
	case <-timer.C:
		return ErrStepDenied
	case <-ctx.Done():
		s.d.Approvals.Withdraw(context.WithoutCancel(ctx), item)
		return ctx.Err()
	}
}
