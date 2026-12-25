// Package aliases gets addresses for sites from the alias service the owner has an account at.
package aliases

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	None        = "none"
	SimpleLogin = "simplelogin"
	Addy        = "addy"

	reader = "Aliases"
)

var (
	ErrNone    = errors.New("none")
	ErrUnknown = errors.New("unknown")
)

type service struct {
	name string
	base string
	open func(base string, hc *http.Client, key string) client
}

type Deps struct {
	Q       *db.Queries
	Secrets secrets.Store
	Now     func() time.Time
	Log     *slog.Logger
	// HTTP is for tests; nil reaches the internet alone.
	HTTP *http.Client
}

type Service struct {
	d        Deps
	hc       *http.Client
	services map[string]service

	mu sync.Mutex
}

func New(d Deps) *Service {
	hc := d.HTTP
	if hc == nil {
		hc = newHTTP()
	}
	return &Service{d: d, hc: hc, services: map[string]service{
		SimpleLogin: {"SimpleLogin", "https://app.simplelogin.io", newSimpleLogin},
		Addy:        {"addy.io", "https://app.addy.io", newAddy},
	}}
}

type Status struct {
	Service   string `json:"service" enum:"none,simplelogin,addy"`
	Domain    string `json:"domain" doc:"Where new aliases are made; empty leaves it to the account"`
	Problem   string `json:"problem,omitempty" enum:"key,refused,limit,domain,unreachable,service" doc:"Why the service last refused; gone once it works again"`
	ProblemAt int64  `json:"problemAt,omitempty"`
}

func (s *Service) row(ctx context.Context) (db.AliasService, error) {
	r, err := s.d.Q.AliasServiceGet(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNone
	}
	return r, err
}

func (s *Service) Status(ctx context.Context) (Status, error) {
	r, err := s.row(ctx)
	if errors.Is(err, ErrNone) {
		return Status{Service: None}, nil
	}
	return Status{Service: r.Service, Domain: r.Domain, Problem: r.Problem, ProblemAt: r.ProblemAt}, err
}

// heard keeps why the service refused, for the owner, and forgets it once the same thing works. made says that an alias
// was asked for: only another alias shows that the account takes them again.
func (s *Service) heard(ctx context.Context, was db.AliasService, made bool, err error) {
	if ctx.Err() != nil || was.Service == "" {
		return
	}
	problem, at := "", int64(0)
	for _, known := range []error{ErrKey, ErrRefused, ErrLimit, ErrDomain, ErrUnreachable, ErrService} {
		if errors.Is(err, known) {
			problem, at = known.Error(), s.d.Now().Unix()
		}
	}
	if err != nil && problem == "" || problem == "" && was.Problem == "" ||
		problem == "" && !made && was.Problem != ErrKey.Error() && was.Problem != ErrUnreachable.Error() {
		return
	}
	if err := s.d.Q.AliasServiceProblem(ctx, db.AliasServiceProblemParams{Problem: problem, ProblemAt: at}); err != nil {
		s.d.Log.Warn("the answer of the alias service was not noted")
	}
}

func (s *Service) client(name, key string) (client, error) {
	sv, ok := s.services[name]
	if !ok {
		return nil, ErrUnknown
	}
	if key = strings.TrimSpace(key); !keyText.MatchString(key) {
		return nil, ErrKey
	}
	return sv.open(sv.base, s.hc, key), nil
}

func (s *Service) kept(ctx context.Context) (client, db.AliasService, error) {
	r, err := s.row(ctx)
	if err != nil {
		return nil, r, err
	}
	key, err := s.d.Secrets.Value(ctx, r.Secret, reader)
	if errors.Is(err, secrets.ErrNotFound) {
		return nil, r, ErrKey
	}
	if err != nil {
		return nil, r, err
	}
	c, err := s.client(r.Service, key)
	return c, r, err
}

// Connect keeps the key once the service took it.
func (s *Service) Connect(ctx context.Context, name, key string) error {
	c, err := s.client(name, key)
	if err != nil {
		return err
	}
	if _, err := c.domains(ctx); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	old, err := s.row(ctx)
	if err != nil && !errors.Is(err, ErrNone) {
		return err
	}
	id, err := s.d.Secrets.Put(ctx, "", secrets.Secret{Kind: secrets.KindKey, Name: s.services[name].name, Value: strings.TrimSpace(key), Note: "Used by Popcan for email aliases", Private: true})
	if err != nil {
		return err
	}
	domain := ""
	if old.Service == name {
		domain = old.Domain
	}
	if err := s.d.Q.AliasServiceSet(ctx, db.AliasServiceSetParams{Service: name, Secret: id, Domain: domain, CreatedAt: s.d.Now().Unix()}); err != nil {
		_ = s.d.Secrets.Delete(ctx, id)
		return err
	}
	s.forget(ctx, old.Secret)
	s.d.Log.Info("alias service connected", "service", name)
	return nil
}

func (s *Service) forget(ctx context.Context, secret string) {
	if secret == "" {
		return
	}
	if err := s.d.Secrets.Delete(ctx, secret); err != nil && !errors.Is(err, secrets.ErrNotFound) {
		s.d.Log.Warn("the old key of the alias service was not deleted")
	}
}

// Disconnect forgets the key. The aliases stay at the service and go on working.
func (s *Service) Disconnect(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, err := s.row(ctx)
	if errors.Is(err, ErrNone) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := s.d.Q.AliasServiceDelete(ctx); err != nil {
		return err
	}
	s.forget(ctx, old.Secret)
	return nil
}

func (s *Service) Domains(ctx context.Context) ([]Domain, error) {
	c, r, err := s.kept(ctx)
	if err != nil {
		s.heard(ctx, r, false, err)
		return nil, err
	}
	l, err := c.domains(ctx)
	s.heard(ctx, r, false, err)
	return l, err
}

func (s *Service) SetDomain(ctx context.Context, domain string) error {
	if domain != "" {
		list, err := s.Domains(ctx)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(list, func(d Domain) bool { return d.Name == domain }) {
			return ErrDomain
		}
	}
	n, err := s.d.Q.AliasServiceDomain(ctx, domain)
	if err == nil && n == 0 {
		return ErrNone
	}
	return err
}

// Find is the alias of a site that is there already, or nothing. One Popcan made counts also when no service answers.
func (s *Service) Find(ctx context.Context, host, site string) (string, error) {
	c, r, err := s.kept(ctx)
	switch own, ownErr := s.d.Q.AliasSiteGet(ctx, site); {
	case errors.Is(ownErr, sql.ErrNoRows):
	case ownErr != nil:
		return "", ownErr
	case c == nil || own.Service != r.Service || !gone(ctx, c, own.Address):
		return own.Address, nil
	default:
		if err := s.d.Q.AliasSiteDelete(ctx, site); err != nil {
			return "", err
		}
	}
	if err != nil {
		return "", err
	}
	return c.find(ctx, host, site)
}

// gone: the service answers and says that the address is off or not there.
func gone(ctx context.Context, c client, address string) bool {
	on, err := c.on(ctx, address)
	return err == nil && !on
}

// Made says whether the address is one Popcan made for this site.
func (s *Service) Made(ctx context.Context, site, address string) (bool, error) {
	own, err := s.d.Q.AliasSiteGet(ctx, site)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil && own.Address == address, err
}

// Make makes an alias for a site and keeps it.
func (s *Service) Make(ctx context.Context, host, site string) (string, error) {
	c, r, err := s.kept(ctx)
	if err != nil {
		s.heard(ctx, r, true, err)
		return "", err
	}
	at, err := c.create(ctx, host, site, r.Domain)
	s.heard(ctx, r, true, err)
	if err != nil {
		return "", err
	}
	// The alias is there now, also when the caller has gone.
	ctx = context.WithoutCancel(ctx)
	if err := s.d.Q.AliasSiteSet(ctx, db.AliasSiteSetParams{Site: site, Address: at, Service: r.Service, CreatedAt: s.d.Now().Unix()}); err != nil {
		s.d.Log.Warn("a new alias was not kept", "site", site)
	}
	return at, nil
}
