package inbox

import "context"

// PushKind is why an item also goes to the browsers of the owner that asked for it. The empty one stays in the Inbox.
type PushKind string

const (
	PushApproval PushKind = "approval"
	PushQuestion PushKind = "question"
	PushSignIn   PushKind = "signin"
	PushFailure  PushKind = "failure"
	PushServers  PushKind = "servers"
	PushCall     PushKind = "call"
	PushMessage  PushKind = "message"
	PushSupport  PushKind = "support"
	PushApp      PushKind = "app"
	PushAppCall  PushKind = "appcall"
	// PushServerApp is of an app on the server, whose own choice alone decides.
	PushServerApp PushKind = "serverapp"
)

func (it InboxItem) Push() PushKind { return it.push }

// OnPush sets which kinds the owner wants beside the requests, which always go, and who hears that something came or was
// settled.
func (s *Service) OnPush(wants func(ctx context.Context, k PushKind) bool, changed func(ctx context.Context)) {
	s.mu.Lock()
	s.pushes, s.changes = wants, changed
	s.mu.Unlock()
}

func (s *Service) pushed(ctx context.Context, k PushKind) string {
	s.mu.RLock()
	wants := s.pushes
	s.mu.RUnlock()
	if k == "" || wants == nil || !wants(ctx, k) {
		return ""
	}
	return string(k)
}

func (s *Service) changed(ctx context.Context) {
	s.mu.RLock()
	f := s.changes
	s.mu.RUnlock()
	if f != nil {
		f(ctx)
	}
}

func (n Notification) push() PushKind {
	switch {
	case n.Old:
		return ""
	case n.Call:
		return PushAppCall
	}
	return PushApp
}
