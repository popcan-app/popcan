package api

import (
	"context"
	"net/http"
	"strings"
	"sync"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/auth"
)

// MemberCookie holds the session of a person the owner invited. No operation reads it but those marked with Members.
const MemberCookie = "popcan_member"

// MemberSignIns answers who a member's token belongs to: a principal of the kind auth.KindMember with a Person.
type MemberSignIns interface {
	Member(ctx context.Context, token string) (auth.Principal, error)
}

// Members lets a member in where otherwise only the owner's session gets. When a request has both cookies, the
// owner's counts. The handler checks what is this member's.
func Members(op huma.Operation) huma.Operation {
	if op.Metadata == nil {
		op.Metadata = map[string]any{}
	}
	op.Metadata["members"] = true
	op.Security = []map[string][]string{{"session": {}}, {"member": {}}}
	return op
}

// SetMembers says who knows the members. Without it nobody is one.
func (s *Server) SetMembers(m MemberSignIns) { s.members = m }

func (s *Server) memberOf(ctx context.Context, op *huma.Operation, r *http.Request, secure bool) (auth.Principal, string, bool) {
	if s.members == nil || op == nil || op.Metadata["members"] != true || r == nil {
		return auth.Principal{}, "", false
	}
	token := cookieOf(r, MemberCookie, secure)
	if !strings.HasPrefix(token, auth.MemberPrefix) {
		return auth.Principal{}, "", false
	}
	p, err := s.members.Member(ctx, token)
	if err != nil || p.Kind != auth.KindMember || p.Person == "" {
		return auth.Principal{}, "", false
	}
	return p, token, true
}

// Switched is an operation of a part that can be off. Then everybody who would get in gets 409 with the code off, before
// the owner is asked about anything.
func Switched(op huma.Operation, on func(context.Context) bool) huma.Operation {
	if op.Metadata == nil {
		op.Metadata = map[string]any{}
	}
	op.Metadata["on"] = on
	return op
}

// ErrOff is what a part that is off answers.
func ErrOff() error { return Coded(http.StatusConflict, "off", "this part of Popcan is off") }

func (s *Server) off(ctx huma.Context, op *huma.Operation) bool {
	if op == nil {
		return false
	}
	on, ok := op.Metadata["on"].(func(context.Context) bool)
	if !ok || on(ctx.Context()) {
		return false
	}
	ctx.SetHeader("Content-Type", "application/problem+json")
	ctx.SetStatus(http.StatusConflict)
	_ = s.API.Marshal(ctx.BodyWriter(), "application/json", ErrOff())
	return true
}

// Mux remembers its patterns, so that a test can walk every route.
type Mux struct {
	*http.ServeMux

	mu       sync.Mutex
	patterns []string
}

func (m *Mux) Handle(pattern string, h http.Handler) {
	m.mu.Lock()
	m.patterns = append(m.patterns, pattern)
	m.mu.Unlock()
	m.ServeMux.Handle(pattern, h)
}

func (m *Mux) HandleFunc(pattern string, h func(http.ResponseWriter, *http.Request)) {
	m.Handle(pattern, http.HandlerFunc(h))
}

func (m *Mux) Patterns() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.patterns...)
}
