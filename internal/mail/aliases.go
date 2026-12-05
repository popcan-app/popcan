package mail

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/ids"
	"github.com/popcan-app/popcan/internal/mailalias"
	"github.com/popcan-app/popcan/internal/mailparse"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/textcap"
)

const (
	MaxAliases       = 1000
	MaxBlocked       = 1000
	maxAliasSenders  = 100
	maxRecentDrops   = 1024
	maxCandidates    = 60
	aliasPrefix      = "mal_"
	creatorOwner     = "owner"
	creatorToken     = "token"
	day              = 24 * 60 * 60
	dropsKeptForDays = 31
)

type MailAliasRef struct {
	ID      string `json:"id"`
	Address string `json:"address"`
	Site    string `json:"site"`
	Enabled bool   `json:"enabled"`
	Leaks   int    `json:"leaks"`
}

type MailAlias struct {
	ID          string `json:"id"`
	Address     string `json:"address"`
	Site        string `json:"site"`
	SiteDomain  string `json:"siteDomain,omitempty"`
	Note        string `json:"note"`
	Creator     string `json:"creator"`
	CreatorKind string `json:"creatorKind" enum:"owner,token"`
	Enabled     bool   `json:"enabled"`
	Mails       int    `json:"mails"`
	Blocked     int    `json:"blocked"`
	Leaks       int    `json:"leaks"`
	Last        int64  `json:"last"`
	Created     int64  `json:"created"`
}

type MailAliasList struct {
	Items       []MailAlias `json:"items"`
	Domains     []string    `json:"domains"`
	Total       int         `json:"total"`
	Forwarded   int         `json:"forwarded"`
	Leaked      int         `json:"leaked"`
	BlockedWeek int         `json:"blockedWeek"`
	Naming      string      `json:"naming" enum:"site,words,letters"`
	PerSignup   bool        `json:"perSignup"`
	Leaks       string      `json:"leaks" enum:"ask,auto,never"`
	Mailbox     string      `json:"mailbox"`
}

type MailAliasInput struct {
	Site   string `json:"site,omitempty" maxLength:"200"`
	Note   string `json:"note,omitempty" maxLength:"200"`
	Domain string `json:"domain,omitempty" maxLength:"253"`
}

type MailAliasPatch struct {
	Enabled *bool   `json:"enabled,omitempty"`
	Note    *string `json:"note,omitempty" maxLength:"200"`
}

type MailBlocked struct {
	Sender  string `json:"sender"`
	Hits    int    `json:"hits"`
	Created int64  `json:"created"`
}

type MailSender struct {
	Address string `json:"address"`
	Mails   int    `json:"mails"`
}

type route struct {
	alias   string
	account string
	leak    bool
	drop    bool
	trash   bool
	effects []func(ctx context.Context)
}

func (r *route) then(f func(ctx context.Context)) {
	r.effects = append(r.effects, f)
}

func (r route) apply(ctx context.Context) {
	for _, f := range r.effects {
		f(ctx)
	}
}

func (s *Service) firstDrop(key string) bool {
	s.dropMu.Lock()
	defer s.dropMu.Unlock()
	if _, ok := s.drops[key]; ok {
		return false
	}
	if s.drops == nil {
		s.drops = map[string]struct{}{}
	}
	if len(s.dropOrder) >= maxRecentDrops {
		delete(s.drops, s.dropOrder[0])
		s.dropOrder = s.dropOrder[1:]
	}
	s.drops[key] = struct{}{}
	s.dropOrder = append(s.dropOrder, key)
	return true
}

func aliasRef(a db.MailAlias) MailAliasRef {
	return MailAliasRef{ID: a.ID, Address: a.Address, Site: a.Site, Enabled: a.Enabled == 1}
}

func toAlias(a db.MailAlias, leaks map[string]int) MailAlias {
	return MailAlias{
		ID: a.ID, Address: a.Address, Site: a.Site, SiteDomain: a.SiteDomain, Note: a.Note, Creator: a.Creator,
		CreatorKind: a.CreatorKind, Enabled: a.Enabled == 1, Mails: int(a.Mails), Blocked: int(a.Blocked),
		Leaks: leaks[a.ID], Last: a.LastAt, Created: a.CreatedAt,
	}
}

func (s *Service) leakCount(ctx context.Context, id string) int {
	n, _ := s.st.Q.MailAliasSenderCount(ctx, id)
	return int(n)
}

func (s *Service) today() int64 { return s.now().Unix() / day }

func (s *Service) dropHit(ctx context.Context) {
	_ = s.st.Q.MailDropHit(ctx, s.today())
}

func (s *Service) aliasMailbox(ctx context.Context) string {
	id := s.cfg.Get(ctx, KeyAliasMailbox)
	if id == "" {
		return ""
	}
	if _, err := s.st.Q.MailAccountGet(ctx, id); err != nil {
		return ""
	}
	return id
}

func normalizeSender(in string) (string, bool) {
	v := strings.ToLower(strings.TrimSpace(in))
	if strings.Contains(v, "@") && !strings.HasPrefix(v, "@") {
		return v, validAddress(v)
	}
	d := mailalias.ParseDomains(strings.TrimPrefix(v, "@"))
	if len(d) != 1 || d[0] != strings.TrimPrefix(v, "@") {
		return "", false
	}
	return "@" + d[0], true
}

func (s *Service) route(ctx context.Context, p mailparse.Message, rcpts []string) route {
	var r route
	from := strings.ToLower(p.From.Addr)
	if from != "" {
		if hit, err := s.st.Q.MailBlockedMatch(ctx, db.MailBlockedMatchParams{Addr: from, Domain: "@" + mailalias.Domain(from)}); err == nil {
			r.trash = true
			r.then(func(ctx context.Context) {
				_ = s.st.Q.MailBlockedHit(ctx, hit)
				s.dropHit(ctx)
			})
		}
	}
	domains := s.aliasDomains(ctx)
	if len(domains) == 0 {
		return r
	}
	cands := make([]string, 0, maxCandidates)
	cands = append(cands, rcpts...)
	for _, list := range [][]mailparse.Address{p.DeliveredTo, p.To, p.Cc} {
		for _, a := range list {
			cands = append(cands, a.Addr)
		}
	}
	now := s.now().Unix()
	for i, c := range cands {
		if i == maxCandidates {
			break
		}
		c = strings.ToLower(strings.TrimSpace(c))
		if !slices.Contains(domains, mailalias.Domain(c)) {
			continue
		}
		a, err := s.st.Q.MailAliasByAddress(ctx, c)
		if err != nil {
			continue
		}
		r.alias = a.ID
		r.account = s.aliasMailbox(ctx)
		if a.Enabled != 1 {
			trashed := r.trash
			r.drop = true
			r.then(func(ctx context.Context) {
				_ = s.st.Q.MailAliasBlockedHit(ctx, db.MailAliasBlockedHitParams{LastAt: now, ID: a.ID})
				if !trashed {
					s.dropHit(ctx)
				}
			})
			return r
		}
		if r.trash {
			r.then(func(ctx context.Context) {
				_ = s.st.Q.MailAliasBlockedHit(ctx, db.MailAliasBlockedHitParams{LastAt: now, ID: a.ID})
			})
			return r
		}
		sd := mailalias.SiteDomain(mailalias.Domain(from))
		r.leak = sd != "" && a.SiteDomain != "" && !mailalias.SameSite(sd, a.SiteDomain)
		leak := r.leak
		r.then(func(ctx context.Context) {
			_ = s.st.Q.MailAliasHit(ctx, db.MailAliasHitParams{LastAt: now, ID: a.ID})
			switch {
			case sd == "":
			case a.SiteDomain == "":
				_ = s.st.Q.MailAliasSetSiteDomain(ctx, db.MailAliasSetSiteDomainParams{SiteDomain: mailalias.Registrable(sd), ID: a.ID})
			case leak:
				if s.leakCount(ctx, a.ID) < maxAliasSenders {
					_ = s.st.Q.MailAliasSenderHit(ctx, db.MailAliasSenderHitParams{AliasID: a.ID, Domain: mailalias.Registrable(sd)})
				}
				if s.leakPolicy(ctx) == LeaksAuto {
					_, _ = s.st.Q.MailAliasSetEnabled(ctx, db.MailAliasSetEnabledParams{Enabled: 0, ID: a.ID})
					s.log.Info("mail alias turned off after a leak", "alias", a.ID)
				}
			}
		})
		return r
	}
	return r
}

func (s *Service) Aliases(ctx context.Context) (MailAliasList, error) {
	rows, err := s.st.Q.MailAliasList(ctx)
	if err != nil {
		return MailAliasList{}, err
	}
	leaks := map[string]int{}
	if lr, err := s.st.Q.MailAliasLeaks(ctx); err == nil {
		for _, l := range lr {
			leaks[l.AliasID] = int(l.Senders)
		}
	}
	out := MailAliasList{
		Items: make([]MailAlias, 0, len(rows)), Domains: nonNil(s.aliasDomains(ctx)), Naming: s.aliasNaming(ctx),
		PerSignup: s.cfg.Get(ctx, KeyAliasPerSignup) != "false", Leaks: s.leakPolicy(ctx), Mailbox: s.aliasMailbox(ctx),
	}
	for _, r := range rows {
		a := toAlias(r, leaks)
		out.Items = append(out.Items, a)
		out.Forwarded += a.Mails
		if a.Leaks > 0 {
			out.Leaked++
		}
	}
	out.Total = len(out.Items)
	week, _ := s.st.Q.MailDropsSince(ctx, s.today()-6)
	out.BlockedWeek = int(week)
	return out, nil
}

func (s *Service) Alias(ctx context.Context, id string) (MailAlias, error) {
	r, err := s.st.Q.MailAliasGet(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return MailAlias{}, ErrNotFound
	}
	if err != nil {
		return MailAlias{}, err
	}
	return toAlias(r, map[string]int{r.ID: s.leakCount(ctx, r.ID)}), nil
}

func (s *Service) creator(ctx context.Context) (string, string) {
	agent, token := isAgent(ctx)
	if !agent {
		return "", creatorOwner
	}
	name, err := s.st.Q.MailTokenName(ctx, token)
	if err != nil || name == "" {
		name = "API token"
	}
	return textcap.Line(name, 100), creatorToken
}

func (s *Service) CreateAlias(ctx context.Context, in MailAliasInput) (MailAlias, error) {
	domains := s.aliasDomains(ctx)
	if len(domains) == 0 {
		return MailAlias{}, ErrNoDomain
	}
	domain := domains[0]
	if in.Domain != "" {
		domain = strings.ToLower(strings.TrimSpace(in.Domain))
		if !slices.Contains(domains, domain) {
			return MailAlias{}, ErrInvalid
		}
	}
	site := textcap.Line(in.Site, 200)
	note := textcap.Line(in.Note, 200)
	siteDomain := ""
	if sd := mailalias.SiteDomain(site); sd != "" {
		siteDomain = mailalias.Registrable(sd)
	}
	creator, kind := s.creator(ctx)
	s.aliasMu.Lock()
	defer s.aliasMu.Unlock()
	if n, _ := s.st.Q.MailAliasCount(ctx); n >= MaxAliases {
		return MailAlias{}, ErrFull
	}
	naming := s.aliasNaming(ctx)
	id := ids.New(aliasPrefix)
	for range 8 {
		local, err := mailalias.Local(naming, site, s.rand)
		if err != nil {
			return MailAlias{}, err
		}
		addr := local + "@" + domain
		if _, err := s.st.Q.MailAliasByAddress(ctx, addr); err == nil {
			continue
		}
		if s.isMailboxAddress(ctx, addr) {
			continue
		}
		if err := s.st.Q.MailAliasInsert(ctx, db.MailAliasInsertParams{
			ID: id, Address: addr, Site: site, SiteDomain: siteDomain, Note: note, Creator: creator, CreatorKind: kind, CreatedAt: s.now().Unix(),
		}); err != nil {
			continue
		}
		s.log.Info("mail alias added", "alias", id, "by", kind)
		return s.Alias(ctx, id)
	}
	return MailAlias{}, ErrExists
}

func (s *Service) isMailboxAddress(ctx context.Context, addr string) bool {
	rows, _ := s.st.Q.MailAccountAddresses(ctx)
	for _, r := range rows {
		if r.Address == addr {
			return true
		}
	}
	return false
}

func (s *Service) PatchAlias(ctx context.Context, id string, p MailAliasPatch) (MailAlias, error) {
	if _, err := s.Alias(ctx, id); err != nil {
		return MailAlias{}, err
	}
	if p.Enabled != nil {
		if _, err := s.st.Q.MailAliasSetEnabled(ctx, db.MailAliasSetEnabledParams{Enabled: b2i(*p.Enabled), ID: id}); err != nil {
			return MailAlias{}, err
		}
	}
	if p.Note != nil {
		if _, err := s.st.Q.MailAliasSetNote(ctx, db.MailAliasSetNoteParams{Note: textcap.Line(*p.Note, 200), ID: id}); err != nil {
			return MailAlias{}, err
		}
	}
	return s.Alias(ctx, id)
}

func (s *Service) DeleteAlias(ctx context.Context, id string) error {
	n, err := s.st.Q.MailAliasDelete(ctx, id)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Service) AliasSenders(ctx context.Context, id string) ([]MailSender, error) {
	if _, err := s.Alias(ctx, id); err != nil {
		return nil, err
	}
	rows, err := s.st.Q.MailAliasRecentSenders(ctx, id)
	if err != nil {
		return nil, err
	}
	out := make([]MailSender, 0, len(rows))
	for _, r := range rows {
		out = append(out, MailSender{Address: r.FromAddr, Mails: int(r.Mails)})
	}
	return out, nil
}

func (s *Service) Blocked(ctx context.Context) ([]MailBlocked, error) {
	rows, err := s.st.Q.MailBlockedList(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]MailBlocked, 0, len(rows))
	for _, r := range rows {
		out = append(out, MailBlocked{Sender: r.Sender, Hits: int(r.Hits), Created: r.CreatedAt})
	}
	return out, nil
}

func (s *Service) Block(ctx context.Context, sender string) (MailBlocked, error) {
	v, ok := normalizeSender(sender)
	if !ok {
		return MailBlocked{}, ErrInvalid
	}
	if n, _ := s.st.Q.MailBlockedCount(ctx); n >= MaxBlocked {
		return MailBlocked{}, ErrFull
	}
	if err := s.st.Q.MailBlockedInsert(ctx, db.MailBlockedInsertParams{Sender: v, CreatedAt: s.now().Unix()}); err != nil {
		return MailBlocked{}, err
	}
	return MailBlocked{Sender: v, Created: s.now().Unix()}, nil
}

func (s *Service) Unblock(ctx context.Context, sender string) error {
	v, ok := normalizeSender(sender)
	if !ok {
		return ErrInvalid
	}
	n, err := s.st.Q.MailBlockedDelete(ctx, v)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
