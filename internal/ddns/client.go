package ddns

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/contracts/dns"

	"github.com/popcan-app/popcan/internal/link"
	"github.com/popcan-app/popcan/internal/store/db"
)

const (
	maxResponse   = 2 << 20
	maxEcho       = 256
	maxRetryAfter = 7 * 24 * 3600
)

type withdrawKey struct{}

func withdrawing(ctx context.Context) context.Context {
	return context.WithValue(ctx, withdrawKey{}, true)
}

func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

func defaultTransport() http.RoundTripper {
	return &http.Transport{
		Proxy:                  http.ProxyFromEnvironment,
		ForceAttemptHTTP2:      true,
		MaxIdleConns:           4,
		IdleConnTimeout:        30 * time.Second,
		TLSHandshakeTimeout:    10 * time.Second,
		ResponseHeaderTimeout:  20 * time.Second,
		MaxResponseHeaderBytes: 64 << 10,
	}
}

type gate struct{ s *Service }

func (g gate) RoundTrip(req *http.Request) (*http.Response, error) {
	cfg := g.s.opt.Config(req.Context())
	refuse := func(err error) (*http.Response, error) {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, err
	}
	if !cfg.Enabled || (!cfg.DDNS && req.Context().Value(withdrawKey{}) == nil) {
		return refuse(ErrOff)
	}
	if !httpsOrLoopback(req.URL) {
		return refuse(ErrInput)
	}
	res, err := g.s.opt.Transport.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	res.Body = struct {
		io.Reader
		io.Closer
	}{io.LimitReader(res.Body, maxResponse), res.Body}
	return res, nil
}

func httpsOrLoopback(u *url.URL) bool {
	if u == nil || u.Host == "" || u.User != nil {
		return false
	}
	_, err := link.Origin(u.Scheme + "://" + u.Host)
	return err == nil
}

func keyText(key ed25519.PrivateKey) string {
	pub, _ := key.Public().(ed25519.PublicKey)
	text, _ := dns.EncodeKey(pub)
	return text
}

func (s *Service) do(ctx context.Context, cfg Config, method, path string, body []byte, limit int64) (int, []byte, error) {
	origin, err := link.Origin(cfg.Portal)
	if err != nil {
		return 0, nil, ErrInput
	}
	req, err := http.NewRequestWithContext(ctx, method, origin+path, bytes.NewReader(body))
	if err != nil {
		return 0, nil, ErrInput
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := s.client.Do(req)
	switch {
	case errors.Is(err, ErrOff):
		return 0, nil, ErrOff
	case err != nil:
		return 0, nil, ErrUnreachable
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return 0, nil, ErrUnreachable
	}
	if int64(len(raw)) > limit {
		return 0, nil, ErrDocument
	}
	switch res.StatusCode {
	case http.StatusOK, http.StatusAccepted:
		return res.StatusCode, raw, nil
	case http.StatusTooManyRequests, http.StatusServiceUnavailable:
		return 0, nil, &Busy{After: retryAfter(res.Header)}
	case http.StatusConflict:
		return 0, nil, ErrReplay
	case http.StatusForbidden:
		return 0, nil, ErrFrozen
	case http.StatusUnprocessableEntity:
		return 0, nil, ErrAddress
	case http.StatusBadRequest, http.StatusUnauthorized, http.StatusNotFound, http.StatusRequestEntityTooLarge:
		return 0, nil, ErrRefused
	}
	return 0, nil, ErrUnreachable
}

func retryAfter(h http.Header) time.Duration {
	v := h.Get("Retry-After")
	n, err := strconv.Atoi(v)
	if len(v) > 7 || err != nil || n < 0 {
		return 0
	}
	return time.Duration(min(n, maxRetryAfter)) * time.Second
}

func (s *Service) stamp() time.Time { return s.opt.Now().UTC().Truncate(time.Second) }

func (s *Service) claim(ctx context.Context, cfg Config, key ed25519.PrivateKey, c dns.Claim) error {
	c.Time = s.stamp()
	body, err := dns.SignClaim(key, c)
	if err != nil {
		return ErrInput
	}
	_, raw, err := s.do(ctx, cfg, http.MethodPost, dns.PathClaims, body, dns.MaxStatusAnswer)
	if err != nil {
		return err
	}
	list, err := dns.SplitStatusList(raw)
	if err != nil {
		return ErrDocument
	}
	for _, env := range list {
		if err := s.learn(ctx, key, env); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) learn(ctx context.Context, key ed25519.PrivateKey, raw []byte) error {
	text := keyText(key)
	now := s.opt.Now()
	d, err := dns.OpenStatus(raw, s.opt.Root, now)
	if err != nil || d.Key != text || d.Revision > math.MaxInt64 {
		return ErrDocument
	}
	rows, err := s.opt.Q.DDNSNames(ctx, text)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(rows, func(n db.DdnsName) bool { return n.Name == d.Name })
	if i >= 0 && int64(d.Revision) <= rows[i].Revision {
		return nil
	}
	if d.Released {
		return s.opt.Q.DDNSNameDelete(ctx, d.Name)
	}
	if i < 0 {
		generated := int64(0)
		if dns.IsGenerated(d.Name) {
			generated = 1
		}
		if err := s.opt.Q.DDNSNameAdd(ctx, db.DDNSNameAddParams{Name: d.Name, DnsKey: text, Generated: generated, UpdatedAt: now.Unix()}); err != nil {
			return err
		}
	}
	if i < 0 || uint64(rows[i].Seq) < d.Status.Seq {
		if err := s.opt.Q.DDNSNameSeq(ctx, db.DDNSNameSeqParams{Seq: int64(d.Status.Seq), Name: d.Name}); err != nil {
			return err
		}
	}
	status, err := dns.EncodeStatus(*d.Status)
	if err != nil {
		return ErrDocument
	}
	return s.opt.Q.DDNSNameStatus(ctx, db.DDNSNameStatusParams{Revision: int64(d.Revision), Status: string(status), UpdatedAt: now.Unix(), Name: d.Name, Revision_2: int64(d.Revision)})
}

func (s *Service) send(ctx context.Context, cfg Config, key ed25519.PrivateKey, n *db.DdnsName, u dns.Update) error {
	raw, err := s.put(ctx, cfg, key, n, u)
	if errors.Is(err, ErrReplay) {
		if err := s.claim(ctx, cfg, key, dns.Claim{}); err != nil {
			return err
		}
		rows, qerr := s.opt.Q.DDNSNames(ctx, keyText(key))
		if qerr != nil {
			return qerr
		}
		i := slices.IndexFunc(rows, func(r db.DdnsName) bool { return r.Name == n.Name })
		if i < 0 {
			return ErrRefused
		}
		n.Seq = max(n.Seq, rows[i].Seq)
		raw, err = s.put(ctx, cfg, key, n, u)
	}
	if err != nil {
		return err
	}
	now := s.opt.Now().Unix()
	n.SentMode, n.SentAt = string(u.Mode), now
	if err := s.opt.Q.DDNSNameSent(ctx, db.DDNSNameSentParams{Seq: n.Seq, SentMode: n.SentMode, SentAt: now, UpdatedAt: now, Name: n.Name}); err != nil {
		return err
	}
	if len(raw) == 0 {
		return nil
	}
	return s.learn(ctx, key, raw)
}

func (s *Service) put(ctx context.Context, cfg Config, key ed25519.PrivateKey, n *db.DdnsName, u dns.Update) ([]byte, error) {
	n.Seq = max(n.Seq+1, s.opt.Now().Unix())
	if n.Seq > dns.MaxSeq {
		return nil, ErrReplay
	}
	if err := s.opt.Q.DDNSNameSeq(ctx, db.DDNSNameSeqParams{Seq: n.Seq, Name: n.Name}); err != nil {
		return nil, err
	}
	u.Name, u.Seq, u.Time = n.Name, uint64(n.Seq), s.stamp()
	body, err := dns.SignUpdate(key, u)
	if err != nil {
		return nil, ErrInput
	}
	_, raw, err := s.do(ctx, cfg, http.MethodPut, dns.PathRecords, body, dns.MaxStatusEnvelope)
	return raw, err
}

func (s *Service) addresses(ctx context.Context, cfg Config) (a, aaaa *[]netip.Addr, err error) {
	if strings.TrimSpace(cfg.Addresses) != "" {
		v4, v6, err := ParseAddresses(cfg.Addresses)
		if err != nil {
			return nil, nil, err
		}
		return &v4, &v6, nil
	}
	v4, err4 := s.echo(ctx, true)
	v6, err6 := s.echo(ctx, false)
	if err4 == nil {
		a = dns.Addrs(v4)
	}
	if err6 == nil {
		aaaa = dns.Addrs(v6)
	}
	if a == nil && aaaa == nil && !s.holds() {
		if errors.Is(err4, ErrAddress) || errors.Is(err6, ErrAddress) {
			return nil, nil, ErrAddress
		}
		return nil, nil, err4
	}
	return a, aaaa, nil
}

func ParseAddresses(v string) (v4, v6 []netip.Addr, err error) {
	v4, v6 = []netip.Addr{}, []netip.Addr{}
	for f := range strings.SplitSeq(v, ",") {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		addr, err := netip.ParseAddr(f)
		if err != nil || !dns.Public(addr) {
			return nil, nil, ErrAddress
		}
		if addr.Is4() {
			v4 = append(v4, addr)
		} else {
			v6 = append(v6, addr)
		}
	}
	for _, l := range []*[]netip.Addr{&v4, &v6} {
		slices.SortFunc(*l, netip.Addr.Compare)
		*l = slices.Compact(*l)
		if len(*l) > dns.MaxPerFamily {
			return nil, nil, ErrAddress
		}
	}
	if len(v4)+len(v6) == 0 {
		return nil, nil, ErrAddress
	}
	return v4, v6, nil
}

func (s *Service) echo(ctx context.Context, v4 bool) (netip.Addr, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	host := "ip6."
	if v4 {
		host = "ip4."
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+host+dns.Domain+"/", nil)
	if err != nil {
		return netip.Addr{}, ErrInput
	}
	res, err := s.client.Do(req)
	switch {
	case errors.Is(err, ErrOff):
		return netip.Addr{}, ErrOff
	case err != nil:
		return netip.Addr{}, ErrUnreachable
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return netip.Addr{}, ErrUnreachable
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxEcho+1))
	if err != nil {
		return netip.Addr{}, ErrUnreachable
	}
	return ParseEcho(raw, v4)
}

func ParseEcho(raw []byte, v4 bool) (netip.Addr, error) {
	var out struct {
		Address string `json:"address"`
	}
	if len(raw) > maxEcho || json.Unmarshal(raw, &out) != nil {
		return netip.Addr{}, ErrDocument
	}
	addr, err := netip.ParseAddr(out.Address)
	if err != nil || addr.Is4() != v4 {
		return netip.Addr{}, ErrDocument
	}
	if !dns.Public(addr) {
		return netip.Addr{}, ErrAddress
	}
	return addr, nil
}
