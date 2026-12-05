package link

import (
	"cmp"
	"context"
	"slices"

	"github.com/popcan-app/contracts/bundle"
)

const (
	SortPopular = "popular"
	SortPrice   = "price"
)

type LinkHostingPlan struct {
	ID         string   `json:"id"`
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
	Region      string            `json:"region"`
	Description string            `json:"description"`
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
	cheapest int64
}

func (s *Service) Hosting(ctx context.Context, locale, sortBy string) LinkHosting {
	if sortBy != SortPrice {
		sortBy = SortPopular
	}
	out := LinkHosting{Sort: sortBy, Providers: []LinkHostingProvider{}}
	sw := s.opt.Switches(ctx)
	if !sw.hosting() {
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
	ranked := make([]rankedProvider, 0, len(b.Providers))
	for _, p := range b.Providers {
		ranked = append(ranked, rankProvider(p, locale, base))
	}
	slices.SortFunc(ranked, func(a, b rankedProvider) int {
		if sortBy == SortPrice {
			if c := cmp.Compare(a.cheapest, b.cheapest); c != 0 {
				return c
			}
		}
		return cmp.Or(cmp.Compare(a.sort, b.sort), cmp.Compare(a.p.Slug, b.p.Slug))
	})
	for _, r := range ranked {
		out.Providers = append(out.Providers, r.p)
		out.Plans += len(r.p.Plans)
	}
	return out
}

func rankProvider(p bundle.Provider, locale, base string) rankedProvider {
	plans := slices.Clone(p.Plans)
	slices.SortFunc(plans, func(a, b bundle.Plan) int {
		return cmp.Or(cmp.Compare(a.Sort, b.Sort), cmp.Compare(a.PriceMinor, b.PriceMinor), cmp.Compare(a.ID, b.ID))
	})
	out := LinkHostingProvider{
		Slug: p.Slug, Region: p.Region, Description: pick(p.Texts, locale).Description,
		Badges: nonNil(p.Badges), PromoCode: p.PromoCode, Locations: []string{}, Plans: []LinkHostingPlan{},
	}
	if p.Logo != nil {
		out.Logo = AssetPath(p.Logo.SHA256)
	}
	r := rankedProvider{sort: p.Sort, cheapest: -1}
	for _, pl := range plans {
		it := LinkHostingPlan{
			ID: pl.ID, CPU: pl.CPU, RAMMB: pl.RAMMB, DiskGB: pl.DiskGB, DiskKind: pl.DiskKind, TrafficTB: pl.TrafficTB,
			Location: pl.Location, PriceMinor: pl.PriceMinor, Currency: pl.Currency, Period: pl.Period, Badges: nonNil(pl.Badges),
		}
		it.Href = referral(base, p.Slug, pl.ID)
		if out.Href == "" {
			out.Href = it.Href
		}
		if !slices.Contains(out.Locations, pl.Location) {
			out.Locations = append(out.Locations, pl.Location)
		}
		if r.cheapest < 0 || pl.PriceMinor < r.cheapest {
			r.cheapest = pl.PriceMinor
		}
		out.Plans = append(out.Plans, it)
	}
	if r.cheapest < 0 {
		r.cheapest = 1 << 62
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
