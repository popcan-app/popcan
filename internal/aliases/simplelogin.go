package aliases

import (
	"context"
	"crypto/rand"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// simpleLogin speaks the API of https://github.com/simple-login/app/blob/master/docs/api.md.
type simpleLogin struct{ caller }

func newSimpleLogin(base string, hc *http.Client, key string) client {
	return simpleLogin{caller{base: base, hc: hc, header: http.Header{"Authentication": {key}}}}
}

func (s simpleLogin) domains(ctx context.Context) ([]Domain, error) {
	var list []struct {
		Domain string `json:"domain"`
		Custom bool   `json:"is_custom"`
	}
	if err := s.do(ctx, http.MethodGet, "/api/v2/setting/domains", nil, nil, &list); err != nil {
		return nil, err
	}
	out := []Domain{}
	for _, d := range list {
		if name := strings.ToLower(d.Domain); hostText.MatchString(name) && len(out) < maxDomains {
			out = append(out, Domain{Name: name, Own: d.Custom})
		}
	}
	return out, nil
}

type slAlias struct {
	Email   string `json:"email"`
	Name    string `json:"name"`
	Note    string `json:"note"`
	Enabled bool   `json:"enabled"`
}

// search asks with POST, because a GET with a body does not pass everywhere.
func (s simpleLogin) search(ctx context.Context, text string, fits func(slAlias) bool) (string, error) {
	for page := range maxPages {
		var got struct {
			Aliases []slAlias `json:"aliases"`
		}
		q := url.Values{"page_id": {strconv.Itoa(page)}, "enabled": {"true"}}
		if err := s.do(ctx, http.MethodPost, "/api/v2/aliases", q, map[string]string{"query": text}, &got); err != nil {
			return "", err
		}
		for _, a := range got.Aliases {
			if at, ok := address(a.Email); ok && a.Enabled && fits(a) {
				return at, nil
			}
		}
		if len(got.Aliases) < 20 {
			break
		}
	}
	return "", nil
}

func (s simpleLogin) on(ctx context.Context, at string) (bool, error) {
	got, err := s.search(ctx, at, func(a slAlias) bool { return strings.EqualFold(a.Email, at) })
	return got != "", err
}

type slOptions struct {
	CanCreate bool `json:"can_create"`
	Suffixes  []struct {
		Suffix string `json:"suffix"`
		Signed string `json:"signed_suffix"`
	} `json:"suffixes"`
	Recommendation *struct {
		Alias string `json:"alias"`
	} `json:"recommendation"`
}

func (s simpleLogin) options(ctx context.Context, host string) (slOptions, error) {
	var o slOptions
	err := s.do(ctx, http.MethodGet, "/api/v5/alias/options", url.Values{"hostname": {host}}, nil, &o)
	return o, err
}

func (s simpleLogin) find(ctx context.Context, host, site string) (string, error) {
	at, err := s.search(ctx, site, func(a slAlias) bool { return names(a.Note, site) || names(a.Name, site) })
	if err != nil || at != "" {
		return at, err
	}
	o, err := s.options(ctx, host)
	if err != nil || o.Recommendation == nil {
		return "", err
	}
	at, ok := address(o.Recommendation.Alias)
	if !ok {
		return "", nil
	}
	if on, err := s.on(ctx, at); err != nil || !on {
		return "", err
	}
	return at, nil
}

func (s simpleLogin) create(ctx context.Context, host, site, domain string) (string, error) {
	o, err := s.options(ctx, host)
	if err != nil {
		return "", err
	}
	if !o.CanCreate {
		return "", ErrLimit
	}
	var got slAlias
	q := url.Values{"hostname": {host}}
	if domain == "" {
		if err := s.do(ctx, http.MethodPost, "/api/alias/random/new", q, map[string]string{"note": noteStart + site}, &got); err != nil {
			return "", err
		}
		return made(got.Email)
	}
	signed, name := "", label(site)
	for _, x := range o.Suffixes {
		if before, ok := strings.CutSuffix(strings.ToLower(x.Suffix), "@"+domain); ok && (signed == "" || before != "") {
			signed, name = x.Signed, label(site)
			if before == "" {
				name += "-" + strings.ToLower(rand.Text()[:5])
			}
		}
	}
	if signed == "" {
		return "", ErrDomain
	}
	var boxes struct {
		Mailboxes []struct {
			ID       int64 `json:"id"`
			Default  bool  `json:"default"`
			Verified bool  `json:"verified"`
		} `json:"mailboxes"`
	}
	if err := s.do(ctx, http.MethodGet, "/api/v2/mailboxes", nil, nil, &boxes); err != nil {
		return "", err
	}
	in := map[string]any{"alias_prefix": name, "signed_suffix": signed, "note": noteStart + site}
	for _, b := range boxes.Mailboxes {
		if b.Default && b.Verified {
			in["mailbox_ids"] = []int64{b.ID}
		}
	}
	if in["mailbox_ids"] == nil {
		return "", ErrRefused
	}
	if err := s.do(ctx, http.MethodPost, "/api/v3/alias/custom/new", q, in, &got); err != nil {
		return "", err
	}
	return made(got.Email)
}
