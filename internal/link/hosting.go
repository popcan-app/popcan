package link

import (
	"cmp"
	"context"
	"slices"

	"github.com/popcan-app/contracts/bundle"

	"github.com/popcan-app/popcan/internal/link/locales"
)

const (
	SortPopular = "popular"
	SortPrice   = "price"
)

type LinkHostingPlan struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	CPU        int      `json:"cpu"`
	RAMMB      int      `json:"ramMb"`
	DiskGB     int      `json:"diskGb"`
	DiskKind   string   `json:"diskKind"`
	TrafficTB  int      `json:"trafficTb"`
	Location   string   `json:"location"`
	PriceMinor int64    `json:"priceMinor"`
	Currency   string   `json:"currency"`
	Period     string   `json:"period"`
	Badges     []string `json:"badges"`
	Href       string   `json:"href,omitempty"`
}

type LinkHostingProvider struct {
	Slug        string            `json:"slug"`
	Name        string            `json:"name"`
	Region      string            `json:"region"`
	Description string            `json:"description"`
	PromoTitle  string            `json:"promoTitle,omitempty"`
	PromoText   string            `json:"promoText,omitempty"`
	Logo        string            `json:"logo,omitempty"`
	Badges      []string          `json:"badges"`
	PromoCode   string            `json:"promoCode,omitempty"`
	Href        string            `json:"href,omitempty"`
	Locations   []string          `json:"locations"`
	Plans       []LinkHostingPlan `json:"plans"`
}

type LinkHosting struct {
	Off       bool                  `json:"off"`
	Sort      string                `json:"sort" enum:"popular,price"`
	Providers []LinkHostingProvider `json:"providers"`
	Plans     int                   `json:"plans"`
}

type rankedProvider struct {
	p        LinkHostingProvider
	sort     int
	tier     int
	currency string
	cheapest int64
}

func (r *rankedProvider) offer(pl bundle.Plan, primary string) {
	tier := 1
	if pl.Currency == primary {
		tier = 0
	}
	price := monthly(pl)
	if tier < r.tier || tier == r.tier && (pl.Currency < r.currency || pl.Currency == r.currency && price < r.cheapest) {
		r.tier, r.currency, r.cheapest = tier, pl.Currency, price
	}
}

func (s *Service) Hosting(ctx context.Context, locale, sortBy string) LinkHosting {
	if sortBy != SortPrice {
		sortBy = SortPopular
	}
	out := LinkHosting{Sort: sortBy, Providers: []LinkHostingProvider{}}
	sw := s.opt.Switches(ctx)
	if !sw.Enabled {
		out.Off = true
		return out
	}
	b, _ := s.current(ctx)
	if b == nil {
		return out
	}
	base, err := Origin(sw.Portal)
	if err != nil {
		base = ""
	}
	out.Providers = rank(b.Providers, locale, base, sortBy)
	for _, p := range out.Providers {
		out.Plans += len(p.Plans)
	}
	return out
}

func rank(providers []bundle.Provider, locale, base, sortBy string) []LinkHostingProvider {
	primary := primaryCurrency(providers)
	ranked := make([]rankedProvider, 0, len(providers))
	for _, p := range providers {
		ranked = append(ranked, rankProvider(p, locale, base, primary))
	}
	slices.SortFunc(ranked, func(a, b rankedProvider) int {
		if sortBy == SortPrice {
			if c := cmp.Or(cmp.Compare(a.tier, b.tier), cmp.Compare(a.currency, b.currency), cmp.Compare(a.cheapest, b.cheapest)); c != 0 {
				return c
			}
		}
		return cmp.Or(cmp.Compare(a.sort, b.sort), cmp.Compare(a.p.Slug, b.p.Slug))
	})
	out := make([]LinkHostingProvider, 0, len(ranked))
	for _, r := range ranked {
		out = append(out, r.p)
	}
	return out
}

func primaryCurrency(providers []bundle.Provider) string {
	count := map[string]int{}
	for _, p := range providers {
		for _, pl := range p.Plans {
			count[pl.Currency]++
		}
	}
	best := ""
	for cur, n := range count {
		if n > count[best] || n == count[best] && cur < best {
			best = cur
		}
	}
	return best
}

func monthly(pl bundle.Plan) int64 {
	switch pl.Period {
	case "hour":
		return pl.PriceMinor * 730
	case "year":
		return pl.PriceMinor / 12
	}
	return pl.PriceMinor
}

func rankProvider(p bundle.Provider, locale, base, primary string) rankedProvider {
	plans := slices.Clone(p.Plans)
	slices.SortFunc(plans, func(a, b bundle.Plan) int {
		return cmp.Or(cmp.Compare(a.Sort, b.Sort), cmp.Compare(a.PriceMinor, b.PriceMinor), cmp.Compare(a.ID, b.ID))
	})
	out := LinkHostingProvider{
		Slug: p.Slug, Region: p.Region,
		Name:        field(p.Texts, locale, p.Slug, func(t bundle.ProviderText) string { return t.Name }),
		Description: field(p.Texts, locale, "", func(t bundle.ProviderText) string { return t.Description }),
		Badges:      nonNil(p.Badges), PromoCode: p.PromoCode, Locations: []string{}, Plans: []LinkHostingPlan{},
	}
	out.PromoTitle, out.PromoText = promo(p.Texts, locale)
	if p.Logo != nil {
		out.Logo = AssetPath(p.Logo.SHA256)
	}
	r := rankedProvider{sort: p.Sort, tier: 2, cheapest: 1 << 62}
	for _, pl := range plans {
		it := LinkHostingPlan{
			ID: pl.ID, Name: field(pl.Texts, locale, pl.ID, func(t bundle.PlanText) string { return t.Name }), CPU: pl.CPU, RAMMB: pl.RAMMB, DiskGB: pl.DiskGB, DiskKind: pl.DiskKind, TrafficTB: pl.TrafficTB,
			Location: pl.Location, PriceMinor: pl.PriceMinor, Currency: pl.Currency, Period: pl.Period, Badges: nonNil(pl.Badges),
		}
		it.Href = referral(base, p.Slug, pl.ID)
		if out.Href == "" {
			out.Href = it.Href
		}
		if !slices.Contains(out.Locations, pl.Location) {
			out.Locations = append(out.Locations, pl.Location)
		}
		r.offer(pl, primary)
		out.Plans = append(out.Plans, it)
	}
	slices.Sort(out.Locations)
	r.p = out
	return r
}

func referral(base, provider, plan string) string {
	if base == "" {
		return ""
	}
	path, ok := bundle.PathRedirect(provider, plan)
	if !ok {
		return ""
	}
	return base + path
}

func nonNil(v []string) []string {
	if v == nil {
		return []string{}
	}
	return slices.Clone(v)
}

func promo(m map[string]bundle.ProviderText, locale string) (title, text string) {
	t, _ := locales.Pick(m, locale, func(t bundle.ProviderText) bool { return t.PromoTitle != "" || t.PromoText != "" })
	return t.PromoTitle, t.PromoText
}
