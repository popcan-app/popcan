package ddns

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/contracts/dns"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/store/db"
)

type DDNSAddress struct {
	Address string `json:"address"`
	State   string `json:"state" enum:"pending,published,withdrawn"`
	Reason  string `json:"reason,omitempty" enum:"unreachable,misconfigured,wrong-answer,lease-expired,replaced,budget,hold,takedown,mode"`
}

type DDNSStatus struct {
	On            bool          `json:"on"`
	Identity      bool          `json:"identity"`
	Names         []string      `json:"names"`
	Waiting       string        `json:"waiting,omitempty"`
	Name          string        `json:"name,omitempty"`
	Host          string        `json:"host,omitempty"`
	State         string        `json:"state,omitempty" enum:"active,pending,held,parked"`
	Mode          string        `json:"mode" enum:"off,cert,ddns"`
	Addresses     []DDNSAddress `json:"addresses"`
	SentAt        int64         `json:"sentAt,omitempty"`
	Listening     bool          `json:"listening"`
	ListenFailed  bool          `json:"listenFailed"`
	CertNotAfter  int64         `json:"certNotAfter,omitempty"`
	CertError     string        `json:"certError,omitempty" enum:"directory,dns,storage,unreachable,refused"`
	CertTriedAt   int64         `json:"certTriedAt,omitempty"`
	LastError     string        `json:"lastError,omitempty" enum:"busy,frozen,refused,replay,address,document,unreachable,failed"`
	LastErrorTime int64         `json:"lastErrorTime,omitempty"`
}

func (s *Service) Status(ctx context.Context) DDNSStatus {
	cfg := s.opt.Config(ctx)
	out := DDNSStatus{On: cfg.on(), Names: []string{}, Addresses: []DDNSAddress{}, Mode: string(dns.ModeOff)}
	key, err := s.opt.Key(ctx)
	if err != nil {
		return out
	}
	out.Identity = true
	names, err := s.opt.Q.DDNSNames(ctx, keyText(key))
	if err != nil {
		return out
	}
	for _, n := range names {
		out.Names = append(out.Names, n.Name)
	}
	if cfg.Name != "" && !slices.Contains(out.Names, cfg.Name) {
		out.Waiting = cfg.Name
	}
	if ev, err := s.opt.Q.DDNSEvents(ctx); err == nil && out.On {
		out.CertError, out.CertTriedAt = ev.CertError, ev.CertTriedAt
		if ev.LastError != "" {
			out.LastError, out.LastErrorTime = ev.LastError, ev.ErrorAt
		}
	}
	n, ok := pick(names, cfg.Name)
	if !ok {
		return out
	}
	out.Name, out.Host = n.Name, hostOf(n.Name)
	if !out.On {
		return out
	}
	s.describe(&out, n)
	s.mu.Lock()
	defer s.mu.Unlock()
	out.Listening, out.ListenFailed = s.server != nil, s.bindErr
	return out
}

func (s *Service) describe(out *DDNSStatus, n db.DdnsName) {
	if n.SentMode != "" {
		out.Mode, out.SentAt = n.SentMode, n.SentAt
	}
	if cert, err := s.certs.load(n.Name, s.opt.Now()); err == nil {
		out.CertNotAfter = cert.Leaf.NotAfter.Unix()
	}
	known := map[netip.Addr]bool{}
	if st, err := dns.DecodeStatus([]byte(n.Status)); err == nil {
		out.State = string(st.State)
		for _, a := range st.Addresses {
			known[a.Address] = true
			if n.SentMode == string(dns.ModeDDNS) {
				out.Addresses = append(out.Addresses, DDNSAddress{Address: a.Address.String(), State: string(a.State), Reason: string(a.Reason)})
			}
		}
	}
	s.mu.Lock()
	var fresh []netip.Addr
	for a := range s.declared {
		if !known[a] {
			fresh = append(fresh, a)
		}
	}
	s.mu.Unlock()
	slices.SortFunc(fresh, netip.Addr.Compare)
	for _, a := range fresh {
		out.Addresses = append(out.Addresses, DDNSAddress{Address: a.String(), State: string(dns.AddressPending)})
	}
}

func (s *Service) Choose(ctx context.Context, name, voucher string) error {
	cfg := s.opt.Config(ctx)
	if !cfg.on() {
		return ErrOff
	}
	name, err := dns.NormalizeName(name)
	if err != nil || dns.CheckChosen(name) != nil {
		return ErrInput
	}
	key, err := s.opt.Key(ctx)
	if err != nil {
		return ErrNoIdentity
	}
	if err := s.claim(ctx, cfg, key, dns.Claim{Name: name, Voucher: voucher}); err != nil {
		return err
	}
	if s.opt.SetName != nil {
		if err := s.opt.SetName(ctx, name); err != nil {
			return err
		}
	}
	s.step.Lock()
	s.run.claims, s.run.claimAt = 0, time.Time{}
	s.step.Unlock()
	s.Kick()
	return nil
}

func apiErr(err error) error {
	var busy *Busy
	switch {
	case err == nil:
		return nil
	case errors.As(err, &busy):
		after := max(1, int(busy.After/time.Second))
		return huma.ErrorWithHeaders(huma.Error503ServiceUnavailable("popcan.app asks to retry later"), http.Header{"Retry-After": {strconv.Itoa(after)}})
	case errors.Is(err, ErrOff):
		return huma.Error409Conflict("the address under cans.page is switched off")
	case errors.Is(err, ErrNoIdentity):
		return huma.Error409Conflict("this server has no popcan.app ID")
	case errors.Is(err, ErrInput):
		return huma.Error422UnprocessableEntity("invalid name or voucher")
	case errors.Is(err, ErrUnreachable), errors.Is(err, ErrDocument), errors.Is(err, ErrRefused), errors.Is(err, ErrFrozen):
		return huma.Error502BadGateway("popcan.app refused or unreachable")
	}
	return api.Err(err)
}

type Auth struct {
	SignIns api.SignIns
	Window  func(context.Context) time.Duration
}

func Register(s *api.Server, svc *Service, auth Auth) {
	op := func(id, method, path, summary, scope string) huma.Operation {
		return api.Scoped(huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"popcan.app"}}, scope)
	}
	api.Register(s, op("link-ddns-status", http.MethodGet, "/api/v1/link/ddns", "This server's name under cans.page, its addresses and certificate", "link.read"),
		func(ctx context.Context, _ *struct{}) (*struct{ Body DDNSStatus }, error) {
			return &struct{ Body DDNSStatus }{Body: svc.Status(ctx)}, nil
		})
	api.Register(s, op("link-ddns-refresh", http.MethodPost, "/api/v1/link/ddns/refresh", "Check the name, its addresses and its certificate again now", "link.write"),
		func(ctx context.Context, _ *struct{}) (*struct{}, error) {
			if !svc.opt.Config(ctx).on() {
				return nil, apiErr(ErrOff)
			}
			svc.Kick()
			return &struct{}{}, nil
		})
	api.Register(s, op("link-ddns-name", http.MethodPost, "/api/v1/link/ddns/name", "Ask popcan.app for a chosen name with a voucher", "link.write"),
		func(ctx context.Context, in *struct {
			Body struct {
				Name    string `json:"name" minLength:"3" maxLength:"63"`
				Voucher string `json:"voucher" minLength:"16" maxLength:"512" pattern:"^[A-Za-z0-9_-]+$"`
			}
		},
		) (*struct{}, error) {
			if auth.SignIns == nil || auth.Window == nil {
				return nil, huma.Error403Forbidden("only the owner's own session can do this")
			}
			if err := api.RecentOwner(ctx, auth.SignIns, auth.Window(ctx), svc.opt.Now()); err != nil {
				return nil, err
			}
			return &struct{}{}, apiErr(svc.Choose(ctx, in.Body.Name, in.Body.Voucher))
		})
}
