package mail

import (
	"context"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/agentpolicy"
	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/codes"
	"github.com/popcan-app/popcan/internal/mailalias"
)

const (
	KeyAliasDomains   = "mail.aliasDomains"
	KeyAliasNaming    = "mail.aliasNaming"
	KeyAliasPerSignup = "mail.aliasPerSignup"
	KeyAliasLeaks     = "mail.aliasLeaks"
	KeyAliasMailbox   = "mail.aliasMailbox"
	KeyAgentRead      = agentpolicy.KeyRead
	KeyAgentSend      = agentpolicy.KeySend
	KeyAgentMailboxes = "mail.agentMailboxes"

	ReadNothing = agentpolicy.ReadNothing
	ReadCodes   = agentpolicy.ReadCodes
	ReadAll     = agentpolicy.ReadAll
	SendNever   = agentpolicy.Never
	LeaksAsk    = "ask"
	LeaksAuto   = "auto"
	LeaksNever  = "never"
)

type view struct {
	agent   bool
	read    string
	allowed []string
}

func (v view) sees(account string) bool {
	return !v.agent || len(v.allowed) == 0 || slices.Contains(v.allowed, account)
}

func (v view) allowedArg() string {
	if !v.agent || len(v.allowed) == 0 {
		return ""
	}
	return "," + strings.Join(v.allowed, ",") + ","
}

func (v view) mayRead(m MailMessageSummary) bool {
	if !v.agent {
		return true
	}
	switch {
	case v.read == ReadNothing, !v.sees(m.Account):
		return false
	case v.read == ReadAll:
		return true
	}
	return m.Code != ""
}

func isAgent(ctx context.Context) (bool, string) {
	p, ok := api.PrincipalFrom(ctx)
	if !ok {
		return false, ""
	}
	return p.Kind != "owner", p.TokenID
}

func (s *Service) viewFor(ctx context.Context) view {
	agent, _ := isAgent(ctx)
	if !agent {
		return view{}
	}
	v := view{agent: true, read: s.cfg.Get(ctx, KeyAgentRead)}
	if v.read != ReadAll && v.read != ReadCodes {
		v.read = ReadNothing
	}
	for id := range strings.SplitSeq(s.cfg.Get(ctx, KeyAgentMailboxes), ",") {
		if id = strings.TrimSpace(id); id != "" && len(v.allowed) < MaxAccounts {
			v.allowed = append(v.allowed, id)
		}
	}
	return v
}

func (s *Service) neverSends(ctx context.Context) bool {
	v := s.cfg.Get(ctx, KeyAgentSend)
	return v != agentpolicy.Ask && v != agentpolicy.Limit
}

func (s *Service) AgentsMayUseCodes(ctx context.Context) bool {
	v := s.cfg.Get(ctx, KeyAgentRead)
	return v == ReadCodes || v == ReadAll
}

// AgentMailboxes are the mailboxes agents may read codes from; empty means all.
func (s *Service) AgentMailboxes(ctx context.Context) []string {
	return s.viewFor(api.WithPrincipal(ctx, auth.Principal{Kind: "token"})).allowed
}

func (s *Service) CodeAccess(ctx context.Context) codes.Access {
	v := s.viewFor(ctx)
	if !v.agent {
		return codes.Access{Allowed: true}
	}
	return codes.Access{Agent: true, Allowed: s.AgentsMayUseCodes(ctx), Mailboxes: v.allowed}
}

func (s *Service) leakPolicy(ctx context.Context) string {
	switch v := s.cfg.Get(ctx, KeyAliasLeaks); v {
	case LeaksAuto, LeaksNever:
		return v
	}
	return LeaksAsk
}

func (s *Service) aliasNaming(ctx context.Context) string {
	switch v := s.cfg.Get(ctx, KeyAliasNaming); v {
	case mailalias.NamingWords, mailalias.NamingLetters:
		return v
	}
	return mailalias.NamingSite
}

func (s *Service) aliasDomains(ctx context.Context) []string {
	return mailalias.ParseDomains(s.cfg.Get(ctx, KeyAliasDomains))
}
