package tunnel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/popcan-app/popcan/internal/dialguard"
)

const (
	apiBase   = "https://api.cloudflare.com/client/v4"
	apiWait   = 20 * time.Second
	apiBytes  = 1 << 20
	zonePages = 4
	zonesEach = 50
	maxToken  = 512
	target    = ".cfargotunnel.com"
)

// What Cloudflare said, in this package's words; its own text goes nowhere.
var (
	ErrToken       = errors.New("token")
	ErrRights      = errors.New("rights")
	ErrBusy        = errors.New("busy")
	ErrUnreachable = errors.New("unreachable")
	ErrCloudflare  = errors.New("cloudflare")

	errGone = errors.New("tunnel: no such thing at Cloudflare")
)

var (
	tokenText = regexp.MustCompile(`^[A-Za-z0-9_-]{20,512}$`)
	keyText   = regexp.MustCompile(`^[A-Za-z0-9+/=_-]{20,1000}$`)
	idText    = regexp.MustCompile(`^[0-9a-f-]{32,36}$`)
	hostText  = regexp.MustCompile(`^[a-z0-9-]{1,63}(\.[a-z0-9-]{1,63})+$`)
)

// Client is Cloudflare's API with the token of the owner's account.
type client struct {
	base  string
	hc    *http.Client
	token string
}

func newHTTP() *http.Client {
	d := &net.Dialer{Timeout: apiWait, Control: dialguard.Public.Control(ErrUnreachable)}
	return &http.Client{
		Timeout: apiWait, Transport: &http.Transport{DialContext: d.DialContext, TLSHandshakeTimeout: apiWait, ForceAttemptHTTP2: true, IdleConnTimeout: time.Minute},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

type answer struct {
	Success bool `json:"success"`
	Errors  []struct {
		Code int `json:"code"`
	} `json:"errors"`
	Result json.RawMessage `json:"result"`
	Info   struct {
		Pages int `json:"total_pages"`
	} `json:"result_info"`
}

func (c client) do(ctx context.Context, method, path string, q url.Values, in, out any) (answer, error) {
	var a answer
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return a, ErrCloudflare
		}
		body = bytes.NewReader(b)
	}
	at := c.base + path
	if len(q) > 0 {
		at += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, at, body)
	if err != nil {
		return a, ErrCloudflare
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.hc.Do(req)
	if err != nil {
		return a, ErrUnreachable
	}
	defer func() { _ = res.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(res.Body, apiBytes+1))
	if err != nil {
		return a, ErrUnreachable
	}
	parsed := len(b) <= apiBytes && json.Unmarshal(b, &a) == nil
	switch {
	case res.StatusCode == http.StatusTooManyRequests:
		return a, ErrBusy
	case res.StatusCode == http.StatusNotFound:
		return a, errGone
	case res.StatusCode == http.StatusUnauthorized, res.StatusCode == http.StatusBadRequest && a.said(6003, 6111, 9106, 9109):
		return a, ErrToken
	case res.StatusCode == http.StatusForbidden && a.said(9109):
		return a, ErrToken
	case res.StatusCode == http.StatusForbidden:
		return a, ErrRights
	case res.StatusCode >= 500:
		return a, ErrUnreachable
	case res.StatusCode >= 300 || !parsed || !a.Success:
		return a, ErrCloudflare
	}
	if out != nil && json.Unmarshal(a.Result, out) != nil {
		return a, ErrCloudflare
	}
	return a, nil
}

func (a answer) said(codes ...int) bool {
	for _, e := range a.Errors {
		if slices.Contains(codes, e.Code) {
			return true
		}
	}
	return false
}

// Zone is a domain in the owner's account.
type Zone struct {
	ID   string `json:"id"`
	Name string `json:"name"`

	account string
}

func (c client) zones(ctx context.Context) ([]Zone, error) {
	out := []Zone{}
	for page := 1; page <= zonePages; page++ {
		var list []struct {
			ID      string `json:"id"`
			Name    string `json:"name"`
			Type    string `json:"type"`
			Paused  bool   `json:"paused"`
			Account struct {
				ID string `json:"id"`
			} `json:"account"`
		}
		q := url.Values{"status": {"active"}, "order": {"name"}, "per_page": {strconv.Itoa(zonesEach)}, "page": {strconv.Itoa(page)}}
		a, err := c.do(ctx, http.MethodGet, "/zones", q, nil, &list)
		if err != nil {
			return nil, named(err)
		}
		for _, z := range list {
			if idText.MatchString(z.ID) && idText.MatchString(z.Account.ID) && hostText.MatchString(z.Name) && !z.Paused && (z.Type == "" || z.Type == "full") {
				out = append(out, Zone{ID: z.ID, Name: z.Name, account: z.Account.ID})
			}
		}
		if page >= a.Info.Pages {
			break
		}
	}
	return out, nil
}

// named turns an answer that only this package understands into one for the owner.
func named(err error) error {
	if errors.Is(err, errGone) {
		return ErrCloudflare
	}
	return err
}

type record struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Name    string `json:"name"`
	Content string `json:"content"`
	Comment string `json:"comment"`
}

func (c client) records(ctx context.Context, zone, name string) ([]record, error) {
	var list []record
	_, err := c.do(ctx, http.MethodGet, "/zones/"+zone+"/dns_records", url.Values{"name.exact": {name}, "per_page": {"100"}}, nil, &list)
	if err != nil {
		return nil, err
	}
	out := list[:0]
	for _, r := range list {
		if strings.EqualFold(r.Name, name) && idText.MatchString(r.ID) {
			out = append(out, r)
		}
	}
	return out, nil
}

func (c client) addRecord(ctx context.Context, zone, name, tunnel, comment string) (string, error) {
	var r record
	in := map[string]any{"type": "CNAME", "name": name, "content": tunnel + target, "proxied": true, "ttl": 1, "comment": comment}
	if _, err := c.do(ctx, http.MethodPost, "/zones/"+zone+"/dns_records", nil, in, &r); err != nil {
		return "", named(err)
	}
	if !idText.MatchString(r.ID) {
		return "", ErrCloudflare
	}
	return r.ID, nil
}

func (c client) dropRecord(ctx context.Context, zone, id string) error {
	_, err := c.do(ctx, http.MethodDelete, "/zones/"+zone+"/dns_records/"+id, nil, nil, nil)
	return err
}

func tunnels(account string) string { return "/accounts/" + account + "/cfd_tunnel" }

func (c client) addTunnel(ctx context.Context, account, name string) (string, error) {
	var t struct {
		ID string `json:"id"`
	}
	if _, err := c.do(ctx, http.MethodPost, tunnels(account), nil, map[string]string{"name": name, "config_src": "cloudflare"}, &t); err != nil {
		return "", named(err)
	}
	if !idText.MatchString(t.ID) {
		return "", ErrCloudflare
	}
	return t.ID, nil
}

// findTunnel looks for a tunnel by the name only Popcan gives, when its id was never stored.
func (c client) findTunnel(ctx context.Context, account, name string) (string, error) {
	var list []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if _, err := c.do(ctx, http.MethodGet, tunnels(account), url.Values{"name": {name}, "is_deleted": {"false"}}, nil, &list); err != nil {
		return "", err
	}
	for _, t := range list {
		if t.Name == name && idText.MatchString(t.ID) {
			return t.ID, nil
		}
	}
	return "", errGone
}

// reaches says that the token is one of this account. Only then does "not found" mean that something is gone: to a token
// of another account everything here is.
func (c client) reaches(ctx context.Context, account string) error {
	var list []struct{}
	_, err := c.do(ctx, http.MethodGet, tunnels(account), url.Values{"per_page": {"1"}, "is_deleted": {"false"}}, nil, &list)
	if errors.Is(err, errGone) {
		return ErrZone
	}
	return err
}

func (c client) route(ctx context.Context, account, tunnel string, to [][2]string) error {
	rules := []map[string]string{}
	for _, r := range to {
		rules = append(rules, map[string]string{"hostname": r[0], "service": r[1]})
	}
	rules = append(rules, map[string]string{"service": "http_status:404"})
	_, err := c.do(ctx, http.MethodPut, tunnels(account)+"/"+tunnel+"/configurations", nil, map[string]any{"config": map[string]any{"ingress": rules}}, nil)
	return named(err)
}

func (c client) key(ctx context.Context, account, tunnel string) (string, error) {
	var k string
	if _, err := c.do(ctx, http.MethodGet, tunnels(account)+"/"+tunnel+"/token", nil, nil, &k); err != nil {
		return "", named(err)
	}
	if !keyText.MatchString(k) {
		return "", ErrCloudflare
	}
	return k, nil
}

// dropTunnel first ends what Cloudflare still counts as connected, or the tunnel stays.
func (c client) dropTunnel(ctx context.Context, account, tunnel string) error {
	if _, err := c.do(ctx, http.MethodDelete, tunnels(account)+"/"+tunnel+"/connections", nil, nil, nil); err != nil {
		return err
	}
	_, err := c.do(ctx, http.MethodDelete, tunnels(account)+"/"+tunnel, nil, nil, nil)
	return err
}
