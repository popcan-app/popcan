package aliases

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// addy speaks the API of https://app.addy.io/docs/.
type addy struct{ caller }

func newAddy(base string, hc *http.Client, key string) client {
	return addy{caller{base: base, hc: hc, header: http.Header{"Authorization": {"Bearer " + key}, "X-Requested-With": {"XMLHttpRequest"}}}}
}

type addyDomains struct {
	Data    []string `json:"data"`
	Shared  []string `json:"sharedDomains"`
	Default string   `json:"defaultAliasDomain"`
	Format  string   `json:"defaultAliasFormat"`
}

func (a addy) options(ctx context.Context) (addyDomains, error) {
	var o addyDomains
	err := a.do(ctx, http.MethodGet, "/api/v1/domain-options", nil, nil, &o)
	return o, err
}

func (a addy) domains(ctx context.Context) ([]Domain, error) {
	o, err := a.options(ctx)
	if err != nil {
		return nil, err
	}
	out := []Domain{}
	for _, d := range o.Data {
		if name := strings.ToLower(d); hostText.MatchString(name) && len(out) < maxDomains {
			out = append(out, Domain{Name: name, Own: !slices.Contains(o.Shared, d)})
		}
	}
	return out, nil
}

type addyAlias struct {
	Email       string  `json:"email"`
	Active      bool    `json:"active"`
	Description string  `json:"description"`
	Deleted     *string `json:"deleted_at"`
}

func (a addy) search(ctx context.Context, text string, fits func(addyAlias) bool) (string, error) {
	var got struct {
		Data []addyAlias `json:"data"`
	}
	q := url.Values{"filter[search]": {text}, "filter[active]": {"true"}, "sort": {"-created_at"}, "page[size]": {"100"}}
	if err := a.do(ctx, http.MethodGet, "/api/v1/aliases", q, nil, &got); err != nil {
		return "", err
	}
	for _, x := range got.Data {
		if at, ok := address(x.Email); ok && x.Active && x.Deleted == nil && fits(x) {
			return at, nil
		}
	}
	return "", nil
}

func (a addy) on(ctx context.Context, at string) (bool, error) {
	got, err := a.search(ctx, at, func(x addyAlias) bool { return strings.EqualFold(x.Email, at) })
	return got != "", err
}

func (a addy) find(ctx context.Context, _, site string) (string, error) {
	return a.search(ctx, site, func(x addyAlias) bool { return names(x.Description, site) })
}

func (a addy) create(ctx context.Context, _, site, domain string) (string, error) {
	o, err := a.options(ctx)
	if err != nil {
		return "", err
	}
	if domain == "" {
		domain = o.Default
	}
	if !slices.ContainsFunc(o.Data, func(d string) bool { return strings.EqualFold(d, domain) }) {
		return "", ErrDomain
	}
	in := map[string]string{"domain": domain, "description": noteStart + site}
	// A format of the owner's own needs a name for each alias.
	if o.Format != "" && o.Format != "custom" {
		in["format"] = o.Format
	}
	var got struct {
		Data addyAlias `json:"data"`
	}
	if err := a.do(ctx, http.MethodPost, "/api/v1/aliases", nil, in, &got); err != nil {
		return "", err
	}
	return made(got.Data.Email)
}
