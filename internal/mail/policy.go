package mail

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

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
	KeySMTPListen     = "mail.smtpListen"
	KeyCheckEvery     = "mail.checkEvery"
	KeyKeep           = "mail.keep"
	KeyRemoteImages   = "mail.remoteImages"
	KeyAgentRead      = "mail.agentRead"
	KeyAgentSend      = "mail.agentSend"
	KeyAgentCodes     = "mail.agentCodes"
	KeyAgentMailboxes = "mail.agentMailboxes"

	ReadNothing = "nothing"
	ReadCodes   = "codes"
	ReadAll     = "all"
	SendNever   = "never"
	SendAsk     = "ask"
	SendReplies = "replies"
	// SendAuto lets skills send once their run was agreed to, and asks about everybody else.
	SendAuto    = "auto"
	LeaksAsk    = "ask"
	LeaksAuto   = "auto"
	LeaksNever  = "never"
	ImagesNever = "never"
	ImagesKnown = "contacts"
	ImagesAll   = "always"
	CheckPush   = "push"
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
	return m.Code != "" || m.Receipt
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
	if v.read != ReadAll && v.read != ReadNothing {
		v.read = ReadCodes
	}
	for id := range strings.SplitSeq(s.cfg.Get(ctx, KeyAgentMailboxes), ",") {
		if id = strings.TrimSpace(id); id != "" && len(v.allowed) < MaxAccounts {
			v.allowed = append(v.allowed, id)
		}
	}
	return v
}

func (s *Service) agentSend(ctx context.Context) string {
	switch v := s.cfg.Get(ctx, KeyAgentSend); v {
	case SendNever, SendReplies, SendAuto:
		return v
	}
	return SendAsk
}

func (s *Service) AgentsMayUseCodes(ctx context.Context) bool {
	return s.cfg.Get(ctx, KeyAgentCodes) == "true"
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

func (s *Service) keepFor(ctx context.Context) time.Duration {
	days, err := strconv.Atoi(s.cfg.Get(ctx, KeyKeep))
	if err != nil || days <= 0 {
		return 0
	}
	return time.Duration(days) * 24 * time.Hour
}

func (s *Service) CheckEvery(ctx context.Context) time.Duration {
	switch s.cfg.Get(ctx, KeyCheckEvery) {
	case "15", CheckPush:
		return 15 * time.Minute
	}
	return 5 * time.Minute
}

func (s *Service) PushOn(ctx context.Context) bool {
	return s.cfg.Get(ctx, KeyCheckEvery) == CheckPush && s.watcher != nil
}

var receiptWords = []string{
	"receipt", "invoice", "order confirmation", "your order", "payment received", "payment confirmation",
	"billing statement", "has been charged", "thank you for your purchase", "чек", "квитанц", "счёт", "счет на оплату",
	"rechnung", "quittung", "factura", "recibo", "facture", "reçu",
}

func Receipt(text string) bool {
	if len(text) > 8192 {
		text = text[:8192]
	}
	low := strings.ToLower(text)
	for _, w := range receiptWords {
		if strings.Contains(low, w) {
			return true
		}
	}
	return false
}
